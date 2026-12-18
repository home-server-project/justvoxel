package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSetupVersionPreferencePublication(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, preference         string
		mountedOnly, add, spigot bool
	}{
		{"Simple", "recommended", true, false, false},
		{"Advanced", "latest", false, false, false},
		{"Add Server", "pinned", false, true, false},
		{"Existing client", "", false, false, false},
		{"Spigot Recommended", "recommended", false, false, true},
		{"Spigot Latest", "latest", false, false, true},
		{"Spigot Specific", "pinned", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, fixture := newProvisionalSetupFixture(t, tc.add)
			if tc.mountedOnly {
				bin := t.TempDir()
				nsenter := `#!/bin/sh
[ "$4" = placement-candidate ] && [ "$5" = /var/lib ] || exit 1
printf '%s\n' '{"available":8589934592,"size":17179869184,"identity":"fixture"}'
`
				if err := os.WriteFile(filepath.Join(bin, "nsenter"), []byte(nsenter), 0700); err != nil {
					t.Fatal(err)
				}
				t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			}
			runtime := fixture.Minecraft
			if tc.spigot {
				runtime.ServerType, runtime.ImageTag = "spigot", "java21-jdk"
			}
			var request adminSetupPlanRequest
			if err := json.Unmarshal([]byte(validAdminSetupPlanRequest), &request); err != nil {
				t.Fatal(err)
			}
			request.AddServer, request.MountedOnly = tc.add, tc.mountedOnly
			request.Server.DisplayName, request.Server.BedrockEnabled = fixture.Server.DisplayName, false
			request.Minecraft = adminSetupPlanMinecraftRequest{
				ServerType: runtime.ServerType, GameMode: runtime.GameMode, JavaMemory: runtime.JavaMemory,
				ContainerMemory: runtime.ContainerMemory, JavaPort: runtime.JavaPort, BedrockPort: runtime.BedrockPort,
				ImageTag: runtime.ImageTag, VersionPolicy: runtime.VersionPolicy, Version: runtime.Version,
				PreferredVersionPolicy: tc.preference,
			}
			request.Storage.Path, request.Backups.Path = fixture.Storage.Path, fixture.Backups.Path
			oldHelper := runAdminSetupPlanHelper
			t.Cleanup(func() { runAdminSetupPlanHelper = oldHelper })
			runAdminSetupPlanHelper = func(_ context.Context, payload []byte) ([]byte, error) {
				var helper adminSetupPlanRequest
				if err := json.Unmarshal(payload, &helper); err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(payload, []byte("preferred_version_policy")) ||
					helper.Minecraft.VersionPolicy != "pinned" || helper.Minecraft.Version != runtime.Version {
					t.Fatalf("unexpected runtime planner request: %s", payload)
				}
				var response adminSetupPlanResponse
				if err := json.Unmarshal([]byte(validAdminSetupPlanResponse), &response); err != nil {
					t.Fatal(err)
				}
				response.Normalized.Server.BedrockEnabled = false
				response.Normalized.Minecraft = adminSetupPlanMinecraft{
					ServerType: runtime.ServerType, GameMode: runtime.GameMode, JavaMemory: runtime.JavaMemory,
					ContainerMemory: runtime.ContainerMemory, JavaPort: runtime.JavaPort, BedrockPort: runtime.BedrockPort,
					ImageTag: runtime.ImageTag, RequestedVersionPolicy: "pinned", VersionPolicy: "pinned",
					Version: runtime.Version, MinecraftUID: runtime.MinecraftUID, MinecraftGID: runtime.MinecraftGID,
				}
				response.Normalized.Storage.Path, response.Normalized.Backups.Path = helper.Storage.Path, helper.Backups.Path
				response.Normalized.Backups.Automatic = false
				return json.Marshal(response)
			}
			plan, err := authoritativeAdminSetupPlan(ctx, request)
			if err != nil || !plan.OK || plan.Normalized.Minecraft.PreferredVersionPolicy != tc.preference {
				t.Fatal("authoritative planning lost the preference", plan, err)
			}
			other := request
			other.Minecraft.PreferredVersionPolicy = "pinned"
			if tc.preference == "pinned" {
				other.Minecraft.PreferredVersionPolicy = "recommended"
			}
			review, err := authoritativeAdminSetupPlan(ctx, other)
			if err != nil || review.PlanFingerprint == plan.PlanFingerprint {
				t.Fatal("changing only the preference did not invalidate review", err)
			}
			invalid := request
			invalid.Minecraft.PreferredVersionPolicy = "moving"
			if _, err := authoritativeAdminSetupPlan(ctx, invalid); err == nil || err.status != http.StatusBadRequest {
				t.Fatal("invalid preference accepted", err)
			}
			journal := operationJournal{OperationType: operationTypeSetup, OperationID: fixture.OperationID, PlanFingerprint: plan.PlanFingerprint}
			transaction, txErr := setupRuntimeRequestForOperation(journal, plan.Normalized)
			if txErr != nil {
				t.Fatal(txErr)
			}
			evidence := setupActions(t, transaction, "validate", "apply", "verify", "commit")
			record, readErr := f.backend.readRecord(evidence.Record.Runtime.ID)
			if readErr != nil || record.PreferredVersionPolicy != tc.preference || record.Runtime.VersionPolicy != "pinned" ||
				record.Runtime.Version != runtime.Version || record.Runtime.Software != runtime.ServerType ||
				record.Runtime.ImageTag != runtime.ImageTag || f.backend.verifyLive(record) != nil {
				t.Fatal("publication lost the preference or exact runtime", readErr)
			}
		})
	}
}

