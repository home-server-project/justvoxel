package server

import (
	"strings"
	"testing"
)

func TestMinecraftResetRecoveryBrowserFlow(t *testing.T) {
	style, err := assets.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{
		".system-reset-actions.minecraft-reset-recovery-actions{flex-wrap:wrap;justify-content:flex-start}",
		".minecraft-reset-recovery-actions>.danger{margin-left:auto}",
	} {
		if !strings.Contains(string(style), rule) {
			t.Fatalf("missing responsive Minecraft reset recovery alignment %q", rule)
		}
	}
	script, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	source := string(script)
	start := strings.Index(source, "  const systemResetOperationLabel =")
	end := strings.Index(source, "  const renderAbout =")
	if start < 0 || end < start {
		t.Fatal("reset functions missing")
	}
	program := `
const assert = require("node:assert/strict");
class Element {
 constructor(tag) { this.tagName = tag; this.className = ""; this.children = []; this.events = {}; this.dataset = {}; this.style = {setProperty(){}}; this.classList = {add: name => { this.className = (this.className + " " + name).trim(); },toggle(){}}; }
 append(...nodes) { this.children.push(...nodes); }
 appendChild(node) { this.append(node); return node; }
 replaceChildren(...nodes) { this.children = nodes; }
 addEventListener(name, callback) { this.events[name] = callback; }
 setAttribute() {}
 all() { return this.children.flatMap(child => [child, ...child.all()]); }
}
const content = new Element("div"), state = new Element("p");
const document = {createElement: tag => new Element(tag)};
const consoleCalls = [];
const window = {JustVoxelLiveConsole: {updateState(){},open(value){consoleCalls.push(value)}}, clearTimeout(){}, setTimeout(){throw Error("terminal recovery must not poll")}};
let resetPollTimer = 0, activeFactoryResetOperationID = "", loadSequence = 0, currentTab = "reset";
const clearResetPoll = () => {};
const identity = {role: "administrator"};
const systemPanel = () => ({panel: new Element("section"),heading: new Element("header")});
const systemResetList = () => new Element("section");
const resetLiveConsoleUnauthorized = () => {};
const calls = [];
const originalID = "12345678-1234-4123-8123-123456789abc";
let operation = {operation_type:"minecraft_reset",operation_id:originalID,state:"needs_attention",stage:"interrupted",status:"Removal interrupted"};
let failPlan = false;
const systemFetchJSON = async url => {
 calls.push(url);
 if (url.endsWith("/factory/current")) return {};
 assert.ok(url.endsWith("/minecraft/current"));
 return {operation};
};
const systemPostForm = async (url, fields) => {
 calls.push(url);
 if (url.endsWith("/plan")) {
  if (failPlan) throw Error("Minecraft reset recovery could not be verified. No additional removal was performed.");
  return {plan_fingerprint:"reviewed",participants:[]};
 }
 assert.ok(url.endsWith("/apply"));
 assert.equal(fields.plan_fingerprint,"reviewed");
 // The Management Agent retries the current persistent ID after its own review.
 return {operation:{...operation,state:"needs_attention"}};
};
` + source[start:end] + `
const button = label => content.all().find(node => node.tagName === "button" && (node.textContent === label || node.innerHTML?.startsWith("<strong>" + label + "</strong>")));
(async () => {
 await planReset("minecraft");
 assert.deepEqual(calls,["/api/system/workspace/reset/minecraft/current"]);
 assert.ok(button("Continue removal"));
 assert.ok(button("Live Console"));
 const panel = content.children[0].children[0];
 const warning = panel.children.find(node => node.className === "notice warning");
 const actions = panel.children[panel.children.indexOf(warning) + 1];
 assert.equal(actions.className, "system-reset-actions minecraft-reset-recovery-actions");
 assert.deepEqual(actions.children, [button("Live Console"), button("Continue removal")]);
 assert.equal(actions.children[0].className, "secondary");
 assert.equal(actions.children[1].className, "danger");
 assert.equal(content.all().filter(node => node.textContent === "Live Console").length, 1);
 assert.equal(state.dataset.notification, "error");
 assert.ok(content.all().some(node => node.textContent === "Removal interrupted"));
 assert.equal(button("Reset Minecraft"),undefined);
 button("Live Console").events.click();
 assert.equal(consoleCalls[0].operationID,originalID);
 await button("Continue removal").events.click();
 assert.ok(calls.at(-1).endsWith("/minecraft/plan"));
 assert.ok(button("Reset Minecraft"));
 const slider = content.all().find(node => node.type === "range");
 const confirm = content.all().find(node => node.type === "checkbox");
 slider.value = "100"; slider.events.input();
 confirm.checked = true; confirm.events.change();
 assert.equal(button("Reset Minecraft").disabled,false);
 await button("Reset Minecraft").events.click();
 assert.equal(operation.operation_id,originalID);
 assert.ok(button("Continue removal"));
 operation = null;
 calls.length = 0;
 await renderReset(loadSequence);
 assert.ok(button("Reset Minecraft"));
 assert.ok(button("Full Factory Reset"));
 failPlan = true;
 await button("Reset Minecraft").events.click();
 assert.ok(state.textContent.includes("No additional removal was performed"));
 assert.equal(button("Continue removal"),undefined);
 failPlan = false;
 await button("Reset Minecraft").events.click();
 assert.ok(button("Reset Minecraft"));
 assert.ok(calls.at(-1).endsWith("/minecraft/plan"));

 renderResetOperation({operation_type:"minecraft_reset",operation_id:originalID,state:"needs_attention",stage:"interrupted",status:"An appliance operation is active."});
 assert.equal(state.textContent, "Minecraft removal was interrupted.");
 assert.equal(state.dataset.notification, "error");

 renderResetOperation({operation_type:"factory_reset",operation_id:originalID,state:"needs_attention",stage:"interrupted",status:"Factory Reset interrupted"});
 const factoryPanel = content.children[0].children[0];
 const factoryConsole = factoryPanel.children.find(node => node.className === "action-row");
 const factoryRecovery = factoryPanel.children.find(node => node.className === "system-reset-actions");
 assert.deepEqual(factoryConsole.children, [button("Live Console")]);
 assert.equal(factoryPanel.children[factoryPanel.children.indexOf(factoryConsole) + 1].className, "notice warning");
 assert.deepEqual(factoryRecovery.children.map(node => node.textContent),
  [jvT("ui.bf52e7deba92"), jvT("ui.adc684dd72fc")]);
 assert.equal(factoryRecovery.children.includes(button("Live Console")), false);
 assert.equal(button("Continue removal"), undefined);
 button("Live Console").events.click();
 assert.equal(consoleCalls.at(-1).kind, "factory_reset");
})().catch(error => { console.error(error); process.exitCode = 1; });
`
	cmd := nodeTestCommand()
	cmd.Stdin = strings.NewReader(program)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("reset recovery: %v\n%s", err, output)
	}
}

