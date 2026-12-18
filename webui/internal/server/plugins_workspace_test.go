package server

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

func TestPluginsWorkspaceProviderLogoAssets(t *testing.T) {
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	vector := regexp.MustCompile(`<path\b[^>]*\bd\s*=\s*["']\s*[^"'\s][^"']*["']`)
	placeholder := regexp.MustCompile(`(?i)<(?:text|rect)\b|>\s*(?:M|H|CF)\s*<`)
	for _, provider := range []string{"modrinth", "hangar", "curseforge"} {
		path := "static/providers/" + provider + ".svg"
		logo, err := englishPresentationAsset(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if len(bytes.TrimSpace(logo)) == 0 || !vector.Match(logo) {
			t.Errorf("%s must contain non-empty vector artwork", path)
		}
		if placeholder.Match(logo) {
			t.Errorf("%s contains placeholder rectangle or text artwork", path)
		}
		if !strings.Contains(string(header), `src="/`+path+`"`) {
			t.Errorf("header must reference /%s", path)
		}
	}
	if regexp.MustCompile(`(?i)<img\b[^>]*\bsrc\s*=\s*["']https?://`).Match(header) {
		t.Error("header must load provider logos from local static assets")
	}
}

type fakePluginsWorkspaceAPI struct {
	fakeDiscoveryAPI
	selectedIDs    []string
	selectedSeen   string
	inventoryCalls int
	catalogCalls   int
	updates        bool
	query          url.Values
	iconCalls      int
	iconURL        string
	iconProjectID  string
	iconSource     string
	iconError      error
	iconResult     *api.PluginIcon
}

func (f *fakePluginsWorkspaceAPI) AdminPluginInventory(ctx context.Context, session string, updates bool) (api.PluginInventory, error) {
	if session != "session-token" {
		return api.PluginInventory{}, api.ErrUnauthorized
	}
	f.selectedSeen = api.MinecraftMaintenanceInstance(ctx)
	f.inventoryCalls++
	f.updates = updates
	return api.PluginInventory{Server: api.PluginServerContext{ServerSoftware: "Paper", Supported: true, MinecraftVersion: "1.21.8"}, Plugins: []api.InstalledPlugin{{Filename: "manual.jar", Management: "manual", UpdateStatus: "Update status unknown"}, {Filename: "verified.jar", Management: "plugins", ProjectID: "project123", VersionID: "release123", UpdateStatus: "Managed by Plugins; update and removal are not available yet"}, {Filename: "floodgate-spigot.jar", Management: "justvoxel", IconProjectID: "bWrNNfkb"}}}, nil
}
func (f *fakePluginsWorkspaceAPI) AdminPluginDiscover(_ context.Context, session string, query url.Values) (api.PluginCatalog, error) {
	if session != "session-token" {
		return api.PluginCatalog{}, api.ErrUnauthorized
	}
	f.catalogCalls++
	f.query = query
	return api.PluginCatalog{Modrinth: true, Projects: []api.PluginCatalogProject{}}, nil
}
func TestPluginsWorkspaceRoutesEnforceAdministrator(t *testing.T) {
	for _, role := range []string{"viewer", "operator", "administrator"} {
		client := &fakePluginsWorkspaceAPI{}
		client.role = role
		app, err := New(client, Config{})
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"installed", "updates", "discover"} {
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/"+path, ""))
			want := http.StatusForbidden
			if role == "administrator" {
				want = http.StatusOK
			}
			if rr.Code != want {
				t.Fatalf("%s %s: %d %s", role, path, rr.Code, rr.Body.String())
			}
		}
		if role != "administrator" && (client.inventoryCalls != 0 || client.catalogCalls != 0) {
			t.Fatal("unauthorized plugin access")
		}
		if role == "administrator" && (client.inventoryCalls != 2 || client.catalogCalls != 1 || !client.updates) {
			t.Fatal("plugin read routes not forwarded")
		}
	}
}
func TestPluginsWorkspaceForwardsCatalogFiltersAndRejectsMutation(t *testing.T) {
	client := &fakePluginsWorkspaceAPI{}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/discover?q=example&compatible_only=false&release_only=true&modrinth_offset=8", ""))
	if rr.Code != http.StatusOK || client.query.Get("q") != "example" || client.query.Get("compatible_only") != "false" || client.query.Get("modrinth_offset") != "8" {
		t.Fatalf("query not forwarded: %d %#v", rr.Code, client.query)
	}
	for _, path := range []string{"discover", "installed", "updates"} {
		rr = httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/"+path, "csrf=csrf-token"))
		if rr.Code != http.StatusMethodNotAllowed {
			t.Fatalf("mutation allowed: %s %d", path, rr.Code)
		}
	}
	if client.inventoryCalls != 0 || client.catalogCalls != 1 {
		t.Fatal("mutation reached Management API")
	}
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example/api/plugins/workspace/installed", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth: %d", rr.Code)
	}
}
func TestPluginsWorkspaceUsesExistingWindowAndSafeRendering(t *testing.T) {
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	script, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	markup, behavior := string(header), string(script)
	for _, want := range []string{`class="control-tile nav-admin-only" type="button" data-plugins-open`, `data-workspace-window="plugins"`, `data-plugins-tab="discover"`, `data-plugins-tab="installed"`, `role="switch" name="compatible_only" type="checkbox" checked`, `role="switch" name="release_only" type="checkbox" checked`} {
		if !strings.Contains(markup, want) {
			t.Fatalf("plugin contract missing %s", want)
		}
	}
	start := strings.Index(behavior, "// Plugin workspace.")
	end := strings.Index(behavior, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("workspace implementation missing")
	}
	pluginScript := behavior[start:end]
	for _, obsolete := range []string{"plugins-server-context", "data-plugins-context"} {
		if strings.Contains(markup, obsolete) || strings.Contains(pluginScript, obsolete) {
			t.Fatalf("obsolete Plugins context lane remains: %s", obsolete)
		}
	}
	if strings.Contains(pluginScript, "context.textContent") {
		t.Fatal("Plugins still writes the legacy context row")
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(css), ".plugins-server-context") {
		t.Fatal("obsolete Plugins context styling remains")
	}
	for _, want := range []string{`const server = payload.server;`, `acceptDiscoverContext(server)`, `control.disabled = !server.supported`, `if (!server.supported)`, `renderProject(item, server)`, `const platform = server.server_software || server.server_type;`, `server.minecraft_version`, `project.compatible && server.supported`, `data-server-selector-slot data-server-workspace="plugins"`} {
		if !strings.Contains(pluginScript, want) && !strings.Contains(markup, want) {
			t.Fatalf("authoritative Plugins server context missing: %s", want)
		}
	}
	for _, want := range []string{"setupWorkspaceWindow(pluginsDialog", `document.body.classList.contains("role-administrator")`, `node.textContent = value`, `/api/plugins/workspace/`, "Unmanaged", "JustVoxel managed"} {
		if !strings.Contains(pluginScript, want) {
			t.Fatalf("behavior missing %s", want)
		}
	}
	for _, unsafe := range []string{"api.modrinth.com", "innerHTML", "outerHTML", "insertAdjacentHTML", "cdn.modrinth.com", "showModal("} {
		if strings.Contains(pluginScript, unsafe) {
			t.Fatalf("unsafe plugin browser behavior %s", unsafe)
		}
	}
}

// These source assertions protect structure; they do not establish visual acceptance.
func TestPluginsWorkspaceCompactInfoPresentation(t *testing.T) {
	script, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	behavior := string(script)
	start := strings.Index(behavior, "  const identityTile =")
	project := strings.Index(behavior, "  const renderProject =")
	installed := strings.Index(behavior, "  const renderInstalled =")
	end := strings.Index(behavior, "  // Review, progress")
	if start < 0 || project <= start || installed <= project || end <= installed {
		t.Fatal("compact plugin renderers missing")
	}
	info := behavior[start:project]
	for _, want := range []string{`card.tabIndex = 0`, `card.setAttribute("role", "button")`, `card.setAttribute("aria-haspopup", "dialog")`, `card.setAttribute("aria-controls", "plugins-overlay")`, `event.key === "Enter" || event.key === " "`, `node.classList.toggle("is-selected", node === card)`, `card.addEventListener("click", open)`, "showPanel(`Info for ${name}`)", `renderInfo();`, `overlayActions(panelDismiss(), ...actions)`, `"plugins-icon-tile"`, `header.append(identityTile(name, projectID, iconURL, source), copy)`} {
		if !strings.Contains(info, want) {
			t.Fatalf("whole-card overlay behavior missing %s", want)
		}
	}
	for _, forbidden := range []string{`text("button", "Info"`, `text("button", "Install"`, `plugins-card-actions`} {
		if strings.Contains(behavior[start:end], forbidden) {
			t.Fatal("separate card action remains", forbidden)
		}
	}

	for _, inline := range []string{`card.append(details)`, `const details =`, `panelBody.append(text("h3", name), details`, `createElement("details")`, `plugins-card-details`, `aria-expanded`} {
		if strings.Contains(behavior[start:end], inline) {
			t.Fatalf("raw or inline card detail block remains: %s", inline)
		}
	}
	discover := behavior[project:installed]
	for _, want := range []string{`interactiveCard(card, project.title, () => reviewRejection`, `"plugins-card-description"`, `counts.set(kind, (counts.get(kind) || 0) + 1)`, `"JustVoxel managed"`, `const installable = ["Modrinth", "Hangar", "CurseForge"].includes(project.source) && !managed && !project.installed && (project.install_available`, `reviewPlugin(project.project_id, version.id, project, readOnlyReview)`} {
		if !strings.Contains(discover, want) {
			t.Fatalf("Discover summary or Info missing %s", want)
		}
	}
	inventory := behavior[installed:end]
	for _, want := range []string{`const name = plugin.name || plugin.filename;`, `addInfo(card, name, () => {`, `overlayHeader(name, "", [[plugin.version || "Version unknown", "plugins-badge-version"], management, [plugin.management === "plugins" && "Installed", "plugins-badge-installed"], [stateLabel, stateClass], [attention && "Needs attention", "plugins-badge-attention"]], projectID, plugin.management === "plugins" ? installedStatus() : null, undefined, plugin.source || "Modrinth")`, `plugin.update_status?.startsWith("Update available")`, `"Needs attention"`, `"plugins-inventory-status"`, `"JustVoxel managed"`, `"Managed by Plugins"`, `"Unmanaged"`} {
		if !strings.Contains(inventory, want) {
			t.Fatalf("Installed/Updates presentation missing %s", want)
		}
	}
	for _, unsafe := range []string{`card.append(text("p", project.compatibility`, `card.append(text("p", plugin.metadata_status`, `card.append(text("p", plugin.update_status`, `card.append(text("p", project.project_id`, `card.append(text("p", version.id`} {
		if strings.Contains(discover+inventory, unsafe) {
			t.Fatalf("full metadata leaked into scanning view: %s", unsafe)
		}
	}
	style := string(css)
	for _, want := range []string{`.plugins-workspace-body{container-type:inline-size;`, `-webkit-line-clamp:2`, `.plugins-workspace-dialog [hidden]{display:none!important}`, `.plugins-result-card.is-selected`, `.plugins-icon-tile{display:grid;place-items:center;flex:none;width:40px;height:40px`, `.jv-popup .jv-popup-actions {`, `word-break:normal`, `.plugins-version-list{display:flex;flex-wrap:wrap;`, `.plugins-info-rows{display:flex;flex-wrap:wrap;gap:.12rem 1rem;`} {
		if !strings.Contains(style, want) {
			t.Fatalf("compact workspace styling missing %s", want)
		}
	}
	compactStyle := strings.ReplaceAll(strings.ReplaceAll(style, " ", ""), "\n", "")
	for _, bad := range []string{`grid-auto-rows:1fr`, `min-height:230px`, `padding:.38rem.75rem`} {
		if strings.Contains(compactStyle, bad) {
			t.Fatalf("artificial plugin geometry remains %s", bad)
		}
	}

}

func TestPluginsWorkspaceBoundedOverlay(t *testing.T) {
	script, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(script), "// Plugin workspace.")
	end := strings.Index(string(script), "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	behavior := string(script)[start:end]
	for _, want := range []string{`panel.id = "plugins-overlay"`, `panel.setAttribute("aria-labelledby", popupTitle.id)`, `popupTitle.tabIndex = -1`, `workspaceShell.inert = true`, `workspaceShell.inert = false`, `returnFocus?.isConnected`, `jvOpenPopup(panel)`, `jvPopupFrame(popupCard, popupHeading, panelFooter)`, `focusedLabel`, `status.setAttribute("role", "status")`} {
		if !strings.Contains(behavior, want) {
			t.Fatalf("overlay contract missing %s", want)
		}
	}
	if strings.Count(behavior, `const panel = document.createElement("dialog")`) != 1 {
		t.Fatal("Info and installation must share one overlay")
	}
	for _, want := range []string{`.plugins-install-content{container-type:inline-size}`, `dialog.jv-popup {`, `.jv-popup-body {`} {
		if !strings.Contains(string(css), want) {
			t.Fatalf("bounded overlay style missing %s", want)
		}
	}
}

type fakePluginsInstallAPI struct {
	fakePluginsWorkspaceAPI
	plans, installs, operations int
	request                     api.PluginInstallApplyRequest
	operationType               string
	planError                   error
}

func (f *fakePluginsInstallAPI) AdminPluginInstallPlan(_ context.Context, session string, r api.PluginInstallRequest) (api.PluginInstallPlan, error) {
	f.plans++
	if f.planError != nil {
		return api.PluginInstallPlan{}, f.planError
	}
	return api.PluginInstallPlan{Source: r.Source, ProjectID: r.ProjectID, VersionID: r.VersionID, Name: "Authoritative plugin", Location: "/data/plugins", ConfirmationRequired: true, Online: 1, Players: []string{"Alex"}, Fingerprint: "sha256:" + strings.Repeat("a", 64)}, nil
}
func (f *fakePluginsInstallAPI) AdminPluginInstall(_ context.Context, session string, r api.PluginInstallApplyRequest) (api.PersistentOperationResponse, error) {
	f.installs++
	f.request = r
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{InstanceID: "jv-family1", OperationType: "plugin_install", OperationID: "12345678-1234-4123-8123-123456789abc", Stage: "downloading", State: "running", Status: "Downloading verified JARs."}}, nil
}
func (f *fakePluginsInstallAPI) AdminCurrentPluginInstall(_ context.Context, session string) (api.PersistentOperationResponse, error) {
	f.operations++
	kind := f.operationType
	if kind == "" {
		kind = "plugin_install"
	}
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{InstanceID: "jv-family1", OperationType: kind, Stage: "backup", State: "running", Status: "Creating cold backup."}}, nil
}
func (f *fakePluginsInstallAPI) AdminOperation(ctx context.Context, session, id string) (api.PersistentOperationResponse, error) {
	return f.AdminCurrentPluginInstall(ctx, session)
}
func TestPluginsInstallRoutesAuthorizationCSRFAndContracts(t *testing.T) {
	for _, role := range []string{"viewer", "operator", "administrator"} {
		client := &fakePluginsInstallAPI{}
		client.role = role
		app, err := New(client, Config{})
		if err != nil {
			t.Fatal(err)
		}
		body := "csrf=csrf-token&project_id=root&version_id=release"
		for _, route := range []string{"install/plan", "install", "install-operation"} {
			rr := httptest.NewRecorder()
			method := http.MethodPost
			requestBody := body
			if route == "install" {
				requestBody += "&plan_fingerprint=sha256:" + strings.Repeat("a", 64) + "&confirm_players=true"
			}
			if route == "install-operation" {
				method = http.MethodGet
				requestBody = ""
			}
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(method, "http://example/api/plugins/workspace/"+route, requestBody))
			want := http.StatusForbidden
			if role == "administrator" {
				want = http.StatusOK
				if route == "install" {
					want = http.StatusAccepted
				}
			}
			if rr.Code != want {
				t.Fatalf("%s %s: %d %s", role, route, rr.Code, rr.Body.String())
			}
		}
		if role != "administrator" && (client.plans != 0 || client.installs != 0 || client.operations != 0) {
			t.Fatal("unauthorized install forwarded")
		}
		if role == "administrator" && (client.plans != 1 || client.installs != 1 || !client.request.ConfirmPlayers) {
			t.Fatal("reviewed installation not forwarded")
		}
	}
	client := &fakePluginsInstallAPI{}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"project_id=root&version_id=release", "csrf=wrong&project_id=root&version_id=release", "csrf=csrf-token&project_id=root&version_id=release&url=https://evil", "csrf=csrf-token&project_id=root&version_id=release&filename=x.jar", "csrf=csrf-token&project_id=root&project_id=other&version_id=release"} {
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install/plan", body))
		if rr.Code != 400 && rr.Code != 403 {
			t.Fatal("unsafe form accepted", rr.Code)
		}
	}
	if client.plans != 0 {
		t.Fatal("unsafe request reached management")
	}
	client.operationType = "minecraft_update"
	for _, query := range []string{"", "?id=12345678-1234-4123-8123-123456789abc"} {
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/install-operation"+query, ""))
		if rr.Code != 404 {
			t.Fatal("update confused with plugin install")
		}
	}
}

type fakePluginsUploadAPI struct {
	fakePluginsInstallAPI
	uploadCalls int
	body        []byte
	contentType string
}

func (f *fakePluginsUploadAPI) AdminPluginInstallUpload(_ context.Context, _ string, contentType string, body io.Reader) (api.PersistentOperationResponse, error) {
	f.uploadCalls++
	f.contentType = contentType
	var err error
	f.body, err = io.ReadAll(body)
	return api.PersistentOperationResponse{}, err
}

func TestPluginsWorkspaceStreamsOnlyAuthorizedBoundedMultipartApply(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("jar_10_20", "root.jar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("exact bytes")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, role, token, extraQuery string
		oversized                     bool
		status                        int
	}{
		{name: "authorized", role: "administrator", token: "csrf-token", status: http.StatusAccepted},
		{name: "missing CSRF", role: "administrator", status: http.StatusForbidden},
		{name: "viewer", role: "viewer", token: "csrf-token", status: http.StatusForbidden},
		{name: "extra query", role: "administrator", token: "csrf-token", extraQuery: "&filename=evil.jar", status: http.StatusBadRequest},
		{name: "oversized", role: "administrator", token: "csrf-token", oversized: true, status: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakePluginsUploadAPI{}
			client.role = tc.role
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			r := authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install?server=jv-family1"+tc.extraQuery, body.String())
			r.Header.Set("Content-Type", writer.FormDataContentType())
			r.Header.Set("X-CSRF-Token", tc.token)
			if tc.oversized {
				r.ContentLength = api.PluginInstallUploadLimit + 1
			}
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, r)
			if rr.Code != tc.status || client.installs != 0 {
				t.Fatal(rr.Code, rr.Body.String())
			}
			if tc.status == http.StatusAccepted {
				if client.uploadCalls != 1 || client.contentType != writer.FormDataContentType() || !bytes.Equal(client.body, body.Bytes()) {
					t.Fatal("reviewed body was not streamed intact")
				}
			} else if client.uploadCalls != 0 {
				t.Fatal("invalid upload was forwarded")
			}
		})
	}
}

func TestPluginsInstallReviewProgressAndOwnershipRendering(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start := strings.Index(script, "// Plugin workspace.")
	end := strings.Index(script, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	script = script[start:end]
	for _, want := range []string{
		`(project.install_available || (server.content_kind === "mods" || project.source === "CurseForge") && project.review_available) && project.compatible && server.supported && server.minecraft_version && version?.id`,
		`["geyser", "floodgate", "viaversion"].includes(project.slug)`,
		`pluginRequest("install/plan"`, `plan.project_name`, `overlaySection("Compatibility")`, `plan.artifacts`, `plan.installation_location`,
		`if (plan.confirmation_required)`, `plan.players`, `confirm_players: String(plan.confirmation_required === true)`,
		`plan_fingerprint: plan.plan_fingerprint`, `operation.stage`, `operation.status`, `operation?id=`,
		`"View in Installed"`, `"Done"`, `"Managed by Plugins"`, `"JustVoxel managed"`, `"Unmanaged"`,
		`interactiveCard(card, project.title, () => reviewRejection`, `addInfo(card, name, () => {`, `"Administrator attention required"`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("missing Stage 2 behavior %s", want)
		}
	}
	for _, unsafe := range []string{"innerHTML", "insertAdjacentHTML", "api.modrinth.com", "cdn.modrinth.com", "artifact.url", "artifact.URL", "fakeSeconds", "elapsedSeconds"} {
		if strings.Contains(script, unsafe) {
			t.Fatalf("unsafe or fake behavior: %s", unsafe)
		}
	}
}

