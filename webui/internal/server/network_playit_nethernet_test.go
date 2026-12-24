package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

type fakePlayitNetherNetAPI struct {
	*fakeNetworkConfigurationAPI
	action string
	port   int
	token  string
	err    error
}

func (f *fakePlayitNetherNetAPI) PlayitNetherNet(_ context.Context, _ string, action string, port int, token string) (api.PlayitNetherNetResult, error) {
	f.calls++
	f.action, f.port, f.token = action, port, token
	if f.err != nil {
		return api.PlayitNetherNetResult{}, f.err
	}
	ports := []int{port}
	if action == "clear" {
		ports = nil
	}
	return api.PlayitNetherNetResult{OK: true, NetherNetPorts: ports, Restarted: []string{"justvoxel-velocity.service"}}, nil
}

func newPlayitNetherNetTestApp(t *testing.T, role string) (*App, *fakePlayitNetherNetAPI) {
	t.Helper()
	base := &fakeNetworkConfigurationAPI{fakeNetworkAPI: &fakeNetworkAPI{fakeAPI: &fakeAPI{}, role: role}}
	client := &fakePlayitNetherNetAPI{fakeNetworkConfigurationAPI: base}
	app, err := New(client, Config{ManagementAPI: "v1", ExternalScheme: "http"})
	if err != nil {
		t.Fatal(err)
	}
	return app, client
}

func TestNetworkPlayitNetherNetRoute(t *testing.T) {
	makeReq := func(form url.Values, csrf bool) *http.Request {
		if csrf {
			form.Set("csrf", "token")
		}
		req := httptest.NewRequest(http.MethodPost, "/api/network/remote-access/playit/nethernet", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "session-token"})
		req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "token"})
		return req
	}

	app, _ := newPlayitNetherNetTestApp(t, "administrator")
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, makeReq(url.Values{"action": {"save"}, "port": {"19132"}, "token": {"pnx1.5327035.secret"}}, false))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d, want 403", rr.Code)
	}

	app, _ = newPlayitNetherNetTestApp(t, "operator")
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, makeReq(url.Values{"action": {"save"}, "port": {"19132"}, "token": {"pnx1.5327035.secret"}}, true))
	if rr.Code != http.StatusForbidden {
		t.Fatalf("operator status = %d, want 403", rr.Code)
	}

	for _, form := range []url.Values{
		{"action": {"save"}, "port": {"80"}, "token": {"pnx1.5327035.secret"}},
		{"action": {"save"}, "port": {"19132"}, "token": {"short"}},
		{"action": {"save"}, "port": {"19132"}, "token": {"bad'quote12"}},
		{"action": {"clear"}, "port": {"19132"}, "token": {"pnx1.5327035.unexpected"}},
		{"action": {"save"}, "port": {"19132"}, "token": {"pnx1.5327035.secret"}, "extra": {"nope"}},
	} {
		app, _ = newPlayitNetherNetTestApp(t, "administrator")
		rr = httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, makeReq(form, true))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("form %v status = %d, want 400", form, rr.Code)
		}
		if strings.Contains(rr.Body.String(), "secret") || strings.Contains(rr.Body.String(), "unexpected") || strings.Contains(rr.Body.String(), "quote") {
			t.Fatalf("token leaked in error response: %s", rr.Body.String())
		}
	}

	app, client := newPlayitNetherNetTestApp(t, "administrator")
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, makeReq(url.Values{"action": {"save"}, "port": {"19132"}, "token": {"pnx1.5327035.secret"}}, true))
	if rr.Code != http.StatusOK || client.action != "save" || client.port != 19132 || client.token != "pnx1.5327035.secret" {
		t.Fatalf("save failed: code=%d body=%s action=%s port=%d", rr.Code, rr.Body.String(), client.action, client.port)
	}
	if strings.Contains(rr.Body.String(), "pnx1.5327035.secret") {
		t.Fatalf("token leaked in save response: %s", rr.Body.String())
	}

	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, makeReq(url.Values{"action": {"clear"}, "port": {"19132"}}, true))
	if rr.Code != http.StatusOK || client.action != "clear" || client.port != 19132 || client.token != "" {
		t.Fatalf("clear failed: code=%d body=%s", rr.Code, rr.Body.String())
	}

	// Verify rendered Playit card shows Bedrock NXS status and button without altering network-playit-actions.
	source, err := englishPresentationAsset("static/network-workspace.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(source)
	controlsStart := strings.Index(script, "  const providerTransitional =")
	controlsEnd := strings.Index(script, "  const development =")
	renderStart := strings.Index(script, "  const renderRemoteAccess =")
	renderEnd := strings.Index(script, "  const routerLabel =")
	if controlsStart < 0 || controlsEnd <= controlsStart || renderStart < 0 || renderEnd <= renderStart {
		t.Fatal("network-workspace.js renderer anchors missing")
	}
	program := `
const assert = require("node:assert/strict");
class Element {
  constructor(tag) { this.tag = tag; this.children = []; this.dataset = {}; this.disabled = false; this.textContent = ""; this.className = ""; }
  append(...nodes) { this.children.push(...nodes); }
  appendChild(node) { this.append(node); return node; }
  prepend(node) { this.children.unshift(node); }
  setAttribute(name, value) { this[name] = value; }
}
const document = { querySelector: () => null, createElement: (tag) => new Element(tag) };
const row = (name, value) => { const e = new Element("row"); e.textContent = name + ": " + value; return e; };
const sectionHeading = () => new Element("heading");
const actionButton = (text, key, value, kind = "secondary") => { const e = new Element("button"); e.textContent = text; e.dataset[key] = value; e.className = kind + " nav-admin-only network-action-button"; return e; };
const label = (value) => String(value || "unknown");
let remoteBusy = false, remoteError = "", remoteTabRefresh = null, remoteProviders = [], playitSetup = { state: "idle" };
const providerProgress = new Map();
const providerIcons = new Map();
let playitPopup = null, playitClaimOpened = false, netbirdLoginURL = "", tailscaleLoginURL = "";
const validTailscaleLoginURL = () => false, validNetbirdLoginURL = () => false;
` + script[controlsStart:controlsEnd] + script[renderStart:renderEnd] + `
const flatten = (node) => [node, ...node.children.flatMap(flatten)];
remoteProviders = [{ id: "playit", display_name: "Playit.gg", installed: true, service_active: true, service_enabled: true, service_state: "active", configured: true, summary: "2 tunnels", nethernet_ports: [19132] }];
const nodes = flatten(renderRemoteAccess());
assert(nodes.some(n => n.textContent === "Bedrock NXS: Configured (19132)"));
const nxsBtn = nodes.find(n => n.dataset && n.dataset.action === "nethernet");
assert(nxsBtn && nxsBtn.textContent === "Bedrock NXS Token" && !nxsBtn.disabled);
const playitGroup = nodes.find(n => n.className === "network-playit-actions");
assert.deepEqual(playitGroup.children.map(n => n.textContent), ["Account", "Activate"]);
`
	cmd := nodeTestCommand()
	cmd.Stdin = strings.NewReader(program)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Playit NXS UI check failed: %v\n%s", err, output)
	}
}
