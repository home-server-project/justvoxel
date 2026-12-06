package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func systemSetupPlanForStorageTest(t *testing.T) *adminSetupNormalizedPlan {
	t.Helper()
	var response adminSetupPlanResponse
	if err := json.Unmarshal([]byte(validAdminSetupPlanResponse), &response); err != nil {
		t.Fatal(err)
	}
	return response.Normalized
}

func beginStorageTestOperation(t *testing.T, store *operationStore) operationJournal {
	t.Helper()
	op, created, err := store.beginSetup(testSetupFingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("setup operation was not created")
	}
	return op
}

func TestSetupStorageRequestCarriesNFSAndTransientSMBSecret(t *testing.T) {
	for _, tc := range []struct {
		name, backupType, source, password string
		wantPassword bool
	}{
		{name: "nfs", backupType: "nfs", source: "nas:/backups"},
		{name: "smb", backupType: "smb", source: "//nas/backups", password: "super-secret", wantPassword: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestOperationStore(t)
			operation := beginStorageTestOperation(t, store)
			plan := systemSetupPlanForStorageTest(t)
			plan.Backups.Type = tc.backupType
			plan.Backups.Path = "/var/mnt/backups/minecraft"
			plan.Backups.MountPoint = "/var/mnt/backups"
			plan.Backups.Source = tc.source
			plan.Backups.ExpectedSource = tc.source
			plan.Backups.Username = ""
			plan.Backups.Domain = ""
			plan.Backups.CredentialsRequired = false
			if tc.backupType == "smb" {
				plan.Backups.Username = "backup-user"
				plan.Backups.CredentialsRequired = true
			}

			old := runAdminSetupStorageTransactionHelper
			defer func() { runAdminSetupStorageTransactionHelper = old }()
			runAdminSetupStorageTransactionHelper = func(_ context.Context, action string, payload []byte) ([]byte, []byte, error) {
				body := string(payload)
				for _, want := range []string{`"type":"` + tc.backupType + `"`, `"source":"` + tc.source + `"`} {
					if !strings.Contains(body, want) {
						t.Fatalf("payload missing %s: %s", want, body)
					}
				}
				hasPassword := strings.Contains(body, `"smb_password":`)
				if tc.wantPassword != hasPassword {
					t.Fatalf("SMB password field presence mismatch in payload: %s", body)
				}
				if tc.wantPassword && !strings.Contains(body, tc.password) {
					t.Fatalf("SMB password value missing from helper payload: %s", body)
				}
				if action == "validate" {
					return []byte(`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes"}`), nil, nil
				}
				return []byte(`{"ok":true,"applied":true,"phase":"storage_verified","rollback_state":"not_started","rollback_result":""}`), nil, nil
			}
			if err := executeSetupStorage(context.Background(), store, operation.OperationID, plan, tc.password); err != nil {
				t.Fatal(err)
			}
			current, err := store.currentSetup()
			if err != nil || current == nil || current.State != operationRunning || current.Stage != "storage_verified" {
				t.Fatalf("current=%#v err=%v", current, err)
			}
			journalData, err := json.Marshal(current)
			if err != nil {
				t.Fatal(err)
			}
			if tc.password != "" && strings.Contains(string(journalData), tc.password) {
				t.Fatal("SMB password leaked into operation journal")
			}
		})
	}
}

