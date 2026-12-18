package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The command fixture models only source behavior. It never invokes Podman,
// systemd, storage scripts, or the production runtime guard.
func setupProvisionalTestHelpers(t *testing.T, f *instanceActivationFixture) {
	t.Helper()
	oldUnits, oldTemplates, oldPermit := instanceBackupUnits, instanceBackupTemplates, setupInstancePermitRoot
	instanceBackupUnits = t.TempDir()
	instanceBackupTemplates = t.TempDir()
	setupInstancePermitRoot = filepath.Join(t.TempDir(), "permits")
	t.Cleanup(func() {
		instanceBackupUnits, instanceBackupTemplates, setupInstancePermitRoot = oldUnits, oldTemplates, oldPermit
	})
	for suffix, text := range map[string]string{"service": "[Service]\nExecStart=/example @@INSTANCE_ID@@\n", "timer": "[Timer]\nOnCalendar=*-*-* @@TIME@@:00\n"} {
		if err := os.WriteFile(filepath.Join(instanceBackupTemplates, "minecraft-instance-backup."+suffix+".in"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldVerifier := runFirstSetupStackVerifier
	runFirstSetupStackVerifier = func(ctx context.Context, id, version string) ([]byte, error) {
		return f.backend.command(ctx, "/usr/libexec/justvoxel/mjust/verify-minecraft-stack", "--instance", id, version)
	}
	t.Cleanup(func() { runFirstSetupStackVerifier = oldVerifier })
	base := f.backend.command
	f.backend.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == setupMinecraftImageHelper {
			if len(args) != 1 {
				t.Fatal("unexpected image helper arguments", args)
			}
			repo, tag, ok := strings.Cut(args[0], ":")
			if !ok {
				t.Fatal("expected selected channel", args)
			}
			images := newContainerImageFixture(t, repo, tag, "paper", "1.21.4", false)
			images.write("downloaded", "")
			return runSetupImageFixture(ctx, images, args...)
		}
		if cmd == "podman" && len(args) == 4 && reflect.DeepEqual(args[:3], []string{"rm", "--ignore", "--"}) {
			id := strings.TrimPrefix(args[3], "minecraft-")
			if !instanceIDPattern.MatchString(id) {
				t.Fatal("invalid provisional removal", args)
			}
			f.calls = append(f.calls, cmd+" "+strings.Join(args, " "))
			delete(f.containers, id)
			return nil, nil
		}
		if cmd == "/usr/libexec/justvoxel/mjust/verify-minecraft-stack" {
			if len(args) != 3 || args[0] != "--instance" {
				t.Fatal(args)
			}
			f.calls = append(f.calls, cmd+" "+strings.Join(args, " "))
			return nil, nil
		}
		if cmd == "systemctl" && len(args) > 1 && strings.HasPrefix(args[len(args)-1], "minecraft-backup-") {
			f.calls = append(f.calls, cmd+" "+strings.Join(args, " "))
			return nil, nil
		}
		return base(ctx, cmd, args...)
	}
}

func runSetupImageFixture(ctx context.Context, images *containerFixture, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "bash", append([]string{filepath.Join(images.root, "setup-minecraft-image")}, args...)...)
	cmd.Env = images.environment()
	finish, err := attachOperationTrace(ctx, cmd)
	if err != nil {
		return nil, err
	}
	output, err := cmd.Output()
	finish(err)
	return output, err
}

func useSetupImageFixture(f *instanceActivationFixture, images *containerFixture) {
	base := f.backend.command
	f.backend.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == setupMinecraftImageHelper {
			return runSetupImageFixture(ctx, images, args...)
		}
		return base(ctx, cmd, args...)
	}
}

