package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestJavaVersionLogsOriginalAndRecoveryFailuresWithoutRawOutput(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	output := strings.Join([]string{
		"RCON_PASSWORD=example-secret",
		"PRIVATE_ENV_VALUE=original-raw-env",
		"ERROR: Minecraft candidate startup failed (exit 23).",
		"ERROR: Minecraft is not running the selected game version.",
		"Minecraft version: private-rcon-response",
		minecraftVersionRecoveryMarker,
		"Authorization: Bearer example-token",
		"ERROR: http://user:private-url-password@example.test",
		"ERROR: Minecraft rollback startup failed (exit 24).",
		"ERROR: Minecraft is not running the selected server software.",
		"ERROR: Minecraft version response could not be verified.",
		"ERROR: Minecraft version response could not be verified. private-subprocess-detail",
		"ERROR: previous runtime recovery is incomplete; operation requires attention. Recovery files: /tmp/private-recovery-location",
	}, "\n")
	logMinecraftVersionFailure("jv-a1b2c3", output, 23)
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	if len(lines) != 2 ||
		!strings.Contains(lines[0], "update failed for jv-a1b2c3 (exit 23)") ||
		!strings.Contains(lines[0], "candidate startup failed (exit 23)") ||
		!strings.Contains(lines[0], "ERROR: Minecraft is not running the selected game version.") ||
		strings.Contains(lines[0], "selected server software") ||
		strings.Contains(lines[0], "version response could not be verified") ||
		!strings.Contains(lines[1], "recovery failed for jv-a1b2c3") ||
		!strings.Contains(lines[1], "rollback startup failed (exit 24)") ||
		!strings.Contains(lines[1], "ERROR: Minecraft is not running the selected server software.") ||
		strings.Count(lines[1], "ERROR: Minecraft version response could not be verified.") != 1 ||
		strings.Contains(lines[1], "selected game version") {
		t.Fatalf("expected separate update and recovery diagnostics: %q", logs.String())
	}
	for _, private := range []string{"example-secret", "original-raw-env", "example-token", "private-url-password", "private-recovery-location", "private-rcon-response", "private-subprocess-detail"} {
		if strings.Contains(logs.String(), private) {
			t.Fatalf("private diagnostic value leaked: %q", private)
		}
	}
	logs.Reset()
	original, _, _ := strings.Cut(output, minecraftVersionRecoveryMarker)
	logMinecraftVersionFailure("jv-a1b2c3", original+minecraftVersionRecoveryMarker+"\n", 23)
	if strings.Contains(logs.String(), "recovery failed") {
		t.Fatal("successful rollback reported as a recovery failure")
	}
}

func TestJavaVersionLockLossKeepsMaintenanceReservedWithoutVerification(t *testing.T) {
	fixture := newFailedUpdateSafetyFixture(t, "healthy")
	fixture.beforeCommand = func(context.Context) {
		t.Fatal("attempted runtime verification after losing the maintenance lock")
	}
	oldRun := runMinecraftStackUpdate
	t.Cleanup(func() { runMinecraftStackUpdate = oldRun })
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, fixture.id)
	if err != nil {
		t.Fatal(err)
	}
	runMinecraftStackUpdate = func(ctx context.Context, _ string, _ bool, _, _ string) error {
		reservation, _ := ctx.Value(minecraftVersionReservationKey{}).([]*os.File)
		if len(reservation) != 4 || reservation[0] != s.operations.lockFile ||
			reservation[1] != s.operations.restoreLockFile || reservation[2] != s.operations.dataMigrationLockFile ||
			reservation[3] != s.operations.migrationLockFile {
			t.Fatal("worker did not retain the existing reservation")
		}
		assertStartupUpdateLocks(t, s.operations, true)
		return &minecraftStackMaintenanceError{message: "Previous server recovery is incomplete.", lockLost: true}
	}
	err = executeMinecraftStackUpdate(context.Background(), s, journal.OperationID, minecraftStackUpdateRequest{
		InstanceID: fixture.id, PlanFingerprint: testMinecraftResetFingerprint,
	}, session{})
	current, readErr := s.operations.currentMinecraftMaintenance()
	if err == nil || readErr != nil || current == nil || current.State != operationNeedsAttention || current.Stage != "update_failed" {
		t.Fatalf("lock loss did not preserve the active recovery journal: %+v %v %v", current, err, readErr)
	}
	assertStartupUpdateLocks(t, s.operations, true)
}

