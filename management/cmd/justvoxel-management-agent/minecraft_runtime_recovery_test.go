package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func recoveryTestServer(t *testing.T, f *instanceActivationFixture) *server {
	t.Helper()
	oldBackend, oldLock := instanceRuntimes, pluginRuntimeLockPath
	instanceRuntimes = f.backend
	pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
	t.Cleanup(func() { instanceRuntimes, pluginRuntimeLockPath = oldBackend, oldLock })
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	return s
}

func recoveryStopRequest(t *testing.T, s *server, id, operationID, challenge string, status int) minecraftActionResponse {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"review_stop": true, "confirm_players": true, "operation_id": operationID, "stop_confirmation": challenge,
	})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.instanceRuntimeAction(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/stop", string(body)), "stop")
	if w.Code != status {
		t.Fatalf("Stop response %d, want %d: %s", w.Code, status, w.Body.String())
	}
	var result minecraftActionResponse
	if status == http.StatusOK {
		if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.ID != id || result.Action != "stop" || result.OperationID != operationID {
			t.Fatalf("invalid Stop response: %#v, %v", result, err)
		}
	}
	return result
}

func TestReviewedStopRecoversStartupAndUnreadyRuntimes(t *testing.T) {
	for _, tc := range []struct {
		name, active, sub, job, container      string
		bedrock, becomesReady, queuedAfterStop bool
	}{
		{name: "startup", active: "activating", sub: "start", job: "15"},
		{name: "automatic_restart", active: "activating", sub: "auto-restart", job: "16"},
		{name: "active_without_RCON", active: "active", sub: "running", container: "running"},
		{name: "players_become_visible", active: "active", sub: "running", container: "running", becomesReady: true},
		{name: "players_become_visible_during_startup", active: "activating", sub: "start", job: "17", container: "running", becomesReady: true},
		{name: "native_Bedrock_unready", active: "active", sub: "running", container: "running", bedrock: true},
		{name: "native_Bedrock_players_become_visible", active: "active", sub: "running", container: "running", bedrock: true, becomesReady: true},
		{name: "queued_job_after_stop", active: "activating", sub: "auto-restart", job: "16", queuedAfterStop: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstanceActivationFixture(t)
			id := f.configs[0].ID
			var bedrockPrefix []string
			if tc.bedrock {
				record, err := f.backend.readRecord(id)
				if err != nil {
					t.Fatal(err)
				}
				record.Runtime = nativeBedrockFixture(record.Runtime)
				bedrockPrefix = bedrockConsoleFixturePrefix(record.Runtime)
				tcp, start, end, err := allocateNativeBedrock(nil, record.Runtime.MaxPlayers, instanceTestPort(t), 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				record.Runtime.BedrockTCPPort, record.Runtime.BedrockUDPStart, record.Runtime.BedrockUDPEnd = tcp, start, end
				if err = f.backend.writeJSON(filepath.Join(f.backend.root, id, "config.json"), record, true); err != nil {
					t.Fatal(err)
				}
			}
			f.activateBoth()
			s := recoveryTestServer(t, f)
			f.states[id], f.containers[id] = tc.active, tc.container
			f.failPlayers = true
			var warnings []string
			var waited time.Duration
			stops, javaSignals, bedrockStops := 0, 0, 0
			f.backend.pause = func(_ context.Context, duration time.Duration) error {
				if stops > 0 && tc.queuedAfterStop {
					return errors.New("fixture: restart job has not cleared")
				}
				waited += duration
				return nil
			}
			base := f.backend.command
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if command == "systemctl" && args[len(args)-1] == "minecraft-"+id+".service" {
					if args[0] == "show" && stops == 0 {
						return []byte("LoadState=loaded\nActiveState=" + tc.active + "\nSubState=" + tc.sub + "\nJob=" + tc.job + "\n"), nil
					}
					if slices.Equal(args, []string{"--no-block", "stop", "--", "minecraft-" + id + ".service"}) {
						stops++
					}
					if args[0] == "show" && stops > 0 && tc.queuedAfterStop {
						return []byte("LoadState=loaded\nActiveState=inactive\nSubState=dead\nJob=27\n"), nil
					}
				}
				if tc.bedrock && command == "podman" && len(args) > 0 && args[0] == "exec" {
					if len(args) != 6 || !slices.Equal(args[:5], bedrockPrefix) {
						t.Fatal("unexpected Bedrock console identity", args)
					}
					switch {
					case strings.HasPrefix(args[5], "say "):
						warnings = append(warnings, args[5])
					case args[5] == "list" && f.failPlayers:
						return nil, errors.New("Bedrock console has not started")
					case args[5] == "stop":
						bedrockStops++
					}
					return nil, nil
				}
				if command == "podman" && len(args) == 4 && args[0] == "exec" {
					if strings.HasPrefix(args[3], "say ") {
						warnings = append(warnings, args[3])
						return nil, nil
					}
				}
				if command == "podman" && args[0] == "logs" && tc.bedrock {
					return []byte("There are 1/20 players online:"), nil
				}
				if command == "podman" && args[0] == "kill" {
					javaSignals++
				}
				return base(ctx, command, args...)
			}
			if tc.active == "active" {
				w := httptest.NewRecorder()
				s.instanceRuntimeStatus(w, surfaceRequest("GET", "/v1/minecraft/instances/"+id+"/status", ""))
				var state instanceRuntimeStatus
				if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || !state.ConsoleUnavailable {
					t.Fatal("active unit was reported as ready", w.Body.String(), err)
				}
			}
			w := httptest.NewRecorder()
			s.instanceRuntimeAction(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/stop", `{"confirm_players":true}`), "stop")
			if w.Code != http.StatusConflict || stops != 0 {
				t.Fatal("ordinary player confirmation approved an unknown interruption", w.Code)
			}
			review := recoveryStopRequest(t, s, id, "", "", http.StatusOK)
			if review.OK || !review.ConfirmationRequired || review.Reason != "players_unknown" || review.StopConfirmation == "" || stops != 0 {
				t.Fatalf("unexpected unknown-player review: %+v", review)
			}
			recoveryStopRequest(t, s, f.configs[1].ID, "", review.StopConfirmation, http.StatusConflict)
			waited = 0
			if tc.becomesReady {
				f.failPlayers = false
				f.players = "There are 1 of a max of 20 players online: Alex"
			}
			if tc.queuedAfterStop {
				recoveryStopRequest(t, s, id, "", review.StopConfirmation, http.StatusConflict)
				if stops != 1 {
					t.Fatal("fixture did not reach stopped verification")
				}
				return
			}
			result := recoveryStopRequest(t, s, id, "", review.StopConfirmation, http.StatusOK)
			if !result.OK || stops != 1 || f.states[id] != "inactive" {
				t.Fatal("confirmed Stop did not settle the service")
			}
			if tc.becomesReady {
				if waited != time.Minute || !reflect.DeepEqual(warnings, networkShutdownWarnings) ||
					(tc.bedrock && (javaSignals != 0 || bedrockStops != 1)) ||
					(!tc.bedrock && (javaSignals != 1 || bedrockStops != 0)) {
					t.Fatal("ready runtime did not receive its normal warning and graceful shutdown", warnings, waited)
				}
			} else if len(warnings) != 0 || javaSignals != 0 || bedrockStops != 0 {
				t.Fatal("unavailable console was used for recovery")
			}
			recoveryStopRequest(t, s, id, "", review.StopConfirmation, http.StatusConflict)
		})
	}
}

