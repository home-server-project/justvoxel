package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

const translationHelper = "/usr/libexec/justvoxel/mjust/managed-crossplay-proxy.py"

func (c minecraftInstanceRuntimeConfig) validTranslation() bool {
	return c.Translation == "" || (instanceRuntimeMemoryPattern.MatchString(c.ContainerMemory) && instanceSHA256Pattern.MatchString(c.Translation) &&
		c.BedrockEnabled && (c.Software == "fabric" || c.Software == "neoforge") && !c.PreserveContent && !c.MatrixFixture)
}

type translationSelectionKey struct{}
type translationRefreshKey struct{}

func (r instanceRuntimeRecord) standaloneSelection(ctx context.Context) bool {
	c := r.Runtime
	return c.BedrockEnabled && (c.Software == "fabric" || c.Software == "neoforge") &&
		!r.NetworkMember && !c.PreserveContent && !c.MatrixFixture && ctx.Value(reviewedMigrationInstanceKey{}) == nil
}

func (b *instanceRuntimeBackend) selectTranslation(ctx context.Context, previous instanceRuntimeRecord, next *instanceRuntimeRecord) error {
	b.selectManagedModrinthProjects(ctx, previous, next)
	c := &next.Runtime
	old := previous.Runtime
	selected := *c
	c.Translation = ""
	if !c.BedrockEnabled || (c.Software != "fabric" && c.Software != "neoforge") {
		return nil
	}
	if review, ok := ctx.Value(reviewedMigrationInstanceKey{}).(reviewedMigrationInstance); ok && review.id == c.ID && review.crossplayVerified {
		c.Translation = selected.Translation
	} else if proof, ok := ctx.Value(translationSelectionKey{}).(minecraftInstanceRuntimeConfig); ok && proof == selected && previous.EnvironmentSHA256 == "" {
		c.Translation = proof.Translation
	} else if ctx.Value(translationRefreshKey{}) == nil && previous.EnvironmentSHA256 != "" && old.BedrockEnabled && old.Software == c.Software && old.Version == c.Version && old.LoaderVersion == c.LoaderVersion {
		c.Translation = old.Translation
	} else if restore, ok := ctx.Value(restoreTranslationKey{}).(string); ok && next.standaloneSelection(ctx) {
		if err := validateJavaServerSelection(c.Software, c.VersionPolicy, c.Version, c.LoaderVersion, c.ImageTag, true); err != nil {
			return err
		}
		if restore != "native" {
			if !instanceSHA256Pattern.MatchString(restore) {
				return errInstanceRecovery
			}
			if _, err := b.command(ctx, translationHelper, "candidate-status", restore, c.Software, c.Version, c.LoaderVersion); err != nil {
				return instanceRuntimeFailure("Previous managed cross-play translation cache could not be verified.")
			}
			c.Translation = restore
		}
	} else if next.standaloneSelection(ctx) {
		if err := validateJavaServerSelection(c.Software, c.VersionPolicy, c.Version, c.LoaderVersion, c.ImageTag, true); err != nil {
			return err
		}
		out, err := b.command(ctx, translationHelper, "resolve", c.Software, c.Version, c.LoaderVersion)
		if err != nil {
			return instanceRuntimeFailure("Managed cross-play could not be verified.")
		}
		if mode := strings.TrimSpace(string(out)); mode != "native" {
			if !instanceSHA256Pattern.MatchString(mode) {
				return errInstanceRecovery
			}
			c.Translation = mode
		}
	}
	if !c.validTranslation() || next.NetworkMember && c.Translation != "" {
		return errInstanceRecovery
	}
	return nil
}

// Version one companion definitions are deterministic from committed inputs.
// Retain this renderer for recovery if the unit format changes.
func translationSlice(id string) string {
	return "jvcrossplay" + strings.TrimPrefix(id, "jv-") + ".slice"
}

func (b *instanceRuntimeBackend) companionPath(name string) string {
	if strings.HasSuffix(name, ".slice") && b.slices != "" {
		return filepath.Join(b.slices, name)
	}
	return filepath.Join(b.quadlets, name)
}