func TestJavaVersionInterruptedWorkerKeepsMaintenanceReserved(t *testing.T) {
	x := newFailedUpdateSafetyFixture(t, "healthy")
	x.beforeCommand = func(context.Context) { t.Fatal("interrupted update reached automatic verification") }
	oldRun := runMinecraftStackUpdate
	t.Cleanup(func() { runMinecraftStackUpdate = oldRun })
	runMinecraftStackUpdate = func(context.Context, string, bool, string, string) error {
		return &minecraftStackMaintenanceError{message: "Server update stopped.", interrupted: true}
	}
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	j, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, x.id)
	if err != nil {
		t.Fatal(err)
	}
	err = executeMinecraftStackUpdate(context.Background(), s, j.OperationID, minecraftStackUpdateRequest{
		InstanceID: x.id, PlanFingerprint: testMinecraftResetFingerprint,
	}, session{})
	current, readErr := s.operations.currentMinecraftMaintenance()
	if err == nil || readErr != nil || current == nil || current.State != operationNeedsAttention || current.Stage != "interrupted" {
		t.Fatal("interrupted update lost its recovery reservation", current, err, readErr)
	}
	assertStartupUpdateLocks(t, s.operations, true)
}

func TestMinecraftStackStatusStatesAndPrivateArtifactMetadata(t *testing.T) {
	whitelistSurfaceFixture(t)
	old := runAdminVersionStatus
	defer func() { runAdminVersionStatus = old }()
	admin := surfaceTestServer(t, roleAdministrator)
	for _, state := range []string{"up_to_date", "updates_available", "waiting_for_compatibility", "unavailable"} {
		data, err := json.Marshal(map[string]any{"stack_state": state, "update_available": state == "updates_available", "viaversion_state": "managed_automatically", "managed_artifacts": map[string]string{"sha256": "private"}})
		if err != nil {
			t.Fatal(err)
		}
		runAdminVersionStatus = func(_ context.Context, _, _, _, _ string) ([]byte, error) { return data, nil }
		rr := httptest.NewRecorder()
		admin.adminVersionStatus(rr, surfaceRequest(http.MethodGet, "/v1/minecraft/instances/jv-a1b2c3/version/status", ""))
		var result adminVersionStatus
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &result) != nil || result.StackState != state || result.UpdateAvailable != (state == "updates_available") || result.ViaVersionState != "managed_automatically" {
			t.Fatalf("state %s: %s", state, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), "private") || strings.Contains(rr.Body.String(), "managed_artifacts") {
			t.Fatal("private download metadata reached browser")
		}
	}
}

func TestMinecraftStackApplyAuthorizationStrictRequestAndReview(t *testing.T) {
	whitelistSurfaceFixture(t)
	oldStatus, oldWorker := runAdminVersionStatus, startMinecraftStackUpdateWorker
	defer func() { runAdminVersionStatus = oldStatus; startMinecraftStackUpdateWorker = oldWorker }()
	reads, starts := 0, 0
	runAdminVersionStatus = func(_ context.Context, _, _, _, _ string) ([]byte, error) {
		reads++
		return []byte(`{"stack_state":"updates_available","update_available":true,"server_supported":true,"plan_fingerprint":"` + testMinecraftResetFingerprint + `"}`), nil
	}
	startMinecraftStackUpdateWorker = func(_ *server, _ string, request minecraftStackUpdateRequest, _ session) {
		starts++
		if !request.ConfirmPlayers {
			t.Fatal("explicit player consent lost")
		}
	}
	body := `{"plan_fingerprint":"` + testMinecraftResetFingerprint + `","confirm_players":true}`
	for _, role := range []principalRole{roleViewer, roleOperator} {
		s := surfaceTestServer(t, role)
		rr := httptest.NewRecorder()
		s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", body))
		if rr.Code != http.StatusForbidden || reads != 0 || starts != 0 {
			t.Fatalf("role %s reached apply", role)
		}
	}
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	for _, invalid := range []string{`{}`, body + ` {}`, `{"plan_fingerprint":"` + testMinecraftResetFingerprint + `","url":"https://example.invalid"}`} {
		rr := httptest.NewRecorder()
		s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", invalid))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("invalid request: %d %s", rr.Code, rr.Body.String())
		}
	}
	stale := strings.Replace(body, testMinecraftResetFingerprint, "sha256:"+strings.Repeat("7", 64), 1)
	rr := httptest.NewRecorder()
	s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", stale))
	if rr.Code != http.StatusConflict || starts != 0 {
		t.Fatal("stale plan applied")
	}
	for i := 0; i < 2; i++ {
		rr = httptest.NewRecorder()
		s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", body))
		if rr.Code != http.StatusAccepted {
			t.Fatalf("apply: %d %s", rr.Code, rr.Body.String())
		}
	}
	if starts != 1 {
		t.Fatal("duplicate apply started a second worker")
	}
	if _, _, err := s.operations.beginMinecraftReset(testMinecraftResetFingerprint); err == nil {
		t.Fatal("reset started during update")
	}
	if reset, err := s.operations.currentMinecraftReset(); err != nil || reset != nil {
		t.Fatal("update presented as reset")
	}
}