func TestReviewedStopOnlyNormalizesQuiescentFailure(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	s := recoveryTestServer(t, f)
	id := f.configs[0].ID
	f.states[id], f.containers[id] = "failed", "running"
	resets := 0
	base := f.backend.command
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "systemctl" && slices.Equal(args, []string{"reset-failed", "--", "minecraft-" + id + ".service"}) {
			resets++
			f.states[id] = "inactive"
			return nil, nil
		}
		if command == "podman" && args[0] == "inspect" && f.containers[id] == "exited" {
			return []byte("exited 1"), nil
		}
		return base(ctx, command, args...)
	}
	recoveryStopRequest(t, s, id, "", "", http.StatusConflict)
	if resets != 0 {
		t.Fatal("cleared failed state with a live container")
	}
	f.containers[id] = "exited"
	if result := recoveryStopRequest(t, s, id, "", "", http.StatusOK); !result.OK || resets != 1 {
		t.Fatal("quiescent failed service did not normalize", result, resets)
	}
}

func TestContainerUpdateRecoveryFromLeafRestartLoop(t *testing.T) {
	ctx := context.Background()
	f := newInstanceActivationFixture(t)
	id := f.configs[0].ID
	record, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	record.Runtime.Software, record.Runtime.Version, record.Runtime.ImageTag = "leaf", "26.3", "java25"
	image := newContainerImageFixture(t, "docker.io/itzg/minecraft-server", record.Runtime.ImageTag, record.Runtime.Software, record.Runtime.Version, true)
	record.Runtime.VersionPolicy, record.Runtime.ImageDigest = "pinned", image.old
	if err = f.backend.writeJSON(filepath.Join(f.backend.root, id, "config.json"), record, true); err != nil {
		t.Fatal(err)
	}
	f.activateBoth()
	record, err = f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	image.write("instances/"+id+"/config.json", string(data))
	image.write("restart-during-pull", "")
	s := recoveryTestServer(t, f)
	oldRun, oldStatus, oldWorker := runMinecraftContainerUpdate, runMinecraftContainerStatus, startMinecraftContainerUpdateWorker
	t.Cleanup(func() {
		runMinecraftContainerUpdate, runMinecraftContainerStatus, startMinecraftContainerUpdateWorker = oldRun, oldStatus, oldWorker
	})
	stops, starts, resets := 0, 0, 0
	base := f.backend.command
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "systemctl" && args[len(args)-1] == "minecraft-"+id+".service" {
			switch {
			case args[0] == "show" && f.states[id] == "activating":
				return []byte("LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nJob=23\n"), nil
			case len(args) > 1 && args[1] == "stop":
				stops++
				f.states[id], f.containers[id] = "failed", ""
				image.write("active", "failed")
				return nil, nil
			case args[0] == "reset-failed":
				resets++
				f.states[id] = "inactive"
				image.write("active", "inactive")
				return nil, nil
			case len(args) > 1 && args[1] == "start":
				starts++
				current, readErr := f.backend.readRecord(id)
				if readErr != nil || current.Runtime.ImageDigest != image.remote {
					t.Fatal("started before the new image selection was committed", readErr)
				}
			}
		}
		if command == "podman" && len(args) >= 3 && args[0] == "image" && args[1] == "inspect" && strings.HasSuffix(args[2], image.remote) {
			return []byte(image.remote), nil
		}
		return base(ctx, command, args...)
	}
	runMinecraftContainerStatus = func(_ context.Context, target string) (minecraftContainerStatus, error) {
		if target != id {
			t.Fatal("status queried for the wrong instance")
		}
		return image.status(), nil
	}
	runMinecraftContainerUpdate = func(ctx context.Context, request minecraftContainerUpdateRequest) (bool, error) {
		if request.InstanceID != id || request.RestartNow {
			t.Fatal("wrong reviewed update", request)
		}
		warning, err := runMinecraftContainerCommand(ctx, image.command("update", request.PlanFingerprint, "false", "false", "false"))
		if err != nil {
			if image.text("active") != "activating" {
				t.Fatal("runtime did not enter the same restart loop as the image fixture", err)
			}
			f.states[id], f.containers[id] = "activating", ""
			return warning, err
		}
		old, err := f.backend.readRecord(id)
		if err != nil {
			return warning, err
		}
		var selected instanceRuntimeRecord
		if err = json.Unmarshal([]byte(image.text("instances/"+id+"/config.json")), &selected); err != nil {
			return warning, err
		}
		records, err := f.backend.records()
		if err != nil {
			return warning, err
		}
		return warning, f.backend.applyVersion(ctx, old, instanceReplaceRecord(records, selected), f.snapshot, true, true)
	}
	var workerErr error
	startMinecraftContainerUpdateWorker = func(s *server, operationID string, request minecraftContainerUpdateRequest, actor session) {
		workerErr = executeMinecraftContainerUpdate(ctx, s, operationID, request, actor)
	}
	runUpdate := func() operationJournal {
		t.Helper()
		w := httptest.NewRecorder()
		s.adminMinecraftContainerUpdate(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/container/update",
			`{"plan_fingerprint":"`+image.status().PlanFingerprint+`"}`))
		var response adminOperationResponse
		if err := json.Unmarshal(w.Body.Bytes(), &response); w.Code != http.StatusAccepted || err != nil || response.Operation == nil {
			t.Fatal("update not accepted", w.Code, w.Body.String(), err)
		}
		result, err := s.operations.get(response.Operation.OperationID)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	// The old runner has a live container during startup, then fails while the
	// successful image pull is in progress. The helper must refuse publication.
	f.states[id], f.containers[id], f.failPlayers = "active", "running", true
	failed := runUpdate()
	if workerErr == nil || failed.State != operationNeedsAttention {
		t.Fatal("crash loop update did not reserve recovery", failed, workerErr)
	}
	trace, err := s.operations.readTrace(failed.OperationID)
	if err != nil || !bytes.Contains(trace, []byte("Writing manifest fixture")) ||
		!bytes.Contains(trace, []byte("Runtime is changing or has a queued systemd job.")) ||
		bytes.Contains(trace, []byte("Publishing selected image")) {
		t.Fatal("failed update trace omitted the rejection before publication", string(trace), err)
	}
	recoveryStopRequest(t, s, id, "", "", http.StatusConflict)
	recoveryStopRequest(t, s, f.configs[1].ID, failed.OperationID, "", http.StatusConflict)
	stale, err := newOperationID()
	if err != nil {
		t.Fatal(err)
	}
	recoveryStopRequest(t, s, id, stale, "", http.StatusConflict)
	viewer := surfaceTestServer(t, roleViewer)
	viewer.operations = s.operations
	recoveryStopRequest(t, viewer, id, failed.OperationID, "", http.StatusForbidden)
	lock, err := acquirePluginMaintenanceLock()
	if err != nil {
		t.Fatal(err)
	}
	recoveryStopRequest(t, s, id, failed.OperationID, "", http.StatusConflict)
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
	s.operations.containerUpdateMu.Lock()
	recoveryStopRequest(t, s, id, failed.OperationID, "", http.StatusConflict)
	s.operations.containerUpdateMu.Unlock()

	acknowledge := func(status int) {
		t.Helper()
		w := httptest.NewRecorder()
		s.adminMinecraftContainerUpdateAcknowledge(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/container/update/acknowledge",
			`{"operation_id":"`+failed.OperationID+`"}`))
		if w.Code != status {
			t.Fatal("Keep current version", w.Code, w.Body.String())
		}
	}
	acknowledge(http.StatusConflict)
	review := recoveryStopRequest(t, s, id, failed.OperationID, "", http.StatusOK)
	if review.Reason != "players_unknown" || review.StopConfirmation == "" || stops != 0 {
		t.Fatal("no exact recovery confirmation", review)
	}
	if result := recoveryStopRequest(t, s, id, failed.OperationID, review.StopConfirmation, http.StatusOK); !result.OK || stops != 1 || resets != 1 {
		t.Fatal("failed update recovery Stop did not verify the quiescent service", result)
	}
	acknowledge(http.StatusOK)
	resolved, err := s.operations.get(failed.OperationID)
	kept, recordErr := f.backend.readRecord(id)
	traceAfter, traceErr := s.operations.readTrace(failed.OperationID)
	if err != nil || recordErr != nil || traceErr != nil || resolved.State != operationResolved ||
		kept.Runtime.ImageDigest != image.old || !bytes.Equal(trace, traceAfter) || starts != 0 {
		t.Fatal("Keep current version changed the image, lost trace, or started the old image", resolved, err, recordErr, traceErr)
	}

	retry := runUpdate()
	if workerErr != nil || retry.State != operationSucceeded || retry.OperationID == failed.OperationID ||
		strings.Count(image.text("calls"), "podman pull ") != 1 || starts != 0 {
		t.Fatal("retry did not publish the cached image without starting a server", retry, workerErr)
	}
	f.failPlayers = false
	w := httptest.NewRecorder()
	s.instanceRuntimeAction(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/start", "{}"), "start")
	if w.Code != http.StatusOK || starts != 1 || f.states[id] != "active" || f.containers[id] != "running" {
		t.Fatal("normal Start did not use the updated image", w.Code, w.Body.String())
	}
}

