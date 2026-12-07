package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestJavaVersionAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		name, runtime, diagnostic string
		liveChecks                int
	}{
		{name: "running", runtime: "healthy", liveChecks: 1},
		{name: "stopped after reboot", runtime: "stopped"},
		{name: "stopped with committed cross-play", runtime: "stopped"},
		{name: "running image mismatch", runtime: "digest_mismatch", diagnostic: "running server could not be verified"},
		{name: "running stack failure", runtime: "stack_failure", diagnostic: "running server could not be verified", liveChecks: 1},
		{name: "environment mismatch", runtime: "stopped", diagnostic: "files do not match committed configuration"},
		{name: "Quadlet mismatch", runtime: "stopped", diagnostic: "files do not match committed configuration"},
		{name: "missing local image", runtime: "stopped", diagnostic: "image could not be inspected locally"},
		{name: "local image mismatch", runtime: "stopped", diagnostic: "image digest does not match"},
		{name: "invalid storage", runtime: "stopped", diagnostic: "storage or mount identity validation failed"},
		{name: "pending activation", runtime: "pending", diagnostic: "Instance runtime recovery is required"},
		{name: "restore pending", runtime: "stopped", diagnostic: "Independent restore recovery is required"},
		{name: "migration pending", runtime: "stopped", diagnostic: "Storage migration recovery"},
		{name: "network pending", runtime: "stopped", diagnostic: "Minecraft Network recovery is required"},
		{name: "cross-play staging", runtime: "stopped", diagnostic: "Managed cross-play publication evidence remains unresolved"},
		{name: "incomplete cross-play rollback", runtime: "stopped", diagnostic: "insufficient evidence to verify managed cross-play"},
		{name: "interrupted", runtime: "stopped", diagnostic: "Version update was interrupted"},
		{name: "transitional service", runtime: "activating", diagnostic: "service must be verifiably running or cleanly stopped"},
		{name: "unclean service result", runtime: "stopped", diagnostic: "verified as cleanly stopped"},
		{name: "queued systemd job", runtime: "stopped", diagnostic: "verified as cleanly stopped"},
		{name: "wrong instance", runtime: "stopped", diagnostic: "No failed server update can be acknowledged"},
		{name: "wrong operation", runtime: "stopped", diagnostic: "No failed server update can be acknowledged"},
		{name: "container operation", runtime: "stopped", diagnostic: "No failed server update can be acknowledged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstanceActivationFixtureFor(t, "leaf", "26.3")
			id := f.configs[0].ID
			dir, env, quadlet := f.backend.paths(id)
			configPath := filepath.Join(dir, "config.json")
			record, err := f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			record.Runtime.StartOnBoot = false
			record.Runtime.VersionPolicy = "pinned"
			record.Runtime.ImageTag = "java25"
			if tc.name == "running" || tc.name == "stopped with committed cross-play" || tc.name == "incomplete cross-play rollback" {
				record.Runtime.BedrockEnabled = true
				record.Runtime.BedrockPort = instanceTestPort(t)
			}
			if err = f.backend.writeJSON(configPath, record, true); err != nil {
				t.Fatal(err)
			}
			x := newFailedUpdateSafetyFixtureFor(t, tc.runtime, f)
			record, err = f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			oldLock := pluginRuntimeLockPath
			pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
			t.Cleanup(func() { pluginRuntimeLockPath = oldLock })

			writeEvidence := func(path string) {
				t.Helper()
				data := []byte("unresolved fixture evidence")
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				x.files[path] = data
			}
			stage, kind := "update_failed", operationTypeMinecraftUpdate
			status := "Server update stopped. Review Minecraft state before continuing."
			switch tc.name {
			case "environment mismatch":
				writeEvidence(env)
			case "Quadlet mismatch":
				writeEvidence(quadlet)
			case "invalid storage":
				f.failMount = true
			case "restore pending":
				writeEvidence(filepath.Join(dir, "restore-journal.json"))
			case "migration pending":
				writeEvidence(f.backend.migrationMarker(id))
			case "network pending":
				if err := os.MkdirAll(f.backend.networkDirectory(), 0700); err != nil {
					t.Fatal(err)
				}
				writeEvidence(filepath.Join(f.backend.networkDirectory(), "pending.json"))
			case "cross-play staging":
				staging := filepath.Join(dir, "crossplay-staging")
				if err := os.Mkdir(staging, 0700); err != nil {
					t.Fatal(err)
				}
				writeEvidence(filepath.Join(staging, "replacement-started"))
			case "stopped after reboot", "incomplete cross-play rollback":
				status = minecraftVersionIncompleteRecovery + " This update requires attention; verify the current server before continuing."
			case "interrupted":
				stage = "interrupted"
			case "container operation":
				kind = operationTypeMinecraftContainerUpdate
			}

			s := surfaceTestServer(t, roleAdministrator)
			s.operations = openTestOperationStore(t)
			j, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, kind, id)
			if err != nil {
				t.Fatal(err)
			}
			j, err = s.operations.transition(j.OperationID, operationNeedsAttention, stage, status)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "stopped after reboot" {
				base := s.operations.baseDir
				if err := s.operations.close(); err != nil {
					t.Fatal(err)
				}
				reopened, err := openOperationStore(base)
				if err != nil {
					t.Fatal(err)
				}
				s.operations = reopened
				t.Cleanup(func() { _ = reopened.close() })
				if err := reconcileMinecraftUpdateFailureAtStartup(reopened); err == nil {
					t.Fatal("startup reconciliation accepted a stopped runtime")
				}
			}
			before := startupJournalBytes(t, s.operations, j.OperationID)
			acknowledge := func(target, op string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				s.adminMinecraftStackUpdateAcknowledge(w, surfaceRequest(http.MethodPost,
					"/v1/minecraft/instances/"+target+"/version/update/acknowledge", `{"operation_id":"`+op+`"}`))
				return w
			}
			competing := 0
			x.beforeCommand = func(context.Context) {
				assertStartupUpdateLocks(t, s.operations, true)
				if tc.name == "running" && competing == 0 {
					competing++
					if w := acknowledge(id, j.OperationID); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), errInstanceBusy.Error()) {
						t.Fatal("overlapping acknowledgement reached verification", w.Code, w.Body.String())
					}
				}
			}
			originalCommand := f.backend.command
			localChecks := 0
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				switch {
				case command == "podman" && reflect.DeepEqual(args, []string{"image", "inspect", instanceRuntimeImage(record.Runtime), "--format", "{{.Digest}}"}):
					x.beforeCommand(ctx)
					localChecks++
					switch tc.name {
					case "missing local image":
						return nil, errors.New("private image inspection output")
					case "local image mismatch":
						return []byte("sha256:" + strings.Repeat("b", 64)), nil
					}
					return []byte(record.Runtime.ImageDigest + "\n"), nil
				case command == "systemctl" && reflect.DeepEqual(args, []string{"show", "--all", "--property=LoadState,ActiveState,SubState,Result,Job", "--", "minecraft-" + id + ".service"}):
					x.beforeCommand(ctx)
					result, job := "success", ""
					if tc.name == "unclean service result" {
						result = "exit-code"
					}
					if tc.name == "queued systemd job" {
						job = "123"
					}
					return []byte("LoadState=loaded\nActiveState=" + f.states[id] + "\nSubState=dead\nResult=" + result + "\nJob=" + job + "\n"), nil
				default:
					return originalCommand(ctx, command, args...)
				}
			}
			target, op := id, j.OperationID
			switch tc.name {
			case "wrong instance":
				target = f.configs[1].ID
			case "wrong operation":
				op, err = newOperationID()
				if err != nil {
					t.Fatal(err)
				}
			}
			w := acknowledge(target, op)
			current, err := s.operations.currentMinecraftMaintenance()
			if err != nil {
				t.Fatal(err)
			}
			if tc.diagnostic == "" {
				resolved, err := s.operations.get(j.OperationID)
				if w.Code != http.StatusOK || err != nil || current != nil || resolved.State != operationResolved || resolved.Rollback != j.Rollback {
					t.Fatal("verified acknowledgement did not resolve the selected operation", w.Code, w.Body.String(), resolved, err)
				}
				if tc.runtime == "stopped" && (localChecks != 1 || !strings.Contains(resolved.Status, "server remained stopped")) {
					t.Fatal("stopped acknowledgement omitted the local proof or reported the wrong state", resolved.Status, localChecks)
				}
				if tc.runtime == "healthy" && (competing != 1 || localChecks != 0 || !strings.Contains(resolved.Status, "running Minecraft runtime verified")) {
					t.Fatal("running acknowledgement did not serialize and verify the live runtime", resolved.Status)
				}
			} else if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), tc.diagnostic) || strings.Contains(w.Body.String(), "private image inspection output") ||
				current == nil || !reflect.DeepEqual(*current, j) || !bytes.Equal(before, startupJournalBytes(t, s.operations, j.OperationID)) {
				t.Fatal("failed acknowledgement changed the reservation or returned an unexpected diagnostic", w.Code, w.Body.String(), current)
			}
			assertStartupUpdateLocks(t, s.operations, tc.diagnostic != "")
			if x.verifies != tc.liveChecks || record.Runtime.StartOnBoot || record.Runtime.Software != "leaf" {
				t.Fatal("incorrect verification path or Leaf fixture", x.verifies, record.Runtime.StartOnBoot, record.Runtime.Software)
			}
			x.assertReadOnly(t)
		})
	}
}

