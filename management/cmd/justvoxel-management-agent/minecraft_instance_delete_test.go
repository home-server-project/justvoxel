package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type deleteFixture struct {
	f                 *instanceActivationFixture
	failRemove        bool
	backupState       string
	removed           bool
	failInspect       bool
	dataIdentity      string
	playerQueries     int
	joinOnSecondQuery bool
	stopRequests      int
	stopResult        string
	javaSignals       int
	nativeStops       int
	warnings          []string
}

func newDeleteFixture(t *testing.T) *deleteFixture {
	return newDeleteFixtureWithPlacement(t, false)
}
func newDeleteFixtureWithPlacement(t *testing.T, separate bool, native ...bool) *deleteFixture {
	t.Helper()
	f := newInstanceActivationFixture(t)
	if separate {
		records, err := f.backend.records()
		if err != nil {
			t.Fatal(err)
		}
		for i := range records {
			placement := f.snapshot
			if records[i].Runtime.ID == f.configs[0].ID {
				placement.StorageRoot = filepath.Join(f.snapshot.StorageRoot, "selected-filesystem")
				placement.MountPoint = placement.StorageRoot
				placement.ExpectedUUID = "selected-uuid"
				placement.ExpectedSource = "/dev/selected"
			}
			placement.BackupPath = filepath.Join(placement.StorageRoot, "backups")
			placement.BackupPlacement = &instanceRuntimeBackupStorage{Type: "system", Root: placement.BackupPath}
			records[i].Storage = instanceStorageFor(placement, records[i].Runtime.ID)
			records[i].Backups = instanceBackupsFor(placement, records[i].Runtime.ID)
			dir, _, _ := f.backend.paths(records[i].Runtime.ID)
			if err := f.backend.writeJSON(filepath.Join(dir, "config.json"), records[i], true); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(native) > 0 && native[0] {
		c := nativeBedrockFixture(f.configs[0])
		c.BedrockTCPPort = f.configs[0].JavaPort
		tcp, start, end, err := allocateNativeBedrock(nil, c.MaxPlayers, c.BedrockTCPPort, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		c.BedrockTCPPort, c.BedrockUDPStart, c.BedrockUDPEnd = tcp, start, end
		record, err := f.backend.readRecord(c.ID)
		if err != nil {
			t.Fatal(err)
		}
		record.Runtime = c
		dir, _, _ := f.backend.paths(c.ID)
		if err = f.backend.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
			t.Fatal(err)
		}
		f.configs[0] = c
	}
	f.activateBoth()
	d := &deleteFixture{f: f, backupState: "inactive", dataIdentity: "1:2"}
	oldUnits := instanceBackupUnits
	instanceBackupUnits = t.TempDir()
	t.Cleanup(func() { instanceBackupUnits = oldUnits })
	id := f.configs[0].ID
	for _, selected := range []string{id, f.configs[1].ID} {
		for _, suffix := range []string{"timer", "service"} {
			if e := os.WriteFile(filepath.Join(instanceBackupUnits, instanceBackupUnit(selected, suffix)), []byte("unit fixture"), 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	base := f.backend.command
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if command == "nsenter" && len(args) > 3 && args[2] == instanceDeleteHelper {
			if args[4] != id {
				t.Fatal("wrong deletion target", args)
			}
			if args[3] == "inspect" {
				if d.failInspect {
					return nil, errors.New("unverified storage")
				}
				return json.Marshal(map[string]string{"identity": d.dataIdentity})
			}
			if args[3] != "remove" {
				t.Fatal(args)
			}
			if d.failRemove || args[12] != d.dataIdentity {
				return nil, errors.New("private /host/world credential=secret")
			}
			if _, e := os.Stat(filepath.Join(f.backend.store.directory, id+".json")); e != nil && !d.removed {
				t.Fatal("identity removed before verified data removal", e)
			}
			_, env, q := f.backend.paths(id)
			for _, p := range []string{env, q, filepath.Join(instanceBackupUnits, instanceBackupUnit(id, "timer")), filepath.Join(instanceBackupUnits, instanceBackupUnit(id, "service"))} {
				if _, e := os.Lstat(p); !errors.Is(e, os.ErrNotExist) {
					t.Fatal("runtime not retired first", p)
				}
			}
			if e := os.RemoveAll(args[6]); e != nil {
				t.Fatal(e)
			}
			d.removed = true
			return nil, nil
		}
		if command == "systemctl" && len(args) == 4 && args[0] == "--no-block" && args[1] == "stop" {
			d.stopRequests++
			if args[3] != "minecraft-"+id+".service" {
				t.Fatal("wrong shutdown target", args)
			}
			switch d.stopResult {
			case "command_failed":
				return nil, errors.New("stop request failed")
			case "unconfirmed":
				f.states[id] = "deactivating"
				return nil, nil
			case "abnormal_exit":
				f.states[id], f.containers[id] = "failed", "exited"
				return nil, nil
			case "storage_replaced":
				d.dataIdentity = "1:3"
			case "backup_started":
				d.backupState = "active"
			}
		}
		if command == "podman" && len(args) > 0 && args[0] == "exec" && f.configs[0].Software == "bedrock" {
			if len(args) != 6 || !slices.Equal(args[:5], bedrockConsoleFixturePrefix(f.configs[0])) {
				t.Fatal("unexpected Bedrock console identity", args)
			}
			switch {
			case args[5] == "list":
				d.playerQueries++
				return nil, nil
			case args[5] == "stop":
				d.nativeStops++
				return nil, nil
			case strings.HasPrefix(args[5], "say Server shutting down"):
				d.warnings = append(d.warnings, args[5])
				return nil, nil
			}
		}
		if command == "podman" && len(args) == 4 && args[0] == "exec" {
			if args[1] != "minecraft-"+id {
				t.Fatal("wrong console target", args)
			}
			switch {
			case args[3] == "list":
				d.playerQueries++
				if d.joinOnSecondQuery && d.playerQueries == 2 {
					f.players = "There are 1 of a max of 20 players online: Alex"
				}
			case strings.HasPrefix(args[3], "say Server shutting down"):
				d.warnings = append(d.warnings, args[3])
				return nil, nil
			}
		}
		if command == "podman" && len(args) == 4 && args[0] == "kill" {
			if args[2] != "SIGUSR1" || args[3] != "minecraft-"+id {
				t.Fatal("wrong graceful shutdown signal or target", args)
			}
			d.javaSignals++
		}
		if command == "podman" && len(args) == 6 && args[0] == "logs" && f.configs[0].Software == "bedrock" {
			if args[5] != "minecraft-"+id {
				t.Fatal("wrong Bedrock player query target", args)
			}
			return []byte("[INFO] There are 0/20 players online:"), nil
		}
		if command == "systemctl" && len(args) > 1 && args[0] == "show" && args[1] == "--property=Job" {
			return []byte("0\n"), nil
		}
		if command == "systemctl" && len(args) > 1 && strings.Contains(strings.Join(args, " "), "minecraft-backup-") {
			if args[0] == "show" {
				return []byte("LoadState=loaded\nActiveState=" + d.backupState + "\nJob=0\n"), nil
			}
			if args[0] == "disable" {
				return nil, nil
			}
			t.Fatal("unexpected backup mutation", args)
		}
		if command == "podman" && len(args) > 0 && args[0] == "rm" {
			if strings.Contains(strings.Join(args, " "), "force") {
				t.Fatal("force removal")
			}
			delete(f.containers, id)
			return nil, nil
		}
		return base(ctx, command, args...)
	}
	return d
}
func TestInstanceDeleteExactScopeAndRetainedIdentity(t *testing.T) {
	d := newDeleteFixture(t)
	f, b := d.f, d.f.backend
	id := f.configs[0].ID
	sibling := f.configs[1].ID
	namesBefore, e := b.readPrivate(filepath.Join(b.store.directory, "names", id+".json"))
	if e != nil {
		t.Fatal(e)
	}
	_, siblingEnv, siblingQuadlet := b.paths(sibling)
	preserved := []string{filepath.Join(b.store.directory, "minecraft.json"), filepath.Join(b.store.directory, sibling+".json"), siblingEnv, siblingQuadlet, filepath.Join(instanceBackupUnits, instanceBackupUnit(sibling, "timer")), filepath.Join(instanceBackupUnits, instanceBackupUnit(sibling, "service"))}
	for _, path := range []string{filepath.Join(f.snapshot.StorageRoot, "minecraft", "world"), filepath.Join(f.snapshot.BackupPath, id, "archive.tar.gz"), filepath.Join(f.snapshot.BackupPath, id, "archive.json"), filepath.Join(instanceStorageFor(f.snapshot, sibling).DataPath, "world")} {
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(path, []byte("preserved"), 0600); e != nil {
			t.Fatal(e)
		}
		preserved = append(preserved, path)
	}
	before := map[string]string{}
	for _, path := range preserved {
		v, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		before[path] = string(v)
	}
	if e = b.deleteInstanceGracefully(context.Background(), id, "JV Paper", false); e != nil {
		t.Fatal(e)
	}
	if !d.removed || d.stopRequests != 0 || d.javaSignals != 0 || d.playerQueries != 0 {
		t.Fatal("stopped instance should retire without any shutdown or player query")
	}
	parent := filepath.Dir(instanceStorageFor(f.snapshot, id).DataPath)
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("ordinary Delete Server must retain the empty instance parent: %v, %v", entries, err)
	}
	for _, path := range []string{instanceStorageFor(f.snapshot, id).DataPath, filepath.Join(b.root, id), filepath.Join(b.store.directory, id+".json"), b.deletePath(id)} {
		if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("selected state retained", path, e)
		}
	}
	for path, want := range before {
		v, e := os.ReadFile(path)
		if e != nil || string(v) != want {
			t.Fatal("preserved state changed", path, e)
		}
	}
	namesAfter, e := b.readPrivate(filepath.Join(b.store.directory, "names", id+".json"))
	if e != nil || string(namesBefore) != string(namesAfter) {
		t.Fatal("historical name lost")
	}
	active, e := b.store.listInstances("paper")
	if e != nil {
		t.Fatal(e)
	}
	for _, i := range active {
		if i.ID == id {
			t.Fatal("deleted ID still active")
		}
	}
	if _, e = b.store.registerLogicalInstance(strings.TrimPrefix(id, "jv-"), true, "paper", "New server", ""); !errors.Is(e, errInstanceDuplicate) {
		t.Fatal("retained ID reused", e)
	}
}
func TestInstanceDeleteRefusesBeforeDurableIntent(t *testing.T) {
	for _, scenario := range []string{"invalid", "legacy", "wrong_name", "stale_name", "starting", "stopping", "unknown", "failed", "backup_active", "backup_job", "service_job", "backup_recovery", "activation_recovery", "schedule_recovery", "restore_recovery", "storage_identity"} {
		t.Run(scenario, func(t *testing.T) {
			d := newDeleteFixture(t)
			f, b := d.f, d.f.backend
			id, name := f.configs[0].ID, "JV Paper"
			f.states[id], f.containers[id] = "active", "running"
			switch scenario {
			case "invalid":
				id = "../legacy"
			case "legacy":
				id = "jv-legacy1"
			case "wrong_name":
				name = "Other"
			case "stale_name":
				if _, e := b.store.renameInstance(id, "Renamed", ""); e != nil {
					t.Fatal(e)
				}
			case "starting":
				f.states[id] = "activating"
			case "stopping":
				f.states[id] = "deactivating"
			case "unknown":
				f.states[id] = "unknown"
			case "failed":
				f.states[id], f.containers[id] = "failed", "exited"
			case "backup_active":
				d.backupState = "active"
			case "backup_job":
				base := b.command
				b.command = func(ctx context.Context, c string, a ...string) ([]byte, error) {
					if c == "systemctl" && strings.Contains(strings.Join(a, " "), "minecraft-backup-") {
						return []byte("LoadState=loaded\nActiveState=inactive\nJob=123\n"), nil
					}
					return base(ctx, c, a...)
				}
			case "service_job":
				base := b.command
				b.command = func(ctx context.Context, c string, a ...string) ([]byte, error) {
					if c == "systemctl" && len(a) > 1 && a[1] == "--property=Job" {
						return []byte("123\n"), nil
					}
					return base(ctx, c, a...)
				}
			case "backup_recovery":
				if e := b.writeJSON(b.backupPath(id, "status"), instanceBackupStatus{State: "failed", RestartRequired: true}, false); e != nil {
					t.Fatal(e)
				}
			case "activation_recovery":
				dir, _, _ := b.paths(id)
				if e := b.writeJSON(filepath.Join(dir, "pending.json"), map[string]any{}, false); e != nil {
					t.Fatal(e)
				}
			case "schedule_recovery":
				if e := b.writeJSON(b.backupPath(id, "schedule-pending"), map[string]any{}, false); e != nil {
					t.Fatal(e)
				}
			case "restore_recovery":
				dir, _, _ := b.paths(id)
				if e := b.writeJSON(filepath.Join(dir, "restore-journal.json"), map[string]any{}, false); e != nil {
					t.Fatal(e)
				}
			case "storage_identity":
				d.failInspect = true
			}
			if e := b.deleteInstanceGracefully(context.Background(), id, name, true); e == nil {
				t.Fatal("unsafe deletion accepted")
			}
			if d.removed || d.stopRequests != 0 || d.javaSignals != 0 || d.playerQueries != 0 {
				t.Fatal("preflight refusal reached shutdown or world removal")
			}
			if _, e := os.Stat(b.deletePath(f.configs[0].ID)); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("intent published on failed preflight")
			}
		})
	}
}

func TestInstanceDeleteGracefullyStopsEmptyServer(t *testing.T) {
	for _, edition := range []string{"Java", "Bedrock"} {
		t.Run(edition, func(t *testing.T) {
			native := edition == "Bedrock"
			d := newDeleteFixtureWithPlacement(t, false, native)
			f, id, sibling := d.f, d.f.configs[0].ID, d.f.configs[1].ID
			for _, running := range []string{id, sibling} {
				f.states[running], f.containers[running] = "active", "running"
			}
			f.backend.pause = func(context.Context, time.Duration) error {
				t.Fatal("an empty server should stop without a warning countdown")
				return nil
			}
			if err := f.backend.deleteInstanceGracefully(context.Background(), id, "JV Paper", false); err != nil {
				t.Fatal(err)
			}
			if !d.removed || d.stopRequests != 1 || d.playerQueries != 2 || len(d.warnings) != 0 ||
				d.javaSignals+d.nativeStops != 1 || (d.nativeStops == 1) != native {
				t.Fatalf("wrong graceful deletion sequence: removed=%v stops=%d queries=%d warnings=%v Java signals=%d native stops=%d", d.removed, d.stopRequests, d.playerQueries, d.warnings, d.javaSignals, d.nativeStops)
			}
			if f.states[sibling] != "active" || f.containers[sibling] != "running" {
				t.Fatal("sibling was interrupted")
			}
		})
	}
}

func TestInstanceDeleteConfirmationRechecksAndWarns(t *testing.T) {
	d := newDeleteFixture(t)
	f, b, id := d.f, d.f.backend, d.f.configs[0].ID
	oldBackend, oldLock, oldExclusion := instanceRuntimes, pluginRuntimeLockPath, instanceRestoreExclusionPath
	instanceRuntimes = b
	pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
	instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
	t.Cleanup(func() {
		instanceRuntimes, pluginRuntimeLockPath, instanceRestoreExclusionPath = oldBackend, oldLock, oldExclusion
	})
	s := surfaceTestServer(t, roleAdministrator)
	attachTestOperationStore(t, s, openTestOperationStore(t))
	send := func(body string) *httptest.ResponseRecorder {
		r := surfaceRequest("POST", "/", body)
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		s.instanceDelete(w, r)
		return w
	}
	f.states[id], f.containers[id] = "active", "running"
	f.players = "There are 1 of a max of 20 players online: Alex"
	w := send(`{"confirm_name":"JV Paper"}`)
	var response minecraftActionResponse
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.OK ||
		!response.ConfirmationRequired || response.Reason != "players_online" || response.Action != "delete" ||
		response.ID != id || response.Online != 1 || len(response.Players) != 1 || response.Players[0] != "Alex" {
		t.Fatal("wrong player confirmation response", w.Code, w.Body.String())
	}
	assertDeleteUnpublished(t, d)
	if d.stopRequests != 0 || d.javaSignals != 0 || len(d.warnings) != 0 || f.states[id] != "active" || f.containers[id] != "running" {
		t.Fatal("confirmation interrupted the running server")
	}
	f.players = "There are 2 of a max of 20 players online: Alex, Steve"
	var elapsed time.Duration
	b.pause = func(_ context.Context, delay time.Duration) error {
		if d.stopRequests != 0 || d.javaSignals != 0 {
			t.Fatal("stopped before warning countdown completed")
		}
		elapsed += delay
		return nil
	}
	w = send(`{"confirm_name":"JV Paper","confirm_players":true}`)
	response = minecraftActionResponse{}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || !response.OK ||
		response.ID != id || response.ConfirmationRequired || !d.removed || d.playerQueries != 2 || d.javaSignals != 1 ||
		d.stopRequests != 1 || elapsed != time.Minute || len(d.warnings) != 9 ||
		d.warnings[0] != "say Server shutting down in 60 seconds" || d.warnings[8] != "say Server shutting down in 1 second" {
		t.Fatal("confirmed request did not recheck players and finish with the warning countdown", w.Code, w.Body.String(), d.warnings)
	}
}

func TestInstanceDeleteRequiresConfirmationWhenPlayerJoins(t *testing.T) {
	d := newDeleteFixture(t)
	f, id := d.f, d.f.configs[0].ID
	f.states[id], f.containers[id] = "active", "running"
	d.joinOnSecondQuery = true
	var confirmation *instancePlayersConfirmation
	err := f.backend.deleteInstanceGracefully(context.Background(), id, "JV Paper", false)
	if !errors.As(err, &confirmation) || confirmation.Players.Online != 1 ||
		d.playerQueries != 2 || d.stopRequests != 0 || d.javaSignals != 0 || len(d.warnings) != 0 {
		t.Fatal("new player was not protected by explicit confirmation", err)
	}
	assertDeleteUnpublished(t, d)
}

func TestInstanceDeleteNeverRetiresAfterUnsafeShutdown(t *testing.T) {
	for _, scenario := range []string{"unknown_players", "command_failed", "unconfirmed", "abnormal_exit", "storage_replaced", "backup_started"} {
		t.Run(scenario, func(t *testing.T) {
			d := newDeleteFixture(t)
			f, b, id := d.f, d.f.backend, d.f.configs[0].ID
			f.states[id], f.containers[id] = "active", "running"
			d.stopResult = scenario
			if scenario == "unknown_players" {
				f.players = "Unknown console response"
			}
			b.pause = func(context.Context, time.Duration) error { return context.DeadlineExceeded }
			if err := b.deleteInstanceGracefully(context.Background(), id, "JV Paper", true); err == nil {
				t.Fatal("unsafe deletion accepted")
			}
			assertDeleteUnpublished(t, d)
			if (d.stopRequests == 0) != (scenario == "unknown_players") || d.javaSignals != d.stopRequests {
				t.Fatal("wrong shutdown behavior", d.stopRequests, d.javaSignals)
			}
			for _, call := range f.calls {
				if strings.Contains(call, "reset-failed") {
					t.Fatal("abnormal exit was normalized into permission to delete")
				}
			}
		})
	}
}

func assertDeleteUnpublished(t *testing.T, d *deleteFixture) {
	t.Helper()
	b, id := d.f.backend, d.f.configs[0].ID
	record, err := b.readRecord(id)
	if err != nil || b.verifyLive(record) != nil || d.removed {
		t.Fatal("deletion changed committed state before it was safe", err)
	}
	if _, err = os.Stat(record.Storage.DataPath); err != nil {
		t.Fatal("world directory changed", err)
	}
	if _, err = os.Stat(b.deletePath(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("delete intent published before it was safe", err)
	}
}

func TestInstanceDeleteInterruptedRetrySameID(t *testing.T) {
	d := newDeleteFixture(t)
	b := d.f.backend
	id := d.f.configs[0].ID
	d.failRemove = true
	d.f.states[id], d.f.containers[id] = "active", "running"
	if e := b.deleteInstanceGracefully(context.Background(), id, "JV Paper", false); e == nil {
		t.Fatal("interruption reported success")
	}
	j, e := b.deleteJournal(id)
	if e != nil || j.Stage != "runtime_retired" {
		t.Fatal("retry evidence missing", j.Stage, e)
	}
	if _, e := os.Stat(filepath.Join(b.store.directory, id+".json")); e != nil {
		t.Fatal("identity retired early")
	}
	if e := b.deleteInstanceGracefully(context.Background(), d.f.configs[1].ID, "JV Vanilla", false); e == nil {
		t.Fatal("retry affected another ID")
	}
	if e := b.deleteInstanceGracefully(context.Background(), id, "Changed name", false); e == nil {
		t.Fatal("retry bypassed confirmation")
	}
	d.failRemove = false
	if e := b.deleteInstanceGracefully(context.Background(), id, "JV Paper", false); e != nil {
		t.Fatal(e)
	}
	if !d.removed || d.stopRequests != 1 || d.playerQueries != 2 {
		t.Fatal("retry repeated shutdown or failed to retire")
	}
}
func TestInstanceDeleteAuthorizationAndStrictJSON(t *testing.T) {
	for _, role := range []principalRole{roleViewer, roleOperator} {
		s := surfaceTestServer(t, role)
		r := surfaceRequest("POST", "/v1/minecraft/instances/jv-a1b2c3/delete", `{"confirm_name":"JV Paper"}`)
		r.SetPathValue("id", "jv-a1b2c3")
		w := httptest.NewRecorder()
		s.instanceDelete(w, r)
		if w.Code != 403 {
			t.Fatal(role, w.Code)
		}
	}
	// A valid request reaches the busy gate; every malformed request must be
	// rejected first, even while another operation owns mutation exclusion.
	instanceBackupWorkerMu.Lock()
	defer instanceBackupWorkerMu.Unlock()
	for _, body := range []string{
		`{"confirm_name":"JV Paper","path":"/private"}`,
		`{"confirm_name":"JV Paper","confirm_players":"true"}`,
		`{"confirm_name":"JV Paper","confirm_players":null}`,
		`{"confirm_name":"JV Paper","confirm_players":1}`,
		`{"confirm_name":"JV Paper"} {}`,
		`{}`, `{"confirm_name":null}`, `{"confirm_name":4}`, `{"confirm_name":true}`, `{"confirm_name":[]}`,
		`{"confirm_name":"JV Paper"} true`, `{"confirm_name":"JV Paper"} trailing`,
		`{"confirm_name":"JV Paper"} !`, `null`, `[]`, `"name"`, ``, `{`,
		`{"confirm_name":"` + strings.Repeat("a", 16*1024) + `"}`,
		`{"confirm_name":"JV Paper"}` + strings.Repeat(" ", 16*1024),
	} {
		t.Run(body[:min(len(body), 80)], func(t *testing.T) {
			s := surfaceTestServer(t, roleAdministrator)
			r := surfaceRequest("POST", "/", body)
			r.SetPathValue("id", "jv-a1b2c3")
			w := httptest.NewRecorder()
			s.instanceDelete(w, r)
			if w.Code != 400 {
				t.Fatal("malformed request reached mutation gate", w.Code, w.Body.String())
			}
		})
	}
	for _, body := range []string{`{"confirm_name":"JV Paper"}`, "{\"confirm_name\":\"JV Paper\"} \n\t", `{"confirm_name":"JV Paper","confirm_players":false}`, `{"confirm_name":"JV Paper","confirm_players":true}`} {
		s := surfaceTestServer(t, roleAdministrator)
		r := surfaceRequest("POST", "/", body)
		r.SetPathValue("id", "jv-a1b2c3")
		w := httptest.NewRecorder()
		s.instanceDelete(w, r)
		if w.Code != 409 {
			t.Fatal("valid request did not reach mutation gate", w.Code, w.Body.String())
		}
	}
}
func TestInstanceDeleteLockConflictDoesNotMutate(t *testing.T) {
	d := newDeleteFixture(t)
	old := instanceRuntimes
	instanceRuntimes = d.f.backend
	t.Cleanup(func() { instanceRuntimes = old })
	s := surfaceTestServer(t, roleAdministrator)
	store := openTestOperationStore(t)
	attachTestOperationStore(t, s, store)
	id := d.f.configs[0].ID
	d.f.states[id], d.f.containers[id] = "active", "running"
	store.mu.Lock()
	defer store.mu.Unlock()
	r := surfaceRequest("POST", "/", `{"confirm_name":"JV Paper"}`)
	r.SetPathValue("id", d.f.configs[0].ID)
	w := httptest.NewRecorder()
	s.instanceDelete(w, r)
	if w.Code != 409 || d.removed || d.stopRequests != 0 || d.playerQueries != 0 {
		t.Fatal("lock contention mutated selected server", w.Code)
	}
	for _, secret := range []string{"/host/", "credential=", "rcon_password"} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatal("private details leaked")
		}
	}
}