func TestSpigotVersionPreferenceTransitionsPreserveExactRuntime(t *testing.T) {
	ctx := context.Background()
	f := newInstanceActivationFixtureFor(t, "spigot", "26.3")
	id := f.configs[0].ID
	dir, env, quadlet := f.backend.paths(id)
	record, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	record.Runtime.VersionPolicy, record.Runtime.ImageTag = "pinned", "java25-jdk"
	record.Runtime.ImageDigest = testSetupFingerprint
	if err := f.backend.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
		t.Fatal(err)
	}
	f.activateBoth()
	initial, err := f.backend.readRecord(id)
	if err != nil {
		t.Fatal(err)
	}
	committedEnv, committedQuadlet := publicationFixtureBytes(t, f.backend, env), publicationFixtureBytes(t, f.backend, quadlet)
	// Walk every ordered transition, starting with missing saved metadata.
	directed := []string{"recommended", "latest", "pinned", "latest", "recommended", "pinned", "recommended"}
	for _, choice := range directed {
		before, err := f.backend.readRecord(id)
		if err != nil || before.PreferredVersionPolicy == choice {
			t.Fatal("expected a different saved preference", before.PreferredVersionPolicy, err)
		}
		if err := f.backend.publishVersionPreference(before, choice, initial.Runtime.Version, "pinned", initial.Runtime.ImageTag); err != nil {
			t.Fatal(err)
		}
		after, err := f.backend.readRecord(id)
		expected := initial
		expected.PreferredVersionPolicy = choice
		if err != nil || !reflect.DeepEqual(after, expected) ||
			!bytes.Equal(publicationFixtureBytes(t, f.backend, env), committedEnv) ||
			!bytes.Equal(publicationFixtureBytes(t, f.backend, quadlet), committedQuadlet) {
			t.Fatal("saved preference changed the published runtime", err)
		}
	}
	if os.Geteuid() == 0 {
		old := instanceRuntimes
		instanceRuntimes = f.backend
		t.Cleanup(func() { instanceRuntimes = old })
		blocked := []string{"instance-version-publish", id, "spigot", initial.Runtime.ImageTag, "26.4", "pinned", initial.Runtime.ImageDigest}
		if err := instanceVersionCommand(ctx, blocked); err == nil || !strings.Contains(err.Error(), "require separate compatibility support") {
			t.Fatal("Spigot accepted unsupported game-version publication", err)
		}
	}
}

