package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const batchTestInstance = "jv-a1b2c3"

func batchInstallFixture(t *testing.T, count int) (*pluginInstallFixture, []pluginBatchSelection) {
	t.Helper()
	f := newPluginInstallFixture(t)
	oldExclusion := instanceRestoreExclusionPath
	instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
	t.Cleanup(func() { instanceRestoreExclusionPath = oldExclusion })
	selections := make([]pluginBatchSelection, count)
	for i := range selections {
		project, version, name := fmt.Sprintf("p%d", i+1), fmt.Sprintf("v%d", i+1), fmt.Sprintf("Plugin%d", i+1)
		f.addJar(t, project, version, project+".jar", name, "example."+name)
		selections[i] = pluginBatchSelection{pluginInstallRequest{"Modrinth", project, version}, "plugins"}
	}
	return f, selections
}

// Use the real planner, installer, cold backup and journal paths with the
// fixture's existing provider and runtime substitutes.
func batchTestStartup(t *testing.T, f *pluginInstallFixture, failProject string, failRollback bool) {
	t.Helper()
	command := pluginInstallCommand
	failed := false
	pluginInstallCommand = func(ctx context.Context, program string, args ...string) ([]byte, error) {
		if program != "/usr/libexec/justvoxel/mjust/verify-minecraft-stack" || slices.Contains(args, "--plugin-preflight") {
			return command(ctx, program, args...)
		}
		if _, err := command(ctx, program, args...); err != nil {
			return nil, err
		}
		files, err := os.ReadDir(filepath.Join(f.data, "plugins"))
		if err != nil {
			return nil, err
		}
		var names, enables []string
		for _, file := range files {
			if file.Name() == failProject+".jar" {
				failed = true
				return nil, errors.New("fixture startup verification failed")
			}
			if project, ok := strings.CutSuffix(file.Name(), ".jar"); ok && strings.HasPrefix(project, "p") {
				name := "Plugin" + strings.TrimPrefix(project, "p")
				names = append(names, name+" (1.0)")
				enables = append(enables, fmt.Sprintf("[%s] Enabling %s v1.0\n", name, name))
			}
		}
		if failed && failRollback {
			return nil, errors.New("fixture previous runtime verification failed")
		}
		startup := fmt.Sprintf("[PluginInitializerManager] Initializing plugins...\n[PluginInitializerManager] Bukkit plugins (%d):\n", len(names))
		if len(names) > 0 {
			startup += " - " + strings.Join(names, ", ") + "\n" + strings.Join(enables, "")
		}
		writePluginStartup(t, f.data, startup)
		return nil, nil
	}
}

func batchTestReview(t *testing.T, f *pluginInstallFixture, selections []pluginBatchSelection) (string, []pluginBatchItem) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"selections": selections})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	f.s.adminPluginBatchReview(rr, pluginTestRequest("POST", "/", string(raw)))
	var reviewed struct {
		ID    string            `json:"review_id"`
		Items []pluginBatchItem `json:"items"`
	}
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &reviewed) != nil || !validOperationID(reviewed.ID) ||
		len(reviewed.Items) != len(selections) {
		t.Fatalf("batch review: %d %s", rr.Code, rr.Body)
	}
	return reviewed.ID, reviewed.Items
}

