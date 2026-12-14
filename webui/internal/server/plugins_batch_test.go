package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/home-server-project/justvoxel-webui/internal/api"
)

const batchWebParentID = "12345678-1234-4123-8123-123456789abc"
const batchWebChildID = "12345678-1234-4123-8123-123456789abd"

type fakeWebPluginBatch struct {
	fakePluginsInstallAPI
	reviews, applies int
	review           api.PluginBatchReviewRequest
	apply            api.PluginBatchApplyRequest
	instance         string
	currentChild     bool
}

func (f *fakeWebPluginBatch) AdminPluginBatchReview(ctx context.Context, session string, in api.PluginBatchReviewRequest) (api.PluginBatchReview, error) {
	f.reviews++
	f.review = in
	f.instance = api.MinecraftMaintenanceInstance(ctx)
	return api.PluginBatchReview{ReviewID: batchWebParentID, Server: api.PluginServerContext{InstanceID: f.instance},
		SequentialMaintenanceConfirmationRequired: true, Items: []api.PluginBatchItem{{PluginBatchSelection: in.Selections[0], Outcome: "ready"}}}, nil
}

func (f *fakeWebPluginBatch) AdminPluginBatchApply(ctx context.Context, session string, in api.PluginBatchApplyRequest) (api.PersistentOperationResponse, error) {
	f.applies++
	f.apply = in
	if !in.ConfirmPlayers {
		return api.PersistentOperationResponse{}, &api.ResponseError{StatusCode: 409,
			PluginBatchPlayers: &api.PluginBatchPlayerConfirmation{ConfirmationRequired: true, Online: 1, Players: []string{"Alex"}}}
	}
	return f.AdminPluginBatchStatus(ctx, session, in.ReviewID)
}

func (f *fakeWebPluginBatch) AdminPluginBatchStatus(_ context.Context, _ string, id string) (api.PersistentOperationResponse, error) {
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{OperationID: id, InstanceID: f.instance,
		OperationType: "plugin_batch_install", State: "running",
		Batch: &api.PluginBatchReport{Server: api.PluginServerContext{InstanceID: f.instance},
			Outcome: "running", Items: []api.PluginBatchItem{{OperationID: batchWebChildID, Outcome: "in_progress"}}}}}, nil
}

func (f *fakeWebPluginBatch) AdminCurrentPluginOperation(ctx context.Context, session string) (api.PersistentOperationResponse, error) {
	if f.currentChild {
		return f.AdminOperation(ctx, session, batchWebChildID)
	}
	return f.AdminPluginBatchStatus(ctx, session, batchWebParentID)
}

func (f *fakeWebPluginBatch) AdminOperation(_ context.Context, _ string, id string) (api.PersistentOperationResponse, error) {
	return api.PersistentOperationResponse{Operation: &api.PersistentOperation{OperationID: id, InstanceID: f.instance,
		State: "needs_attention", OperationType: "plugin_install", BatchParent: batchWebParentID}}, nil
}