func newProvisionalSetupFixture(t *testing.T, add bool) (*instanceActivationFixture, setupRuntimeTransactionRequest) {
	t.Helper()
	f := newInstanceActivationFixture(t)
	setupProvisionalTestHelpers(t, f)
	if !add {
		f.backend.store = testMinecraftInstances(t)
		dir, err := f.backend.store.openDirectory(true)
		if err != nil {
			t.Fatal(err)
		}
		dir.Close()
		for _, c := range f.configs {
			dir, _, _ := f.backend.paths(c.ID)
			if err := os.Remove(filepath.Join(dir, "config.json")); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
		}
	} else {
		// The generic rendering fixture includes a registry-only legacy server.
		// Add Server starts with fully committed logical runtimes instead.
		f.backend.store = testMinecraftInstances(t)
		for _, c := range f.configs {
			registerLogicalForTest(t, f.backend.store, strings.TrimPrefix(c.ID, "jv-"), c.Software, "Existing "+c.Software)
		}
		f.activateBoth()
	}
	old, oldPolicy, oldMarker := instanceRuntimes, setupPolicyRoot, setupInstanceMarker
	instanceRuntimes = f.backend
	setupPolicyRoot = filepath.Join(filepath.Dir(f.backend.root), "policy")
	setupInstanceMarker = filepath.Join(filepath.Dir(f.backend.root), "setup-marker")
	t.Cleanup(func() { instanceRuntimes, setupPolicyRoot, setupInstanceMarker = old, oldPolicy, oldMarker })
	r := setupRuntimeTransactionRequest{InstanceOnly: true, AddServer: add, SchemaVersion: operationSchemaVersion, OperationID: "12345678-1234-4123-8123-123456789abc", PlanFingerprint: testSetupFingerprint,
		Server:    setupRuntimeServer{DisplayName: "Family", MOTD: "Family", MaxPlayers: 20, Timezone: "UTC"},
		Minecraft: setupRuntimeMinecraft{ServerType: "paper", GameMode: "survival", JavaMemory: "1G", ContainerMemory: "2G", JavaPort: instanceTestPort(t), ImageTag: "stable", VersionPolicy: "pinned", Version: "1.21.4", MinecraftUID: 1000, MinecraftGID: 1000},
		Storage:   setupRuntimeStorage{Type: "system", Path: filepath.Join(f.snapshot.StorageRoot, "minecraft")}, Backups: setupRuntimeBackups{Type: "system", Path: f.snapshot.BackupPath, Keep: 7, Schedule: "*-*-* 04:30:00"}}
	return f, r
}
func setupActions(t *testing.T, r setupRuntimeTransactionRequest, actions ...string) setupInstanceEvidence {
	t.Helper()
	for _, action := range actions {
		out, err := runSetupInstanceAction(context.Background(), action, r)
		if err != nil || !out.OK {
			t.Fatal(action, out, err)
		}
	}
	e, err := setupInstanceRead(r.OperationID, r.PlanFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func assertNoSetupDelete(t *testing.T, b *instanceRuntimeBackend, id string) {
	t.Helper()
	if _, err := os.Lstat(b.deletePath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Setup created ordinary Delete evidence", err)
	}
}

func assertSetupImageCommitment(t *testing.T, f *instanceActivationFixture, e setupInstanceEvidence, images *containerFixture) {
	t.Helper()
	c := e.Record.Runtime
	if c.ImageDigest != images.remote || c.ImageTag != images.channel {
		t.Fatal("Setup evidence has the wrong image selection", c.ImageTag, c.ImageDigest)
	}
	record, err := f.backend.readRuntimeConfig(c.ID)
	if err != nil || !reflect.DeepEqual(record, e.Record) {
		t.Fatal("runtime record and Setup evidence differ", err)
	}
	_, _, path := f.backend.paths(c.ID)
	quadlet, err := f.backend.readPrivate(path)
	if err != nil || !slices.Contains(strings.Split(string(quadlet), "\n"), "Image="+images.repository+"@"+images.remote) ||
		instanceHash(quadlet) != record.QuadletSHA256 {
		t.Fatal("Quadlet does not commit the verified image", err)
	}
}

func TestSetupPreparesCurrentPlatformImage(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cached     bool
		currentTag bool
		empty      bool
	}{
		{name: "current tag and image cached", cached: true, currentTag: true},
		{name: "obsolete tag with current image cached", cached: true},
		{name: "obsolete tag with current image missing"},
		{name: "empty cache", empty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, false)
			r.Minecraft.PreferredVersionPolicy, r.Minecraft.VersionPolicy = "recommended", "recommended"
			images := newContainerImageFixture(t, "docker.io/itzg/minecraft-server", "stable", "paper", r.Minecraft.Version, false)
			images.write("manifest", fmt.Sprintf(`{"schemaVersion":2,"manifests":[
				{"digest":%q,"platform":{"os":"windows","architecture":"amd64"}},
				{"digest":%q,"platform":{"os":"linux","architecture":"arm64"}},
				{"digest":%q,"platform":{"os":"linux","architecture":"amd64"}}]}`,
				images.old, images.old, images.remote))
			if tc.cached {
				images.write("downloaded", "")
			}
			if tc.currentTag {
				images.write("current-tag", "")
			}
			if tc.empty {
				images.write("missing", "")
			}
			images.write("active", "inactive")
			images.write("running", "")
			if tc.cached && !tc.currentTag {
				if status := images.status(); status.State != "update_available" {
					t.Fatal("stale-tag fixture did not reproduce the live defect", status)
				}
			}
			images.write("calls", "")
			useSetupImageFixture(f, images)
			e := setupActions(t, r, "validate", "apply", "verify", "commit")
			assertSetupImageCommitment(t, f, e, images)
			if e.Record.PreferredVersionPolicy != "recommended" || e.Record.Runtime.VersionPolicy != "recommended" || e.Record.Runtime.Version != r.Minecraft.Version {
				t.Fatal("Recommended selection changed during image preparation")
			}

			calls := images.text("calls")
			want := "flock -n 9\nskopeo inspect --raw docker://" + images.repository + ":" + images.channel + "\n"
			target := images.repository + "@" + images.remote
			want += "podman image exists " + target + "\n"
			if !tc.cached {
				want += "podman pull " + target + "\npodman image exists " + target + "\n"
			}
			want += "podman image inspect " + target + " --format {{.Id}}\n" +
				"podman image inspect " + target + " --format {{.Digest}}\n" +
				"podman image inspect " + target + " --format {{.Os}}/{{.Architecture}}\n"
			if calls != want {
				t.Fatalf("unexpected image operations\n%s", calls)
			}
			probe := exec.Command("bash", "-c", `source "$FIXTURE_ROOT/common.sh"; podman image inspect "$FIXTURE_REPOSITORY:$FIXTURE_CHANNEL" --format '{{.Digest}}'`)
			probe.Env = images.environment()
			tagDigest, err := probe.Output()
			switch {
			case tc.empty && err == nil:
				t.Fatal("digest pull created a shared floating tag", string(tagDigest))
			case tc.currentTag && (err != nil || string(tagDigest) != images.remote):
				t.Fatal("current floating tag changed", string(tagDigest), err)
			case !tc.empty && !tc.currentTag && (err != nil || string(tagDigest) != images.old):
				t.Fatal("obsolete floating tag changed", string(tagDigest), err)
			}

			// The Container Update fixture has one fixed logical ID. Use the
			// committed Setup record with that ID and its derived data path.
			record := e.Record
			record.Runtime.ID = "jv-a1b2c3"
			record.Storage.DataPath = filepath.Join(record.Storage.Root, "minecraft-instances", record.Runtime.ID, "data")
			data, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			images.write("instances/jv-a1b2c3/config.json", string(data))
			images.write("active", "active")
			images.write("running", "new-id")
			if status := images.status(); status.State != "up_to_date" {
				t.Fatal("new server reports an update on the unchanged channel", status)
			}
		})
	}
}

func TestSetupImagePreparationFailuresRollBackBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, flag, value, reason string
		cached, pull              bool
	}{
		{name: "registry unavailable", flag: "registry-fail", reason: "registry channel could not be verified"},
		{name: "invalid registry digest", flag: "remote", value: "sha256:invalid", reason: "registry channel could not be verified"},
		{name: "no platform match", flag: "manifest", value: `{"manifests":[]}`, reason: "registry channel could not be verified"},
		{name: "Podman existence failure", flag: "exists-fail", reason: "could not be inspected"},
		{name: "Podman inspect failure", flag: "inspect-fail", cached: true, reason: "could not be inspected"},
		{name: "download failure", flag: "pull-fail", pull: true, reason: "image download failed"},
		{name: "cached identity mismatch", flag: "digest-mismatch", cached: true, reason: "identity does not match"},
		{name: "downloaded identity mismatch", flag: "digest-mismatch", pull: true, reason: "identity does not match"},
		{name: "downloaded platform mismatch", flag: "image-platform", value: "linux/arm64", pull: true, reason: "platform does not match"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, false)
			images := newContainerFixture(t)
			images.write(tc.flag, tc.value)
			if tc.cached {
				images.write("downloaded", "")
			}
			useSetupImageFixture(f, images)
			setupActions(t, r, "validate")
			if out, err := runSetupInstanceAction(context.Background(), "apply", r); err == nil || out.OK || !strings.Contains(err.Error(), tc.reason) {
				t.Fatal("expected sanitized image preparation failure", out, err)
			}
			e := setupActions(t, r, "rollback")
			if !e.RolledBack || e.Publication != nil || e.Record.Runtime.ID != "" {
				t.Fatal("image failure left publication evidence")
			}
			if _, err := os.Lstat(setupInstanceMarker); !os.IsNotExist(err) {
				t.Fatal("Setup marker survived rollback", err)
			}
			if instances, err := f.backend.identities().listInstances(""); err != nil || len(instances) != 0 {
				t.Fatal("image failure published a server", instances, err)
			}
			calls := images.text("calls")
			if strings.Contains(calls, "podman pull ") != tc.pull || strings.Contains(calls, "podman image rm ") || strings.Contains(calls, "podman image prune") {
				t.Fatal("unexpected image mutation", calls)
			}
		})
	}
}