func TestInstanceDeleteRetiresOnlyOwnedFirewall(t *testing.T) {
	d := newDeleteFixture(t)
	b := d.f.backend
	selected, e := b.readRecord(d.f.configs[0].ID)
	if e != nil {
		t.Fatal(e)
	}
	sibling, e := b.readRecord(d.f.configs[1].ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = b.deleteInstance(context.Background(), selected.Runtime.ID, "JV Paper"); e != nil {
		t.Fatal(e)
	}
	for _, rule := range selected.Firewall {
		if d.f.firewall[rule] {
			t.Fatal("selected owned rule retained")
		}
	}
	for _, rule := range sibling.Firewall {
		if !d.f.firewall[rule] {
			t.Fatal("sibling firewall rule removed")
		}
	}
}
func TestInstanceDeleteRecoveryInhibitsRenameAndMutations(t *testing.T) {
	d := newDeleteFixture(t)
	b := d.f.backend
	old := instanceRuntimes
	instanceRuntimes = b
	t.Cleanup(func() { instanceRuntimes = old })
	d.failRemove = true
	id := d.f.configs[0].ID
	if e := b.deleteInstance(context.Background(), id, "JV Paper"); e == nil {
		t.Fatal("missing interruption")
	}
	if _, e := b.store.renameInstance(id, "Renamed", ""); e == nil {
		t.Fatal("rename stranded retry")
	}
	if e := b.requireNoInstanceRestore(); e == nil {
		t.Fatal("pending deletion allowed unrelated runtime mutation")
	}
	pending, e := b.pending(id)
	if !pending || e == nil {
		t.Fatal("pending deletion did not inhibit startup")
	}
}

func TestInstanceDeleteRetryAfterRuntimeAndIdentityRetirement(t *testing.T) {
	for _, interruption := range []string{"config_removed", "directory_removed", "identity_removed", "identity_retired"} {
		t.Run(interruption, func(t *testing.T) {
			d := newDeleteFixture(t)
			b, id := d.f.backend, d.f.configs[0].ID
			d.failRemove = true
			if err := b.deleteInstance(context.Background(), id, "JV Paper"); err == nil {
				t.Fatal("expected interruption")
			}
			j, err := b.deleteJournal(id)
			if err != nil {
				t.Fatal(err)
			}
			d.failRemove = false
			if _, err := b.deleteStorage(context.Background(), "remove", j); err != nil {
				t.Fatal(err)
			}
			j.Stage = "data_removed"
			if err := b.writeJSON(b.deletePath(id), j, true); err != nil {
				t.Fatal(err)
			}
			dir, _, _ := b.paths(id)
			if err := os.Remove(filepath.Join(dir, "config.json")); err != nil {
				t.Fatal(err)
			}
			if interruption != "config_removed" {
				if err := os.Remove(dir); err != nil {
					t.Fatal(err)
				}
			}
			if interruption == "identity_removed" || interruption == "identity_retired" {
				if err := os.Remove(filepath.Join(b.store.directory, id+".json")); err != nil {
					t.Fatal(err)
				}
			}
			if interruption == "identity_retired" {
				j.Stage = "identity_retired"
				if err := b.writeJSON(b.deletePath(id), j, true); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.deleteInstance(context.Background(), id, "JV Paper"); err != nil {
				t.Fatal("late retry stranded", err)
			}
			for _, path := range []string{dir, filepath.Join(b.store.directory, id+".json"), b.deletePath(id)} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("retry incomplete", path, err)
				}
			}
		})
	}
}

