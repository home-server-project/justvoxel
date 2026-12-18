package server

import (
	"strings"
	"testing"
)

func TestPluginsSharedLayoutInBrowser(t *testing.T) {
	markup, program := pluginsWorkspaceBrowserFixture(t, pluginsDiscoverBrowserMocks+pluginsLayoutBrowserMocks, pluginsLayoutBrowserChecks)
	for _, size := range []string{"1920,1080", "2560,1440", "3840,2160", "1366,768", "390,844"} {
		t.Run(strings.Replace(size, ",", "x", 1), func(t *testing.T) {
			runWorkspaceBrowserWithViewport(t, size, markup, "const expectedViewport = ["+size+"];\n"+program, true)
		})
	}
}

const pluginsLayoutBrowserMocks = `
const catalogFetch = globalThis.fetch;
let finishRemovalReview, removalWrites = 0;
globalThis.fetch = async (value, options) => {
  const {pathname, searchParams} = new URL(value, location.origin);
  const mods = selectedServer === "jv-fixture2";
  const server = {instance_id:selectedServer, supported:true, server_type:mods ? "fabric" : "paper",
    minecraft_version:"1.21.8", content_kind:mods ? "mods" : "plugins",
    providers:{modrinth:true, hangar:!mods, curseforge:true}};
  switch (pathname) {
    case "/api/plugins/workspace/discover": {
      const count = pending.length;
      const response = catalogFetch(value, options);
      if (pending.length > count) pending.at(-1).reply(1, null, "Discover project");
      return response;
    }
    case "/api/plugins/workspace/installed":
      assert(searchParams.get("server") === selectedServer, "inventory used the wrong instance");
      return jsonResponse({server, plugins:[{name:mods ? "Angry Blocks" : "Installed plugin", filename:"fixture.jar",
        source:"Modrinth", project_id:"fixture-0", version:"1.0", management:"plugins",
        metadata_status:"Loader descriptor verified", state:mods ? "installed" : "enabled"}]});
    case "/api/plugins/workspace/addons":
      return jsonResponse({server, sections:[{name:"Add-on fixture", kind:"world", accept:".zip", destination:"world/datapacks",
        host:{available:true, message:"Host available"}, files:[{display_name:"Managed content", filename:"fixture.zip",
          state:"installed", target_relative_path:"world/datapacks/fixture.zip"}]}]});
    case "/api/plugins/workspace/manage/plan":
      assert(options.body.get("action") === "remove", "the review requested a different action");
      return new Promise(resolve => {
        finishRemovalReview = () => resolve(jsonResponse({source:"Modrinth", action:"remove", project_id:"fixture-0",
          plan_fingerprint:"fixture", state:"installed", confirmation_required:true, online:1, players:["Alex"]}));
      });
    case "/api/plugins/workspace/manage":
      removalWrites++;
      return jsonResponse({error:"Unexpected removal request"}, 400);
    default:
      return catalogFetch(value, options);
  }
};
`