func TestPluginBatchWorkspaceRoutesAndRecovery(t *testing.T) {
	const base = "http://example/api/plugins/workspace/"
	client := &fakeWebPluginBatch{}
	client.selectedIDs = []string{"jv-family1", "jv-family2"}
	app, err := New(client, Config{})
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, route, instance string, form url.Values, expected int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := authenticatedAdminRequest(method, base+route, form.Encode())
		q := r.URL.Query()
		q.Set("server", instance)
		r.URL.RawQuery = q.Encode()
		app.Handler().ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s %s: got %d, want %d: %s", method, route, w.Code, expected, w.Body)
		}
		return w
	}
	review := url.Values{"csrf": {"csrf-token"}, "selections": {`[{"source":"Hangar","project_id":"91","version_id":"1","target":"plugins"}]`}}
	apply := url.Values{"csrf": {"csrf-token"}, "review_id": {batchWebParentID}, "confirm_sequential_maintenance": {"true"}, "confirm_players": {"false"}}
	client.role = "operator"
	call(http.MethodPost, "batch-install/review", "jv-family1", review, 403)
	call(http.MethodPost, "batch-install/apply", "jv-family1", apply, 403)
	call(http.MethodGet, "batch-install/"+batchWebParentID, "jv-family1", nil, 403)
	client.role = "administrator"
	review.Set("csrf", "wrong")
	call(http.MethodPost, "batch-install/review", "jv-family1", review, 403)
	apply.Set("csrf", "wrong")
	call(http.MethodPost, "batch-install/apply", "jv-family1", apply, 403)
	if client.reviews != 0 || client.applies != 0 {
		t.Fatal("refused requests reached the Agent")
	}
	review.Set("csrf", "csrf-token")
	call(http.MethodPost, "batch-install/review", "jv-family1", review, 200)
	want := api.PluginBatchSelection{PluginInstallRequest: api.PluginInstallRequest{Source: "Hangar", ProjectID: "91", VersionID: "1"}, Target: "plugins"}
	if client.instance != "jv-family1" || len(client.review.Selections) != 1 || client.review.Selections[0] != want {
		t.Fatalf("exact selection not forwarded: %+v", client.review)
	}
	apply.Set("csrf", "csrf-token")
	apply.Set("confirm_sequential_maintenance", "false")
	call(http.MethodPost, "batch-install/apply", "jv-family1", apply, 400)
	apply.Set("confirm_sequential_maintenance", "true")
	w := call(http.MethodPost, "batch-install/apply", "jv-family1", apply, 409)
	var players api.PluginBatchPlayerConfirmation
	if json.Unmarshal(w.Body.Bytes(), &players) != nil || !players.ConfirmationRequired || len(players.Players) != 1 {
		t.Fatal("player confirmation lost", w.Body)
	}
	apply.Set("confirm_players", "true")
	call(http.MethodPost, "batch-install/apply", "jv-family1", apply, 202)
	if client.applies != 2 || client.apply.ReviewID != batchWebParentID || !client.apply.ConfirmSequentialMaintenance || !client.apply.ConfirmPlayers {
		t.Fatalf("missing explicit confirmation: %+v", client.apply)
	}
	w = call(http.MethodGet, "operation", "jv-family1", nil, 200)
	if !strings.Contains(w.Body.String(), "plugin_batch_install") || !strings.Contains(w.Body.String(), batchWebChildID) {
		t.Fatal("active batch not returned by discovery", w.Body)
	}
	call(http.MethodGet, "batch-install/"+batchWebParentID, "jv-family2", nil, 404)
	call(http.MethodGet, "operation", "jv-family2", nil, 404)
	client.currentChild = true
	w = call(http.MethodGet, "operation", "jv-family1", nil, 200)
	if !strings.Contains(w.Body.String(), `"batch_parent":"`+batchWebParentID+`"`) {
		t.Fatal("child's parent is missing from recovery discovery", w.Body)
	}
	call(http.MethodGet, "install-operation?id="+batchWebChildID, "jv-family1", nil, 200)
}

