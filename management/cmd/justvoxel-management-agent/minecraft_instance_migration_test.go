package main

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestMigrationPortableDataCannotReplaceDestinationIdentityOrRuntimeOwnership(t *testing.T) {
	f := newInstanceActivationFixture(t)
	b := f.backend
	previous, err := b.readRecord(f.configs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, _ := b.paths(previous.Runtime.ID)
	config, err := b.readPrivate(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(previous.Storage.DataPath), 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := b.privateDirectory(filepath.Dir(previous.Storage.DataPath), true)
	if err != nil {
		t.Fatal(err)
	}
	parent.Close()
	tx := filepath.Join(filepath.Dir(previous.Storage.DataPath), ".justvoxel-import-test")
	d, err := b.privateDirectory(tx, true)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	evidence := map[string]any{"schema": 1, "instance_id": previous.Runtime.ID, "data_path": previous.Storage.DataPath, "transaction": tx, "config_identity": instanceHash(config), "data_identity": "1:2", "staged_identity": "verified", "source_identity": "sourceInstanceID=jv-d4e5f6", "was_running": true}
	if err = b.writeJSON(filepath.Join(tx, "evidence.json"), evidence, false); err != nil {
		t.Fatal(err)
	}
	portable := map[string]any{"instance_id": previous.Runtime.ID, "game_mode": "creative", "difficulty": "hard", "whitelist": false, "enforce_whitelist": false, "max_players": 25, "motd": "Imported server"}
	if err = b.writeJSON(filepath.Join(tx, "portable.json"), portable, false); err != nil {
		t.Fatal(err)
	}
	next, err := b.migrationPortableSettings(previous, tx)
	if err != nil {
		t.Fatal(err)
	}
	expected := previous
	expected.Runtime.GameMode = "creative"
	expected.Runtime.Difficulty = "hard"
	expected.Runtime.Whitelist = false
	expected.Runtime.EnforceWhitelist = false
	expected.Runtime.MaxPlayers = 25
	expected.Runtime.MOTD = "Imported server"
	if !reflect.DeepEqual(next, expected) {
		t.Fatal("portable source changed destination identity, ports, limits, storage, boot policy or runtime ownership")
	}
	for _, software := range []string{"fabric", "forge", "neoforge", "quilt"} {
		destination := previous
		destination.Runtime.Software = software
		destination.Runtime.BedrockEnabled = false
		destination.Runtime.ImageTag = "java21"
		destination.Runtime.Version = "1.21.3"
		destination.Runtime.LoaderVersion = "1.2.1"
		portable["source_software"], portable["version"], portable["loader_version"] = software, "1.21.2", "1.2.3"
		if err = b.writeJSON(filepath.Join(tx, "portable.json"), portable, true); err != nil {
			t.Fatal(err)
		}
		next, err := b.migrationPortableSettings(destination, tx)
		if err != nil || next.Runtime.Version != "1.21.2" || next.Runtime.LoaderVersion != "1.2.3" || next.Runtime.VersionPolicy != "pinned" {
			t.Fatalf("%s reviewed release lost: %v", software, err)
		}
	}
	for _, software := range []string{"fabric", "neoforge"} {
		destination := previous
		destination.Runtime.Software, destination.Runtime.ImageTag = software, "java21"
		destination.Runtime.BedrockEnabled, destination.Runtime.BedrockPort = false, 0
		portable["source_software"], portable["version"], portable["loader_version"] = software, "1.21.2", "1.2.3"
		portable["bedrock_enabled"], portable["bedrock_port"] = true, 19333
		if err := b.writeJSON(filepath.Join(tx, "portable.json"), portable, true); err != nil {
			t.Fatal(err)
		}
		imported, err := b.migrationPortableSettings(destination, tx)
		if err != nil || !imported.Runtime.BedrockEnabled || imported.Runtime.BedrockPort != 19333 ||
			imported.Runtime.PreserveContent || imported.Storage != previous.Storage ||
			imported.Runtime.JavaPort != previous.Runtime.JavaPort {
			t.Fatalf("%s native cross-play publication lost reviewed settings: %v", software, err)
		}
		files, err := b.render(f.snapshot, []instanceRuntimeRecord{imported})
		if err != nil || len(files) != 1 {
			t.Fatalf("%s native runtime could not be rendered: %v", software, err)
		}
		for _, directive := range []string{"PublishPort=19333:19132/tcp", "PublishPort=19333:19132/udp"} {
			if !strings.Contains(string(files[0].Quadlet), directive) {
				t.Fatalf("%s missing %s", software, directive)
			}
		}
		if !strings.Contains(string(files[0].Environment), "ONLINE_MODE=TRUE\n") {
			t.Fatalf("%s imported runtime does not authenticate Java players", software)
		}
		if !instanceRuleForRuntime(instanceFirewallRule{Port: 19333, Protocol: "tcp"}, imported.Runtime) ||
			!instanceRuleForRuntime(instanceFirewallRule{Port: 19333, Protocol: "udp"}, imported.Runtime) {
			t.Fatalf("%s runtime does not own expected cross-play firewall ports", software)
		}
		portable["bedrock_enabled"], portable["bedrock_port"] = false, 0
		if err := b.writeJSON(filepath.Join(tx, "portable.json"), portable, true); err != nil {
			t.Fatal(err)
		}
		disabled, err := b.migrationPortableSettings(imported, tx)
		if err != nil || disabled.Runtime.BedrockEnabled || disabled.Runtime.BedrockPort != 0 {
			t.Fatalf("%s disabled preference was lost: %v", software, err)
		}
		delete(portable, "bedrock_enabled")
		delete(portable, "bedrock_port")
	}
	destination := previous
	destination.Runtime.Software, destination.Runtime.PufferfishBuild = "pufferfish", 38
	portable["source_software"], portable["version"], portable["loader_version"], portable["pufferfish_build"] = "pufferfish", "1.21.10", "", 39
	if err = b.writeJSON(filepath.Join(tx, "portable.json"), portable, true); err != nil {
		t.Fatal(err)
	}
	next, err = b.migrationPortableSettings(destination, tx)
	if err != nil || next.Runtime.PufferfishBuild != 39 {
		t.Fatal("native Pufferfish build lost", err)
	}
	portable["instance_id"] = "jv-d4e5f6"
	if err = b.writeJSON(filepath.Join(tx, "portable.json"), portable, true); err != nil {
		t.Fatal(err)
	}
	if _, err = b.migrationPortableSettings(previous, tx); err == nil {
		t.Fatal("archive source identity replaced selected destination")
	}
	delete(evidence, "instance_id")
	if err = b.writeJSON(filepath.Join(tx, "evidence.json"), evidence, true); err != nil {
		t.Fatal(err)
	}
	if _, err = b.migrationPortableSettings(previous, tx); err == nil {
		t.Fatal("missing durable identity was guessed")
	}
}

func TestMigrationPreflightLeavesRunningDestinationIntact(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("exercises root-only version commands")
	}
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	b := f.backend
	original := instanceRuntimes
	instanceRuntimes = b
	t.Cleanup(func() { instanceRuntimes = original })
	id := f.configs[0].ID
	previous, err := b.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, _ := b.paths(id)
	config, err := b.readPrivate(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	tx := filepath.Join(filepath.Dir(previous.Storage.DataPath), ".justvoxel-import-test")
	if err := os.Mkdir(tx, 0700); err != nil {
		t.Fatal(err)
	}
	world := filepath.Join(previous.Storage.DataPath, "level.dat")
	if err := os.WriteFile(world, []byte("destination"), 0600); err != nil {
		t.Fatal(err)
	}
	evidence := map[string]any{"schema": 1, "instance_id": id, "transaction": tx, "data_path": previous.Storage.DataPath, "config_identity": instanceHash(config)}
	if err := b.writeJSON(filepath.Join(tx, "evidence.json"), evidence, false); err != nil {
		t.Fatal(err)
	}
	c := previous.Runtime
	args := []string{"instance-version-migration-preflight", id, c.Software, c.ImageTag, "1.21.4", "pinned", c.ImageDigest, "--migration", tx}
	f.states[id], f.containers[id] = "active", "running"
	for _, ready := range []bool{false, true} {
		if ready {
			portable := map[string]any{"instance_id": id, "source_software": c.Software, "version": args[4], "game_mode": c.GameMode, "difficulty": c.Difficulty, "max_players": c.MaxPlayers, "motd": c.MOTD}
			if err := b.writeJSON(filepath.Join(tx, "portable.json"), portable, false); err != nil {
				t.Fatal(err)
			}
		}
		err := instanceVersionCommand(context.Background(), args)
		if (err == nil) != ready {
			t.Fatalf("portable settings ready=%t, preflight returned %v", ready, err)
		}
		after, err := b.readRecord(id)
		if err != nil || !reflect.DeepEqual(after, previous) || b.verifyLive(previous) != nil {
			t.Fatal("preflight changed the committed runtime", err)
		}
		data, err := os.ReadFile(world)
		if err != nil || string(data) != "destination" || f.states[id] != "active" || f.containers[id] != "running" {
			t.Fatal("preflight disrupted the destination", err)
		}
	}
}

func TestNativeMigrationPublicationVerifiesStagedAndLiveReceipts(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("exercises root-only version commands")
	}
	f := newInstanceActivationFixtureFor(t, "fabric", "1.21.4")
	b := f.backend
	ctx := context.Background()
	original := instanceRuntimes
	instanceRuntimes = b
	t.Cleanup(func() { instanceRuntimes = original })

	id := f.configs[0].ID
	previous, err := b.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, quadlet := b.paths(id)
	previous.Runtime.LoaderVersion = "0.16.14"
	previous.Runtime.VersionPolicy = "pinned"
	previous.Runtime.ImageTag = "java21"
	if err := b.writeJSON(filepath.Join(dir, "config.json"), previous, true); err != nil {
		t.Fatal(err)
	}
	f.activateBoth()
	previous, err = b.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}

	helpers, err := filepath.Abs("../../../mjust/libexec")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(helpers, "managed-crossplay-mod-ownership"))
	if err != nil {
		t.Fatal(err)
	}
	fixtureHelpers := t.TempDir()
	helper := filepath.Join(fixtureHelpers, "managed-crossplay-mod-ownership")
	write := func(path string, data []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, data, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(helper, []byte(strings.ReplaceAll(string(raw), "/usr/libexec/justvoxel/mjust", helpers)), 0700)
	migration, err := os.ReadFile(filepath.Join(helpers, "migration-common.sh"))
	if err != nil {
		t.Fatal(err)
	}
	migrationCommon := filepath.Join(fixtureHelpers, "migration-common.sh")
	write(migrationCommon, []byte(strings.ReplaceAll(string(migration), "/usr/libexec/justvoxel/mjust", fixtureHelpers)), 0600)
	runOwnership := func(ctx context.Context, args ...string) ([]byte, error) {
		out, err := exec.CommandContext(ctx, helper, args...).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("ownership helper: %w: %s", err, out)
		}
		return out, nil
	}
	b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == matrixCrossplayOwnershipHelper {
			return runOwnership(ctx, args...)
		}
		return f.command(ctx, command, args...)
	}

	data := previous.Storage.DataPath
	tx := filepath.Join(filepath.Dir(data), ".justvoxel-import-native")
	staged := filepath.Join(tx, "staged-server")
	if err := os.Mkdir(tx, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(staged, "mods"), 0700); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(tx, "destination-state")
	if err := os.Mkdir(snapshot, 0700); err != nil {
		t.Fatal(err)
	}
	config, err := b.readPrivate(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(snapshot, "config.json"), config, 0600)
	info, err := os.Stat(staged)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	port := instanceTestPort(t)
	c := previous.Runtime
	documents := map[string]any{
		"evidence.json": map[string]any{"schema": 1, "instance_id": id, "transaction": tx, "data_path": data,
			"config_identity": instanceHash(config), "staged_inode": fmt.Sprintf("%d:%d", st.Dev, st.Ino)},
		"portable.json": map[string]any{"instance_id": id, "source_software": c.Software, "version": c.Version,
			"loader_version": c.LoaderVersion, "game_mode": c.GameMode, "difficulty": c.Difficulty,
			"max_players": c.MaxPlayers, "motd": c.MOTD, "whitelist": c.Whitelist, "enforce_whitelist": c.EnforceWhitelist,
			"bedrock_enabled": true, "bedrock_port": port},
	}

	hashes := map[string]string{}
	for name, identity := range map[string]string{"Geyser-Fabric.jar": "geyser-fabric",
		"floodgate-fabric.jar": "floodgate", "fabric-api.jar": "fabric-api"} {
		var jar bytes.Buffer
		archive := zip.NewWriter(&jar)
		entry, err := archive.Create("fabric.mod.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = fmt.Fprintf(entry, `{"schemaVersion":1,"id":%q,"version":"1.0.0","depends":{"minecraft":%q,"fabricloader":%q}}`, identity, c.Version, c.LoaderVersion); err != nil {
			t.Fatal(err)
		}
		if err = archive.Close(); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(staged, "mods", name), jar.Bytes(), 0600)
		hashes[name] = instanceHash(jar.Bytes())
	}
	documents["crossplay-import.json"] = map[string]any{"platform": c.Software, "game": c.Version,
		"loader": c.LoaderVersion, "index": strings.Repeat("9", 64), "artifacts": hashes, "publishers": map[string]string{}}
	for name, value := range documents {
		if err := b.writeJSON(filepath.Join(tx, name), value, false); err != nil {
			t.Fatal(err)
		}
	}

	args := []string{"instance-version-migration-preflight", id, c.Software, c.ImageTag, c.Version, "pinned", c.ImageDigest, "--migration", tx}
	if err := instanceVersionCommand(ctx, args); err == nil {
		t.Fatal("preflight accepted missing staged ownership")
	}
	receipt := filepath.Join(dir, "crossplay-mods.json")
	if _, err := runOwnership(ctx, "native-record", c.Software, staged, receipt, tx, c.Version, c.LoaderVersion); err != nil {
		t.Fatal(err)
	}
	if err := instanceVersionCommand(ctx, args); err != nil {
		t.Fatal("preflight did not use the staged receipt", err)
	}
	if err := os.Rename(data, filepath.Join(tx, "previous-data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staged, data); err != nil {
		t.Fatal(err)
	}
	args[0] = "instance-version-publish"
	if err := instanceVersionCommand(ctx, args); err == nil {
		t.Fatal("publication accepted missing live ownership")
	}
	publish := exec.CommandContext(ctx, "bash", "-euo", "pipefail", "-c", `
		source "$1"
		JV_MIGRATION_INSTANCE_CONFIG="$2"
		jv_migration_publish_crossplay "$3"
	`, "migration-publish-crossplay", migrationCommon, filepath.Join(dir, "config.json"), filepath.Join(tx, "mod-ownership.json"))
	if out, err := publish.CombinedOutput(); err != nil {
		t.Fatalf("publish receipt: %v: %s", err, out)
	}
	if err := instanceVersionCommand(ctx, args); err != nil {
		t.Fatal("publication did not use live ownership", err)
	}
	after, err := b.readRecord(id)
	if err != nil || !after.Runtime.BedrockEnabled || after.Runtime.BedrockPort != port || after.Storage != previous.Storage {
		t.Fatal("reviewed destination configuration was not published", err)
	}
	definition, err := os.ReadFile(quadlet)
	if err != nil {
		t.Fatal(err)
	}
	for _, protocol := range []string{"tcp", "udp"} {
		rule := instanceFirewallRule{Zone: "public", Port: port, Permanent: true}
		if protocol == "udp" {
			rule.Protocol = protocol
		}
		if !strings.Contains(string(definition), fmt.Sprintf("PublishPort=%d:19132/%s", port, protocol)) ||
			!f.firewall[rule] || !instanceRuleContains(after.Firewall, rule) {
			t.Fatalf("missing %s publication or firewall ownership", protocol)
		}
	}
	if err := instanceVersionCommand(ctx, []string{"instance-version-migration-rollback", id, tx}); err != nil {
		t.Fatal("rollback could not recover the previous runtime", err)
	}
	restored, err := b.readRecord(id)
	if err != nil || !reflect.DeepEqual(restored, previous) || b.verifyLive(previous) != nil {
		t.Fatal("rollback did not restore the selected destination", err)
	}
	for rule := range f.firewall {
		if rule.Port == port {
			t.Fatal("rollback left a migration-owned firewall rule")
		}
	}
}