func TestExecuteSetupLocalStorageSuccessLeavesRunningForLaterA5Stages(t *testing.T) {
	store := openTestOperationStore(t)
	operation := beginStorageTestOperation(t, store)
	plan := systemSetupPlanForStorageTest(t)

	old := runAdminSetupStorageTransactionHelper
	defer func() { runAdminSetupStorageTransactionHelper = old }()
	actions := []string{}
	runAdminSetupStorageTransactionHelper = func(_ context.Context, action string, payload []byte) ([]byte, []byte, error) {
		actions = append(actions, action)
		body := string(payload)
		if strings.Contains(strings.ToLower(body), "password") {
			t.Fatalf("A5.3 payload contains a secret field: %s", body)
		}
		for _, want := range []string{operation.OperationID, testSetupFingerprint, `"type":"system"`, `"path":"/var/lib/justvoxel/minecraft"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("A5.3 payload missing %q: %s", want, body)
			}
		}
		switch action {
		case "validate":
			return []byte(`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes"}`), nil, nil
		case "apply":
			return []byte(`{"ok":true,"applied":true,"phase":"storage_verified","rollback_state":"not_started","rollback_result":""}`), nil, nil
		default:
			t.Fatalf("unexpected action %q", action)
			return nil, nil, nil
		}
	}

	if err := executeSetupLocalStorage(context.Background(), store, operation.OperationID, plan); err != nil {
		t.Fatal(err)
	}
	if strings.Join(actions, ",") != "validate,apply" {
		t.Fatalf("actions = %v, want validate,apply", actions)
	}
	current, err := store.currentSetup()
	if err != nil || current == nil {
		t.Fatalf("current=%#v err=%v", current, err)
	}
	if current.State != operationRunning || current.Stage != "storage_verified" {
		t.Fatalf("current state/stage = %s/%s, want running/storage_verified", current.State, current.Stage)
	}
}

