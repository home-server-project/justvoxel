package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const instanceRuntimeListPath = "/v1/minecraft/instances/runtime"

func instanceRuntimeListRequest(s *server, r *http.Request) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	registerInstanceRuntimeRoutes(mux, s)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, r)
	return response
}

func TestInstanceRuntimeListIDsOnlyMatchesFullInventory(t *testing.T) {
	fixture := newInstanceActivationFixture(t)
	store := fixture.backend.identities()
	unconfigured := registerLogicalForTest(t, store, "unconfig", "paper", "Unconfigured")
	oldBackend, oldDiscovery := instanceRuntimes, runAdminDiscoveryHelper
	t.Cleanup(func() { instanceRuntimes, runAdminDiscoveryHelper = oldBackend, oldDiscovery })
	instanceRuntimes = fixture.backend
	discoveryCalls := 0
	runAdminDiscoveryHelper = func(context.Context, string) ([]byte, error) {
		discoveryCalls++
		return []byte(`{"configured":true,"minecraft":{"server_type":"paper"}}`), nil
	}
	s := roleServerForTest(roleViewer)
	light := instanceRuntimeListRequest(s, authorizedRequest(http.MethodGet, instanceRuntimeListPath+"?ids_only=true", ""))
	if discoveryCalls != 0 || len(fixture.calls) != 0 {
		t.Fatalf("ID-only inventory ran discovery or runtime commands: %d, %v", discoveryCalls, fixture.calls)
	}
	full := instanceRuntimeListRequest(s, authorizedRequest(http.MethodGet, instanceRuntimeListPath, ""))
	if discoveryCalls != 1 || len(fixture.calls) == 0 {
		t.Fatalf("default inventory skipped discovery or runtime observation: %d, %v", discoveryCalls, fixture.calls)
	}
	decode := func(response *httptest.ResponseRecorder) []map[string]any {
		t.Helper()
		var out struct {
			Instances []map[string]any `json:"instances"`
		}
		if response.Code != http.StatusOK {
			t.Fatalf("status %d: %s", response.Code, response.Body)
		}
		if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Instances
	}
	ids, states := decode(light), decode(full)
	want := []string{fixture.configs[0].ID, fixture.configs[1].ID, unconfigured.ID}
	if len(ids) != len(want) || len(states) != len(want) {
		t.Fatalf("expected only independent IDs %v, got %v and %v", want, ids, states)
	}
	for index, id := range want {
		if len(ids[index]) != 1 || ids[index]["id"] != id || states[index]["id"] != id {
			t.Fatalf("unexpected identities: %v and %v", ids, states)
		}
	}
	if states[0]["state"] != "configured" || states[0]["start_on_boot"] != true ||
		states[1]["state"] != "configured" || states[1]["start_on_boot"] != false ||
		states[2]["state"] != "unavailable" || states[2]["message"] == nil {
		t.Fatalf("unexpected full runtime contract: %v", states)
	}
}

func TestInstanceRuntimeListIDsOnlyEmptyAndRegistryError(t *testing.T) {
	store := testMinecraftInstances(t)
	oldBackend, oldDiscovery := instanceRuntimes, runAdminDiscoveryHelper
	t.Cleanup(func() { instanceRuntimes, runAdminDiscoveryHelper = oldBackend, oldDiscovery })
	instanceRuntimes = &instanceRuntimeBackend{store: store}
	runAdminDiscoveryHelper = func(context.Context, string) ([]byte, error) { return nil, nil }
	s := adminServerForTest()
	request := func(query string) *httptest.ResponseRecorder {
		return instanceRuntimeListRequest(s, authorizedRequest(http.MethodGet, instanceRuntimeListPath+query, ""))
	}
	for _, legacy := range []bool{false, true} {
		if legacy {
			if _, err := store.register("legacy1", true); err != nil {
				t.Fatal(err)
			}
		}
		for _, query := range []string{"", "?ids_only=true"} {
			got := request(query)
			if got.Code != http.StatusOK || got.Body.String() != "{\"instances\":[]}\n" {
				t.Fatalf("empty inventory (%s): %d %s", query, got.Code, got.Body)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(store.directory, "broken.json"), []byte("invalid registry record"), 0600); err != nil {
		t.Fatal(err)
	}
	light, full := request("?ids_only=true"), request("")
	if light.Code != http.StatusConflict || light.Code != full.Code || !slices.Equal(light.Body.Bytes(), full.Body.Bytes()) {
		t.Fatalf("registry errors differ: %d %s and %d %s", light.Code, light.Body, full.Code, full.Body)
	}
}

func TestInstanceRuntimeListRejectsUnauthorizedRequestsInBothModes(t *testing.T) {
	s := roleServerForTest(principalRole("unsupported"))
	for _, query := range []string{"", "?ids_only=true"} {
		path := instanceRuntimeListPath + query
		anonymous := instanceRuntimeListRequest(s, httptest.NewRequest(http.MethodGet, path, nil))
		if anonymous.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous request (%s): %d", query, anonymous.Code)
		}
		forbidden := instanceRuntimeListRequest(s, authorizedRequest(http.MethodGet, path, ""))
		if forbidden.Code != http.StatusForbidden {
			t.Fatalf("forbidden request (%s): %d", query, forbidden.Code)
		}
	}
}
