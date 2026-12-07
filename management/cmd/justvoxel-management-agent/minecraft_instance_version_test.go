package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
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

func publicationFixtureBytes(t *testing.T, b *instanceRuntimeBackend, path string) []byte {
	t.Helper()
	data, err := b.readPrivate(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func commitPublicationFixture(t *testing.T, b *instanceRuntimeBackend, record instanceRuntimeRecord, environment, quadlet []byte) instanceRuntimeRecord {
	t.Helper()
	dir, envPath, quadletPath := b.paths(record.Runtime.ID)
	if err := b.writePrivate(envPath, environment, true); err != nil {
		t.Fatal(err)
	}
	if err := b.writePrivate(quadletPath, quadlet, true); err != nil {
		t.Fatal(err)
	}
	record.EnvironmentSHA256, record.QuadletSHA256 = instanceHash(environment), instanceHash(quadlet)
	if err := b.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
		t.Fatal(err)
	}
	return record
}

func TestContainerPublicationPreservesLegacyCommittedRuntime(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("the appliance publication command requires root")
	}
	pinned := "sha256:" + strings.Repeat("a", 64)
	selected := "sha256:" + strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, software, version, digest string
		running, network                bool
	}{
		{"Bedrock stopped and unpinned image", "bedrock", "1.26.66.1", "", false, false},
		{"Bedrock running and pinned image", "bedrock", "1.26.66.1", pinned, true, false},
		{"Java stopped and pinned image", "paper", "1.21.4", pinned, false, false},
		{"Java running and unpinned image", "paper", "1.21.4", "", true, false},
		{"Java Network member", "paper", "1.21.4", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var f *instanceActivationFixture
			var before instanceRuntimeRecord
			if tc.network {
				var config minecraftNetworkConfig
				f, config = networkTransactionFixture(t)
				records, err := f.backend.records()
				if err != nil {
					t.Fatal(err)
				}
				before, err = f.backend.readRecord(f.configs[0].ID)
				if err != nil {
					t.Fatal(err)
				}
				next := before
				next.Runtime.StartOnBoot = false
				if err := f.backend.apply(ctx, before, instanceReplaceRecord(records, next), f.snapshot); err != nil {
					t.Fatal(err)
				}
				if err := networkApply(ctx, f.backend, config); err != nil {
					t.Fatal(err)
				}
				before, err = f.backend.readRecord(f.configs[0].ID)
				if err != nil || !before.NetworkMember || before.Runtime.StartOnBoot {
					t.Fatal("missing committed Network membership", err)
				}
				oldBackend := instanceRuntimes
				instanceRuntimes = f.backend
				t.Cleanup(func() { instanceRuntimes = oldBackend })
			} else {
				f, before = newContainerPublicationFixture(t, tc.software, tc.version, tc.digest)
			}
			id := before.Runtime.ID
			active, container := "inactive", ""
			if tc.running {
				active, container = "active", "running"
			}
			f.states[id], f.containers[id] = active, container
			_, envPath, quadletPath := f.backend.paths(id)
			currentEnv := publicationFixtureBytes(t, f.backend, envPath)
			currentQuadlet := publicationFixtureBytes(t, f.backend, quadletPath)
			var legacyEnv []byte
			if tc.software == "bedrock" {
				legacyEnv = bytes.ReplaceAll(currentEnv, []byte("ENABLE_LAN_VISIBILITY=false\n"), []byte("ENABLE_LAN_VISIBILITY=FALSE\n"))
				legacyEnv = bytes.ReplaceAll(legacyEnv, []byte("ALLOW_LIST=false\n"), []byte("ALLOW_LIST=FALSE\n"))
				if !bytes.Contains(legacyEnv, []byte("ENABLE_LAN_VISIBILITY=FALSE\nALLOW_LIST=FALSE\n")) ||
					!bytes.Contains(bedrockEnvironment(before.Runtime), []byte("ENABLE_LAN_VISIBILITY=false\nALLOW_LIST=false\n")) {
					t.Fatal("fixture does not represent the historical Bedrock values")
				}
			} else {
				legacyEnv = append(bytes.Clone(currentEnv), []byte("# Older committed environment settings\n")...)
			}
			oldImage := instanceRuntimeImage(before.Runtime)
			legacyQuadlet := bytes.Replace(currentQuadlet, []byte("Image="+oldImage+"\n"), []byte("  Image = "+oldImage+" \n"), 1)
			legacyQuadlet = append(legacyQuadlet, []byte("# Older committed Quadlet settings\n")...)
			if tc.software != "bedrock" {
				before.PreferredVersionPolicy = "recommended"
			}
			before = commitPublicationFixture(t, f.backend, before, legacyEnv, legacyQuadlet)
			f.snapshot.TemplateRoot = filepath.Join(f.snapshot.TemplateRoot, "unavailable")
			siblingID := f.configs[1].ID
			sibling, err := f.backend.readRecord(siblingID)
			if err != nil {
				t.Fatal(err)
			}
			wantQuadlet := legacyQuadlet
			dryRuns := 0
			base := f.backend.command
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if command == "podman" && len(args) == 5 && args[0] == "image" && args[1] == "inspect" {
					repo, _, _ := strings.Cut(oldImage, "@")
					repo, _, _ = strings.Cut(repo, ":")
					for _, digest := range []string{pinned, selected} {
						if args[2] == repo+"@"+digest && args[4] == "{{.Digest}}" {
							return []byte(digest), nil
						}
					}
					t.Fatal("unexpected image inspect", args)
				}
				if command == "env" {
					dryRuns++
					path := strings.TrimPrefix(args[0], "QUADLET_UNIT_DIRS=")
					if !bytes.Equal(publicationFixtureBytes(t, f.backend, filepath.Join(path, id+".env")), legacyEnv) ||
						!bytes.Equal(publicationFixtureBytes(t, f.backend, filepath.Join(path, "minecraft-"+id+".container")), wantQuadlet) {
						t.Fatal("dry run received different bytes from the intended publication")
					}
					if tc.network {
						name := minecraftNetworkName + ".network"
						if !bytes.Equal(publicationFixtureBytes(t, f.backend, filepath.Join(path, name)), publicationFixtureBytes(t, f.backend, filepath.Join(f.backend.quadlets, name))) {
							t.Fatal("dry run omitted the committed Network Quadlet")
						}
					}
				}
				return base(ctx, command, args...)
			}
			publish := func(digest string) error {
				next := before.Runtime
				next.ImageDigest = digest
				wantQuadlet = bytes.Replace(legacyQuadlet, []byte(oldImage), []byte(instanceRuntimeImage(next)), 1)
				return instanceVersionCommand(ctx, []string{"instance-container-publish", id, digest})
			}
			verify := func(digest string, quadlet []byte) {
				t.Helper()
				r, err := f.backend.readRecord(id)
				expected := before
				expected.Runtime.ImageDigest, expected.QuadletSHA256 = digest, instanceHash(quadlet)
				if err != nil || !reflect.DeepEqual(r, expected) || f.backend.verifyLive(r) != nil ||
					!bytes.Equal(publicationFixtureBytes(t, f.backend, envPath), legacyEnv) ||
					!bytes.Equal(publicationFixtureBytes(t, f.backend, quadletPath), quadlet) {
					t.Fatal("committed runtime differs from the authorized image change", err)
				}
				if r, err := f.backend.readRecord(siblingID); err != nil || !reflect.DeepEqual(r, sibling) || f.backend.verifyLive(r) != nil ||
					f.states[id] != active || f.containers[id] != container {
					t.Fatal("publication changed the sibling or selected lifecycle", err)
				}
			}
			if err := publish(selected); err != nil {
				t.Fatal(err)
			}
			verify(selected, wantQuadlet)
			if err := publish(before.Runtime.ImageDigest); err != nil {
				t.Fatal(err)
			}
			verify(before.Runtime.ImageDigest, legacyQuadlet)
			f.failReload = 2
			if err := publish(selected); err != errContainerPublishApply {
				t.Fatal("injected publication failure was not reported", err)
			}
			if pending, err := f.backend.pending(id); err != nil || !pending {
				t.Fatal("failed rollback lost recovery evidence", err)
			}
			if err := publish(before.Runtime.ImageDigest); err != nil {
				t.Fatal("recovery and restoration failed", err)
			}
			verify(before.Runtime.ImageDigest, legacyQuadlet)
			if dryRuns != 4 {
				t.Fatal("publication bypassed candidate validation", dryRuns)
			}
		})
	}
}

