package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestMinecraftInstanceRuntimesRequestsIDsOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want []string
	}{
		{"ordered identities", http.StatusOK, `{"instances":[{"id":"jv-a1b2c3"},{"id":"jv-unconfig"}]}`, []string{"jv-a1b2c3", "jv-unconfig"}},
		{"empty inventory", http.StatusOK, `{"instances":[]}`, []string{}},
		{"registry error", http.StatusConflict, `{"error":"Instance runtime operation could not be completed."}`, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/v1/minecraft/instances/runtime?ids_only=true" ||
					r.Header.Get("Authorization") != "Bearer session-token" {
					t.Fatalf("unexpected inventory request: %s %s", r.Method, r.URL.RequestURI())
				}
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})}}
			ids, err := client.MinecraftInstanceRuntimes(context.Background(), "session-token")
			if !reflect.DeepEqual(ids, tc.want) {
				t.Fatalf("identities = %v, want %v", ids, tc.want)
			}
			if tc.code == http.StatusOK {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var responseErr *ResponseError
				if !errors.As(err, &responseErr) || responseErr.StatusCode != tc.code {
					t.Fatalf("registry error lost: %v", err)
				}
			}
		})
	}
}

func TestIndependentInstanceCreateClientPreservesPartialIdentity(t *testing.T) {
	for _, partial := range []bool{false, true} {
		client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.URL.Path != "/v1/minecraft/instances" || r.Header.Get("Authorization") != "Bearer session-token" {
				t.Fatalf("wrong instance endpoint/authentication: %s %s", r.Method, r.URL.Path)
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 2 || body["display_name"] == nil || body["runtime"] == nil {
				t.Fatal("creation must not submit client identity or storage")
			}
			var runtime map[string]any
			if err := json.Unmarshal(body["runtime"], &runtime); err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"id", "rcon_password", "data_path", "uid", "gid", "container_name", "quadlet"} {
				if _, found := runtime[private]; found {
					t.Fatalf("private creation field: %s", private)
				}
			}
			if runtime["motd"] != "Welcome players" || string(body["display_name"]) != `"Family Survival"` {
				t.Fatal("name and MOTD merged")
			}
			code, response := 201, `{"ok":true,"id":"jv-created1","state":"stopped"}`
			if partial {
				code, response = 409, `{"error":"Activation needs recovery.","id":"jv-created1","recovery_required":true}`
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
		})}}
		response, err := client.CreateMinecraftInstance(context.Background(), "session-token", CreateMinecraftInstanceRequest{DisplayName: "Family Survival", Runtime: InstanceRuntimeSettings{Software: "paper", MOTD: "Welcome players"}})
		if response.ID != "jv-created1" {
			t.Fatal("identity discarded")
		}
		if partial {
			var typed *ResponseError
			if !errors.As(err, &typed) || typed.StatusCode != 409 || !response.RecoveryRequired {
				t.Fatal("partial creation error discarded")
			}
		} else if err != nil || !response.OK || response.State != "stopped" {
			t.Fatalf("create result: %+v %v", response, err)
		}
	}
}

