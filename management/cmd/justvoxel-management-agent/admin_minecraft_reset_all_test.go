package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// All commands are simulated. Data and preservation assertions use real files
// under the fixture root; no host runtime is touched.
type resetAllFixture struct {
	*startOverFixture
	scopes      map[string]string
	removedData map[string]int
	failData    string
}

func newResetAllFixture(t *testing.T, n int) *resetAllFixture {
	t.Helper()
	x := &resetAllFixture{startOverFixture: newStartOverFixture(t, n), scopes: map[string]string{}, removedData: map[string]int{}}
	b := x.f.x.b
	base := b.command
	b.pause = func(context.Context, time.Duration) error { return nil }
	b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "nsenter" && len(args) > 3 && args[2] == "bash" {
			scope := x.scopes[args[len(args)-1]]
			if scope == "" {
				scope = "internal"
			}
			return []byte(scope), nil
		}
		if command == "nsenter" && len(args) > 6 && args[2] == instanceRuntimeHelper && args[3] == "restore-validate" {
			return nil, nil // Model exact mount validation with the data leaf absent.
		}
		if command == "nsenter" && len(args) > 6 && args[2] == instanceDeleteHelper {
			id, action, path := args[4], args[3], args[6]
			var st syscall.Stat_t
			err := syscall.Stat(path, &st)
			if action == "inspect" {
				if err != nil {
					return nil, err
				}
				return []byte(fmt.Sprintf(`{"identity":"%d:%d"}`, st.Dev, st.Ino)), nil
			}
			j, e := b.deleteJournal(id)
			if e != nil || j.ResetPolicy != "reset_all" || !validResetAllDataPolicy(j.DataScope, j.DataAction) {
				t.Fatal("mutation/verification without durable policy", j, e)
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			if err == nil && fmt.Sprintf("%d:%d", st.Dev, st.Ino) != j.DataIdentity {
				return nil, errInstanceRecovery
			}
			if action == "absent" {
				if err == nil {
					return nil, errInstanceRecovery
				}
				return nil, nil
			}
			if action == "verify" {
				return nil, nil
			}
			if action != "remove" || j.DataAction != "delete" {
				t.Fatal("unsafe data action", args, j)
			}
			if x.failData == id {
				return nil, errors.New("simulated data interruption")
			}
			if err == nil {
				x.removedData[id]++
			}
			return nil, os.RemoveAll(path)
		}
		return base(ctx, command, args...)
	}
	return x
}
func (x *resetAllFixture) review(t *testing.T) startOverPlan {
	t.Helper()
	p, err := x.f.x.b.planApplianceRetirement(context.Background(), "reset_all", x.s.operations)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func (x *resetAllFixture) execute(t *testing.T, p startOverPlan, confirm bool) (operationJournal, error) {
	t.Helper()
	op, _, err := x.s.operations.beginMinecraftReset(p.PlanFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	err = executeMinecraftResetAll(context.Background(), x.s, op.OperationID, p.PlanFingerprint, confirm, session{})
	result, e := x.s.operations.get(op.OperationID)
	if e != nil {
		t.Fatal(e)
	}
	return result, err
}

func assertResetAllTrace(t *testing.T, store *operationStore, id string, stages ...string) {
	t.Helper()
	raw, err := store.readTrace(id)
	if err != nil {
		t.Fatal(err)
	}
	trace := string(raw)
	for _, stage := range stages {
		_, rest, found := strings.Cut(trace, "STAGE "+stage+"\n")
		if !found {
			t.Fatalf("missing or out-of-order stage %q in trace %s", stage, raw)
		}
		trace = rest
	}
}

func TestResetAllRuntimeLockContention(t *testing.T) {
	for _, scenario := range []string{"release", "timeout", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := newResetAllFixture(t, 2)
				running, stopped := x.f.x.records[0].Runtime.ID, x.f.x.records[1].Runtime.ID
				x.f.x.states[running] = "running"
				p := x.review(t)
				if len(p.Participants) != 2 || p.Participants[0].State != "running" || p.Participants[1].State != "stopped" {
					t.Fatal(p.Participants)
				}
				store := x.s.operations
				op, _, err := store.beginMinecraftReset(p.PlanFingerprint)
				if err != nil {
					t.Fatal(err)
				}
				holder, err := acquirePluginRuntimeLock()
				if err != nil {
					t.Fatal(err)
				}
				defer holder.Close()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				const contentionDuration = 200 * time.Millisecond
				if scenario != "timeout" {
					go func() {
						time.Sleep(contentionDuration)
						raw, err := store.readTrace(op.OperationID)
						if err != nil || !strings.Contains(string(raw), "STAGE "+resetLockBusy+"\n") {
							t.Errorf("reset had not reported contention while the lock was held: %s (%v)", raw, err)
						}
						if _, _, err := store.beginMinecraftMaintenance(p.PlanFingerprint, operationTypePluginInstall); !errors.Is(err, errMinecraftResetOperationBusy) {
							t.Errorf("competing maintenance was allowed while reset waited: %v", err)
						}
						if scenario == "release" {
							if err := holder.Close(); err != nil {
								t.Error(err)
							}
						} else {
							cancel()
						}
					}()
				}

				x.f.x.calls = nil
				started := time.Now()
				err = executeMinecraftResetAll(ctx, x.s, op.OperationID, p.PlanFingerprint, false, session{})
				elapsed := time.Since(started)
				current, readErr := store.get(op.OperationID)
				if readErr != nil {
					t.Fatal(readErr)
				}
				switch scenario {
				case "release":
					if err != nil || current.State != operationSucceeded ||
						elapsed < contentionDuration || elapsed >= minecraftResetLockRetryWindow {
						t.Fatal("reset did not succeed with its own reservation after contention", current, err, elapsed)
					}
					assertResetAllTrace(t, store, op.OperationID, resetRevalidating, resetLockAcquiring, resetLockBusy)
					for _, id := range []string{running, stopped} {
						assertResetParticipantRetired(t, x.f, id)
					}
					return
				case "timeout":
					if !errors.Is(err, errPluginRuntimeLockBusy) || current.Status != resetLockBusy || elapsed != 10*time.Second {
						t.Fatal("contention did not reach the bounded timeout", current, err, elapsed)
					}
				case "cancel":
					if !errors.Is(err, context.Canceled) || current.Status != resetInterrupted || elapsed != contentionDuration {
						t.Fatal("reset did not stop waiting on cancellation", current, err, elapsed)
					}
				}
				if current.State != operationNeedsAttention || current.Stage != "interrupted" ||
					len(startOverMutations(x.f.x.calls)) != 0 || x.f.x.states[running] != "running" || x.f.x.states[stopped] != "stopped" {
					t.Fatal("waiting for the lock disrupted the reviewed instances", current, x.f.x.calls)
				}
				assertResetAllTrace(t, store, op.OperationID, resetRevalidating, resetLockAcquiring, resetLockBusy, current.Status)
				if _, _, err := store.beginMinecraftMaintenance(p.PlanFingerprint, operationTypePluginInstall); !errors.Is(err, errMinecraftResetOperationBusy) {
					t.Fatal("interrupted reset lost its reservation", err)
				}
				if other, err := acquirePluginRuntimeLock(); !errors.Is(err, errPluginRuntimeLockBusy) {
					if other != nil {
						other.Close()
					}
					t.Fatal("the original maintenance lock was not retained", err)
				}
				if scenario != "timeout" {
					return
				}
				if err := holder.Close(); err != nil {
					t.Fatal(err)
				}

				next := x.review(t)
				if next.PlanFingerprint != p.PlanFingerprint {
					t.Fatal("lock contention changed the reviewed plan")
				}
				body, _ := json.Marshal(adminMinecraftResetApplyRequest{PlanFingerprint: next.PlanFingerprint})
				rr := httptest.NewRecorder()
				x.s.adminMinecraftResetAllApply(rr, surfaceRequest("POST", "/v1/admin/reset/minecraft/apply", string(body)))
				if rr.Code != 202 {
					t.Fatal(rr.Code, rr.Body.String())
				}
				synctest.Wait()
				finished, err := store.get(op.OperationID)
				if err != nil || finished.State != operationSucceeded {
					t.Fatal("Continue removal did not finish the original reset", finished, err)
				}
				for _, id := range []string{running, stopped} {
					assertResetParticipantRetired(t, x.f, id)
				}
			})
		})
	}
}