func TestExecuteSetupLocalStoragePreflightFailureClosesWithoutMutation(t *testing.T) {
	store := openTestOperationStore(t)
	operation := beginStorageTestOperation(t, store)
	plan := systemSetupPlanForStorageTest(t)
	old := runAdminSetupStorageTransactionHelper
	defer func() { runAdminSetupStorageTransactionHelper = old }()
	runAdminSetupStorageTransactionHelper = func(_ context.Context, action string, _ []byte) ([]byte, []byte, error) {
		if action != "validate" {
			t.Fatalf("unexpected action after rejected preflight: %q", action)
		}
		return []byte(`{"ok":false,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes","error":"Reviewed local storage no longer matches the current appliance state."}`), nil, nil
	}
	if err := executeSetupLocalStorage(context.Background(), store, operation.OperationID, plan); err == nil {
		t.Fatal("expected rejected local-storage preflight")
	}
	finished, err := store.get(operation.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	if finished.State != operationRolledBack {
		t.Fatalf("finished state = %s, want rolled_back", finished.State)
	}
}

func TestExecuteSetupLocalStorageRollbackFailureNeedsAttention(t *testing.T) {
	store := openTestOperationStore(t)
	operation := beginStorageTestOperation(t, store)
	plan := systemSetupPlanForStorageTest(t)
	old := runAdminSetupStorageTransactionHelper
	defer func() { runAdminSetupStorageTransactionHelper = old }()
	runAdminSetupStorageTransactionHelper = func(_ context.Context, action string, _ []byte) ([]byte, []byte, error) {
		if action == "validate" {
			return []byte(`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes"}`), nil, nil
		}
		return []byte(`{"ok":false,"applied":false,"phase":"storage_rollback","rollback_state":"failed","rollback_result":"needs_attention","error":"Storage rollback could not be completed safely; recovery evidence was preserved."}`), nil, nil
	}
	if err := executeSetupLocalStorage(context.Background(), store, operation.OperationID, plan); err == nil {
		t.Fatal("expected storage rollback failure")
	}
	current, err := store.currentSetup()
	if err != nil || current == nil || current.State != operationNeedsAttention {
		t.Fatalf("current=%#v err=%v", current, err)
	}
}

func TestSetupStorageHelperResponseIsStrict(t *testing.T) {
	request := setupStorageTransactionRequest{
		SchemaVersion: operationSchemaVersion,
		OperationID: "12345678-1234-4123-8123-123456789abc",
		PlanFingerprint: testSetupFingerprint,
		Storage: setupStorageTransactionTarget{Type: "system", Path: "/var/lib/justvoxel/minecraft"},
		Backups: setupStorageTransactionTarget{Type: "system", Path: "/var/lib/justvoxel/backups"},
	}
	old := runAdminSetupStorageTransactionHelper
	defer func() { runAdminSetupStorageTransactionHelper = old }()
	for _, output := range []string{
		`{"ok":true,`,
		"{\"phase\":\"\xff\",\"rollback_state\":\"not_started\"}",
		`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started"}unexpected`,
		`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes","unexpected":true}`,
		`{"ok":true,"applied":false,"phase":"storage_preflight","rollback_state":"not_started","rollback_result":"no_changes"} {}`,
		`{"ok":true,"applied":false,"phase":"","rollback_state":"not_started","rollback_result":"no_changes"}`,
	} {
		runAdminSetupStorageTransactionHelper = func(_ context.Context, _ string, _ []byte) ([]byte, []byte, error) {
			return []byte(output), nil, nil
		}
		if _, err := runSetupStorageTransactionAction(context.Background(), "validate", setupStorageValidateTimeout, request); err == nil {
			t.Fatalf("invalid helper response accepted: %s", output)
		}
	}
}

func TestSetupStorageActionsShareRuntimeMountNamespace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	t.Setenv("SETUP_TEST_HOST_MOUNT", filepath.Join(root, "host-mount"))
	// The fixture only models PID 1's mount table. It executes no production
	// helper and uses an invalid real-helper request for every action.
	const nsenter = `#!/bin/sh
[ "$1" = --mount=/proc/1/ns/mnt ] && [ "$2" = -- ] || exit 31
case "$3" in
    /usr/libexec/justvoxel/mjust/admin-setup-storage-transaction-json)
        read -r request && [ "$request" = fixture ] || exit 32
        case "$4" in
            validate) printf '%s' '{"ok":true,"phase":"storage_preflight","rollback_state":"not_started"}' ;;
            apply) : > "$SETUP_TEST_HOST_MOUNT"
                printf '%s' '{"ok":true,"applied":true,"phase":"storage_verified","rollback_state":"not_started"}' ;;
            rollback|recover) printf '%s' '{"ok":true,"phase":"storage_rolled_back","rollback_state":"succeeded","rollback_result":"rolled_back"}' ;;
            *) exit 33 ;;
        esac ;;
    /usr/libexec/justvoxel/mjust/instance-runtime-prerequisites)
        [ "$4" = validate ] && [ "$8" = /var/mnt/justvoxel-data ] && [ -f "$SETUP_TEST_HOST_MOUNT" ] ;;
    *) exit 34 ;;
esac
`
	if err := os.WriteFile(filepath.Join(root, "nsenter"), []byte(nsenter), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	backend := instanceRuntimeBackend{command: instanceRuntimeCommand}
	record := instanceRuntimeRecord{
		Runtime: minecraftInstanceRuntimeConfig{ID: "jv-a1b2c3", UID: 1000, GID: 1000},
		Storage: instanceRuntimeStorage{
			Root: "/var/mnt/justvoxel-data", DataPath: "/var/mnt/justvoxel-data/minecraft-instances/jv-a1b2c3/data",
			MountPoint: "/var/mnt/justvoxel-data", UUID: "11111111-2222-3333-4444-555555555555", Source: "/dev/vdb1",
		},
	}
	if err := backend.storage(ctx, "validate", record); !errors.Is(err, errInstanceRuntimeStorageIdentity) {
		t.Fatalf("runtime preflight before Setup applies the mount: %v", err)
	}
	for _, action := range []string{"validate", "apply", "rollback", "recover"} {
		response, err := runSetupStorageTransactionPayload(ctx, action, setupStorageValidateTimeout, []byte("fixture\n"), "")
		if err != nil || !response.OK {
			t.Fatalf("%s: response=%#v err=%v", action, response, err)
		}
		if action == "apply" {
			if err := backend.storage(ctx, "validate", record); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestSetupStorageRollbackSeparatesStderrFromJSON(t *testing.T) {
	old := runAdminSetupStorageTransactionHelper
	t.Cleanup(func() { runAdminSetupStorageTransactionHelper = old })
	for _, tc := range []struct {
		name, exitCode string
	}{
		{name: "successful rollback", exitCode: "0"},
		{name: "failed process with success response", exitCode: "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runAdminSetupStorageTransactionHelper = func(ctx context.Context, _ string, _ []byte) ([]byte, []byte, error) {
				cmd := exec.CommandContext(ctx, "/bin/sh", "-c", `
					printf '%s\n' '{"ok":true,"applied":false,"phase":"storage_rolled_back","rollback_state":"succeeded","rollback_result":"rolled_back"}'
					printf '%s\n' 'diagnostic private password with spaces' >&2
					exit "$1"
				`, "fixture", tc.exitCode)
				return captureSetupRuntimeTransactionOutput(cmd)
			}
			response, err := runSetupStorageTransactionAction(context.Background(), "rollback", setupStorageRollbackTimeout, setupStorageTransactionRequest{SMBPassword: "private password with spaces"})
			diagnostic := response.Evidence["helper_stderr"]
			if tc.exitCode == "0" {
				if err != nil || !response.OK || response.RollbackResult != "rolled_back" {
					t.Fatalf("response=%#v err=%v", response, err)
				}
			} else {
				var helperErr *setupHelperExecutionError
				if response.OK || !errors.As(err, &helperErr) {
					t.Fatalf("response=%#v err=%v", response, err)
				}
				diagnostic = helperErr.Output
			}
			if !strings.Contains(diagnostic, "diagnostic") || strings.Contains(diagnostic, "private") || strings.ContainsAny(diagnostic, "\r\n") {
				t.Fatalf("unsafe or missing diagnostic: %q", diagnostic)
			}
		})
	}
}

func TestAdminSetupApplyDoesNotLaunchDuplicateWorker(t *testing.T) {
	useTestMinecraftInstances(t)
	s := surfaceTestServer(t, roleAdministrator)
	store := openTestOperationStore(t)
	attachTestOperationStore(t, s, store)

	oldPlan := runAdminSetupPlanHelper
	oldDiscovery := runAdminDiscoveryHelper
	oldWorker := startSetupWorker
	defer func() {
		runAdminSetupPlanHelper = oldPlan
		runAdminDiscoveryHelper = oldDiscovery
		startSetupWorker = oldWorker
	}()

	runAdminSetupPlanHelper = func(_ context.Context, _ []byte) ([]byte, error) {
		return []byte(validAdminSetupPlanResponse), nil
	}
	runAdminDiscoveryHelper = func(_ context.Context, _ string) ([]byte, error) {
		return []byte(`{"configured":false,"minecraft":{},"backup":{}}`), nil
	}
	workerCalls := 0
	startSetupWorker = func(_ *server, _ string, _ adminSetupNormalizedPlan, secret []byte) {
		workerCalls++
		zeroBytes(secret)
	}

	body := setupApplyBody(t, exactSetupApplyFingerprint(t))
	for i := 0; i < 2; i++ {
		rr := httptest.NewRecorder()
		s.adminSetupApply(rr, surfaceRequest(http.MethodPost, "/v1/admin/setup/apply", body))
		want := http.StatusAccepted
		if i == 1 {
			want = http.StatusOK
		}
		if rr.Code != want {
			t.Fatalf("apply %d status = %d, want %d: %s", i+1, rr.Code, want, rr.Body.String())
		}
	}
	if workerCalls != 1 {
		t.Fatalf("worker calls = %d, want exactly one", workerCalls)
	}
}


func TestSetupStorageHelperResponseCarriesStructuredEvidence(t *testing.T) {
	request := setupStorageTransactionRequest{
		SchemaVersion:   operationSchemaVersion,
		OperationID:     "12345678-1234-4123-8123-123456789abc",
		PlanFingerprint: testSetupFingerprint,
		Storage:         setupStorageTransactionTarget{Type: "system", Path: "/var/lib/justvoxel/minecraft"},
		Backups:         setupStorageTransactionTarget{Type: "system", Path: "/var/lib/justvoxel/backups"},
	}
	old := runAdminSetupStorageTransactionHelper
	defer func() { runAdminSetupStorageTransactionHelper = old }()
	runAdminSetupStorageTransactionHelper = func(_ context.Context, _ string, _ []byte) ([]byte, []byte, error) {
		return []byte(`{"ok":true,"applied":true,"phase":"storage_verified","rollback_state":"not_started","rollback_result":"","evidence":{"data_write_probe":"passed","backup_write_probe":"passed","transaction_mount_count":"0"}}`), nil, nil
	}
	response, err := runSetupStorageTransactionAction(context.Background(), "apply", setupStorageApplyTimeout, request)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"data_write_probe":        "passed",
		"backup_write_probe":      "passed",
		"transaction_mount_count": "0",
	} {
		if response.Evidence[key] != want {
			t.Fatalf("evidence[%s] = %q, want %q", key, response.Evidence[key], want)
		}
	}
}