func TestSetupImagePreservesServerSoftwareRequirements(t *testing.T) {
	for _, tc := range []struct {
		software, tag, version, loader, preference, env string
		build                                           int
		crossplay                                       bool
	}{
		{software: "vanilla", tag: "stable", version: "1.21.4", preference: "recommended"},
		{software: "paper", tag: "stable", version: "1.21.4", preference: "latest", env: "PAPER_CHANNEL=experimental"},
		{software: "purpur", tag: "stable", version: "1.21.4", preference: "pinned"},
		{software: "pufferfish", tag: "java21", version: "1.21.10", preference: "pinned", build: 39, env: "PUFFERFISH_BUILD=39"},
		{software: "leaf", tag: "java21", version: "1.21.10", preference: "pinned"},
		{software: "spigot", tag: "java21-jdk", version: "1.21.4", preference: "pinned", env: "BUILD_FROM_SOURCE=TRUE"},
		{software: "spigot", tag: "java25-jdk", version: "26.1", preference: "pinned", env: "BUILD_FROM_SOURCE=TRUE"},
		{software: "fabric", tag: "java21", version: "1.21.4", loader: "0.16.14", preference: "pinned", crossplay: true, env: "FABRIC_LOADER_VERSION=0.16.14"},
		{software: "forge", tag: "java21", version: "1.21.4", loader: "54.1.0", preference: "pinned", env: "FORGE_VERSION=54.1.0"},
		{software: "neoforge", tag: "java21", version: "1.21.4", loader: "21.4.156", preference: "pinned", crossplay: true, env: "NEOFORGE_VERSION=21.4.156"},
		{software: "quilt", tag: "java21", version: "1.21.4", loader: "0.28.0", preference: "pinned", env: "QUILT_LOADER_VERSION=0.28.0"},
		{software: "bedrock", tag: "stable", version: "1.26.20.6", preference: "pinned", env: "TRANSPORT=nethernet"},
	} {
		t.Run(tc.software+"/"+tc.tag, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, true)
			r.StartOnBoot = tc.software == "vanilla"
			m := &r.Minecraft
			m.ServerType, m.ImageTag, m.Version, m.LoaderVersion = tc.software, tc.tag, tc.version, tc.loader
			m.PufferfishBuild, m.PreferredVersionPolicy = tc.build, tc.preference
			repo, channel, version := "docker.io/itzg/minecraft-server", "default", tc.version
			if tc.preference == "latest" {
				m.VersionPolicy, channel, version = "latest", "experimental", "LATEST"
			}
			if tc.crossplay || tc.software == "bedrock" {
				conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero})
				if err != nil {
					t.Fatal(err)
				}
				udp := conn.LocalAddr().(*net.UDPAddr).Port
				conn.Close()
				if tc.crossplay {
					m.BedrockPort, r.Server.BedrockEnabled = udp, true
				} else {
					repo = "docker.io/itzg/minecraft-bedrock-server"
					r.Server.MaxPlayers = 1
					m.BedrockTCPPort, m.BedrockUDPStart, m.BedrockUDPEnd = m.JavaPort, udp, udp
				}
			}
			images := newContainerImageFixture(t, repo, tc.tag, tc.software, tc.version, false)
			images.write("downloaded", "")
			useSetupImageFixture(f, images)

			var checked [][]string
			base := f.backend.command
			f.backend.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
				if cmd == translationHelper {
					if !tc.crossplay || !slices.Equal(args, []string{"resolve", tc.software, version, tc.loader}) {
						t.Fatal("unexpected translation command", args)
					}
					checked = append(checked, args)
					return []byte("native"), nil
				}
				if cmd == instanceRuntimeHelper {
					checked = append(checked, args)
					if args[0] == "channel" {
						return []byte(channel), nil
					}
					if args[0] == "bedrock-release" {
						return nil, nil
					}
				}
				return base(ctx, cmd, args...)
			}
			e := setupActions(t, r, "validate", "apply", "verify", "commit")
			assertSetupImageCommitment(t, f, e, images)
			c := e.Record.Runtime
			if c.Software != tc.software || c.Version != version || c.VersionPolicy != m.VersionPolicy || e.Record.PreferredVersionPolicy != tc.preference ||
				c.LoaderVersion != tc.loader || c.PufferfishBuild != tc.build || c.PaperChannel != channel || c.BedrockEnabled != tc.crossplay {
				t.Fatal("server-specific selection changed")
			}
			want := [][]string{{"channel", tc.software, version, m.VersionPolicy}}
			if tc.software == "bedrock" {
				want = append(want, []string{"bedrock-release", version})
			} else {
				args := []string{"version", tc.software, version, channel}
				switch tc.software {
				case "paper", "purpur", "vanilla":
				case "pufferfish":
					args = append(args, "", "39")
				default:
					args = append(args, tc.loader)
				}
				if tc.crossplay {
					want = append(want, []string{"resolve", tc.software, version, tc.loader})
				}
				want = append(want, args)
			}
			if !reflect.DeepEqual(checked, want) {
				t.Fatal("server-specific prerequisite checks changed", checked)
			}
			_, env, quadlet := f.backend.paths(c.ID)
			raw, err := f.backend.readPrivate(env)
			lines := strings.Split(string(raw), "\n")
			if err != nil || !slices.Contains(lines, "VERSION="+version) || (tc.env != "" && !slices.Contains(lines, tc.env)) {
				t.Fatal("server-specific environment changed", err)
			}
			unit, err := f.backend.readPrivate(quadlet)
			if err != nil || c.StartOnBoot != r.StartOnBoot || strings.Contains(string(unit), "WantedBy=multi-user.target") != r.StartOnBoot {
				t.Fatal("Start on Boot selection changed", err)
			}
			if f.states[c.ID] != "inactive" || strings.Contains(images.text("calls"), "podman pull ") {
				t.Fatal("Add Server should remain stopped and reuse its cached image")
			}
		})
	}
}