func TestMinecraftStackWorkerFailureIsPersistentAndNeverRetries(t *testing.T) {
	testFailedMinecraftUpdateWorker(t, operationTypeMinecraftUpdate)
}

func TestMinecraftStackWorkerSuccess(t *testing.T) {
	whitelistSurfaceFixture(t)
	oldRun := runMinecraftStackUpdate
	defer func() { runMinecraftStackUpdate = oldRun }()
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, "jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	runMinecraftStackUpdate = func(_ context.Context, fingerprint string, players bool, software, tag string) error {
		if fingerprint != testMinecraftResetFingerprint || !players || software != "purpur" || tag != "latest" {
			t.Fatal("successful combined request lost selections")
		}
		return nil
	}
	if err := executeMinecraftStackUpdate(context.Background(), s, journal.OperationID, minecraftStackUpdateRequest{InstanceID: "jv-a1b2c3", ServerType: "purpur", ImageTag: "latest", PlanFingerprint: testMinecraftResetFingerprint, ConfirmPlayers: true}, session{}); err != nil {
		t.Fatal(err)
	}
	finished, err := s.operations.get(journal.OperationID)
	if err != nil || finished.State != operationSucceeded {
		t.Fatalf("completion: %#v %v", finished, err)
	}
}

func TestMinecraftVersionDiagnosticRetainsFailureAndVerifiedOutcome(t *testing.T) {
	fixture := newFailedUpdateSafetyFixture(t, "healthy")
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, fixture.id)
	if err != nil {
		t.Fatal(err)
	}
	original := runMinecraftStackUpdate
	t.Cleanup(func() { runMinecraftStackUpdate = original })
	const publication = "ERROR: committed Minecraft runtime publication failed."
	runMinecraftStackUpdate = func(context.Context, string, bool, string, string) error {
		output := "private subprocess detail\n" + publication + "\n" + minecraftVersionRecoveryMarker + "\n"
		failure, recovery := logMinecraftVersionFailure(fixture.id, output, 1)
		return &minecraftStackMaintenanceError{
			message:       "Server update stopped. Review Minecraft state before continuing.",
			failureDetail: failure, recoveryDetail: recovery,
		}
	}
	request := minecraftStackUpdateRequest{InstanceID: fixture.id, PlanFingerprint: testMinecraftResetFingerprint}
	if err := executeMinecraftStackUpdate(context.Background(), s, journal.OperationID, request, session{}); err == nil {
		t.Fatal("verified recovery returned update success")
	}
	finished, err := s.operations.get(journal.OperationID)
	if err != nil || finished.State != operationResolved {
		t.Fatal("verified current runtime did not resolve", finished, err)
	}
	trace, err := s.operations.readDiagnosticLog("update", journal.OperationID)
	log := string(trace)
	if err != nil || !strings.Contains(log, publication) || !strings.Contains(log, "independently verified and kept automatically") ||
		strings.Contains(log, "private subprocess detail") {
		t.Fatal("operation diagnostic lost the failure or verified recovery outcome", log, err)
	}
}

func TestMinecraftStackInterruptedUpdateRecoversWithoutRetry(t *testing.T) {
	whitelistSurfaceFixture(t)
	base := t.TempDir()
	first, err := openOperationStore(base)
	if err != nil {
		t.Fatal(err)
	}
	journal, _, err := first.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, "jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = first.transition(journal.OperationID, operationValidating, "validating", "Checking stack."); err != nil {
		t.Fatal(err)
	}
	if _, err = first.transition(journal.OperationID, operationRunning, "updating", "Updating stack."); err != nil {
		t.Fatal(err)
	}
	if err = first.close(); err != nil {
		t.Fatal(err)
	}
	second, err := openOperationStore(base)
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	current, err := second.currentMinecraftMaintenance()
	if err != nil || current == nil || current.OperationType != operationTypeMinecraftUpdate || current.State != operationNeedsAttention || current.Stage != "interrupted" {
		t.Fatalf("recovery: %#v %v", current, err)
	}
	if _, _, err = second.beginMinecraftMaintenance("sha256:"+strings.Repeat("7", 64), operationTypeMinecraftUpdate, "jv-a1b2c3"); err == nil {
		t.Fatal("interrupted update automatically retried")
	}
}