func TestDashboardCanonicalBrowserURL(t *testing.T) {
	script, err := englishPresentationAsset("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	source := string(script)
	end := strings.Index(source, "globalThis.justVoxelServerSelection =")
	if end < 0 {
		t.Fatal("selection URL handling missing")
	}
	redirectStart := strings.Index(source, `  if (workspace === "version" && ["switch", "software"].includes(destination.get("tab"))) {`)
	if redirectStart < 0 {
		t.Fatal("legacy Switch canonicalization missing")
	}
	redirectEnd := strings.Index(source[redirectStart:], ` else if (Object.hasOwn(launchers, workspace))`)
	if redirectEnd < 0 {
		t.Fatal("legacy Switch canonicalization boundary missing")
	}
	program := `
const assert = require("node:assert/strict");
const canonical = "/?result=started&tab=switch&workspace=migration";
const location = new URL("http://example/?server=jv-stale1&workspace=version&tab=software&result=started#saved");
const dashboard = {dataset:{dashboardUrl:canonical,selectedMinecraftId:""}};
const document = {querySelector:selector => selector.startsWith("#dashboard") ? dashboard : null, querySelectorAll:() => []};
const window = {location,dispatchEvent(){},history:{state:{saved:true},replaceState(state,title,target){assert.equal(state.saved,true); location.href = new URL(target,location).href;}}};
globalThis.location = location;
globalThis.CustomEvent = class { constructor(type, options) { this.type=type; this.detail=options.detail; } };
const fetch = async () => ({ok:true,json:async()=>({servers:[]})});
` + source[:end] + `
assert.equal(location.pathname + location.search + location.hash,canonical + "#saved");
for (const path of ["/api/dashboard-status"]) {
 const target = new URL(justVoxelSelectedURL(path),location);
 assert.equal(target.searchParams.get("selection"),"none");
 assert.equal(target.searchParams.has("server"),false);
}
const blocked = new URL(justVoxelSelectedURL("/api/version/workspace/status"),location);
assert.equal(blocked.searchParams.has("server"),true);
assert.equal(blocked.searchParams.get("server"),"");
justVoxelSelectServer("jv-family1", "minecraft");
const selected = new URL(justVoxelSelectedURL("/api/dashboard-status"),location);
assert.equal(selected.searchParams.get("server"),"jv-family1");
assert.equal(selected.searchParams.has("selection"),false);
for (const tab of ["switch", "software"]) {
 const original = new URL("http://example/?workspace=version&tab="+tab+"&server=jv-family1&result=started");
 let redirects=0;
 const window={location:{href:original.href,assign(target){redirects++;this.target=target;}}};
 const workspace="version", destination=original.searchParams;
` + source[redirectStart:redirectStart+redirectEnd] + `
 assert.equal(redirects,1);
 const migrated=new URL(window.location.target,original);
 assert.equal(migrated.searchParams.get("workspace"),"migration");
 assert.equal(migrated.searchParams.get("tab"),"switch");
 assert.equal(migrated.searchParams.get("server"),"jv-family1");
 assert.equal(migrated.searchParams.get("result"),"started");
}
`
	cmd := nodeTestCommand()
	cmd.Stdin = strings.NewReader(program)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser selection recovery: %v\n%s", err, output)
	}
}