func TestSetupRejectsIncompatibleSoftwareBeforePreparingImage(t *testing.T) {
	for _, tc := range []struct {
		software, tag, loader string
	}{
		{software: "spigot", tag: "java21"},
		{software: "fabric", tag: "java21"},
		{software: "forge", tag: "java25", loader: "54.1.0"},
	} {
		t.Run(tc.software, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, true)
			r.Minecraft.ServerType, r.Minecraft.ImageTag, r.Minecraft.LoaderVersion = tc.software, tc.tag, tc.loader
			images := newContainerImageFixture(t, "docker.io/itzg/minecraft-server", tc.tag, tc.software, r.Minecraft.Version, false)
			useSetupImageFixture(f, images)
			setupActions(t, r, "validate")
			if response, err := runSetupInstanceAction(context.Background(), "apply", r); err == nil || response.Applied {
				t.Fatal("incompatible Java or loader configuration was accepted")
			}
			if calls := images.text("calls"); calls != "" {
				t.Fatal("invalid server selection reached image preparation", calls)
			}
			setupActions(t, r, "rollback")
		})
	}
}

func TestProvisionalSetupPublicationAndAddServer(t *testing.T) {
	for _, add := range []bool{false, true} {
		t.Run(map[bool]string{false: "first", true: "add"}[add], func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, add)
			b := f.backend
			before, err := b.identities().listInstances("")
			if err != nil {
				t.Fatal(err)
			}
			if add && len(before) != len(f.configs) {
				t.Fatal("Add Server fixture is missing committed siblings", before)
			}
			siblings := map[string][]byte{}
			siblingStates := map[string]string{}
			siblingContainers := map[string]string{}
			siblingData := map[string]map[string]string{}
			for _, instance := range before {
				record, err := b.readRecord(instance.ID)
				if err != nil {
					t.Fatal("sibling has no committed runtime", err)
				}
				if err := b.verifyLive(record); err != nil {
					t.Fatal("sibling runtime is incomplete", err)
				}
				if err := b.storage(context.Background(), "validate", record); err != nil {
					t.Fatal("sibling storage is incomplete", err)
				}
				world := filepath.Join(record.Storage.DataPath, "world.dat")
				if err := os.WriteFile(world, []byte("existing world "+instance.ID), 0600); err != nil {
					t.Fatal(err)
				}
				siblingData[record.Storage.DataPath] = registrySnapshot(t, &minecraftInstanceStore{directory: record.Storage.DataPath})
				siblingStates[instance.ID] = f.states[instance.ID]
				siblingContainers[instance.ID] = f.containers[instance.ID]
				dir, env, q := b.paths(instance.ID)
				for _, p := range []string{filepath.Join(dir, "config.json"), env, q, filepath.Join(b.store.directory, instance.ID+".json"), filepath.Join(b.store.directory, "names", instance.ID+".json")} {
					raw, err := os.ReadFile(p)
					if err != nil {
						t.Fatal(err)
					}
					siblings[p] = raw
				}
			}
			assertSiblingsUnchanged := func() {
				t.Helper()
				for path, want := range siblings {
					got, err := os.ReadFile(path)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Fatal("sibling changed", path, err)
					}
				}
				for path, want := range siblingData {
					if got := registrySnapshot(t, &minecraftInstanceStore{directory: path}); !reflect.DeepEqual(got, want) {
						t.Fatal("sibling data changed", path)
					}
				}
				for id, state := range siblingStates {
					if f.states[id] != state || f.containers[id] != siblingContainers[id] {
						t.Fatal("sibling runtime state changed", id)
					}
				}
			}
			e := setupActions(t, r, "validate", "apply")
			id := e.Record.Runtime.ID
			if e.Schema != 2 || e.Publication.Stage != "runtime_prepared" || id == "" {
				t.Fatal(e)
			}
			for _, action := range []string{"apply", "verify"} {
				if action == "verify" {
					start := len(f.calls)
					e = setupActions(t, r, "verify")
					if add {
						for _, call := range f.calls[start:] {
							if strings.Contains(call, "verify-minecraft-stack") || strings.Contains(call, " start ") {
								t.Fatalf("Add Server verification started a runtime or ran the stack verifier: %s", call)
							}
						}
					}
				}
				got, err := b.identities().listInstances("")
				if err != nil || !reflect.DeepEqual(got, before) {
					t.Fatal("provisional inventory", got, err)
				}
				if _, err = b.readRecord(id); !errors.Is(err, errInstanceNotFound) {
					t.Fatal("ordinary lifecycle accepted provisional instance", err)
				}
				assertSiblingsUnchanged()
			}
			e = setupActions(t, r, "commit")
			if e.Record.Runtime.ID != id || e.Publication.Stage != "finalized" {
				t.Fatal(e)
			}
			got, err := b.identities().listInstances("")
			if err != nil || len(got) != len(before)+1 {
				t.Fatal(got, err)
			}
			remaining := []minecraftRegisteredInstance{}
			published := false
			for _, instance := range got {
				if instance.ID == id {
					published = true
				} else {
					remaining = append(remaining, instance)
				}
			}
			if !published || !reflect.DeepEqual(remaining, before) {
				t.Fatal("publication changed sibling inventory or exposed another ID", got)
			}
			names, err := b.identities().readNames()
			if err != nil || names[id] != (minecraftInstanceNameRecord{ID: id, DisplayName: "Family", Software: "paper"}) {
				t.Fatal(names, err)
			}
			if record, err := b.readRecord(id); err != nil || !reflect.DeepEqual(record, e.Record) || b.verifyLive(record) != nil {
				t.Fatal("published runtime changed", err)
			}
			assertSiblingsUnchanged()
			if _, err = os.Lstat(setupPermitPath(id)); !os.IsNotExist(err) {
				t.Fatal("permit survived", err)
			}
			assertNoSetupDelete(t, b, id)
		})
	}
}
func TestProvisionalSetupFailureRollbackNeverDeletesPublishedSibling(t *testing.T) {
	f, r := newProvisionalSetupFixture(t, true)
	b := f.backend
	e := setupActions(t, r, "validate", "apply")
	id := e.Record.Runtime.ID
	before, err := b.identities().listInstances("")
	if err != nil {
		t.Fatal(err)
	}
	// Inject failure after preparation, before publication. Recovery uses only
	// operation evidence and never adopts a normal Delete journal.
	base := b.command
	b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == "systemctl" && len(args) > 1 && args[0] == "show" && strings.Contains(args[len(args)-1], id) {
			return nil, errors.New("injected after preparation")
		}
		return base(ctx, cmd, args...)
	}
	if _, err := runSetupInstanceAction(context.Background(), "verify", r); err == nil {
		t.Fatal("failure not injected")
	}
	b.command = base
	setupActions(t, r, "rollback", "rollback")
	got, err := b.identities().listInstances("")
	if err != nil || !reflect.DeepEqual(got, before) {
		t.Fatal("sibling registry changed", got, err)
	}
	dir, env, q := b.paths(id)
	for _, p := range []string{dir, env, q, e.Record.Storage.DataPath, filepath.Join(b.store.directory, id+".json")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Fatal("provisional resource survived", p, err)
		}
	}
	assertNoSetupDelete(t, b, id)
}
func prepareSetupCommitCrash(t *testing.T, f *instanceActivationFixture, r setupRuntimeTransactionRequest) setupInstanceEvidence {
	t.Helper()
	e := setupActions(t, r, "validate", "apply", "verify")
	save := func() error { return f.backend.writeJSON(setupInstancePath(r.OperationID), e, true) }
	if err := f.backend.prepareSetupBackups(context.Background(), &e, save); err != nil {
		t.Fatal(err)
	}
	e.Publication.Stage = "commit_ready"
	if err := save(); err != nil {
		t.Fatal(err)
	}
	return e
}
func TestSetupCrashPublicationCommitsForwardWithoutStorageRollback(t *testing.T) {
	for _, mode := range []string{"name-only", "identity-published", "evidence-published", "finalized"} {
		t.Run(mode, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, false)
			b := f.backend
			images := newContainerFixture(t)
			images.write("downloaded", "")
			useSetupImageFixture(f, images)
			e := prepareSetupCommitCrash(t, f, r)
			assertSetupImageCommitment(t, f, e, images)
			images.write("remote", images.old)
			imageCalls := images.text("calls")
			id := e.Record.Runtime.ID
			if mode == "name-only" {
				d, err := b.identities().openNames(true)
				if err != nil {
					t.Fatal(err)
				}
				err = b.identities().publishRegistryRecord(d, id+".json", ".name-*", minecraftInstanceNameRecord{ID: id, DisplayName: e.Publication.Name, Software: e.Record.Runtime.Software}, false)
				d.Close()
				if err != nil {
					t.Fatal(err)
				}
			} else {
				if err := b.identities().publishSetupInstance(id, e.Publication.Name, e.Record.Runtime.Software); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "evidence-published" || mode == "finalized" {
				e.Publication.Stage = map[string]string{"evidence-published": "published", "finalized": "finalized"}[mode]
				if err := b.writeJSON(setupInstancePath(r.OperationID), e, true); err != nil {
					t.Fatal(err)
				}
			}
			dir, env, q := b.paths(id)
			preserved := map[string][]byte{}
			for _, p := range []string{filepath.Join(dir, "config.json"), env, q} {
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				preserved[p] = raw
			}
			oldStorage := runAdminSetupStorageTransactionHelper
			defer func() { runAdminSetupStorageTransactionHelper = oldStorage }()
			runAdminSetupStorageTransactionHelper = func(context.Context, string, []byte) ([]byte, []byte, error) {
				t.Fatal("commit-forward entered storage rollback")
				return nil, nil, nil
			}
			// Use an actual recovery journal with matching immutable operation binding.
			_, store, op := setupRecoveryOperation(t, operationNeedsAttention, "runtime_rollback")
			e.Request.OperationID, e.Request.PlanFingerprint = op.OperationID, op.PlanFingerprint
			if err := b.writeJSON(setupInstancePath(op.OperationID), e, true); err != nil {
				t.Fatal(err)
			}
			if _, err := store.transition(op.OperationID, operationRollingBack, "runtime_recovery", "Retrying setup recovery."); err != nil {
				t.Fatal(err)
			}
			// Rebind the marker exactly as it would be persisted by this operation.
			if err := b.writePrivate(setupInstanceMarker, []byte(op.OperationID+" "+op.PlanFingerprint+"\n"), true); err != nil {
				t.Fatal(err)
			}
			op.Stage = "runtime_rollback"
			result := recoverSetupTransaction(context.Background(), store, op)
			if result.State != operationSucceeded {
				t.Fatal(result)
			}
			for p, want := range preserved {
				raw, err := os.ReadFile(p)
				if err != nil || !reflect.DeepEqual(raw, want) {
					t.Fatal("published runtime erased", p, err)
				}
			}
			if _, err := os.Stat(e.Record.Storage.DataPath); err != nil {
				t.Fatal("published data erased", err)
			}
			if record, err := b.readRecord(id); err != nil || record.Runtime.ImageDigest != images.remote {
				t.Fatal("published identity erased", err)
			}
			if images.text("calls") != imageCalls {
				t.Fatal("publication recovery reselected an image after the channel changed")
			}
			assertSetupImageCommitment(t, f, e, images)
			assertNoSetupDelete(t, b, id)
			if f.containers[id] != "running" {
				t.Fatal("published container interrupted")
			}
		})
	}
}
func TestSetupPublicationMismatchFailsClosed(t *testing.T) {
	for _, mode := range []string{"name", "software", "runtime", "placement", "identity", "delete-conflict"} {
		t.Run(mode, func(t *testing.T) {
			f, r := newProvisionalSetupFixture(t, false)
			b := f.backend
			e := prepareSetupCommitCrash(t, f, r)
			id := e.Record.Runtime.ID
			if err := b.identities().publishSetupInstance(id, e.Publication.Name, e.Record.Runtime.Software); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "name", "software":
				names, err := b.identities().openNames(false)
				if err != nil {
					t.Fatal(err)
				}
				n := minecraftInstanceNameRecord{ID: id, DisplayName: e.Publication.Name, Software: e.Record.Runtime.Software}
				if mode == "name" {
					n.DisplayName = "Wrong"
				} else {
					n.Software = "vanilla"
				}
				err = b.identities().publishRegistryRecord(names, id+".json", ".name-*", n, true)
				names.Close()
				if err != nil {
					t.Fatal(err)
				}
			case "runtime", "placement":
				record := e.Record
				if mode == "runtime" {
					record.Runtime.MOTD = "Wrong"
				} else {
					record.Storage.UUID = "wrong"
				}
				dir, _, _ := b.paths(id)
				if err := b.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
					t.Fatal(err)
				}
			case "identity":
				if err := b.writeJSON(filepath.Join(b.store.directory, id+".json"), minecraftInstanceRecord{ID: "jv-wrong1"}, true); err != nil {
					t.Fatal(err)
				}
			case "delete-conflict":
				if err := b.writeJSON(b.deletePath(id), map[string]string{"id": id}, false); err != nil {
					t.Fatal(err)
				}
			}
			f.calls = nil
			out, err := runSetupInstanceAction(context.Background(), "rollback", r)
			if err == nil || out.OK {
				t.Fatal("mismatch adopted", out, err)
			}
			for _, call := range f.calls {
				if strings.Contains(call, "podman rm") || strings.Contains(call, "systemctl stop") || strings.Contains(call, "systemctl --no-block stop") {
					t.Fatal("mismatch destroyed resources", call)
				}
			}
			for _, p := range []string{e.Record.Storage.DataPath, filepath.Join(b.store.directory, id+".json")} {
				if _, err := os.Stat(p); err != nil {
					t.Fatal("mismatch erased evidence", p, err)
				}
			}
		})
	}
}