func TestVersionPreferencePreservesCommittedRuntime(t *testing.T) {
	ctx := context.Background()
	f, initial := newContainerPublicationFixture(t, "paper", "1.21.4", "")
	id := initial.Runtime.ID
	if initial.PreferredVersionPolicy != "" {
		t.Fatal("legacy fixture has a saved preference")
	}
	_, env, quadlet := f.backend.paths(id)
	committedEnv, committedQuadlet := publicationFixtureBytes(t, f.backend, env), publicationFixtureBytes(t, f.backend, quadlet)
	publish := func(preference, version string) error {
		return instanceVersionCommand(ctx, []string{"instance-version-preference-publish", id, preference, version, "pinned", initial.Runtime.ImageTag})
	}
	for _, preference := range []string{"recommended", "latest", "pinned"} {
		if err := publish(preference, initial.Runtime.Version); err != nil {
			t.Fatal(err)
		}
		if err := publish("latest", "1.21.5"); err == nil {
			t.Fatal("changed runtime accepted as reviewed")
		}
		record, err := f.backend.readRecord(id)
		expected := initial
		expected.PreferredVersionPolicy = preference
		if err != nil || !reflect.DeepEqual(record, expected) ||
			!bytes.Equal(publicationFixtureBytes(t, f.backend, env), committedEnv) ||
			!bytes.Equal(publicationFixtureBytes(t, f.backend, quadlet), committedQuadlet) {
			t.Fatal("preference publication changed committed runtime or rejected apply disturbed preference", err)
		}
	}
	s := surfaceTestServer(t, roleAdministrator)
	response := httptest.NewRecorder()
	s.instanceRuntimeConfiguration(response, surfaceRequest(http.MethodGet, "/v1/minecraft/instances/"+id+"/configuration", ""))
	if response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"preferred_version_policy":"pinned"`)) {
		t.Fatal("public settings lost the preference", response.Body.String())
	}
	oldStatus := runAdminVersionStatus
	t.Cleanup(func() { runAdminVersionStatus = oldStatus })
	runAdminVersionStatus = func(ctx context.Context, policy, version, _, _ string) ([]byte, error) {
		if ctx.Value(instanceVersionKey{}) != id || policy != "latest" || version != "" {
			t.Fatal("review did not use the selected instance and policy")
		}
		return []byte(`{"policy":"latest","selected_candidate":"1.21.5"}`), nil
	}
	response = httptest.NewRecorder()
	s.adminVersionStatus(response, surfaceRequest(http.MethodGet, "/v1/minecraft/instances/"+id+"/version/status?policy=latest", ""))
	var status adminVersionStatus
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &status) != nil ||
		status.InstanceID != id || status.PreferredVersionPolicy != "pinned" || status.Policy != "latest" {
		t.Fatal("review lost the distinction between the saved and proposed policy", response.Body.String())
	}
	record, err := f.backend.readRecord(id)
	if err != nil || record.PreferredVersionPolicy != "pinned" || record.Runtime.Version != initial.Runtime.Version {
		t.Fatal("review changed the committed configuration", err)
	}
}

func TestModLoaderVersionPreferenceAndCrossSoftwareGate(t *testing.T) {
	for _, software := range []string{"fabric", "neoforge", "forge", "quilt"} {
		t.Run(software, func(t *testing.T) {
			if !canApplyVersionPreference(software) {
				t.Fatalf("mod loader %s should allow version preference updates", software)
			}
			f := newInstanceActivationFixtureFor(t, software, "26.2")
			id := f.configs[0].ID
			dir, _, _ := f.backend.paths(id)
			record, err := f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			record.Runtime.VersionPolicy = "pinned"
			record.Runtime.ImageTag = "java25"
			record.Runtime.LoaderVersion = "0.16.10"
			record.Runtime.ImageDigest = testSetupFingerprint
			record.Runtime.BedrockEnabled = false
			record.Runtime.BedrockPort = 0
			if err := f.backend.writeJSON(filepath.Join(dir, "config.json"), record, true); err != nil {
				t.Fatal(err)
			}
			f.activateBoth()
			before, err := f.backend.readRecord(id)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.backend.publishVersionPreference(before, "recommended", before.Runtime.Version, "pinned", before.Runtime.ImageTag); err != nil {
				t.Fatal(err)
			}
			after, err := f.backend.readRecord(id)
			if err != nil || after.PreferredVersionPolicy != "recommended" || after.Runtime.VersionPolicy != "pinned" {
				t.Fatalf("unexpected preference state: %#v %v", after, err)
			}
			if os.Geteuid() == 0 {
				old := instanceRuntimes
				instanceRuntimes = f.backend
				t.Cleanup(func() { instanceRuntimes = old })
				other := "paper"
				blocked := []string{"instance-version-publish", id, other, "stable", "26.2", "pinned", before.Runtime.ImageDigest}
				if err := instanceVersionCommand(context.Background(), blocked); err == nil {
					t.Fatal("mod loader accepted cross-software version publication")
				}
			}
		})
	}
}
