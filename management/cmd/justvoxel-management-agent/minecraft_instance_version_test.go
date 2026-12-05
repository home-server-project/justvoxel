package main

import (
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newContainerPublicationFixture(t *testing.T, software, version, digest string) (*instanceActivationFixture, instanceRuntimeRecord) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("the appliance publication command requires root")
	}
	f := newInstanceActivationFixture(t)
	f.backend.networkRoot = filepath.Join(filepath.Dir(f.backend.root), "network")
	c := f.configs[0]
	if software == "bedrock" {
		c = nativeBedrockFixture(c)
		c.MaxPlayers = 1
		tcp, first, last, err := allocateNativeBedrock([]instanceRuntimeRecord{{Runtime: f.configs[1]}}, c.MaxPlayers, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		c.BedrockTCPPort, c.BedrockUDPStart, c.BedrockUDPEnd = tcp, first, last
	}
	c.Version, c.VersionPolicy, c.ImageDigest = version, "pinned", digest
	dir, _, _ := f.backend.paths(c.ID)
	record, err := f.backend.readRecord(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	record.Runtime = c
	if err := f.backend.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
		t.Fatal(err)
	}
	f.activateBoth()
	record, err = f.backend.readRecord(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.states[c.ID], f.containers[c.ID] = "active", "running"
	oldBackend := instanceRuntimes
	instanceRuntimes = f.backend
	t.Cleanup(func() { instanceRuntimes = oldBackend })
	return f, record
}

func TestContainerPublicationCommandPreservesCommittedSelection(t *testing.T) {
	originalDigest := "sha256:" + strings.Repeat("a", 64)
	newDigest := "sha256:" + strings.Repeat("b", 64)
	for _, tt := range []struct {
		name, software, version, digest, repository string
	}{
		{"Bedrock with no previous digest", "bedrock", "1.26.66.1", "", "docker.io/itzg/minecraft-bedrock-server"},
		{"Bedrock with a previous digest", "bedrock", "1.26.66.1", originalDigest, "docker.io/itzg/minecraft-bedrock-server"},
		{"Three-component Bedrock", "bedrock", "1.26.66", originalDigest, "docker.io/itzg/minecraft-bedrock-server"},
		{"Java", "paper", "1.21.4", originalDigest, "docker.io/itzg/minecraft-server"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, previous := newContainerPublicationFixture(t, tt.software, tt.version, tt.digest)
			id := previous.Runtime.ID
			sibling, err := f.backend.readRecord(f.configs[1].ID)
			if err != nil {
				t.Fatal(err)
			}
			_, _, quadlet := f.backend.paths(id)
			originalCommand := f.backend.command
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if command == "podman" {
					for _, digest := range []string{newDigest, originalDigest} {
						if reflect.DeepEqual(args, []string{"image", "inspect", tt.repository + "@" + digest, "--format", "{{.Digest}}"}) {
							return []byte(digest), nil
						}
					}
				}
				return originalCommand(ctx, command, args...)
			}
			f.calls = nil
			for _, digest := range []string{newDigest, tt.digest} {
				if err := instanceVersionCommand(context.Background(), []string{"instance-container-publish", id, digest}); err != nil {
					t.Fatal(err)
				}
				image := tt.repository + ":stable"
				if digest != "" {
					image = tt.repository + "@" + digest
				}
				rendered, err := f.backend.readPrivate(quadlet)
				if err != nil || !strings.Contains(string(rendered), "\nImage="+image+"\n") {
					t.Fatal("wrong published image", err)
				}
				current, err := f.backend.readRecord(id)
				if err != nil || f.backend.verifyLive(current) != nil {
					t.Fatal("published runtime was not committed", err)
				}
				if digest == tt.digest && current.QuadletSHA256 != previous.QuadletSHA256 {
					t.Fatal("restoration did not recover the original Quadlet")
				}
				expected := previous
				expected.Runtime.ImageDigest, expected.QuadletSHA256 = digest, current.QuadletSHA256
				if !reflect.DeepEqual(current, expected) {
					t.Fatal("image publication changed unrelated runtime configuration")
				}
			}
			other, err := f.backend.readRecord(sibling.Runtime.ID)
			if err != nil || !reflect.DeepEqual(other, sibling) || f.states[id] != "active" || f.containers[id] != "running" {
				t.Fatal("image publication changed a sibling or the running process", err)
			}
			for _, call := range f.calls {
				if strings.Contains(call, "systemctl start") || strings.Contains(call, "systemctl stop") ||
					strings.Contains(call, "firewall-cmd") || strings.HasPrefix(call, instanceRuntimeHelper+" ") {
					t.Fatalf("unexpected image publication command %q", call)
				}
			}
		})
	}
}

