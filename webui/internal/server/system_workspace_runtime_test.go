package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

type fakeRuntimeWorkspaceAPI struct {
	*fakeDiagnosticLogsAPI
	lists, snapshots int
	id, cursor       string
}

func (f *fakeRuntimeWorkspaceAPI) AdminRuntimeServices(context.Context, string) ([]api.RuntimeService, error) {
	f.lists++
	return []api.RuntimeService{{ID: "jv-a1b2c3", InstanceID: "jv-a1b2c3", Name: "Survival"}}, nil
}

func (f *fakeRuntimeWorkspaceAPI) AdminRuntimeSnapshot(_ context.Context, _, id, cursor string) (api.RuntimeSnapshot, error) {
	f.snapshots++
	f.id, f.cursor = id, cursor
	return api.RuntimeSnapshot{Service: api.RuntimeService{ID: id, State: "restart_loop"}}, nil
}

func TestRuntimeWorkspaceAuthorizationAndImmutableSelection(t *testing.T) {
	const base = "http://example/api/system/workspace/runtime"
	const cursor = "s=a;i=b;b=c;m=d;t=e;x=f"
	client := &fakeRuntimeWorkspaceAPI{fakeDiagnosticLogsAPI: &fakeDiagnosticLogsAPI{fakeAPI: &fakeAPI{}}}
	app, err := New(client, Config{ManagementAPI: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		result := httptest.NewRecorder()
		app.Handler().ServeHTTP(result, authenticatedAdminRequest(http.MethodGet, base+path, ""))
		return result
	}
	for _, role := range []string{"operator", "viewer"} {
		client.role = role
		for _, path := range []string{"", "/jv-a1b2c3"} {
			if result := get(path); result.Code != http.StatusForbidden {
				t.Fatalf("%s: %d", role, result.Code)
			}
		}
	}
	if client.lists != 0 || client.snapshots != 0 {
		t.Fatal("unauthorized session reached the Runtime API")
	}
	client.role = "administrator"
	if result := get(""); result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "Survival") {
		t.Fatalf("administrator inventory: %d %s", result.Code, result.Body)
	}
	if result := get("/jv-second?cursor=" + strings.ReplaceAll(cursor, ";", "%3B")); result.Code != http.StatusOK ||
		client.id != "jv-second" || client.cursor != cursor || result.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("administrator snapshot: %d %s", result.Code, result.Body)
	}
	for _, path := range []string{"/sshd.service", "/jv-a1b2c3?unit=sshd.service", "/jv-a1b2c3?cursor=a&cursor=b"} {
		if result := get(path); result.Code != http.StatusBadRequest {
			t.Fatalf("invalid request %s returned %d", path, result.Code)
		}
	}
	if client.lists != 1 || client.snapshots != 1 {
		t.Fatal("invalid request reached the Runtime API")
	}
}

func TestRuntimeWarningPreservesMinecraftLifecycleControls(t *testing.T) {
	var summary minecraftServerSummary
	summary.setState("restart_pending")
	before := summary
	summary.showRuntimeLoop()
	if !summary.RuntimeLoop || summary.State != "Restart loop" || summary.CardHealth != "warning" ||
		summary.RuntimeState != before.RuntimeState || summary.Running != before.Running ||
		summary.CanStart != before.CanStart || summary.CanStop != before.CanStop || summary.CanRestart != before.CanRestart ||
		summary.CanSwitch != before.CanSwitch || summary.RecoveryStop != before.RecoveryStop {
		t.Fatalf("runtime warning changed lifecycle controls: before %+v after %+v", before, summary)
	}
}