func TestRuntimeStatusReusesBoundedConsoleEvidence(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	id := f.configs[0].ID
	f.states[id], f.containers[id] = "active", "running"
	f.failPlayers = true
	original := f.backend.command
	queries := 0
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && slices.Equal(args, []string{"exec", "minecraft-" + id, "rcon-cli", "list"}) {
			deadline, bounded := ctx.Deadline()
			if !bounded || time.Until(deadline) > 5*time.Second {
				t.Fatal("status console query is unbounded")
			}
			queries++
		}
		return original(ctx, command, args...)
	}
	ctx := context.Background()
	if !f.backend.statusConsoleUnavailable(ctx, id, true) || !f.backend.statusConsoleUnavailable(ctx, id, true) || queries != 1 {
		t.Fatal("status did not reuse unavailable console evidence", queries)
	}
	f.failPlayers = false
	if f.backend.statusConsoleUnavailable(ctx, id, false) || f.backend.statusConsoleUnavailable(ctx, id, true) || queries != 2 {
		t.Fatal("observed lifecycle transition did not invalidate prior console evidence", queries)
	}
	if f.backend.statusConsoleUnavailable(ctx, id, true) || queries != 2 {
		t.Fatal("status did not reuse healthy console evidence", queries)
	}
}

func TestContainerUpdateRecoveryKeepsReservationWhileStatusIsReadable(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	s := recoveryTestServer(t, f)
	id := f.configs[0].ID
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftContainerUpdate, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.operations.transition(journal.OperationID, operationNeedsAttention, "update_failed", "Interrupted update"); err != nil {
		t.Fatal(err)
	}
	checkReservation := func() {
		t.Helper()
		current, err := s.operations.currentMinecraftMaintenance()
		if err != nil || current == nil || current.OperationID != journal.OperationID || current.InstanceID != id || current.State != operationNeedsAttention {
			t.Fatal("recovery lost its operation reservation", current, err)
		}
	}
	stopErr := errors.New("graceful shutdown not verified")
	err = s.withContainerUpdateRecovery(id, journal.OperationID, func() error {
		if !s.operations.mu.TryLock() {
			t.Fatal("recovery blocks operation status reads")
		}
		s.operations.mu.Unlock()
		checkReservation()
		if release, err := s.lockInstanceRuntime(); !errors.Is(err, errInstanceBusy) {
			if release != nil {
				_ = release()
			}
			t.Fatal("conflicting runtime mutation was not refused", err)
		}
		if lock, err := acquirePluginMaintenanceLock(); !errors.Is(err, errPluginRuntimeLockBusy) {
			if lock != nil {
				_ = lock.Close()
			}
			t.Fatal("recovery lost the maintenance flock", err)
		}
		return stopErr
	})
	if !errors.Is(err, stopErr) {
		t.Fatal("shutdown failure was not propagated", err)
	}
	checkReservation()
}