func TestContainerPublicationCommandRejectsInvalidCommittedSelection(t *testing.T) {
	for _, tt := range []struct{ software, version, policy string }{
		{"bedrock", "1.26.66.1.2", "pinned"},
		{"bedrock", "1.26.66-preview", "pinned"},
		{"bedrock", "LATEST", "pinned"},
		{"bedrock", "1.26.66.1", "latest"},
		{"paper", "1.26.66.1", "pinned"},
	} {
		t.Run(tt.software+"/"+tt.version+"/"+tt.policy, func(t *testing.T) {
			version := "1.21.4"
			if tt.software == "bedrock" {
				version = "1.26.66.1"
			}
			f, record := newContainerPublicationFixture(t, tt.software, version, "")
			id := record.Runtime.ID
			dir, _, _ := f.backend.paths(id)
			config := filepath.Join(dir, "config.json")
			record.Runtime.Version, record.Runtime.VersionPolicy = tt.version, tt.policy
			if err := f.backend.writeJSON(config, record, true); err != nil {
				t.Fatal(err)
			}
			before, err := f.backend.readPrivate(config)
			if err != nil {
				t.Fatal(err)
			}
			digest := "sha256:" + strings.Repeat("b", 64)
			f.calls = nil
			if err := instanceVersionCommand(context.Background(), []string{"instance-container-publish", id, digest}); err != errContainerPublishVersion {
				t.Fatal("invalid committed version selection reached publication", err)
			}
			current, err := f.backend.readPrivate(config)
			if err != nil || !reflect.DeepEqual(current, before) || len(f.calls) != 0 {
				t.Fatal("invalid selection changed state or invoked an external command", err)
			}
		})
	}
}

func TestBedrockContainerPublicationCommandRecoversPendingWrite(t *testing.T) {
	f, previous := newContainerPublicationFixture(t, "bedrock", "1.26.66.1", "")
	id := previous.Runtime.ID
	digest := "sha256:" + strings.Repeat("b", 64)
	ctx := context.Background()
	for _, args := range [][]string{
		{"instance-container-publish", id, digest, "paper", "stable", "1.21.4", "pinned"},
		{"instance-container-publish", id, digest, "bedrock", "stable", "1.26.66", "pinned", "--migration", "fixture"},
		{"instance-version-publish", id, "paper", "stable", "1.21.4", "pinned", digest},
		{"instance-version-publish", id, "bedrock", "stable", "1.26.66", "pinned", digest},
	} {
		if err := instanceVersionCommand(ctx, args); err == nil {
			t.Fatal("container or unreviewed version command accepted conversion or migration")
		}
	}
	originalCommand := f.backend.command
	imageAvailable := false
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && reflect.DeepEqual(args, []string{"image", "inspect", "docker.io/itzg/minecraft-bedrock-server@" + digest, "--format", "{{.Digest}}"}) {
			if !imageAvailable {
				return []byte("private fixture output"), errors.New("private fixture error")
			}
			return []byte(digest), nil
		}
		return originalCommand(ctx, command, args...)
	}
	publish := []string{"instance-container-publish", id, digest}
	if err := instanceVersionCommand(ctx, publish); err != errContainerPublishImage {
		t.Fatal("image verification did not return the fixed diagnostic", err)
	}
	_, env, _ := f.backend.paths(id)
	committedEnv, err := f.backend.readPrivate(env)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.backend.writePrivate(env, []byte("private inconsistent runtime"), true); err != nil {
		t.Fatal(err)
	}
	if err := instanceVersionCommand(ctx, publish); err != errContainerPublishRuntime {
		t.Fatal("committed runtime verification did not return the fixed diagnostic", err)
	}
	if err := f.backend.writePrivate(env, committedEnv, true); err != nil {
		t.Fatal(err)
	}
	imageAvailable = true
	f.failReload = 2 // Fail both the new publication and its first rollback.
	if err := instanceVersionCommand(ctx, publish); err != errContainerPublishApply {
		t.Fatal("failed write did not report a publication failure", err)
	}
	if pending, err := f.backend.pending(id); err != nil || !pending {
		t.Fatal("failed rollback did not retain recovery evidence", err)
	}
	if err := instanceVersionCommand(ctx, []string{"instance-container-publish", id, previous.Runtime.ImageDigest}); err != nil {
		t.Fatal("previous image could not be restored through the publication command", err)
	}
	current, err := f.backend.readRecord(id)
	if err != nil || !reflect.DeepEqual(current, previous) || f.backend.verifyLive(current) != nil || f.states[id] != "active" {
		t.Fatal("recovery did not restore the committed running runtime", err)
	}
}