func TestResetAllUnavailableRuntimeLockFailsImmediately(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := newResetAllFixture(t, 1)
		p := x.review(t)
		privateTarget := filepath.Join(t.TempDir(), "private-target")
		if err := os.Symlink(privateTarget, pluginRuntimeLockPath); err != nil {
			t.Fatal(err)
		}
		x.f.x.calls = nil
		started := time.Now()
		op, err := x.execute(t, p, false)
		if !errors.Is(err, syscall.ELOOP) || op.State != operationNeedsAttention ||
			op.Stage != "interrupted" || op.Status != resetLockUnavailable || time.Since(started) != 0 ||
			len(x.f.x.calls) != 0 {
			t.Fatal("invalid maintenance lock was retried or runtime was touched", op, err, x.f.x.calls)
		}
		assertResetAllTrace(t, x.s.operations, op.OperationID, resetRevalidating, resetLockAcquiring, resetLockUnavailable)
		raw, err := x.s.operations.readTrace(op.OperationID)
		if err != nil || strings.Contains(string(raw), privateTarget) || strings.Contains(string(raw), resetLockBusy) {
			t.Fatal("lock diagnostic leaked details or reported contention", string(raw), err)
		}
	})
}

func TestResetAllReportsCompetingMaintenance(t *testing.T) {
	x := newResetAllFixture(t, 2)
	p := x.review(t)
	competing, _, err := x.s.operations.beginMinecraftMaintenance(p.PlanFingerprint, operationTypePluginInstall)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := acquirePluginRuntimeLock()
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	x.f.x.calls = nil
	body, _ := json.Marshal(adminMinecraftResetApplyRequest{PlanFingerprint: p.PlanFingerprint})
	rr := httptest.NewRecorder()
	x.s.adminMinecraftResetAllApply(rr, surfaceRequest("POST", "/v1/admin/reset/minecraft/apply", string(body)))
	if rr.Code != 409 || !strings.Contains(rr.Body.String(), resetBlocked) ||
		!strings.Contains(rr.Body.String(), competing.OperationID) || len(x.f.x.calls) != 0 {
		t.Fatal("active maintenance was overlooked or misdiagnosed", rr.Code, rr.Body.String(), x.f.x.calls)
	}
}

func TestResetAllTwoServersStorageAndPreservation(t *testing.T) {
	for _, storage := range []struct{ name, scope string }{
		{"internal", "internal"}, {"external", "external"}, {"usb", "external"},
		{"nfs", "network"}, {"smb", "network"}, {"unknown", "unknown"},
	} {
		t.Run(storage.name, func(t *testing.T) {
			scope := storage.scope
			x := newResetAllFixture(t, 2)
			b := x.f.x.b
			x.f.x.states[x.f.x.records[0].Runtime.ID] = "running"
			x.scopes[x.f.x.records[1].Storage.DataPath] = scope
			modern := x.setBackupPlacement(t, 0, true)
			before := map[string][]byte{}
			// Both archive formats and their recognition metadata must survive.
			for _, path := range []string{filepath.Join(modern.Path, "archive.tar.gz"), filepath.Join(modern.Path, "archive.tar.gz.json"), filepath.Join(x.f.x.snapshot.BackupPath, "archive.tar.gz"), filepath.Join(x.f.x.snapshot.BackupPath, "archive.tar.gz.json"), filepath.Join(startOverPolicyRoot, "authentication.env"), filepath.Join(startOverPolicyRoot, "webui-users.json"), filepath.Join(startOverPolicyRoot, "storage-mounts"), filepath.Join(startOverPolicyRoot, "smb-backup.credentials"), startOverFstabPath} {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("keep "+path), 0600); err != nil {
					t.Fatal(err)
				}
				before[path], _ = os.ReadFile(path)
			}
			for _, r := range x.f.x.records {
				if err := os.WriteFile(filepath.Join(r.Storage.DataPath, "world"), []byte("world"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p := x.review(t)
			if len(p.Participants) != 2 || p.Participants[0].State != "running" || p.Participants[1].State != "stopped" {
				t.Fatal(p.Participants)
			}
			op, err := x.execute(t, p, false)
			if err != nil || op.State != operationSucceeded || op.InstanceID != "" {
				t.Fatal(op, err)
			}
			for i, r := range x.f.x.records {
				_, err := os.Stat(r.Storage.DataPath)
				if i == 0 || scope == "internal" {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatal("internal data survived", err)
					}
				} else if err != nil {
					t.Fatal("preserved data lost", err)
				}
				for _, path := range []string{filepath.Join(b.root, r.Runtime.ID), filepath.Join(b.identities().directory, r.Runtime.ID+".json"), filepath.Join(b.identities().directory, "names", r.Runtime.ID+".json"), b.deletePath(r.Runtime.ID), filepath.Join(b.quadlets, "minecraft-"+r.Runtime.ID+".container"), filepath.Join(instanceBackupUnits, instanceBackupUnit(r.Runtime.ID, "service")), filepath.Join(instanceBackupUnits, instanceBackupUnit(r.Runtime.ID, "timer"))} {
					if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
						t.Fatal("retired state survived", path, err)
					}
				}
			}
			for path, want := range before {
				got, err := os.ReadFile(path)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatal("preservation failure", path, err)
				}
			}
			for _, name := range []string{"justvoxel.conf", "minecraft-backup.env"} {
				if _, err := os.Stat(filepath.Join(startOverPolicyRoot, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("active policy survived", err)
				}
			}
			empty := x.review(t)
			if len(empty.entries) != 0 {
				t.Fatal("final inventory not empty")
			}
		})
	}
}