func TestPluginBatchTranslationsAndVisualScope(t *testing.T) {
	for _, locale := range supportedLocales {
		data, err := assets.ReadFile("locales/" + locale + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var messages map[string]string
		if err := json.Unmarshal(data, &messages); err != nil {
			t.Fatal(err)
		}
		for key, source := range catalogs["en"] {
			if strings.HasPrefix(key, "plugins.batch.") {
				value := messages[key]
				if strings.TrimSpace(value) == "" || placeholders(value) != placeholders(source) {
					t.Errorf("%s is missing a compatible translation for %s", locale, key)
				}
				if locale != "en" && value == source && len(strings.Fields(value)) >= 4 {
					t.Errorf("%s uses an English fallback for %s", locale, key)
				}
			}
		}
	}
	template, _ := assets.ReadFile("templates/header.html")
	if !strings.Contains(string(template), `name="release_only" type="checkbox" checked>{{t "ui.b262260fea22"}}</label>
            </div>
            <button type="button" class="secondary" data-plugins-batch`) {
		t.Fatal("the batch button must be next to the existing filters")
	}
	css, _ := assets.ReadFile("static/app.css")
	for _, want := range []string{
		`.plugins-result-card{display:flex;flex-direction:column;height:var(--plugins-card-height);`,
		`.plugins-workspace-body:has(>.plugins-search:not([hidden]))>.plugins-results{grid-template-columns:repeat(auto-fill,minmax(min(100%,285px),1fr));`,
		`.plugins-result-card>.plugins-card-badges{flex:none;flex-wrap:nowrap;height:24px;`,
		`.plugins-result-card.is-batch-selected{border-color:var(--jv-success)}`,
		`.plugins-install-panel .jv-popup-actions>.plugins-batch-leading{margin-inline-end:auto}`,
	} {
		if !strings.Contains(string(css), want) {
			t.Errorf("missing protected or batch styling %s", want)
		}
	}
}

func TestPluginBatchBrowserQueueAndProgress(t *testing.T) {
	scriptBytes, err := assets.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(scriptBytes)
	batch := pluginScriptSection(t, script, "  const batchText =", `  batchButton.addEventListener("click"`)
	resume := pluginScriptSection(t, script, "  const resumeActiveOperation =", "  const blockPluginInstall =")
	request := pluginScriptSection(t, script, "  const pluginRequest =", "  const panelError =")
	systemLogs := pluginScriptSection(t, script, "    openPluginLogs: async", "    openTab: async")
	program := `
const assert = require("node:assert/strict");
class Node {
  constructor(tag, value = "", className = "") {
    this.tag = tag; this.textContent = value; this.className = className;
    this.children = []; this.events = {}; this.attrs = {};
    this.classes = new Set();
    this.classList = {add: key => this.classes.add(key), toggle: (key, value) => value ? this.classes.add(key) : this.classes.delete(key)};
  }
  append(...nodes) { this.children.push(...nodes); }
  appendChild(node) { this.append(node); return node; }
  prepend(node) { this.children.unshift(node); }
  replaceChildren(...nodes) { this.children = nodes; }
  contains(node) { return this.all().includes(node); }
  querySelectorAll(selector) { return this.children.filter(node => node.classes.has(selector.slice(1))); }
  get lastElementChild() { return this.children.at(-1); }
  setAttribute(key, value) { this.attrs[key] = value; }
  addEventListener(key, fn) { this.events[key] = fn; }
  click() { return this.events.click?.(); }
  all() { return [this, ...this.children.flatMap(node => node.all())]; }
}
const document = {createElement: tag => new Node(tag), querySelector: () => ({value:"csrf-token"})};
const text = (tag, value, className) => new Node(tag, value, className);
const jvT = (key, values) => values ? key + " " + Object.values(values).join(" ") : key;
const jvS = value => value, jvNotify = (node, _, message) => { node.textContent = message; };
const batchControl = new Node("button"), form = {querySelector: () => batchControl}, results = new Node("div"), state = new Node("p");
const panelBody = new Node("div"), panelFooter = new Node("footer");
const pluginsDialog = {open:true, querySelector: () => ({textContent: "Family"})};
const panelAction = (label, fn, secondary = false) => { const node = text("button", label, secondary ? "secondary" : ""); node.addEventListener("click", fn); return node; };
const panelDismiss = (label, fn = closePanel, secondary = true) => panelAction(label, fn, secondary);
const overlayActions = (...buttons) => panelFooter.replaceChildren(...buttons);
const showPanel = () => { panelBody.replaceChildren(); panelFooter.replaceChildren(); };
let installGeneration = 0, installController, pollTimer, operationViewID, refreshed = 0, closed = 0, timer;
const stopPolling = () => { ++installGeneration; installController?.abort(); timer = null; };
const setTimeout = (fn) => { timer = fn; return 1; };
const closePanel = () => { closed++; stopPolling(); };
const load = () => refreshed++;
const infoRows = root => (label, value) => root.append(text("p", label + "=" + value));
const blockPluginInstall = async () => false;
const pluginOperationSettled = operation => ["succeeded","rolled_back","resolved"].includes(operation.state);
const logVisits = [], systemWorkspaceDialog = {open:false};
let runtimeSelected = true, requestedRuntime = {}, requestedMigrationLog;
const panel = {open:true, hidden:false, dataset:{}, close() { this.open = false; }};
const jvOpenPopup = dialog => { dialog.open = true; };
const window = {JustVoxelSystem:{
` + systemLogs + `
openTab(tab) {
  assert(!panel.open && panel.dataset.viewingDiagnostic === "true");
  assert(!runtimeSelected && requestedRuntime === null);
  systemWorkspaceDialog.open = true;
  logVisits.push({tab, ...requestedMigrationLog});
}}};
let shownChild;
const showOperation = operation => { shownChild = operation; };
const acceptedServer = {instance_id: "jv-family1", server_type:"paper", minecraft_version:"1.21.8", content_kind:"plugins"};
const id = "12345678-1234-4123-8123-123456789abc", child = "12345678-1234-4123-8123-123456789abd";
const requests = [];
const plan = (project_id, version_id, source = "Modrinth") => ({
  source, project_id, version_id, project_name:"Same project title", version_number:"2.0", server:acceptedServer,
  install_available:true, artifacts:[{requested:true}],
});
const row = (project_id, outcome, details = {}) => ({
  source:"Modrinth", project_id, version_id:"1", target:"plugins", outcome, ...details,
});
const operation = (outcome, items, counts) => ({operation_id:id, operation_type:"plugin_batch_install",
  state:outcome === "running" ? "running" : counts.state || "resolved",
  batch:{outcome, items, ...counts}
});
let report, requirePlayers = true;
let deferPlans = false;
const pendingPlans = new Map();
Object.assign(globalThis, {
  justVoxelSelectedURL: url => url, justVoxelSelectionGeneration: {plugins:1}, justVoxelStaleSelection: () => new Error("stale"),
});
const fetch = async (url, options) => {
  const route = url.replace("/api/plugins/workspace/", "");
  const fields = Object.fromEntries(options.body || []);
  requests.push({route, fields});
  let payload, status = 200;
  if (route === "install/plan") {
    payload = plan(fields.project_id, fields.version_id, fields.source);
    if (deferPlans) {
      // Deliberately allow a response even after abort to exercise the queue's stale-check guard.
      payload = await new Promise(resolve => {
        pendingPlans.set(fields.project_id, {resolve, payload, signal: options.signal});
      });
    }
  }
  else if (route === "batch-install/review") {
    const items = JSON.parse(fields.selections);
    payload = {review_id:id, items:items.map(item => ({...item, outcome:"ready"})), confirmation_required:false};
  } else if (route === "batch-install/apply") {
    assert.equal(fields.review_id, id);
    assert.equal(fields.confirm_sequential_maintenance, "true");
    assert.equal(fields.confirm_players, requirePlayers ? "false" : "true");
    if (requirePlayers) {
      status = 409; payload = {confirmation_required:true, online:1, players:["Alex"]};
    } else payload = {operation:report};
  } else if (route === "batch-install/" + id) {
    payload = {operation:report, current_stage:"backup"};
  } else if (route === "install-operation?id=" + child) {
    payload = {operation:{operation_type:"plugin_install", operation_id:child, batch_parent:id, state:"needs_attention"}};
  } else assert.fail("unexpected route: " + route);
  return {ok:status < 400, status, json:async () => payload};
};
` + request + batch + resume + `
const collect = () => panelBody.all().map(node => node.textContent);
const footerLabels = () => panelFooter.children.map(node => node.textContent);
const clickAction = (key) => {
  const action = panelFooter.children.find(node => node.textContent.startsWith(key));
  assert(action, key); return action.click();
};
const flush = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const attachCard = (project_id, source, version = "1") => {
  const card = new Node("article");
  results.replaceChildren(card);
  attachBatchSelection(card, {project_id, source, title:"Same project title", version:{id:version}});
  return card.children[0];
};
const resolvePlan = (projectID, changes = {}) => {
  const pending = pendingPlans.get(projectID);
  assert(pending, projectID);
  pendingPlans.delete(projectID);
  pending.resolve({...pending.payload, ...changes});
};
(async () => {
  showBatchQueue();
  assert.deepEqual(footerLabels(), ["plugins.batch.clear", "plugins.batch.select_projects", "plugins.batch.browse", "plugins.batch.review_install 0"]);
  assert(!panelFooter.children[1].className && !collect().includes("plugins.batch.select_projects"));
  assert(panelFooter.children[0].disabled && panelFooter.children[3].disabled);
  clickAction("plugins.batch.select_projects");
  assert(batchSelecting);
  showBatchQueue();
  assert.deepEqual(footerLabels(), ["plugins.batch.clear", "plugins.batch.stop_selecting", "plugins.batch.browse", "plugins.batch.review_install 0"]);
  assert.equal(panelFooter.children[1].className, "secondary");
  assert(!collect().includes("plugins.batch.stop_selecting"));
  clickAction("plugins.batch.stop_selecting");
  assert(!batchSelecting);
  showBatchQueue();
  clickAction("plugins.batch.select_projects");
  let box = attachCard("a", "Modrinth");
  assert(!box.hidden && !box.checked);
  let stopped = false;
  box.events.click({stopPropagation() { stopped = true; }});
  assert(stopped);
  await box.events.change();
  assert(box.checked);
  // Cards are replaced on search, pagination, and provider filter changes.
  assert(!attachCard("a", "Hangar").checked);
  assert(attachCard("a", "Modrinth").checked);
  box = attachCard("a", "Modrinth", "other-release");
  assert(!box.checked && box.disabled);
  assert.equal(batchSelections.size, 1);

  overlayActions(panelDismiss("Cancel"), panelAction("Install", () => { throw Error("batch must never invoke Install"); }));
  addReviewedBatchAction(plan("b", "1"));
  assert.deepEqual(panelFooter.children.map(node => node.textContent), ["plugins.batch.add", "Cancel", "Install"]);
  const closesBeforeAdd = closed;
  clickAction("plugins.batch.add");
  assert.equal(closed, closesBeforeAdd + 1);
  let immediateInstalls = 0;
  overlayActions(panelDismiss("Cancel"), panelAction("Install", () => immediateInstalls++));
  addReviewedBatchAction(plan("b", "1"));
  clickAction("Install");
  assert.equal(immediateInstalls, 1);
  assert.equal(batchSelections.size, 2);
  clickAction("plugins.batch.remove");
  assert.deepEqual([...batchSelections.values()].map(item => item.project_id), ["a"]);
  const manual = plan("manual", "10", "CurseForge");
  manual.artifacts[0].upload_required = true;
  overlayActions(panelDismiss("Cancel"), panelAction("Install", () => {}));
  addReviewedBatchAction(manual);
  assert.equal(panelFooter.children.length, 2);

  for (let i = 0; i < 9; i++) assert(batchToggle(batchEntry(plan("extra" + i, "1"))));
  assert.equal(batchSelections.size, 10);
  assert.equal(batchToggle(batchEntry(plan("overflow", "1"))), false);
  for (let i = 0; i < 9; i++) batchToggle(batchEntry(plan("extra" + i, "1")));
  assert(batchToggle(batchEntry(plan("b", "1"))));
  assert(batchToggle(batchEntry(plan("c", "1"))));

  showBatchReview({review_id:id, items:[row("a","ready")]}, Date.now() - 16 * 60 * 1000, true);
  await clickAction("ui.569ca49f4aaf");
  assert(collect().includes("plugins.batch.review_again"));
  assert(!requests.some(request => request.route === "batch-install/apply"));

  await reviewBatchSelection();
  assert.deepEqual(JSON.parse(requests.at(-1).fields.selections).map(item => item.project_id), ["a", "b", "c"]);
  await clickAction("ui.569ca49f4aaf");
  assert.equal(requests.at(-1).route, "batch-install/review");
  const confirm = panelBody.all().find(node => node.tag === "input");
  confirm.checked = true; confirm.events.change();
  await clickAction("ui.569ca49f4aaf");
  const confirmations = panelBody.all().filter(node => node.tag === "input");
  assert.equal(confirmations.length, 2);
  const labels = panelBody.all().filter(node => node.className === "plugins-batch-confirm");
  assert.equal(labels.length, 2);
  for (const [index, label] of labels.entries()) {
    assert.equal(label.tag, "label");
    assert.equal(label.children[0].tag, "span");
    assert.equal(label.children[0].textContent, index === 0 ? "plugins.batch.confirm_sequence" : "ui.380785e65c6d");
    assert.equal(label.children[1], confirmations[index]);
  }
  assert(confirmations[0].checked && !confirmations[1].checked);
  assert(panelFooter.children[1].disabled);
  confirmations[1].checked = true; confirmations[1].events.change();
  requirePlayers = false;
  report = operation("running", [row("a","installed"), row("b","in_progress"), row("c","not_attempted")],
    {current_item:2, selected_count:3, installed_count:1, failed_count:0, skipped_count:0, not_attempted_count:1});
  await clickAction("ui.569ca49f4aaf");
  await flush();
  assert.equal(batchSelections.size, 0);
  assert(collect().includes("ui.661ff40a07e0"));
  assert(collect().includes("plugins.batch.in_progress · ui.838557924a5c"));
  const followLog = async dismiss => {
    assert.deepEqual(footerLabels(), ["plugins.batch.view_log", dismiss]);
    assert(!collect().includes("plugins.batch.view_log"));
    const body = panelBody.children, actions = panelFooter.children;
    await clickAction("plugins.batch.view_log");
    assert.deepEqual(logVisits.at(-1), {tab:"logs", group:"ui.9514b7ff4860", id});
    assert(!panel.open && !panel.hidden);
    systemWorkspaceDialog.open = false;
    resumePluginDiagnostic();
    assert(panel.open && operationViewID === id);
    assert.equal(panelBody.children, body);
    assert.equal(panelFooter.children, actions);
  };
  await followLog("ui.7d9eb7acb13e");

  report = operation("completed_with_errors", [row("a","installed"), row("b","failed", {rollback:{state:"succeeded"}}), row("c","skipped")],
    {selected_count:3, installed_count:1, failed_count:1, skipped_count:1, not_attempted_count:0});
  await timer();
  assert(collect().includes("plugins.batch.completed_with_errors"));
  assert(collect().includes("ui.f8b32f4e92bd=1"));
  assert(collect().includes("ui.031a8f0f659d=1"));
  assert(collect().includes("plugins.batch.skipped=1"));
  assert(collect().includes("plugins.batch.rollback_verified"));
  assert.equal(refreshed, 1);
  await followLog("ui.11a6767d5674");
  assert(!panelFooter.children[1].className);
  showBatchQueue();
  assert.deepEqual(footerLabels(), ["plugins.batch.clear", "plugins.batch.report", "plugins.batch.select_projects", "plugins.batch.browse", "plugins.batch.review_install 0"]);
  assert.equal(panelFooter.children[1].className, "secondary");
  assert(!collect().includes("plugins.batch.report"));
  clickAction("plugins.batch.report");
  await flush();
  assert.equal(requests.at(-1).route, "batch-install/" + id);

  // A fresh UI uses the persistent child's parent ID. It sends no Apply.
  batchReportID = null;
  report = operation("halted", [row("a","installed"), row("b","failed", {operation_id:child, recovery:"needs_attention"}), row("c","not_attempted")],
    {state:"needs_attention", selected_count:3, installed_count:1, failed_count:1, skipped_count:0, not_attempted_count:1});
  resumeActiveOperation({operation_type:"plugin_install", operation_id:child, batch_parent:id}, installGeneration);
  await flush();
  assert.equal(requests.at(-1).route, "batch-install/" + id);
  assert.equal(logVisits.at(-1).id, id);
  await clickAction("plugins.batch.recover");
  assert.equal(shownChild.operation_id, child);
  assert.equal(requests.filter(request => request.route === "batch-install/apply").length, 2);

  deferPlans = true;
  batchSelecting = true;
  const a = attachCard("A", "Modrinth", "release-A").events.change();
  const b = attachCard("B", "Hangar", "release-B").events.change();
  const c = attachCard("C", "Modrinth", "release-C").events.change();
  const duplicate = attachCard("B", "Hangar", "other-release");
  assert(!duplicate.checked && duplicate.disabled);
  await duplicate.events.change();
  assert.equal(requests.filter(request => request.route === "install/plan" && request.fields.project_id === "B").length, 1);
  showBatchQueue();
  assert.deepEqual(footerLabels(), ["plugins.batch.clear", "plugins.batch.report", "plugins.batch.stop_selecting", "plugins.batch.browse", "plugins.batch.review_install 3"]);
  const reviewAction = () => panelFooter.children.find(node => node.textContent.startsWith("plugins.batch.review_install"));
  assert.equal(batchControl.textContent, "plugins.batch.button 3");
  assert.equal(reviewAction().textContent, "plugins.batch.review_install 3");
  assert(reviewAction().disabled);
  assert(collect().includes("Same project title · Modrinth · release-C · ui.5a1a167e3d90"));

  resolvePlan("C");
  await c;
  const reviewCount = requests.filter(request => request.route === "batch-install/review").length;
  await clickAction("plugins.batch.review_install");
  assert(reviewAction().disabled);
  assert.equal(requests.filter(request => request.route === "batch-install/review").length, reviewCount);
  assert(!pendingPlans.get("A").signal.aborted && !pendingPlans.get("B").signal.aborted);
  assert(collect().includes("Same project title · Modrinth · 2.0"));
  resolvePlan("A");
  await a;
  assert(reviewAction().disabled);
  resolvePlan("B");
  await b;
  assert(!reviewAction().disabled);
  await clickAction("plugins.batch.review_install");
  assert.deepEqual(JSON.parse(requests.at(-1).fields.selections), [
    {source:"Modrinth", project_id:"A", version_id:"release-A", target:"plugins"},
    {source:"Hangar", project_id:"B", version_id:"release-B", target:"plugins"},
    {source:"Modrinth", project_id:"C", version_id:"release-C", target:"plugins"},
  ]);

  showBatchQueue();
  clickAction("plugins.batch.clear");
  const checks = [];
  for (let i = 0; i < 10; i++) checks.push(attachCard("pending-" + i, "Modrinth").events.change());
  assert.equal(batchControl.textContent, "plugins.batch.button 10");
  assert.equal(reviewAction().textContent, "plugins.batch.review_install 10");
  const overflow = attachCard("overflow", "Modrinth");
  assert(overflow.disabled);
  await overflow.events.change();
  assert(!pendingPlans.has("overflow"));

  resolvePlan("pending-4", {install_available:false});
  await checks[4];
  assert.equal(batchControl.textContent, "plugins.batch.button 9");
  assert.equal(reviewAction().textContent, "plugins.batch.review_install 9");
  assert(!overflow.disabled && reviewAction().disabled);
  assert(collect().includes("Same project title · Modrinth · 1 · plugins.batch.ineligible"));
  for (const projectID of pendingPlans.keys()) resolvePlan(projectID);
  await Promise.all(checks);
  assert(!reviewAction().disabled);
  await clickAction("plugins.batch.review_install");
  assert.deepEqual(JSON.parse(requests.at(-1).fields.selections).map(item => item.project_id),
    ["pending-0", "pending-1", "pending-2", "pending-3", "pending-5", "pending-6", "pending-7", "pending-8", "pending-9"]);

  showBatchQueue();
  const late = attachCard("late", "Modrinth").events.change();
  const latePlan = pendingPlans.get("late");
  clickAction("plugins.batch.clear");
  assert(latePlan.signal.aborted);
  resolvePlan("late");
  await late;
  assert.equal(batchSelections.size, 0);
  assert.equal(batchControl.textContent, "plugins.batch.button 0");
  assert.equal(reviewAction().textContent, "plugins.batch.review_install 0");
  assert(reviewAction().disabled);
})().catch(error => { console.error(error); process.exitCode = 1; });
`
	if output, err := nodeTestCommand("-e", program).CombinedOutput(); err != nil {
		t.Fatalf("batch browser behavior: %v\n%s", err, output)
	}
}