func batchTestBegin(t *testing.T, f *pluginInstallFixture, id string) (operationJournal, *pluginMaintenanceLock) {
	t.Helper()
	review, ok := f.s.operations.getPluginBatchReview(id, batchTestInstance, batchPrincipal(f.s.sessions["token"]))
	if !ok {
		t.Fatal("review missing")
	}
	j, lock, err := f.s.operations.beginPluginBatch(id, review)
	if err != nil || lock == nil {
		t.Fatalf("begin batch: %v", err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	return j, lock
}

func batchTestResult(t *testing.T, f *pluginInstallFixture, id, outcome string, want ...string) operationJournal {
	t.Helper()
	j, err := f.s.operations.get(id)
	if err != nil || j.Batch == nil || j.Batch.Outcome != outcome || j.Batch.CompletedAt == "" ||
		j.Batch.CurrentItem != 0 || j.Batch.Selected != len(want) {
		t.Fatalf("batch result: %+v %v", j.Batch, err)
	}
	got := make([]string, len(j.Batch.Items))
	for i, item := range j.Batch.Items {
		got[i] = item.Outcome
	}
	if !slices.Equal(got, want) || j.Batch.pluginBatchCounts != countPluginBatchItems(j.Batch) {
		t.Fatalf("outcomes %v, expected %v, counts %+v", got, want, j.Batch.pluginBatchCounts)
	}
	return j
}

func TestPluginBatchSequentialIsolationAndRuntime(t *testing.T) {
	for _, tc := range []struct {
		name, fail, outcome  string
		stopped, badRollback bool
		results              []string
		backups              int
	}{
		{"all succeed", "", "completed_successfully", false, false, []string{"installed", "installed", "installed", "installed", "installed"}, 5},
		{"original stopped", "", "completed_successfully", true, false, []string{"installed", "installed", "installed", "installed", "installed"}, 5},
		{"third rolls back", "p3", "completed_with_errors", false, false, []string{"installed", "installed", "failed", "installed", "installed"}, 5},
		{"third rollback unverified", "p3", "halted", false, true, []string{"installed", "installed", "failed", "not_attempted", "not_attempted"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, selections := batchInstallFixture(t, 5)
			f.active = !tc.stopped
			batchTestStartup(t, f, tc.fail, tc.badRollback)
			id, _ := batchTestReview(t, f, selections)
			_, lock := batchTestBegin(t, f, id)
			o := f.s.operations
			transport := pluginCatalogClient.Transport
			checkedBetween := false
			pluginCatalogClient.Transport = pluginTestTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Path == "/v2/version/v2" && !checkedBetween {
					j, _ := o.get(id)
					if j.Batch.Items[0].Outcome != "installed" || j.Batch.CurrentItem != 2 {
						t.Error("progress was not durable at the second project")
					}
					current, _ := o.currentMinecraftMaintenance()
					if current == nil || current.OperationID != id {
						t.Error("parent lost maintenance ownership between projects")
					}
					for _, kind := range []string{operationTypeMinecraftReset, operationTypeMinecraftSwitch, operationTypePluginInstall} {
						if _, _, err := o.beginMinecraftMaintenance(j.PlanFingerprint, kind, batchTestInstance); !errors.Is(err, errMinecraftResetOperationBusy) {
							t.Errorf("%s entered batch maintenance: %v", kind, err)
						}
					}
					if _, _, err := o.beginRestore(j.PlanFingerprint); err == nil {
						t.Error("restore entered batch maintenance")
					}
					if _, err := f.s.claimInstanceRestore(false); !errors.Is(err, errInstanceBusy) {
						t.Errorf("instance restore was not excluded: %v", err)
					}
					if competing, err := acquirePluginRuntimeLock(); err == nil {
						competing.Close()
						t.Error("runtime lock was released between projects")
					}
					checkedBetween = true
				}
				return transport.RoundTrip(req)
			})
			f.s.runPluginBatch(id, lock, false, session{})
			j := batchTestResult(t, f, id, tc.outcome, tc.results...)
			if !checkedBetween || strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != tc.backups {
				t.Fatal("incorrect sequential cold backup lifecycle", f.commands)
			}
			for i, want := range tc.results {
				item := j.Batch.Items[i]
				if item.ProjectID != selections[i].ProjectID || item.VersionID != selections[i].VersionID || item.Source != selections[i].Source {
					t.Fatal("exact release or selection order changed", item)
				}
				_, err := os.Stat(filepath.Join(f.data, "plugins", item.ProjectID+".jar"))
				if (want == "installed" && err != nil) || (want != "installed" && !errors.Is(err, os.ErrNotExist)) {
					t.Fatalf("file for %s (%s): %v", item.ProjectID, want, err)
				}
			}
			if tc.badRollback {
				child, _ := o.currentPluginInstall()
				if child == nil || child.OperationID != j.Batch.Items[2].OperationID || child.State != operationNeedsAttention ||
					j.Batch.FinalRuntime != "unknown" || j.Batch.Items[2].Recovery != "needs_attention" {
					t.Fatal("unverified child recovery is not accessible", child, j.Batch)
				}
				return
			}
			if f.active == tc.stopped || j.Batch.OriginalRuntime != j.Batch.FinalRuntime {
				t.Fatal("original runtime state changed", j.Batch)
			}
			if tc.fail != "" && (j.Batch.Items[2].Rollback == nil || j.Batch.Items[2].Rollback.State != "succeeded" || j.Batch.Items[2].Stage != "verifying") {
				t.Fatal("verified rollback or failure stage missing", j.Batch.Items[2])
			}
		})
	}
}