func TestContainerPublicationRejectsUnsafeCommittedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"missing image", errContainerPublishDirective},
		{"duplicate image", errContainerPublishDirective},
		{"wrong image section", errContainerPublishDirective},
		{"malformed image", errContainerPublishDirective},
		{"continued image", errContainerPublishDirective},
		{"incorrect previous reference", errContainerPublishDirective},
		{"corrupted Quadlet", errContainerPublishRuntime},
		{"invalid record", errContainerPublishRecord},
		{"failed snapshot", errContainerPublishSnapshot},
		{"corrupted sibling", errContainerPublishInventory},
		{"pending transaction", errContainerPublishRecovery},
		{"storage unavailable", errContainerPublishStorage},
		{"queued job", errContainerPublishLifecycle},
		{"untracked running container", errContainerPublishLifecycle},
		{"candidate rejected", errContainerPublishCandidate},
		{"staged bytes changed", errContainerPublishCandidate},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, record := newContainerPublicationFixture(t, "paper", "1.21.4", "")
			b, id := f.backend, record.Runtime.ID
			dir, envPath, quadletPath := b.paths(id)
			configPath := filepath.Join(dir, "config.json")
			env := publicationFixtureBytes(t, b, envPath)
			quadlet := publicationFixtureBytes(t, b, quadletPath)
			image := "Image=" + instanceRuntimeImage(record.Runtime) + "\n"
			var replacement string
			changeImage := true
			switch tc.name {
			case "missing image":
				replacement = ""
			case "duplicate image":
				replacement = image + " Image = " + instanceRuntimeImage(record.Runtime) + "\n"
			case "wrong image section":
				quadlet = bytes.Replace(quadlet, []byte("[Service]\n"), []byte("[Service]\n"+image), 1)
				replacement = image
			case "malformed image":
				replacement = "Image " + instanceRuntimeImage(record.Runtime) + "\n"
			case "continued image":
				replacement = "Image=\\\n " + instanceRuntimeImage(record.Runtime) + "\n"
			case "incorrect previous reference":
				replacement = "Image=docker.io/itzg/minecraft-server:other\n"
			default:
				changeImage = false
			}
			if changeImage {
				quadlet = bytes.Replace(quadlet, []byte(image), []byte(replacement), 1)
				record = commitPublicationFixture(t, b, record, env, quadlet)
			}
			switch tc.name {
			case "corrupted Quadlet":
				quadlet = append(quadlet, []byte("# Uncommitted setting\n")...)
				if err := b.writePrivate(quadletPath, quadlet, true); err != nil {
					t.Fatal(err)
				}
			case "invalid record":
				record.Runtime.ID = f.configs[1].ID
				if err := b.writeJSON(configPath, record, true); err != nil {
					t.Fatal(err)
				}
			case "failed snapshot":
				b.snapshot = func(context.Context) (minecraftInstanceRuntimeContext, uint32, uint32, error) {
					return minecraftInstanceRuntimeContext{}, 0, 0, errors.New("private snapshot failure")
				}
			case "corrupted sibling":
				_, siblingEnv, _ := b.paths(f.configs[1].ID)
				if err := b.writePrivate(siblingEnv, []byte("private inconsistent sibling"), true); err != nil {
					t.Fatal(err)
				}
			case "pending transaction":
				if err := b.writePrivate(filepath.Join(dir, "pending.json"), []byte("{}"), false); err != nil {
					t.Fatal(err)
				}
			case "storage unavailable":
				f.failMount = true
			case "untracked running container":
				f.states[id] = "inactive"
			}
			digest := "sha256:" + strings.Repeat("b", 64)
			base := b.command
			b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if command == "podman" && len(args) == 5 && args[0] == "image" {
					return []byte(digest), nil
				}
				if tc.name == "queued job" && command == "systemctl" && args[0] == "show" {
					return []byte("LoadState=loaded\nActiveState=active\nSubState=running\nJob=9\n"), nil
				}
				if command == "env" {
					if tc.name == "candidate rejected" {
						return nil, errors.New("private generator failure")
					}
					if tc.name == "staged bytes changed" {
						path := strings.TrimPrefix(args[0], "QUADLET_UNIT_DIRS=")
						if err := b.writePrivate(filepath.Join(path, "minecraft-"+id+".container"), []byte("# Tampered after validation\n"), true); err != nil {
							t.Fatal(err)
						}
					}
				}
				return base(ctx, command, args...)
			}
			config := publicationFixtureBytes(t, b, configPath)
			f.calls = nil
			if err := instanceVersionCommand(context.Background(), []string{"instance-container-publish", id, digest}); err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if !bytes.Equal(publicationFixtureBytes(t, b, configPath), config) ||
				!bytes.Equal(publicationFixtureBytes(t, b, envPath), env) || !bytes.Equal(publicationFixtureBytes(t, b, quadletPath), quadlet) {
				t.Fatal("refused publication changed committed files")
			}
			if pending, err := b.pending(id); err != nil || pending != (tc.name == "pending transaction") {
				t.Fatal("refused publication changed recovery state", err)
			}
			for _, call := range f.calls {
				if strings.HasPrefix(call, "systemctl daemon-reload") {
					t.Fatal("refused publication reached the transaction")
				}
			}
		})
	}
}