func TestDeleteUsesPinnedStorageAndLeavesSiblingFilesystemIntact(t *testing.T) {
	d := newDeleteFixtureWithPlacement(t, true)
	f, b := d.f, d.f.backend
	selected, sibling := f.configs[0].ID, f.configs[1].ID
	target, err := b.readRecord(selected)
	if err != nil {
		t.Fatal(err)
	}
	other, err := b.readRecord(sibling)
	if err != nil {
		t.Fatal(err)
	}
	if target.Storage.Root == other.Storage.Root {
		t.Fatal("fixture must use distinct filesystems")
	}
	dir, env, q := b.paths(sibling)
	world := filepath.Join(other.Storage.DataPath, "world")
	archive := filepath.Join(other.Backups.Path, "archive.tar.gz")
	for _, path := range []string{world, archive} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("sibling bytes"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := map[string]string{}
	for _, path := range []string{filepath.Join(b.store.directory, sibling+".json"), filepath.Join(dir, "config.json"), env, q, world, archive} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = string(raw)
	}
	f.calls = nil
	if err := b.deleteInstance(context.Background(), selected, "JV Paper"); err != nil {
		t.Fatal(err)
	}
	for path, want := range before {
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != want {
			t.Fatal("sibling changed", path, err)
		}
	}
	for _, root := range []string{target.Storage.Root, other.Storage.Root} {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			t.Fatal("containing filesystem lost", root, err)
		}
	}
	for _, call := range f.calls {
		if strings.HasPrefix(call, "umount ") || strings.HasPrefix(call, "mount ") || strings.Contains(call, "stop -- minecraft-"+sibling) || strings.Contains(call, "restart -- minecraft-"+sibling) || strings.Contains(call, "start -- minecraft-"+sibling) {
			t.Fatal("sibling runtime or topology changed", call)
		}
	}
}

