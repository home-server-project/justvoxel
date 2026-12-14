package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPluginBatchFabricStartupRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, startup, stop string
		running             bool
	}{
		{name: "originally stopped", startup: "crash"},
		{name: "originally running", startup: "crash", running: true},
		{name: "container exits before systemd changes state", startup: "exited"},
		{name: "automatic restart reaches start-pre", startup: "restart pre"},
		{name: "failed restart cancellation", startup: "crash", stop: "refused"},
		{name: "unverified restart cancellation", startup: "crash", stop: "unverified"},
		{name: "slow healthy startup", startup: "slow"},
		{name: "newly ready with players", startup: "crash", stop: "players"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const game, unit, container = "26.4", "minecraft-" + batchTestInstance + ".service", "minecraft-" + batchTestInstance
			f, _ := curseForgeCatalogFixtureFor(t, "fabric", game, 10229673)
			f.active = tc.running
			oldExclusion := instanceRestoreExclusionPath
			instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
			t.Cleanup(func() { instanceRestoreExclusionPath = oldExclusion })

			dir := filepath.Join(f.data, "mods")
			manifest := pluginManifest{SchemaVersion: "v1", Artifacts: []pluginManifestEntry{}}
			for _, project := range []string{"earlier", "shared"} {
				version := project + "Release"
				filename := project + ".jar"
				addComponentRelease(t, f, "fabric", project, version, filename, project)
				release := f.versions[version]
				release.GameVersions = []string{game}
				f.versions[version] = release
				if err := os.WriteFile(filepath.Join(dir, filename), f.jars[filename], 0644); err != nil {
					t.Fatal(err)
				}
				entry := pluginManifestEntry{
					Target: "mods", Source: "Modrinth", ProjectID: project, VersionID: version, VersionNumber: release.Number,
					Filename: filename, SHA512: release.Files[0].Hashes.SHA512, PluginName: project, Requested: project == "earlier",
				}
				if project == "shared" {
					entry.RequiredBy = []string{"earlier"}
				}
				manifest.Artifacts = append(manifest.Artifacts, entry)
			}
			if committed, err := commitPluginManifest(f.data, nil, manifest); !committed || err != nil {
				t.Fatal("could not seed existing ownership", err)
			}
			_, previousManifest, err := readPluginManifest(f.data)
			if err != nil {
				t.Fatal(err)
			}
			addComponentRelease(t, f, "fabric", "yacl", "yaclRelease", "yacl.jar", "yet_another_config_lib")
			yacl := f.versions["yaclRelease"]
			yacl.GameVersions = []string{game}
			yacl.Dependencies = []pluginDependency{{ProjectID: "shared", VersionID: "sharedRelease", Type: "required"}}
			f.versions[yacl.ID] = yacl
			downloads := pluginDownloadClient.Transport
			pluginDownloadClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "cdn.modrinth.com" {
					if filepath.Base(r.URL.Path) != "yacl.jar" {
						t.Fatalf("unexpected Modrinth artifact %s", r.URL.Path)
					}
					raw := f.jars["yacl.jar"]
					return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(raw)), Body: io.NopCloser(bytes.NewReader(raw))}, nil
				}
				return downloads.RoundTrip(r)
			})

			id, reviewed := batchTestReview(t, f, []pluginBatchSelection{
				{pluginInstallRequest{"CurseForge", "10", "10229673"}, "mods"},
				{pluginInstallRequest{"Modrinth", "yacl", "yaclRelease"}, "mods"},
			})
			if reviewed[0].Outcome != "ready" || reviewed[1].Outcome != "ready" {
				t.Fatal("both exact releases must pass review", reviewed)
			}
			_, lock := batchTestBegin(t, f, id)
			containsMod := func(name string) bool {
				t.Helper()
				_, err := os.Stat(filepath.Join(dir, name))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return err == nil
			}
			pending, unobservable := false, false
			failedStartup := false
			startsWithRoot, probes, pendingSnapshots, cancelRequests := 0, 0, 0, 0
			diagnosticsBeforeStop, restoredHealth, secondAttempt := false, false, false
			command := pluginInstallCommand
			pluginInstallCommand = func(ctx context.Context, program string, args ...string) ([]byte, error) {
				switch {
				case program == "systemctl" && slices.Equal(args, []string{"start", unit}):
					if containsMod("root.jar") && !containsMod("yacl.jar") {
						startsWithRoot++
					}
				case program == "podman" && slices.Equal(args, []string{"exec", container, "rcon-cli", "list"}) && containsMod("root.jar"):
					probes++
					assertPluginMaintenanceBlocked(t)
					if tc.startup != "slow" && !failedStartup {
						if !f.active {
							t.Fatal("initial startup did not reach the running container")
						}
						f.active, pending, failedStartup = false, true, true
						return nil, errors.New("container exited before RCON opened")
					}
					if tc.startup == "slow" && probes < 3 {
						return nil, errors.New("RCON is still starting")
					}
				case program == "systemctl" && args[0] == "show":
					return []byte("ActiveState=activating\nSubState=auto-restart\nResult=exit-code\n"), nil
				case program == "journalctl":
					if !pending || cancelRequests != 0 || !containsMod("root.jar") {
						t.Fatal("failed startup diagnostics were collected after rollback")
					}
					diagnosticsBeforeStop = true
					return []byte("Mixin apply for mod anvil_uncapped failed\nAuthorization: Bearer fixture-private-value\n"), nil
				case program == "/usr/libexec/justvoxel/mjust/verify-minecraft-stack":
					if pending || !f.active {
						t.Fatal("stack verification reached an unhealthy container")
					}
					if failedStartup && !containsMod("root.jar") && !containsMod("yacl.jar") {
						if !slices.Equal(args, []string{"--instance", batchTestInstance, game}) {
							t.Fatal("previous runtime did not receive ordinary stack verification", args)
						}
						restoredHealth = true
					}
				}
				return command(ctx, program, args...)
			}
			runtimeCommand := instanceRuntimes.command
			instanceRuntimes.command = func(ctx context.Context, program string, args ...string) ([]byte, error) {
				switch {
				case program == "systemctl" && args[0] == "show" && args[len(args)-1] == unit:
					if pending {
						pendingSnapshots++
						switch {
						case tc.startup == "exited" && pendingSnapshots == 1:
							return []byte("LoadState=loaded\nActiveState=active\nSubState=running\nJob=\nNRestarts=0\n"), nil
						case tc.startup == "restart pre" && pendingSnapshots == 1:
							return []byte("LoadState=loaded\nActiveState=activating\nSubState=start-pre\nJob=7\nNRestarts=25\n"), nil
						case tc.stop == "players" && pendingSnapshots == 3:
							f.active, pending, f.players = true, false, 1
						default:
							return []byte("LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nJob=7\nNRestarts=25\n"), nil
						}
					}
					if tc.startup == "slow" && probes == 1 {
						return []byte("LoadState=loaded\nActiveState=activating\nSubState=start-pre\nJob=8\nNRestarts=0\n"), nil
					}
				case program == "podman" && args[0] == "ps":
					switch {
					case unobservable || tc.startup == "slow" && probes == 2:
						return nil, errors.New("temporary container state unavailable")
					case pending && tc.startup == "exited" && pendingSnapshots == 1:
						return []byte(container), nil
					case pending || tc.startup == "slow" && probes == 1:
						return nil, nil // The failed container was removed by Podman.
					}
				case program == "podman" && args[0] == "inspect" && pending && tc.startup == "exited" && pendingSnapshots == 1:
					return []byte("exited 1"), nil
				case pending && program == "systemctl" && slices.Equal(args, []string{"--no-block", "stop", "--", unit}):
					assertPluginMaintenanceBlocked(t)
					if !f.s.operations.ownsPluginBatch(id) || !containsMod("root.jar") || !diagnosticsBeforeStop {
						t.Fatal("restart cancellation lost the reservation, artifact or startup evidence")
					}
					cancelRequests++
					if tc.stop == "refused" {
						return nil, errors.New("systemd refused the selected Stop job")
					}
					pending = false
					unobservable = tc.stop == "unverified"
					return nil, nil
				}
				return runtimeCommand(ctx, program, args...)
			}
			catalog := pluginCatalogClient.Transport
			pluginCatalogClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/v2/version/yaclRelease" && !secondAttempt {
					secondAttempt = true
					if tc.stop != "" {
						t.Fatal("attempted the second project with unverified rollback")
					}
					if tc.startup != "slow" {
						_, raw, err := readPluginManifest(f.data)
						if containsMod("root.jar") || pending || f.active != tc.running || tc.running && !restoredHealth ||
							err != nil || !bytes.Equal(raw, previousManifest) {
							t.Fatal("second project started before original runtime, files and ownership were restored", err)
						}
					}
					assertPluginMaintenanceBlocked(t)
				}
				return catalog.RoundTrip(r)
			})
			f.s.runPluginBatch(id, lock, false, session{})

			if startsWithRoot != 1 || !f.backup {
				t.Fatal("the first artifact did not reach a single backed-up startup", f.commands)
			}
			currentManifest, _, err := readPluginManifest(f.data)
			if err != nil {
				t.Fatal(err)
			}
			for _, old := range manifest.Artifacts {
				raw, err := os.ReadFile(filepath.Join(dir, old.Filename))
				if err != nil || !bytes.Equal(raw, f.jars[old.Filename]) ||
					!slices.ContainsFunc(currentManifest.Artifacts, func(entry pluginManifestEntry) bool {
						return entry.ProjectID == old.ProjectID && entry.SHA512 == old.SHA512
					}) {
					t.Fatal("previously installed or shared mod was changed", old.Filename, err)
				}
			}
			if tc.startup == "slow" {
				batchTestResult(t, f, id, "completed_successfully", "installed", "installed")
				if probes < 3 || cancelRequests != 0 || f.active || !secondAttempt {
					t.Fatal("temporary observation or RCON failures interrupted a slow healthy startup")
				}
				return
			}

			outcome, second := "completed_with_errors", "installed"
			if tc.stop != "" {
				outcome, second = "halted", "not_attempted"
			}
			j := batchTestResult(t, f, id, outcome, "failed", second)
			item := j.Batch.Items[0]
			wantReason := "automatic restart"
			if tc.startup == "exited" {
				wantReason = "stopped before runtime readiness"
			}
			if item.Stage != "verifying" || item.Rollback == nil || !strings.Contains(item.Reason, wantReason) || probes != 1 {
				t.Fatal("startup failure did not surface immediately at runtime verification", item, probes)
			}
			log, err := f.s.operations.readDiagnosticLog("plugins", item.OperationID)
			if err != nil || !strings.Contains(string(log), "Mixin apply for mod anvil_uncapped failed") ||
				strings.Contains(string(log), "fixture-private-value") {
				t.Fatalf("missing or unsanitized startup evidence: %s (%v)", log, err)
			}
			if tc.stop == "" {
				if cancelRequests != 1 || item.Rollback.State != "succeeded" || !secondAttempt || pending || !containsMod("yacl.jar") ||
					f.active != tc.running || j.Batch.FinalRuntime != j.Batch.OriginalRuntime {
					t.Fatal("batch did not restore the previous state and continue", j.Batch)
				}
				return
			}
			child, _ := f.s.operations.currentPluginInstall()
			if child == nil || child.OperationID != item.OperationID || child.State != operationNeedsAttention ||
				item.Rollback.State != "unverified" || !containsMod("root.jar") || secondAttempt || containsMod("yacl.jar") {
				t.Fatal("unverified rollback lost its artifacts or administrator recovery", j.Batch, child)
			}
			assertPluginStaging(t, f, *child, true)
			if tc.stop == "players" {
				if cancelRequests != 0 || !f.active || f.players != 1 ||
					strings.Contains(strings.Join(f.commands, "\n"), "podman kill") {
					t.Fatal("rollback interrupted a live server without confirmation", f.commands)
				}
			} else if cancelRequests != 1 {
				t.Fatalf("expected one restart cancellation, got %d", cancelRequests)
			}
		})
	}
}