func TestPluginBatchIncompatibleAndSharedDependency(t *testing.T) {
	f, selections := batchInstallFixture(t, 4)
	batchTestStartup(t, f, "", false)
	version := f.versions["v2"]
	version.GameVersions = []string{"1.20.1"}
	f.versions["v2"] = version
	for _, release := range []string{"v1", "v4"} {
		version := f.versions[release]
		version.Dependencies = []pluginDependency{{ProjectID: "p3", VersionID: "v3", Type: "required"}}
		f.versions[release] = version
	}
	id, reviewed := batchTestReview(t, f, selections)
	if reviewed[1].Outcome != "failed" {
		t.Fatal("incompatible release accepted during review", reviewed)
	}
	_, lock := batchTestBegin(t, f, id)
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "completed_with_errors", "installed", "failed", "installed", "installed")
	if j.Batch.Installed != 3 || j.Batch.Failed != 1 ||
		j.Batch.Items[1].OperationID != "" || j.Batch.Items[2].OperationID != "" || j.Batch.Items[2].Stage != "already_satisfied" {
		t.Fatal("failed preflight or satisfied dependency was executed", j.Batch)
	}
	manifest, _, err := readPluginManifest(f.data)
	if err != nil || len(manifest.Artifacts) != 3 ||
		strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 2 {
		t.Fatal("shared dependency was not reused", manifest, f.commands, err)
	}
	for _, item := range manifest.Artifacts {
		if item.ProjectID == "p3" && (!slices.Contains(item.RequiredBy, "p1") || !slices.Contains(item.RequiredBy, "p4")) {
			t.Fatal("dependency links missing", item)
		}
	}
	log, err := f.s.operations.readDiagnosticLog("plugins", id)
	if err != nil || !strings.Contains(string(log), "plugin_batch_install") || !strings.Contains(string(log), `"failed_count": 1`) ||
		!strings.Contains(string(log), `"project_id": "p2"`) || !strings.Contains(string(log), j.Batch.Items[0].OperationID) {
		t.Fatalf("batch not reported in Plugins diagnostic log: %s (%v)", log, err)
	}
	entries, err := f.s.operations.listDiagnosticLogs()
	if err != nil || !slices.ContainsFunc(entries, func(entry diagnosticLogEntry) bool {
		return entry.Category == "plugins" && entry.OperationID == id && entry.OperationType == operationTypePluginBatchInstall
	}) {
		t.Fatalf("batch is absent from Plugins log inventory: %+v (%v)", entries, err)
	}
	if _, err := f.s.operations.readDiagnosticLog("plugins", j.Batch.Items[0].OperationID); err != nil {
		t.Fatal("individual installation diagnostics missing", err)
	}
	// The standalone API still refuses to plan reinstalling a managed project.
	rr := httptest.NewRecorder()
	f.s.adminPluginInstallPlan(rr, pluginTestRequest("POST", "/", `{"project_id":"p3","version_id":"v3"}`))
	if rr.Code == 200 {
		t.Fatal("standalone installer adopted batch-only satisfied-root behavior")
	}
}

func TestPluginBatchSelectionIdentity(t *testing.T) {
	a := pluginBatchSelection{pluginInstallRequest{"Hangar", "123", "10"}, "plugins"}
	b := pluginBatchSelection{pluginInstallRequest{"CurseForge", "123", "10"}, "plugins"}
	if !normalizePluginBatch([]pluginBatchSelection{a, b}) {
		t.Fatal("projects from distinct providers collided")
	}
	a.VersionID = "20"
	if normalizePluginBatch([]pluginBatchSelection{a, {pluginInstallRequest{"Hangar", "123", "10"}, "plugins"}}) {
		t.Fatal("two releases of one provider project were accepted")
	}
	if normalizePluginBatch([]pluginBatchSelection{
		{pluginInstallRequest{"", "root", "release"}, "plugins"},
		{pluginInstallRequest{"Modrinth", "root", "release"}, "plugins"},
	}) || normalizePluginBatch(make([]pluginBatchSelection, pluginBatchLimit+1)) {
		t.Fatal("duplicate default provider or oversized batch accepted")
	}
}