func TestLegacyBedrockBooleanMigration(t *testing.T) {
	for _, name := range []string{"stopped", "running", "queued", "duplicate", "missing", "mixed case", "continued value", "corrupted", "rollback", "recovery", "operator", "maintenance held"} {
		t.Run(name, func(t *testing.T) {
			f, record := newContainerPublicationFixture(t, "bedrock", "1.26.66.1", "")
			b, id := f.backend, record.Runtime.ID
			dir, envPath, quadletPath := b.paths(id)
			configPath := filepath.Join(dir, "config.json")
			f.states[id], f.containers[id] = "inactive", ""
			if name == "running" {
				f.states[id], f.containers[id] = "active", "running"
			}
			original := append(publicationFixtureBytes(t, b, envPath), []byte("# Other settings\nUNRELATED=\"keep this value\"\r\n")...)
			legacy := bytes.Replace(original, []byte("ENABLE_LAN_VISIBILITY=false\n"), []byte("ENABLE_LAN_VISIBILITY=FALSE\n"), 1)
			legacy = bytes.Replace(legacy, []byte("ALLOW_LIST=false\n"), []byte("ALLOW_LIST=FALSE\n"), 1)
			switch name {
			case "duplicate":
				legacy = append(legacy, []byte("ALLOW_LIST = FALSE\n")...)
			case "missing":
				legacy = bytes.Replace(legacy, []byte("ALLOW_LIST=FALSE\n"), nil, 1)
			case "mixed case":
				legacy = bytes.Replace(legacy, []byte("ALLOW_LIST=FALSE"), []byte("ALLOW_LIST=false"), 1)
			case "continued value":
				legacy = bytes.Replace(legacy, []byte("ALLOW_LIST=FALSE"), []byte("OTHER=\\\nALLOW_LIST=FALSE"), 1)
			}
			quadlet := append(publicationFixtureBytes(t, b, quadletPath), []byte("# Keep this Quadlet byte for byte\n")...)
			record = commitPublicationFixture(t, b, record, legacy, quadlet)
			if name == "corrupted" {
				legacy = append(legacy, []byte("# Unexpected mutation\n")...)
				if err := b.writePrivate(envPath, legacy, true); err != nil {
					t.Fatal(err)
				}
			}
			oldLock := pluginRuntimeLockPath
			pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
			t.Cleanup(func() { pluginRuntimeLockPath = oldLock })
			role := roleAdministrator
			if name == "operator" {
				role = roleOperator
			}
			s := roleServerForTest(role)
			s.operations = openTestOperationStore(t)
			mux := http.NewServeMux()
			registerInstanceRuntimeRoutes(mux, s)
			request := func(action string) *httptest.ResponseRecorder {
				rr := httptest.NewRecorder()
				mux.ServeHTTP(rr, authorizedRequest("POST", "/v1/minecraft/instances/"+id+"/"+action, `{}`))
				return rr
			}
			base := b.command
			validated := 0
			b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if name == "queued" && command == "systemctl" && args[0] == "show" {
					return []byte("LoadState=loaded\nActiveState=inactive\nSubState=dead\nJob=9\n"), nil
				}
				if command == "env" {
					validated++
					path := strings.TrimPrefix(args[0], "QUADLET_UNIT_DIRS=")
					if !bytes.Equal(publicationFixtureBytes(t, b, filepath.Join(path, id+".env")), original) ||
						!bytes.Equal(publicationFixtureBytes(t, b, filepath.Join(path, "minecraft-"+id+".container")), quadlet) {
						t.Fatal("migration did not stage the exact authorized bytes")
					}
				}
				return base(ctx, command, args...)
			}
			if name == "rollback" {
				f.failReload = 1
			}
			if name == "recovery" {
				f.failReload = 2
			}
			if name == "maintenance held" {
				lock, err := acquirePluginMaintenanceLock()
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			before := publicationFixtureBytes(t, b, configPath)
			rr := request("activate")
			if name == "stopped" {
				if rr.Code != http.StatusOK || validated != 1 {
					t.Fatal("migration did not publish", rr.Code, rr.Body.String())
				}
				expected := record
				expected.EnvironmentSHA256 = instanceHash(original)
				after, err := b.readRecord(id)
				if err != nil || !reflect.DeepEqual(after, expected) || b.verifyLive(after) != nil ||
					!bytes.Equal(publicationFixtureBytes(t, b, envPath), original) {
					t.Fatal("migration changed unrelated runtime settings", err)
				}
				if rr := request("activate"); rr.Code != http.StatusOK || validated != 1 {
					t.Fatal("reapplying the migrated settings was not a no-op", rr.Code, rr.Body.String())
				}
			} else {
				if rr.Code < 400 {
					t.Fatal("unsafe or failed migration reported success", rr.Code, rr.Body.String())
				}
				if name == "recovery" {
					if pending, err := b.pending(id); err != nil || !pending {
						t.Fatal("failed rollback lost migration evidence", err)
					}
					if err := instanceVersionCommand(context.Background(), []string{"instance-container-publish", id, ""}); err != errContainerPublishRecovery {
						t.Fatal("container publication tried to recover a pending configuration migration", err)
					}
					if rr := request("recover"); rr.Code != http.StatusOK {
						t.Fatal("existing recovery did not restore the legacy runtime", rr.Code, rr.Body.String())
					}
				}
				wantValidation := 0
				if name == "rollback" || name == "recovery" {
					wantValidation = 1
				}
				if validated != wantValidation || !bytes.Equal(publicationFixtureBytes(t, b, configPath), before) ||
					!bytes.Equal(publicationFixtureBytes(t, b, envPath), legacy) {
					t.Fatal("failed migration changed or failed to restore the prior runtime")
				}
			}
			if pending, err := b.pending(id); err != nil || pending || !bytes.Equal(publicationFixtureBytes(t, b, quadletPath), quadlet) {
				t.Fatal("migration changed the Quadlet or left a pending transaction", err)
			}
		})
	}
}

