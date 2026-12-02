package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func historicalResetOperation(t *testing.T, store *operationStore, n int, kind, instance, parent string, state operationState, fixtures ...string) operationJournal {
	t.Helper()
	now := store.now().UTC().Format("2006-01-02T15:04:05Z07:00")
	j := operationJournal{
		SchemaVersion: operationSchemaVersion, OperationID: fmt.Sprintf("00000000-0000-4000-8000-%012x", n),
		OperationType: kind, InstanceID: instance, MatrixParent: parent, MatrixFixtures: fixtures,
		InstanceSetup: kind == operationTypeSetup, State: state, Stage: "complete", Status: "Fixture operation",
		StartedAt: now, UpdatedAt: now, FinishedAt: now, Rollback: operationRollback{State: "not_started"},
		PlanFingerprint: "sha256:" + strings.Repeat("1", 64),
	}
	if err := store.persist(j); err != nil {
		t.Fatal(err)
	}
	store.operations[j.OperationID] = j
	return j
}

func TestResetMinecraftPreservesCompletedHistoricalInventory(t *testing.T) {
	x := newResetAllFixture(t, 1)
	b, store := x.f.x.b, x.s.operations
	x.setBackupPlacement(t, 0, true)
	source := x.f.x.records[0]
	id := "jv-history1"
	source.Runtime.ID = id
	source.Storage.DataPath = filepath.Join(source.Storage.Root, "minecraft-instances", id, "data")
	backup := *source.Backups
	backup.Path = filepath.Join(backup.Root, id)
	source.Backups = &backup
	parent := historicalResetOperation(t, store, 1, operationTypeSwitchMatrix, "", "", operationSucceeded, id)
	f := switchMatrixFixture{
		Parent: parent.OperationID, ID: id, Stage: "retired", CandidateSHA256: strings.Repeat("1", 64),
		Storage: source.Storage, Placement: source.Backups, UID: source.Runtime.UID, GID: source.Runtime.GID,
	}
	if err := f.save(false); err != nil {
		t.Fatal(err)
	}
	setup := historicalResetOperation(t, store, 2, operationTypeSetup, "", "", operationSucceeded)
	request := setupRuntimeTransactionRequest{SchemaVersion: "v1", OperationID: setup.OperationID, PlanFingerprint: setup.PlanFingerprint, InstanceOnly: true, AddServer: true}
	setupEvidence := setupInstanceEvidence{Schema: 2, Request: request, Record: x.f.x.records[0], Policy: setupInstancePolicy(request),
		Publication: &setupInstancePublication{Stage: "finalized", Name: "Test server"}}
	if err := b.writeJSON(setupInstancePath(setup.OperationID), setupEvidence, false); err != nil {
		t.Fatal(err)
	}
	imageDir, err := b.privateDirectory(filepath.Dir(b.containerHistoryPath(id)), true)
	if err != nil {
		t.Fatal(err)
	}
	imageDir.Close()
	if err := b.writeJSON(b.containerHistoryPath(id), containerImageHistory{KeepPreviousImages: 1}, false); err != nil {
		t.Fatal(err)
	}
	for n := 3; n < 2051; n++ {
		state, stage := operationSucceeded, "complete"
		if n%2 == 0 {
			state, stage = operationResolved, "converting_world"
		}
		j := historicalResetOperation(t, store, n, operationTypeMinecraftSwitch, id, parent.OperationID, state)
		if err := saveSwitchEvidence(minecraftSwitchEvidence{Schema: 1, OperationID: j.OperationID, Source: id, SourceRecord: &source,
			Target: "purpur", Version: "1.21.4", Action: "convert", Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadDir(b.staging)
	if err != nil {
		t.Fatal(err)
	}
	plan := x.review(t)
	op, err := x.execute(t, plan, true)
	if err != nil || op.State != operationSucceeded {
		t.Fatal(op.State, err)
	}
	after, err := os.ReadDir(b.staging)
	if err != nil || len(before) != len(after) {
		t.Fatal("historical records were removed", err)
	}
	for i := range before {
		if before[i].Name() != after[i].Name() {
			t.Fatal("historical record changed", before[i].Name(), after[i].Name())
		}
	}
}

func TestResetInventoryRefusesUnresolvedAndUnverifiedArtifacts(t *testing.T) {
	for _, test := range []struct{ kind, category string }{
		{"unfinished", resetUnfinished}, {"malformed", resetTransaction}, {"unknown", resetTransaction},
		{"bad-directory", resetTransaction}, {"unsafe-journal", resetTransaction}, {"unfinished-matrix", resetUnfinished},
	} {
		t.Run(test.kind, func(t *testing.T) {
			x := newResetAllFixture(t, 1)
			b, store := x.f.x.b, x.s.operations
			x.setBackupPlacement(t, 0, true)
			source := x.f.x.records[0]
			switch test.kind {
			case "bad-directory":
				if err := os.Symlink(t.TempDir(), filepath.Join(b.staging, "container-images")); err != nil {
					t.Fatal(err)
				}
			case "unknown":
				if err := b.writePrivate(filepath.Join(b.staging, "mystery.json"), []byte("unknown-secret"), false); err != nil {
					t.Fatal(err)
				}
			case "unfinished-matrix":
				parent := historicalResetOperation(t, store, 1, operationTypeSwitchMatrix, "", "", operationSucceeded, source.Runtime.ID)
				f := switchMatrixFixture{Parent: parent.OperationID, ID: source.Runtime.ID, Stage: "reserved", CandidateSHA256: strings.Repeat("1", 64),
					Storage: source.Storage, Placement: source.Backups}
				if err := f.save(false); err != nil {
					t.Fatal(err)
				}
			default:
				state := operationSucceeded
				if test.kind == "unfinished" {
					state = operationNeedsAttention
				}
				j := historicalResetOperation(t, store, 1, operationTypeMinecraftSwitch, source.Runtime.ID, "", state)
				if test.kind == "malformed" {
					if err := b.writePrivate(switchEvidencePath(j.OperationID), []byte(`{"secret":"unknown-secret"}`), false); err != nil {
						t.Fatal(err)
					}
				} else if err := saveSwitchEvidence(minecraftSwitchEvidence{Schema: 1, OperationID: j.OperationID, Source: source.Runtime.ID,
					SourceRecord: &source, Target: "purpur", Version: "1.21.4", Action: "convert", Stage: "complete"}); err != nil {
					t.Fatal(err)
				}
				if test.kind == "unsafe-journal" {
					if err := os.Chmod(filepath.Join(store.operationsDir, j.OperationID+".json"), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			x.f.x.calls = nil
			_, err := b.planApplianceRetirement(context.Background(), "reset_all", store)
			if !errors.Is(err, errInstanceRecovery) || !strings.HasPrefix(err.Error(), test.category) ||
				strings.Contains(err.Error(), "unknown-secret") || len(startOverMutations(x.f.x.calls)) != 0 {
				t.Fatal(err, x.f.x.calls)
			}
		})
	}
}

func TestFactoryResetRetiresVerifiedInstanceMetadataAfterInterruption(t *testing.T) {
	f := newFactoryResetFixture(t, 1)
	s := factoryFixtureServer(t)
	b, record := f.x.b, f.x.records[0]
	id := record.Runtime.ID
	record.Runtime.Software = "fabric"
	dir, _, _ := b.paths(id)
	if err := b.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
		t.Fatal(err)
	}
	crossplay := filepath.Join(dir, "crossplay-mods.json")
	if err := b.writePrivate(crossplay, []byte(`{"schema":1,"platform":"fabric","artifacts":{}}`), false); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(dir, "network-staging")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	base := b.command
	var blocked, interrupted bool
	blocked, interrupted = true, true
	b.command = func(ctx context.Context, cmd string, args ...string) ([]byte, error) {
		if cmd == "nsenter" && len(args) >= 6 {
			switch args[2] {
			case matrixCrossplayOwnershipHelper:
				if args[3] == "retire-remove" {
					return nil, b.removePrivate(crossplay)
				}
				return nil, nil
			case resetNetworkHelper:
				if blocked {
					return []byte("private-helper-secret"), errors.New("private-helper-secret")
				}
				if args[5] == "apply" && interrupted {
					interrupted = false
					if err := os.Rename(stage, filepath.Join(dir, "network-retiring")); err != nil {
						return nil, err
					}
					return nil, errors.New("interrupted after durable rename")
				}
				if args[5] == "apply" {
					return nil, os.Remove(filepath.Join(dir, "network-retiring"))
				}
				return nil, nil
			}
		}
		return base(ctx, cmd, args...)
	}
	ctx := context.Background()
	if _, _, err := b.factoryResetParticipants(ctx); err == nil || !strings.Contains(err.Error(), resetNetwork) || strings.Contains(err.Error(), "private-helper-secret") {
		t.Fatal(err)
	}
	blocked = false
	entries, _, err := b.factoryResetParticipants(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(crossplay); err != nil {
		t.Fatal("read-only plan changed ownership evidence", err)
	}
	op, _, err := s.operations.beginFactoryReset("sha256:" + strings.Repeat("2", 64))
	if err != nil {
		t.Fatal(err)
	}
	plan := adminFactoryResetPlanResponse{Instances: entries}
	if err := s.retireFactoryResetInstances(ctx, op.OperationID, plan); err == nil || !strings.Contains(err.Error(), resetNetwork) {
		t.Fatal(err)
	}
	evidence, err := loadFactoryResetEvidence(s, op.OperationID)
	if err != nil || evidence.Entries[0].Retirement.Stage != "runtime_retired" {
		t.Fatal(err)
	}
	plan.Instances = evidence.Entries
	if err := s.retireFactoryResetInstances(ctx, op.OperationID, plan); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("verified metadata was not retired", err)
	}
}