func TestPluginBatchApplyAndRequestCancellation(t *testing.T) {
	f, selections := batchInstallFixture(t, 1)
	batchTestStartup(t, f, "", false)
	f.players = 1
	id, _ := batchTestReview(t, f, selections)
	apply := func(ctx context.Context, instance string, sequential, players bool) *httptest.ResponseRecorder {
		body := fmt.Sprintf(`{"review_id":%q,"confirm_sequential_maintenance":%t,"confirm_players":%t}`, id, sequential, players)
		r := pluginTestRequest("POST", "/", body)
		r = r.WithContext(withPluginInstance(ctx, instance))
		// Preserve the fixture request's authenticated bearer header.
		r.SetPathValue("id", instance)
		rr := httptest.NewRecorder()
		f.s.adminPluginBatchApply(rr, r)
		return rr
	}
	if rr := apply(context.Background(), "jv-d4e5f6", true, true); rr.Code != 409 {
		t.Fatalf("review addressable from sibling: %d %s", rr.Code, rr.Body)
	}
	if rr := apply(context.Background(), batchTestInstance, false, true); rr.Code != 400 {
		t.Fatalf("missing sequential approval: %d %s", rr.Code, rr.Body)
	}
	if rr := apply(context.Background(), batchTestInstance, true, false); rr.Code != 409 || !strings.Contains(rr.Body.String(), "confirmation_required") {
		t.Fatalf("missing player approval: %d %s", rr.Code, rr.Body)
	}
	f.players = 0
	entered, release := make(chan error, 1), make(chan struct{})
	transport := pluginCatalogClient.Transport
	pluginCatalogClient.Transport = pluginTestTransport(func(req *http.Request) (*http.Response, error) {
		select {
		case <-release:
		default:
			entered <- req.Context().Err()
			<-release
		}
		return transport.RoundTrip(req)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rr := apply(ctx, batchTestInstance, true, false)
	if rr.Code != 202 {
		close(release)
		t.Fatalf("Apply: %d %s", rr.Code, rr.Body)
	}
	cancel()
	select {
	case err := <-entered:
		if err != nil {
			t.Error("provider worker inherited cancellation", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("worker did not reach the provider")
	}
	repeat := apply(context.Background(), batchTestInstance, true, false)
	if repeat.Code != 202 || !strings.Contains(repeat.Body.String(), id) {
		t.Error("concurrent Apply did not return the same operation", repeat.Code, repeat.Body)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.s.operations.mu.Lock()
		done := f.s.operations.pluginBatchWorker == ""
		f.s.operations.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker did not terminate")
		}
		time.Sleep(10 * time.Millisecond)
	}
	batchTestResult(t, f, id, "completed_successfully", "installed")
	if repeat := apply(context.Background(), batchTestInstance, true, false); repeat.Code != 202 ||
		strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 1 {
		t.Fatal("repeated completed Apply created another worker", repeat.Code)
	}
	r := pluginTestRequest("GET", "/", "")
	r.SetPathValue("id", "jv-d4e5f6")
	r.SetPathValue("operation", id)
	rr = httptest.NewRecorder()
	f.s.adminPluginBatchStatus(rr, r)
	if rr.Code != 404 {
		t.Fatal("sibling received batch progress", rr.Code, rr.Body)
	}
}

func TestPluginBatchPlayerJoinsBeforeColdBackup(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	backup := instanceBackupStorageCommand
	instanceBackupStorageCommand = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if args[3] == "preflight" {
			f.players = 1 // After the installer's own final player check.
		}
		return backup(ctx, command, args...)
	}
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "halted", "failed", "not_attempted")
	if f.backup || !f.active || j.Batch.Items[0].Stage != "backup" || !strings.Contains(j.Batch.Items[0].Reason, "player joined") {
		t.Fatal("player confirmation was bypassed", j.Batch, f.commands)
	}
}

func TestPluginBatchRestartKeepsChildRecovery(t *testing.T) {
	f, selections := batchInstallFixture(t, 3)
	batchTestStartup(t, f, "", false)
	id, _ := batchTestReview(t, f, selections)
	parent, lock := batchTestBegin(t, f, id)
	o := f.s.operations
	report := clonePluginBatchReport(parent.Batch)
	parent.Batch = report
	report.CurrentItem, report.Items[0].Outcome = 1, "in_progress"
	if err := o.savePluginBatchProgress(id, report); err != nil {
		t.Fatal(err)
	}
	item, _, err := f.s.runPluginBatchItem(withPluginInstance(context.Background(), batchTestInstance), parent, lock, false, session{}, 0)
	if err != nil || item.Outcome != "installed" {
		t.Fatal(item, err)
	}
	report.Items[0] = item
	report.CurrentItem, report.Items[1].Outcome = 2, "in_progress"
	if err := o.savePluginBatchProgress(id, report); err != nil {
		t.Fatal(err)
	}
	ctx := withPluginInstance(context.Background(), batchTestInstance)
	plan, err := resolveProviderPluginInstallPlan(ctx, report.Server, f.data, "Modrinth", "p2", "v2")
	if err != nil {
		t.Fatal(err)
	}
	child, err := o.beginPluginBatchChild(id, report, 1, plan)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(o.baseDir, "plugin-install", child.OperationID)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	evidence := pluginPreflight{Target: "plugins", InstanceID: batchTestInstance, Source: "Modrinth",
		SchemaVersion: "v1", OperationID: child.OperationID, PlanFingerprint: plan.Fingerprint, DataPath: f.data,
		MinecraftVersion: report.Server.MinecraftVersion, ProjectID: "p2", VersionID: "v2"}
	pinned, err := openPluginEvidenceDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = publishPluginEvidence(pinned, "preflight.json", evidence); err != nil {
		t.Fatal(err)
	}
	pinned.Close()
	if _, err = o.transition(child.OperationID, operationValidating, "validating", "Testing interrupted validation."); err != nil {
		t.Fatal(err)
	}
	lock.Close()
	if err = o.close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := openOperationStore(o.baseDir)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.close()
	f.s.operations = recovered
	j := batchTestResult(t, f, id, "interrupted", "installed", "failed", "not_attempted")
	current, err := recovered.currentPluginInstall()
	if j.State != operationNeedsAttention || err != nil || current == nil || current.OperationID != child.OperationID {
		t.Fatal("existing child recovery entry point is unavailable", j, current, err)
	}
	rr := httptest.NewRecorder()
	f.s.adminPluginInstallAcknowledge(rr, pluginTestRequest("POST", "/", fmt.Sprintf(`{"operation_id":%q}`, child.OperationID)))
	if rr.Code != 200 {
		t.Fatalf("existing child acknowledgement failed: %d %s", rr.Code, rr.Body)
	}
	j = batchTestResult(t, f, id, "interrupted", "installed", "failed", "not_attempted")
	current, err = recovered.currentMinecraftMaintenance()
	if current != nil || err != nil || j.Batch.Items[1].Recovery != "previous_state_verified" || j.Batch.FinalRuntime != "running" ||
		strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 1 {
		t.Fatal("recovery did not preserve prior success and release maintenance without replay", j, current, err)
	}
}

func TestPluginBatchManualCurseForgeIsSkipped(t *testing.T) {
	f, _ := restrictedCurseForgeFixture(t, restrictedFabricJar(t, "rootmod", "*"), nil, false)
	old := instanceRestoreExclusionPath
	instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
	t.Cleanup(func() { instanceRestoreExclusionPath = old })
	id, items := batchTestReview(t, f, []pluginBatchSelection{{pluginInstallRequest{"CurseForge", "10", "20"}, "mods"}})
	if items[0].Outcome != "skipped" || items[0].Stage != "manual_installation" {
		t.Fatal("review did not report required manual upload", items)
	}
	_, lock := batchTestBegin(t, f, id)
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "completed_with_errors", "skipped")
	if f.backup || !f.active || j.Batch.Items[0].OperationID != "" || j.Batch.Skipped != 1 {
		t.Fatal("manual project entered the automatic installer", j.Batch)
	}
}

