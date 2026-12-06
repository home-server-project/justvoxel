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

const (
	bedrockTestOldVersion = "1.26.66.1"
	bedrockTestNewVersion = "1.26.70.2"
	bedrockTestArchive    = "instance-backup-bedrock-2026-10-15-1200.tar.gz"
)

type bedrockUpdateFixture struct {
	*instanceActivationFixture
	record                                 instanceRuntimeRecord
	server                                 *server
	release, artifact, online, installed   string
	wrongVersion, failBackup, failRollback bool
	starts                                 int
	steps                                  []string
	world, originalWorld                   string
}

func newBedrockUpdateFixture(t *testing.T) *bedrockUpdateFixture {
	t.Helper()
	f, record := newContainerPublicationFixture(t, "bedrock", bedrockTestOldVersion, "")
	x := &bedrockUpdateFixture{instanceActivationFixture: f, record: record, server: surfaceTestServer(t, roleAdministrator),
		release: bedrockTestNewVersion, artifact: "verified-publisher-etag", online: "0"}
	x.server.operations = openTestOperationStore(t)
	oldStatus, oldStorage, oldLock, oldPermit, oldExclusion := runAdminVersionStatus, instanceBackupStorageCommand, pluginRuntimeLockPath, instanceRestorePermitRoot, instanceRestoreExclusionPath
	t.Cleanup(func() {
		runAdminVersionStatus, instanceBackupStorageCommand, pluginRuntimeLockPath, instanceRestorePermitRoot, instanceRestoreExclusionPath = oldStatus, oldStorage, oldLock, oldPermit, oldExclusion
	})
	pluginRuntimeLockPath = filepath.Join(t.TempDir(), "maintenance.lock")
	instanceRestorePermitRoot = t.TempDir()
	instanceRestoreExclusionPath = filepath.Join(t.TempDir(), "restore-exclusion.lock")
	f.backend.pause = func(context.Context, time.Duration) error { return nil }
	id := record.Runtime.ID
	x.world, x.originalWorld = filepath.Join(record.Storage.DataPath, "world-proof"), filepath.Join(t.TempDir(), "original-world")
	x.writeWorld(t, x.world, "original world")
	runAdminVersionStatus = func(ctx context.Context, policy, version, _, _ string) ([]byte, error) {
		if ctx.Value(instanceVersionKey{}) != id {
			t.Fatal("publisher lookup lost its instance identity")
		}
		committed, err := f.backend.readRecord(id)
		if err != nil {
			return nil, err
		}
		if policy != "pinned" {
			version = x.release
		}
		var release *bedrockReleaseEvidence
		if x.artifact != "" && version != "" {
			release = &bedrockReleaseEvidence{"https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-" + version + ".zip", x.artifact}
		}
		return json.Marshal(adminVersionStatus{ServerType: "bedrock", ConfiguredVersion: committed.Runtime.Version, Policy: policy,
			Installed: x.installed, Available: x.release, Recommended: x.release, AvailableChannel: "RELEASE",
			SelectedCandidate: version, BedrockRelease: release})
	}
	base := f.backend.command
	imageID := "sha256:" + strings.Repeat("a", 64)
	f.backend.command = func(ctx context.Context, command string, args ...string) ([]byte, error) {
		switch {
		case command == bedrockVersionStatusHelper:
			if !slices.Equal(args, []string{"--instance", id, "--bedrock-running-version"}) {
				t.Fatal("foreign Bedrock version lookup", args)
			}
			current, err := f.backend.readRecord(id)
			if err != nil {
				return nil, err
			}
			version := current.Runtime.Version
			if version == bedrockTestNewVersion && x.wrongVersion {
				version = "1.26.69.1"
			}
			return []byte(version), nil
		case command == "podman" && len(args) == 5 && args[0] == "image":
			if args[2] != instanceRuntimeImage(record.Runtime) {
				t.Fatal("version update changed image selection", args)
			}
			return []byte(imageID), nil
		case command == "podman" && len(args) == 6 && args[4] == "{{.Image}}":
			if args[5] != "minecraft-"+id {
				t.Fatal("foreign image inspection", args)
			}
			return []byte(imageID), nil
		case command == "podman" && len(args) > 0 && args[0] == "exec":
			if len(args) != 6 || !slices.Equal(args[:5], bedrockConsoleFixturePrefix(record.Runtime)) {
				t.Fatal("unexpected Bedrock console identity", args)
			}
			return nil, nil
		case command == "podman" && len(args) > 1 && args[0] == "logs":
			if args[len(args)-1] != "minecraft-"+id {
				t.Fatal("foreign player query", args)
			}
			return []byte("There are " + x.online + "/1 players online"), nil
		case command == "systemctl" && len(args) == 3 && args[0] == "start":
			if args[2] != "minecraft-"+id+".service" {
				t.Fatal("foreign restart", args)
			}
			current, err := f.backend.readRecord(id)
			if err != nil || f.backend.verifyLive(current) != nil {
				t.Fatal("started before committing runtime", err)
			}
			x.starts++
			if current.Runtime.Version == bedrockTestNewVersion {
				_, env, _ := f.backend.paths(id)
				if !bytes.Contains(publicationFixtureBytes(t, f.backend, env), []byte("DIRECT_DOWNLOAD_URL="+officialBedrockArtifactURL(bedrockTestNewVersion)+"\n")) {
					t.Fatal("candidate did not pin the verified publisher artifact")
				}
				if _, err := os.Stat(filepath.Join(instanceRestorePermitRoot, "instance-restore-start-"+id+".json")); err != nil || x.readWorld(t, x.originalWorld) != "original world" {
					t.Fatal("candidate started before recovery evidence was ready", err)
				}
				x.writeWorld(t, x.world, "upgraded world")
			}
			f.states[id], f.containers[id] = "active", "running"
			return nil, nil
		}
		return base(ctx, command, args...)
	}
	metadata := instanceBackupMetadata{ID: id, Archive: bedrockTestArchive, Software: "bedrock", Version: record.Runtime.Version}
	fingerprint := instanceHash([]byte("Bedrock cold backup and restore plan"))
	instanceBackupStorageCommand = func(_ context.Context, command string, args ...string) ([]byte, error) {
		if command != "nsenter" || args[4] != id {
			t.Fatal("foreign backup or restore", command, args)
		}
		action := args[3]
		x.steps = append(x.steps, action)
		switch action {
		case "preflight":
			return nil, nil
		case "create-version-update":
			if f.states[id] != "inactive" {
				t.Fatal("backup taken before graceful shutdown")
			}
			if x.failBackup {
				return nil, errors.New("backup failed")
			}
			return json.Marshal(metadata)
		case "retire-version-update":
			return nil, nil
		case "plan-version-update":
			return json.Marshal(instanceRestoreInspection{Metadata: metadata, Integrity: "verified", Fingerprint: fingerprint})
		case "prepare-version-update":
			binding := strings.Split(args[8], ":")
			committed, err := f.backend.readRecord(id)
			if err != nil || bedrockVersionRecordHash(committed) != binding[2] {
				t.Fatal("restore preparation did not bind the active commitment", err)
			}
			j := instanceRestoreJournal{Schema: 1, ID: id, Transaction: strings.Repeat("a", 32), ConfigSHA256: bedrockVersionRecordHash(committed),
				Parent: []uint64{1, 2}, Original: []uint64{1, 3}, Replacement: []uint64{1, 4}, Archive: bedrockTestArchive,
				Fingerprint: fingerprint, Stage: "ready_to_apply", OriginallyRunning: args[7] == "true",
				UpdateOperation: binding[0], UpdateTargetConfig: binding[1], UpdateOriginalConfig: binding[2]}
			return nil, f.backend.writeJSON(filepath.Join(f.backend.root, id, "restore-journal.json"), j, true)
		}
		j, err := f.backend.restoreJournal(id)
		if err != nil {
			return nil, err
		}
		switch action {
		case "activate":
			x.writeWorld(t, x.originalWorld, x.readWorld(t, x.world))
			j.Stage = "original_preserved"
		case "rollback":
			if x.failRollback {
				return nil, errors.New("world rollback failed")
			}
			x.writeWorld(t, x.world, x.readWorld(t, x.originalWorld))
			j.Stage = "original_restored"
		default:
			j.Stage = map[string]string{"shutdown": "shutdown", "verifying": "runtime_verification", "completed": "completed",
				"rollback-verifying": "rollback_verification", "rolled-back": "rolled_back"}[action]
			if j.Stage == "" {
				t.Fatal("unexpected restore action", action)
			}
		}
		return nil, f.backend.writeJSON(filepath.Join(f.backend.root, id, "restore-journal.json"), j, true)
	}
	return x
}