func TestContainerPublicationCLITrace(t *testing.T) {
	if os.Getenv("JUSTVOXEL_TEST_CONTAINER_PUBLICATION_CLI") == "1" {
		flag.CommandLine = flag.NewFlagSet("management-agent", flag.ExitOnError)
		os.Args = []string{"management-agent", "instance-container-publish", "jv-a1b2c3", "private fixture argument"}
		main()
		t.Fatal("invalid arguments did not fail production CLI")
	}
	trace, err := os.CreateTemp(t.TempDir(), "trace-")
	if err != nil {
		t.Fatal(err)
	}
	defer trace.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestContainerPublicationCLITrace$")
	cmd.Env = append(os.Environ(), "JUSTVOXEL_TEST_CONTAINER_PUBLICATION_CLI=1", "JV_OPERATION_TRACE_FD=3")
	cmd.ExtraFiles = []*os.File{trace}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), errContainerPublishArguments.Error()) ||
		strings.Contains(string(out), "private fixture") {
		t.Fatalf("unsanitized or unexpected CLI failure: %v %s", err, out)
	}
	data, err := os.ReadFile(trace.Name())
	if err != nil || string(data) != errContainerPublishArguments.Error()+"\n" {
		t.Fatalf("unexpected inherited trace: %v %q", err, data)
	}
}

func TestReviewedVersionPublicationChangesOnlySelectedInstance(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	records, err := f.backend.records()
	if err != nil {
		t.Fatal(err)
	}
	previous, err := f.backend.readRecord("jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := f.backend.readRecord("jv-d4e5f6")
	if err != nil {
		t.Fatal(err)
	}
	_, siblingEnv, siblingQuadlet := f.backend.paths(sibling.Runtime.ID)
	beforeEnv, _ := f.backend.readPrivate(siblingEnv)
	beforeQuadlet, _ := f.backend.readPrivate(siblingQuadlet)
	if err = os.WriteFile(filepath.Join(previous.Storage.DataPath, "level.dat"), []byte("existing world"), 0600); err != nil {
		t.Fatal(err)
	}
	next := previous
	next.Runtime.Version = "1.21.5"
	next.Runtime.ImageDigest = "sha256:" + strings.Repeat("a", 64)
	next.Runtime.VersionPolicy = "pinned"
	next.Runtime.Software = "purpur"
	if err = f.backend.applyVersion(context.Background(), previous, instanceReplaceRecord(records, next), f.snapshot, true); err != nil {
		t.Fatal(err)
	}
	current, err := f.backend.readRecord(previous.Runtime.ID)
	if err != nil || current.Runtime.Version != "1.21.5" || current.Runtime.Software != "purpur" {
		t.Fatal(current.Runtime.Version, err)
	}
	afterSibling, err := f.backend.readRecord(sibling.Runtime.ID)
	if err != nil || !reflect.DeepEqual(sibling, afterSibling) {
		t.Fatal("sibling record changed", err)
	}
	afterEnv, _ := f.backend.readPrivate(siblingEnv)
	afterQuadlet, _ := f.backend.readPrivate(siblingQuadlet)
	if !reflect.DeepEqual(beforeEnv, afterEnv) || !reflect.DeepEqual(beforeQuadlet, afterQuadlet) {
		t.Fatal("sibling runtime changed")
	}
	_, _, selectedQuadlet := f.backend.paths(current.Runtime.ID)
	selectedBytes, err := f.backend.readPrivate(selectedQuadlet)
	if err != nil || !strings.Contains(string(selectedBytes), "Image=docker.io/itzg/minecraft-server@"+next.Runtime.ImageDigest) {
		t.Fatal("selected image commitment missing", err)
	}
	if err = f.backend.verifyLive(current); err != nil {
		t.Fatal(err)
	}
}

func TestLiveWhitelistStateKeepsRunningServerAndSibling(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	old := f.backend.command
	whitelistCommands := []string{}
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && len(args) == 4 && args[0] == "exec" && args[1] == "minecraft-jv-a1b2c3" && args[2] == "rcon-cli" && (args[3] == "whitelist off" || args[3] == "whitelist on") {
			whitelistCommands = append(whitelistCommands, args[3])
			return []byte("Whitelist changed"), nil
		}
		return old(ctx, command, args...)
	}
	f.states["jv-a1b2c3"] = "active"
	f.containers["jv-a1b2c3"] = "running"
	previous, err := f.backend.readRecord("jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := f.backend.readRecord("jv-d4e5f6")
	if err != nil {
		t.Fatal(err)
	}
	records, err := f.backend.records()
	if err != nil {
		t.Fatal(err)
	}
	next := previous
	next.Runtime.Whitelist = false
	if err = f.backend.apply(context.Background(), previous, instanceReplaceRecord(records, next), f.snapshot); err != nil {
		t.Fatal(err)
	}
	current, err := f.backend.readRecord("jv-a1b2c3")
	if err != nil || current.Runtime.Whitelist || f.states["jv-a1b2c3"] != "active" || !reflect.DeepEqual(whitelistCommands, []string{"whitelist off"}) {
		t.Fatal("selected live whitelist state not preserved", err, whitelistCommands)
	}
	other, err := f.backend.readRecord("jv-d4e5f6")
	if err != nil || !reflect.DeepEqual(other, sibling) {
		t.Fatal("sibling changed", err)
	}
}

func TestVersionWorkerNeverRetagsOrRemovesSharedSiblingImages(t *testing.T) {
	source, err := os.ReadFile("../../../mjust/libexec/update-minecraft-backend")
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"podman tag ", "podman image rm "} {
		if strings.Contains(string(source), forbidden) {
			t.Fatal("shared image mutation", forbidden)
		}
	}
	if !strings.Contains(string(source), `image="${JV_MINECRAFT_IMAGE_REPO}@${remote_digest}"`) {
		t.Fatal("image pulls are not bound to reviewed digest")
	}
}

