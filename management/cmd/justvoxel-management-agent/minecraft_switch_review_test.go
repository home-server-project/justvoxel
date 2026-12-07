package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchExactPufferfishReviewAndChangedPublisherEvidence(t *testing.T) {
	f := switchPlannerFixture(t, "leaf")
	ctx := context.Background()
	const id = "jv-a1b2c3"
	record, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	switchWorldFixture(t, record.Storage.DataPath, record.Runtime.Version, "Family")
	preview, status := runSetupVersionPreview, runAdminVersionStatus
	t.Cleanup(func() { runSetupVersionPreview, runAdminVersionStatus = preview, status })
	runSetupVersionPreview = func(context.Context, string, string, string, string) ([]byte, error) {
		t.Fatal("Switch used the Setup preview before verifying the exact target")
		return nil, nil
	}
	build, failure := 39, ""
	runAdminVersionStatus = func(ctx context.Context, policy, version, target, image string) ([]byte, error) {
		if target == "" {
			return status(ctx, policy, version, target, image)
		}
		if exact, _ := ctx.Value(switchRuntimeKey{}).(bool); !exact || image != "" {
			t.Fatal("Switch relied on the ordinary Version status or an inherited image tag")
		}
		if failure != "" {
			return json.Marshal(adminVersionStatus{SwitchVerification: failure})
		}
		resolved := switchMatrixSelection(target, version, false)
		resolved.PufferfishBuild, resolved.ImageTag = build, "java21"
		return json.Marshal(struct {
			adminVersionStatus
			Digest string `json:"managed_image_digest"`
		}{resolved, testMinecraftResetFingerprint})
	}
	plan, err := planMinecraftSwitch(ctx, id, "pufferfish")
	if err != nil || !plan.Clone {
		t.Fatalf("exact historical Pufferfish review failed: %+v %v", plan, err)
	}
	request := minecraftSwitchRequest{Target: plan.Target, Action: "clone", Confirm: true, Fingerprint: plan.Fingerprint}
	j := operationJournal{InstanceID: id, PlanFingerprint: switchActionFingerprint(request)}
	for i := 0; i < 4; i++ {
		if err := revalidateSwitchReview(ctx, j, request, plan, record); err != nil {
			t.Fatal(err)
		}
	}
	build++
	if err := revalidateSwitchReview(ctx, j, request, plan, record); switchRuntimeDiagnostic(err) != "review_publisher_evidence_changed" || errors.Is(err, errInstanceBusy) {
		t.Fatalf("changed publisher build was not reported: %v", err)
	}
	failure = "target_publisher_transient"
	if err := revalidateSwitchReview(ctx, j, request, plan, record); switchRuntimeDiagnostic(err) != failure {
		t.Fatalf("transient failure was not distinguished from a changed review: %v", err)
	}
	record.Runtime.MaxPlayers++
	if err := revalidateSwitchReview(ctx, j, request, plan, record); switchRuntimeDiagnostic(err) != "review_source_configuration_changed" {
		t.Fatalf("local configuration change was not refused: %v", err)
	}
}

func TestSwitchSoftwareProofBindsReviewedRuntime(t *testing.T) {
	source := minecraftInstanceRuntimeConfig{ID: "jv-a1b2c3", Software: "fabric", Version: "1.21.11", LoaderVersion: "0.18.4", ImageTag: "java21", PaperChannel: "default", VersionPolicy: "pinned"}
	ctx := context.WithValue(context.Background(), switchSourceSoftwareProofKey{}, switchSourceSoftwareProof{config: source, installed: source.Version})
	copy := source
	copy.PreserveContent = true
	if !switchSourceSoftwareMatches(ctx, copy, source.Version) || switchSourceSoftwareMatches(ctx, copy, "1.21.10") {
		t.Fatal("source proof was lost or accepted a different installed version")
	}
	copy.LoaderVersion = "0.18.5"
	if switchSourceSoftwareMatches(ctx, copy, source.Version) {
		t.Fatal("source proof authorized a different loader")
	}
	target := minecraftInstanceRuntimeConfig{ID: "jv-d4e5f6", Software: "neoforge", Version: source.Version, VersionPolicy: "pinned", LoaderVersion: "21.11.9", ImageTag: "java21", ImageDigest: testMinecraftResetFingerprint}
	calls := 0
	b := &instanceRuntimeBackend{command: func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return nil, errors.New("publisher offline")
	}}
	ctx = switchTargetSoftwareContext(ctx, target)
	if err := b.validateSoftware(ctx, target); err != nil || calls != 0 {
		t.Fatalf("exact reviewed target was looked up again: %v (calls %d)", err, calls)
	}
	target.ImageDigest = ""
	if err := b.validateSoftware(ctx, target); err == nil || calls != 1 {
		t.Fatalf("modified target reused the proof: %v (calls %d)", err, calls)
	}
}