func translationUnits(c minecraftInstanceRuntimeConfig) map[string][]byte {
	if c.Translation == "" {
		return nil
	}
	name := "crossplay-" + c.ID
	return map[string][]byte{
		translationSlice(c.ID): []byte("[Unit]\nStopWhenUnneeded=yes\n[Slice]\nMemoryAccounting=yes\nMemoryMax=" + strings.ToUpper(c.ContainerMemory) + "\n"),
		name + ".network":      []byte("[Unit]\nStopWhenUnneeded=yes\n[Network]\nNetworkName=" + name + "\nDriver=bridge\n"),
		name + ".container": []byte(fmt.Sprintf(`[Unit]
BindsTo=minecraft-%[1]s.service
PartOf=minecraft-%[1]s.service
StartLimitIntervalSec=120
StartLimitBurst=3
[Container]
Image=docker.io/itzg/minecraft-server:java25
ContainerName=crossplay-%[1]s
CgroupsMode=split
Network=crossplay-%[1]s.network
Volume=/run/justvoxel-crossplay/%[1]s:/proxy:Z
PodmanArgs=--workdir=/proxy --entrypoint=java
User=1000:1000
Exec=-XX:+UseContainerSupport -Djava.awt.headless=true -DskipUpdateCheck=true -jar via.jar config viaproxy.yml
PublishPort=%[2]d:19132/tcp
PublishPort=%[2]d:19132/udp
[Service]
Slice=%[4]s
ExecStartPre=/usr/libexec/justvoxel/mjust/validate-instance-runtime-commit %[1]s
ExecStartPre=%[3]s gateway %[1]s
ExecStartPost=%[3]s ready %[1]s
ExecStopPost=%[3]s cleanup %[1]s
Restart=on-failure
RestartSec=5
TimeoutStartSec=600
`, c.ID, c.BedrockPort, translationHelper, translationSlice(c.ID))),
	}
}

func (f *minecraftInstanceRuntimeFiles) translate(c minecraftInstanceRuntimeConfig) {
	f.Companions = translationUnits(c)
	f.Quadlet = bytes.Replace(f.Quadlet, []byte("ExecStartPre=/usr/libexec/justvoxel/mjust/instance-crossplay-start"), []byte("ExecStartPre="+translationHelper+" discover "+c.ID+"\nExecStartPre=/usr/libexec/justvoxel/mjust/instance-crossplay-start"), 1)
	name := "crossplay-" + c.ID
	f.Quadlet = bytes.Replace(f.Quadlet, []byte("[Container]\n"), []byte("[Container]\nCgroupsMode=split\nNetwork="+name+".network\nNetworkAlias=backend\n"), 1)
	f.Quadlet = bytes.Replace(f.Quadlet, []byte("[Unit]\n"), []byte("[Unit]\nOnFailure=justvoxel-translation-failed@"+c.ID+".service\n"), 1)
	f.Quadlet = bytes.Replace(f.Quadlet, []byte("Restart=always"), []byte("Restart=on-success"), 1)
	f.Quadlet = bytes.Replace(f.Quadlet, []byte("[Service]\n"), []byte("[Service]\nSlice="+translationSlice(c.ID)+"\nExecStopPost="+translationHelper+" retire "+c.ID+"\nExecStartPost=/usr/bin/systemctl start "+name+".service\nExecStartPost="+translationHelper+" commit "+c.ID+"\n"), 1)
}

// A dependency or an ExecStartPost argument can name a service even when
// Quadlet skipped generating it. Match generator section headings only.
func translationGenerated(output []byte, unit string) bool {
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Trim(line, "- \t\r") == unit {
			return true
		}
	}
	return false
}

func (b *instanceRuntimeBackend) verifyTranslation(r instanceRuntimeRecord) error {
	if !r.Runtime.validTranslation() || r.NetworkMember && r.Runtime.Translation != "" {
		return errInstanceRecovery
	}
	for name, want := range translationUnits(r.Runtime) {
		data, err := b.readPrivate(b.companionPath(name))
		if err != nil || instanceHash(data) != instanceHash(want) {
			return errInstanceRecovery
		}
	}
	return nil
}