func TestContainerUpdateRecoveryRequiresVerifiedPublication(t *testing.T) {
	f := newInstanceActivationFixture(t)
	f.activateBoth()
	s := recoveryTestServer(t, f)
	id := f.configs[0].ID
	f.failReload = 2
	if err := f.apply(id); !errors.Is(err, errInstanceRecovery) {
		t.Fatal("did not create real interrupted publication evidence", err)
	}
	path := filepath.Join(f.backend.root, id, "pending.json")
	pending, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftContainerUpdate, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.operations.transition(journal.OperationID, operationNeedsAttention, "update_failed", "Interrupted publication"); err != nil {
		t.Fatal(err)
	}
	f.states[id], f.containers[id] = "activating", ""
	f.calls = nil
	recoveryStopRequest(t, s, id, journal.OperationID, "", http.StatusConflict)
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(pending, after) || strings.Contains(strings.Join(f.calls, "\n"), "systemctl --no-block stop") {
		t.Fatal("unresolved publication was bypassed", err)
	}

	f.states[id] = "inactive"
	w := httptest.NewRecorder()
	s.adminMinecraftContainerUpdateAcknowledge(w, surfaceRequest("POST", "/v1/minecraft/instances/"+id+"/container/update/acknowledge",
		`{"operation_id":"`+journal.OperationID+`"}`))
	if w.Code != http.StatusOK {
		t.Fatal("verified stopped publication could not be recovered", w.Code, w.Body.String())
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("existing recovery mechanism did not clear recovered publication evidence", err)
	}
}