func TestPluginBatchStopsOnBackupFailure(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	f.failBackup = true
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "halted", "failed", "not_attempted")
	item := j.Batch.Items[0]
	if !f.active || item.Stage != "backup" || item.Rollback == nil || item.Rollback.State != "succeeded" {
		t.Fatal("backup prerequisite failure was not isolated and reported", item, f.commands)
	}
}

func TestPluginBatchFailedDownloadDoesNotBlockFollowingProject(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	batchTestStartup(t, f, "", false)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	transport := pluginDownloadClient.Transport
	downloads := 0
	pluginDownloadClient.Transport = pluginTestTransport(func(req *http.Request) (*http.Response, error) {
		if filepath.Base(req.URL.Path) == "p1.jar" {
			downloads++
			return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
		}
		return transport.RoundTrip(req)
	})
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "completed_with_errors", "failed", "installed")
	if downloads != 1 || j.Batch.Items[0].Stage != "downloading" || !strings.Contains(j.Batch.Items[0].Reason, "503") {
		t.Fatal("provider failure was retried or incorrectly reported", downloads, j.Batch)
	}
}

func TestPluginBatchRestartReconcilesCompletedChildBeforeNextItem(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	batchTestStartup(t, f, "", false)
	id, _ := batchTestReview(t, f, selections)
	parent, lock := batchTestBegin(t, f, id)
	o := f.s.operations
	parent.Batch = clonePluginBatchReport(parent.Batch)
	parent.Batch.CurrentItem, parent.Batch.Items[0].Outcome = 1, "in_progress"
	if err := o.savePluginBatchProgress(id, parent.Batch); err != nil {
		t.Fatal(err)
	}
	item, _, err := f.s.runPluginBatchItem(withPluginInstance(context.Background(), batchTestInstance), parent, lock, false, session{}, 0)
	if err != nil || item.Outcome != "installed" {
		t.Fatal(item, err)
	}
	// Interrupt before copying the terminal child outcome to the parent.
	lock.Close()
	if err = o.close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := openOperationStore(o.baseDir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	f.s.operations = reopened
	j := batchTestResult(t, f, id, "interrupted", "installed", "not_attempted")
	if current, _ := reopened.currentMinecraftMaintenance(); current != nil || j.Batch.Items[0].OperationID != item.OperationID {
		t.Fatal("reconciliation lost a successful child or retained maintenance after verified completion", j)
	}
}

func TestPluginBatchRequiresAdministrator(t *testing.T) {
	s := surfaceTestServer(t, roleOperator)
	for _, handler := range []http.HandlerFunc{s.adminPluginBatchReview, s.adminPluginBatchApply, s.adminPluginBatchStatus} {
		rr := httptest.NewRecorder()
		handler(rr, pluginTestRequest("POST", "/", "{}"))
		if rr.Code != 403 {
			t.Fatal("batch API permitted non-administrator access", rr.Code, rr.Body)
		}
	}
}

func TestPluginBatchPlayerConfirmationAppliesToEachInstall(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	batchTestStartup(t, f, "", false)
	f.players = 1
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	f.s.runPluginBatch(id, lock, true, session{})
	batchTestResult(t, f, id, "completed_successfully", "installed", "installed")
	if !f.active || strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 2 {
		t.Fatal("confirmed batch did not complete both cold backups and restore the runtime", f.commands)
	}
}

func TestPluginBatchContextChangeHaltsRemainingProjects(t *testing.T) {
	f, selections := batchInstallFixture(t, 3)
	batchTestStartup(t, f, "", false)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	transport := pluginCatalogClient.Transport
	changed := false
	pluginCatalogClient.Transport = pluginTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path == "/v2/version/v2" && !changed {
			changed = true
			path := filepath.Join(f.data, "plugins")
			if err := os.Rename(path, filepath.Join(f.data, "previous-plugins")); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
		}
		return transport.RoundTrip(req)
	})
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "halted", "installed", "failed", "not_attempted")
	if !changed || !strings.Contains(j.Batch.Reason, "context changed") ||
		strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 1 {
		t.Fatal("batch continued after storage identity changed", j.Batch, f.commands)
	}
}