const pluginsLayoutBrowserChecks = `
workspaceCheck(async () => {
  assert(innerWidth === expectedViewport[0] && innerHeight === expectedViewport[1], "incorrect fixture viewport");
  const find = name => document.querySelector("[data-plugins-" + name + "]");
  const dialog = find("workspace-dialog"), workspace = find("body"), grid = find("results"), state = find("state");
  const popup = dialog.querySelector("#plugins-overlay");
  const heading = popup.querySelector(".jv-popup-heading"), body = popup.querySelector(".jv-popup-body");
  const footer = popup.querySelector(".jv-popup-actions");
  const bounds = node => node.getBoundingClientRect();
  const near = (a, b) => Math.abs(a - b) <= 1;
  const clientBounds = node => {
    const rect = bounds(node);
    return new DOMRect(rect.left + node.clientLeft, rect.top + node.clientTop, node.clientWidth, node.clientHeight);
  };
  const assertGeometry = (condition, message, elements, details = {}) => {
    if (condition) return;
    const rectangles = Object.fromEntries(Object.entries(elements).map(([name, node]) => [name, bounds(node)]));
    assert(condition, message + "\n" + JSON.stringify({rectangles, ...details}));
  };
  const until = async (condition, message) => {
    for (let i = 0; i < 100; i++) {
      if (condition()) return;
      await new Promise(resolve => setTimeout(resolve, 15));
    }
    throw new Error(message + " / " + state.textContent);
  };
  const loaded = async (title) => {
    await until(() => grid.querySelector("h3")?.textContent === title && state.dataset.notification !== "busy", title + " did not load");
    return grid.firstElementChild;
  };
  const tab = name => dialog.querySelector('[data-plugins-tab="' + name + '"]').click();
  const gridGeometry = card => {
    const style = getComputedStyle(grid), workspaceStyle = getComputedStyle(workspace);
    const available = workspace.clientWidth - parseFloat(workspaceStyle.paddingLeft) - parseFloat(workspaceStyle.paddingRight);
    const gap = parseFloat(style.columnGap);
    const tracks = style.gridTemplateColumns.split(" ");
    const columns = Math.max(1, Math.floor((grid.clientWidth + gap) / (285 + gap)));
    assertGeometry(near(bounds(grid).width, available) && grid.scrollWidth <= grid.clientWidth + 1,
      "the grid did not fit the full workspace", {workspace, grid}, {available, scrollWidth:grid.scrollWidth, clientWidth:grid.clientWidth});
    assertGeometry(style.maxWidth === "none" && style.scrollbarGutter === "stable" && near(gap, .55 * parseFloat(getComputedStyle(document.documentElement).fontSize)),
      "the grid lost its full width, stable gutter or spacing", {workspace, grid}, {maxWidth:style.maxWidth, scrollbarGutter:style.scrollbarGutter, gap});
    assertGeometry(tracks.length === columns && near(bounds(card).width, parseFloat(tracks[0])),
      "the card did not use an automatic track", {grid, card}, {tracks, columns});
    assertGeometry(bounds(card).width <= 285 * 2 + gap + 1,
      "a single card stretched across empty tracks", {grid, card}, {tracks, gap});
    return style.gridTemplateColumns;
  };
  const checkTabs = async () => {
    report.workspaceStage = "Discover grid";
    const discover = await loaded("Discover project:0");
    const tracks = gridGeometry(discover);
    assertGeometry(!find("pagination").hidden && !find("batch").hidden && near(bounds(discover).height, 144),
      "Discover controls or card height changed", {grid, discover, pagination:find("pagination"), batch:find("batch")});
    report.workspaceStage = "Installed grid";
    tab("installed");
    const installed = await loaded("Installed plugin");
    const cardHeading = installed.querySelector(".plugins-card-heading"), icon = installed.querySelector(".plugins-icon-tile");
    const installedTracks = gridGeometry(installed);
    assertGeometry(installedTracks === tracks && near(bounds(installed).height, 144) &&
      near(bounds(cardHeading).height, 64) && near(bounds(icon).width, 40) && installed.querySelector(".plugins-management"),
      "Installed lost the shared columns or its existing card geometry", {grid, installed, cardHeading, icon}, {tracks, installedTracks});
    report.workspaceStage = "Add-ons grid";
    tab("addons");
    const addon = await loaded("Add-on fixture");
    const picker = addon.querySelector('input[type="file"]'), review = addon.querySelector("button");
    const addonTracks = gridGeometry(addon);
    assertGeometry(addonTracks === tracks && addon.textContent.includes("Host available") && addon.textContent.includes("Managed content"),
      "Add-ons lost the shared columns or its inventory content", {grid, addon}, {tracks, addonTracks});
    const expanded = bounds(addon).height;
    assertGeometry(expanded > 144 && bounds(review).bottom < bounds(addon).bottom && picker.accept === ".zip" && review.disabled,
      "Add-on card clipped its file controls or lost its content-driven height", {grid, addon, picker, review});
    addon.querySelector(".plugins-overlay-section").remove();
    assertGeometry(bounds(addon).height < expanded, "Add-on card retained its height after removing content", {grid, addon}, {expanded});
    return tracks;
  };

  dialog.style.width = innerWidth - 16 + "px";
  dialog.style.height = innerHeight - 16 + "px";
  find("open").click();
  const wideTracks = await checkTabs();
  if (innerWidth >= 1920) {
    assertGeometry(wideTracks.split(" ").length > 5, "wide grid is still limited to five columns", {workspace, grid}, {wideTracks});
  }
  if (innerWidth === 1920) {
    dialog.style.width = "550px";
    tab("discover");
    const narrowTracks = await checkTabs();
    assertGeometry(narrowTracks.split(" ").length === 1,
      "grid followed viewport width instead of resized workspace width", {workspace, grid}, {narrowTracks});
  }

  const popupElements = {popup, heading, body, footer};
  const scrollGeometry = () => ({
    viewport:[innerWidth, innerHeight],
    bodyClient:clientBounds(body),
    bodyScroll:[body.scrollWidth, body.scrollHeight, body.scrollTop],
    popupClient:clientBounds(popup),
    popupScroll:[popup.scrollWidth, popup.scrollHeight, popup.scrollTop],
  });
  const popupGeometry = (preferredWidth = 780) => {
    const rect = bounds(popup);
    assertGeometry(near(rect.width, Math.min(preferredWidth, innerWidth - 16)) &&
      near(rect.left + rect.width / 2, innerWidth / 2) && near(rect.top + rect.height / 2, innerHeight / 2),
      "popup lost its preferred width or centered placement", popupElements, {preferredWidth, viewport:[innerWidth, innerHeight]});
    assertGeometry(rect.top >= 7 && rect.bottom <= innerHeight - 7 && bounds(heading).top >= rect.top &&
      bounds(footer).bottom <= rect.bottom && bounds(footer).top >= bounds(body).bottom - 1,
      "popup overlaps its viewport margins, heading or footer", popupElements, {viewport:[innerWidth, innerHeight]});
    assertGeometry(body.scrollWidth <= body.clientWidth + 1 && popup.scrollWidth <= popup.clientWidth + 1,
      "popup overflows horizontally", popupElements, scrollGeometry());
    return rect.height;
  };
  const fits = () => assertGeometry(body.scrollHeight <= body.clientHeight + 1 && popup.scrollHeight <= popup.clientHeight + 1,
    "short popup content required internal scrolling", popupElements, scrollGeometry());
  const visibleInBody = (node, name) => {
    const rect = bounds(node), clip = clientBounds(body);
    assertGeometry(rect.width > 0 && rect.height > 0 && rect.left >= clip.left - 1 && rect.right <= clip.right + 1 &&
      rect.top >= clip.top - 1 && rect.bottom <= clip.bottom + 1,
      name + " is outside the visible body", {...popupElements, [name]:node}, scrollGeometry());
  };

  report.workspaceStage = "Installed information and removal loading";
  selectedServer = "jv-fixture2";
  globalThis.justVoxelSelectionGeneration.plugins++;
  window.dispatchEvent(new CustomEvent("justvoxel:server-selection-changed", {detail:{workspace:"plugins"}}));
  tab("installed");
  (await loaded("Angry Blocks")).click();
  const infoHeight = popupGeometry();
  fits();
  footer.querySelector(".plugins-remove-action").click();
  await until(() => finishRemovalReview, "removal plan was not requested");
  const loadingHeight = popupGeometry();
  assertGeometry(loadingHeight < infoHeight, "popup did not shrink when information was replaced by loading feedback",
    popupElements, {infoHeight, loadingHeight});
  finishRemovalReview();
  await until(() => body.querySelector('input[type="range"]'), "removal plan did not render");

  report.workspaceStage = "Removal safeguards and natural sizing";
  const slider = body.querySelector('input[type="range"]'), finalSwitch = body.querySelector(".destructive-confirm-toggle");
  const sliderShell = slider.closest(".destructive-confirm-slider"), finalRow = finalSwitch.closest("label");
  const players = body.querySelector('.plugins-player-confirm input[type="checkbox"]');
  const apply = footer.querySelector(".plugins-remove-action");
  const slide = value => { slider.value = value; slider.dispatchEvent(new Event("input", {bubbles:true})); };
  const sliderGeometry = () => {
    visibleInBody(sliderShell, "slider shell");
    const rect = bounds(slider), shellInterior = clientBounds(sliderShell);
    assertGeometry(near(rect.left, shellInterior.left) && near(rect.right, shellInterior.right) &&
      near(rect.top, shellInterior.top) && near(rect.bottom, shellInterior.bottom),
      "slider input does not match the shell interior", {body, sliderShell, slider}, {shellInterior});
    const y = shellInterior.top + shellInterior.height / 2;
    const hits = [.1, .5, .9].map(fraction => {
      const x = shellInterior.left + shellInterior.width * fraction;
      const target = document.elementFromPoint(x, y);
      return {x, y, target};
    });
    assertGeometry(!slider.disabled && hits.every(({target}) => target === slider),
      "slider input does not receive pointer hits across the shell", {body, sliderShell, slider},
      {disabled:slider.disabled, hits:hits.map(({x, y, target}) => ({x, y, tag:target?.tagName, className:target?.className}))});
  };
  const visibleFinalConfirmation = () => {
    visibleInBody(finalRow, "final confirmation row");
    visibleInBody(finalSwitch, "final switch");
  };
  const unarmedHeight = popupGeometry();
  fits();
  sliderGeometry();
  assertGeometry(unarmedHeight > loadingHeight && finalRow.hidden && finalSwitch.getClientRects().length === 0 && apply.disabled,
    "initial removal review did not fit or exposed an unarmed confirmation", {...popupElements, finalRow, finalSwitch}, {loadingHeight, unarmedHeight});
  players.click();
  slide(99);
  assertGeometry(apply.disabled && finalRow.hidden && near(popupGeometry(), unarmedHeight),
    "partial slider movement armed removal", {...popupElements, finalRow}, {unarmedHeight});
  slide(100);
  const armedHeight = popupGeometry();
  fits();
  sliderGeometry();
  visibleFinalConfirmation();
  assertGeometry(armedHeight > unarmedHeight && apply.disabled && !finalSwitch.checked,
    "arming did not grow the popup or still require the final switch", {...popupElements, finalRow, finalSwitch}, {armedHeight, unarmedHeight});
  players.click();
  finalSwitch.click();
  assert(apply.disabled, "final confirmation bypassed online-player confirmation");
  players.click();
  assert(!apply.disabled, "the two destructive confirmations did not enable removal");
  slide(0);
  fits();
  assertGeometry(near(popupGeometry(), unarmedHeight) && finalRow.hidden && !finalSwitch.checked && apply.disabled,
    "disarming left the popup expanded or retained confirmation", {...popupElements, finalRow, finalSwitch}, {unarmedHeight});
  slide(100);
  assert(apply.disabled && !finalSwitch.checked && removalWrites === 0, "rearming bypassed the final confirmation");

  report.workspaceStage = "Long removal content";
  const list = document.createElement("ul");
  list.className = "plugins-overlay-list";
  for (let i = 0; i < 120; i++) {
    const item = document.createElement("li");
    item.className = "plugins-file-row";
    item.textContent = "LongFilename".repeat(12) + i + ".jar";
    list.append(item);
  }
  body.querySelector(".destructive-confirmation").before(list);
  const cappedHeight = popupGeometry();
  assertGeometry(cappedHeight > armedHeight && near(cappedHeight, innerHeight - 16) && body.scrollHeight > body.clientHeight &&
    popup.scrollHeight <= popup.clientHeight + 1, "long content did not use only the viewport-bounded body scroller",
    {...popupElements, list}, {armedHeight, ...scrollGeometry()});
  const footerTop = bounds(footer).top;
  body.scrollTop = body.scrollHeight;
  visibleFinalConfirmation();
  assertGeometry(body.scrollTop > 0 && near(bounds(footer).top, footerTop),
    "scrolling moved the footer or stranded the final switch", {...popupElements, finalSwitch}, {footerTop, ...scrollGeometry()});
  list.remove();
  fits();
  assertGeometry(near(popupGeometry(), armedHeight) && body.scrollTop <= 1,
    "popup did not shrink after long content was removed", popupElements, {armedHeight, ...scrollGeometry()});

  if (innerWidth === 390) {
    report.workspaceStage = "Removal in a short mobile viewport";
    frameElement.height = "250";
    await until(() => innerHeight === 250, "the mobile viewport did not resize");
    assertGeometry(near(popupGeometry(), innerHeight - 16) && body.scrollHeight > body.clientHeight,
      "removal did not fall back to scrolling in a short viewport", popupElements, scrollGeometry());
    body.scrollTop = body.scrollHeight;
    visibleFinalConfirmation();
    frameElement.height = String(expectedViewport[1]);
    await until(() => innerHeight === expectedViewport[1], "the mobile viewport did not restore");
    fits();
  }

  report.workspaceStage = "CurseForge API confirmation";
  footer.querySelector("[data-popup-dismiss]").click();
  tab("curseforge-api");
  const removeKey = dialog.querySelector("[data-curseforge-remove]");
  await until(() => !removeKey.hidden, "CurseForge configuration did not load");
  removeKey.click();
  assert(popup.open && popup.classList.contains("plugins-curseforge-panel"), "CurseForge confirmation did not reuse the popup");
  popupGeometry(470);
  fits();
  footer.querySelector("[data-popup-dismiss]").click();
});
`