func legacyBedrockFixtureEnvironment(environment []byte) []byte {
	environment = bytes.Replace(environment, []byte("ENABLE_LAN_VISIBILITY=false\n"), []byte("ENABLE_LAN_VISIBILITY=FALSE\n"), 1)
	return bytes.Replace(environment, []byte("ALLOW_LIST=false\n"), []byte("ALLOW_LIST=FALSE\n"), 1)
}

func TestBedrockStartupRepairsCommittedEnvironment(t *testing.T) {
	for _, scenario := range []string{"start", "failed start", "lowercase", "restart", "boot", "boot lowercase with lock held", "boot lock busy", "boot pending", "boot live container", "boot after ExecStartPre"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			f, record := newContainerPublicationFixture(t, "bedrock", "1.26.66.1", "")
			b, id := f.backend, record.Runtime.ID
			dir, envPath, quadletPath := b.paths(id)
			configPath := filepath.Join(dir, "config.json")
			f.states[id], f.containers[id] = "inactive", ""
			boot := strings.HasPrefix(scenario, "boot")
			lowercase := strings.Contains(scenario, "lowercase")
			if boot {
				record.Runtime.StartOnBoot = false
			}
			correct := append(publicationFixtureBytes(t, b, envPath), []byte("# Keep unrelated settings\r\nCUSTOM_VALUE=\"FALSE\"\r\n")...)
			input := correct
			if !lowercase {
				input = legacyBedrockFixtureEnvironment(correct)
			}
			quadlet := publicationFixtureBytes(t, b, quadletPath)
			if boot {
				quadlet = []byte(instanceQuadletWithoutBoot(quadlet) + "\n# Start on Boot disabled; service remains manually startable.\n")
			}
			record = commitPublicationFixture(t, b, record, input, quadlet)
			if boot {
				next := record
				next.Runtime.StartOnBoot = true
				records, err := b.records()
				if err != nil {
					t.Fatal(err)
				}
				if err = b.apply(ctx, record, instanceReplaceRecord(records, next), f.snapshot); err != nil {
					t.Fatal(err)
				}
				record, err = b.readRecord(id)
				if err != nil || !record.Runtime.StartOnBoot || !bytes.Equal(publicationFixtureBytes(t, b, envPath), input) {
					t.Fatal("setting Start on Boot changed the committed environment", err)
				}
				quadlet = publicationFixtureBytes(t, b, quadletPath)
			}
			beforeConfig := publicationFixtureBytes(t, b, configPath)
			beforeEnv, err := os.Stat(envPath)
			if err != nil {
				t.Fatal(err)
			}
			oldLock := pluginRuntimeLockPath
			pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
			t.Cleanup(func() { pluginRuntimeLockPath = oldLock })

			base := b.command
			starts, stops, dryRuns := 0, 0, 0
			b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				switch {
				case boot && command == "systemctl" && args[0] == "show" && args[len(args)-1] == "minecraft-"+id+".service":
					substate := "start-pre"
					if scenario == "boot after ExecStartPre" {
						substate = "start"
					}
					return []byte("LoadState=loaded\nActiveState=activating\nSubState=" + substate + "\nJob=3\n"), nil
				case boot && command == "systemctl" && args[0] != "show":
					t.Fatal("ExecStartPre attempted systemd lifecycle changes", args)
				case command == "systemctl" && args[0] == "--no-block" && args[1] == "start":
					starts++
					current, err := b.readRecord(id)
					if err != nil || b.verifyLive(current) != nil || !bytes.Equal(publicationFixtureBytes(t, b, envPath), correct) {
						t.Fatal("systemd start was queued before the repair committed", err)
					}
				case command == "podman" && args[0] == "logs":
					return []byte("There are 1/1 players online"), nil
				case command == "podman" && args[0] == "exec":
					if len(args) != 6 || !reflect.DeepEqual(args[:5], bedrockConsoleFixturePrefix(record.Runtime)) {
						t.Fatal("unexpected Bedrock console identity", args)
					}
					if args[5] == "stop" {
						stops++
					}
					if !bytes.Equal(publicationFixtureBytes(t, b, envPath), input) {
						t.Fatal("running Bedrock environment was modified")
					}
					return nil, nil
				case command == "env":
					dryRuns++
					lock, err := acquirePluginRuntimeLock()
					if err == nil {
						lock.Close()
						t.Fatal("repair staged files without maintenance ownership")
					}
					if !errors.Is(err, errPluginRuntimeLockBusy) || f.containers[id] == "running" {
						t.Fatal("repair did not require maintenance and a quiescent container", err)
					}
				}
				return base(ctx, command, args...)
			}
			if !boot || lowercase || scenario == "boot lock busy" {
				lock, err := acquirePluginRuntimeLock()
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			switch scenario {
			case "boot pending":
				if err := b.writeJSON(filepath.Join(dir, "pending.json"), struct{}{}, false); err != nil {
					t.Fatal(err)
				}
			case "boot live container", "restart":
				f.states[id], f.containers[id] = "active", "running"
			case "failed start":
				f.states[id], f.containers[id] = "failed", "exited"
			}

			switch {
			case boot:
				err = b.repairBedrockAtStartPre(ctx, id)
			case scenario == "restart":
				var confirmation *instancePlayersConfirmation
				if err = b.publicActionWithWarnings(ctx, id, "restart", false); !errors.As(err, &confirmation) ||
					starts != 0 || stops != 0 || dryRuns != 0 || !bytes.Equal(publicationFixtureBytes(t, b, envPath), input) {
					t.Fatal("restart bypassed player confirmation", err)
				}
				err = b.publicActionWithWarnings(ctx, id, "restart", true)
			default:
				err = b.publicActionWithWarnings(ctx, id, "start", true)
			}
			if boot && scenario != "boot" && !lowercase {
				if err == nil || starts != 0 || dryRuns != 0 || !bytes.Equal(publicationFixtureBytes(t, b, configPath), beforeConfig) ||
					!bytes.Equal(publicationFixtureBytes(t, b, envPath), input) {
					t.Fatal("unsafe boot repair changed committed state", err)
				}
				return
			}
			if err != nil || (!boot && starts != 1) || (scenario == "restart" && stops != 1) {
				t.Fatal("Bedrock lifecycle did not complete", err, starts, stops)
			}
			if lowercase {
				afterEnv, err := os.Stat(envPath)
				if err != nil || !os.SameFile(beforeEnv, afterEnv) || dryRuns != 0 ||
					!bytes.Equal(publicationFixtureBytes(t, b, configPath), beforeConfig) {
					t.Fatal("compatible environment was rewritten", err)
				}
			} else if dryRuns != 1 {
				t.Fatal("legacy repair did not use the activation transaction", dryRuns)
			}
			record.EnvironmentSHA256 = instanceHash(correct)
			current, err := b.readRecord(id)
			if err != nil || !reflect.DeepEqual(record, current) || b.verifyLive(current) != nil ||
				!bytes.Equal(publicationFixtureBytes(t, b, envPath), correct) || !bytes.Equal(publicationFixtureBytes(t, b, quadletPath), quadlet) {
				t.Fatal("startup changed unrelated committed runtime bytes", err)
			}
		})
	}
}