// Reconcile only exact journal-owned bytes, including partially published pairs.
func (b *instanceRuntimeBackend) publishTranslation(from, to minecraftInstanceRuntimeConfig, recovery bool) error {
	if !instanceIDPattern.MatchString(from.ID) || from.ID != to.ID || !from.validTranslation() || !to.validTranslation() {
		return errInstanceRecovery
	}
	old, next := translationUnits(from), translationUnits(to)
	prefix := "crossplay-" + from.ID
	for _, name := range []string{prefix + ".network", prefix + ".container", translationSlice(from.ID)} {
		if old[name] == nil && next[name] == nil {
			continue
		}
		path := b.companionPath(name)
		data, err := b.readPrivate(path)
		missing := errors.Is(err, os.ErrNotExist)
		if err != nil && !missing {
			return err
		}
		matches := func(want []byte) bool {
			return missing && want == nil || !missing && want != nil && bytes.Equal(data, want)
		}
		if recovery && matches(next[name]) {
			continue
		}
		if !matches(old[name]) {
			return errInstanceRecovery
		}
		if matches(next[name]) {
			continue
		}
		if next[name] == nil {
			err = b.removePrivate(path)
		} else {
			err = b.writePrivate(path, next[name], !missing)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (b *instanceRuntimeBackend) translationTrial(id string) string {
	return filepath.Join(b.staging, "translation-"+id+".json")
}

// Called under maintenance after systemd finishes stopping a failed backend.
// A later configuration or a successful first start invalidates this trial.
func (b *instanceRuntimeBackend) failedTranslation(ctx context.Context, id string) error {
	path := b.translationTrial(id)
	raw, err := b.readPrivate(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var e instanceActivationEvidence
	if err != nil || instanceDecode(raw, &e) != nil || e.SchemaVersion != 1 || e.ID != id || e.Previous.Runtime.ID != id || e.Target.Runtime.ID != id || e.Target.Runtime.Translation == "" || e.Previous.EnvironmentSHA256 == "" {
		return errInstanceRecovery
	}
	current, err := b.readRecord(id)
	if err != nil || !reflect.DeepEqual(current, e.Target) || b.verifyLive(current) != nil {
		return errInstanceRecovery
	}
	state, err := b.observeRaw(ctx, id)
	if err != nil || (!state.resettableFailure && !state.inactiveFailure && state.State != "stopped") {
		return errInstanceRecovery
	}
	records, err := b.records()
	if err != nil {
		return err
	}
	snapshot, _, _, err := b.snapshot(ctx)
	if err != nil {
		return err
	}
	if _, err = b.render(snapshot, instanceReplaceRecord(records, e.Previous)); err != nil {
		return err
	}
	dir, _, _ := b.paths(id)
	if err = b.stopTranslation(ctx, current.Runtime); err != nil {
		return err
	}
	if err = b.storage(ctx, "validate", current); err != nil {
		return err
	}
	if err = b.recoverRetiringCrossplayStaging(ctx, current); err != nil {
		return err
	}
	if err = b.writePrivate(filepath.Join(dir, "pending.json"), raw, false); err != nil {
		return err
	}
	if err = b.recover(ctx, id); err != nil {
		return err
	}
	return b.removePrivate(path)
}

func (b *instanceRuntimeBackend) retireTranslation(ctx context.Context, c minecraftInstanceRuntimeConfig) error {
	if err := b.stopTranslation(ctx, c); err != nil {
		return err
	}
	return b.removePrivate(b.translationTrial(c.ID))
}

func (b *instanceRuntimeBackend) stopTranslation(ctx context.Context, c minecraftInstanceRuntimeConfig) error {
	if c.Translation == "" {
		return nil
	}
	if !instanceIDPattern.MatchString(c.ID) || !c.validTranslation() {
		return errInstanceRecovery
	}
	name := "crossplay-" + c.ID
	// A retirement retry may find the service already unpublished. Never stop
	// an unrelated unit by name in the absence of its owned Quadlet.
	path := filepath.Join(b.quadlets, name+".container")
	raw, err := b.readPrivate(path)
	if err == nil {
		if !bytes.Equal(raw, translationUnits(c)[name+".container"]) {
			return errInstanceRecovery
		}
		if _, err = b.command(ctx, "systemctl", "stop", "--", name+".service"); err != nil {
			load, e := b.command(ctx, "systemctl", "show", "--property=LoadState", "--value", "--", name+".service")
			if e != nil || strings.TrimSpace(string(load)) != "not-found" {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := b.command(ctx, "podman", "ps", "--all", "--filter", "name=^"+name+"$", "--format", "{{.Names}}")
	if err != nil || len(bytes.TrimSpace(out)) != 0 {
		return errInstanceRecovery
	}
	return nil
}