func TestIndependentInstanceBackupClientUsesSelectedInstance(t *testing.T) {
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "PUT" || r.URL.Path != "/v1/minecraft/instances/jv-created1/backups/settings" || r.Header.Get("Authorization") != "Bearer session-token" {
			t.Fatal("wrong backup target")
		}
		var settings InstanceBackupSettings
		if err := json.NewDecoder(r.Body).Decode(&settings); err != nil {
			t.Fatal(err)
		}
		if !settings.Enabled || settings.Time != "06:30" || settings.Retention != 9 {
			t.Fatal("backup settings mapping")
		}
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{"error":"Daily backups must start at least 30 minutes apart."}`)), Header: make(http.Header)}, nil
	})}}
	err := client.SetMinecraftInstanceBackupSettings(context.Background(), "session-token", "jv-created1", InstanceBackupSettings{Enabled: true, Time: "06:30", Retention: 9})
	if message, ok := ErrorMessage(err); !ok || !strings.Contains(message, "30 minutes") {
		t.Fatal("schedule error lost")
	}
}

func TestIndependentInstanceOverviewClientUsesExistingContracts(t *testing.T) {
	for _, action := range []string{"start", "stop", "restart"} {
		calls := 0
		client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Authorization") != "Bearer session-token" {
				t.Fatal("authentication missing")
			}
			response := `{"id":"jv-family1","state":"recovery_required","start_on_boot":true,"message":"Safe recovery message"}`
			if calls == 1 {
				if r.Method != "GET" || r.URL.Path != "/v1/minecraft/instances/jv-family1/status" {
					t.Fatal("wrong status target")
				}
			} else {
				if r.Method != "POST" || r.URL.Path != "/v1/minecraft/instances/jv-family1/"+action {
					t.Fatal("wrong lifecycle target")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != `{}` {
					t.Fatal("lifecycle added override arguments")
				}
				response = `{"ok":true,"id":"jv-family1"}`
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response)), Header: make(http.Header)}, nil
		})}}
		status, err := client.MinecraftInstanceStatus(context.Background(), "session-token", "jv-family1")
		if err != nil || status.ID != "jv-family1" || status.State != "recovery_required" || !status.StartOnBoot {
			t.Fatalf("status mapping: %+v %v", status, err)
		}
		if err := client.MinecraftInstanceAction(context.Background(), "session-token", "jv-family1", action); err != nil {
			t.Fatal(err)
		}
		if err := client.MinecraftInstanceAction(context.Background(), "session-token", "jv-family1", "delete"); err == nil || calls != 2 {
			t.Fatal("unsupported action reached agent")
		}
	}
}

func TestIndependentInstanceLifecycleClientPreservesRefusal(t *testing.T) {
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{"error":"Player status is unavailable. Server was not interrupted."}`)), Header: make(http.Header)}, nil
	})}}
	err := client.MinecraftInstanceAction(context.Background(), "session-token", "jv-family1", "stop")
	if message, ok := ErrorMessage(err); !ok || !strings.Contains(message, "Player status is unavailable") {
		t.Fatal("refusal discarded")
	}
}