func TestPluginBatchPersistsSanitizedDisplayValues(t *testing.T) {
	f, selections := batchInstallFixture(t, 1)
	batchTestStartup(t, f, "", false)
	transport := pluginCatalogClient.Transport
	pluginCatalogClient.Transport = pluginTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v2/project/p1" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(
				`{"id":"p1","title":"Example\u202e\n Plugin","loaders":["paper"]}`))}, nil
		}
		return transport.RoundTrip(r)
	})
	id, items := batchTestReview(t, f, selections)
	if items[0].Name != "Example Plugin" || items[0].VersionNumber != "1.0" {
		t.Fatalf("review display values: %+v", items[0])
	}
	parent, lock := batchTestBegin(t, f, id)
	if parent.Batch.Items[0].Name != items[0].Name || parent.Batch.Items[0].VersionNumber != items[0].VersionNumber {
		t.Fatal("initial progress lost display values")
	}
	f.s.runPluginBatch(id, lock, false, session{})
	parent = batchTestResult(t, f, id, "completed_successfully", "installed")
	log, err := f.s.operations.readDiagnosticLog("plugins", id)
	if parent.Batch.Items[0].ProjectID != "p1" || parent.Batch.Items[0].VersionID != "v1" ||
		err != nil || !strings.Contains(string(log), `"project_name": "Example Plugin"`) ||
		!strings.Contains(string(log), `"version_number": "1.0"`) {
		t.Fatalf("diagnostic omitted display values or changed identity: %s, %v", log, err)
	}
	if value := pluginBatchDisplay(f.s.operations, strings.Repeat("界", 100)); len(value) > 128 || !utf8.ValidString(value) {
		t.Fatalf("invalid bounded display value %q", value)
	}
	if value := pluginBatchDisplay(f.s.operations, "https://private.example/path"); value != "" {
		t.Fatalf("private display value retained: %q", value)
	}
	parent.Batch.Items[0].Name, parent.Batch.Items[0].VersionNumber = "", ""
	if err := f.s.operations.persist(parent); err != nil {
		t.Fatalf("legacy journal without display fields: %v", err)
	}
}