func TestNativeBedrockDeleteRetiresWholeOwnedRangeOnly(t *testing.T) {
	d := newDeleteFixtureWithPlacement(t, false, true)
	b := d.f.backend
	c := d.f.configs[0]
	sibling, err := b.readRecord(d.f.configs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := b.readRecord(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	unrelated := instanceFirewallRule{Zone: "public", Port: c.BedrockUDPEnd + 1, Protocol: "udp", Permanent: true}
	d.f.firewall[unrelated] = true
	if err = b.deleteInstance(context.Background(), c.ID, "JV Paper"); err != nil {
		t.Fatal(err)
	}
	if _, err = b.readRecord(c.ID); err == nil {
		t.Fatal("Bedrock identity not retired")
	}
	for _, rule := range before.Firewall {
		normalized := rule
		if normalized.Protocol == "tcp" {
			normalized.Protocol = ""
		}
		if d.f.firewall[normalized] {
			t.Fatal("owned Bedrock port left open", rule)
		}
	}
	if !d.f.firewall[unrelated] {
		t.Fatal("unrelated UDP port removed")
	}
	after, err := b.readRecord(sibling.Runtime.ID)
	if err != nil || after.EnvironmentSHA256 != sibling.EnvironmentSHA256 {
		t.Fatal("sibling changed", err)
	}
}