func (x *bedrockUpdateFixture) writeWorld(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func (x *bedrockUpdateFixture) readWorld(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (x *bedrockUpdateFixture) plan(t *testing.T, policy, version string) adminVersionStatus {
	t.Helper()
	record, err := x.backend.readRecord(x.record.Runtime.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := x.backend.bedrockVersionPlan(context.Background(), record, policy, version)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestBedrockVersionReviewBindsReleaseChoiceAndCommittedRecord(t *testing.T) {
	x := newBedrockUpdateFixture(t)
	recommended := x.plan(t, "recommended", "")
	latest := x.plan(t, "latest", "")
	exact := x.plan(t, "pinned", "1.26.69.1")
	if recommended.SelectedCandidate != x.release || latest.SelectedCandidate != x.release ||
		exact.SelectedCandidate != "1.26.69.1" || !exact.UpdateAvailable ||
		recommended.PlanFingerprint == latest.PlanFingerprint || exact.PlanFingerprint == latest.PlanFingerprint {
		t.Fatal("Bedrock release choice was substituted or the policy was not signed")
	}
	x.artifact = "changed-publisher-etag"
	if refreshed := x.plan(t, "latest", ""); refreshed.PlanFingerprint == latest.PlanFingerprint {
		t.Fatal("stale publisher evidence accepted")
	}
	x.artifact = ""
	if plan := x.plan(t, "pinned", x.release); plan.PlanFingerprint != "" || plan.UpdateAvailable {
		t.Fatal("unverified artifact was accepted")
	}
	x.artifact = "verified-publisher-etag"
	for _, version := range []string{"1.26.66.0", "1.26.71-preview", "1.26.71.1.2", "LATEST"} {
		if plan := x.plan(t, "pinned", version); plan.PlanFingerprint != "" || plan.UpdateAvailable {
			t.Fatal("invalid or downgraded release was accepted", version)
		}
	}
	initial := x.record
	if err := x.backend.publishVersionPreference(initial, "recommended", initial.Runtime.Version, "pinned", "stable"); err != nil {
		t.Fatal(err)
	}
	if refreshed := x.plan(t, "latest", ""); refreshed.PlanFingerprint == latest.PlanFingerprint {
		t.Fatal("changed committed configuration retained the old fingerprint")
	}
}

func TestBedrockVersionReviewWithoutInstalledEvidence(t *testing.T) {
	x := newBedrockUpdateFixture(t)
	id, configured := x.record.Runtime.ID, x.record.Runtime.Version
	x.states[id], x.containers[id] = "inactive", ""
	x.release = configured

	current := x.plan(t, "pinned", configured)
	if current.Installed != "" || current.ConfiguredVersion != configured ||
		current.MinecraftState != "unavailable" || current.StackState != "unavailable" || current.UpdateAvailable {
		t.Fatalf("unexpected status without installed evidence: %+v", current)
	}
	if current.Available != configured || current.Recommended != configured || current.SelectedCandidate != configured ||
		current.AvailableChannel != "RELEASE" || current.CandidateChannel != "RELEASE" || current.PlanFingerprint == "" {
		t.Fatalf("verified publisher information was lost: %+v", current)
	}

	preference := x.plan(t, "latest", "")
	if preference.Installed != "" || preference.MinecraftState != "unavailable" || preference.StackState != "updates_available" ||
		!preference.UpdateAvailable || preference.RuntimeUpdateRequired || preference.PlanFingerprint == "" {
		t.Fatalf("unexpected preference-only plan: %+v", preference)
	}

	x.release = bedrockTestNewVersion
	update := x.plan(t, "latest", "")
	if update.Installed != "" || update.Available != x.release || update.SelectedCandidate != x.release ||
		update.MinecraftState != "updates_available" || update.StackState != "updates_available" ||
		!update.UpdateAvailable || !update.RuntimeUpdateRequired || update.PlanFingerprint == preference.PlanFingerprint || update.PlanFingerprint == "" {
		t.Fatalf("verified update for a stopped instance was lost: %+v", update)
	}

	x.installed = configured
	verified := x.plan(t, "pinned", configured)
	if verified.Installed != configured || verified.MinecraftState != "up_to_date" || verified.StackState != "up_to_date" {
		t.Fatalf("unexpected status with matching installed evidence: %+v", verified)
	}
}

func TestBedrockVersionApplyBindsInstanceAndPlayerConsent(t *testing.T) {
	x := newBedrockUpdateFixture(t)
	oldWorker := startMinecraftStackUpdateWorker
	t.Cleanup(func() { startMinecraftStackUpdateWorker = oldWorker })
	starts := 0
	startMinecraftStackUpdateWorker = func(_ *server, _ string, r minecraftStackUpdateRequest, _ session) {
		starts++
		if !r.NativeBedrock || !r.ConfirmPlayers || r.InstanceID != x.record.Runtime.ID {
			t.Fatal("Bedrock worker lost its reviewed request", r)
		}
	}
	id := x.record.Runtime.ID
	plan := x.plan(t, "latest", "")
	apply := func(fingerprint, consent string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		x.server.adminMinecraftStackUpdate(response, surfaceRequest(http.MethodPost, "/v1/minecraft/instances/"+id+"/version/update",
			`{"policy":"latest","plan_fingerprint":"`+fingerprint+`","confirm_players":`+consent+`}`))
		return response
	}
	x.online = "1"
	if r := apply(testMinecraftResetFingerprint, "true"); r.Code != http.StatusConflict {
		t.Fatal("stale review accepted", r.Body.String())
	}
	if r := apply(plan.PlanFingerprint, "false"); r.Code != http.StatusConflict || starts != 0 {
		t.Fatal("players interrupted without approval", r.Body.String())
	}
	if r := apply(plan.PlanFingerprint, "true"); r.Code != http.StatusAccepted || starts != 1 {
		t.Fatal("reviewed Bedrock update was not queued", r.Body.String())
	}
}

func TestBedrockVersionPreferenceOnlyApplyLeavesRuntimeUntouched(t *testing.T) {
	x := newBedrockUpdateFixture(t)
	x.release = x.record.Runtime.Version
	x.online = "1"
	id := x.record.Runtime.ID
	_, env, quadlet := x.backend.paths(id)
	beforeEnv, beforeQuadlet := publicationFixtureBytes(t, x.backend, env), publicationFixtureBytes(t, x.backend, quadlet)
	for _, preference := range []string{"recommended", "latest", "pinned"} {
		version := ""
		if preference == "pinned" {
			version = x.release
		}
		plan := x.plan(t, preference, version)
		if !plan.UpdateAvailable || plan.RuntimeUpdateRequired {
			t.Fatal("expected a preference-only change", plan)
		}
		journal, _, err := x.server.operations.beginMinecraftMaintenance(plan.PlanFingerprint, operationTypeMinecraftUpdate, id)
		if err != nil {
			t.Fatal(err)
		}
		r := minecraftStackUpdateRequest{NativeBedrock: true, InstanceID: id, Policy: preference, Version: version, PlanFingerprint: plan.PlanFingerprint}
		if err = executeMinecraftStackUpdate(context.Background(), x.server, journal.OperationID, r, session{}); err != nil {
			t.Fatal(err)
		}
		got, err := x.backend.readRecord(id)
		want := x.record
		want.PreferredVersionPolicy = preference
		if err != nil || !reflect.DeepEqual(got, want) || x.starts != 0 || len(x.steps) != 0 ||
			!bytes.Equal(beforeEnv, publicationFixtureBytes(t, x.backend, env)) || !bytes.Equal(beforeQuadlet, publicationFixtureBytes(t, x.backend, quadlet)) {
			t.Fatal("preference-only Apply affected the runtime", err)
		}
	}
}

func TestBedrockVersionRuntimeVerificationAndRecovery(t *testing.T) {
	for _, scenario := range []struct {
		name                                        string
		stopped, badVersion, badBackup, badRecovery bool
		legacy, badRepair                           bool
	}{
		{name: "successful running"},
		{name: "successful stopped", stopped: true},
		{name: "failed cold backup", badBackup: true},
		{name: "ready but wrong version", badVersion: true},
		{name: "world recovery requires retry", badVersion: true, badRecovery: true},
		{name: "legacy running update", legacy: true},
		{name: "legacy stopped update", legacy: true, stopped: true},
		{name: "legacy rollback", legacy: true, badVersion: true},
		{name: "legacy backup failure", legacy: true, badBackup: true},
		{name: "interrupted legacy repair", legacy: true, badRepair: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			x := newBedrockUpdateFixture(t)
			x.wrongVersion, x.failBackup, x.failRollback = scenario.badVersion, scenario.badBackup, scenario.badRecovery
			id, siblingID := x.record.Runtime.ID, x.configs[1].ID
			sibling, err := x.backend.readRecord(siblingID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario.stopped {
				x.states[id], x.containers[id] = "inactive", ""
			}
			_, envPath, quadletPath := x.backend.paths(id)
			quadlet := publicationFixtureBytes(t, x.backend, quadletPath)
			original := publicationFixtureBytes(t, x.backend, envPath)
			if scenario.legacy {
				original = append(original, []byte("# Retain unrelated settings\r\nEXTRA_SETTING=\"FALSE\"\r\n")...)
				x.record = commitPublicationFixture(t, x.backend, x.record, legacyBedrockFixtureEnvironment(original), quadlet)
			}
			plan := x.plan(t, "recommended", "")
			journal, _, err := x.server.operations.beginMinecraftMaintenance(plan.PlanFingerprint, operationTypeMinecraftUpdate, id)
			if err != nil {
				t.Fatal(err)
			}
			r := minecraftStackUpdateRequest{NativeBedrock: true, InstanceID: id, Policy: "recommended", PlanFingerprint: plan.PlanFingerprint, ConfirmPlayers: true}
			if scenario.badRepair {
				x.failReload = 2
			}
			err = executeMinecraftStackUpdate(context.Background(), x.server, journal.OperationID, r, session{})
			want := operationSucceeded
			version, world := bedrockTestNewVersion, "upgraded world"
			if scenario.badVersion || scenario.badBackup || scenario.badRepair {
				if err == nil {
					t.Fatal("failed verification or backup reported success")
				}
				want, version, world = operationResolved, bedrockTestOldVersion, "original world"
			} else if err != nil {
				t.Fatal(err)
			}
			finished, _ := x.server.operations.get(journal.OperationID)
			if scenario.badRecovery {
				if finished.State != operationNeedsAttention || x.readWorld(t, x.world) != "upgraded world" ||
					x.readWorld(t, x.originalWorld) != "original world" {
					t.Fatal("unfinished world recovery released the operation")
				}
				x.failRollback = false
				response := httptest.NewRecorder()
				x.server.adminMinecraftStackUpdateAcknowledge(response, surfaceRequest(http.MethodPost,
					"/v1/minecraft/instances/"+id+"/version/update/acknowledge", `{"operation_id":"`+journal.OperationID+`"}`))
				if response.Code != http.StatusAccepted {
					t.Fatal("explicit recovery rejected the preserved transaction", response.Body.String())
				}
				deadline := time.Now().Add(5 * time.Second)
				for {
					resumed, err := x.server.operations.get(journal.OperationID)
					if err != nil {
						t.Fatal(err)
					}
					if resumed.State == operationResolved {
						break
					}
					if resumed.State != operationRollingBack || time.Now().After(deadline) {
						t.Fatal("explicit recovery did not finish", resumed.State)
					}
					time.Sleep(time.Millisecond)
				}
			} else if finished.State != want {
				t.Fatal("incorrect operation result", finished.State)
			}
			current, err := x.backend.readRecord(id)
			if err != nil || current.Runtime.Version != version || current.Runtime.ImageTag != "stable" ||
				current.Runtime.ImageDigest != x.record.Runtime.ImageDigest || current.Runtime.VersionPolicy != "pinned" ||
				x.readWorld(t, x.world) != world || (x.states[id] == "inactive") != scenario.stopped {
				t.Fatal("runtime or world did not converge to the expected state", current.Runtime.Version, err)
			}
			if scenario.badBackup && slices.Contains(x.steps, "activate") {
				t.Fatal("target activated without completing the cold backup")
			}
			expectedEnv := original
			if version == bedrockTestNewVersion {
				expectedEnv = bytes.Replace(original, []byte("VERSION="+bedrockTestOldVersion+"\n"), []byte("VERSION="+bedrockTestNewVersion+"\n"), 1)
				expectedEnv = append(expectedEnv, []byte("DIRECT_DOWNLOAD_URL="+officialBedrockArtifactURL(version)+"\n")...)
			}
			if !bytes.Equal(publicationFixtureBytes(t, x.backend, envPath), expectedEnv) ||
				!bytes.Equal(publicationFixtureBytes(t, x.backend, quadletPath), quadlet) || x.backend.verifyLive(current) != nil {
				t.Fatal("version update or recovery changed unrelated runtime bytes")
			}
			if other, err := x.backend.readRecord(siblingID); err != nil || !reflect.DeepEqual(sibling, other) {
				t.Fatal("Bedrock update changed a sibling instance", err)
			}
		})
	}
}