func TestNetworkApplyAfterExplicitCrashLoopRecovery(t *testing.T) {
	for _, disable := range []bool{false, true} {
		name := "remove member with unavailable console"
		if disable {
			name = "disable with automatic restart queued"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f, c := networkTransactionFixture(t, true)
			healthy, unhealthy := f.configs[0].ID, f.configs[1].ID
			c.Members = []string{healthy, unhealthy}
			if err := networkApply(ctx, f.backend, c); err != nil {
				t.Fatal(err)
			}
			s := recoveryTestServer(t, f)
			h := networkLifecycleControls(f)
			f.states[healthy], f.containers[healthy] = "active", "running"
			f.states[unhealthy], f.containers[unhealthy] = "active", "running"
			if disable {
				f.states[unhealthy], f.containers[unhealthy] = "activating", ""
				c.Enabled, c.Members = false, nil
			} else {
				c.Members = []string{healthy}
			}
			stops := 0
			original := f.backend.command
			f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
				if command == "systemctl" && args[len(args)-1] == "minecraft-"+unhealthy+".service" {
					if args[0] == "show" && disable && stops == 0 {
						return []byte("LoadState=loaded\nActiveState=activating\nSubState=auto-restart\nJob=24\n"), nil
					}
					if slices.Equal(args, []string{"--no-block", "stop", "--", "minecraft-" + unhealthy + ".service"}) {
						stops++
						f.states[unhealthy], f.containers[unhealthy] = "failed", ""
						return nil, nil
					}
					if args[0] == "reset-failed" {
						f.states[unhealthy] = "inactive"
						return nil, nil
					}
				}
				if command == "podman" && slices.Equal(args, []string{"exec", "minecraft-" + unhealthy, "rcon-cli", "list"}) {
					return nil, errors.New("runner console unavailable")
				}
				return original(ctx, command, args...)
			}
			apply := func() *httptest.ResponseRecorder {
				t.Helper()
				data, err := json.Marshal(c)
				if err != nil {
					t.Fatal(err)
				}
				w := httptest.NewRecorder()
				s.minecraftNetworkConfigure(w, surfaceRequest("PUT", "/v1/minecraft/network", string(data)))
				return w
			}
			w := apply()
			var refusal struct {
				ID string `json:"network_stop_instance_id"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &refusal); err != nil || w.Code != http.StatusConflict || refusal.ID != unhealthy ||
				h.published || len(h.stops) != 0 || len(h.starts) != 0 || len(h.signaled) != 0 || stops != 0 {
				t.Fatal("Network disrupted a server or omitted the affected ID during preflight", w.Code, w.Body.String())
			}
			review := recoveryStopRequest(t, s, unhealthy, "", "", http.StatusOK)
			if review.Reason != "players_unknown" || review.StopConfirmation == "" || stops != 0 {
				t.Fatal("Network member was interrupted without explicit approval", review)
			}
			if result := recoveryStopRequest(t, s, unhealthy, "", review.StopConfirmation, http.StatusOK); !result.OK || stops != 1 {
				t.Fatal("could not stop the unhealthy member", result, stops)
			}
			if w = apply(); w.Code != http.StatusOK {
				t.Fatal("Network Apply could not proceed after separate Stop recovery", w.Code, w.Body.String())
			}
			n, err := networkRead(f.backend)
			r, recordErr := f.backend.readRecord(unhealthy)
			if err != nil || recordErr != nil || n.Config.Enabled == disable || r.NetworkMember || f.states[unhealthy] != "inactive" ||
				!slices.Equal(h.stops, []string{healthy}) || !slices.Equal(h.starts, []string{healthy}) || f.states[healthy] != "active" {
				t.Fatal("removed server restarted or healthy server was not restored", n.Config, h.stops, h.starts, err, recordErr)
			}
		})
	}
}