func TestPluginBatchCurseForgeReleaseDisplay(t *testing.T) {
	for _, tc := range []struct {
		name, filename, label, want string
	}{
		{"filename from display name", "another-corpse-mod-1.0.4-mc26.4-fabric.jar", "another-corpse-mod-1.0.4-mc26.4-fabric.jar", "another-corpse-mod-1.0.4-mc26.4-fabric.jar"},
		{"filename from exact file", "AngryBlocks-1.0.0-mc26.4.jar", "", "AngryBlocks-1.0.0-mc26.4.jar"},
		{"other filename", "root.jar", "other-release.jar", ""},
		{"private path", "root.jar", "/var/lib/justvoxel/private.jar", ""},
		{"private hostname", "node.private.example.jar", "", ""},
		{"configured hostname", "private-node.jar", "", ""},
		{"IPv4 address", "192.168.1.20.jar", "", ""},
		{"IPv6 address", "2001:db8::1.jar", "", ""},
		{"CurseForge key", "private-fixture-key.jar", "", ""},
		{"gateway credential", "jvapi_private.jar", "", ""},
		{"JWT credential", "eyJfixture.payload.jar", "", ""},
		{"secret text", "root.jar", "secret=private-value", ""},
		{"format control", "project\u202e.jar", "", ""},
		{"overlong UTF-8 filename", strings.Repeat("界", 45) + ".jar", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, file := restrictedCurseForgeFixture(t, restrictedFabricJar(t, "rootmod", "*"), nil, false)
			file.Filename, file.DisplayName = tc.filename, tc.label
			f.s.operations.diagnosticHostname = "private-node"
			old := instanceRestoreExclusionPath
			instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
			t.Cleanup(func() { instanceRestoreExclusionPath = old })
			selection := pluginBatchSelection{pluginInstallRequest{"CurseForge", "10", "20"}, "mods"}
			assertRelease := func(phase string, item pluginBatchItem) {
				t.Helper()
				if item.pluginBatchSelection != selection || item.VersionNumber != tc.want ||
					!utf8.ValidString(item.VersionNumber) {
					t.Fatalf("%s changed the exact release identity or display: %+v", phase, item)
				}
			}
			id, items := batchTestReview(t, f, []pluginBatchSelection{selection})
			assertRelease("review", items[0])
			parent, lock := batchTestBegin(t, f, id)
			assertRelease("progress", parent.Batch.Items[0])
			f.s.runPluginBatch(id, lock, false, session{})
			parent = batchTestResult(t, f, id, "completed_with_errors", "skipped")
			assertRelease("final report", parent.Batch.Items[0])

			data, err := os.ReadFile(filepath.Join(f.s.operations.operationsDir, id+".json"))
			var persisted operationJournal
			if err != nil || json.Unmarshal(data, &persisted) != nil || persisted.Batch == nil || len(persisted.Batch.Items) != 1 {
				t.Fatalf("could not read persisted batch report: %v", err)
			}
			assertRelease("journal JSON", persisted.Batch.Items[0])
			log, err := f.s.operations.readDiagnosticLog("plugins", id)
			_, reportJSON, found := strings.Cut(string(log), "\nPlugin batch report\n")
			var report pluginBatchReport
			if err != nil || !found || json.Unmarshal([]byte(reportJSON), &report) != nil || len(report.Items) != 1 {
				t.Fatalf("could not read batch diagnostic report: %v", err)
			}
			assertRelease("diagnostic JSON", report.Items[0])
			if tc.want != "" {
				if reason := pluginBatchReason(f.s.operations, errors.New(tc.want)); !strings.Contains(reason, "<HOSTNAME-REDACTED>") {
					t.Fatal("the filename exception reached diagnostic reasons")
				}
			} else {
				private := tc.label
				if private == "" {
					private = tc.filename
				}
				if strings.Contains(string(data), private) || strings.Contains(string(log), private) {
					t.Fatal("rejected display metadata was serialized")
				}
			}
		})
	}
}