func TestResetAllInstanceCountsPlanApplyAndEmptyState(t *testing.T) {
	for _, count := range []int{0, 1, 2, 3, 5, 11, 25, 35, 99} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			x := newResetAllFixture(t, count)
			want := make(map[string]startOverParticipant, count)
			scopes := []string{"internal", "external", "network", "unknown"}
			for i, r := range x.f.x.records {
				id := r.Runtime.ID
				scope, action := scopes[i%len(scopes)], "preserve"
				if scope == "internal" {
					action = "delete"
					x.f.x.states[id] = "running"
				}
				x.scopes[r.Storage.DataPath] = scope
				want[id] = startOverParticipant{ID: id, State: x.f.x.states[id], DataScope: scope, DataAction: action}
				if err := os.WriteFile(filepath.Join(r.Storage.DataPath, "world"), []byte(id), 0600); err != nil {
					t.Fatal(err)
				}
			}
			backup := filepath.Join(x.f.x.snapshot.BackupPath, "archive.tar.gz")
			if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(backup, []byte("backup archive"), 0600); err != nil {
				t.Fatal(err)
			}

			p := x.review(t)
			if !p.OK || p.PlanFingerprint == "" || len(p.Participants) != count || p.TotalPlayersOnline != 0 ||
				p.BackupAction != "preserve" || p.StorageLayoutAction != "preserve" {
				t.Fatalf("unexpected review for %d participants: %d participants, %d players", count, len(p.Participants), p.TotalPlayersOnline)
			}
			seen := make(map[string]bool, count)
			for _, participant := range p.Participants {
				expected, ok := want[participant.ID]
				if !ok || seen[participant.ID] || participant.State != expected.State ||
					participant.DataScope != expected.DataScope || participant.DataAction != expected.DataAction {
					t.Fatalf("unexpected reviewed participant: %+v, want %+v", participant, expected)
				}
				seen[participant.ID] = true
			}
			if mutations := startOverMutations(x.f.x.calls); len(mutations) != 0 {
				t.Fatal("review mutated runtime", mutations)
			}
			op, err := x.execute(t, p, false)
			if err != nil || op.State != operationSucceeded || op.Stage != "complete" {
				t.Fatal(op, err)
			}
			for _, r := range x.f.x.records {
				id := r.Runtime.ID
				assertResetParticipantRetired(t, x.f, id)
				if want[id].DataAction == "delete" {
					if _, err := os.Lstat(r.Storage.DataPath); !errors.Is(err, os.ErrNotExist) || x.removedData[id] != 1 {
						t.Fatalf("%s data removal count = %d, stat error = %v", id, x.removedData[id], err)
					}
				} else if world, err := os.ReadFile(filepath.Join(r.Storage.DataPath, "world")); err != nil || string(world) != id || x.removedData[id] != 0 {
					t.Fatalf("%s preserved world changed: %q, %v", id, world, err)
				}
			}
			for path, contents := range map[string]string{backup: "backup archive", startOverFstabPath: "preserve-test-evidence"} {
				if data, err := os.ReadFile(path); err != nil || string(data) != contents {
					t.Fatalf("preserved file %s changed: %q, %v", path, data, err)
				}
			}
			if empty := x.review(t); len(empty.Participants) != 0 || len(empty.entries) != 0 {
				t.Fatal("final inventory not empty", empty.Participants)
			}
		})
	}
}