func TestContainerPublicationOnlyChangesSelectedDigestWhileRunning(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	f.states["jv-a1b2c3"] = "active"
	f.containers["jv-a1b2c3"] = "running"
	previous, err := f.backend.readRecord("jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	sibling, err := f.backend.readRecord("jv-d4e5f6")
	if err != nil {
		t.Fatal(err)
	}
	records, err := f.backend.records()
	if err != nil {
		t.Fatal(err)
	}
	next := previous
	next.Runtime.ImageDigest = "sha256:" + strings.Repeat("b", 64)
	originalCommand := f.backend.command
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && len(args) == 5 && args[0] == "image" && args[1] == "inspect" && args[4] == "{{.Digest}}" {
			return []byte(next.Runtime.ImageDigest), nil
		}
		return originalCommand(ctx, command, args...)
	}
	f.calls = nil
	if err = f.backend.applyVersion(context.Background(), previous, instanceReplaceRecord(records, next), f.snapshot, true, true); err != nil {
		t.Fatal(err)
	}
	after, err := f.backend.readRecord(previous.Runtime.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after.Runtime, next.Runtime) || after.EnvironmentSHA256 != previous.EnvironmentSHA256 || f.states[previous.Runtime.ID] != "active" {
		t.Fatal("image publication changed runtime or process")
	}
	other, err := f.backend.readRecord(sibling.Runtime.ID)
	if err != nil || !reflect.DeepEqual(other, sibling) {
		t.Fatal("sibling changed", err)
	}
	for _, call := range f.calls {
		for _, forbidden := range []string{"systemctl start", "systemctl stop", "firewall-cmd", " channel "} {
			if strings.Contains(call, forbidden) {
				t.Fatalf("image publication invoked %s", call)
			}
		}
	}
	// The same special path must never authorize adjacent configuration changes.
	next.Runtime.Version = "1.21.5"
	if err = f.backend.applyVersion(context.Background(), after, instanceReplaceRecord(records, next), f.snapshot, true, true); err == nil {
		t.Fatal("image-only publication changed the Minecraft version")
	}
}

func TestSwitchPreservedContentSurvivesContainerPublication(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("the appliance publication command requires root")
	}
	f := newInstanceActivationFixtureFor(t, "paper", "1.21.4")
	id := f.configs[0].ID
	before, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	before.Runtime.VersionPolicy = "pinned"
	before.Runtime.PreserveContent = true
	dir, _, _ := f.backend.paths(id)
	if err = f.backend.writeJSON(filepath.Join(dir, "config.json"), before, true); err != nil {
		t.Fatal(err)
	}
	if err = f.apply(id); err != nil {
		t.Fatal(err)
	}
	before, err = f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("b", 64)
	originalCommand := f.backend.command
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && reflect.DeepEqual(args, []string{"image", "inspect", "docker.io/itzg/minecraft-server@" + digest, "--format", "{{.Digest}}"}) {
			return []byte(digest), nil
		}
		return originalCommand(ctx, command, args...)
	}
	oldBackend := instanceRuntimes
	instanceRuntimes = f.backend
	t.Cleanup(func() { instanceRuntimes = oldBackend })
	t.Setenv("JUSTVOXEL_SWITCH_PRESERVE_CONTENT", "")
	if err = instanceVersionCommand(context.Background(), []string{"instance-container-publish", id, digest}); err != nil {
		t.Fatal("image-only publication rejected the existing preserve-content setting", err)
	}
	after, err := f.backend.readRecord(id)
	before.Runtime.ImageDigest = digest
	if err != nil || after.Runtime != before.Runtime || after.EnvironmentSHA256 != before.EnvironmentSHA256 {
		t.Fatal("image-only publication changed the preserved runtime configuration", err)
	}
}