func TestSwitchModernWorldRefusalDiagnostic(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		data := t.TempDir()
		const level = "Private World"
		switchWorldFixture(t, data, "26.3", level)
		path := filepath.Join(data, level, "dimensions", "minecraft", "overworld", "data", "minecraft", "world_gen_settings.dat")
		want := "world_layout_missing_world_gen_settings"
		if conflict {
			path = filepath.Join(data, level, "data", "minecraft", "world_gen_settings.dat")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("existing destination"), 0600); err != nil {
				t.Fatal(err)
			}
			want = "world_layout_destination_conflict_world_gen_settings"
		} else if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := inspectSwitchWorld(data, "26.3"); switchRuntimeDiagnostic(err) != want {
			t.Fatalf("unexpected inspection result: %v", err)
		}
	}
}

func TestSwitchWorkerAcceptsTraderMetadataInitializedAfterReview(t *testing.T) {
	const id, version = "jv-a1b2c3", "26.3"
	f := switchSourceFixture(t, "paper", version)
	source, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	switchWorldFixture(t, source.Storage.DataPath, version, "Family")
	trader := filepath.Join(source.Storage.DataPath, "Family", "dimensions", "minecraft", "overworld", "data", "minecraft", "wandering_trader.dat")
	if err := os.Remove(trader); err != nil {
		t.Fatal(err)
	}
	status := runAdminVersionStatus
	t.Cleanup(func() { runAdminVersionStatus = status })
	runAdminVersionStatus = func(_ context.Context, _, _, target, _ string) ([]byte, error) {
		if target == "" {
			return json.Marshal(adminVersionStatus{Installed: version})
		}
		resolved := switchMatrixSelection(target, version, false)
		resolved.ImageTag = "java25"
		return json.Marshal(struct {
			adminVersionStatus
			Digest string `json:"managed_image_digest"`
		}{resolved, testMinecraftResetFingerprint})
	}
	ctx := context.Background()
	plan, err := planMinecraftSwitch(ctx, id, "vanilla")
	if err != nil || !plan.Convert || !plan.Clone {
		t.Fatalf("missing trader data blocked Switch: %v, %v", plan.Diagnostic, err)
	}
	request := minecraftSwitchRequest{Target: plan.Target, Action: "convert", Confirm: true, Fingerprint: plan.Fingerprint}
	j := operationJournal{InstanceID: id, PlanFingerprint: switchActionFingerprint(request)}
	if err := os.WriteFile(trader, []byte("newly saved metadata"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := revalidateSwitchReview(ctx, j, request, plan, source); err != nil {
		t.Fatalf("late optional data invalidated the worker review: %v", err)
	}
	if err := os.Remove(filepath.Join(filepath.Dir(trader), "world_gen_settings.dat")); err != nil {
		t.Fatal(err)
	}
	if err := revalidateSwitchReview(ctx, j, request, plan, source); switchRuntimeDiagnostic(err) != "world_layout_missing_world_gen_settings" {
		t.Fatalf("missing mandatory metadata did not block the worker: %v", err)
	}
}

func TestSwitchSourceCopyUsesCommittedExactIdentity(t *testing.T) {
	f := switchSourceFixture(t, "fabric", "1.21.11")
	const id = "jv-a1b2c3"
	before, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	command := f.backend.command
	f.backend.command = func(ctx context.Context, executable string, args ...string) ([]byte, error) {
		if executable == instanceRuntimeHelper && len(args) > 0 {
			switch args[0] {
			case "version", "channel", "crossplay":
				t.Fatalf("source-copy publication looked up the installed runtime again: %s", args[0])
			}
		}
		return command(ctx, executable, args...)
	}
	want := before.Runtime
	ctx := context.WithValue(context.Background(), switchSourceSoftwareProofKey{}, switchSourceSoftwareProof{config: want, installed: want.Version})
	if err := f.backend.prepareSwitchSourceCopy(ctx, id, want.Version); err != nil {
		t.Fatal(err)
	}
	want.PreserveContent = true
	after, err := f.backend.readRecord(id)
	if err != nil || after.Runtime != want {
		t.Fatalf("source-copy publication changed the reviewed identity: %v", err)
	}
}