func TestResetAllFactoryResetExclusionPreservesEvidence(t *testing.T) {
	for _, state := range []operationState{operationQueued, operationNeedsAttention} {
		t.Run(string(state), func(t *testing.T) {
			x := newResetAllFixture(t, 2)
			p := x.review(t)
			op, _, err := x.s.operations.beginFactoryReset(testFactoryResetFingerprint)
			if err != nil {
				t.Fatal(err)
			}
			entries, _, err := x.f.x.b.factoryResetParticipants(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			evidence := factoryResetInstancesJournal{Schema: 1, OperationID: op.OperationID, Entries: entries}
			path := factoryResetEvidencePath(x.s, op.OperationID)
			if err = x.f.x.b.writeJSON(path, evidence, false); err != nil {
				t.Fatal(err)
			}
			if state == operationNeedsAttention {
				if _, err = x.s.operations.transition(op.OperationID, state, "interrupted", "Interrupted Factory Reset."); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(adminMinecraftResetApplyRequest{PlanFingerprint: p.PlanFingerprint, ConfirmPlayers: true})
			rr := httptest.NewRecorder()
			x.s.adminMinecraftResetAllApply(rr, surfaceRequest("POST", "/v1/admin/reset/minecraft/apply", string(body)))
			category := resetBlocked
			if state == operationNeedsAttention {
				category = resetUnfinished
			}
			if rr.Code != 409 || !strings.Contains(rr.Body.String(), category) || !strings.Contains(rr.Body.String(), op.OperationID) {
				t.Fatal("competing Reset Minecraft accepted", rr.Code, rr.Body.String())
			}
			if current, e := x.s.operations.currentFactoryReset(); e != nil || current == nil || current.OperationID != op.OperationID || current.State != state {
				t.Fatal("Factory Reset recovery changed", current, e)
			}
			if current, e := x.s.operations.currentMinecraftReset(); e != nil || current != nil {
				t.Fatal("Reset Minecraft stole recovery", current, e)
			}
			after, err := os.ReadFile(path)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("Factory Reset evidence changed", err)
			}
			for _, call := range x.f.x.calls {
				if strings.Contains(call, "systemctl stop") || strings.Contains(call, "podman rm") || strings.Contains(call, "instance-delete remove") {
					t.Fatal("competing reset mutated runtime", call)
				}
			}
		})
	}
}
func TestResetAllStaleReviewRefusesBeforeMutation(t *testing.T) {
	for _, change := range []string{"config", "storage", "scope", "participant", "job-query"} {
		t.Run(change, func(t *testing.T) {
			x := newResetAllFixture(t, 2)
			p := x.review(t)
			b := x.f.x.b
			switch change {
			case "config":
				if err := os.WriteFile(filepath.Join(startOverPolicyRoot, "justvoxel.conf"), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "storage":
				path := x.f.x.records[0].Storage.DataPath
				if err := os.Rename(path, path+"-old"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			case "scope":
				x.scopes[x.f.x.records[0].Storage.DataPath] = "external"
			case "participant":
				if err := os.Remove(filepath.Join(b.identities().directory, x.f.x.records[0].Runtime.ID+".json")); err != nil {
					t.Fatal(err)
				}
			case "job-query":
				x.fail = "systemctl show --property=Job --value -- minecraft-"
			}
			x.f.x.calls = nil
			op, err := x.execute(t, p, false)
			if err == nil || op.State != operationNeedsAttention || len(startOverMutations(x.f.x.calls)) != 0 {
				t.Fatal("stale review mutated", op, err, x.f.x.calls)
			}
			assertResetAllTrace(t, x.s.operations, op.OperationID, resetRevalidating, resetLockAcquiring, op.Status)
			if change == "job-query" {
				raw, err := x.s.operations.readTrace(op.OperationID)
				if err != nil || !strings.HasPrefix(op.Status, resetRuntime) ||
					strings.Contains(string(raw), "/host/path") || strings.Contains(string(raw), "RCON_PASSWORD=secret") {
					t.Fatal("failed job query was not reported as a sanitized runtime verification failure", op.Status, string(raw), err)
				}
			}
		})
	}
}
func TestResetAllOnlinePlayersAcrossParticipants(t *testing.T) {
	for _, confirmed := range []bool{false, true} {
		t.Run(fmt.Sprint(confirmed), func(t *testing.T) {
			x := newResetAllFixture(t, 2)
			id := x.f.x.records[1].Runtime.ID
			x.f.x.states[id] = "running"
			x.players = "There are 1 of a max of 20 players online: Alex"
			p := x.review(t)
			if p.TotalPlayersOnline != 1 || p.Participants[1].PlayersOnline != 1 {
				t.Fatal(p.Participants)
			}
			x.f.x.calls = nil
			op, err := x.execute(t, p, confirmed)
			if !confirmed {
				if err == nil || len(startOverMutations(x.f.x.calls)) != 0 {
					t.Fatal("unconfirmed interruption", err)
				}
			} else {
				calls := strings.Join(x.f.x.calls, "\n")
				if err != nil || op.State != operationSucceeded || !strings.Contains(calls, "minecraft-"+id+" rcon-cli say Server shutting down in 60 seconds") {
					t.Fatal("graceful interruption missing", err, calls)
				}
			}
		})
	}
}
func TestResetAllContinueSameOperationResumesIncompleteFirst(t *testing.T) {
	x := newResetAllFixture(t, 3)
	resetNetworkFixture(t, x.f.x.b)
	p := x.review(t)
	first, second, third := p.entries[0].ID, p.entries[1].ID, p.entries[2].ID
	x.failData = second
	op, err := x.execute(t, p, false)
	if err == nil || op.State != operationNeedsAttention || x.removedData[first] != 1 || x.removedData[third] != 0 {
		t.Fatal(op, err, x.removedData)
	}
	b := x.f.x.b
	j, err := b.deleteJournal(second)
	if err != nil || j.ResetPolicy != "reset_all" || j.Stage != "runtime_retired" || j.DataAction != "delete" {
		t.Fatal(j, err)
	}
	if _, _, err := x.s.operations.beginSetup(testSetupFingerprint); err == nil {
		t.Fatal("setup allowed during removal")
	}
	x.failData = ""
	next := x.review(t)
	if len(next.entries) != 2 || next.Participants[0].ID != second {
		t.Fatal("completed participant reintroduced", next.Participants)
	}
	retry, err := x.s.operations.retryMinecraftReset(op.OperationID, next.PlanFingerprint)
	if err != nil || retry.OperationID != op.OperationID {
		t.Fatal(retry, err)
	}
	if err = executeMinecraftResetAll(context.Background(), x.s, retry.OperationID, next.PlanFingerprint, false, session{}); err != nil {
		t.Fatal(err)
	}
	finished, err := x.s.operations.get(op.OperationID)
	if err != nil || finished.OperationID != op.OperationID || finished.State != operationSucceeded {
		t.Fatal("continuation did not complete the original persistent operation", finished, err)
	}
	for _, id := range []string{first, second, third} {
		if x.removedData[id] != 1 {
			t.Fatal("duplicate or missing data removal", x.removedData)
		}
	}
}
func TestResetAllReviewAfterDataRemovalBeforeStageSave(t *testing.T) {
	x := newResetAllFixture(t, 1)
	b := x.f.x.b
	j := x.review(t).entries[0]
	if err := b.writeJSON(b.deletePath(j.ID), j, false); err != nil {
		t.Fatal(err)
	}
	if err := b.retireInstanceRuntime(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	j.Stage = "runtime_retired"
	if err := b.writeJSON(b.deletePath(j.ID), j, true); err != nil {
		t.Fatal(err)
	}
	if err := b.removeInstanceData(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	reviewed := x.review(t) // Must inspect, never reclassify or recreate the missing data.
	if reviewed.Participants[0].DataAction != "delete" {
		t.Fatal(reviewed.Participants)
	}
	if _, err := x.execute(t, reviewed, false); err != nil {
		t.Fatal(err)
	}
}
func TestResetAllAdminReviewIgnoresSelectionAndRequiresAdministrator(t *testing.T) {
	x := newResetAllFixture(t, 2)
	var fingerprint string
	for _, query := range []string{"", "?server=jv-family1", "?server=jv-sibling", "?server=invalid&server=another"} {
		r := httptest.NewRequest("POST", "/v1/admin/reset/minecraft/plan"+query, nil)
		r = r.WithContext(context.WithValue(r.Context(), peerUIDKey{}, uint32(0)))
		w := httptest.NewRecorder()
		x.s.adminMinecraftResetAllPlan(w, r)
		var p minecraftResetAllPlan
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Participants) != 2 {
			t.Fatal(w.Code, w.Body.String())
		}
		if fingerprint != "" && p.PlanFingerprint != fingerprint {
			t.Fatal("selected server changed plan")
		}
		fingerprint = p.PlanFingerprint
	}
	w := httptest.NewRecorder()
	x.s.adminMinecraftResetAllPlan(w, httptest.NewRequest("POST", "/v1/admin/reset/minecraft/plan", nil))
	if w.Code == 200 {
		t.Fatal("unauthenticated administrator route")
	}
}

func TestResetAllApplyRejectsStaleReviewWithoutCreatingOperation(t *testing.T) {
	x := newResetAllFixture(t, 2)
	p := x.review(t)
	x.scopes[x.f.x.records[0].Storage.DataPath] = "unknown"
	raw, _ := json.Marshal(adminMinecraftResetApplyRequest{PlanFingerprint: p.PlanFingerprint})
	r := httptest.NewRequest("POST", "/v1/admin/reset/minecraft/apply", strings.NewReader(string(raw)))
	r = r.WithContext(context.WithValue(r.Context(), peerUIDKey{}, uint32(0)))
	w := httptest.NewRecorder()
	x.f.x.calls = nil
	x.s.adminMinecraftResetAllApply(w, r)
	if w.Code != 409 || len(startOverMutations(x.f.x.calls)) != 0 {
		t.Fatal(w.Code, w.Body.String(), x.f.x.calls)
	}
	current, err := x.s.operations.currentMinecraftReset()
	if err != nil || current != nil {
		t.Fatal("stale Apply created an operation", current, err)
	}
}
func TestResetAllPersistedPolicyIsolation(t *testing.T) {
	for _, action := range []string{"delete", "preserve", "", "start_over", "anything"} {
		name := action
		if name == "" {
			name = "empty"
		}
		// An unnamed subtest gets #00 in t.TempDir(), which is intentionally
		// rejected by immutable runtime placement validation.
		t.Run(name, func(t *testing.T) {
			x := newResetAllFixture(t, 1)
			b := x.f.x.b
			j := x.review(t).entries[0]
			j.DataAction = action
			if err := b.writeJSON(b.deletePath(j.ID), j, false); err != nil {
				t.Fatal(err)
			}
			_, err := b.deleteJournal(j.ID)
			if (err == nil) != (action == "delete") {
				t.Fatal("invalid reset_all action accepted", action, err)
			}
			if _, err := b.planStartOver(context.Background()); err == nil {
				t.Fatal("Start Over accepted destructive reset_all journal")
			}
		})
	}
}
func TestResetAllFinalProofRejectsOrphanRuntime(t *testing.T) {
	x := newResetAllFixture(t, 1)
	p := x.review(t)
	base := x.f.x.b.command
	orphan := false
	x.f.x.b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "podman" && args[0] == "rm" {
			orphan = true
		}
		if orphan && command == "podman" && args[0] == "ps" && args[3] == "name=^minecraft-jv-" {
			return []byte("minecraft-jv-orphan1"), nil
		}
		return base(ctx, command, args...)
	}
	op, err := x.execute(t, p, false)
	if err == nil || op.State != operationNeedsAttention {
		t.Fatal("orphan runtime accepted", op, err)
	}
	if _, err := os.Stat(filepath.Join(startOverPolicyRoot, "justvoxel.conf")); err != nil {
		t.Fatal("policy cleaned before empty proof", err)
	}
}
func TestResetAllBackupPathCannotBeDeletedWithData(t *testing.T) {
	x := newResetAllFixture(t, 1)
	p := x.review(t)
	if err := resetAllBackupSeparation(p.entries, filepath.Join(p.entries[0].Record.Storage.DataPath, "backups")); err == nil {
		t.Fatal("backup path within deleted data accepted")
	}
}
func TestResetAllOperationReloadKeepsMaintenanceAndSameID(t *testing.T) {
	x := newResetAllFixture(t, 1)
	p := x.review(t)
	op, _, err := x.s.operations.beginMinecraftReset(p.PlanFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = x.s.operations.transition(op.OperationID, operationValidating, "revalidating", "Revalidating"); err != nil {
		t.Fatal(err)
	}
	// Model a restart after durable intent, before stopping the still-running server.
	j := p.entries[0]
	x.f.x.states[j.ID] = "running"
	if err = x.f.x.b.writeJSON(x.f.x.b.deletePath(j.ID), j, false); err != nil {
		t.Fatal(err)
	}
	base := filepath.Dir(filepath.Dir(x.s.operations.operationsDir))
	if err = x.s.operations.close(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := openOperationStore(base)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.close()
	x.s.operations = reloaded
	current, err := reloaded.currentMinecraftReset()
	if err != nil || current == nil || current.OperationID != op.OperationID || current.InstanceID != "" || current.State != operationNeedsAttention {
		t.Fatal(current, err)
	}
	if _, _, err = reloaded.beginSetup(testSetupFingerprint); err == nil {
		t.Fatal("setup allowed after reload")
	}
	review := x.review(t)
	resumed, err := reloaded.retryMinecraftReset(current.OperationID, review.PlanFingerprint)
	if err != nil || resumed.OperationID != op.OperationID {
		t.Fatal(resumed, err)
	}
	if err = executeMinecraftResetAll(context.Background(), x.s, resumed.OperationID, review.PlanFingerprint, false, session{}); err != nil {
		t.Fatal(err)
	}
}

func TestResetAllCompletedDataStageRequiresActualAbsence(t *testing.T) {
	x := newResetAllFixture(t, 1)
	b := x.f.x.b
	j := x.review(t).entries[0]
	j.Stage = "data_removed"
	if err := b.writeJSON(b.deletePath(j.ID), j, false); err != nil {
		t.Fatal(err)
	}
	if err := b.checkRetirementDataPolicy(context.Background(), j); err == nil {
		t.Fatal("completed stage accepted surviving internal data")
	}
}

func TestResetAllRecoveryStagesReuseExactPolicy(t *testing.T) {
	for _, scope := range []string{"internal", "external", "network", "unknown"} {
		for _, stage := range []string{"intent", "runtime_retired", "data_removed", "data_removed_identity_cleanup", "identity_retired"} {
			t.Run(scope+"-"+stage, func(t *testing.T) {
				x := newResetAllFixture(t, 1)
				b := x.f.x.b
				x.scopes[x.f.x.records[0].Storage.DataPath] = scope
				j := x.review(t).entries[0]
				if err := b.persistResetAllIntent(context.Background(), j); err != nil {
					t.Fatal(err)
				}
				if stage != "intent" {
					if err := b.retireInstanceRuntime(context.Background(), j); err != nil {
						t.Fatal(err)
					}
					j.Stage = "runtime_retired"
					if err := b.writeJSON(b.deletePath(j.ID), j, true); err != nil {
						t.Fatal(err)
					}
				}
				if strings.HasPrefix(stage, "data_removed") || stage == "identity_retired" {
					if err := b.applyInstanceRetirementDataPolicy(context.Background(), j); err != nil {
						t.Fatal(err)
					}
					j.Stage = "data_removed"
					if err := b.writeJSON(b.deletePath(j.ID), j, true); err != nil {
						t.Fatal(err)
					}
				}
				if stage == "data_removed_identity_cleanup" || stage == "identity_retired" {
					if err := b.retireInstanceStateAndIdentity(j); err != nil {
						t.Fatal(err)
					}
					if stage == "identity_retired" {
						j.Stage = stage
					}
					if err := b.writeJSON(b.deletePath(j.ID), j, true); err != nil {
						t.Fatal(err)
					}
				}
				base := b.command
				b.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
					if command == "nsenter" && len(args) > 3 && args[2] == "bash" {
						t.Fatal("recovery attempted to reclassify durable data policy")
					}
					return base(ctx, command, args...)
				}
				p := x.review(t)
				if len(p.entries) != 1 || !reflect.DeepEqual(p.entries[0], j) {
					t.Fatal("journal evidence changed during recovery", p.entries, j)
				}
				if _, err := b.planStartOver(context.Background()); err == nil {
					t.Fatal("Start Over adopted reset_all evidence")
				}
				if _, err := x.execute(t, p, false); err != nil {
					t.Fatal(err)
				}
				_, err := os.Stat(j.Record.Storage.DataPath)
				if (j.DataAction == "delete" && !errors.Is(err, os.ErrNotExist)) || (j.DataAction == "preserve" && err != nil) {
					t.Fatal("durable data policy was not honored", j.DataScope, j.DataAction, err)
				}
			})
		}
	}
}

func TestResetAllRecoveryRejectsReplacementArtifacts(t *testing.T) {
	for _, artifact := range []string{"environment", "quadlet", "identity", "name", "data"} {
		t.Run(artifact, func(t *testing.T) {
			x := newResetAllFixture(t, 1)
			b := x.f.x.b
			j := x.review(t).entries[0]
			if err := b.persistResetAllIntent(context.Background(), j); err != nil {
				t.Fatal(err)
			}
			if err := b.retireInstanceRuntime(context.Background(), j); err != nil {
				t.Fatal(err)
			}
			j.Stage = "runtime_retired"
			if err := b.writeJSON(b.deletePath(j.ID), j, true); err != nil {
				t.Fatal(err)
			}
			dir, env, q := b.paths(j.ID)
			path := map[string]string{"environment": env, "quadlet": q, "identity": filepath.Join(b.identities().directory, j.ID+".json"), "name": filepath.Join(b.identities().directory, "names", j.ID+".json")}[artifact]
			if artifact == "data" {
				if err := os.Rename(j.Record.Storage.DataPath, j.Record.Storage.DataPath+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(j.Record.Storage.DataPath, 0700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
				t.Fatal(dir, err)
			}
			if _, err := b.planApplianceRetirement(context.Background(), "reset_all"); err == nil {
				t.Fatal("replacement artifact accepted", artifact)
			}
		})
	}
}

func TestResetAllPlanFailureWithoutRecoveryDoesNotPromiseContinuation(t *testing.T) {
	x := newResetAllFixture(t, 2)
	if err := os.Remove(filepath.Join(x.f.x.b.identities().directory, x.f.x.records[0].Runtime.ID+".json")); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/v1/admin/reset/minecraft/plan", nil)
	r = r.WithContext(context.WithValue(r.Context(), peerUIDKey{}, uint32(0)))
	w := httptest.NewRecorder()
	x.f.x.calls = nil
	x.s.adminMinecraftResetAllPlan(w, r)
	if w.Code != 409 || strings.Contains(w.Body.String(), "Continue removal") || !strings.Contains(w.Body.String(), resetMetadata) || len(startOverMutations(x.f.x.calls)) != 0 {
		t.Fatal(w.Code, w.Body.String(), x.f.x.calls)
	}
	current, err := x.s.operations.currentMinecraftReset()
	if err != nil || current != nil {
		t.Fatal(current, err)
	}
}

func publishResetFixtureRecord(t *testing.T, f *physicalMigrationFixture, r *instanceRuntimeRecord, replace bool) {
	t.Helper()
	snapshot := f.snapshot
	snapshot.Placements = map[string]instanceRuntimeRecord{r.Runtime.ID: *r}
	files, err := f.b.identities().renderInstanceRuntimes(snapshot, []minecraftInstanceRuntimeConfig{r.Runtime})
	if err != nil {
		t.Fatal(err)
	}
	r.EnvironmentSHA256 = instanceHash(files[0].Environment)
	r.QuadletSHA256 = instanceHash(files[0].Quadlet)
	dir, env, q := f.b.paths(r.Runtime.ID)
	for _, path := range []string{dir, r.Storage.DataPath} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.b.writePrivate(env, files[0].Environment, replace); err != nil {
		t.Fatal(err)
	}
	if err := f.b.writePrivate(q, files[0].Quadlet, replace); err != nil {
		t.Fatal(err)
	}
	if err := f.b.writeJSON(filepath.Join(dir, "config.json"), r, replace); err != nil {
		t.Fatal(err)
	}
}

func resetNetworkFixture(t *testing.T, b *instanceRuntimeBackend) (map[string][]byte, map[string]int64) {
	t.Helper()
	b.networkRoot = filepath.Join(startOverPolicyRoot, "minecraft-network")
	for _, dir := range []string{"velocity/plugins", "picolobby", "artifacts"} {
		if err := os.MkdirAll(filepath.Join(b.networkRoot, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	sizes := map[string]int64{
		"velocity/velocity-4.3.1-45.jar":       42342611,
		"velocity/plugins/Geyser-Velocity.jar": 49942688,
		"artifacts/Geyser-Velocity.jar":        49942688,
		"artifacts/floodgate-spigot.jar":       11561096,
	}
	for name, size := range sizes {
		path := filepath.Join(b.networkRoot, name)
		if err := os.WriteFile(path, []byte("fixture artifact"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
	}
	if os.Geteuid() == 0 {
		for _, dir := range []string{"velocity", "picolobby"} {
			uid, _ := resetNetworkRuntimeOwner(dir)
			if err := filepath.WalkDir(filepath.Join(b.networkRoot, dir), func(path string, _ os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				return os.Chown(path, int(uid), int(uid))
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	n := networkDefaultState()
	n.Config.Enabled = false
	n.ForwardingSecret = strings.Repeat("a", 48)
	n.FloodgateKey = []byte("privatekey123456")
	state, err := json.Marshal(n)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"state.json":     state,
		"generated.json": []byte(`{"velocity/forwarding.secret":"fixture-private-secret"}`),
		"artifacts.json": []byte(`{"Geyser-Velocity.jar":"fixture-artifact-digest"}`),
	}
	for name, raw := range files {
		if err := b.writePrivate(filepath.Join(b.networkRoot, name), raw, false); err != nil {
			t.Fatal(err)
		}
	}
	return files, sizes
}

func mockResetBedrockPlayers(t *testing.T, b *instanceRuntimeBackend, id string, response *string) {
	t.Helper()
	record, err := b.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := bedrockConsoleFixturePrefix(record.Runtime)
	base := b.command
	b.pause = func(context.Context, time.Duration) error { return nil }
	b.command = func(ctx context.Context, c string, a ...string) ([]byte, error) {
		if c == "podman" && len(a) > 1 && a[0] == "exec" && (a[1] == "minecraft-"+id || (len(a) > 3 && a[3] == "minecraft-"+id)) {
			if len(a) != len(wantPrefix)+1 || !reflect.DeepEqual(a[:len(wantPrefix)], wantPrefix) {
				t.Fatal("unexpected Bedrock console invocation", a)
			}
			return nil, nil // The Bedrock command's reply arrives in the container log.
		}
		if c == "podman" && a[0] == "logs" && a[len(a)-1] == "minecraft-"+id {
			if len(a) != 6 || a[1] != "--since" || a[3] != "--tail" {
				t.Fatal("expected bounded Bedrock log query", a)
			}
			return []byte(*response), nil
		}
		return base(ctx, c, a...)
	}
}

func TestResetAllPreservesDeployedNetworkLayout(t *testing.T) {
	x := newResetAllFixture(t, 11)
	b := x.f.x.b
	files, sizes := resetNetworkFixture(t, b)
	bedrockResponse := "There are 2/20 players online"
	externalRoot := filepath.Join(t.TempDir(), "vdb1")
	for _, i := range []int{2, 3, 9, 10} {
		r := &x.f.x.records[i]
		switch i {
		case 2, 3:
			r.Runtime = nativeBedrockFixture(r.Runtime)
			if i == 3 {
				r.Runtime.BedrockTCPPort, r.Runtime.BedrockUDPStart, r.Runtime.BedrockUDPEnd = 19232, 19240, 19259
			}
		case 9, 10:
			snapshot := x.f.x.snapshot
			snapshot.StorageRoot, snapshot.MountPoint, snapshot.ExpectedUUID = externalRoot, externalRoot, "147620ad"
			r.Storage = instanceStorageFor(snapshot, r.Runtime.ID)
			x.scopes[r.Storage.DataPath] = "external"
		}
		publishResetFixtureRecord(t, x.f.x, r, true)
	}
	bedrock := x.f.x.records[2].Runtime.ID
	x.f.x.states[bedrock] = "running"
	x.f.x.states[x.f.x.records[0].Runtime.ID] = "running"
	x.players = "There are 1 of a max of 20 players online: Alex"
	mockResetBedrockPlayers(t, b, bedrock, &bedrockResponse)

	backupRoot := filepath.Join(t.TempDir(), "vdc1")
	r := &x.f.x.records[9]
	backup := &instanceRuntimeBackupStorage{Type: "partition", Root: backupRoot, Path: filepath.Join(backupRoot, r.Runtime.ID), MountPoint: backupRoot, UUID: "2bd9d0a3"}
	r.Backups = backup
	publishResetFixtureRecord(t, x.f.x, r, true)
	archive := filepath.Join(backup.Path, "backup.tar.gz")
	for _, path := range []string{archive, x.f.x.snapshot.BackupPath + "/legacy.tar.gz"} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("preserved backup"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	record := &x.f.x.records[4]
	record.Runtime.Software, record.Runtime.LoaderVersion = "fabric", "0.16.14"
	record.Runtime.VersionPolicy, record.Runtime.ImageTag = "pinned", "java21"
	publishResetFixtureRecord(t, x.f.x, record, true)
	dir, _, _ := b.paths(record.Runtime.ID)
	crossplay := filepath.Join(dir, "crossplay-mods.json")
	stage := filepath.Join(dir, "network-staging")
	if err := b.writePrivate(crossplay, []byte(`{"schema":1,"platform":"fabric","artifacts":{}}`), false); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := b.writePrivate(filepath.Join(stage, "manifest.json"), []byte(`{"schema":1}`), false); err != nil {
		t.Fatal(err)
	}
	stageChecks, ownershipChecks := 0, 0
	base := b.command
	b.command = func(ctx context.Context, c string, a ...string) ([]byte, error) {
		if c == "nsenter" && len(a) >= 6 {
			switch a[2] {
			case resetNetworkHelper:
				if a[4] != record.Runtime.ID {
					t.Fatal("unexpected Network participant", a)
				}
				stageChecks++
				if a[5] == "apply" {
					return nil, os.RemoveAll(stage)
				}
				return nil, nil
			case matrixCrossplayOwnershipHelper:
				ownershipChecks++
				if a[3] == "retire-remove" {
					return nil, b.removePrivate(crossplay)
				}
				return nil, nil
			}
		}
		return base(ctx, c, a...)
	}
	plan := x.review(t)
	if len(plan.Participants) != 11 || plan.TotalPlayersOnline != 3 {
		t.Fatal(plan.Participants)
	}
	for _, participant := range plan.Participants {
		if participant.ID == bedrock && (participant.PlayersOnline != 2 || len(participant.Players) != 0) {
			t.Fatal("Bedrock count or names were misreported", participant)
		}
		if participant.ID == x.f.x.records[0].Runtime.ID && !reflect.DeepEqual(participant.Players, []string{"Alex"}) {
			t.Fatal("Java player names were lost", participant)
		}
	}
	if current := x.review(t); current.PlanFingerprint != plan.PlanFingerprint {
		t.Fatal("stable layout did not revalidate")
	}
	op, err := x.execute(t, plan, true)
	if err != nil || op.State != operationSucceeded || stageChecks < 3 || ownershipChecks < 3 {
		t.Fatal(op.State, err, stageChecks, ownershipChecks)
	}
	if err := b.verifyResetAllPreservation(context.Background(), plan); err != nil {
		t.Fatal(err)
	}
	if p := x.review(t); len(p.entries) != 0 {
		t.Fatal("registered runtimes remain", p.Participants)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(b.networkRoot, name))
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(name, err)
		}
	}
	for name, size := range sizes {
		st, err := os.Stat(filepath.Join(b.networkRoot, name))
		if err != nil || st.Size() != size {
			t.Fatal(name, err)
		}
	}
	for _, path := range []string{archive, x.f.x.snapshot.BackupPath + "/legacy.tar.gz", filepath.Join(startOverPolicyRoot, "storage-mounts"), startOverFstabPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(path, err)
		}
	}
}

func TestResetAllNetworkPreservationRefusesChangedEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, category string
	}{
		{"replacement", resetPlanChanged},
		{"symlink", resetNetworkPreservation},
		{"manifest", resetPlanChanged},
		{"pending", resetNetwork},
		{"enabled", resetNetworkEnabled},
		{"ordinary-oversized", resetConfiguration},
		{"ordinary-foreign-owner", resetConfiguration},
		{"unknown-network-sibling", resetNetworkPreservation},
		{"storage-identity", resetPlanChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "ordinary-foreign-owner" && os.Geteuid() != 0 {
				t.Skip("foreign ownership fixture requires root")
			}
			x := newResetAllFixture(t, 1)
			b := x.f.x.b
			resetNetworkFixture(t, b)
			plan := x.review(t)
			velocity := filepath.Join(b.networkRoot, "velocity")
			write := func(path, content string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			replaceDir := func(path string) {
				t.Helper()
				if err := os.Rename(path, path+"-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			switch tc.name {
			case "replacement":
				// Keep the old inode live outside the scanned configuration tree.
				if err := os.Rename(velocity, filepath.Join(t.TempDir(), "old-velocity")); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(velocity, 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Rename(velocity, filepath.Join(t.TempDir(), "old-velocity")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), velocity); err != nil {
					t.Fatal(err)
				}
			case "manifest":
				write(filepath.Join(b.networkRoot, "generated.json"), "changed private fixture")
			case "pending":
				write(filepath.Join(b.networkRoot, "pending.json"), "{}")
			case "enabled":
				n := networkDefaultState()
				n.Config.Enabled = true
				n.ForwardingSecret = strings.Repeat("a", 48)
				n.FloodgateKey = make([]byte, 16)
				if err := b.writeJSON(filepath.Join(b.networkRoot, "state.json"), n, true); err != nil {
					t.Fatal(err)
				}
			case "ordinary-oversized", "unknown-network-sibling":
				path := filepath.Join(startOverPolicyRoot, "ordinary.conf")
				if tc.name == "unknown-network-sibling" {
					sibling := filepath.Join(b.networkRoot, "unexpected")
					if err := os.Mkdir(sibling, 0700); err != nil {
						t.Fatal(err)
					}
					path = filepath.Join(sibling, "unexpected.jar")
				}
				write(path, "fixture")
				if err := os.Truncate(path, (8<<20)+1); err != nil {
					t.Fatal(err)
				}
			case "ordinary-foreign-owner":
				path := filepath.Join(startOverPolicyRoot, "ordinary.conf")
				write(path, "fixture")
				if err := os.Chown(path, 1000, 1000); err != nil {
					t.Fatal(err)
				}
			case "storage-identity":
				replaceDir(plan.entries[0].Record.Storage.DataPath)
			}
			x.f.x.calls = nil
			r := httptest.NewRequest("POST", "/v1/admin/reset/minecraft/apply", strings.NewReader(fmt.Sprintf(`{"plan_fingerprint":%q}`, plan.PlanFingerprint)))
			r = r.WithContext(context.WithValue(r.Context(), peerUIDKey{}, uint32(0)))
			w := httptest.NewRecorder()
			x.s.adminMinecraftResetAllApply(w, r)
			if w.Code != 409 || !strings.Contains(w.Body.String(), tc.category) || len(startOverMutations(x.f.x.calls)) != 0 {
				t.Fatal(w.Code, w.Body.String(), x.f.x.calls)
			}
			if current, err := x.s.operations.currentMinecraftReset(); err != nil || current != nil {
				t.Fatal("rejected review created an operation", current, err)
			}
		})
	}
}

func TestResetAllFinalNetworkPreservationRefusesChange(t *testing.T) {
	x := newResetAllFixture(t, 1)
	b := x.f.x.b
	resetNetworkFixture(t, b)
	p := x.review(t)
	base := b.command
	b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == "podman" && args[0] == "rm" {
			if err := os.WriteFile(filepath.Join(b.networkRoot, "generated.json"), []byte("changed private fixture"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		return base(ctx, cmd, args...)
	}
	op, err := x.execute(t, p, false)
	if err == nil || op.State != operationNeedsAttention || op.Status != resetNetworkPreservation {
		t.Fatal(op.State, op.Status, err)
	}
	if _, err := os.Stat(filepath.Join(startOverPolicyRoot, "justvoxel.conf")); err != nil {
		t.Fatal("active policy cleared before verifying preservation", err)
	}
}

func TestResetAllRequiresVerifiedBedrockPlayersAndConfirmation(t *testing.T) {
	x := newResetAllFixture(t, 1)
	b := x.f.x.b
	r := &x.f.x.records[0]
	r.Runtime = nativeBedrockFixture(r.Runtime)
	publishResetFixtureRecord(t, x.f.x, r, true)
	x.f.x.states[r.Runtime.ID] = "running"
	response := "private console output"
	mockResetBedrockPlayers(t, b, r.Runtime.ID, &response)
	ctx := context.Background()
	if _, err := b.planApplianceRetirement(ctx, "reset_all", x.s.operations); resetDiagnostic(err, "") != resetVerification(resetPlayers, r.Runtime.ID).Error() {
		t.Fatal(err)
	}
	response = "There are 2/20 players online"
	p := x.review(t)
	if p.TotalPlayersOnline != 2 || len(p.Participants[0].Players) != 0 {
		t.Fatal(p.Participants)
	}
	op, err := x.execute(t, p, false)
	if err == nil || op.State != operationNeedsAttention || op.Status != resetPlayersConfirmation ||
		len(startOverMutations(x.f.x.calls)) != 0 {
		t.Fatal(op.State, op.Status, err, x.f.x.calls)
	}
}