func TestPhase7SelectedWrappersNeverUseLegacyContracts(t *testing.T) {
	requests := []string{}
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if !strings.HasPrefix(r.URL.Path, "/v1/minecraft/instances/jv-family1/") {
			t.Fatal("legacy or foreign target", r.URL.Path)
		}
		body := `{"ok":true}`
		if strings.HasSuffix(r.URL.Path, "/players") {
			body = `{"id":"jv-family1","state":"offline"}`
		}
		if strings.HasSuffix(r.URL.Path, "/delete") {
			body = `{"ok":true,"id":"jv-family1"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}}
	ctx := context.Background()
	if e := client.SetMinecraftInstanceConfiguration(ctx, "session-token", "jv-family1", InstanceRuntimeSettings{JavaMemory: "4G"}); e != nil {
		t.Fatal(e)
	}
	if _, e := client.MinecraftInstancePlayers(ctx, "session-token", "jv-family1"); e != nil {
		t.Fatal(e)
	}
	if e := client.RenameMinecraftInstance(ctx, "session-token", "jv-family1", "Renamed"); e != nil {
		t.Fatal(e)
	}
	if _, e := client.DeleteMinecraftInstance(ctx, "session-token", "jv-family1", "Renamed", false); e != nil {
		t.Fatal(e)
	}
	for _, action := range []string{"inventory", "status", "settings", "now", "configure", "restore/plan", "restore/apply", "restore/status", "restore/recover"} {
		if _, e := client.MinecraftInstanceBackups(ctx, "session-token", "jv-family1", action, struct{}{}); e != nil {
			t.Fatal(action, e)
		}
	}
	for _, want := range []string{"PUT /v1/minecraft/instances/jv-family1/configuration", "GET /v1/minecraft/instances/jv-family1/players", "POST /v1/minecraft/instances/jv-family1/backups", "POST /v1/minecraft/instances/jv-family1/name", "POST /v1/minecraft/instances/jv-family1/delete", "POST /v1/minecraft/instances/jv-family1/backups/restore/apply"} {
		found := false
		for _, request := range requests {
			if request == want {
				found = true
			}
		}
		if !found {
			t.Fatal(want)
		}
	}
}

func TestDeleteMinecraftInstanceConfirmationContract(t *testing.T) {
	const confirmation = `{"ok":false,"id":"jv-family1","action":"delete","confirmation_required":true,"reason":"players_online","online":1,"players":["Alex"]}`
	for _, scenario := range []struct {
		name, body string
		status     int
		confirm    bool
	}{
		{"player confirmation", confirmation, 200, false},
		{"explicit retry", `{"ok":true,"id":"jv-family1"}`, 200, true},
		{"wrong ID", strings.Replace(confirmation, "jv-family1", "jv-kids001", 1), 200, false},
		{"wrong reason", strings.Replace(confirmation, "players_online", "maintenance", 1), 200, false},
		{"contradictory success", strings.Replace(confirmation, "false", "true", 1), 200, false},
		{"refusal", `{"error":"Shutdown could not be confirmed."}`, 409, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.Path != "/v1/minecraft/instances/jv-family1/delete" || r.Header.Get("Authorization") != "Bearer session-token" {
					t.Fatal("wrong deletion endpoint or authentication", r.Method, r.URL.Path)
				}
				var request map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || string(request["confirm_name"]) != `"Family"` {
					t.Fatal("wrong request", request, err)
				}
				if scenario.confirm && string(request["confirm_players"]) != "true" || !scenario.confirm && request["confirm_players"] != nil {
					t.Fatal("player interruption was not explicitly bound to the request", request)
				}
				return &http.Response{StatusCode: scenario.status, Body: io.NopCloser(strings.NewReader(scenario.body)), Header: make(http.Header)}, nil
			})}}
			result, err := client.DeleteMinecraftInstance(context.Background(), "session-token", "jv-family1", "Family", scenario.confirm)
			switch scenario.name {
			case "player confirmation":
				if err != nil || result.OK || !result.ConfirmationRequired || result.Online != 1 || len(result.Players) != 1 || result.Players[0] != "Alex" {
					t.Fatal("structured confirmation lost", result, err)
				}
			case "explicit retry":
				if err != nil || !result.OK || result.ConfirmationRequired {
					t.Fatal("confirmed deletion failed", result, err)
				}
			case "refusal":
				var refusal *ResponseError
				if !errors.As(err, &refusal) || refusal.StatusCode != 409 || result.OK {
					t.Fatal("deletion refusal lost", result, err)
				}
			default:
				if err == nil || result.OK || result.ConfirmationRequired {
					t.Fatal("invalid deletion response accepted", result, err)
				}
			}
		})
	}
}

func TestInstanceConsoleClientBindsIdentityAndRequest(t *testing.T) {
	for _, wrongID := range []bool{false, true} {
		client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != "POST" || r.URL.Path != "/v1/minecraft/instances/jv-family1/console" || r.Header.Get("Authorization") != "Bearer session" {
				t.Fatal("wrong console route/auth", r.Method, r.URL.Path)
			}
			var request InstanceConsoleRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Command != "help plugin:warp" {
				t.Fatal("command contract", request, err)
			}
			id := "jv-family1"
			if wrongID {
				id = "jv-kids001"
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"ok":true,"id":"` + id + `","output":"usage"}`))}, nil
		})}}
		response, err := client.MinecraftInstanceConsole(context.Background(), "session", "jv-family1", InstanceConsoleRequest{Command: "help plugin:warp"})
		if wrongID {
			if err == nil || response.ID != "" {
				t.Fatal("sibling response accepted")
			}
		} else if err != nil || response.Output != "usage" {
			t.Fatal(response, err)
		}
	}
}

func TestPluginRuntimeRecoverySurvivesSelectedLifecycleConflict(t *testing.T) {
	const operationID = "12345678-1234-4123-8123-123456789abc"
	client := &Client{http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/minecraft/instances/jv-family1/start" {
			t.Fatal("lifecycle target changed", r.URL.Path)
		}
		body := `{"id":"jv-family1","recovery_required":true,"recovery_kind":"plugin_install","recovery_operation_id":"` + operationID + `","recovery_action":"start","message":"Minecraft was running before this operation but is currently stopped.","private_path":"/private/transaction.json"}`
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	err := client.MinecraftInstanceAction(context.Background(), "session-token", "jv-family1", "start")
	var refusal *ResponseError
	if !errors.As(err, &refusal) || refusal.PluginRecovery == nil || refusal.PluginRecovery.ID != "jv-family1" ||
		refusal.PluginRecovery.RecoveryOperationID != operationID || refusal.PluginRecovery.RecoveryAction != "start" {
		t.Fatal("lifecycle discarded recovery", err)
	}
	raw, err := json.Marshal(refusal.PluginRecovery)
	if err != nil || strings.Contains(string(raw), "/private/") {
		t.Fatal("private response field retained", err)
	}
}