func TestStoppedLeafVersionRecoveryWithAdministratorConfirmation(t *testing.T) {
	for _, scenario := range []string{"verified", "startup failure", "verification failure", "unresolved publication", "wrong instance", "wrong operation"} {
		t.Run(scenario, func(t *testing.T) {
			f := newInstanceActivationFixtureFor(t, "leaf", "26.3")
			id, sibling := f.configs[0].ID, f.configs[1].ID
			dir, _, _ := f.backend.paths(id)
			record, err := f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			record.Runtime.StartOnBoot = false
			record.Runtime.VersionPolicy, record.Runtime.ImageTag = "pinned", "java25"
			record.Runtime.BedrockEnabled = true
			record.Runtime.BedrockPort = instanceTestPort(t)
			if err = f.backend.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
				t.Fatal(err)
			}
			fixture := newFailedUpdateSafetyFixtureFor(t, "stopped", f)
			record, err = f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			plugins := filepath.Join(record.Storage.DataPath, "plugins")
			if err := os.Mkdir(plugins, 0750); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"Geyser-Spigot.jar", "floodgate-spigot.jar"} {
				path := filepath.Join(plugins, name)
				fixture.files[path] = []byte("installed " + name)
				if err := os.WriteFile(path, fixture.files[path], 0600); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "unresolved publication" {
				path := filepath.Join(plugins, ".justvoxel-rollback-geyser.fixture")
				fixture.files[path] = []byte("preserved publication evidence")
				if err := os.WriteFile(path, fixture.files[path], 0600); err != nil {
					t.Fatal(err)
				}
			}
			oldPath, oldService := pluginRuntimeLockPath, pluginInstallCommand
			pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
			t.Cleanup(func() { pluginRuntimeLockPath, pluginInstallCommand = oldPath, oldService })
			s := surfaceTestServer(t, roleAdministrator)
			store := openTestOperationStore(t)
			journal, _, err := store.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, id)
			if err != nil {
				t.Fatal(err)
			}
			journal, err = store.transition(journal.OperationID, operationNeedsAttention, "update_failed", minecraftVersionIncompleteRecovery+" This update requires attention; verify the current server before continuing.")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.close(); err != nil {
				t.Fatal(err)
			}
			s.operations, err = openOperationStore(store.baseDir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = s.operations.close() })
			starts, stops := 0, 0
			unit := "minecraft-" + id + ".service"
			pluginInstallCommand = func(_ context.Context, command string, args ...string) ([]byte, error) {
				if command != "systemctl" || !reflect.DeepEqual(args, []string{"start", unit}) {
					t.Error("unexpected recovery startup target", command, args)
					return nil, errors.New("unexpected start")
				}
				starts++
				assertStartupUpdateLocks(t, s.operations, true)
				if recovering, err := s.operations.get(journal.OperationID); err != nil || recovering.Stage != javaVersionRecoveryStage || recovering.State != operationRollingBack {
					t.Error("startup was not bound to the selected durable operation", recovering, err)
				}
				// A separately opened descriptor models the startup validator.
				lock, err := acquirePluginRuntimeLock()
				if err != nil {
					t.Error("startup did not receive the maintenance lock handoff", err)
					return nil, err
				}
				_ = lock.Close()
				if scenario == "startup failure" {
					return []byte("private startup output"), errors.New("startup failed")
				}
				f.states[id], f.containers[id] = "active", "running"
				return nil, nil
			}
			originalCommand := f.backend.command
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				assertStartupUpdateLocks(t, s.operations, true)
				lock, err := os.Open(pluginRuntimeLockPath)
				if err != nil {
					t.Error(err)
					return nil, err
				}
				err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
				_ = lock.Close()
				if !errors.Is(err, syscall.EWOULDBLOCK) {
					t.Error("runtime command ran without the maintenance lock", command, args)
				}
				switch {
				case command == "podman" && reflect.DeepEqual(args, []string{"container", "inspect", "minecraft-" + id}):
					return []byte(fmt.Sprintf(`[{"Id":%q,"Name":%q,"Image":%q,"State":{"Running":true,"StartedAt":"2025-01-01T12:00:00Z"},"Mounts":[{"Destination":"/data","Type":"bind","Source":%q}]}]`,
						strings.Repeat("c", 64), "minecraft-"+id, "sha256:"+strings.Repeat("b", 64), record.Storage.DataPath)), nil
				case command == "podman" && reflect.DeepEqual(args, []string{"image", "inspect", instanceRuntimeImage(record.Runtime), "--format", "{{.Id}}"}):
					return []byte("sha256:" + strings.Repeat("b", 64)), nil
				case command == "podman" && reflect.DeepEqual(args, []string{"image", "inspect", instanceRuntimeImage(record.Runtime), "--format", "{{.Digest}}"}):
					return []byte(record.Runtime.ImageDigest), nil
				case command == "systemctl" && reflect.DeepEqual(args, []string{"show", "--all", "--property=LoadState,ActiveState,SubState,Result,Job", "--", unit}):
					return []byte("LoadState=loaded\nActiveState=" + f.states[id] + "\nSubState=dead\nResult=success\nJob=\n"), nil
				case command == "systemctl" && reflect.DeepEqual(args, []string{"--no-block", "stop", "--", unit}):
					stops++
					return f.command(ctx, command, args...)
				case command == "podman" && reflect.DeepEqual(args, []string{"exec", "minecraft-" + id, "rcon-cli", "list"}):
					return f.command(ctx, command, args...)
				case command == "env" && scenario == "verification failure":
					fixture.verifies++
					return []byte("private verification output"), errors.New("probe failed")
				default:
					return originalCommand(ctx, command, args...)
				}
			}
			ack := func(target, operationID, confirmation string) *httptest.ResponseRecorder {
				result := httptest.NewRecorder()
				s.adminMinecraftStackUpdateAcknowledge(result, surfaceRequest(http.MethodPost,
					"/v1/minecraft/instances/"+target+"/version/update/acknowledge", `{"operation_id":"`+operationID+`"`+confirmation+`}`))
				return result
			}
			if offer := ack(id, journal.OperationID, ""); offer.Code != http.StatusConflict ||
				!strings.Contains(offer.Body.String(), `"confirm_recovery_start":true`) || starts != 0 || fixture.verifies != 0 {
				t.Fatal("temporary recovery reached startup without confirmation", offer.Code, offer.Body.String())
			}
			target, operationID := id, journal.OperationID
			if scenario == "wrong instance" {
				target = sibling
			}
			if scenario == "wrong operation" {
				operationID, err = newOperationID()
				if err != nil {
					t.Fatal(err)
				}
			}
			result := ack(target, operationID, `,"confirm_recovery_start":true`)
			s.operations.containerUpdateMu.Lock()
			s.operations.containerUpdateMu.Unlock()
			finished, err := s.operations.get(journal.OperationID)
			if err != nil {
				t.Fatal(err)
			}
			wantState, wantCode, wantStarts, wantVerifies, wantStops, diagnostic := operationNeedsAttention, http.StatusAccepted, 1, 0, 0, ""
			switch scenario {
			case "verified":
				wantState, wantVerifies, wantStops, diagnostic = operationResolved, 1, 1, "returned to its stopped state"
			case "startup failure":
				diagnostic = "could not start"
			case "verification failure":
				wantVerifies, wantStops, diagnostic = 1, 1, "could not verify the running image"
			case "unresolved publication":
				wantStarts, diagnostic = 0, "publication evidence remains unresolved"
			case "wrong instance", "wrong operation":
				wantCode, wantStarts = http.StatusConflict, 0
			}
			if result.Code != wantCode || finished.State != wantState || starts != wantStarts || stops != wantStops ||
				fixture.verifies != wantVerifies || f.states[id] != "inactive" || f.states[sibling] != fixture.states[sibling] ||
				!strings.Contains(finished.Status, diagnostic) || strings.Contains(finished.Status, "private ") {
				t.Fatal("unexpected temporary recovery result", result.Code, finished, starts, stops, fixture.verifies)
			}
			assertStartupUpdateLocks(t, s.operations, wantState == operationNeedsAttention)
			fixture.states[id], fixture.containers[id] = f.states[id], f.containers[id]
			fixture.assertReadOnly(t)
		})
	}
}
