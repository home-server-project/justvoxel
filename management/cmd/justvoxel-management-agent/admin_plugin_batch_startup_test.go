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
	"time"
)

func TestPluginBatchFabricStartupRecovery(t *testing.T) {
	testPluginFabricStartupRecovery(t, true)
}

func TestPluginIndividualFabricStartupRecovery(t *testing.T) {
	testPluginFabricStartupRecovery(t, false)
}

func testPluginFabricStartupRecovery(t *testing.T, batch bool) {
	t.Helper()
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
			f, serverContext := curseForgeCatalogFixtureFor(t, "fabric", game, 10229673)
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
			var id string
			var lock *pluginMaintenanceLock
			var plan pluginInstallPlan
			if batch {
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

				var reviewed []pluginBatchItem
				id, reviewed = batchTestReview(t, f, []pluginBatchSelection{
					{pluginInstallRequest{"CurseForge", "10", "10229673"}, "mods"},
					{pluginInstallRequest{"Modrinth", "yacl", "yaclRelease"}, "mods"},
				})
				if reviewed[0].Outcome != "ready" || reviewed[1].Outcome != "ready" {
					t.Fatal("both exact releases must pass review", reviewed)
				}
				_, lock = batchTestBegin(t, f, id)
			} else {
				plan, err = resolveProviderPluginInstallPlan(context.Background(), serverContext, f.data, "CurseForge", "10", "10229673")
				if err != nil || !plan.InstallAvailable {
					t.Fatal("exact release did not pass individual review", plan.Compatibility, err)
				}
				journal, created, err := f.s.operations.beginMinecraftMaintenance(plan.Fingerprint, operationTypePluginInstall, batchTestInstance)
				if err != nil || !created {
					t.Fatal("could not start the individual installation", err)
				}
				id = journal.OperationID
			}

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
			restoredReadiness := false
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
					if !batch && tc.startup != "slow" && probes > 1 {
						t.Fatal("individual readiness retried despite proven startup failure")
					}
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
						if !batch && !restoredReadiness {
							t.Fatal("previous runtime did not receive failure-aware readiness verification")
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
					if !batch && failedStartup && !pending && f.active && !containsMod("root.jar") && strings.Contains(args[1], "NRestarts") {
						restoredReadiness = true
					}
					if pending {
						pendingSnapshots++
						switch {
						case tc.startup == "exited" && pendingSnapshots == 1:
							return []byte("LoadState=loaded\nActiveState=active\nSubState=running\nJob=\nNRestarts=0\n"), nil
						case tc.startup == "restart pre" && pendingSnapshots == 1:
							if !batch {
								assertPluginMaintenanceBlocked(t)
							}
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
					ownsInstall := f.s.operations.ownsPluginBatch(id)
					if !batch {
						current, err := f.s.operations.currentPluginInstall()
						ownsInstall = err == nil && current != nil && current.OperationID == id && current.State == operationRollingBack
						tx, err := readPluginTransaction(f.s.operations.baseDir, id)
						if err != nil || tx.InstanceID != batchTestInstance || tx.PlanFingerprint != plan.Fingerprint ||
							tx.OriginallyRunning != tc.running || len(tx.Artifacts) != 1 || tx.Artifacts[0].Filename != "root.jar" {
							t.Fatal("durable transaction evidence was missing at restart cancellation", tx, err)
						}
					}
					if !ownsInstall || !containsMod("root.jar") || !diagnosticsBeforeStop {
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
			var installErr error
			if batch {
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
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				installErr = executePluginInstall(ctx, f.s, id, plan, false, session{})
			}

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
			if !batch {
				journal, err := f.s.operations.get(id)
				if err != nil || journal.BatchParent != "" {
					t.Fatal("missing standalone installation journal", journal, err)
				}
				if tc.startup == "slow" {
					if installErr != nil || journal.State != operationSucceeded || probes < 3 || cancelRequests != 0 ||
						f.active || !containsMod("root.jar") || !slices.ContainsFunc(currentManifest.Artifacts, func(entry pluginManifestEntry) bool {
						return entry.Source == "CurseForge" && entry.ProjectID == "10" && entry.VersionID == "10229673" && entry.Filename == "root.jar"
					}) {
						t.Fatal("slow startup did not finish installation and return to stopped", journal, installErr)
					}
					assertPluginStaging(t, f, journal, false)
					return
				}
				wantCause := errPluginStartupRestarted
				if tc.startup == "exited" {
					wantCause = errPluginStartupFailed
				}
				if !errors.Is(installErr, wantCause) || probes != 1 || !diagnosticsBeforeStop {
					t.Fatal("startup failure was not detected on the first probe", installErr, probes)
				}
				log, err := f.s.operations.readDiagnosticLog("plugins", id)
				if err != nil || !strings.Contains(string(log), "Mixin apply for mod anvil_uncapped failed") ||
					strings.Contains(string(log), "fixture-private-value") || !strings.Contains(string(log), "rollback_result") {
					t.Fatalf("missing or unsanitized startup or rollback evidence: %s (%v)", log, err)
				}
				_, raw, err := readPluginManifest(f.data)
				if err != nil || !bytes.Equal(raw, previousManifest) {
					t.Fatal("failed individual install changed content ownership", err)
				}
				current, err := f.s.operations.currentPluginInstall()
				if err != nil {
					t.Fatal(err)
				}
				if tc.stop == "" {
					if journal.State != operationRolledBack || journal.Rollback.State != "succeeded" ||
						!strings.Contains(journal.Status, wantCause.Error()) || current != nil ||
						cancelRequests != 1 || pending || containsMod("root.jar") || f.active != tc.running || restoredHealth != tc.running {
						t.Fatal("individual install did not report failure with verified rollback", journal, f.commands)
					}
					assertPluginStaging(t, f, journal, false)
					return
				}
				if journal.State != operationNeedsAttention || journal.Rollback.State == "succeeded" ||
					current == nil || current.OperationID != id || !containsMod("root.jar") {
					t.Fatal("unverified individual rollback lost its artifact or recovery reservation", journal, current)
				}
				assertPluginStaging(t, f, journal, true)
				tx, err := readPluginTransaction(f.s.operations.baseDir, id)
				if err != nil || len(tx.Artifacts) != 1 {
					t.Fatal("unverified rollback lost its transaction evidence", tx, err)
				}
				root, err := openContentDirectory(f.data, "mods")
				if err != nil {
					t.Fatal(err)
				}
				defer root.Close()
				if err := verifyManagedArtifactAt(root, tx.Artifacts[0]); err != nil {
					t.Fatal("unverified rollback changed the installed artifact", err)
				}
				if tc.stop == "players" {
					if cancelRequests != 0 || !f.active || f.players != 1 ||
						strings.Contains(strings.Join(f.commands, "\n"), "podman kill") {
						t.Fatal("rollback interrupted a live server without confirmation", f.commands)
					}
				} else if cancelRequests != 1 {
					t.Fatalf("expected one restart cancellation, got %d", cancelRequests)
				}
				return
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