func TestInstalledOwnershipTranslations(t *testing.T) {
	labels := map[string]string{
		"ui.9c83434eb959": "JustVoxel managed",
		"ui.272e549bca6c": "Managed by Plugins",
		"ui.c5e24354b2e8": "Unmanaged",
	}
	for key, want := range labels {
		if got := translate("en", key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	for _, locale := range supportedLocales {
		t.Run(locale, func(t *testing.T) {
			seen := map[string]bool{}
			for key := range labels {
				label := catalogs[locale][key]
				if strings.TrimSpace(label) == "" || strings.Contains(label, "/") || seen[label] {
					t.Errorf("invalid ownership category %s = %q", key, label)
				}
				seen[label] = true
			}
			for _, key := range []string{
				"ui.c5e24354b2e8",
				"plugins.ownership.runtime",
				"plugins.ownership.unverified",
				"plugins.ownership.conflict",
				"plugins.ownership.missing_artifact",
			} {
				value := catalogs[locale][key]
				if strings.TrimSpace(value) == "" || (locale != "en" && value == catalogs["en"][key]) {
					t.Errorf("missing localized ownership copy for %s", key)
				}
			}
		})
	}
}

func (f *fakePluginsInstallAPI) AdminPluginInstallAcknowledge(_ context.Context, session string, request api.PluginInstallAcknowledgeRequest) (api.PersistentOperationResponse, error) {
	f.operations++
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{InstanceID: "jv-family1", OperationType: "plugin_install", OperationID: request.OperationID, State: "resolved", Status: "Plugin state verified; Minecraft remains stopped."}}, nil
}

func TestPluginsAcknowledgeRequiresAdministratorCSRFAndExactForm(t *testing.T) {
	for _, role := range []string{"viewer", "operator", "administrator"} {
		client := &fakePluginsInstallAPI{}
		client.role = role
		app, err := New(client, Config{})
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range []string{"csrf=csrf-token&operation_id=12345678-1234-4123-8123-123456789abc", "csrf=wrong&operation_id=id", "csrf=csrf-token&operation_id=id&force=true", "csrf=csrf-token&operation_id=id&operation_id=other", "csrf=csrf-token"} {
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install/acknowledge", body))
			want := 403
			if role == "administrator" {
				if strings.Contains(body, "operation_id=12345678") {
					want = 200
				} else if !strings.Contains(body, "csrf=wrong") {
					want = 400
				}
			}
			if rr.Code != want {
				t.Fatal(role, body, rr.Code, rr.Body.String())
			}
			if want == 200 && !strings.Contains(rr.Body.String(), `"state":"resolved"`) {
				t.Fatal("resolved operation not returned")
			}
		}
		expectedCalls := 0
		if role == "administrator" {
			expectedCalls = 1
		}
		if client.operations != expectedCalls {
			t.Fatal("invalid re-check forwarded")
		}
	}
}

func TestPluginsAdditionalInfoAndStructuredInstallPresentation(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start := strings.Index(script, "// Plugin workspace.")
	end := strings.Index(script, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	script = script[start:end]
	project := strings.Index(script, "  const renderProject =")
	installed := strings.Index(script, "  const renderInstalled =")
	reviewStart := strings.Index(script, "  const reviewPlugin =")
	resume := strings.Index(script, "  const resumePluginInstall =")
	progressStart := strings.Index(script, "  const showOperation =")
	poll := strings.Index(script, "  const pollOperation =")
	inventoryEnd := strings.Index(script, "  // Review, progress")
	if project < 0 || installed <= project || inventoryEnd <= installed || progressStart <= inventoryEnd || poll <= progressStart || reviewStart <= poll || resume <= reviewStart {
		t.Fatal("plugin presentation boundaries missing")
	}
	discoverInfo := script[project:installed]
	for _, want := range []string{`overlayHeader(project.title, project.description`, `overlaySection("About this version")`, `about("Release"`, `about(project.source === "Hangar" ? "Channel" : "Release type", version?.version_type || "Not provided")`, `about("Published"`, `about("Source"`, `about("Project ID"`, `about("Release ID"`, `overlaySection("Compatibility")`, `compatibility("Active Minecraft version"`, `compatibility("Supported platforms"`, `compatibility("Supported versions"`, `new Set(version?.game_versions || [])`, `versions.join(" / ")`, `overlaySection("Dependencies").append(dependencyGroups(dependencies))`} {
		if !strings.Contains(discoverInfo, want) {
			t.Fatal("structured Discover Info missing", want)
		}
	}
	helpers := script[:project]
	for _, want := range []string{`"plugins-overlay-header"`, `"plugins-overlay-identity"`, `identity.append(identityTile(name, projectID, iconURL, source))`, `["required", "Required"]`, `["optional", "Optional"]`, `["incompatible", "Incompatible"]`, `["other", "Embedded / other"]`, `dependency.name || dependency.title || dependency.file_name`, `plugins-dependency-ids`} {
		if !strings.Contains(helpers, want) {
			t.Fatal("overlay header or dependency grouping missing", want)
		}
	}
	inventory := script[installed:inventoryEnd]
	for _, label := range []string{"JAR", "Metadata", "Management", "Update status"} {
		if strings.Count(inventory, `overlaySection("`+label+`")`) != 1 {
			t.Fatal("inventory concept missing or duplicated", label)
		}
	}
	for _, want := range []string{`if (plugin.project_id || plugin.version_id)`, `identity("Project ID", plugin.project_id)`, `identity("Release ID", plugin.version_id)`} {
		if !strings.Contains(inventory, want) {
			t.Fatal("available installed identity missing", want)
		}
	}
	for _, duplicate := range []string{`row("Management", management)`, `text("p", management`, "Installed through Plugins."} {
		if strings.Contains(inventory, duplicate) {
			t.Fatal("duplicate ownership explanation", duplicate)
		}
	}
	review := script[reviewStart:resume]
	for _, want := range []string{`overlayHeader(plan.project_name, plan.description || project?.description`, `overlaySection("About this version")`, `about("Release"`, `about(plan.source === "Hangar" ? "Channel" : "Release type"`, `about("Published"`, `about("Source"`, `about("Project ID"`, `about("Release ID"`, `overlaySection("Compatibility")`, `compatibility("Result"`, `compatibility("Server software"`, `compatibility("Active Minecraft version"`, `compatibility("Supported platforms"`, `compatibility("Supported versions"`, `overlaySection("Dependencies")`, `artifact.satisfied ? "Already satisfied" : "Will be installed"`, `const informational = plan.display_dependencies || []`, `overlaySection("Files to install")`, `readableSize(artifact.size)`, `overlaySection("Installation")`, `plan.installation_location`, `overlaySection("Restart")`, `restart("Required", plan.restart_required ? "Yes" : "No")`, `Verified cold backup before changes`, `Minecraft starts/restarts to load and verify plugins`, `Returns to stopped after verification`, `if (plan.confirmation_required) {`, `overlaySection("Players")`, `panelAction("Install", () => applyPlugin(plan, project, uploads))`} {
		if !strings.Contains(review, want) {
			t.Fatal("combined plugin overlay missing", want)
		}
	}
	for _, forbidden := range []string{"plugins-review-layout", "plugins-review-primary", "plugins-review-secondary", "plugins-install-warning"} {
		if strings.Contains(review, forbidden) {
			t.Fatal("rejected install review presentation remains", forbidden)
		}
	}

	for _, old := range []string{`section("Plugin")`, `section("Compatibility")`, `section("Installation")`, `toLocaleString()} bytes`} {
		if strings.Contains(review, old) {
			t.Fatal("raw review presentation remains", old)
		}
	}
	if strings.Count(review, "player-aware shutdown") != 1 || strings.Index(review, `overlaySection("Players")`) < strings.Index(review, "if (plan.confirmation_required)") {
		t.Fatal("player warning not conditional or duplicated")
	}
	for _, want := range []string{`Number.isFinite(size)`, `"Size unavailable"`, `"MiB"`, `"KiB"`} {
		if !strings.Contains(script, want) {
			t.Fatal("truthful readable file sizes missing", want)
		}
	}
	progress := script[progressStart:poll]
	for _, want := range []string{`["Prepare", "Backup", "Install", "Restart", "Verify"]`, `[operation.stage]`, `operation.state`, `operation.status`, `"Plugins installed"`, `"Plugin state verified"`, `"Installation did not complete"`, `"Administrator attention required"`, `"Re-check recovery"`, `pluginRequest(lifecycle ? "manage/acknowledge" : "install/acknowledge"`, `operation_id: operation.operation_id`, `payload.operation.state !== "resolved"`, `"View in Installed"`, `"Done"`, `overlayActions(`} {
		if !strings.Contains(progress, want) {
			t.Fatal("persistent progress action missing", want)
		}
	}
	if strings.Count(progress, "operation.status") != 1 {
		t.Fatal("persistent status duplicated")
	}
	attention := progress[strings.Index(progress, "    if (attention) {"):strings.Index(progress, "    return terminal;")]
	if !strings.Contains(attention, `} else if (terminal && !success)`) || strings.Contains(attention, `panelAction("Done", closePanel`) {
		t.Fatal("attention exposes blind Done")
	}
	for _, unsafe := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", `createElement("svg")`, "artifact.url", "artifact.URL", "cdn.modrinth.com", "fakeSeconds", "elapsedSeconds", "countdown", "percent", "ETA", "%"} {
		if strings.Contains(script, unsafe) {
			t.Fatal("unsafe or invented plugin presentation", unsafe)
		}
	}
	if !strings.Contains(script, `const button = text("button", label, secondary ? "secondary" : "");`) {
		t.Fatal("overlay actions must use normal buttons rather than badges")
	}
	if !strings.Contains(script, "node.textContent = value") {
		t.Fatal("publisher rendering must remain text-only")
	}
}

func (f *fakePluginsWorkspaceAPI) AdminPluginIcon(_ context.Context, session, projectID string, iconURL ...string) (api.PluginIcon, error) {
	if session != "session-token" {
		return api.PluginIcon{}, api.ErrUnauthorized
	}
	f.iconCalls++
	f.iconProjectID = projectID
	if len(iconURL) == 1 {
		f.iconURL = iconURL[0]
	}
	if f.iconResult != nil {
		return *f.iconResult, f.iconError
	}
	return api.PluginIcon{ContentType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfixture")}, f.iconError
}

func TestPluginsWorkspaceIconAdministratorAndOnlyProjectID(t *testing.T) {
	for _, role := range []string{"viewer", "operator", "administrator"} {
		client := &fakePluginsWorkspaceAPI{}
		client.role = role
		app, err := New(client, Config{})
		if err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?project_id=root", ""))
		if role != "administrator" {
			if rr.Code != 403 || client.iconCalls != 0 {
				t.Fatal("unauthorized icon reached Agent")
			}
		} else {
			if rr.Code != 200 || client.iconCalls != 1 || client.iconProjectID != "root" || rr.Header().Get("Content-Type") != "image/png" || rr.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(rr.Body.Bytes(), []byte("\x89PNG\r\n\x1a\nfixture")) {
				t.Fatal("verified icon not forwarded safely")
			}
		}
	}
	client := &fakePluginsWorkspaceAPI{}
	client.role = "administrator"
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"", "url=https://evil.example", "project_id=root&url=https://evil.example", "project_id=root&project_id=other", "project_id=../root", "project_id=" + strings.Repeat("a", 65), "project_id=root&bad=%xx"} {
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?"+query, ""))
		if rr.Code != 400 {
			t.Fatalf("unsafe icon query accepted %q: %d", query, rr.Code)
		}
	}
	if client.iconCalls != 0 {
		t.Fatal("unsafe icon query forwarded")
	}
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?project_id=root", nil))
	if rr.Code != 401 {
		t.Fatal("anonymous icon allowed")
	}
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/icon?project_id=root", ""))
	if rr.Code != 405 || client.iconCalls != 0 {
		t.Fatal("icon mutation allowed")
	}
	for _, status := range []int{404, 503, 502} {
		client.iconError = &api.ResponseError{StatusCode: status, Message: "private upstream body"}
		rr = httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?project_id=root", ""))
		if rr.Code != status || rr.Header().Get("X-Content-Type-Options") != "nosniff" || strings.Contains(rr.Body.String(), "private upstream body") || strings.Contains(rr.Body.String(), "{\"") {
			t.Fatal("icon failure not safely preserved")
		}
	}
}

func TestPluginsWorkspaceSharedSameOriginLogoAndFallback(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	behavior := string(raw)
	start := strings.Index(behavior, "  const identityTile =")
	if start < 0 {
		t.Fatal("identity helper missing")
	}
	end := strings.Index(behavior[start:], "  const overlayHeader =")
	if end < 0 {
		t.Fatal("identity helper missing")
	}
	helper := behavior[start : start+end]
	for _, want := range []string{`(name, projectID, iconURL, source = "Modrinth")`, `"plugins-icon-tile"`, `tile.dataset.tone`, `typeof projectID === "string"`, `/^[A-Za-z0-9]{1,64}$/`, `document.createElement("img")`, `image.alt = ""`, `image.hidden = true`, `const query = new URLSearchParams({ source, project_id: projectID })`, `if (source === "Modrinth" && typeof iconURL === "string" && iconURL) query.set("icon_url", iconURL);`, `image.src = ` + "`/api/plugins/workspace/icon?${query}`", `image.addEventListener("error"`, `image.remove()`, `tile.classList.remove("has-logo")`, `tile.append(image)`} {
		if !strings.Contains(helper, want) {
			t.Fatalf("shared icon contract missing %s", want)
		}
	}
	workspace := behavior[start:strings.Index(behavior, "// Bookmarked standalone pages")]
	if strings.Count(workspace, `document.createElement("img")`) != 1 || strings.Count(workspace, `image.src =`) != 1 {
		t.Fatal("plugin images must use only the shared identity helper")
	}
	for _, unsafe := range []string{"cdn.modrinth.com", "api.modrinth.com", "image.src = project", "image.src = plugin"} {
		if strings.Contains(workspace, unsafe) {
			t.Fatalf("upstream icon leaked into frontend: %s", unsafe)
		}
	}
	for _, want := range []string{
		`identity.append(identityTile(name, projectID, iconURL, source))`,
		`header.append(identityTile(name, projectID, iconURL, source), copy)`,
		`const iconProjectID = ["Modrinth", "Hangar", "CurseForge"].includes(project.source) ? project.project_id : undefined;`,
		`overlayHeader(project.title, project.description, identityBadges, iconProjectID, project.installed && !managed ? installedStatus() : null, project.icon_url || "", project.source)`,
		`}, iconProjectID, project.icon_url || "", project.source)`,
		`overlayHeader(plan.project_name, plan.description || project?.description, [[plan.version_number, "plugins-badge-version"], [plan.server.server_software || plan.server.server_type,`,
		`const projectID = plugin.project_id || plugin.icon_project_id || undefined`,
		`overlayHeader(name, "", [[plugin.version || "Version unknown", "plugins-badge-version"], management, [plugin.management === "plugins" && "Installed", "plugins-badge-installed"], [stateLabel, stateClass], [attention && "Needs attention", "plugins-badge-attention"]], projectID, plugin.management === "plugins" ? installedStatus() : null, undefined, plugin.source || "Modrinth")`,
		`}, projectID, undefined, plugin.source || "Modrinth")`,
		`operationIdentity?.operation_id === operation.operation_id`,
		`project_id: plan.project_id, name: plan.project_name`,
		`overlayHeader(identity?.name || heading, "", [[identity?.version, "plugins-badge-version"]], identity?.project_id || identity?.icon_project_id, null, identity?.icon_url, identity?.source)`,
	} {
		if !strings.Contains(workspace, want) {
			t.Fatalf("identity reuse missing %s", want)
		}
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`width:40px;height:40px`, `.plugins-icon-tile{position:relative;overflow:hidden}`, `.plugins-icon-tile img{position:absolute;inset:0;width:100%;height:100%;object-fit:contain`, `.plugins-icon-tile.has-logo{color:transparent}`} {
		if !strings.Contains(string(css), want) {
			t.Fatalf("fixed logo geometry missing %s", want)
		}
	}
}

func TestPluginsWorkspaceApprovedCompactHierarchyAndStageFlow(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	// Fail clearly if renderer boundaries change rather than slicing invalid indices.
	between := func(start, end string) string {
		t.Helper()
		a := strings.Index(script, start)
		if a < 0 {
			t.Fatal("missing boundary", start)
		}
		b := strings.Index(script[a:], end)
		if b < 0 {
			t.Fatal("missing boundary", end)
		}
		return script[a : a+b]
	}
	header := between("  const interactiveCard =", "  const infoRows =")
	for _, want := range []string{`copy.className = "plugins-card-copy"`, `copy.append(heading)`, `card.querySelector(".plugins-card-description, .plugins-card-release")`, `copy.append(description)`, `header.append(identityTile(name, projectID, iconURL, source), copy)`} {
		if !strings.Contains(header, want) {
			t.Fatal("identity/header hierarchy missing", want)
		}
	}
	if strings.Contains(header, `card.append(actions)`) {
		t.Fatal("actions detached from compact card header")
	}
	collapsed := between("  const renderProject =", "    const renderInfo =")
	for _, want := range []string{`server.server_software || server.server_type`, `const identityBadges = [[version?.version_number, "plugins-badge-version"], [platform, "plugins-badge-server"],`, `server.minecraft_version`, `identityBadges.filter(([value]) => value)`, `"plugins-badge-minecraft"`} {
		if !strings.Contains(collapsed, want) {
			t.Fatal("concise release/platform/MC badges missing", want)
		}
	}
	for _, forbidden := range []string{"project.project_id", "version.id", "version.loaders", "version.game_versions"} {
		if strings.Contains(collapsed, forbidden) {
			t.Fatal("raw identity or publisher lists leaked into collapsed Discover", forbidden)
		}
	}
	discover := between("  const renderProject =", "  const renderInstalled =")
	if strings.Contains(discover, `...(version?.loaders || [])`) || !strings.Contains(discover, `overlayHeader(project.title, project.description, identityBadges, iconProjectID, project.installed && !managed ? installedStatus() : null, project.icon_url || "", project.source)`) {
		t.Fatal("Info header must reuse concise server-context badges")
	}
	for _, want := range []string{`compatibility("Supported platforms", (version?.loaders || []).join(" / ")`, `new Set(version?.game_versions || [])`} {
		if !strings.Contains(discover, want) {
			t.Fatal("complete Compatibility metadata lost", want)
		}
	}
	inventory := between("  const renderInstalled =", "  // Review, progress")
	if !strings.Contains(inventory, `const projectID = plugin.project_id || plugin.icon_project_id || undefined;`) || !strings.Contains(inventory, `}, projectID, undefined, plugin.source || "Modrinth")`) {
		t.Fatal("inventory must reuse only known authoritative project identity")
	}
	identity := between("  const identityTile =", "  const overlayHeader =")
	if strings.Index(identity, `document.createElement("img")`) < strings.Index(identity, `if (typeof projectID === "string"`) || !strings.Contains(identity, `image.remove()`) {
		t.Fatal("unidentified and failed icons must retain fallback")
	}
	review := between("  const reviewPlugin =", "  const resumePluginInstall =")
	for _, want := range []string{`overlaySection("About this version")`, `overlaySection("Compatibility")`, `overlaySection("Dependencies")`, `overlaySection("Files to install")`, `overlaySection("Installation")`, `overlaySection("Restart")`, `overlaySection("Players")`, `readableSize(artifact.size)`, `project?.version?.id === plan.version_id`, `about("Source", plan.source)`} {
		if !strings.Contains(review, want) {
			t.Fatal("single-column overlay structure missing", want)
		}
	}

	progress := between("  const showOperation =", "  const pollOperation =")
	if strings.Count(progress, `operation.status`) != 1 || !strings.Contains(progress, `index !== undefined && position < index`) || !strings.Contains(progress, `position === index`) || !strings.Contains(progress, `})[operation.stage]`) {
		t.Fatal("progress must derive real states from the persisted stage and render status once")
	}
	rawCSS, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(rawCSS)
	for _, want := range []string{`.plugins-install-stages{display:flex;flex-direction:column;align-items:flex-start;`, `.plugins-install-stages li::before{content:"○"`, `.plugins-install-stages .is-complete::before{content:"✓"`, `.plugins-install-stages [aria-current="step"]::before{content:"●"`} {
		if !strings.Contains(css, want) {
			t.Fatal("compact responsive layout missing", want)
		}
	}
}

func TestPluginsInventoryForwardsVerifiedOptionalIdentity(t *testing.T) {
	client := &fakePluginsWorkspaceAPI{}
	client.role = "administrator"
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"installed", "updates"} {
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/"+route, ""))
		if rr.Code != http.StatusOK {
			t.Fatal(route, rr.Code)
		}
		var inventory api.PluginInventory
		if err := json.Unmarshal(rr.Body.Bytes(), &inventory); err != nil {
			t.Fatal(err)
		}
		if len(inventory.Plugins) != 3 {
			t.Fatal("inventory changed", inventory)
		}
		manual, managed := inventory.Plugins[0], inventory.Plugins[1]
		if manual.Management != "manual" || manual.ProjectID != "" || manual.VersionID != "" || manual.IconProjectID != "" {
			t.Fatal("manual identity inferred", manual)
		}
		if managed.Management != "plugins" || managed.ProjectID != "project123" || managed.VersionID != "release123" {
			t.Fatal("verified identity lost", managed)
		}
		component := inventory.Plugins[2]
		if component.Management != "justvoxel" || component.IconProjectID != "bWrNNfkb" || component.ProjectID != "" || component.VersionID != "" {
			t.Fatal("display identity changed ownership", component)
		}
		var wire struct {
			Plugins []map[string]json.RawMessage `json:"plugins"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &wire); err != nil {
			t.Fatal(err)
		}
		if _, exists := wire.Plugins[0]["icon_project_id"]; exists {
			t.Fatal("manual display identity must be omitted")
		}
		if _, exists := wire.Plugins[0]["project_id"]; exists {
			t.Fatal("unidentified project ID must be omitted")
		}
		if _, exists := wire.Plugins[0]["version_id"]; exists {
			t.Fatal("unidentified release ID must be omitted")
		}
	}
}

func TestPluginsWorkspaceBoundedDiscoverQuery(t *testing.T) {
	for _, tc := range []struct {
		query    string
		accepted bool
	}{
		{"", true}, {"limit=1", true}, {"limit=12", true}, {"limit=13", true}, {"limit=24", true},
		{"limit=0", false}, {"limit=25", false}, {"limit=abc", false},
		{"limit=1.5", false}, {"limit=", false}, {"limit=%2B1", false},
		{"modrinth=true&hangar=false", true}, {"modrinth=false&hangar=true", true}, {"modrinth=true&hangar=true", true}, {"modrinth=false&hangar=false", true},
		{"modrinth_offset=10000&hangar_offset=10000&hangar_first=true", true},
		{"hangar=", false}, {"modrinth=1", false}, {"hangar=true&hangar=false", false}, {"modrinth=true&modrinth=true", false},
		{"hangar_offset=10001", false}, {"modrinth_offset=-1", false}, {"hangar_first=1", false}, {"hangar_offset=", false}, {"modrinth_offset=1&modrinth_offset=2", false}, {"offset=0", false},
		{"limit=1&limit=12", false}, {"source=hangar", false}, {"url=https://example.com", false}, {"limit=1&bad=%xx", false}, {"server=jv-a1b2c3&limit=1&bad=%xx", false},
	} {
		t.Run(tc.query, func(t *testing.T) {
			client := &fakePluginsWorkspaceAPI{}
			client.role = "administrator"
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/discover?"+tc.query, ""))
			if tc.accepted {
				if rr.Code != http.StatusOK || client.catalogCalls != 1 {
					t.Fatal("catalog query rejected", rr.Code)
				}
				values, _ := url.ParseQuery(tc.query)
				if client.query.Encode() != values.Encode() {
					t.Fatal("limit was not forwarded")
				}
			} else if rr.Code != http.StatusBadRequest || client.catalogCalls != 0 {
				t.Fatal("invalid catalog query forwarded", rr.Code)
			}
		})
	}
}

func TestPluginsWorkspaceToolbarCapacityAndPagination(t *testing.T) {
	rawHeader, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	rawJS, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	rawCSS, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	header, js, css := string(rawHeader), string(rawJS), string(rawCSS)
	start := strings.Index(js, "// Plugin workspace.")
	end := strings.Index(js, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	js = js[start:end]
	for _, want := range []string{`aria-label="Search plugins or mods"`, `placeholder="Search plugins or mods"`, `role="switch" name="modrinth" data-plugins-modrinth disabled`, `role="switch" name="hangar" data-plugins-hangar disabled><img`, `>Compatible only`, `>Release only`} {
		if !strings.Contains(header, want) {
			t.Fatal("toolbar control missing", want)
		}
	}
	for _, forbidden := range []string{`>Search plugins<input`, `data-plugins-source`, `Source: Modrinth`} {
		if strings.Contains(header, forbidden) {
			t.Fatal("visible toolbar text remains", forbidden)
		}
	}
	for _, want := range []string{`query.set("limit", String(limit))`, `capacityObserver.observe(workspaceBody)`, `style.gridTemplateColumns`, `workspaceBody.clientHeight`, `style.gridAutoRows`, `columns * rows`, `Math.min(24`, `new ResizeObserver`, `setTimeout(() => updateCapacity(), 200)`, `resetCursors();`, `pageIndex = 0`, `totalPages = Math.max(1, Math.ceil(accepted.total / capacity))`, "pageLabel.textContent = `Page ${index + 1} of ${totalPages}`", `cursor = pageCursors[--pageIndex]`, `pageCursors[pageIndex + 1] = nextCursor`, `event.preventDefault()`} {
		if !strings.Contains(js, want) {
			t.Fatal("dynamic catalog behavior missing", want)
		}
	}
	for _, forbidden := range []string{`Catalog page`, `offset / 8`, `offset - 8`, `hangar.com`} {
		if strings.Contains(js, forbidden) {
			t.Fatal("obsolete or fake catalog behavior", forbidden)
		}
	}
	_, footer, ok := strings.Cut(header, `<div class="plugins-pagination" data-plugins-pagination>`)
	if !ok {
		t.Fatal("pagination footer missing")
	}
	footer, _, ok = strings.Cut(footer, "\n        </div>")
	if !ok {
		t.Fatal("pagination footer closing tag missing")
	}
	for _, want := range []string{
		`<span class="plugins-pagination-support">` + html.EscapeString(uiText("ui.151edcaf77c3")) + " ",
		`<a href="https://github.com/home-server-project/justvoxel/issues/new?template=minecraft.yml" target="_blank" rel="noopener noreferrer">Report an issue</a>`,
	} {
		if !strings.Contains(footer, want) {
			t.Fatal("pagination support text or protected external link missing", want)
		}
	}
	support := strings.Index(footer, `class="plugins-pagination-support"`)
	link := strings.Index(footer, `>Report an issue</a>`)
	controls := strings.Index(footer, `<div class="plugins-pagination-controls">`)
	page := strings.Index(footer, "<span data-plugins-page>")
	previous := strings.Index(footer, "data-plugins-previous")
	next := strings.Index(footer, "data-plugins-next")
	if support < 0 || link <= support || controls <= link || page <= controls || previous <= page || next <= previous {
		t.Fatal("support link must precede the grouped page, Previous, and Next controls")
	}
	for _, want := range []string{
		`.plugins-pagination{display:flex;flex:none;flex-wrap:wrap;`,
		`font-size:.82rem;width:100%;max-width:1800px;margin-inline:auto`,
		`.plugins-pagination-support{flex:1 1 30rem;min-width:0;color:var(--jv-muted,#aeb8c0);line-height:1.4}`,
		`.plugins-pagination-support a{color:var(--jv-accent,#68bd8e);text-decoration:underline;text-underline-offset:2px}`,
		`.plugins-pagination-controls{display:flex;flex:none;align-items:center;gap:.6rem;margin-left:auto;white-space:nowrap}`,
	} {
		if !strings.Contains(css, want) {
			t.Fatal("pagination support wrapping, link, or control grouping rule missing", want)
		}
	}
	for _, want := range []string{`display:flex;flex-direction:column;gap:.55rem;flex:1`, `.plugins-search{display:flex;flex:none;align-items:center;flex-wrap:wrap`, `flex:1 1 38%`, `.plugins-search-filters{display:flex;flex:1 1 auto;flex-wrap:wrap;min-width:0;align-items:center;gap:.5rem;margin-left:auto}`, `--plugins-card-height:144px`, `height:var(--plugins-card-height)`, `.plugins-result-card.is-selected{border-color:var(--jv-success)`, `color-mix(in srgb,var(--jv-success) 18%,var(--jv-surface-sunken))`, `.plugins-result-card:focus-visible`, `justify-content:flex-end;gap:.6rem;margin-top:auto`, `@container(max-width:680px){.plugins-search{flex-wrap:wrap}`} {
		if !strings.Contains(css, want) {
			t.Fatal("approved layout rule missing", want)
		}
	}
	for _, selector := range []string{".plugins-search", ".plugins-pagination"} {
		start := strings.Index(css, selector+"{")
		if start < 0 {
			t.Fatal("plugin lane missing", selector)
		}
		rule := css[start : start+strings.Index(css[start:], "}")+1]
		for _, want := range []string{"width:100%;", "max-width:1800px;", "margin-inline:auto"} {
			if !strings.Contains(rule, want) {
				t.Fatal("shared centered plugin lane rule missing", selector, want)
			}
		}
		for _, forbidden := range []string{"scrollbar-gutter", "padding"} {
			if strings.Contains(rule, forbidden) {
				t.Fatal("plugin lane reserves unwanted gutter or padding", selector, forbidden)
			}
		}
	}
	gridStart := strings.Index(css, ".plugins-results{")
	if gridStart < 0 {
		t.Fatal("plugin results rule missing")
	}
	gridEnd := strings.IndexByte(css[gridStart:], '}')
	if gridEnd < 0 {
		t.Fatal("plugin results rule is missing its closing brace")
	}
	grid := css[gridStart : gridStart+gridEnd+1]
	for _, want := range []string{"width:100%;", "grid-template-columns:repeat(auto-fill,minmax(min(100%,285px),1fr));", "overflow:auto", "scrollbar-gutter:stable"} {
		if !strings.Contains(grid, want) {
			t.Fatal("shared responsive plugin grid rule missing", want)
		}
	}
	if strings.Contains(grid, "max-width:") || strings.Contains(css, "{.plugins-results{grid-template-columns:") {
		t.Fatal("plugin grid retains a width or column cap")
	}
	for _, forbidden := range []string{`plugins-review-layout`, `plugins-review-primary`, `plugins-review-secondary`, `plugins-card-actions`, `min-height:230px`} {
		if strings.Contains(css, forbidden) {
			t.Fatal("rejected layout remains", forbidden)
		}
	}
}

func TestPluginCorrectionReviewAndCursorStructure(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start, end := strings.Index(script, "// Plugin workspace."), strings.Index(script, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	script = script[start:end]
	for _, forbidden := range []string{`offset - pageLimit`, `Math.floor(offset / pageLimit)`, `Publisher-supported`, `versions.forEach`, `dependency.dependency_type !== "required"`, `innerHTML`, `insertAdjacentHTML`, `cdn.modrinth.com`, `plugins-review-layout`, `plugins-review-primary`, `plugins-review-secondary`, `plugins-review-install-action`} {
		if strings.Contains(script, forbidden) {
			t.Fatal("rejected behavior remains", forbidden)
		}
	}
	for _, want := range []string{`pageCursors = [firstCursor()]`, `previous.disabled = index === 0`, `next.disabled = !nextCursor`, `continuation = payload.next_cursor`, `pageCursors[pageIndex + 1] = nextCursor`, `cursor = pageCursors[--pageIndex]`, `resetCursors();`, `form.elements.q.addEventListener("input"`, `readOnlyReview("The publisher lists Paper support, but this JAR is not a direct Paper/Bukkit plugin. It may require an external loader or a different installation path, so JustVoxel will not place it in the plugins directory.")`, `renderInfo();`, `"Supported platforms"`, `"Supported versions"`, `versions.join(" / ")`, `"plugins-publisher-dependency-row"`, `values.join(" / ")`, `text("li", artifact.filename, "plugins-file-row")`, `readableSize(artifact.size)`, `overlayActions(panelDismiss("Done"))`, `overlayActions(panelDismiss())`} {
		if !strings.Contains(script, want) {
			t.Fatal("correction missing", want)
		}
	}
	reviewStart, reviewEnd := strings.Index(script, "  const reviewPlugin ="), strings.Index(script, "  const resumePluginInstall =")
	review := script[reviewStart:reviewEnd]
	install := strings.Index(review, `panelAction("Install"`)
	identity := strings.Index(review, `overlayHeader(plan.project_name`)
	footer := strings.Index(review, `overlayActions(panelDismiss("Cancel"), install)`)
	about := strings.Index(review, `overlaySection("About this version")`)
	plan := strings.Index(review, `pluginRequest("install/plan"`)
	if plan < 0 || install <= plan || identity <= install || footer <= identity || about <= footer ||
		strings.Count(review, `panelAction("Install"`) != 1 {
		t.Fatal("only a successful reviewed plan may expose Install, after Cancel in the shared footer")
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`.jv-popup .jv-popup-actions {`, `.plugins-file-row{display:flex;align-items:baseline;justify-content:space-between`, `.plugins-info-row{display:flex;align-items:baseline`, `.jv-popup-body {`, `.plugins-info-rows{display:flex;flex-wrap:wrap;gap:.12rem 1rem;`, `.plugins-info-row dt{flex:none}`, `.plugins-publisher-dependency-row{display:flex;align-items:baseline;gap:.65rem;margin:.15rem 0}`, `@container(max-width:700px){.plugins-search-filters{flex-wrap:wrap}.plugins-file-row{flex-wrap:wrap}.plugins-publisher-dependency-row{flex-wrap:wrap}}`, `@container(max-width:450px){.plugins-info-row{flex-wrap:wrap}.plugins-info-row dt{flex-basis:100%}}`} {
		if !strings.Contains(string(css), want) {
			t.Fatal("compact overlay rule missing", want)
		}
	}
	for _, forbidden := range []string{`overflow:visible;overscroll-behavior:contain`, `@container(max-height:650px)`, `.plugins-install-panel{container-type:size}`, `.plugins-info-rows{display:grid`, `.plugins-info-rows{grid-template-columns:`, `plugins-review-install-action`} {
		if strings.Contains(string(css), forbidden) {
			t.Fatal("unsafe or stale overlay rule remains", forbidden)
		}
	}
	if strings.Count(string(css), `.plugins-info-rows{`) != 1 {
		t.Fatal("info rows must have one clear flex rule")
	}
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(header), `class="plugins-search-filters"`) {
		t.Fatal("source/filter group missing")
	}
}

func TestPluginWorkspaceDirectReviewRejectionIsForwardedWithoutInstall(t *testing.T) {
	message := "This release is not a direct Paper/Bukkit plugin and cannot be installed into the plugins directory."
	client := &fakePluginsInstallAPI{planError: &api.ResponseError{StatusCode: http.StatusConflict, Message: message}}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install/plan", "csrf=csrf-token&project_id=root&version_id=release"))
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), message) {
		t.Fatalf("review rejection lost: %d %s", rr.Code, rr.Body.String())
	}
	if client.plans != 1 || client.installs != 0 || client.operations != 0 {
		t.Fatal("rejected review started install or operation")
	}
}

// Source assertions protect the inventory gate without claiming runtime acceptance.
func TestPluginsWorkspaceInventoryRequiresVerifiedOperationState(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start := strings.Index(script, "  const pluginOperationSettled =")
	if start < 0 {
		t.Fatal("inventory safety helper missing")
	}
	end := strings.Index(script[start:], "\n")
	if end < 0 {
		t.Fatal("inventory safety helper boundary missing")
	}
	helper := script[start : start+end]
	if helper != `  const pluginOperationSettled = (operation) => !operation || ["succeeded", "rolled_back", "resolved"].includes(operation.state);` {
		t.Fatal("inventory safety must allow no operation or only proven safe final states")
	}
	for _, tc := range []struct {
		state string
		safe  bool
	}{
		{"succeeded", true}, {"rolled_back", true}, {"resolved", true},
		{"queued", false}, {"validating", false}, {"downloading", false},
		{"player_check", false}, {"backup", false}, {"installing", false},
		{"restarting", false}, {"verifying", false}, {"failed", false},
		{"rolling_back", false}, {"needs_attention", false}, {"running", false},
		{"unknown", false}, {"", false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			if allowed := strings.Contains(helper, `"`+tc.state+`"`); allowed != tc.safe {
				t.Fatal("incorrect inventory state allowlist", tc.state)
			}
		})
	}
}

func TestPluginsWorkspaceInventoryGatePrecedesFetchAndRendering(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start := strings.Index(script, "  const load =")
	if start < 0 {
		t.Fatal("inventory gate missing")
	}
	end := strings.Index(script[start:], "  const discoverCapacity =")
	if end < 0 {
		t.Fatal("inventory loader boundary missing")
	}
	loader := script[start : start+end]
	gate := `      if (tab === "discover") return loadDiscover(current, signal);
      const installation = await pluginRequest("operation", null, signal);
      if (current !== generation || !pluginsDialog.open) return;
      if (!pluginInventorySafe(installation.operation)) {
        resumeActiveOperation(installation.operation, installGeneration);
        jvNotify(state, "", "Managed content operation is still being verified or recovered. Installed inventory will be available after the operation reaches a verified final state.");
        inventoryTimer = setTimeout(() => recheckBlockedInventory(current), 1500);
        return;
      }`
	check := strings.Index(loader, gate)
	clear := strings.Index(loader, "results.replaceChildren();")
	fetch := strings.Index(loader, "const response = await fetch(globalThis.justVoxelSelectedURL(`/api/plugins/workspace/${tab}")
	render := strings.Index(loader, `payload.plugins.forEach((item) => results.append(renderInstalled(item)))`)
	if clear < 0 || check <= clear || fetch <= check+len(gate) || render <= fetch {
		t.Fatal("Installed/Updates must clear stale cards and check operation before inventory fetch/render; Discover must bypass the check")
	}
	if strings.Count(loader, "await fetch(") != 1 || strings.Count(loader, `pluginRequest("operation"`) != 1 {
		t.Fatal("inventory must not bypass the operation gate")
	}
	for _, forbidden := range []string{"filename", "timestamp", "mtime", "birthtime", "adopt", "manual", "disabled = true"} {
		// Pagination disabling is existing Discover behavior; only inspect the new gate.
		if strings.Contains(gate, forbidden) {
			t.Fatal("inventory gate must use operation state without ownership heuristics or disabling controls", forbidden)
		}
	}
	for _, want := range []string{
		`await globalThis.justVoxelServerSelection(pluginsDialog.querySelector("[data-server-selector-slot]"), true)`,
		`await refreshCurseForgeStatus()`,
		`else if (current === generation) { resetCursors(); load(); }`,
		`pluginsDialog.querySelector("[data-plugins-refresh]").addEventListener("click", refreshWorkspace)`,
		`pluginsDialog.querySelectorAll("[data-plugins-tab]").forEach((button) => button.addEventListener("click"`,
		`setupWorkspaceWindow(pluginsDialog, { onOpen: () => { updateCapacity(false); refreshWorkspace(); resumePluginInstall(); }`,
	} {
		if !strings.Contains(script, want) {
			t.Fatal("inventory gate removed refresh, tabs or install resume", want)
		}
	}
}

func TestPluginsInstalledUnresolvedOperationSurfacesExistingRecovery(t *testing.T) {
	script := pluginWorkspaceScript(t)
	settled := pluginScriptSection(t, script, "  const pluginOperationSettled =", "  const stopPolling =")
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const pollOperation =")
	resume := pluginScriptSection(t, script, "  const resumeActiveOperation =", "  const blockPluginInstall =")
	loader := pluginScriptSection(t, script, "  const load =", "  const discoverCapacity =")
	program := `
const assert = require("node:assert/strict");
class Node {
 constructor(tag="div", textContent="", className="") { Object.assign(this,{tag,textContent,className,children:[]}); }
 append(...nodes) { this.children.push(...nodes); }
 setAttribute() {}
}
const text = (tag,value,className) => new Node(tag,value,className);
const panel = {hidden:true}, panelBody = new Node();
let operationViewID = null, operationIdentity = null, heading = "";
const showPanel = () => { panel.hidden = false; panelBody.children = []; };
const overlayHeader = value => { heading = value; };
const panelAction = (label,click) => Object.assign(text("button",label),{click});
const panelDismiss = (label = "Close", click = closePanel) => panelAction(label, click);
const popupTitle = {set textContent(value) { heading = value; }};
const overlayActions = (...buttons) => panelBody.append(...buttons);
const closePanel = () => { panel.hidden = true; };
const pluginDiagnosticLink = () => {};
const document = {body:{classList:{contains:()=>true}},createElement:tag=>new Node(tag)};
const pluginsDialog = {open:true}, curseForgeSection = {}, pagination = {}, previous = {}, next = {}, form = {};
const syncCurseForgeInfo = () => {}, discoverQuery = () => "", cursor = {};
let tab = "installed", generation = 0, controller = null, installGeneration = 7, installController = null;
let inventoryTimer = null, pollTimer = null, timerID = 0;
const timers = new Map(), setTimeout = (fn,delay) => { timers.set(++timerID,{fn,delay}); return timerID; };
const clearInventoryTimer = () => { timers.delete(inventoryTimer); inventoryTimer = null; };
const state = {textContent:""}, results = {children:["stale inventory"],classList:{toggle(){}},replaceChildren(){this.children=[];}};
const persisted = {operation_id:"persisted-unresolved",operation_type:"plugin_install",state:"needs_attention",status:"Persisted recovery needs verification"};
const requests = [];
const pluginRequest = async route => { requests.push(route); return {operation:persisted}; };
const fetch = () => { throw Error("Unresolved inventory must not be fetched"); };
const recheckBlockedInventory = () => {}, pollOperation = () => {};
` + settled + operation + resume + `
const pluginInventorySafe = pluginOperationSettled;
` + loader + `
(async () => {
 for (const contentKind of ["plugins","mods"]) for (const operationType of ["plugin_install","plugin_remove"]) {
  acceptedServer.content_kind = contentKind;
  persisted.operation_type = operationType; panel.hidden = true; operationViewID = null; requests.length = 0; timers.clear();
  results.children = ["stale inventory"];
  await load();
  assert.deepEqual(requests,["operation"]);
  assert.deepEqual(results.children,[]);
  assert.equal(state.textContent,"Managed content operation is still being verified or recovered. Installed inventory will be available after the operation reaches a verified final state.");
  assert.equal(panel.hidden,false);
  assert.equal(operationViewID,persisted.operation_id);
  assert.equal(heading,"Administrator attention required");
  assert(panelBody.children.some(node=>node.textContent===persisted.status));
  assert(panelBody.children.some(node=>node.textContent==="Re-check recovery" && typeof node.click==="function"));
  assert(panelBody.children.some(node=>node.textContent==="Close" && typeof node.click==="function"));
  assert.equal(timers.size,1);
  assert.equal(timers.get(inventoryTimer).delay,1500);
 }
})().catch(error=>{console.error(error);process.exitCode=1});
`
	if output, err := nodeTestCommand("-e", "globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => acceptedServer.content_kind === \"mods\" ? \"mod\" : \"plugin\"; globalThis.contentPlural = () => acceptedServer.content_kind;\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("Installed persisted recovery: %v\n%s", err, output)
	}
}

func TestPluginsWorkspaceVMCorrectionHeaderButtonsAndBackdrop(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start, end := strings.Index(script, "// Plugin workspace."), strings.Index(script, "// Bookmarked standalone pages")
	if start < 0 || end <= start {
		t.Fatal("plugin workspace missing")
	}
	script = script[start:end]
	between := func(first, next string) string {
		t.Helper()
		a, b := strings.Index(script, first), strings.Index(script, next)
		if a < 0 || b <= a {
			t.Fatal("section missing", first, next)
		}
		return script[a:b]
	}
	header := between("  const overlayHeader =", "  const overlaySection =")
	for _, want := range []string{`projectID, action = null`, `identity.append(identityTile(name, projectID, iconURL, source));`, `if (action) identity.append(action);`, `header.append(identity);`} {
		if !strings.Contains(header, want) {
			t.Fatal("shared top identity action missing", want)
		}
	}
	if strings.Index(header, `if (action)`) >= strings.Index(header, `header.append(identity)`) || strings.Index(header, `header.append(identity)`) >= strings.Index(header, `if (description)`) {
		t.Fatal("identity action must precede description and badges")
	}
	info := between("    const renderInfo =", "    // Publisher data uses textContent")
	if strings.Contains(info, `panelAction("Install"`) || strings.Contains(info, `applyPlugin(`) {
		t.Fatal("read-only information exposes Install")
	}
	for _, want := range []string{`showPanel(project.title)`, `renderInfo();`, `overlayActions(panelDismiss())`} {
		if !strings.Contains(info, want) {
			t.Fatal("read-only view missing", want)
		}
	}
	panel := between("  let operationIdentity =", "  const pluginAction =")
	for _, want := range []string{`jvOpenPopup(panel)`, `button.dataset.popupDismiss = ""`, `returnFocus?.isConnected`, `returnFocus.focus()`} {
		if !strings.Contains(panel, want) {
			t.Fatal("shared popup state or focus missing", want)
		}
	}
	if !strings.Contains(script, "showPanel(`Info for ${name}`)") || strings.Contains(script, `overlayDismissible`) {
		t.Fatal("passive information must use shared popup dismissal")
	}
	review := between("  const reviewPlugin =", "  const resumePluginInstall =")
	for _, want := range []string{`overlayActions(panelDismiss())`, `overlayActions(panelDismiss("Cancel"), install)`} {
		if !strings.Contains(review, want) {
			t.Fatal("review preparation and review need a real dismissal action", want)
		}
	}
	apply := between("  const applyPlugin =", "  const readableSize =")
	if !strings.Contains(apply, `showPanel();`) || strings.Contains(apply, `panelDismiss(`) {
		t.Fatal("submission must remain protected from user dismissal")
	}
	rawCSS, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(rawCSS)
	for _, want := range []string{
		`.workspace-window :is(.workspace-header-refresh,.workspace-header-close){height:31px;min-height:31px;`,
		`.workspace-window .workspace-header-close{width:31px;padding:0;font-size:inherit}`,
		`:where(.workspace-window) :is(button,.button-link){padding:.5rem .75rem;border-radius:8px;line-height:1.25}`,
		`.jv-popup .jv-popup-heading h2 {`,
		`.jv-popup .jv-popup-actions {`,
		`.plugins-pagination button{flex:none;margin:0}`,
		`.plugins-search button{flex:none;margin:0}`,
	} {
		if !strings.Contains(css, want) {
			t.Fatal("unified plugin geometry missing", want)
		}
	}
	for _, rule := range strings.Split(css, "}") {
		selector, declarations, ok := strings.Cut(rule, "{")
		if !ok || !strings.Contains(selector, ".plugins-") || !strings.Contains(selector, "button") {
			continue
		}
		if strings.Contains(declarations, "height:36px") || strings.Contains(declarations, "height:42px") {
			t.Fatal("Plugins button height override remains", rule)
		}
	}
	// Static toolbar buttons and dynamically created actions all use the same
	// button selector; cards and filters remain different element types.
	rawHeader, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<button class="system-monitor-header-button workspace-header-refresh" type="button" data-plugins-refresh`,
		`<button class="system-monitor-header-button workspace-header-close" type="button" data-plugins-close`,
		`<button type="button" data-plugins-tab="discover"`,
		`<button type="button" data-plugins-tab="installed"`,
		`<button type="button" data-plugins-previous`,
		`<button type="button" data-plugins-next`,
	} {
		if !strings.Contains(string(rawHeader), want) {
			t.Fatal("Plugins toolbar must use actual buttons covered by the shared rule", want)
		}
	}
	for _, want := range []string{
		`const button = text("button", label, secondary ? "secondary" : "");`,
		`panelAction("Install"`, `const button = panelAction(label, action, secondary);`, `panelDismiss("Done"`,
		`panelAction("View in Installed"`,
		`panelAction("Re-check recovery"`,
		`const card = document.createElement("article");`,
	} {
		if !strings.Contains(script, want) {
			t.Fatal("Plugins actions must share button geometry while cards remain articles", want)
		}
	}
	for _, want := range []string{
		`.plugins-result-card{display:flex;flex-direction:column;height:var(--plugins-card-height);`,
		`.plugins-filter input{appearance:none;position:relative;flex:none;width:28px;height:16px;`,
		`.plugins-search-field input{width:100%;margin-bottom:0}`,
	} {
		if !strings.Contains(css, want) {
			t.Fatal("card and input geometry must remain independent of button sizing", want)
		}
	}
}

func pluginWorkspaceScript(t *testing.T) string {
	t.Helper()
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	a, b := strings.Index(s, "// Plugin workspace."), strings.Index(s, "// Bookmarked standalone pages")
	if a < 0 || b <= a {
		t.Fatal("plugin workspace missing")
	}
	return s[a:b]
}

func pluginScriptSection(t *testing.T, script, first, next string) string {
	t.Helper()
	a, b := strings.Index(script, first), strings.Index(script, next)
	if a < 0 || b <= a {
		t.Fatal("plugin section missing", first, next)
	}
	return script[a:b]
}

func TestPluginsWorkspaceApprovedLiveSearchAndSharedTabs(t *testing.T) {
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(header), `<button type="submit">Search</button>`) {
		t.Fatal("visible Search button remains")
	}
	raw, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(raw)
	shared := `.workspace-window :is(.minecraft-workspace-tabs,.system-workspace-tabs,.migration-workspace-tabs,.version-workspace-tabs,.plugins-workspace-tabs) button{min-height:34px;padding:.38rem .7rem;border-radius:8px;font-size:.86rem}`
	if !strings.Contains(css, shared) {
		t.Fatal("Plugins tabs must use the existing shared geometry")
	}
	if strings.Contains(css, `.workspace-window.plugins-workspace-dialog button{`) {
		t.Fatal("Plugins-wide button override remains")
	}
	script := pluginWorkspaceScript(t)
	input := pluginScriptSection(t, script, `  form.elements.q.addEventListener("input"`, `  form.addEventListener("submit"`)
	for _, want := range []string{`clearSearchTimer()`, `++generation`, `controller?.abort()`, `resetCursors()`, `searchTimer = setTimeout(() => { searchTimer = null; load(); }, 250)`} {
		if !strings.Contains(input, want) {
			t.Fatal("live debounced search missing", want)
		}
	}
	submit := pluginScriptSection(t, script, `  form.addEventListener("submit"`, `  previous.addEventListener`)
	if !strings.Contains(submit, `event.preventDefault(); clearSearchTimer(); resetCursors(); load();`) {
		t.Fatal("form submit/Enter must load immediately")
	}
	if !strings.Contains(submit, `"change", () => { clearSearchTimer(); resetCursors(); load(); }`) {
		t.Fatal("filters must reload immediately")
	}
	workspace := pluginScriptSection(t, script, "  const workspaceWindow = setupWorkspaceWindow(pluginsDialog,", `  pluginsOpen.addEventListener`)
	close := pluginScriptSection(t, workspace, `onClose: () => {`, `} });`)
	for _, want := range []string{`dismissCurseForgeNotice()`, `curseForgeSwitch.checked = false`, `syncCurseForgeInfo()`, `clearTimeout(capacityTimer)`, `clearSearchTimer()`, `clearInventoryTimer()`, `++generation`, `controller?.abort()`, `resetCursors()`, `closePanel()`} {
		if !strings.Contains(close, want) {
			t.Fatal("workspace close cleanup missing", want)
		}
	}
	dismiss := pluginScriptSection(t, script, "  const dismissCurseForgeNotice =", "  const syncCurseForgeInfo =")
	for _, want := range []string{`clearTimeout(curseForgeNoticeTimer)`, `curseForgeNoticeTimer = null`, `curseForgeNotice.hidden = true`} {
		if !strings.Contains(dismiss, want) {
			t.Fatal("CurseForge notice dismiss cleanup missing", want)
		}
	}
}

func TestPluginsWorkspaceStableOperationIdentity(t *testing.T) {
	script := pluginWorkspaceScript(t)
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const pollOperation =")
	for _, want := range []string{`const sameOperation = !panel.hidden && operationViewID === operation.operation_id`, "showPanel(lifecycle ? \"Plugin management\" : \"Installation\", sameOperation)", `if (!sameOperation) {`, `operationViewID = operation.operation_id`} {
		if !strings.Contains(operation, want) {
			t.Fatal("operation identity lifecycle missing", want)
		}
	}
	header := strings.Index(operation, "overlayHeader(")
	guard := strings.Index(operation, "if (!sameOperation) {")
	end := strings.Index(operation[guard:], "} else") + guard
	if header < guard || header >= end || strings.Count(operation, "overlayHeader(") != 1 {
		t.Fatal("operation header must be created only for a new identity view")
	}
	panel := pluginScriptSection(t, script, "  const showPanel =", "  const panelAction =")
	if !strings.Contains(panel, `Array.from(panelBody.children).slice(1).forEach((node) => node.remove())`) || !strings.Contains(panel, `if (preserveIdentity) {`) {
		t.Fatal("polling must preserve the header and logo")
	}
	close := pluginScriptSection(t, script, "  const closePanel =", "  const showPanel =")
	if !strings.Contains(panel, `operationViewID = null;`) || !strings.Contains(close, `panel.hidden = true;`) || !strings.Contains(close, `operationViewID = null;`) {
		t.Fatal("new operations and reopened views must replace identity")
	}
}

func TestPluginsWorkspaceOperationGatesAndInventoryRecheck(t *testing.T) {
	script := pluginWorkspaceScript(t)
	for _, area := range []struct{ first, next, request string }{
		{"  const reviewPlugin =", "  const resumePluginInstall =", `pluginRequest("install/plan"`},
		{"  const applyPlugin =", "  const readableSize =", `pluginRequest("install"`},
	} {
		section := pluginScriptSection(t, script, area.first, area.next)
		guard := strings.Index(section, `if (await blockPluginInstall(current)) return;`)
		if guard < 0 || strings.Index(section, area.request) <= guard {
			t.Fatal("active operation gate must precede request", area.request)
		}
	}
	resume := pluginScriptSection(t, script, "  const resumePluginInstall =", `  const pluginInventorySafe`)
	if !strings.Contains(resume, `pluginOperationSettled(payload.operation)`) {
		t.Fatal("opening Plugins must skip settled operations")
	}
	recheck := pluginScriptSection(t, script, "  const recheckBlockedInventory =", "  const load =")
	for _, want := range []string{`inventoryTimer = null`, `!pluginsDialog.open || tab === "discover" || current !== generation`, `pluginRequest("operation", null, controller.signal)`, `if (pluginInventorySafe(payload.operation)) { load(); return; }`, `inventoryTimer = setTimeout(() => recheckBlockedInventory(current), 1500)`} {
		if !strings.Contains(recheck, want) {
			t.Fatal("automatic safe inventory return missing", want)
		}
	}
	loader := pluginScriptSection(t, script, "  const discoverQuery =", "  const discoverCapacity =")
	if !strings.Contains(loader, `clearInventoryTimer();`) {
		t.Fatal("safe inventory load must clear its timer")
	}
	tabs := pluginScriptSection(t, script, `  pluginsDialog.querySelectorAll("[data-plugins-tab]").forEach((button) => button.addEventListener`, `  form.elements.q.addEventListener`)
	if !strings.Contains(tabs, `clearInventoryTimer();`) {
		t.Fatal("switching tabs must clear inventory timer")
	}
}

// Execute the production gate/resume/recheck functions with controlled requests.
// These checks establish frontend behavior, not real-VM visual acceptance.
func TestPluginsWorkspaceOperationGateBehavior(t *testing.T) {
	script := pluginWorkspaceScript(t)
	settled := pluginScriptSection(t, script, "  const pluginOperationSettled =", "  const stopPolling =")
	gates := pluginScriptSection(t, script, "  const resumeActiveOperation =", "  const readableSize =")
	review := pluginScriptSection(t, script, "  const reviewPlugin =", "  const resumePluginInstall =")
	resume := pluginScriptSection(t, script, "  const resumePluginInstall =", `  const pluginInventorySafe`)
	inventory := pluginScriptSection(t, script, "  const pluginInventorySafe =", "  const load =")
	program := `
const assert = require("node:assert/strict");
let operation = null, requests = [], shown = [], installGeneration = 0, installController = null, pollTimer = null, operationIdentity = null;
let generation = 1, tab = "installed", inventoryTimer = null, controller = new AbortController(), loads = 0, timers = new Map(), timerID = 0;
const setTimeout = (fn, delay) => { timers.set(++timerID, {fn, delay}); return timerID; };
const clearTimeout = (id) => timers.delete(id);
const pluginsDialog = {open:true}, panel = {hidden:true}, panelBody = {append(){}}, state = {textContent:""};
const text = () => ({}), overlayActions = () => {}, overlayHeader = () => {}, panelAction = () => ({}), panelDismiss = () => ({}), showPanel = () => {};
const closePanel = () => {}, panelError = () => {}, pollOperation = () => {}, load = () => { clearInventoryTimer(); loads++; };
const stopPolling = () => { clearTimeout(pollTimer); installController?.abort(); ++installGeneration; };
const clearInventoryTimer = () => { clearTimeout(inventoryTimer); inventoryTimer = null; };
const showOperation = (op) => { shown.push(op.state); panel.hidden = false; return ["succeeded","rolled_back","resolved","needs_attention"].includes(op.state); };
const pluginRequest = async (route) => { requests.push(route); if (route !== "operation") throw new Error("stop after authorized request"); return {operation}; };
` + settled + gates + review + resume + inventory + `
(async () => {
 for (const state of [null,"succeeded","rolled_back","resolved","queued","validating","running","verifying","rolling_back","needs_attention","unknown",""]) {
  operation = state === null ? null : {operation_id:"current", state};
  const safe = state === null || ["succeeded","rolled_back","resolved"].includes(state);
  assert.equal(pluginOperationSettled(operation), safe);
  for (const invoke of [() => reviewPlugin("root","release"), () => applyPlugin({project_id:"root",version_id:"release"})]) {
   requests = []; shown = []; timers.clear(); panel.hidden = true;
   await invoke();
   assert.equal(requests[0], "operation");
   assert.equal(requests.length, safe ? 2 : 1);
   if (safe) assert(["install/plan","install"].includes(requests[1]));
   assert.deepEqual(shown, safe ? [] : [state]);
  }
  requests = []; shown = []; timers.clear(); panel.hidden = true;
  await resumePluginInstall();
  assert.deepEqual(shown, safe ? [] : [state]);
  if (state === "needs_attention") assert.equal(timers.size, 0);
 }
 for (const inventoryTab of ["installed"]) {
  tab = inventoryTab; pluginsDialog.open = true; operation = {state:"needs_attention"}; requests = []; timers.clear(); loads = 0;
  await recheckBlockedInventory(generation);
  assert.deepEqual(requests, ["operation"]); assert.equal(loads, 0); assert.equal(timers.size, 1);
  const timer = timers.get(inventoryTimer); timers.delete(inventoryTimer);
  operation = {state:"resolved"}; await timer.fn();
  assert.equal(loads, 1); assert.equal(timers.size, 0); assert.equal(inventoryTimer, null);
 }
 for (const closed of [false,true]) {
  requests = []; timers.clear(); pluginsDialog.open = !closed; tab = closed ? "installed" : "discover";
  await recheckBlockedInventory(generation);
  assert.equal(requests.length, 0); assert.equal(timers.size, 0);
 }
})().catch((error) => { console.error(error); process.exitCode = 1; });
`
	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("operation gates: %v\n%s", err, output)
	}
}

func TestPluginsWorkspaceOperationKeepsLogoDOM(t *testing.T) {
	script := pluginWorkspaceScript(t)
	panel := pluginScriptSection(t, script, "  const showPanel =", "  const panelAction =")
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const pollOperation =")
	program := `
const assert = require("node:assert/strict");
class Node {
 constructor(tag = "div") { this.tag = tag; this.children = []; this.dataset = {}; this.hidden = false; this.textContent = ""; this.isConnected = true; this.classList = {add() {}}; }
 get lastElementChild() { return this.children.at(-1); }
 append(...nodes) { for (const node of nodes) { node.parent = this; this.children.push(node); } }
 replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
 remove() { this.parent.children = this.parent.children.filter((node) => node !== this); }
 setAttribute() {} focus() {} contains() { return false; }
 querySelector() { return this.children[0].children[0]; }
 querySelectorAll() { return []; }
}
const document = {activeElement:null, createElement: (tag) => new Node(tag)};
const queueMicrotask = () => {};
const panel = new Node(), panelBody = new Node(), panelFooter = new Node(), popupTitle = new Node("h2"), workspaceShell = {}, pluginsDialog = {querySelector: () => null};
const jvOpenPopup = dialog => { dialog.open = true; };
panel.hidden = true;
let returnFocus = null, operationViewID = null, operationIdentity = null, headerCount = 0;
const text = (tag, value) => { const node = new Node(tag); node.textContent = value; return node; };
const overlayHeader = (name) => { const header = new Node("header"), title = text("h3",name), logo = new Node("img"); header.append(title,logo); panelBody.append(header); headerCount++; };
const overlayActions = (...buttons) => { panelFooter.replaceChildren(...buttons); return panelFooter; };
const panelAction = (label, click) => Object.assign(text("button",label), {click});
const panelDismiss = (label = "Close") => Object.assign(panelAction(label), {popupDismiss: true});
let closed = 0;
const closePanel = () => { closed++; }, load = () => {};
` + panel + operation + `
for (const operation_type of ["plugin_install","plugin_enable","plugin_disable","plugin_remove"]) {
panel.hidden = true; headerCount = 0; operationViewID = null;
const op = {operation_type,operation_id:"one",state:"running",stage:"backup",status:"Backing up"};
showOperation(op);
const close = panelFooter.children.find(node => node.textContent === "Close");
assert.equal(close.popupDismiss, undefined, "the active operation can only be left through explicit Close");
const previous = closed;
close.click();
assert.equal(closed, previous + 1);
const header = panelBody.children[0], image = header.children[1];
for (const stage of ["installing","restarting","verifying"]) {
 showOperation({...op,stage,status:stage});
 assert.equal(panelBody.children[0],header); assert.equal(panelBody.children[0].children[1],image);
}
showOperation({...op,state:"succeeded",status:"Verified"});
assert.equal(headerCount,1); assert.equal(panelBody.children[0],header);
showOperation({...op,operation_id:"two"});
assert.equal(headerCount,2); assert.notEqual(panelBody.children[0],header);
panel.hidden = true; showOperation({...op,operation_id:"two"});
assert.equal(headerCount,3);
}
`
	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("operation DOM lifecycle: %v\n%s", err, output)
	}
}

func TestPluginsWorkspaceLiveSearchBehavior(t *testing.T) {
	script := pluginWorkspaceScript(t)
	events := pluginScriptSection(t, script, `  form.elements.q.addEventListener("input"`, `  previous.addEventListener`)
	program := `
const assert = require("node:assert/strict");
const events = {}, formEvents = {}, filterEvents = [];
const form = {elements:{q:{addEventListener:(event,handler) => events[event] = handler}},addEventListener:(event,handler) => formEvents[event] = handler,querySelectorAll:() => [0,1,2,3].map((index) => ({addEventListener:(event,handler) => filterEvents[index] = handler}))};
let generation = 0, aborts = 0, resets = 0, loads = 0, searchTimer = null, timerID = 0;
const controller = {abort:() => aborts++}, previous = {}, next = {}, pageLabel = {};
const pluginsDialog = {querySelector:() => pageLabel}, resetCursors = () => resets++, load = () => loads++;
const timers = new Map(), setTimeout = (fn,delay) => { timers.set(++timerID,{fn,delay}); return timerID; }, clearTimeout = (id) => timers.delete(id);
const clearSearchTimer = () => { clearTimeout(searchTimer); searchTimer = null; };
const state = {}, clearDiscoverPage = () => {};
` + events + `
events.input(); events.input(); events.input();
assert.equal(aborts,3); assert.equal(generation,3); assert.equal(resets,3); assert.equal(loads,0); assert.equal(timers.size,1);
assert.equal(timers.get(searchTimer).delay,250);
const timer = timers.get(searchTimer); timers.delete(searchTimer); timer.fn(); assert.equal(loads,1);
events.input(); let prevented = false;
formEvents.submit({preventDefault:() => prevented = true});
assert(prevented); assert.equal(timers.size,0); assert.equal(loads,2);
for (const filter of filterEvents) { events.input(); filter(); assert.equal(timers.size,0); }
assert.equal(loads,6);
`
	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("live plugin search: %v\n%s", err, output)
	}
}

func TestPluginWorkspaceApprovedPolish(t *testing.T) {
	script := pluginWorkspaceScript(t)
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(header), `data-plugins-tab="updates"`) || strings.Contains(script, `tab === "updates"`) || strings.Contains(script, `"Install another plugin"`) {
		t.Fatal("removed workspace actions remain")
	}
	if !strings.Contains(string(header), `data-plugins-tab="discover"`) || !strings.Contains(string(header), `data-plugins-tab="installed"`) {
		t.Fatal("supported tabs missing")
	}
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const pollOperation =")
	success := pluginScriptSection(t, operation, "    if (success) {", "    if (attention) {")
	if strings.Count(success, "panelAction(") != 1 || strings.Count(success, "panelDismiss(") != 1 || !strings.Contains(success, `panelAction("View in Installed"`) || !strings.Contains(success, `}, true), panelDismiss("Done", () => { closePanel(); load(); }, false));`) || !strings.Contains(success, `pluginsDialog.querySelector('[data-plugins-tab="installed"]').click()`) {
		t.Fatal("success must offer secondary Installed and primary refreshing Done")
	}
	inventory := pluginScriptSection(t, script, "  const renderInstalled =", "  // Review, progress")
	for _, want := range []string{`plugin.update_status?.startsWith("Update available")`, `if (updateAvailable) summary = plugin.update_status;`, `if (attention) summary = "Needs attention"`, `status.classList.add("is-attention")`, `}, projectID, undefined, plugin.source || "Modrinth")`} {
		if !strings.Contains(inventory, want) {
			t.Fatal("Installed status/fallback lost", want)
		}
	}
	project := pluginScriptSection(t, script, "  const renderProject =", "  const renderInstalled =")
	for _, want := range []string{`iconProjectID, project.icon_url`, `iconProjectID, project.installed && !managed ? installedStatus() : null, project.icon_url`} {
		if !strings.Contains(project, want) {
			t.Fatal("Discover must supply validated search icon", want)
		}
	}
	review := pluginScriptSection(t, script, "  const reviewPlugin =", "  const resumePluginInstall =")
	for _, want := range []string{`project?.project_id === plan.project_id && project?.source === plan.source ? project.icon_url || "" : undefined`, `This loader mod cannot be installed into a plugin server. Select a compatible mod-loader server.`} {
		if !strings.Contains(review, want) {
			t.Fatal("Discover review explanation/icon missing", want)
		}
	}
}

func TestPluginsWorkspaceIconSearchURLValidationAndForwarding(t *testing.T) {
	client := &fakePluginsWorkspaceAPI{}
	client.role = "administrator"
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	const good = "https://cdn.modrinth.com/data/root/icon.png"
	request := func(query url.Values) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?"+query.Encode(), ""))
		return rr
	}
	for _, raw := range []string{"", "http://cdn.modrinth.com/data/root/icon.png", "https://evil.example/data/root/icon.png", "https://cdn.modrinth.com/data/other/icon.png", "https://user@cdn.modrinth.com/data/root/icon.png", good + "?x=1", good + "?", good + "#x", good + "#", "https://cdn.modrinth.com/data/root/" + strings.Repeat("a", 2048) + ".png"} {
		if rr := request(url.Values{"project_id": {"root"}, "icon_url": {raw}}); rr.Code != 400 {
			t.Fatalf("unsafe icon accepted %q: %d", raw, rr.Code)
		}
	}
	for _, query := range []url.Values{
		{"project_id": {"root"}, "icon_url": {good, good}},
		{"project_id": {"root", "root"}, "icon_url": {good}},
		{"project_id": {"root"}, "icon_url": {good}, "unknown": {"x"}},
	} {
		if rr := request(query); rr.Code != 400 {
			t.Fatalf("unsafe query accepted: %d", rr.Code)
		}
	}
	if client.iconCalls != 0 {
		t.Fatal("unsafe icon forwarded to Agent")
	}
	if rr := request(url.Values{"project_id": {"root"}, "icon_url": {good}}); rr.Code != 200 || client.iconURL != good || client.iconProjectID != "root" || client.iconCalls != 1 {
		t.Fatal("validated Discover icon not forwarded")
	}
	client.iconURL = ""
	if rr := request(url.Values{"project_id": {"root"}}); rr.Code != 200 || client.iconURL != "" || client.iconCalls != 2 {
		t.Fatal("Installed project-only fallback broken")
	}
}

func TestPluginWorkspaceLoaderReviewRejectionIsForwardedWithoutInstall(t *testing.T) {
	message := "This loader mod cannot be installed into a plugin server. Select a compatible mod-loader server."
	client := &fakePluginsInstallAPI{planError: &api.ResponseError{StatusCode: http.StatusConflict, Message: message}}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install/plan", "csrf=csrf-token&project_id=root&version_id=release"))
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), message) || client.plans != 1 || client.installs != 0 || client.operations != 0 {
		t.Fatal("loader rejection lost or started mutation")
	}
}

func TestPluginIdentityTileUsesSameOriginForSearchAndInstalled(t *testing.T) {
	script := pluginWorkspaceScript(t)
	helper := pluginScriptSection(t, script, "  const identityTile =", "  const overlayHeader =")
	program := `
const assert = require("node:assert/strict");
const text = () => ({dataset:{}, setAttribute(){}, append(image){this.image=image;}, classList:{add(){},remove(){}}});
const document = {createElement:()=>({addEventListener(){}})};
` + helper + `
const icon = "https://cdn.modrinth.com/data/root/icon.png";
const discover = identityTile("Example", "root", icon);
const installed = identityTile("Example", "root");
for (const tile of [discover, installed]) {
 const url = new URL(tile.image.src, "https://appliance.example");
 assert.equal(url.origin, "https://appliance.example");
 assert.equal(url.pathname, "/api/plugins/workspace/icon");
 assert.equal(url.searchParams.get("project_id"), "root");
}
assert.equal(new URL(discover.image.src, "https://appliance.example").searchParams.get("icon_url"), icon);
assert.equal(new URL(installed.image.src, "https://appliance.example").searchParams.has("icon_url"), false);
assert.equal(identityTile("Manual", undefined).image, undefined);
assert.equal(new URL(identityTile("No search icon", "root", "").image.src, "https://appliance.example").searchParams.has("icon_url"), false);
`
	if output, err := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("same-origin icon delivery: %v\n%s", err, output)
	}
}

func TestPluginsWorkspaceVerifiedRasterBoundary(t *testing.T) {
	for _, tc := range []struct {
		kind, data string
		want       int
	}{
		{"image/bmp", "BMfixture", 200},
		{"image/gif", "GIF89afixture", 200},
		{"image/svg+xml", "<svg/>", 502},
		{"image/png", "<svg/>", 502},
		{"image/gif", `<?xml version="1.0"?><svg/>`, 502},
		{"image/x-rgb", "\x01\xda", 502},
	} {
		t.Run(tc.kind+tc.data, func(t *testing.T) {
			client := &fakePluginsWorkspaceAPI{iconResult: &api.PluginIcon{ContentType: tc.kind, Data: []byte(tc.data)}}
			client.role = "administrator"
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?project_id=root", ""))
			if rr.Code != tc.want || rr.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatal("unsafe icon boundary", rr.Code)
			}
			if tc.want == 200 && (rr.Header().Get("Content-Type") != tc.kind || rr.Body.String() != tc.data) {
				t.Fatal("verified image changed")
			}
		})
	}
}

func TestPluginsWorkspaceDocumentedIconExtensions(t *testing.T) {
	for _, extension := range []string{"png", "jpg", "jpeg", "bmp", "gif", "webp", "svg", "svgz", "rgb"} {
		if _, err := pluginIconURL("https://cdn.modrinth.com/data/root/icon."+extension, "root"); err != nil {
			t.Fatal(extension, err)
		}
	}
	for _, extension := range []string{"xml", "exe", "PNG"} {
		if _, err := pluginIconURL("https://cdn.modrinth.com/data/root/icon."+extension, "root"); err == nil {
			t.Fatal("unexpected extension", extension)
		}
	}
}

func TestPluginIdentityTileBoundedFallbackBehavior(t *testing.T) {
	helper := pluginScriptSection(t, pluginWorkspaceScript(t), "  const identityTile =", "  const overlayHeader =")
	program := `
const assert = require("node:assert/strict");
const text = (tag,value) => ({textContent:value,dataset:{},setAttribute(){},append(image){this.image=image;image.parent=this;},classList:{values:new Set(),add(v){this.values.add(v);},remove(v){this.values.delete(v);},contains(v){return this.values.has(v);}}});
const document = {createElement:()=>({requests:[],listeners:{},removed:false,addEventListener(name,fn){this.listeners[name]=fn;},set src(value){this.requests.push(value);this.source=value;},get src(){return this.source;},remove(){this.removed=true;},emit(name){this.listeners[name]();}})};
` + helper + `
const icon = "https://cdn.modrinth.com/data/root/icon.png";
const query = (image,index=0) => {
 const url = new URL(image.requests[index],"https://appliance.example");
 assert.equal(url.origin,"https://appliance.example");
 assert.equal(url.pathname,"/api/plugins/workspace/icon");
 assert.equal(url.searchParams.get("project_id"),"root");
 return url.searchParams;
};
const first = identityTile("Example","root",icon), image = first.image;
assert.equal(first.textContent,"EX"); assert.equal(image.hidden,true);
assert.equal(query(image).get("icon_url"),icon);
image.emit("error");
assert.equal(image.requests.length,2); assert.equal(query(image,1).has("icon_url"),false);
assert.equal(image.hidden,true); assert.equal(first.classList.contains("has-logo"),false);
image.emit("error"); assert.equal(image.removed,true); assert.equal(first.textContent,"EX");
for(let i=0;i<10;i++) image.emit("error");
assert.equal(image.requests.length,2); assert.equal(first.classList.contains("has-logo"),false);
for (const value of ["",undefined]) {
 const tile = identityTile("Example","root",value), img = tile.image;
 assert.equal(query(img).has("icon_url"),false); assert.equal(img.requests.length,1);
 img.emit("error"); assert.equal(img.removed,true); img.emit("error"); assert.equal(img.requests.length,1);
}
const success = identityTile("Example","root",icon), loaded = success.image;
loaded.emit("load"); assert.equal(loaded.hidden,false); assert.equal(success.classList.contains("has-logo"),true);
assert.equal(loaded.requests.length,1); loaded.emit("error"); assert.equal(loaded.requests.length,1);
const fallback = identityTile("Example","root",icon), retried = fallback.image;
retried.emit("error"); retried.emit("load");
assert.equal(retried.requests.length,2); assert.equal(retried.hidden,false);
assert.equal(fallback.classList.contains("has-logo"),true); assert.equal(retried.removed,false);
const hangarTile=identityTile("Hangar","123","https://evil.example/icon.png","Hangar"), hangarImage=hangarTile.image;
const hangarURL=new URL(hangarImage.src,"https://appliance.example");assert.equal(hangarURL.searchParams.get("source"),"Hangar");assert.equal(hangarURL.searchParams.get("project_id"),"123");assert(!hangarURL.searchParams.has("icon_url"));
hangarImage.emit("error");assert.equal(hangarImage.removed,true);assert.equal(hangarTile.textContent,"HA");assert.equal(hangarImage.requests.length,1);assert(!hangarTile.classList.contains("has-logo"));

const curseForgeTile = identityTile("CurseForge example", "123", "https://media.forgecdn.net/avatars/123/456/icon.png", "CurseForge");
const curseForgeImage = curseForgeTile.image;
assert(curseForgeImage, "CurseForge catalog logo must create an image");
assert.equal(curseForgeTile.textContent, "CU");
assert.equal(curseForgeImage.hidden, true);
assert.equal(curseForgeImage.requests.length, 1);
const curseForgeURL = new URL(curseForgeImage.src, "https://appliance.example");
assert.equal(curseForgeURL.origin, "https://appliance.example");
assert.equal(curseForgeURL.pathname, "/api/plugins/workspace/icon");
assert.equal(curseForgeURL.searchParams.get("source"), "CurseForge");
assert.equal(curseForgeURL.searchParams.get("project_id"), "123");
assert.equal(curseForgeURL.searchParams.has("icon_url"), false);
assert.equal([...curseForgeURL.searchParams].length, 2);
curseForgeImage.emit("error");
assert.equal(curseForgeImage.removed, true);
assert.equal(curseForgeImage.hidden, true);
assert.equal(curseForgeTile.textContent, "CU");
assert.equal(curseForgeTile.classList.contains("has-logo"), false);
curseForgeImage.emit("error");
assert.equal(curseForgeImage.requests.length, 1, "source-only failure must not retry");
for (const missingLogo of ["", undefined]) {
 const tile = identityTile("CurseForge example", "123", missingLogo, "CurseForge");
 assert.equal(tile.textContent, "CU");
 const image = tile.image;
 assert(image, "CurseForge project identity must request an image without a catalog logo");
 const url = new URL(image.src, "https://appliance.example");
 assert.equal(url.origin, "https://appliance.example");
 assert.equal(url.pathname, "/api/plugins/workspace/icon");
 assert.equal(url.searchParams.get("source"), "CurseForge");
 assert.equal(url.searchParams.get("project_id"), "123");
 assert.equal(url.searchParams.has("icon_url"), false);
 assert.equal([...url.searchParams].length, 2);
 assert.equal(image.requests.length, 1);
 image.emit("error");
 assert.equal(image.removed, true);
 assert.equal(image.hidden, true);
 assert.equal(tile.textContent, "CU");
 assert.equal(tile.classList.contains("has-logo"), false);
 for (let i = 0; i < 10; i++) image.emit("error");
 assert.equal(image.requests.length, 1, "metadata failure must not retry");
}

assert.equal(identityTile("Manual",undefined).image,undefined);
`
	if output, err := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("icon fallback: %v\n%s", err, output)
	}
}

func TestPluginsWorkspaceCardSelectionLifecycle(t *testing.T) {
	script := pluginWorkspaceScript(t)
	card := pluginScriptSection(t, script, "  const interactiveCard =", "  const addInfo =")
	close := pluginScriptSection(t, script, "  const closePanel =", "  const showPanel =")
	program := `
const assert = require("node:assert/strict");
class Card {
 constructor(){this.attrs={};this.events={};this.heading={};this.classList={values:new Set(),toggle(v,on){if(on)this.values.add(v);else this.values.delete(v);},remove(v){this.values.delete(v);},contains(v){return this.values.has(v);}};}
 setAttribute(k,v){this.attrs[k]=v;} addEventListener(k,v){this.events[k]=v;}
 querySelector(s){return s==="h3"?this.heading:null;} insertBefore(){} focus(){}
}
const cards=[new Card(),new Card()],results={querySelectorAll:()=>cards};
const document={createElement:()=>({append(){}})},identityTile=()=>({});
let activations=0,stops=0,operationViewID="one",returnFocus=null;
const panel={hidden:false,dataset:{},classList:{contains:()=>false}},workspaceShell={inert:true},pluginsDialog={querySelector:()=>null};
const stopPolling=()=>{stops++;};
const panelFooter={replaceChildren(){}}, panelBody={replaceChildren(){}};
` + card + close + `
for(const c of cards) {interactiveCard(c,"Example",()=>{activations++;});assert.equal(c.attrs["aria-pressed"],"false");assert.equal(c.classList.contains("is-selected"),false);}
cards[0].events.click(); assert.equal(cards[0].classList.contains("is-selected"),true); assert.equal(cards[0].attrs["aria-pressed"],"true");
cards[1].events.keydown({key:"Enter",preventDefault(){}});
assert.equal(activations,2); assert.equal(cards[0].classList.contains("is-selected"),false);assert.equal(cards[1].classList.contains("is-selected"),true);
closePanel(); assert.equal(panel.hidden,true);assert.equal(workspaceShell.inert,false);
for(const c of cards){assert.equal(c.classList.contains("is-selected"),false);assert.equal(c.attrs["aria-pressed"],"false");}
`
	if output, err := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("selection lifecycle: %v\n%s", err, output)
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	selected := `.plugins-result-card.is-selected{border-color:var(--jv-success);background:color-mix(in srgb,var(--jv-success) 18%,var(--jv-surface-sunken))}`
	hover := `@media(hover:hover) and (pointer:fine){` + strings.Replace(selected, ".is-selected", ":hover", 1) + `}`
	for _, want := range []string{selected, hover, `.plugins-result-card:focus-visible{outline:2px solid var(--jv-success);outline-offset:-3px}`} {
		if !strings.Contains(string(css), want) {
			t.Fatal("protected card visual missing", want)
		}
	}
	discover := pluginScriptSection(t, script, "  const renderProject =", "  const renderInstalled =")
	installed := pluginScriptSection(t, script, "  const renderInstalled =", "  // Review, progress")
	info := pluginScriptSection(t, script, "  const addInfo =", "  const infoRows =")
	if !strings.Contains(discover, "interactiveCard(card,") || !strings.Contains(installed, "addInfo(card,") || !strings.Contains(info, "interactiveCard(card,") {
		t.Fatal("cards do not share interaction")
	}
}

func TestManagedPluginLifecycleUIContract(t *testing.T) {
	raw, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	start := strings.Index(script, "  const renderInstalled =")
	end := strings.Index(script, "  // Review, progress")
	inventory := script[start:end]
	for _, want := range []string{`plugin.management === "plugins" && ["enabled", "disabled"].includes(plugin.state)`, `plugin.state === "disabled" ? "Disabled" : "Enabled"`, `plugin.state === "disabled" ? "enable" : "disable"`, `action === "enable" ? "Enable" : "Disable"`, `"plugins-state-action"`, `pluginAction("Remove"`, `"plugins-remove-action"`} {
		if !strings.Contains(inventory, want) {
			t.Fatal("managed UI contract missing", want)
		}
	}
	for _, want := range []string{
		`const managedMod = acceptedServer?.content_kind === "mods" && plugin.management === "plugins" && plugin.state === "installed";`,
		`if (managedMod && !attention) return [pluginAction("Remove", () => reviewManagedPlugin(plugin, "remove"), "plugins-remove-action")];`,
		`managedMod ? "Remove verifies the exact recorded mod JAR. Configuration and data are preserved."`,
	} {
		if !strings.Contains(inventory, want) {
			t.Fatal("managed mod Remove contract missing", want)
		}
	}
	for _, want := range []string{`pluginRequest("manage/plan"`, `pluginRequest("manage"`, `slider.type = "range"`, `finalConfirm.className = "destructive-confirm-toggle"`, `Number(slider.value) !== 100 || !finalConfirm.checked`, `overlayActions(cancel, apply)`, `See System -> Logs -> Plugins for diagnostic details.`, `pluginRequest("operation"`, `["Prepare", "Backup", "Change", "Restart", "Verify"]`, `pluginsDialog.querySelector('[data-plugins-tab="installed"]').click()`} {
		if !strings.Contains(script, want) {
			t.Fatal("review or progress missing", want)
		}
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`button.plugins-state-action`, `button.plugins-remove-action`, `button.plugins-done-action`, `@media(prefers-color-scheme:light)`, `.plugins-result-card.is-selected`} {
		if !strings.Contains(string(css), want) {
			t.Fatal("Plugin style missing", want)
		}
	}
}

type fakePluginsManageAPI struct {
	fakePluginsInstallAPI
	manageCalls   int
	manageRequest api.PluginManageApplyRequest
}

func (f *fakePluginsManageAPI) AdminPluginManagePlan(_ context.Context, _ string, r api.PluginManageRequest) (api.PluginManagePlan, error) {
	f.manageCalls++
	return api.PluginManagePlan{Action: r.Action, ProjectID: r.ProjectID, State: "enabled", Fingerprint: "sha256:" + strings.Repeat("a", 64)}, nil
}
func (f *fakePluginsManageAPI) AdminPluginManage(_ context.Context, _ string, r api.PluginManageApplyRequest) (api.PersistentOperationResponse, error) {
	f.manageCalls++
	f.manageRequest = r
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{InstanceID: "jv-family1", OperationType: "plugin_" + r.Action, OperationID: "12345678-1234-4123-8123-123456789abc", State: "running"}}, nil
}
func (f *fakePluginsManageAPI) AdminPluginManageAcknowledge(_ context.Context, _ string, r api.PluginInstallAcknowledgeRequest) (api.PersistentOperationResponse, error) {
	f.manageCalls++
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{InstanceID: "jv-family1", OperationType: "plugin_disable", OperationID: r.OperationID, State: "resolved"}}, nil
}
func (f *fakePluginsManageAPI) AdminCurrentPluginOperation(ctx context.Context, session string) (api.PersistentOperationResponse, error) {
	return f.AdminCurrentPluginInstall(ctx, session)
}
func TestPluginManageWorkspaceAuthorizationAndStrictForms(t *testing.T) {
	for _, role := range []string{"viewer", "operator", "administrator"} {
		t.Run(role, func(t *testing.T) {
			client := &fakePluginsManageAPI{}
			client.role = role
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				route, body string
				code        int
			}{{"manage/plan", "csrf=csrf-token&action=disable&project_id=root", 200}, {"manage", "csrf=csrf-token&action=disable&project_id=root&plan_fingerprint=sha256:" + strings.Repeat("a", 64) + "&confirm_players=true", 202}, {"manage/acknowledge", "csrf=csrf-token&operation_id=12345678-1234-4123-8123-123456789abc", 200}} {
				rr := httptest.NewRecorder()
				app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/"+tc.route, tc.body))
				want := 403
				if role == "administrator" {
					want = tc.code
				}
				if rr.Code != want {
					t.Fatal(tc.route, rr.Code, rr.Body.String())
				}
			}
			if role != "administrator" && client.manageCalls != 0 {
				t.Fatal("non-administrator reached lifecycle API")
			}
			if role == "administrator" {
				if client.manageRequest.Action != "disable" || client.manageRequest.ProjectID != "root" || !client.manageRequest.ConfirmPlayers {
					t.Fatal("reviewed action contract changed")
				}
				calls := client.manageCalls
				for _, body := range []string{"csrf=wrong&action=remove&project_id=root", "csrf=csrf-token&action=remove&action=enable&project_id=root", "csrf=csrf-token&action=remove&project_id=root&filename=manual.jar"} {
					rr := httptest.NewRecorder()
					app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/manage/plan", body))
					if rr.Code < 400 || client.manageCalls != calls {
						t.Fatal("invalid lifecycle form forwarded", rr.Code)
					}
				}
			}
		})
	}
}
func TestGenericPluginWorkspaceOperationAcceptsAllFourMutations(t *testing.T) {
	for _, kind := range []string{"plugin_install", "plugin_enable", "plugin_disable", "plugin_remove"} {
		t.Run(kind, func(t *testing.T) {
			client := &fakePluginsManageAPI{}
			client.role = "administrator"
			client.operationType = kind
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			rr := httptest.NewRecorder()
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/operation", ""))
			if rr.Code != 200 || !strings.Contains(rr.Body.String(), kind) {
				t.Fatal("active mutation not discovered", rr.Code, rr.Body.String())
			}
		})
	}
}

func TestPluginsDiscoverSourceControlsAndReadOnlyCards(t *testing.T) {
	script := pluginWorkspaceScript(t)
	header, _ := englishPresentationAsset("templates/header.html")
	for _, want := range []string{`name="modrinth" data-plugins-modrinth disabled`, `name="hangar" data-plugins-hangar disabled><img`, `placeholder="Search plugins or mods"`} {
		if !strings.Contains(string(header), want) {
			t.Fatal("source control", want)
		}
	}
	for _, bad := range []string{`aria-readonly="true"`, `plugins-source-fixed`, `plugins-source-unavailable`} {
		if strings.Contains(string(header), bad) {
			t.Fatal("placeholder remains", bad)
		}
	}
	for _, want := range []string{`modrinth: String(providerServerKey !== null && form.elements.modrinth.checked)`, `hangar: String(providerServerKey !== null && form.elements.hangar.checked)`, `modrinth_offset: String(position.modrinth_offset)`, `hangar_offset: String(position.hangar_offset)`, `hangar_first: String(position.hangar_first)`, `input[name="modrinth"],input[name="hangar"]`, `Enable a catalog provider to browse ${contentPlural()}.`, `resetCursors();`} {
		if !strings.Contains(script, want) {
			t.Fatal("source/cursor request", want)
		}
	}
	if strings.Contains(script, `data-plugins-modrinth]").addEventListener("click"`) {
		t.Fatal("fixed source handler remains")
	}
	helpers := pluginScriptSection(t, script, "  const text =", "  const renderInstalled =")
	// Card rendering needs action helpers, without CurseForge control initialization.
	actions := pluginScriptSection(t, script, "  const panelAction =", "  const curseForgeSwitch =")
	program := `
const assert = require("node:assert/strict");
const imageRequests = [];
const jvS = value => value;
let acceptedServer={content_kind:"plugins"};const contentSingular=()=>"plugin";
class Node {
 constructor(tag) { this.tag=tag; this.children=[]; this.events={}; this.attrs={}; this.dataset={}; this.className=""; this.textContent=""; this.classList={add:(c)=>{this.className+=" "+c},remove:()=>{},toggle:()=>{}}; }
 append(...nodes) { this.children.push(...nodes); }
 insertBefore(node,before) { this.children.splice(this.children.indexOf(before),0,node); }
 setAttribute(k,v) { this.attrs[k]=v; }
 addEventListener(k,v) { this.events[k]=v; }
 focus() {}
 querySelector(selector) { if(selector==="h3") return this.children.find(n=>n.tag==="h3"); return this.children.find(n=>n.className==="plugins-card-description"); }
 querySelectorAll() {return this.children;}
 set src(value) { imageRequests.push(value); }
}
const document = {createElement:(tag)=>new Node(tag)};
const results = new Node("div"), panelBody = new Node("div"), popupTitle = new Node("h2"), panelFooter = new Node("footer");
panelFooter.replaceChildren = (...nodes) => {panelFooter.children = nodes;};
const stopPolling=()=>{}, showPanel=()=>{panelBody.children=[];panelFooter.replaceChildren();}, closePanel=()=>{};
const reviews=[]; const reviewPlugin=(id,version,project)=>{reviews.push(project.source)};
` + helpers + actions + pluginScriptSection(t, script, "  const renderInstalled =", "  // Review, progress") + `
const server = {supported:true,minecraft_version:"1.21.8",server_type:"paper"};
const base = {title:"Same name",description:"Plugin",project_id:"123",slug:"same",compatible:true,compatibility:"Compatible according to publisher metadata",version:{id:"1",version_number:"1",version_type:"release",loaders:["paper"],game_versions:["1.21.8"],dependencies:[]}};
const hangar = renderProject({...base,source:"Hangar",install_available:false,icon_url:"https://hangar.papermc.io/avatar.png"},server);
results.append(hangar); hangar.events.click();
const flatten=(n)=>[n,...n.children.flatMap(flatten)];
let nodes=flatten(panelBody);
assert.equal(imageRequests.length,2);
assert(imageRequests.every(request=>new URL(request,"https://appliance.example").searchParams.get("source")==="Hangar"));
assert(imageRequests.every(request=>!new URL(request,"https://appliance.example").searchParams.has("icon_url")));
assert(nodes.some(n=>n.textContent==="Hangar"));
assert(!nodes.some(n=>n.textContent==="Install"));
assert(nodes.some(n=>n.textContent==="Channel"));
assert(!nodes.some(n=>n.textContent==="Release type"));
for (const root of [hangar,panelBody]) {
 const tiles=flatten(root).filter(n=>n.className.includes("plugins-icon-tile"));
 assert.equal(tiles.length,1); assert.equal(tiles[0].textContent,"SA");
 assert(tiles[0].children.some(n=>n.tag==="img"));
}
const close = panelFooter.children.find(n=>n.tag==="button" && n.textContent==="Close");
assert(!close.className.includes("plugins-done-action")); assert(close.className.includes("secondary"));
for (const source of ["Modrinth","Hangar"]) {
 for (const state of ["enabled","disabled","attention"]) {
  const owned=renderProject({...base,source,install_available:true,installed:true,installed_state:state},server);
  results.append(owned); owned.events.click();
  assert.deepEqual(reviews,[]); // reviewPlugin is the only entry to install/plan.
  const cardNodes=flatten(owned), infoNodes=flatten(panelBody);
  assert(cardNodes.some(n=>n.textContent==="Installed"));
  assert(infoNodes.some(n=>n.textContent==="Installed" && n.tag!=="button"));
  const semantics=[["1","version"],["paper","server"],["MC 1.21.8","minecraft"],["Installed","installed"],[state==="enabled"?"Enabled":state==="disabled"?"Disabled":"Needs attention",state==="attention"?"attention":state]];
  for(const rootNodes of [cardNodes,infoNodes]) for(const [label,semantic] of semantics) assert(rootNodes.some(n=>n.textContent===label && n.className.includes("plugins-badge-"+semantic)));
  const topRight=infoNodes.find(n=>n.className.includes("plugins-overlay-installed"));
  assert(topRight);assert.equal(topRight.tag,"span");assert.equal(topRight.attrs.role,undefined);assert.deepEqual(topRight.events,{});
  assert(infoNodes.some(n=>n.textContent==="Managed by Plugins"));
  assert(infoNodes.some(n=>n.textContent==="Updates are not available yet"));
  assert(infoNodes.some(n=>n.textContent===(state==="enabled"?"Enabled":state==="disabled"?"Disabled":"Needs attention")));
  assert(!infoNodes.some(n=>n.tag==="button" && n.textContent==="Install"));
 }
}
// Inventory uses the same header slot only for Plugins ownership.
const ownershipLabels={plugins:"Managed by Plugins",manual:"Unmanaged",justvoxel:"JustVoxel managed"};
const ownershipBadges=(root)=>flatten(root).filter(n=>n.className.includes("plugins-badge") && Object.values(ownershipLabels).includes(n.textContent)).map(n=>n.textContent);
for(const management of ["plugins","manual","justvoxel"]) for(const state of ["enabled","disabled","attention"]) {
 const plugin={name:"Inventory",filename:"inventory.jar",version:"2",management,state,update_status:state==="attention"?"Attention: changed JAR":"",metadata_status:"Metadata read"};
 const card=renderInstalled(plugin);results.append(card);card.events.click();
 const nodes=flatten(panelBody),status=nodes.find(n=>n.className.includes("plugins-overlay-installed"));
 assert.deepEqual(ownershipBadges(card),[ownershipLabels[management]]);
 assert.deepEqual(ownershipBadges(panelBody),[ownershipLabels[management]]);
 assert.equal(Boolean(status),management==="plugins");
 if(status){assert.equal(status.tag,"span");assert.equal(status.textContent,"Installed");assert.deepEqual(status.events,{});assert.equal(status.attrs.role,undefined);assert(status.className.includes("plugins-badge-installed"));}
 assert(nodes.some(n=>n.textContent==="2" && n.className.includes("plugins-badge-version")));
 assert.equal(card.children.find(n=>n.className.includes("plugins-inventory-status")).textContent,state==="attention"?"Needs attention":"Descriptor available");
 assert(!nodes.some(n=>n.tag==="button" && n.textContent==="Install"));
 if(management==="justvoxel") assert(nodes.some(n=>n.textContent==="Generic Install is unavailable for this component."));
}
// Mods receive Remove only from verified Plugins ownership.
acceptedServer={content_kind:"mods"};
for(const management of ["plugins","manual","justvoxel"]) for(const state of ["installed","attention"]) {
 const identity=management==="plugins"?{source:"Modrinth",project_id:"P7dR8mSH",version_id:"fabricrelease"}:{};
 const card=renderInstalled({name:"Fabric API",filename:"mod.jar",version:"1",management,state,metadata_status:"Loader descriptor verified",update_status:state==="attention"?"Attention: changed mod":"",...identity});
 results.append(card);card.events.click();
 const nodes=flatten(panelBody), buttons=panelFooter.children.filter(n=>n.tag==="button" && ["Enable","Disable","Remove"].includes(n.textContent));
 const status=card.children.find(n=>n.className.includes("plugins-inventory-status"));
 assert.equal(status.textContent,state==="attention"?"Needs attention":"Descriptor available");
 assert.equal(status.className.includes("is-attention"),state==="attention");
 assert.equal(card.children.find(n=>n.tag==="h3").textContent,"Fabric API");
 assert.deepEqual(ownershipBadges(card),[ownershipLabels[management]]);
 assert.deepEqual(ownershipBadges(panelBody),[ownershipLabels[management]]);
 assert.deepEqual(buttons.map(n=>n.textContent),management==="plugins" && state==="installed"?["Remove"]:[]);
 if(management==="justvoxel") {
  assert(nodes.some(n=>n.textContent==="Maintained by JustVoxel."));
  assert(!nodes.some(n=>n.textContent==="Lifecycle actions are not available yet."));
 }
 if(management==="plugins" && state==="installed") {
  assert(nodes.some(n=>n.textContent==="Managed by Plugins"));
  assert(!nodes.some(n=>n.textContent==="Lifecycle actions are not available yet."));
  assert(nodes.some(n=>n.textContent==="P7dR8mSH"));
  assert(nodes.some(n=>n.textContent==="fabricrelease"));
  const iconURL=new URL(imageRequests.at(-1),"https://appliance.example");
  assert.equal(iconURL.searchParams.get("project_id"),"P7dR8mSH");
  assert.equal(iconURL.searchParams.get("source"),"Modrinth");
 }
}
const conflict="Attention: JustVoxel and Plugins mod ownership evidence conflicts";
const conflicted=renderInstalled({filename:"fabric-api.jar",management:"manual",state:"attention",update_status:conflict});
results.append(conflicted);conflicted.events.click();
assert.deepEqual(ownershipBadges(conflicted),["Unmanaged"]);
assert(flatten(panelBody).some(n=>n.textContent===conflict));
assert.deepEqual(panelFooter.children.filter(n=>n.tag==="button").map(n=>n.textContent),["Close"]);
const noDescriptor=renderInstalled({filename:"manual.jar",management:"manual",metadata_status:"Matching loader descriptor unavailable"});
assert.equal(noDescriptor.children.find(n=>n.className.includes("plugins-inventory-status")).textContent,"Metadata unavailable");
for (const software of ["Paper","Purpur","Pufferfish","Leaf","Spigot"]) {
 acceptedServer={content_kind:"plugins",server_software:software};
 for (const [filename, management, icon_project_id] of [
  ["Geyser-Spigot.jar","justvoxel","wKkoqHrH"],
  ["floodgate-spigot.jar","justvoxel","bWrNNfkb"],
  ["ViaVersion.jar","justvoxel","P1OZGk5p"],
  ["ViaBackwards.jar","manual",undefined],
 ]) {
  const card=renderInstalled({filename, management, icon_project_id, metadata_status:"Metadata read"});
  const before=imageRequests.length;
  results.append(card);card.events.click();
  assert.deepEqual(ownershipBadges(card),[ownershipLabels[management]]);
  assert.deepEqual(ownershipBadges(panelBody),[ownershipLabels[management]]);
  assert.deepEqual(panelFooter.children.filter(n=>n.tag==="button").map(n=>n.textContent),["Close"]);
  if (icon_project_id) {
   assert.equal(new URL(imageRequests.at(-1),"https://appliance.example").searchParams.get("project_id"),icon_project_id);
  } else {
   assert.equal(imageRequests.length,before);
  }
 }
}
acceptedServer={content_kind:"plugins"};
// Future authoritative server labels receive the same badge, without name matching.
for(const label of ["Future server","Fabric","Quilt"]) {
 const card=renderProject({...base,source:"Hangar"},{...server,server_software:label});results.append(card);card.events.click();
 for(const root of [card,panelBody]) assert(flatten(root).some(n=>n.textContent===label && n.className.includes("plugins-badge-server")));
}
const imagesBeforeNoninstalled=imageRequests.length;
const installableHangar=renderProject({...base,source:"Hangar",install_available:true},server);
results.append(installableHangar); installableHangar.events.click(); assert.deepEqual(reviews,["Hangar"]);
const incompatibleHangar=renderProject({...base,source:"Hangar",install_available:true,compatible:false},server);
results.append(incompatibleHangar); incompatibleHangar.events.click(); assert.deepEqual(reviews,["Hangar"]);
const modrinth=renderProject({...base,source:"Modrinth",install_available:false,icon_url:"https://cdn.modrinth.com/data/123/icon.png"},server);
results.append(modrinth); modrinth.events.click();
assert.equal(imageRequests.length,imagesBeforeNoninstalled+5);
for (const request of imageRequests.slice(-2)) {assert(request.startsWith("/api/plugins/workspace/icon?")); const q=new URL(request,"https://appliance.example").searchParams; assert.equal(q.get("project_id"),"123"); assert.equal(q.get("icon_url"),"https://cdn.modrinth.com/data/123/icon.png");}
nodes=flatten(panelBody);
assert(nodes.some(n=>n.textContent==="Modrinth"));
assert(nodes.some(n=>n.textContent==="Release type"));
assert(!nodes.some(n=>n.textContent==="Channel"));
for (const root of [modrinth,panelBody]) {
 const tiles=flatten(root).filter(n=>n.className.includes("plugins-icon-tile"));
 assert.equal(tiles.length,1); assert.equal(tiles[0].textContent,"SA");
 assert.equal(tiles[0].children.filter(n=>n.tag==="img").length,1);
}
`
	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("catalog card source boundary: %v\n%s", err, out)
	}
}

func TestPluginsDiscoverCompositeCursorNavigation(t *testing.T) {
	script := pluginWorkspaceScript(t)
	cursors := pluginScriptSection(t, script, "  const firstCursor =", "  const text =")
	navigation := pluginScriptSection(t, script, `  previous.addEventListener("click"`, "  // Role discovery")
	filters := pluginScriptSection(t, script, `  form.querySelectorAll('input[name="compatible_only"]`, `  previous.addEventListener`)
	program := `
const assert=require("node:assert/strict");
const controls=[{name:"compatible_only"},{name:"release_only"},{name:"modrinth"},{name:"hangar"}];
const form={querySelectorAll:(selector)=>{for(const c of controls)assert(selector.includes('input[name="'+c.name+'"]'));return controls.map(c=>({addEventListener:(event,fn)=>c.change=fn}));}};
const previous={addEventListener:(event,fn)=>previous.click=fn},next={addEventListener:(event,fn)=>next.click=fn};
let searchTimer=null,loads=0;
const clearSearchTimer=()=>{searchTimer=null},load=()=>{loads++};
let totalPages=1;const pageLabel={};
` + cursors + navigation + filters + `
const original=firstCursor();
const second={modrinth_offset:7,hangar_offset:3,hangar_first:true};
const third={modrinth_offset:9,hangar_offset:8,hangar_first:false};
nextCursor=second;next.click();assert.deepEqual(cursor,second);
nextCursor=third;next.click();assert.deepEqual(cursor,third);
previous.click();assert.deepEqual(cursor,second);
previous.click();assert.deepEqual(cursor,original);
assert.equal(pageCursors.length,3);
for(const c of controls){pageIndex=2;cursor=third;nextCursor=third;c.change();assert.equal(pageIndex,0);assert.deepEqual(cursor,original);assert.deepEqual(pageCursors,[original]);assert.equal(nextCursor,null);}
assert.equal(loads,8);
`
	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("composite cursor navigation: %v\n%s", err, out)
	}
}

func TestPluginsDiscoverRequestsEnabledSources(t *testing.T) {
	script := pluginWorkspaceScript(t)
	loader := pluginScriptSection(t, script, "  const discoverQuery =", "  const discoverCapacity =")
	program := `
const assert=require("node:assert/strict");
const requests=[];let resets=0,providerServerKey=null,acceptedServer=null,discoverServerKey=null,curseForgeConfigured=false;
const elements={q:{value:"query",setAttribute(){}},compatible_only:{checked:true},release_only:{checked:true},modrinth:{checked:false},hangar:{checked:false},curseforge:{checked:false}};
const form={elements,querySelectorAll:()=>Object.values(elements)};
const state={},context={},pagination={},previous={},next={},pageLabel={};
let pageCursors=[],totalPages=1,displayedDiscoverKey=null;const resetCursors=()=>{resets++};
const clearDiscoverPage=()=>{displayedDiscoverKey=null;results.replaceChildren()};
const document={body:{classList:{contains:()=>true}}};const pluginsDialog={open:true};
const curseForgeSection={},curseForgeSwitch=elements.curseforge,curseForgeNotice={contains:()=>false},syncCurseForgeInfo=()=>{};
const results={classList:{toggle(){}},replaceChildren(){},append(){throw new Error("unexpected result")}};
let generation=0,controller=null,tab="discover",pageLimit=1,pageIndex=0,nextCursor=null,total=0;
let cursor={modrinth_offset:8,hangar_offset:3,curseforge_offset:2,provider_turn:1,hangar_first:true};
const clearInventoryTimer=()=>{},renderProject=()=>{throw new Error("unexpected card")};
const server={instance_id:"jv-paper1",supported:true,minecraft_version:"1.21.8",server_type:"paper",server_software:"Paper",content_kind:"plugins",providers:{modrinth:true,hangar:true,curseforge:true}};
const window={location:{assign(){throw new Error("unexpected navigation")}}};
const contentPlural=()=>acceptedServer?.content_kind==="mods"?"mods":"plugins",contentSingular=()=>acceptedServer?.content_kind==="mods"?"mod":"plugin";
const fetch=async(url,options)=>{
 requests.push({url,options});return {ok:true,status:200,json:async()=>({server,modrinth:elements.modrinth.checked,hangar:elements.hangar.checked,curseforge:curseForgeConfigured&&elements.curseforge.checked,projects:[],cursor,next_cursor:null,total})};
};
` + loader + `
(async()=>{
 assert.equal(acceptDiscoverContext(server),false);assert(elements.modrinth.checked);assert(elements.hangar.checked);assert(!elements.curseforge.checked);
 for(const [m,h] of [[true,false],[false,true],[true,true],[false,false]]){
  elements.modrinth.checked=m;elements.hangar.checked=h;const before=controller;await load();if(before)assert(before.signal.aborted);
  const req=requests.at(-1),q=new URL(req.url,"https://appliance.example").searchParams;
  assert.equal(q.get("modrinth"),String(m));assert.equal(q.get("hangar"),String(h));assert.equal(q.get("curseforge"),"false");
  assert.equal(q.get("modrinth_offset"),"8");assert.equal(q.get("hangar_offset"),"3");assert.equal(q.get("curseforge_offset"),"2");assert.equal(q.get("provider_turn"),"1");
  assert.equal(q.get("q"),"query");assert.equal(q.get("limit"),"1");assert.equal(req.options.credentials,"same-origin");
 }
 assert.equal(state.textContent,"Enable a catalog provider to browse plugins.");
 curseForgeConfigured=true;server.server_type="spigot";server.providers.hangar=false;assert.equal(acceptDiscoverContext(server),false);
 assert(!elements.hangar.checked);assert(elements.hangar.disabled);assert(elements.curseforge.checked);await load();
 assert.equal(new URL(requests.at(-1).url,"https://appliance.example").searchParams.get("curseforge"),"true");
 server.server_type="fabric";server.content_kind="mods";acceptDiscoverContext(server);await load();assert.equal(elements.q.placeholder,"Search mods");assert(elements.hangar.disabled);
 server.server_type="vanilla";server.content_kind="";server.supported=false;server.message="Vanilla does not support plugins or mods";acceptDiscoverContext(server);await load();
 for(const name of ["modrinth","hangar","curseforge"]){assert(elements[name].disabled);assert(!elements[name].checked)}
 assert.equal(state.textContent,server.message);assert(resets>=4);
})().catch(error=>{console.error(error);process.exitCode=1;});
`

	command := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("source requests: %v\n%s", err, out)
	}
}

func (f *fakePluginsWorkspaceAPI) AdminPluginSourceIcon(ctx context.Context, session, source, project string) (api.PluginIcon, error) {
	f.iconSource = source
	return f.AdminPluginIcon(ctx, session, project)
}
func TestPluginsWorkspaceHangarContracts(t *testing.T) {
	client := &fakePluginsInstallAPI{}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?source=Hangar&project_id=123", ""))
	if rr.Code != 200 || client.iconSource != "Hangar" || client.iconProjectID != "123" || client.iconURL != "" {
		t.Fatal("provider icon not proxied", rr.Code, client.iconSource)
	}
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install/plan", "csrf=csrf-token&source=Hangar&project_id=123&version_id=456"))
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"source":"Hangar"`) {
		t.Fatal("plan source lost", rr.Code, rr.Body.String())
	}
	rr = httptest.NewRecorder()
	app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodPost, "http://example/api/plugins/workspace/install", "csrf=csrf-token&source=Hangar&project_id=123&version_id=456&plan_fingerprint=sha256:"+strings.Repeat("a", 64)+"&confirm_players=false"))
	if rr.Code != 202 || client.request.Source != "Hangar" {
		t.Fatal("apply source lost", rr.Code, rr.Body.String())
	}
	script := pluginWorkspaceScript(t)
	if !strings.Contains(script, `source: project?.source || "Modrinth"`) || !strings.Contains(script, `source: plan.source, project_id: plan.project_id`) || strings.Contains(script, `context.textContent.split`) {
		t.Fatal("authoritative source/context contract missing")
	}
}

func TestPluginsPageCursorInvalidationEvents(t *testing.T) {
	script := pluginWorkspaceScript(t)
	cursors := pluginScriptSection(t, script, "  const firstCursor =", "  const text =")
	capacity := pluginScriptSection(t, script, "  const updateCapacity =", "  const capacityObserver =")
	workspace := pluginScriptSection(t, script, "  const clearSearchTimer =", "  // Role discovery")
	program := `
const assert=require("node:assert/strict");
const eventNode=()=>({setAttribute(){},events:{},addEventListener(event,fn){this.events[event]=fn}});
const pageLabel={};let totalPages=1,pageLimit=8,capacityTimer=null,searchTimer=null,loads=0,resumes=0,closes=0,options;
let wantedCapacity=8;const discoverCapacity=()=>wantedCapacity;
const controls=["compatible_only","release_only","modrinth","hangar"].map(name=>({...eventNode(),name}));
const batchButtonNode=eventNode();
const form={...eventNode(),elements:{q:eventNode(),modrinth:eventNode(),hangar:eventNode(),curseforge:eventNode()},
 querySelector(selector){assert.equal(selector,"[data-plugins-batch]");return batchButtonNode},
 querySelectorAll:()=>controls};
const previous=eventNode(),next=eventNode(),pluginsOpen=eventNode(),refresh=eventNode(),close=eventNode();
const tabs=[{...eventNode(),dataset:{pluginsTab:"discover"},setAttribute:()=>{}},{...eventNode(),dataset:{pluginsTab:"installed"},setAttribute:()=>{}}];
const selectorSlot={};let selectionRefreshes=0,curseForgeRefreshes=0;
const pluginsDialog={open:true,querySelector:s=>s==="[data-server-selector-slot]"?selectorSlot:s.includes("refresh")?refresh:close,querySelectorAll:()=>tabs};
const systemWorkspaceDialog=new EventTarget(), window=new EventTarget();
const resumePluginDiagnostic=()=>{};
globalThis.justVoxelServerSelection=(slot,refresh)=>{assert.equal(slot,selectorSlot);assert.equal(refresh,true);selectionRefreshes++;return Promise.resolve()};
const state={},results={replaceChildren(){},querySelectorAll(selector){assert.equal(selector,".has-batch-selection");return []}},pagination={};const document={body:{classList:{contains:()=>true}},querySelector:()=>null};
const curseForgeKey={value:"unsaved-private-key"};
let curseForgeRevision=0, installController=null, operationIdentity=null;
const refreshCurseForgeStatus=()=>{curseForgeRefreshes++;return false},dismissCurseForgeNotice=()=>{},curseForgeSwitch={},syncCurseForgeInfo=()=>{};
const setupWorkspaceWindow=(dialog,callbacks)=>{options=callbacks;return {open:callbacks.onOpen,close:callbacks.onClose}};
const clearTimeout=()=>{},setTimeout=(fn)=>{searchTimer=fn;return fn},clearInventoryTimer=()=>{},closePanel=()=>closes++,resumePluginInstall=()=>resumes++;
` + cursors + `
const load=()=>{loads++;generation++;controller?.abort();};
` + capacity + workspace + `
let discoverServerKey=null,providerServerKey=null,acceptedServer=null;const curseForgeConfigured=false;
` + pluginScriptSection(t, script, "  const acceptDiscoverContext =", "  const load =") + `
const second={modrinth_offset:7,hangar_offset:4,hangar_first:true};
const dirty=()=>{pageCursors=[firstCursor(),second];pageIndex=1;cursor=second;nextCursor=second;totalPages=85;pageLabel.textContent="Page 2 of 85";controller=new AbortController()};
const clean=()=>{assert.equal(pageIndex,0);assert.deepEqual(cursor,firstCursor());assert.deepEqual(pageCursors,[firstCursor()]);assert.equal(nextCursor,null);assert.equal(pageLabel.textContent,"Page 1 of 1")};
(async()=>{
assert(!acceptDiscoverContext({server_software:"Paper",minecraft_version:"1"}));
dirty();assert(!acceptDiscoverContext({server_software:"Future",minecraft_version:"2"}));clean();
dirty();const refreshing=refresh.events.click();assert.equal(selectionRefreshes,1);assert.equal(curseForgeRefreshes,0);assert.equal(loads,0);assert.equal(pageIndex,1);
await refreshing;clean();assert.equal(curseForgeRefreshes,1);assert.equal(loads,1);
for(const control of controls){dirty();const signal=controller.signal;control.events.change();clean();assert(signal.aborted)}
dirty();const searchSignal=controller.signal;form.elements.q.events.input();clean();assert(searchSignal.aborted);searchTimer();
dirty();let prevented=false;form.events.submit({preventDefault:()=>prevented=true});clean();assert(prevented);
dirty();wantedCapacity=12;updateCapacity();clean();assert.equal(pageLimit,12);
dirty();const closeSignal=controller.signal;options.onClose();assert.equal(curseForgeKey.value,"");clean();assert(closeSignal.aborted);assert.equal(closes,1);
dirty();options.onOpen();assert.equal(resumes,1);await new Promise(resolve=>setImmediate(resolve));clean();assert.equal(selectionRefreshes,2);assert.equal(curseForgeRefreshes,2);
dirty();tabs[1].events.click();clean();assert.equal(tab,"installed");tabs[0].events.click();clean();assert.equal(tab,"discover");
// Normal Previous/Next still navigate the composite cursor history.
next.disabled=false;previous.disabled=false;nextCursor=second;next.events.click();assert.deepEqual(cursor,second);assert.equal(pageIndex,1);
previous.events.click();assert.deepEqual(cursor,firstCursor());assert.equal(pageIndex,0);
})().catch(error=>{console.error(error);process.exitCode=1});
`
	if out, err := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("cursor invalidation: %v\n%s", err, out)
	}
}

func TestPluginsDiscoverLayoutAndLoadingInBrowser(t *testing.T) {
	markup, program := pluginsWorkspaceBrowserFixture(t, pluginsDiscoverBrowserMocks, pluginsDiscoverBrowserChecks)
	runWorkspaceBrowser(t, "3840,2160", markup, program)
}

func pluginsWorkspaceBrowserFixture(t *testing.T, mocks, checks string) (string, string) {
	t.Helper()
	source, err := assets.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	header, err := englishPresentationAsset("templates/header.html")
	if err != nil {
		t.Fatal(err)
	}
	dialog := pluginScriptSection(t, string(header), `  <dialog class="workspace-window plugins-workspace-dialog"`, `  <dialog class="workspace-window version-workspace-dialog"`)
	program := mocks +
		pluginScriptSection(t, string(source), "const workspaceWindows =", "const liveConsoleRefreshDelay =") +
		pluginScriptSection(t, string(source), "// Plugin workspace.", "const minecraftServersDialog =") +
		checks
	return `<button type="button" data-plugins-open>Plugins</button>` + dialog, program
}

const pluginsDiscoverBrowserMocks = `
let selectedServer = "jv-fixture1", finishCurseForgeSave;
const requests = [], pending = [];
let providerContextRequests = 0, selectionRefreshes = 0, configurationReads = 0;
const systemWorkspaceDialog = null;
const readWorkspaceWindowState = () => ({left:8, top:8});
const writeWorkspaceWindowState = () => {};
globalThis.justVoxelServerSelection = async (_slot, refresh) => {
  if (refresh) selectionRefreshes++;
};
globalThis.justVoxelSelectionGeneration = {plugins:0};
globalThis.justVoxelStaleSelection = () => Object.assign(new Error("Obsolete server"), {staleSelection:true});
globalThis.justVoxelSelectedURL = (value, workspace) => {
  assert(workspace === "plugins", "unexpected server workspace");
  const url = new URL(value, location.origin);
  url.searchParams.set("server", selectedServer);
  return url.pathname + url.search;
};
const jsonResponse = (payload, status = 200) => ({ok:status === 200, status, json:async () => payload});
const cursorStart = {modrinth_offset:0, hangar_offset:0, curseforge_offset:0, provider_turn:0, hangar_first:false};
const positionAfter = (position, count) => ({
  modrinth_offset:position.modrinth_offset + count,
  hangar_offset:position.hangar_offset + count * 2,
  curseforge_offset:position.curseforge_offset + count * 3,
  provider_turn:(position.provider_turn + 1) % 3,
  hangar_first:!position.hangar_first,
});
globalThis.fetch = async (value, options) => {
  const url = new URL(value, location.origin), query = url.searchParams;
  const id = query.get("server");
  const mods = id === "jv-fixture2";
  const server = {instance_id:id, supported:true, server_type:mods ? "fabric" : "paper",
    minecraft_version:"1.21.8", content_kind:mods ? "mods" : "plugins",
    providers:{modrinth:true, hangar:!mods, curseforge:true}};
  switch (url.pathname) {
    case "/api/plugins/workspace/operation": return jsonResponse({operation:null});
    case "/api/plugins/workspace/installed": return jsonResponse({server, plugins:[]});
    case "/api/plugins/workspace/install/plan":
      assert(options.method === "POST" && options.body.get("project_id") === "fixture-0" &&
        options.body.get("source") === "Hangar" && options.body.get("version_id") === "1.0",
        "batch selection did not request the selected project version");
      return jsonResponse({server, source:"Hangar", project_id:"fixture-0", version_id:"1.0",
        project_name:"Fixture result", version_number:"1.0", install_available:true,
        artifacts:[{requested:true, satisfied:false}]});
    case "/api/plugins/workspace/batch-install/review":
      return jsonResponse({review_id:"12345678-1234-4123-8123-123456789abc",
        items:JSON.parse(options.body.get("selections")).map(item => ({...item, outcome:"ready"})),
        confirmation_required:true, online:1, players:["Alex"]});
    case "/api/plugins/workspace/curseforge-api":
      if (options.method === "PUT") return new Promise(resolve => { finishCurseForgeSave = () => resolve(jsonResponse({configured:true})); });
      configurationReads++;
      return jsonResponse({configured:true});
    case "/api/plugins/workspace/discover": break;
    default: throw new Error("Unexpected fetch " + url.pathname);
  }
  const limit = Number(query.get("limit"));
  assert(Number.isInteger(limit) && limit >= 1 && limit <= 24, "request exceeded the backend limit");
  const position = Object.fromEntries(Object.keys(cursorStart).map(key => [key,
    key === "hangar_first" ? query.get(key) === "true" : Number(query.get(key))]));
  const providers = Object.fromEntries(["modrinth","hangar","curseforge"].map(name => [name, query.get(name) === "true"]));
  const payload = {server, ...providers, cursor:position, next_cursor:null, projects:[], total:0};
  const request = {query, position, limit, signal:options.signal};
  requests.push(request);
  if (!Object.values(providers).some(Boolean)) {
    providerContextRequests++;
    return jsonResponse(payload);
  }
  return new Promise(resolve => {
    request.reply = (count, next = null, title = id + "/" + query.get("q")) => {
      assert(count <= limit, "mock returned more items than requested");
      const projects = Array.from({length:count}, (_, i) => ({
        source:providers.hangar ? "Hangar" : "Modrinth", title:title + ":" + (position.modrinth_offset + i),
        project_id:"fixture-" + (position.modrinth_offset + i), install_available:true, compatible:true,
        description:"Fixture result", version:{id:"1.0", version_number:"1.0",
          dependencies:[{dependency_type:"optional"}]},
      }));
      resolve(jsonResponse({...payload, projects, next_cursor:next, total:960}));
    };
    request.fail = () => resolve(jsonResponse({error:"Hangar catalog is unavailable. Try again later."}, 502));
    pending.push(request);
  });
};
`

const pluginsDiscoverBrowserChecks = `
workspaceCheck(async () => {
  const dialog = document.querySelector("[data-plugins-workspace-dialog]");
  const find = name => dialog.querySelector("[data-plugins-" + name + "]");
  const body = find("body"), form = find("search"), results = find("results"), state = find("state");
  const footer = find("pagination"), prev = find("previous"), next = find("next"), label = find("page");
  const batch = find("batch"), overlay = dialog.querySelector("#plugins-overlay");
  const filters = [...form.querySelectorAll(".plugins-filter")];
  const launcher = document.querySelector("[data-plugins-open]");
  let stage, expectedCursor;
  let resizeDeliveries = 0, observedBody = "none";
  const resizeProbe = new ResizeObserver(([entry]) => {
    resizeDeliveries++;
    observedBody = Math.round(entry.contentRect.width) + "x" + Math.round(entry.contentRect.height);
  });
  resizeProbe.observe(body);
  const diagnose = () => {
    const bounds = dialog.getBoundingClientRect();
    const last = requests.at(-1);
    report.workspaceStage = stage;
    report.workspaceDiagnostics = [
      "requests=" + requests.length, "pending=" + pending.length,
      "contextProbes=" + providerContextRequests, "selectionRefreshes=" + selectionRefreshes,
      "configurationReads=" + configurationReads, "open=" + dialog.open,
      "workspace=" + Math.round(bounds.width) + "x" + Math.round(bounds.height),
      "body=" + body.clientWidth + "x" + body.clientHeight, "observedBody=" + observedBody,
      "resizeDeliveries=" + resizeDeliveries, "cards=" + results.childElementCount,
      "loading=" + (state.dataset.notification || (state.textContent ? "notice" : "idle")),
      "expectedCursor=" + (expectedCursor ? JSON.stringify(expectedCursor) : "none"),
      "lastCursor=" + (last ? JSON.stringify(last.position) : "none"),
      "lastLimit=" + (last?.limit ?? "none"), "lastAborted=" + (last?.signal.aborted ?? "none"),
    ].join(" ");
  };
  const at = (name, cursor = null) => {
    stage = name;
    expectedCursor = cursor;
    diagnose();
  };
  const wait = ms => new Promise(resolve => setTimeout(resolve, ms));
  const until = async (condition, message) => {
    for (let attempt = 0; attempt < 100; attempt++) {
      if (condition()) return;
      await wait(15);
    }
    diagnose();
    throw new Error(message);
  };
  const take = async (name, cursor) => {
    at(name, cursor);
    await until(() => pending.length, "expected a catalog request");
    const request = pending.shift();
    diagnose();
    equalPosition(request, cursor);
    return request;
  };
  const count = () => results.childElementCount;
  const clean = async () => {
    const before = requests.length;
    await wait(445);
    diagnose();
    assert(!pending.length && requests.length === before, "unexpected catalog reload");
  };
  const equalPosition = (request, expected) => {
    for (const [key, value] of Object.entries(expected)) {
      assert(request.query.get(key) === String(value), "incorrect " + key + " in composite cursor");
    }
  };
  const size = (width, height) => {
    dialog.style.width = width + "px";
    dialog.style.height = height + "px";
  };
  const resize = async (name, width, height, cursor = null) => {
    at(name, cursor);
    const before = resizeDeliveries;
    size(width, height);
    await until(() => resizeDeliveries > before, "expected a native ResizeObserver delivery");
    diagnose();
  };
  const geometry = () => {
    const grid = results.getBoundingClientRect();
    const toolbar = form.getBoundingClientRect(), pagination = footer.getBoundingClientRect();
    assert(Math.abs(toolbar.left - grid.left) < 1 && Math.abs(pagination.left - grid.left) < 1 &&
      Math.abs(toolbar.right - grid.right) < 1 && Math.abs(pagination.right - grid.right) < 1, "Discover lanes are misaligned");
    const style = getComputedStyle(results);
    const cols = style.gridTemplateColumns.split(" ").length;
    const gap = parseFloat(style.rowGap);
    const rows = Math.max(1, Math.floor((pagination.top - toolbar.bottom - gap) / (144 + gap)));
    return {cols, rows, capacity:cols * rows, width:grid.width};
  };
  const finishPage = async (name, first, start, capacity, alreadyVisible = 0) => {
    let request = first, position = alreadyVisible ? first.position : start;
    let batch = alreadyVisible ? 2 : 1;
    for (let remaining = capacity - alreadyVisible; remaining > 0;) {
      equalPosition(request, position);
      const limit = Math.min(24, remaining);
      assert(request.limit === limit, "batch did not respect remaining display capacity");
      position = positionAfter(position, limit);
      request.reply(limit, position);
      remaining -= limit;
      if (remaining) request = await take(name + " / continuation batch " + ++batch, position);
    }
    await until(() => count() === capacity && !next.disabled && state.textContent === "", "full page did not settle");
    const bounds = results.getBoundingClientRect();
    const cards = [...results.children];
    assert(cards.at(-1).getBoundingClientRect().bottom <= bounds.bottom + 1, "last result row does not fit");
    assert(cards.every((card, i) => card.querySelector("h3").textContent.endsWith(":" + (start.modrinth_offset + i))), "batch order changed");
    return position;
  };
  const refresh = () => find("refresh").click();
  const change = name => {
    form.elements[name].checked = !form.elements[name].checked;
    form.elements[name].dispatchEvent(new Event("change"));
  };
  const tab = name => dialog.querySelector('[data-plugins-tab="' + name + '"]').click();
  const boundsOf = elements => elements.map(element => {
    const {x, y, width, height} = element.getBoundingClientRect();
    return [x, y, width, height];
  });
  const assertBounds = (elements, expected, message) => {
    assert(boundsOf(elements).every((rect, i) => rect.every((value, j) =>
      Math.abs(value - expected[i][j]) < 1)), message);
  };
  const actions = () => [...overlay.querySelector(".jv-popup-actions").children];
  const setBatchMode = key => {
    batch.click();
    assert(overlay.open, "Batch did not open its queue");
    const action = actions().find(button => button.textContent === jvT(key));
    assert(action && !action.disabled, "Batch selection action is unavailable");
    action.click();
    assert(!overlay.open, "Batch selection action did not return to Discover");
  };
  const batchCount = count => jvT("plugins.batch.button", {count});
  const isMarked = card => card?.querySelector(".plugins-batch-mark")?.getClientRects().length > 0;
  const batchCardContent = card => [card, ...card.querySelectorAll(
    ".plugins-card-heading, .plugins-icon-tile, .plugins-card-description, .plugins-card-badges, .plugins-badge, .plugins-card-meta")];
  const assertSelectionGeometry = (card, control) => {
    const heading = card.querySelector("h3"), bounds = card.getBoundingClientRect();
    const title = heading.getBoundingClientRect(), rect = control.getBoundingClientRect();
    const style = getComputedStyle(control);
    const edge = parseFloat(getComputedStyle(card).paddingRight) + parseFloat(getComputedStyle(card).borderRightWidth);
    assert(style.position === "absolute" && style.minWidth === "28px" && style.minHeight === "16px" &&
      rect.width === 28 && rect.height === 16, "Batch control lost its compact absolute geometry");
    assert(Math.abs(bounds.right - rect.right - edge) < 1 && Math.abs(rect.left - title.right - 8) < 1 &&
      Math.abs(rect.top + rect.height / 2 - title.top - title.height / 2) < 1,
      "Batch control is not aligned to the top-right title row");
    assert(getComputedStyle(heading).textOverflow === "ellipsis" && getComputedStyle(heading).whiteSpace === "nowrap" &&
      heading.scrollWidth > heading.clientWidth, "Long project name did not truncate beside the Batch control");
    for (const element of [heading, ...card.querySelectorAll(".plugins-icon-tile, .plugins-card-description, .plugins-badge, .plugins-card-meta")]) {
      const item = element.getBoundingClientRect();
      assert(rect.right <= item.left || rect.left >= item.right || rect.bottom <= item.top || rect.top >= item.bottom,
        "Batch control overlaps " + element.className);
    }
  };

  at("Initial workspace open");
  size(550, 460);
  launcher.click();
  assert(dialog.open, "workspace launcher did not open the dialog");
  at("Initial provider context", cursorStart);
  await until(() => providerContextRequests === 1, "expected a provider context probe");
  const slow = await take("Small workspace loading", cursorStart);
  const small = geometry();
  assert(small.cols === 1 && small.capacity < 24, "small workspace lost its single column");
  assert(slow.query.get("hangar") === "true", "slow request must include Hangar");
  assert(state.dataset.notification === "busy", "slow Hangar request lacks loading status");
  await clean();
  assert(!slow.signal.aborted, "loading notice cancelled Hangar");
  await finishPage("Small workspace loading", slow, cursorStart, small.capacity);
  assert(state.getBoundingClientRect().height === 0, "loading notification still occupies space after completion");
  await clean();

  at("Small workspace batch selection");
  const batchRect = batch.getBoundingClientRect(), searchRect = form.elements.q.getBoundingClientRect();
  assert(batchRect.width > 0 && batchRect.height > 0 && batchRect.left >= searchRect.right - 1 &&
    batchRect.right <= form.getBoundingClientRect().right + 1 &&
    batchRect.top < searchRect.bottom && batchRect.bottom > searchRect.top &&
    filters.every(filter => filter.getBoundingClientRect().top >= batchRect.bottom - 1),
    "Batch is outside the narrow search row");
  assert(batch.contains(document.elementFromPoint(batchRect.x + batchRect.width / 2, batchRect.y + batchRect.height / 2)),
    "Batch is covered in the narrow workspace");
  batch.focus();
  assert(document.activeElement === batch && batch.textContent === batchCount(0), "Batch is not accessible at 550x460");
  const smallCard = results.firstElementChild;
  const smallTitle = smallCard.querySelector("h3");
  smallTitle.textContent = "Long Discover project name ".repeat(12);
  const cardContent = batchCardContent(smallCard);
  const unselectedBounds = boundsOf(cardContent);
  assert(Math.abs(unselectedBounds[0][3] - 144) < 1, "Discover card height changed");
  setBatchMode("plugins.batch.select_projects");
  const check = smallCard.querySelector(".plugins-batch-check");
  assert(check.getClientRects().length && !check.disabled, "Batch checkbox is unavailable");
  assertSelectionGeometry(smallCard, check);
  assertBounds(cardContent, unselectedBounds, "Batch checkbox moved card content");
  check.focus();
  assert(document.activeElement === check, "Batch checkbox cannot receive focus");
  for (const key of ["Enter", " "]) {
    assert(check.dispatchEvent(new KeyboardEvent("keydown", {key, bubbles:true, cancelable:true})) && !overlay.open,
      "Keyboard input on the switch was intercepted by the project card");
  }
  // Synthetic key events do not generate the native checkbox activation click.
  check.dispatchEvent(new KeyboardEvent("keyup", {key:" ", bubbles:true, cancelable:true}));
  check.click();
  assert(!overlay.open, "Activation of the focused switch opened project details");
  await until(() => check.checked && !check.disabled && batch.textContent === batchCount(1), "Batch selection was not counted");
  setBatchMode("plugins.batch.stop_selecting");
  assert(isMarked(smallCard) && batch.textContent === batchCount(1), "Batch selection marker or count disappeared");
  assertSelectionGeometry(smallCard, smallCard.querySelector(".plugins-batch-mark"));
  assertBounds(cardContent, unselectedBounds, "Batch marker moved card content");
  assert(results.lastElementChild.getBoundingClientRect().bottom <= results.getBoundingClientRect().bottom + 1,
    "Batch selection clipped the last row");

  await resize("FHD resize / intermediate size", 1720, 900, cursorStart);
  await resize("FHD resize", 1850, 970, cursorStart);
  const fhdRequest = await take("FHD resize", cursorStart);
  const fhd = geometry();
  assert(fhd.cols >= 5 && fhd.rows >= 4 && fhd.width > 1800, "FHD workspace did not use its available area");
  assert(results.firstElementChild === smallCard, "resize cleared the accepted page before its replacement arrived");
  await finishPage("FHD resize", fhdRequest, cursorStart, fhd.capacity);
  const releaseRect = filters.at(-1).getBoundingClientRect(), desktopBatch = batch.getBoundingClientRect();
  assert(desktopBatch.left >= releaseRect.right - 1 && desktopBatch.top < releaseRect.bottom &&
    desktopBatch.bottom > releaseRect.top, "Desktop Batch is not beside the filters");
  const desktopElements = [form.elements.q, ...filters, results, results.firstElementChild, footer];
  const desktopBounds = boundsOf(desktopElements);
  batch.hidden = true;
  assertBounds(desktopElements, desktopBounds, "Desktop geometry changed with Batch present");
  batch.hidden = false;
  at("Desktop batch queue and confirmation");
  const desktopCard = results.firstElementChild, desktopTitle = desktopCard.querySelector("h3");
  desktopTitle.textContent = "Long Discover project name ".repeat(12);
  const desktopContent = batchCardContent(desktopCard), desktopContentBounds = boundsOf(desktopContent);
  assertSelectionGeometry(desktopCard, desktopCard.querySelector(".plugins-batch-mark"));
  const secondTitle = results.children[1].querySelector("h3");
  const originalTitleBounds = boundsOf([secondTitle]);
  batch.click();
  const [clear, select, browse, review] = actions();
  assert(actions().length === 4 && select.textContent === jvT("plugins.batch.select_projects") &&
    getComputedStyle(select).backgroundColor === getComputedStyle(review).backgroundColor &&
    getComputedStyle(select).backgroundColor !== getComputedStyle(browse).backgroundColor,
    "Select projects did not use the primary button style in the queue footer");
  const actionBounds = actions().map(action => action.getBoundingClientRect());
  const footerBounds = clear.parentElement.getBoundingClientRect();
  assert(actionBounds.every(rect => Math.abs(rect.top - actionBounds[0].top) < 1) &&
    Math.abs(actionBounds[0].left - footerBounds.left) < 1 &&
    Math.abs(actionBounds.at(-1).right - footerBounds.right) < 1, "Queue actions do not fit on one row with Clear all on the left");
  select.click();
  assertSelectionGeometry(desktopCard, desktopCard.querySelector(".plugins-batch-check"));
  setBatchMode("plugins.batch.stop_selecting");
  assertBounds([secondTitle], originalTitleBounds, "Ending selection did not restore the unselected title layout");
  assertBounds(desktopContent, desktopContentBounds, "Batch controls moved desktop card content");
  assert(geometry().capacity === fhd.capacity && count() === fhd.capacity, "Batch controls changed desktop pagination");
  batch.click();
  actions().at(-1).click();
  await until(() => overlay.querySelectorAll(".plugins-batch-confirm").length === 2, "Batch review did not show both confirmations");
  for (const confirmation of overlay.querySelectorAll(".plugins-batch-confirm")) {
    const [copy, input] = confirmation.children;
    const copyBounds = copy.getBoundingClientRect(), switchBounds = input.getBoundingClientRect();
    assert(copy.tagName === "SPAN" && input.labels[0] === confirmation &&
      Math.abs(switchBounds.left - copyBounds.right - 8) < 1 &&
      Math.abs(switchBounds.top + switchBounds.height / 2 - copyBounds.top - copyBounds.height / 2) < 1,
      "Batch confirmation switch is not centered immediately after its label text");
  }
  actions()[0].click();
  actions().at(-2).click();
  await clean();
  await resize("FHD resize within the same capacity", 1851, 970);
  assert(geometry().capacity === fhd.capacity, "fixture resize crossed a capacity boundary");
  await clean();

  await resize("4K resize", 3750, 1990, cursorStart);
  const first = await take("4K resize", cursorStart);
  const large = geometry();
  assert(large.cols >= 11 && large.rows >= 10, "4K workspace did not add sufficient columns and rows");
  equalPosition(first, cursorStart);
  const afterFirst = positionAfter(cursorStart, 24);
  first.reply(24, afterFirst);
  const second = await take("4K resize / continuation batch 2", afterFirst);
  assert(count() === 24 && state.dataset.notification === "busy" && prev.disabled && next.disabled, "first batch was not shown with pagination locked");
  next.click(); prev.click();
  await clean();
  equalPosition(second, afterFirst);
  const pageTwo = await finishPage("4K resize", second, cursorStart, large.capacity, 24);
  assert(label.textContent === "Page 1 of " + Math.ceil(960 / large.capacity), "label must use the raw upstream total");
  next.click();
  const nextPage = await take("Next logical page", pageTwo);
  equalPosition(nextPage, pageTwo);
  await finishPage("Next logical page", nextPage, pageTwo, large.capacity);
  assert(label.textContent.startsWith("Page 2 of ") && !prev.disabled, "Next did not move one logical page");
  assert(batch.textContent === batchCount(1) && ![...results.children].some(isMarked), "Next lost or transferred the Batch selection");
  prev.click();
  const previousPage = await take("Previous logical page", cursorStart);
  equalPosition(previousPage, cursorStart);
  await finishPage("Previous logical page", previousPage, cursorStart, large.capacity);
  assert(prev.disabled && label.textContent.startsWith("Page 1 of "), "Previous did not revisit the logical page start");
  assert(batch.textContent === batchCount(1) && isMarked(results.firstElementChild), "Previous lost the Batch selection");

  form.elements.q.value = "batch search";
  form.elements.q.dispatchEvent(new Event("input"));
  const batchSearch = await take("Search with a Batch selection", cursorStart);
  assert(batchSearch.query.get("q") === "batch search" && count() === 0 && batch.textContent === batchCount(1),
    "Search did not keep the Batch count while loading");
  batchSearch.reply(1);
  await until(() => count() === 1 && state.textContent === "", "Batch search results did not settle");
  assert(isMarked(results.firstElementChild) && batch.textContent === batchCount(1), "Search lost the Batch selection");

  const oldCard = results.firstElementChild;
  refresh();
  const refreshFirst = await take("Refresh with retained results", cursorStart);
  assert(results.firstElementChild === oldCard && state.dataset.notification === "busy", "refresh removed same-context results");
  const afterEmpty = positionAfter(cursorStart, 3);
  refreshFirst.reply(0, afterEmpty);
  const partial = await take("Refresh / continue after empty batch", afterEmpty);
  equalPosition(partial, afterEmpty);
  assert(results.firstElementChild === oldCard, "empty batch removed the retained page before results arrived");
  const afterPartial = positionAfter(afterEmpty, 4);
  partial.reply(4, afterPartial, "partial");
  const exhausted = await take("Refresh / continue after partial batch", afterPartial);
  equalPosition(exhausted, afterPartial);
  assert(count() === 4 && results.firstElementChild !== oldCard, "partial batch did not replace retained cards");
  exhausted.reply(0);
  await until(() => state.textContent === "", "partial results did not settle after exhaustion");
  assert(count() === 4 && next.disabled, "exhaustion removed accepted partial results or allowed Next");

  refresh();
  let sparse = cursorStart;
  for (let i = 0; i < 8; i++) {
    const empty = await take("Empty page / batch " + (i + 1) + " of 8", sparse);
    equalPosition(empty, sparse);
    sparse = positionAfter(sparse, 1);
    empty.reply(0, sparse);
  }
  await until(() => !next.disabled, "empty bounded page lost its continuation");
  assert(count() === 0 && state.textContent.includes("No "), "empty page did not report its state");
  await clean();
  next.click();
  const stalled = await take("Next after empty page / non-advancing cursor", sparse);
  equalPosition(stalled, sparse);
  stalled.reply(0, sparse);
  await until(() => state.dataset.notification === "error", "non-advancing cursor was not stopped");
  assert(next.disabled && !prev.disabled, "non-advancing continuation remained navigable");
  await clean();

  refresh();
  const accepted = await take("Refresh before a later batch failure", cursorStart);
  accepted.reply(24, afterFirst, "accepted");
  const failed = await take("Refresh / later batch failure", afterFirst);
  failed.fail();
  await until(() => state.dataset.notification === "error", "later batch failure was hidden");
  assert(count() === 24 && !next.disabled && prev.disabled &&
    state.textContent === "Hangar catalog is unavailable. Try again later." &&
    label.textContent.startsWith("Page 1 of "), "later failure damaged the accepted partial page");
  next.click();
  const retry = await take("Next after a later batch failure", afterFirst);
  equalPosition(retry, afterFirst);

  const obsolete = async (name, oldRequest, changeContext, verify) => {
    at(name, cursorStart);
    changeContext();
    const replacement = await take(name, cursorStart);
    assert(oldRequest.signal.aborted, "obsolete catalog request was not cancelled");
    assert(count() === 0, "old context cards remained visible");
    equalPosition(replacement, cursorStart);
    verify(replacement);
    replacement.reply(24, afterFirst, "current");
    const continuation = await take(name + " / continuation", afterFirst);
    oldRequest.reply(1, null, "obsolete");
    await clean();
    assert(count() === 24 && results.firstElementChild.querySelector("h3").textContent === "current:0",
      "late response replaced the new catalog context");
    return continuation;
  };
  const afterProvider = await obsolete("Hangar provider change", retry, () => change("hangar"), request =>
    assert(request.query.get("hangar") === "false", "Hangar selection was ignored"));
  const afterFilter = await obsolete("Compatibility filter change", afterProvider, () => change("compatible_only"), request =>
    assert(request.query.get("compatible_only") === "false", "compatibility filter was ignored"));
  const afterRelease = await obsolete("Release filter change", afterFilter, () => change("release_only"), request =>
    assert(request.query.get("release_only") === "false", "release filter was ignored"));
  const afterSearch = await obsolete("Search query change", afterRelease, () => {
    form.elements.q.value = "new query";
    form.elements.q.dispatchEvent(new Event("input"));
    assert(count() === 0, "old search results survived the live-search debounce");
  }, request => assert(request.query.get("q") === "new query", "new search text was ignored"));
  const afterServer = await obsolete("Selected server change / provider context", afterSearch, () => {
    selectedServer = "jv-fixture2";
    globalThis.justVoxelSelectionGeneration.plugins++;
    window.dispatchEvent(new CustomEvent("justvoxel:server-selection-changed", {detail:{workspace:"plugins"}}));
  }, request => assert(request.query.get("server") === "jv-fixture2" &&
      request.query.get("hangar") === "false" && form.elements.hangar.disabled, "selected Mods server context was not applied"));
  const afterCurseForge = await obsolete("CurseForge provider change", afterServer, () => change("curseforge"), request =>
    assert(request.query.get("curseforge") === "false", "CurseForge selection was ignored"));

  at("CurseForge configuration / leave Discover and submit");
  tab("curseforge-api");
  assert(afterCurseForge.signal.aborted, "switching tabs did not cancel Discover");
  const keyForm = dialog.querySelector("[data-curseforge-key-form]");
  dialog.querySelector("[data-curseforge-key]").value = "fixture-key";
  keyForm.requestSubmit();
  assert(typeof finishCurseForgeSave === "function", "fixture did not start the configuration request");
  tab("discover");
  const priorConfig = await take("CurseForge configuration / return to Discover", cursorStart);
  const afterConfig = await obsolete("CurseForge configuration / save completes", priorConfig, finishCurseForgeSave, request =>
    assert(request.query.get("server") === "jv-fixture2", "configuration refresh lost the selected server"));
  afterCurseForge.reply(1, null, "obsolete tab");
  await clean();
  assert(count() === 24, "late response from the previous tab changed results");

  await resize("Close while Discover is loading", 2000, 960);
  find("close").click();
  await until(() => afterConfig.signal.aborted, "close did not cancel collection");
  assert(!dialog.open && count() === 0, "close left catalog cards behind");
  await clean();
  launcher.click();
  const reopened = await take("Reopen / provider context and results", cursorStart);
  equalPosition(reopened, cursorStart);
  reopened.reply(1, null, "reopened");
  afterConfig.reply(1, null, "obsolete after close");
  await until(() => count() === 1, "reopened workspace did not show its result");
  await clean();
  assert(results.firstElementChild.querySelector("h3").textContent === "reopened:0", "closed workspace response reached the reopened workspace");
});
`

func TestPluginsInstalledReviewNeverRequestsInstallPlan(t *testing.T) {
	script := pluginWorkspaceScript(t)
	review := pluginScriptSection(t, script, "  const reviewPlugin =", "  const resumePluginInstall =")
	program := `
const assert=require("node:assert/strict");
let requests=0,infos=0;
const pluginRequest=()=>{requests++;throw new Error("installed project called install/plan")};
const stopPolling=()=>{throw new Error("installed project entered installation")};
` + review + `
(async()=>{
 for(const source of ["Modrinth","Hangar"])await reviewPlugin("123","new-catalog-release",{source,installed:true},()=>infos++);
 assert.equal(infos,2);assert.equal(requests,0);
})().catch(error=>{console.error(error);process.exitCode=1});
`
	if out, err := nodeTestCommand("-e", "globalThis.justVoxelSelectedURL = value => value; globalThis.acceptedServer = {content_kind: \"plugins\"}; globalThis.contentSingular = () => \"plugin\"; globalThis.contentPlural = () => \"plugins\";\n"+program).CombinedOutput(); err != nil {
		t.Fatalf("installed review guard: %v\n%s", err, out)
	}
}

func TestPluginsPlainPaginationAndSemanticBadgeStyles(t *testing.T) {
	script := pluginWorkspaceScript(t)
	header, _ := englishPresentationAsset("templates/header.html")
	css, _ := englishPresentationAsset("static/app.css")
	if !strings.Contains(string(header), `<span data-plugins-page>Page 1 of 1</span>`) {
		t.Fatal("plain page label missing")
	}
	for _, forbidden := range []string{"data-plugins-page-input", "data-plugins-page-total", "inputmode=", "jumpToPage", "Finding page", "reachableIndex", "(page - 1) * pageLimit", "(requestedPage - 1) * pageLimit"} {
		if strings.Contains(script, forbidden) || strings.Contains(string(header), forbidden) || strings.Contains(string(css), forbidden) {
			t.Fatal("page jump remains", forbidden)
		}
	}
	style := string(css)
	lightVersion := strings.Index(style, ".plugins-badge-version{color:#284f7d")
	if lightVersion < 0 {
		t.Fatal("Plugins light-theme version badge missing")
	}
	light := strings.LastIndex(style[:lightVersion], "@media(prefers-color-scheme:light)")
	if light < 0 {
		t.Fatal("light theme missing")
	}
	for _, semantic := range []string{"version", "server", "minecraft", "installed", "enabled", "disabled", "attention"} {
		selector := ".plugins-badge-" + semantic + "{color:"
		if !strings.Contains(style[:light], selector) || !strings.Contains(style[light:], selector) {
			t.Fatal("semantic dark/light treatment missing", semantic)
		}
	}
	for _, forbidden := range []string{"plugins-badge-Paper", "plugins-badge-Purpur", `server === "Paper"`, `server === "Purpur"`, `platform === "Paper"`, `platform === "Purpur"`} {
		if strings.Contains(script, forbidden) || strings.Contains(style, forbidden) {
			t.Fatal("server-specific styling", forbidden)
		}
	}
	if !strings.Contains(script, `panelAction("Install", () => applyPlugin(plan, project, uploads))`) {
		t.Fatal("top-right install action missing")
	}
}

func (f *fakePluginsWorkspaceAPI) MinecraftInstances(context.Context, string) ([]api.RegisteredMinecraftInstance, error) {
	ids := f.selectedIDs
	if ids == nil {
		ids = []string{"jv-family1"}
	}
	out := []api.RegisteredMinecraftInstance{}
	for _, id := range ids {
		out = append(out, api.RegisteredMinecraftInstance{ID: id, DisplayName: id})
	}
	return out, nil
}
func (f *fakePluginsWorkspaceAPI) MinecraftInstanceRuntimes(context.Context, string) ([]string, error) {
	if f.selectedIDs == nil {
		return []string{"jv-family1"}, nil
	}
	return f.selectedIDs, nil
}
func TestPluginsSelectedServerRequests(t *testing.T) {
	for _, tc := range []struct {
		query, want string
		status      int
	}{{"?server=jv-family1", "jv-family1", 200}, {"?server=jv-sibling1", "jv-sibling1", 200}, {"", "", 409}, {"?server=jv-stale1", "", 404}, {"?server=bad", "", 400}} {
		client := &fakePluginsWorkspaceAPI{selectedIDs: []string{"jv-family1", "jv-sibling1"}}
		client.role = "administrator"
		app, err := New(client, Config{})
		if err != nil {
			t.Fatal(err)
		}
		rr := httptest.NewRecorder()
		app.Handler().ServeHTTP(rr, authenticatedAdminRequest("GET", "/api/plugins/workspace/installed"+tc.query, ""))
		if rr.Code != tc.status || client.selectedSeen != tc.want {
			t.Fatal(tc, rr.Code, client.selectedSeen, rr.Body.String())
		}
	}
}

// Separate entry-point counters ensure source-resolved icons cannot silently
// fall back to the Modrinth/catalog-URL API method.
type pluginIconRoutingAPI struct {
	fakePluginsWorkspaceAPI
	sourceCalls                 int
	catalogIconCalls            int
	routedSource, routedProject string
}

func (f *pluginIconRoutingAPI) AdminPluginSourceIcon(_ context.Context, session, source, project string) (api.PluginIcon, error) {
	f.sourceCalls++
	f.routedSource, f.routedProject = source, project
	if session != "session-token" {
		return api.PluginIcon{}, api.ErrUnauthorized
	}
	return api.PluginIcon{ContentType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfixture")}, nil
}

func (f *pluginIconRoutingAPI) AdminPluginIcon(_ context.Context, session, project string, iconURL ...string) (api.PluginIcon, error) {
	f.catalogIconCalls++
	f.routedProject = project
	if session != "session-token" {
		return api.PluginIcon{}, api.ErrUnauthorized
	}
	return api.PluginIcon{ContentType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfixture")}, nil
}

func TestPluginsWorkspaceIconRoutesByAuthoritativeSource(t *testing.T) {
	for _, source := range []string{"CurseForge", "Hangar", "Modrinth"} {
		t.Run(source, func(t *testing.T) {
			client := &pluginIconRoutingAPI{}
			client.role = "administrator"
			app, err := New(client, Config{})
			if err != nil {
				t.Fatal(err)
			}
			rr := httptest.NewRecorder()
			query := url.Values{"source": {source}, "project_id": {"123"}}
			app.Handler().ServeHTTP(rr, authenticatedAdminRequest(http.MethodGet, "http://example/api/plugins/workspace/icon?"+query.Encode(), ""))
			if rr.Code != 200 || client.routedProject != "123" {
				t.Fatal("icon routing failed", rr.Code, client.routedProject)
			}
			if source == "Modrinth" {
				if client.catalogIconCalls != 1 || client.sourceCalls != 0 {
					t.Fatal("Modrinth route changed")
				}
			} else if client.sourceCalls != 1 || client.catalogIconCalls != 0 || client.routedSource != source {
				t.Fatal("source icon used catalog API", client.sourceCalls, client.catalogIconCalls, client.routedSource)
			}
		})
	}
}

func TestPluginDiagnosticLinksUseExactLogWithoutReload(t *testing.T) {
	script := pluginWorkspaceScript(t)
	link := pluginScriptSection(t, script, "  const resumePluginDiagnostic =", "  const panelError =")
	panel := pluginScriptSection(t, script, "  const panelError =", "  const showAddonOperation =")
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const pollOperation =")
	request := pluginScriptSection(t, script, "  const pluginRequest =", "  const resumePluginDiagnostic =")
	if !strings.Contains(panel, "pluginDiagnosticLink(error.diagnosticID)") || !strings.Contains(operation, "pluginDiagnosticLink(operation.operation_id)") {
		t.Fatal("exact diagnostic ID missing from a failure path")
	}
	if strings.Contains(link, "load()") || strings.Contains(link, "closePanel()") || strings.Contains(link, "workspaceWindow?.close()") {
		t.Fatal("diagnostic link must preserve the Plugins workspace and overlay")
	}
	css, err := englishPresentationAsset("static/app.css")
	if err != nil || !strings.Contains(string(css), ".plugins-diagnostic-link{display:flex;align-items:center;gap:.5rem}") {
		t.Fatal("diagnostic sentence and action must share a line", err)
	}
	full, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`requestedMigrationLog = { group: "Plugins", id };`, `await window.JustVoxelSystem.openTab("logs")`, `entry.category === requestedMigrationLog.group.toLowerCase() && entry.log_id === requestedMigrationLog.id`, `if (entry === requestedEntry)`, `button.click();`, `documentText.textContent = data;`, `if (sequence !== loadSequence || selectedFile !== identity || selectedGroup !== clickedGroup) return;`} {
		if !strings.Contains(string(full), want) {
			t.Fatal("System exact-log selection or stale-view protection missing", want)
		}
	}
	program := `
const assert = require("node:assert/strict");
class Node {
 constructor(tag="div", value="", className="") { this.tag=tag; this.textContent=value; this.className=className; this.children=[]; this.classList={add(){}}; }
 append(...nodes){this.children.push(...nodes);} setAttribute(){} querySelector(){return new Node("h3");}
}
let events=[], opened=[], operationViewID=null, operationIdentity=null;
const panel={hidden:true, open:false, dataset:{}, close(){this.open=false;}};
const panelBody=new Node(), panelFooter=new Node("footer"), popupTitle=new Node("h2"), pluginsDialog={open:true};
const systemWorkspaceDialog={open:false};
const jvOpenPopup=dialog=>{dialog.open=true;};
const showPanel=()=>{panel.hidden=false;panel.open=true;panelBody.children=[];panelFooter.children=[];};
const text=(tag,value,className)=>new Node(tag,value,className);
const panelAction=(label,click)=>Object.assign(new Node("button",label),{click});
const panelDismiss=(label="Close", click=closePanel)=>panelAction(label,click);
const overlayActions=(...buttons)=>{panelFooter.children=buttons;return panelFooter;};
const overlayHeader=()=>{}, closePanel=()=>{throw Error("overlay-only close");}, load=()=>{throw Error("Plugins reload");};
const workspaceWindow={close(){events.push("close-plugins");panel.hidden=true;}};
let canOpenSystem=true;
const window={JustVoxelSystem:{openPluginLogs(id){
 assert.equal(panel.open,false,"System needs the native modal to release the document");
 if(canOpenSystem) {systemWorkspaceDialog.open=true;events.push("open-system-plugins");opened.push(id);}
}},location:{assign(){throw Error("unexpected authentication redirect");}}};
const document={querySelector(){return null;},createElement:tag=>new Node(tag)};
globalThis.justVoxelSelectionGeneration={plugins:1};
globalThis.justVoxelSelectedURL=value=>value;
globalThis.justVoxelStaleSelection=()=>Object.assign(new Error("stale"),{staleSelection:true});
const contentSingular=()=>"plugin";
const id="12345678-1234-4234-8234-123456789abc";
let status=409, payload={error:"Downloaded artifact size did not match CurseForge metadata",diagnostic_id:id};
const fetch=async()=>({ok:false,status,json:async()=>payload});
` + request + link + panel + operation + `
async function followExactLink(){
 const row=panelBody.children.find(node=>node.className==="plugins-diagnostic-link");
 assert(row); assert.equal(row.tag,"p");
 assert.equal(row.textContent,"See System -> Logs -> Plugins for diagnostic details. ");
 assert.equal(row.children.length,1);assert.equal(row.children[0].textContent,"Open Plugins logs");
 const children=[...panelBody.children], actions=[...panelFooter.children], view=operationViewID;
 events=[];
 await row.children[0].click();
 assert.deepEqual(events,["open-system-plugins"]);
 assert(!events.includes("close-plugins"));
 assert.equal(panel.hidden,false);
 assert.equal(panel.open,false);
 assert.equal(opened.at(-1),id);
 systemWorkspaceDialog.open=false;
 resumePluginDiagnostic();
 assert.equal(panel.open,true);
 assert.deepEqual(panelBody.children,children);
 assert.deepEqual(panelFooter.children,actions);
 assert.equal(operationViewID,view);
 canOpenSystem=false;
 await row.children[0].click();
 assert.equal(panel.open,true,"a refused log view must restore the popup");
 canOpenSystem=true;
}
(async()=>{
 for(const state of ["failed","rolled_back","needs_attention"]){
  showOperation({operation_type:"plugin_install",operation_id:id,state,status:"Installation did not complete"});await followExactLink();
 }
 let failure;
 try{await pluginRequest("install/plan",{source:"CurseForge",project_id:"10",version_id:"20"});}catch(error){failure=error;}
 assert.equal(failure.diagnosticID,id);panelError(failure);await followExactLink();
 panelError(new Error("No recorded diagnostic"));assert(!panelBody.children.some(node=>node.className==="plugins-diagnostic-link"));
 payload={error:"Bad metadata",diagnostic_id:"../unsafe"};
 try{await pluginRequest("install/plan",{});}catch(error){assert.equal(error.diagnosticID,undefined);}
})().catch(error=>{console.error(error);process.exitCode=1;});
`
	if output, err := nodeTestCommand("-e", program).CombinedOutput(); err != nil {
		t.Fatalf("exact diagnostic navigation: %v\n%s", err, output)
	}
}

func TestPluginWorkspaceDiagnosticErrorPayload(t *testing.T) {
	app := &App{}
	id := "12345678-1234-4234-8234-123456789abc"
	for _, candidate := range []string{id, "../unsafe", ""} {
		rr := httptest.NewRecorder()
		app.writePluginWorkspaceAPIError(rr, &api.ResponseError{StatusCode: 409, Message: "CurseForge artifact download returned HTTP 503", DiagnosticID: candidate}, "Review failed")
		var payload struct {
			Error string `json:"error"`
			ID    string `json:"diagnostic_id"`
		}
		if json.Unmarshal(rr.Body.Bytes(), &payload) != nil || rr.Code != 409 || !strings.Contains(payload.Error, "HTTP 503") {
			t.Fatal(rr.Code, rr.Body.String())
		}
		want := ""
		if candidate == id {
			want = id
		}
		if payload.ID != want {
			t.Fatal("unsafe or missing diagnostic identity", rr.Body.String())
		}
	}
}

func TestModCompatibilityPreflightHidesInstall(t *testing.T) {
	script := pluginWorkspaceScript(t)
	review := pluginScriptSection(t, script, "  const reviewPlugin =", "  const resumePluginInstall =")
	program := `
const assert = require("node:assert/strict");
let installGeneration=0, installController, installActions=0;
const reason="Client-only mod — not available for this dedicated server.";
const requests=[], results=[], loading=[];
const contentSingular=()=>"mod", stopPolling=()=>{}, showPanel=()=>{}, closePanel=()=>{};
const text=(tag,value)=>({tag,textContent:value});
const panelBody={append:(node)=>loading.push(node.textContent)};
const overlayActions=()=>{};
const panelAction=(label)=>{if(label==="Install")installActions++;return {label}};
const panelDismiss=()=>({});
const blockPluginInstall=async()=>false;
const pluginRequest=async(path)=>{requests.push(path);return {install_available:false,compatibility:reason}};
const panelError=(error)=>{throw error};
` + review + `
(async()=>{
 await reviewPlugin("10","20",{source:"CurseForge"},reason=>results.push(reason));
 assert.deepEqual(requests,["install/plan"]);
 assert.deepEqual(results,[reason]);
 assert.deepEqual(loading,["Preparing installation review…"]);
 assert.equal(installActions,0);
})().catch(error=>{console.error(error);process.exitCode=1});
`
	command := nodeTestCommand("-e", program)
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("client-only mod detail offered Install: %v\n%s", err, out)
	}
}

// Exercise the actual presentation helpers and submission callbacks together.
// This covers source behavior only; rendered acceptance belongs in the VM.
func TestPluginsWorkspaceProjectIdentityThroughOperationsAndErrors(t *testing.T) {
	script := pluginWorkspaceScript(t)
	identity := pluginScriptSection(t, script, "  const identityTile =", "  const overlaySection =")
	panel := pluginScriptSection(t, script, "  const showPanel =", "  const pluginAction =")
	manage := pluginScriptSection(t, script, "  const reviewManagedPlugin =", "  const pluginRequest =")
	errors := pluginScriptSection(t, script, "  const resumePluginDiagnostic =", "  const showAddonOperation =")
	operation := pluginScriptSection(t, script, "  const showOperation =", "  const resumeActiveOperation =")
	install := pluginScriptSection(t, script, "  const applyPlugin =", "  const readableSize =")
	review := pluginScriptSection(t, script, "  const reviewPlugin =", "  const resumePluginInstall =")
	program := `
const assert = require("node:assert/strict");
class Node {
 constructor(tag="div") {
  this.tag=tag; this.children=[]; this.dataset={}; this.listeners={}; this.textContent="";
  this.hidden=false; this.style={setProperty(){}}; this.attributes={};
  const values=new Set();
  this.classList={add:v=>values.add(v),remove:v=>values.delete(v),contains:v=>values.has(v),toggle:(v,on)=>on?values.add(v):values.delete(v)};
 }
 append(...nodes){for(const node of nodes){node.parent=this;this.children.push(node);}}
 replaceChildren(...nodes){this.children=[];this.append(...nodes);}
 remove(){this.parent.children=this.parent.children.filter(node=>node!==this);}
 addEventListener(name,fn){this.listeners[name]=fn;}
 setAttribute(name,value){this.attributes[name]=value;}
 focus(){} contains(){return false;}
 get lastElementChild(){return this.children.at(-1);}
 querySelector(selector){return flatten(this).find(n=>selector==="button"?n.tag==="button":n.tag==="h3");}
 querySelectorAll(){return [];}
}
const flatten=node=>[node,...node.children.flatMap(flatten)];
const document={activeElement:null,createElement:tag=>Object.assign(new Node(tag), {files:[]})};
class FormData extends Map { append(key,value){this.set(key,value);} }
const queueMicrotask=()=>{}, setTimeout=()=>1, clearTimeout=()=>{};
let acceptedServer, operationIdentity=null, operationViewID=null, installGeneration=0, installController=null, pollTimer=null;
let returnFocus=null, closed=0, requested=[], responsePlan, responseOperation, failureRoute=null;
const panel=new Node(), panelBody=new Node(), panelFooter=new Node("footer"), popupTitle=new Node("h2"), workspaceShell={}, pluginsDialog={open:true, querySelector:()=>({click(){}})};
const systemWorkspaceDialog={open:false};
panel.close=()=>{panel.open=false;};
const jvOpenPopup = dialog => { dialog.open = true; };
panel.hidden=true;
const contentSingular=()=>acceptedServer.content_kind==="mods"?"mod":"plugin";
const text=(tag,value,className="")=>Object.assign(new Node(tag),{textContent:value,className});
const pluginBadge=(value,className)=>text("span",value,className);
const overlayActions=(...buttons)=>{panelFooter.replaceChildren(...buttons);return panelFooter;};
const overlaySection=label=>{const node=text("section",label);panelBody.append(node);return node;};
const infoRows=()=>()=>{}, dependencyGroups=()=>new Node(), readableSize=()=>"1 B";
const closePanel=()=>{closed++;panel.hidden=true;operationViewID=null;}, returnToInstalled=()=>{}, load=()=>{};
const stopPolling=()=>{++installGeneration;};
const blockPluginInstall=async()=>false;
const pluginAction=(label,action)=>panelAction(label,action);
const diagnosticID="12345678-1234-4234-8234-123456789abc", opened=[];
const window={JustVoxelSystem:{openPluginLogs:id=>opened.push(id)}};
const failure=new Error("CurseForge official artifact URL is unsafe"); failure.diagnosticID=diagnosticID;
const pluginRequest=async(route,body)=>{
 requested.push({route,body});
 if(route===failureRoute)throw failure;
 if(route.endsWith("/plan"))return responsePlan;
 return {operation:responseOperation};
};
` + identity + panel + errors + operation + install + review + manage + `
function headerIdentity(name,source,id){
 const header=panelBody.children[0];
 assert.equal(header.className,"plugins-overlay-header");
 assert.equal(popupTitle.textContent,name,"literal selectable project title");
 const tile=flatten(header).find(n=>n.className==="plugins-icon-tile");
 assert.equal(tile.textContent,Array.from(name).slice(0,2).join("").toUpperCase());
 const image=tile.children.find(n=>n.tag==="img");
 assert(image,"known provider logo must use shared icon helper");
 const url=new URL(image.src,"https://appliance.example");
 assert.equal(url.origin,"https://appliance.example");
 assert.equal(url.pathname,"/api/plugins/workspace/icon");
 assert.equal(url.searchParams.get("source"),source);
 assert.equal(url.searchParams.get("project_id"),id);
 if(source!=="Modrinth")assert.equal(url.searchParams.has("icon_url"),false);
 return {header,tile,image};
}
function button(label){const node=[...flatten(panelBody),...flatten(panelFooter)].find(n=>n.tag==="button"&&n.textContent===label);assert(node,label);return node;}
function verifyStages(op,name,source,id){
 const original=headerIdentity(name,source,id);
 const captured=operationIdentity;
 for(const stage of ["backup","installing","restarting","verifying"]){
  showOperation({...op,stage});
  assert.equal(panelBody.children[0],original.header);
  assert.equal(operationIdentity,captured);
 }
 for(const state of ["succeeded","rolled_back","failed","needs_attention"]){
  showOperation({...op,state});
  assert.equal(headerIdentity(name,source,id).header,original.header);
  assert.equal(operationIdentity,captured);
 }
 return original;
}
(async()=>{
 for(const kind of ["plugins","mods"])for(const source of ["Modrinth","Hangar","CurseForge"]){
  acceptedServer={content_kind:kind};
  const project={title:"Adventure Mode Bypass",source,project_id:"123",icon_project_id:"123",icon_url:source==="Modrinth"?"https://cdn.modrinth.com/data/123/icon.png":source==="CurseForge"?"https://media.forgecdn.net/avatars/1/2/icon.png":"https://hangarcdn.papermc.io/icon.png"};
  responsePlan={source,project_id:"123",project_name:project.title,version_id:"release",version_number:"1.0",server:{content_kind:kind},artifacts:[]};
  responseOperation={operation_type:"plugin_install",operation_id:source+kind,state:"running",stage:"backup",status:"Backing up"};
  await reviewPlugin("123","release",project);
  const reviewed=headerIdentity(project.title,source,"123");
  const reviewURL=reviewed.image.src;
  assert.equal(flatten(panelBody).filter(n=>n.type==="file").length,0);
  await button("Install").listeners.click();
  assert(!(requested.at(-1).body instanceof FormData),"automatic apply should use its ordinary request");
  assert.equal(operationIdentity.name,project.title);
  assert.equal(operationIdentity.source,source);
  assert.equal(operationIdentity.project_id,"123");
  assert.equal(operationIdentity.icon_url,project.icon_url);
  assert.equal(operationIdentity.icon_project_id,project.icon_project_id);
  const progressHeader=panelBody.children[0], capturedIdentity=operationIdentity;
  await pollOperation(responseOperation.operation_id,installGeneration);
  assert.equal(panelBody.children[0],progressHeader,"polling must retain the header node");
  assert.equal(operationIdentity,capturedIdentity);
  assert.equal(headerIdentity(project.title,source,"123").image.src,reviewURL);
  assert(flatten(panelBody).some(n=>n.textContent==="Installing "+contentSingular()));
  const original=verifyStages(responseOperation,project.title,source,"123");
  showOperation({...responseOperation,state:"succeeded"});
  assert(flatten(panelBody).some(n=>n.textContent===(kind==="mods"?"Mods installed":"Plugins installed")));
  const captured=operationIdentity;
  await applyPlugin({...responsePlan,project_name:"Replacement title"},project);
  assert.equal(operationIdentity,captured,"same operation ID must keep captured identity");
  showOperation({...responseOperation,operation_id:"unrelated"});
  assert.notEqual(panelBody.children[0],original.header);
  assert.notEqual(popupTitle.textContent,project.title,"different operation cannot inherit identity");
  failureRoute="install/plan";
  await reviewPlugin("123","release",project);
  const failed=headerIdentity(project.title,source,"123");
  const generic=flatten(panelBody).find(n=>n.textContent==="Plugin operation could not continue");
  const reason=flatten(panelBody).find(n=>n.textContent===failure.message);
  assert.equal(generic.tag,"p");assert.equal(reason.tag,"p");assert.equal(generic.className,reason.className);
  assert.equal(flatten(panelBody).filter(n=>n.tag==="h3").length,0,"project name appears only in the shared heading");
  const diagnostic=flatten(panelBody).find(n=>n.className==="plugins-diagnostic-link");
  assert.equal(diagnostic.textContent,"See System -> Logs -> Plugins for diagnostic details. ");
  const snapshot=[...panelBody.children];button("Open Plugins logs").listeners.click();
  assert.equal(opened.at(-1),diagnosticID);assert.deepEqual(panelBody.children,snapshot);
  failed.image.listeners.error();
  if(failed.tile.children.length)failed.image.listeners.error();
  assert.equal(failed.tile.children.length,0);assert.equal(failed.tile.textContent,"AD");
  const before=closed;button("Done").listeners.click();assert.equal(closed,before+1);
  failureRoute="install";
  await applyPlugin(responsePlan,project);headerIdentity(project.title,source,"123");
  failureRoute=null;
  // Installed uses its exact visible name, including the filename fallback.
  for(const action of kind==="mods"?["remove"]:["enable","disable","remove"])for(const useIconID of [false,true]){
   const plugin={source,version:"1.0",filename:"example.jar",name:useIconID?"":"Installed project",project_id:useIconID?undefined:"123",icon_project_id:useIconID?"123":undefined};
   responsePlan={source,project_id:"123",project_name:"Plan title",action,state:"enabled"};
   responseOperation={operation_type:"plugin_"+action,operation_id:source+kind+action+useIconID,state:"running",stage:"changing",status:"Changing"};
   await reviewManagedPlugin(plugin,action);
   const name=plugin.name||plugin.filename;
   headerIdentity(name,source,"123");
   if(action==="remove"){
    const slider=flatten(panelBody).find(n=>n.type==="range"), confirm=flatten(panelBody).find(n=>n.type==="checkbox");
    slider.value="100";slider.listeners.input();confirm.checked=true;confirm.listeners.change();
   }
   const apply=button(action[0].toUpperCase()+action.slice(1));assert.equal(apply.disabled,false);
   await apply.listeners.click();
   assert.equal(operationIdentity.project_id,plugin.project_id);
   assert.equal(operationIdentity.icon_project_id,plugin.icon_project_id);
   verifyStages(responseOperation,name,source,"123");
   failureRoute="manage/plan";
   await reviewManagedPlugin(plugin,action);headerIdentity(name,source,"123");
   failureRoute=null;
  }
 }
 // Restricted files remain in the same review and require every exact JAR.
 acceptedServer={content_kind:"mods"};
 const curseForgeProject={title:"Restricted project",source:"CurseForge",project_id:"10"};
 responsePlan={source:"CurseForge",project_id:"10",project_name:curseForgeProject.title,version_id:"20",version_number:"1",plan_fingerprint:"reviewed",confirmation_required:true,online:1,players:["Alex"],server:{content_kind:"mods"},artifacts:[
  {project_id:"10",version_id:"20",project_name:"Restricted project",filename:"root.jar",size:321,requested:true,upload_required:true},
  {project_id:"11",version_id:"21",project_name:"Dependency",filename:"dependency.jar",size:444,upload_required:true},
  {project_id:"12",version_id:"22",project_name:"Automatic",filename:"auto.jar",size:555},
 ]};
 responseOperation={operation_type:"plugin_install",operation_id:"restricted",stage:"downloading",state:"running"};
 await reviewPlugin("10","20",curseForgeProject);
 const inputs=flatten(panelBody).filter(n=>n.type==="file"), install=button("Install");
 assert.equal(inputs.length,2);assert.equal(install.disabled,true);
 assert.equal(inputs[0].parent.textContent,"Restricted project · root.jar · 321 B");
 assert.equal(inputs[1].parent.textContent,"Dependency · dependency.jar · 444 B");
 assert.equal(flatten(panelBody).filter(n=>n.textContent==="CurseForge cannot provide this JAR to JustVoxel automatically. Download the selected file from CurseForge and provide the exact JAR below.").length,2);
 const requestCount=requested.length;
 const rootJar={name:"root.jar"}, dependencyJar={name:"dependency.jar"};
 inputs[0].files=[rootJar];inputs[0].listeners.change();
 assert.equal(install.disabled,true);await install.listeners.click();assert.equal(requested.length,requestCount);
 inputs[1].files=[dependencyJar];inputs[1].listeners.change();
 assert.equal(install.disabled,false);
 await install.listeners.click();
 const upload=requested.at(-1).body;
 assert(upload instanceof FormData);
 assert.deepEqual(Object.fromEntries(upload),{source:"CurseForge",project_id:"10",version_id:"20",plan_fingerprint:"reviewed",confirm_players:"true",jar_10_20:rootJar,jar_11_21:dependencyJar});
 // Mismatched provider/project metadata cannot supply an installation icon.
 acceptedServer={content_kind:"plugins"};
 responsePlan={source:"Modrinth",project_id:"123",project_name:"Authoritative plan",version_id:"release"};
 for(const project of [{source:"Hangar",project_id:"123",icon_url:"unexpected"},{source:"Modrinth",project_id:"456",icon_url:"unexpected"}]){
  responseOperation={operation_type:"plugin_install",operation_id:JSON.stringify(project),state:"running"};
  await applyPlugin(responsePlan,project);
  assert.equal(operationIdentity.icon_url,undefined);
  assert.equal(requested.at(-1).body.project_id,"123");assert.equal(requested.at(-1).body.source,"Modrinth");
 }
 // A polling failure can carry only the identity bound to the polled operation.
 failureRoute="operation?id="+encodeURIComponent(responseOperation.operation_id);
 await pollOperation(responseOperation.operation_id,installGeneration);
 headerIdentity("Authoritative plan","Modrinth","123");
 failureRoute="operation?id=unknown";
 await pollOperation("unknown",installGeneration);
 assert(!flatten(panelBody).some(n=>n.tag==="header"));
})().catch(error=>{console.error(error);process.exitCode=1;});
`
	if output, err := nodeTestCommand("-e", program).CombinedOutput(); err != nil {
		t.Fatalf("project presentation lifecycle: %v\n%s", err, output)
	}
}