func TestSetupPermitBindsImmutableOperationEvidence(t *testing.T) {
	f, r := newProvisionalSetupFixture(t, false)
	b := f.backend
	e := setupActions(t, r, "validate", "apply")
	if err := b.permitSetupStart(e); err != nil {
		t.Fatal(err)
	}
	raw, err := b.readPrivate(setupPermitPath(e.Record.Runtime.ID))
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Schema      int    `json:"schema"`
		ID          string `json:"id"`
		Operation   string `json:"operation_id"`
		Fingerprint string `json:"plan_fingerprint"`
		Evidence    string `json:"evidence_sha256"`
		PID         int    `json:"agent_pid"`
		Start       string `json:"agent_start"`
	}
	if err = instanceDecode(raw, &p); err != nil {
		t.Fatal(err)
	}
	evidence, err := b.readPrivate(setupInstancePath(r.OperationID))
	if err != nil {
		t.Fatal(err)
	}
	if p.Schema != 1 || p.ID != e.Record.Runtime.ID || p.Operation != r.OperationID || p.Fingerprint != r.PlanFingerprint || p.Evidence != instanceHash(evidence) || p.PID != os.Getpid() || p.Start == "" {
		t.Fatal("unbound Setup permit", p)
	}
	if err = b.removePrivate(setupPermitPath(e.Record.Runtime.ID)); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"legacy", "rolled-back", "verified"} {
		candidate := e
		publication := *e.Publication
		candidate.Publication = &publication
		switch mode {
		case "legacy":
			candidate.Schema = 1
		case "rolled-back":
			candidate.RolledBack = true
		case "verified":
			candidate.Publication.Stage = "verified"
		}
		if err = b.permitSetupStart(candidate); err == nil {
			t.Fatal("invalid evidence permitted startup", mode)
		}
	}
}
func TestSetupRetainedNameMismatchCannotBeAdoptedOrDeleted(t *testing.T) {
	f, r := newProvisionalSetupFixture(t, false)
	b := f.backend
	e := prepareSetupCommitCrash(t, f, r)
	id := e.Record.Runtime.ID
	d, err := b.identities().openNames(true)
	if err != nil {
		t.Fatal(err)
	}
	err = b.identities().publishRegistryRecord(d, id+".json", ".name-*", minecraftInstanceNameRecord{ID: id, DisplayName: "Other", Software: e.Record.Runtime.Software}, false)
	d.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"commit", "rollback"} {
		if out, err := runSetupInstanceAction(context.Background(), action, r); err == nil || out.OK {
			t.Fatal("retained name adopted", action, out, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(b.store.directory, id+".json")); !os.IsNotExist(err) {
		t.Fatal("identity invented", err)
	}
	if _, err := os.Stat(e.Record.Storage.DataPath); err != nil {
		t.Fatal("mismatch deleted data", err)
	}
	assertNoSetupDelete(t, b, id)
}
func TestSetupSchemaOneEvidenceRetainsLegacyRecoveryContract(t *testing.T) {
	d := newDeleteFixture(t)
	r := setupRuntimeTransactionRequest{InstanceOnly: true, OperationID: "12345678-1234-4123-8123-123456789abc", PlanFingerprint: testSetupFingerprint}
	original := bindSetupRuntimeFixture(t, d.f, r)
	loaded, err := setupInstanceRead(r.OperationID, r.PlanFingerprint)
	if err != nil || loaded.Schema != 1 || loaded.Publication != nil || !reflect.DeepEqual(loaded, original) {
		t.Fatal("legacy evidence reinterpreted", loaded, err)
	}
	if loaded.Record.Runtime.ImageDigest != "" {
		t.Fatal("legacy fixture unexpectedly pins an image")
	}
	out, err := runSetupInstanceAction(context.Background(), "rollback", r)
	if err != nil || !out.OK || out.Phase != "runtime_rolled_back" || !d.removed {
		t.Fatal("legacy compatibility path lost", out, err)
	}
}

func TestProvisionalSetupRollbackStopsAutoRestartAndResetsFailedUnit(t *testing.T) {
	t.Run("auto-restart", func(t *testing.T) {
		f, r := newProvisionalSetupFixture(t, false)
		b := f.backend
		e := setupActions(t, r, "validate", "apply")
		id := e.Record.Runtime.ID
		autoRestart := true
		stopped := false
		base := b.command
		b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
			if cmd == "systemctl" && len(args) > 1 && args[0] == "show" && args[len(args)-1] == "minecraft-"+id+".service" && autoRestart {
				return []byte("LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nJob=23\n"), nil
			}
			if cmd == "systemctl" && slices.Equal(args, []string{"stop", "--", "minecraft-" + id + ".service"}) {
				stopped = true
				autoRestart = false
			}
			return base(ctx, cmd, args...)
		}
		setupActions(t, r, "rollback")
		if !stopped {
			t.Fatal("auto-restart provisional unit was not stopped during rollback")
		}
		dir, env, q := b.paths(id)
		for _, p := range []string{dir, env, q, e.Record.Storage.DataPath} {
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Fatal("provisional resource survived", p, err)
			}
		}
	})
	t.Run("failed-unit", func(t *testing.T) {
		f, r := newProvisionalSetupFixture(t, false)
		b := f.backend
		e := setupActions(t, r, "validate", "apply")
		id := e.Record.Runtime.ID
		dir, env, q := b.paths(id)
		f.states[id] = "failed"
		resetFailed := false
		base := b.command
		b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
			if cmd == "systemctl" && slices.Equal(args, []string{"reset-failed", "--", "minecraft-" + id + ".service"}) {
				if _, err := os.Lstat(q); err != nil {
					t.Fatal("reset-failed ran after quadlet removal", err)
				}
				resetFailed = true
			}
			return base(ctx, cmd, args...)
		}
		setupActions(t, r, "rollback")
		if !resetFailed || f.states[id] != "inactive" {
			t.Fatal("failed provisional unit was not reset before unload", resetFailed, f.states[id])
		}
		for _, p := range []string{dir, env, q, e.Record.Storage.DataPath} {
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Fatal("provisional resource survived", p, err)
			}
		}
	})
}