func TestPluginBatchRetriesInactiveParentFinalizationWithoutReplay(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	batchTestStartup(t, f, "", false)
	id, _ := batchTestReview(t, f, selections)
	parent, lock := batchTestBegin(t, f, id)
	o := f.s.operations
	parent.Batch = clonePluginBatchReport(parent.Batch)
	parent.Batch.CurrentItem, parent.Batch.Items[0].Outcome = 1, "in_progress"
	if err := o.savePluginBatchProgress(id, parent.Batch); err != nil {
		t.Fatal(err)
	}
	item, runtime, err := f.s.runPluginBatchItem(withPluginInstance(context.Background(), batchTestInstance), parent, lock, false, session{}, 0)
	if err != nil || item.Outcome != "installed" {
		t.Fatal(item, err)
	}
	report := parent.Batch
	report.Items[0], report.CurrentItem, report.Outcome, report.FinalRuntime = item, 0, "halted", runtime
	report.Reason = "A maintenance prerequisite could not be verified"
	journalDir := o.operationsDir
	o.operationsDir = filepath.Join(t.TempDir(), "unavailable")
	o.finishPluginBatch(id, report)
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	o.pluginBatchWorkerDone(id)
	if current, _ := o.currentMinecraftMaintenance(); current == nil || current.OperationID != id || o.pluginBatchExclusion == nil {
		t.Fatal("maintenance was released without durable finalization")
	}
	o.operationsDir = journalDir
	if current, err := o.currentMinecraftMaintenance(); current != nil || err != nil {
		t.Fatalf("inactive batch did not finalize after journal recovered: %+v, %v", current, err)
	}
	j := batchTestResult(t, f, id, "halted", "installed", "not_attempted")
	if j.Batch.Items[0].OperationID != item.OperationID || j.Batch.FinalRuntime != runtime ||
		strings.Count(strings.Join(f.commands, "\n"), "instance-backup create "+batchTestInstance) != 1 {
		t.Fatalf("reconciliation lost durable success or replayed the queue: %+v, %v", j.Batch, f.commands)
	}
}

func TestPluginBatchStackPreflightStopsBeforeDowntime(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	original := pluginInstallCommand
	probes := 0
	pluginInstallCommand = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if strings.HasSuffix(command, "/verify-minecraft-stack") {
			probes++
			if !slices.Equal(args, []string{"--instance", batchTestInstance, "--plugin-preflight", "1.21.8"}) {
				t.Fatal(args)
			}
			assertPluginMaintenanceBlocked(t)
			return []byte("ERROR: Network Floodgate could not be verified.\n"), errors.New("exit status 1")
		}
		return original(ctx, command, args...)
	}
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "halted", "failed", "not_attempted")
	item := j.Batch.Items[0]
	if probes != 1 || !f.active || f.backup || item.Stage != "preflight" || !strings.Contains(item.Reason, "Network Floodgate") {
		t.Fatal(j.Batch, f.commands)
	}
	if current, err := f.s.operations.currentMinecraftMaintenance(); err != nil || current != nil {
		t.Fatal("preflight stranded maintenance", current, err)
	}
	if _, err := os.Stat(filepath.Join(f.data, "plugins", "p1.jar")); !os.IsNotExist(err) {
		t.Fatal("preflight placed a JAR", err)
	}
}

func TestPluginBatchRecheckUpdatesHaltedReport(t *testing.T) {
	f, selections := batchInstallFixture(t, 2)
	original := pluginInstallCommand
	batchTestStartup(t, f, "p1", true)
	id, _ := batchTestReview(t, f, selections)
	_, lock := batchTestBegin(t, f, id)
	f.s.runPluginBatch(id, lock, false, session{})
	j := batchTestResult(t, f, id, "halted", "failed", "not_attempted")
	item := j.Batch.Items[0]
	if j.State != operationNeedsAttention || j.Batch.Reason != pluginBatchRecoveryRequired {
		t.Fatal(j.Batch)
	}
	recheck := func() *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		f.s.adminPluginInstallAcknowledge(rr, pluginTestRequest("POST", "/", fmt.Sprintf(`{"operation_id":%q}`, item.OperationID)))
		return rr
	}
	pluginInstallCommand = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		if strings.HasSuffix(command, "/verify-minecraft-stack") {
			return []byte("ERROR: Network Floodgate could not be verified.\nAuthorization: Bearer private-recheck\n"), errors.New("exit status 1")
		}
		return original(ctx, command, args...)
	}
	if rr := recheck(); rr.Code != http.StatusConflict {
		t.Fatal(rr.Code, rr.Body.String())
	}
	log, err := f.s.operations.readDiagnosticLog("plugins", item.OperationID)
	if err != nil || !strings.Contains(string(log), "runtime_recovery_verification") ||
		!strings.Contains(string(log), "Network Floodgate") || strings.Contains(string(log), "private-recheck") {
		t.Fatal("missing or unsafe re-check diagnostic", err)
	}
	pluginInstallCommand = original
	if rr := recheck(); rr.Code != http.StatusOK {
		t.Fatal(rr.Code, rr.Body.String())
	}
	j = batchTestResult(t, f, id, "halted", "failed", "not_attempted")
	if j.State != operationResolved || !strings.Contains(j.Batch.Reason, "Recovery verified") ||
		j.Batch.Items[0].Recovery != "previous_state_verified" || j.Batch.Items[1].OperationID != "" {
		t.Fatal("stale recovery reason or batch replay", j.Batch)
	}
}