func TestStoppedBedrockContainerUpdateRepairsBeforeImagePublication(t *testing.T) {
	f, record := newContainerPublicationFixture(t, "bedrock", "1.26.66.1", "")
	b, id := f.backend, record.Runtime.ID
	_, envPath, quadletPath := b.paths(id)
	correct := append(publicationFixtureBytes(t, b, envPath), []byte("# Keep me\r\nCUSTOM_VALUE=\"unchanged\"\r\n")...)
	quadlet := publicationFixtureBytes(t, b, quadletPath)
	record = commitPublicationFixture(t, b, record, legacyBedrockFixtureEnvironment(correct), quadlet)
	ctx := context.Background()
	repair := []string{"instance-bedrock-repair-stopped", id}
	oldLock := pluginRuntimeLockPath
	pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
	t.Cleanup(func() { pluginRuntimeLockPath = oldLock })
	lock, err := acquirePluginRuntimeLock()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := instanceVersionCommand(ctx, repair); err == nil || !bytes.Equal(publicationFixtureBytes(t, b, envPath), legacyBedrockFixtureEnvironment(correct)) {
		t.Fatal("container update modified a running environment", err)
	}
	f.states[id], f.containers[id] = "inactive", ""
	if err := instanceVersionCommand(ctx, repair); err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("b", 64)
	base := b.command
	b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && args[0] == "image" {
			return []byte(digest), nil
		}
		return base(ctx, command, args...)
	}
	if err := instanceVersionCommand(ctx, []string{"instance-container-publish", id, digest}); err != nil {
		t.Fatal(err)
	}
	current, err := b.readRecord(id)
	if err != nil || current.Runtime.ImageDigest != digest || current.EnvironmentSHA256 != instanceHash(correct) ||
		current.QuadletSHA256 == record.QuadletSHA256 || b.verifyLive(current) != nil || !bytes.Equal(publicationFixtureBytes(t, b, envPath), correct) {
		t.Fatal("image publication lost the repaired commitment", err)
	}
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