func TestCombinedStackSelectionValidationAndWorkerBinding(t *testing.T) {
	whitelistSurfaceFixture(t)
	oldStatus, oldWorker := runAdminVersionStatus, startMinecraftStackUpdateWorker
	defer func() { runAdminVersionStatus = oldStatus; startMinecraftStackUpdateWorker = oldWorker }()
	reads, starts := 0, 0
	runAdminVersionStatus = func(_ context.Context, policy, version, software, tag string) ([]byte, error) {
		reads++
		if policy != "" || version != "" || software != "paper" || tag != "release_1.2-3" {
			t.Fatalf("combined proposal lost: %q %q %q %q", policy, version, software, tag)
		}
		return []byte(`{"stack_state":"updates_available","update_available":true,"server_supported":true,"plan_fingerprint":"` + testMinecraftResetFingerprint + `"}`), nil
	}
	startMinecraftStackUpdateWorker = func(_ *server, _ string, request minecraftStackUpdateRequest, _ session) {
		starts++
		if request.ServerType != "paper" || request.ImageTag != "release_1.2-3" || request.PlanFingerprint != testMinecraftResetFingerprint || !request.ConfirmPlayers {
			t.Fatalf("worker did not receive reviewed selections: %#v", request)
		}
	}
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	for _, tag := range []string{"../bad", "-bad", "tag:other", strings.Repeat("a", 129)} {
		body, err := json.Marshal(minecraftStackUpdateRequest{InstanceID: "jv-a1b2c3", ServerType: "paper", ImageTag: tag, PlanFingerprint: testMinecraftResetFingerprint})
		if err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", string(body)))
		if rr.Code != http.StatusBadRequest || reads != 0 || starts != 0 {
			t.Fatalf("invalid tag reached maintenance: %q %d", tag, rr.Code)
		}
	}
	body, err := json.Marshal(minecraftStackUpdateRequest{InstanceID: "jv-a1b2c3", ServerType: "paper", ImageTag: "release_1.2-3", PlanFingerprint: testMinecraftResetFingerprint, ConfirmPlayers: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		rr := httptest.NewRecorder()
		s.adminMinecraftStackUpdate(rr, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/jv-a1b2c3/version/update", string(body)))
		if rr.Code != http.StatusAccepted {
			t.Fatalf("combined update: %d %s", rr.Code, rr.Body.String())
		}
	}
	if starts != 1 {
		t.Fatalf("combined proposal started %d operations", starts)
	}
}

func TestCombinedStackWorkerPersistsIncompleteRecovery(t *testing.T) {
	x := newFailedUpdateSafetyFixture(t, "pending")
	oldRun := runMinecraftStackUpdate
	defer func() { runMinecraftStackUpdate = oldRun }()
	s := surfaceTestServer(t, roleAdministrator)
	s.operations = openTestOperationStore(t)
	journal, _, err := s.operations.beginMinecraftMaintenance(testMinecraftResetFingerprint, operationTypeMinecraftUpdate, "jv-a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	runMinecraftStackUpdate = func(_ context.Context, fingerprint string, players bool, software, tag string) error {
		calls++
		if fingerprint != testMinecraftResetFingerprint || !players || software != "purpur" || tag != "latest" {
			t.Fatal("reviewed combined request lost")
		}
		return &minecraftStackMaintenanceError{message: "Previous server recovery is incomplete."}
	}
	err = executeMinecraftStackUpdate(context.Background(), s, journal.OperationID, minecraftStackUpdateRequest{InstanceID: "jv-a1b2c3", ServerType: "purpur", ImageTag: "latest", PlanFingerprint: testMinecraftResetFingerprint, ConfirmPlayers: true}, session{})
	assertFailedUpdateProofCount(t, x, "pending")
	assertStartupUpdateLocks(t, s.operations, true)
	current, readErr := s.operations.currentMinecraftMaintenance()
	if err == nil || readErr != nil || current == nil || current.State != operationNeedsAttention || !strings.Contains(current.Status, "recovery is incomplete") || calls != 1 {
		t.Fatalf("incomplete recovery: %#v %v %v calls=%d", current, err, readErr, calls)
	}
}
