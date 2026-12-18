const assert = require('node:assert/strict');
const fs = require('node:fs');
const { readFileSync } = require('./helpers/webui-i18n.cjs');
const path = require('node:path');
const { test } = require('node:test');
const vm = require('node:vm');

const serverRoot = path.join(__dirname, '../webui/internal/server');
const workspaceScript = path.join(serverRoot, 'static/version-workspace.js');
const source = readFileSync(workspaceScript, 'utf8');
const operationStateSource = source.slice(source.indexOf('  const requestMaintenance ='), source.indexOf('  const statusURL ='));
const operationFrameSource = source.slice(source.indexOf('  const operationFrame ='), source.indexOf('  const watchUpdate ='));
const versionRenderTail = source.indexOf('      await settleSelectChange();\n      if (!current()) return;\n      content.replaceChildren(root);');
// Exercise the production review and Apply handler with DOM/API boundaries replaced.
const reviewSource = source.slice(source.indexOf('  const requiresRuntimeUpdate ='), source.indexOf('  const wireForm ='));
class Element {
  constructor(tag) {
    this.tag = tag;
    this.tagName = tag;
    this.children = [];
    this.dataset = {};
    this.classList = {add: name => {
      const classes = new Set((this.className || "").split(/\s+/).filter(Boolean));
      classes.add(name);
      this.className = [...classes].join(" ");
    }};
    this.listeners = {};
    this.checked = false;
    this.disabled = false;
  }
  get firstChild() { return this.children[0]; }
  append(...children) { children.forEach((child) => { if (child.parent) child.parent.children = child.parent.children.filter(node => node !== child); child.parent = this; this.children.push(child); }); }
  appendChild(child) { this.append(child); }
  insertBefore(child, reference) {
    const index = this.children.indexOf(reference);
    assert.ok(index >= 0);
    child.parent = this;
    this.children.splice(index, 0, child);
  }
  setAttribute(name, value) { this[name] = value; }
  getAttribute(name) { return this[name] ?? null; }
  addEventListener(name, listener) { this.listeners[name] = listener; }
  querySelector(selector) {
    if (selector === '[data-version-specific]') return this.specific;
    if (selector === '[data-version-custom]') return this.custom;
    if (selector === '.version-channel-row') return this.channelRow;
    if (selector === '[data-version-operation]') return this.all().find(node => 'versionOperation' in node.dataset) || null;
    return this.all().find(node => selector === '[data-version-review]' && 'versionReview' in node.dataset) || null;
  }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  set innerHTML(value) {
    if (value.includes('select name="policy"')) {
      this.html = value;
      this.elements = { policy: new Element('select'), version: new Element('input') };
      this.specific = new Element('label');
      this.specific.append(this.elements.version);
      this.append(this.elements.policy, this.specific);
      return;
    }
    assert.match(value, /select name="channel"/);
    this.html = value;
    this.elements = { channel: new Element('select'), custom_tag: new Element('input') };
    this.custom = new Element('label');
    this.custom.textContent = value.match(/<label data-version-custom>([^<]*)/)?.[1];
    this.custom.append(this.elements.custom_tag);
    assert.doesNotMatch(value, /data-version-custom hidden/);
    this.channelRow = Object.assign(new Element('div'), { className: 'version-channel-row' });
    const channelLabel = new Element('label');
    channelLabel.textContent = value.match(/<label>([^<]*)/)?.[1];
    channelLabel.append(this.elements.channel);
    this.channelRow.append(channelLabel, this.custom);
    this.append(this.channelRow);
  }
  remove() { this.removed = true; if (this.parent) this.parent.children = this.parent.children.filter((child) => child !== this); }
  all() { return [this, ...this.children.flatMap((child) => child.all())]; }
}
const policyChange = { field: 'version_policy', before: 'recommended', after: 'pinned' };
const statusFor = (candidate, extra = {}) => ({
  installed: '26.2', selected_candidate: candidate, paper_supported: true,
  crossplay_enabled: false, crossplay_compatible: false,
  update_available: true, stack_state: 'updates_available', plan_fingerprint: 'refreshed', ...extra,
});
function review(candidate, { changes = [policyChange], online = 0, refreshed = candidate, container = false, planExtra = {}, version = '' } = {}) {
  const calls = [];
  const context = vm.createContext({
    location: {origin: 'https://example.test', search: '?server=jv-family1'},
    Boolean, Number, URLSearchParams, csrf: 'csrf', state: {}, updateOperation: '',
    maintenanceRequest: null, completedOperation: null, currentTab: 'minecraft',
    selectTab: () => {},
    justVoxelSelectionGeneration: { version: 0 },
    document: { createElement: (tag) => new Element(tag) },
    card: (title) => Object.assign(new Element('section'), { textContent: title }),
    line: (label, value) => Object.assign(new Element('div'), { textContent: `${label}: ${value}` }),
    stackLabel: (value) => value || 'Unavailable',
    policyLabel: (mode) => ({ recommended: 'Recommended', pinned: 'Specific version', latest: 'Latest' })[mode],
    statusURL: () => '/api/version/workspace/status',
    request: async (url, options) => {
      calls.push({ url, body: options?.body });
      if (url.endsWith('/settings/apply')) return { applied: true };
      if (url.endsWith('/status')) return refreshed;
      if (url.endsWith('/update')) return { operation: { operation_id: 'operation-1' } };
      throw new Error(`Unexpected request: ${url}`);
    },
    render: async (message) => { calls.push({ message }); },
    watchUpdate: (id) => { calls.push({ watch: id }); },
  });
  vm.runInContext(operationStateSource + reviewSource + '\nglobalThis.showReview = showReview;', context);
  const root = new Element('div');
  const form = { elements: container ? { channel: {} } : { policy: {} } };
  context.showReview(root, form, { changes, restart_required: true, ...planExtra }, new URLSearchParams({ version_policy: 'pinned', version }), candidate, { online });
  const apply = root.all().find((element) => element.tag === 'button' && ['Apply changes', 'Confirm and apply'].includes(element.textContent));
  const consent = root.all().find((element) => element.tag === 'input');
  return { root, apply, consent, calls, state: context.state };
}

test('same-version policy changes use one reviewed instance operation', async () => {
  for (const change of [policyChange, { ...policyChange, before: 'pinned', after: 'recommended' }]) {
    const result = review(statusFor('26.2'), { changes: [change, { field: 'version', before: 'LATEST', after: '26.2' }], online: 2 });
    assert.ok(result.apply);
    assert.equal(result.consent, undefined);
    assert.equal(result.root.all().filter((element) => element.textContent?.startsWith('Minecraft:')).length, 0);
    await result.apply.listeners.click();
    assert.deepEqual(result.calls.filter((call) => call.url).map((call) => call.url), ['/api/version/workspace/update']);
    assert.equal(result.calls.at(-1).watch, 'operation-1');
  }
});

test('Spigot review distinguishes confirmed component maintenance from a preference-only change', () => {
  const candidate = statusFor('26.2', {server_type:'spigot', runtime_update_required:false});
  const options = {changes:[policyChange], online:2, planExtra:{review:candidate.plan_fingerprint}};
  const preference = review(candidate, options);
  assert.ok(preference.apply);
  assert.equal(preference.consent, undefined);
  const components = review({...candidate, runtime_update_required:true, geyser_state:'updates_available'}, options);
  assert.equal(components.apply.disabled, true);
  assert.equal(components.consent.role, 'switch');
  assert.equal(review({...candidate, plan_fingerprint:'replaced'}, options).apply, undefined);
  assert.equal(review({...candidate, stack_state:'unavailable'}, options).apply, undefined);
});

test('one Apply forwards the reviewed fingerprint to one instance operation and watches progress', async () => {
  const result = review(statusFor('26.3', { plan_fingerprint: 'preview' }), { refreshed: statusFor('26.3') });
  assert.equal(result.root.all().filter((element) => element.tag === 'button' && element.textContent.startsWith('Apply')).length, 1);
  await result.apply.listeners.click();
  assert.deepEqual(result.calls.filter((call) => call.url).map((call) => call.url), ['/api/version/workspace/update']);
  const update = result.calls.find((call) => call.url?.endsWith('/update'));
  assert.equal(update.body.get('plan_fingerprint'), 'preview');
  assert.equal(update.body.get('confirm_players'), 'no');
  assert.equal(result.calls.at(-1).watch, 'operation-1');
});

test('online players require the existing switch before Apply and pass explicit confirmation', async () => {
  const result = review(statusFor('26.3'), { online: 2 });
  assert.equal(result.apply.disabled, true);
  assert.equal(result.consent.role, 'switch');
  assert.ok(result.root.all().some((element) => element.className?.includes('system-ups-shutdown-switch')));
  assert.ok(result.root.all().some((element) => element.textContent === 'Allow the update to interrupt online players.'));
  await result.apply.listeners.click();
  assert.equal(result.calls.length, 0);
  result.consent.checked = true;
  result.consent.listeners.change();
  assert.equal(result.apply.disabled, false);
  await result.apply.listeners.click();
  assert.equal(result.calls.find((call) => call.url?.endsWith('/update')).body.get('confirm_players'), 'yes');
});

test('cross-play incompatibility blocks Apply and explains how to proceed', () => {
  const result = review(statusFor('47.4.2', { installed: '47.4.2', crossplay_enabled: true, geyser_supported_version: '47.7' }));
  assert.equal(result.apply, undefined);
  assert.ok(result.root.all().some((element) => element.textContent?.includes('Disable Cross-play first')));

  const unsupported = review(statusFor('', {
    installed: '26.2', server_type: 'neoforge', server_supported: false,
    crossplay_enabled: true, crossplay_compatible: false,
    reason: 'A usable server build for the selected version could not be confirmed.',
  }));
  assert.equal(unsupported.apply, undefined);
  assert.ok(unsupported.root.all().some((element) => element.textContent === 'A usable server build for the selected version could not be confirmed.'));
  assert.ok(!unsupported.root.all().some((element) => element.textContent?.includes('Disable Cross-play first')));
});

test('mod-loader Version review enables Apply for supported updates and omits image_tag when auto-resolving Java runtime', () => {
  for (const server_type of ['fabric', 'neoforge', 'forge', 'quilt']) {
    const result = review(statusFor('26.3', {
      server_type, installed: '26.2', selected_candidate: '26.3',
      stack_state: 'updates_available', update_available: true, runtime_update_required: true,
      server_supported: true, plan_fingerprint: 'loader-plan',
    }), { changes: [{ field: 'loader_version', label: 'Loader', before: '0.16.10', after: '0.16.14' }], planExtra: { review: 'loader-plan' } });
    assert.ok(result.apply, `${server_type} should render Apply`);
    assert.ok(result.root.all().some((element) => element.textContent === 'Loader: 0.16.10 → 0.16.14'));
  }
  assert.match(source, /const isModLoader = \["fabric", "neoforge", "forge", "quilt"\]\.includes\(minecraft\.server_type\);/);
  assert.match(source, /const imageTag = !form\.elements\.channel && isModLoader \? "" : channel === "custom"/);
});

test('a compatible imported pin stays Specific version when applying a Geyser update', async () => {
  const game = '47.4.2';
  const minecraft = Object.freeze({ version_mode: 'pinned', version: game });
  const form = { elements: { policy: {}, version: {} } };
  const start = source.indexOf('        form.elements.policy.value = ["recommended", "latest", "pinned"]');
  assert.ok(start >= 0);
  const savedPreference = source.match(/const preferredPolicy = [^;]+;/)[0];
  vm.runInNewContext(savedPreference + source.slice(start, source.indexOf('        let previewSequence', start)), { form, minecraft, status: {} });
  assert.match(source, /<option value="pinned">Specific version<\/option>/);
  assert.equal(form.elements.policy.value, 'pinned');
  assert.equal(form.elements.version.value, game);

  const result = review(statusFor(game, {
    installed: game, configured_version: game, policy: 'pinned', crossplay_enabled: true,
    crossplay_compatible: true, geyser_supported_version: '47.7', geyser_state: 'updates_available',
  }), { changes: [], version: form.elements.version.value });
  assert.ok(result.apply);
  await result.apply.listeners.click();
  const { body } = result.calls.find((call) => call.url?.endsWith('/update'));
  assert.equal(body.get('policy'), 'pinned');
  assert.equal(body.get('version'), game);
});

test('a saved preference initializes Version without changing the configured runtime', () => {
  const minecraft = Object.freeze({ version_mode: 'pinned', version: '26.3' });
  const savedPreference = source.match(/const preferredPolicy = [^;]+;/)[0];
  const start = source.indexOf('        form.elements.policy.value = ["recommended", "latest", "pinned"]');
  const initialize = savedPreference + source.slice(start, source.indexOf('        let previewSequence', start));
  for (const preference of ['recommended', 'latest', 'pinned']) {
    const form = { elements: { policy: {}, version: {} } };
    vm.runInNewContext(initialize, { form, minecraft, status: { preferred_version_policy: preference } });
    assert.equal(form.elements.policy.value, preference);
    assert.equal(form.elements.version.value, '26.3');
  }
  assert.match(source, /policyLabel\(preferredPolicy\)/);
});

test('native Bedrock uses the shared status grid and Version form', async () => {
  const renderSource = source.slice(source.indexOf('  const versionUpdateSummary ='), source.indexOf('  window.addEventListener("justvoxel:server-selection-changed"'));
  const content = new Element('div');
  const status = {
    server_type: 'bedrock', server_software: 'Bedrock', installed: '1.26.50',
    configured_version: '1.26.48.1', available: '1.26.51.1', recommended: '1.26.51.1',
    selected_candidate: '1.26.51.1',
    available_channel: 'RELEASE', minecraft_state: 'updates_available', stack_state: 'updates_available',
    geyser_state: 'not_applicable', floodgate_state: 'not_applicable', viaversion_state: 'not_applicable',
    image_tag: 'stable', policy: 'pinned', preferred_version_policy: 'latest', server_supported: true,
  };
  const context = vm.createContext({
    sequence: 0, currentTab: 'minecraft', completedOperation: null, maintenanceRequest: null, content, state: {},
    justVoxelSelectionGeneration: { version: 0 },
    document: { createElement: tag => new Element(tag) },
    card: title => Object.assign(new Element('section'), { textContent: title }),
    line: (label, value) => Object.assign(new Element('div'), { textContent: label + ': ' + value }),
    policyLabel: () => 'Specific version', releaseLabel: () => 'Release',
    stackLabel: value => ({updates_available: 'Updates available', not_applicable: 'Not applicable'})[value],
    wireForm: () => {},
    statusURL: () => '/status', settleSelectChange: async () => {},
    request: async url => url === '/status' ? status : {},
  });
  vm.runInContext(operationStateSource + renderSource + '\nglobalThis.render = render;', context);
  await context.render();
  const nodes = content.all();
  const labels = nodes.map(node => node.textContent).filter(Boolean).join('\n');
  assert.match(labels, /Server software: Bedrock/);
  assert.match(labels, /Installed: 1\.26\.50/);
  assert.match(labels, /Recommended: 1\.26\.51\.1/);
  assert.match(labels, /Minecraft update: Update available/);
  assert.equal(nodes.find(node => node.className === 'notice success').textContent,
    'Update available: Minecraft 1.26.50 → 1.26.51.1.');
  const grid = nodes.find(node => node.className === 'version-status-grid');
  assert.equal(grid.children.length, 12);
  assert.deepEqual(grid.children.slice(7).map(node => node.textContent), [
    'Overall: Updates available', 'Minecraft update: Update available', 'Geyser: Not applicable',
    'Floodgate: Not applicable', 'ViaVersion: Not applicable',
  ]);
  assert.doesNotMatch(labels, /Paper|Apply/);
  const form = nodes.find(node => node.tag === 'form');
  assert.ok(form);
  assert.equal(form.elements.policy.value, 'latest');
  assert.match(form.html, /Review changes/);
  assert.match(form.html, /value="recommended"/);
  assert.match(form.html, /value="pinned"/);
});

test('Bedrock Apply uses the matching review and asks for interruption only for runtime changes', async () => {
  const candidate = statusFor('1.26.70.2', {server_type: 'bedrock', server_supported: true,
    installed: '1.26.66.1', runtime_update_required: true});
  const stale = review(candidate, {planExtra: {review: 'stale'}});
  assert.equal(stale.apply, undefined);

  const cancelled = review(candidate, {online: 1, planExtra: {review: candidate.plan_fingerprint}});
  const cancel = cancelled.root.all().find(node => node.tag === 'button' && node.textContent === 'Cancel review');
  cancel.listeners.click();
  assert.equal(cancelled.calls.length, 0);

  const confirmed = review(candidate, {online: 1, planExtra: {review: candidate.plan_fingerprint}});
  assert.equal(confirmed.apply.disabled, true);
  confirmed.consent.checked = true;
  confirmed.consent.listeners.change();
  await confirmed.apply.listeners.click();
  assert.equal(confirmed.calls.find(call => call.url?.endsWith('/update')).body.get('confirm_players'), 'yes');

  const preference = review({...candidate, selected_candidate: '1.26.66.1', installed: '1.26.66.01',
    runtime_update_required: false}, {online: 1, planExtra: {review: candidate.plan_fingerprint}});
  assert.ok(preference.apply);
  assert.equal(preference.consent, undefined);
});

const localizedWorkspace = fs.readFileSync(workspaceScript, 'utf8');
const localesDir = path.join(serverRoot, 'locales');
const readLocale = locale => JSON.parse(fs.readFileSync(path.join(localesDir, locale + '.json'), 'utf8'));
const englishLocale = readLocale('en');
const i18nSource = fs.readFileSync(path.join(serverRoot, 'static/i18n.js'), 'utf8');

function renderVersionNotice(overrides, locale = 'en') {
  const summaryStart = localizedWorkspace.indexOf('  const versionUpdateSummary =');
  const renderStart = localizedWorkspace.indexOf('  const render = async');
  const panelStart = localizedWorkspace.indexOf('        const panel = card(', renderStart);
  const panelEnd = localizedWorkspace.indexOf('        root.appendChild(panel);', panelStart) + '        root.appendChild(panel);'.length;
  const root = new Element('div');
  const context = vm.createContext({
    root,
    status: {stack_state: 'updates_available', installed: '26.3', minecraft_state: 'up_to_date', geyser_state: 'disabled', floodgate_state: 'disabled', ...overrides},
    nativeBedrock: false, preferredPolicy: 'recommended',
    justVoxelLanguage: {locale, source: englishLocale, messages: locale === 'en' ? englishLocale : readLocale(locale)},
    document: {createElement: tag => new Element(tag), addEventListener() {}},
    card: () => new Element('section'),
    line: (label, value) => Object.assign(new Element('div'), {textContent: label + ': ' + value}),
    stackLabel: value => value === 'disabled' ? 'Cross-play off' : value,
    policyLabel: value => value, releaseLabel: value => value,
  });
  vm.runInContext(i18nSource, context);
  vm.runInContext(localizedWorkspace.slice(summaryStart, renderStart) + localizedWorkspace.slice(panelStart, panelEnd), context);
  const notice = root.all().find(node => node.tag === 'p');
  assert.equal(notice.parent, root.children[0], 'notice is a full-width sibling of the version grid');
  return notice;
}

for (const [name, overrides, expected] of [
  ['Geyser only', {geyser_state: 'updates_available'}, 'Update available: Geyser. Minecraft 26.3 is up to date.'],
  ['Floodgate only', {floodgate_state: 'updates_available'}, 'Update available: Floodgate. Minecraft 26.3 is up to date.'],
  ['Geyser and Floodgate', {geyser_state: 'updates_available', floodgate_state: 'updates_available'},
    'Updates available: Geyser and Floodgate. Minecraft 26.3 is up to date.'],
  ['Minecraft only', {minecraft_state: 'updates_available', installed: '26.2', selected_candidate: '26.3'},
    'Update available: Minecraft 26.2 → 26.3.'],
  ['Minecraft, Geyser and Floodgate', {minecraft_state: 'updates_available', installed: '26.2', selected_candidate: '26.3',
    geyser_state: 'updates_available', floodgate_state: 'updates_available'},
    'Updates available: Minecraft 26.2 → 26.3, Geyser and Floodgate.'],
  ['Container image within the reviewed stack', {image_state: 'updates_available', geyser_state: 'updates_available',
    viaversion_state: 'managed_automatically'}, 'Updates available: Geyser and Container image. Minecraft 26.3 is up to date.'],
  ['unknown installed version', {installed: '', geyser_state: 'updates_available'}, 'Update available: Geyser.'],
  ['Minecraft status unavailable', {minecraft_state: 'unavailable', floodgate_state: 'updates_available'}, 'Update available: Floodgate.'],
  ['verified candidate older than newest available', {minecraft_state: 'updates_available', installed: '1.20.6',
    selected_candidate: '1.21.4', available: '1.21.8'}, 'Update available: Minecraft 1.20.6 → 1.21.4.'],
  ['different installed version', {installed: '1.20.6', image_state: 'updates_available'},
    'Update available: Container image. Minecraft 1.20.6 is up to date.'],
  ['no identified update', {viaversion_state: 'updates_available', geyser_state: 'managed_automatically'},
    'Compatible server updates are ready to review.'],
  ['up-to-date stack', {stack_state: 'up_to_date'}, 'Your JustVoxel server is up to date. No action needed.'],
]) {
  test(`Version update notice covers ${name}`, () => {
    const notice = renderVersionNotice(overrides);
    assert.equal(notice.className, 'notice success');
    assert.equal(notice.textContent, expected);
  });
}

test('Version status warnings take precedence over component summaries', () => {
  const reason = 'Server update information could not be verified. Try again later.';
  const incompatible = 'Bedrock cross-play is not supported for the selected Minecraft version.';
  for (const [stackState, detail, crossplayEnabled] of [
    ['unavailable', reason, false],
    ['updates_available', incompatible, true],
  ]) {
    const notice = renderVersionNotice({
      stack_state: stackState, reason: detail, image_state: 'updates_available',
      crossplay_enabled: crossplayEnabled, crossplay_compatible: false,
    });
    assert.equal(notice.className, 'notice warning');
    assert.equal(notice.textContent, detail);
  }
});

test('Verified container-only updates direct users to the Container tab with a green notice and no Apply action', () => {
  const reason = 'Container image update available. Use the Container tab.';
  for (const server_type of ['fabric', 'quilt', 'forge', 'neoforge', 'paper', 'purpur', 'pufferfish', 'leaf']) {
    const network = ['paper', 'purpur', 'pufferfish', 'leaf'].includes(server_type);
    const status = {server_type, stack_state: 'container_update_available', image_state: 'updates_available',
      minecraft_state: 'up_to_date', update_available: false, reason,
      ...(network && {geyser_state: 'managed_by_network', floodgate_state: 'managed_by_network', network_floodgate_state: 'up_to_date'})};
    const notice = renderVersionNotice(status);
    assert.equal(notice.className, 'notice success');
    assert.equal(notice.textContent, reason);
    const result = review(statusFor('26.2', status));
    assert.equal(result.apply, undefined);
    assert.ok(result.root.all().some(node => node.textContent === reason));
  }
});

test('Unsupported Minecraft changes and Network Floodgate updates remain visible and cannot apply', () => {
  for (const [stack_state, minecraft_state, reason, className] of [
    ['update_unsupported', 'updates_available', 'These updates cannot be applied from the Version workspace.', 'notice warning'],
    ['network_update_available', 'up_to_date', 'A Floodgate update is available for this Network backend.', 'notice success'],
  ]) {
    const status = {stack_state, minecraft_state, update_available: false, reason};
    const notice = renderVersionNotice(status);
    assert.equal(notice.className, className);
    assert.equal(notice.textContent, reason);
    assert.equal(review(statusFor(minecraft_state === 'up_to_date' ? '26.2' : '26.3', status)).apply, undefined);
  }
  const enrolled = {stack_state: 'up_to_date', geyser_state: 'managed_by_network', floodgate_state: 'managed_by_network'};
  assert.equal(renderVersionNotice(enrolled).textContent, 'Minecraft 26.3 is up to date.');
});

test('Version summaries localize their component list and keep placeholders consistent across locales', () => {
  const expectedPlaceholders = {
    'version.update.available_one': ['components'],
    'version.update.available_many': ['components'],
    'version.update.minecraft_transition': ['candidate', 'installed'],
    'version.update.with_current_minecraft': ['installed', 'summary'],
    'version.update.not_applied': [],
    'version.update.recovered': [],
    'version.update.recovered_stopped': [],
    'version.update.recovered_offline': [],
    'version.update.restored': [],
    'version.recovery.confirm_start': [],
  };
  for (const filename of fs.readdirSync(localesDir).filter(name => name.endsWith('.json'))) {
    const messages = readLocale(path.basename(filename, '.json'));
    for (const [key, expected] of Object.entries(expectedPlaceholders)) {
      assert.ok(messages[key], `${filename}: ${key}`);
      const placeholders = [...messages[key].matchAll(/\{(\w+)\}/g)].map(match => match[1]).sort();
      assert.deepEqual(placeholders, expected, `${filename}: ${key}`);
    }
  }
  const notice = renderVersionNotice({geyser_state: 'updates_available', image_state: 'updates_available'}, 'fr-FR');
  assert.equal(notice.textContent, 'Mises à jour disponibles\u00a0: Geyser et Image du conteneur. Minecraft 26.3 est à jour.');
});

test('review Apply never automatically replans or retries', async () => {
  const result = review(statusFor('26.3', {plan_fingerprint: 'reviewed-instance-plan'}), { refreshed: statusFor('26.4') });
  await result.apply.listeners.click();
  const calls = result.calls.filter(call => call.url);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, '/api/version/workspace/update');
  assert.equal(calls[0].body.get('plan_fingerprint'), 'reviewed-instance-plan');
});

test('persistent polling updates the frame, keeps journal messages once, and renders terminal evidence', async () => {
  let nextPoll;
  let result = { operation: { operation_id: 'operation-1', state: 'running', status: 'Creating cold backup.' } };
  const messages = [];
  const content = new Element('div');
  const context = vm.createContext({
    URLSearchParams, updateOperation: '', completedOperation: null, state: {dataset: {notification: "busy"}, textContent: "Loading…"}, content, operationKinds: new Map(),
    currentTab: 'minecraft',
    justVoxelSelectionGeneration: { version: 0 },
    document: { createElement: tag => new Element(tag) },
    card: title => { const panel = new Element('section'); if (title) { const heading = new Element('h2'); heading.textContent = title; panel.append(heading); } return panel; },
    request: async (url) => { assert.equal(url, '/api/version/workspace/update-operation?id=operation-1'); return result; },
    render: async (message, operation) => { messages.push({message, operation}); },
    setTimeout: (callback, delay) => { assert.equal(delay, 2000); nextPoll = callback; },
  });
  const pollingSource = source.slice(source.indexOf('  const operationFrame ='), source.indexOf('  // Let the native select'));
  vm.runInContext(operationStateSource + pollingSource + '\nglobalThis.watchUpdate = watchUpdate; globalThis.operationFrame = operationFrame;', context);
  content.append(context.operationFrame(result.operation));
  await context.watchUpdate('operation-1');
  assert.equal(context.state.textContent, '');
  assert.equal(content.all().filter(node => node.textContent === 'Creating cold backup.').length, 1);
  assert.equal(context.updateOperation, 'operation-1');
  assert.match(content.children[0].className, /is-running/);
  assertOperationNotice(content.children[0], 'busy');
  assert.equal(context.operationFrame(result.operation).children[0].textContent, 'Server update in progress');
  result = { operation: { operation_id: 'operation-1', state: 'succeeded', status: 'Server update completed.' } };
  await nextPoll();
  assert.equal(context.updateOperation, '');
  assert.equal(messages[0].message, '');
  assert.equal(messages[0].operation, result.operation);
  assert.match(content.children[0].className, /is-succeeded/);
  assertOperationNotice(content.children[0], 'success');
  assert.equal(content.children[0].children[0].textContent, 'Server update succeeded');
  context.operationKinds.set('operation-1', 'container');
  assert.equal(context.operationFrame(result.operation).children[0].textContent, 'Container update succeeded.');
  context.operationKinds.clear();
  assert.equal(context.operationFrame(result.operation).children[0].textContent, 'Server update succeeded');
  for (const state of ['failed', 'needs_attention']) {
    const frame = context.operationFrame({state, status:'Actual persistent failure message.'});
    assert.match(frame.className, /is-failed/);
    assert.equal(assertOperationNotice(frame, 'error').textContent, 'Actual persistent failure message.');
  }
});
test('Minecraft update started is limited to active operations and cleared by terminal polling', async () => {
  const context = operationPresentation();
  const root = new Element('div');
  const state = new Element('p');
  const started = 'Minecraft update started.';
  Object.assign(context, {
    root, content: new Element('div'), state, failed: false, ticket: 1, sequence: 1,
    initializePreview: undefined, settleSelectChange: async () => {}, quiet: false, current: () => true,
    currentTab: 'minecraft', containerPending: {}, watchUpdate: () => {},
    justVoxelSelectionGeneration: {version: 0}, URLSearchParams, updateOperation: '', completedOperation: null,
    request: async () => ({operation: context.operation}),
    render: async message => assert.equal(message, ''),
  });
  const finish = source.slice(versionRenderTail, source.indexOf('    } catch (failure)', versionRenderTail));
  const watcher = source.slice(source.indexOf('  const watchUpdate ='), source.indexOf('  // Let the native select'));
  vm.runInContext(watcher + '\nglobalThis.watch = watchUpdate;', context);
  for (const operationState of ['running', 'failed', 'needs_attention', 'succeeded', 'resolved', null]) {
    context.operation = operationState ? {operation_id: 'current', state: operationState} : null;
    context.pending = {operation: context.operation};
    context.message = started;
    await vm.runInContext('(async () => {\n' + finish + '\n})()', context);
    assert.equal(state.textContent, operationState === 'running' ? started : '');
    assert.equal(state.dataset.notification, operationState === 'running' ? 'busy' : undefined);
    if (operationState && operationState !== 'running') {
      // Also clear the plain startup message from an earlier rendition.
      state.textContent = started;
      await context.watch('current');
      assert.equal(state.textContent, '');
    }
  }
});

function operationPresentation(operationKinds = new Map()) {
  const context = vm.createContext({
    operationKinds, document: { createElement: tag => new Element(tag) },
    card: title => {
      const panel = new Element('section');
      panel.className = 'panel details';
      if (title) panel.append(Object.assign(new Element('h2'), { textContent: title }));
      return panel;
    },
  });
  vm.runInContext(operationStateSource + operationFrameSource + '\nglobalThis.operationFrame = operationFrame;', context);
  return context;
}
function assertOperationNotice(frame, variant) {
  assert.ok(frame, 'operation status frame is present');
  assert.ok('versionOperation' in frame.dataset);
  assert.equal(frame.role, 'status');
  assert.doesNotMatch(frame.className, /\b(?:notice|warning|workspace-notification)\b/);
  const notices = frame.all().filter(node => (node.className || '').split(/\s+/).includes('workspace-notification'));
  assert.equal(notices.length, 1);
  assert.equal(notices[0].dataset.notification, variant);
  return notices[0];
}
test('unknown operation after reconnect uses generic success without inferring its kind', () => {
  // Even a remembered kind for a different operation is not evidence for this one.
  const context = operationPresentation(new Map([['previous-operation', 'container']]));
  Object.assign(context, {
    root: new Element('div'), pending: {}, confirmedOperation: { operation_id: 'reconnected', state: 'succeeded', status: 'Server update completed.' },
    updateOperation: '', watchUpdate: () => assert.fail('A successful operation must not restart polling'),
  });
  const start = source.indexOf('      const operation = pending.operation || confirmedOperation;');
  vm.runInContext(source.slice(start, source.indexOf('      {\n        const panel = card("Minecraft Version");', start)), context);
  assert.equal(context.root.children[0].children[0].textContent, 'Server update succeeded');
  assert.equal(context.operationKinds.has('reconnected'), false);
});
test('recovered Version operations warn while Container and Switch retain their presentation', () => {
  for (const [state, status, text] of [
    ['resolved', '', 'The previous Minecraft runtime was verified and kept.'],
    ['resolved', 'The server remained stopped.', 'The committed configuration and local image were verified. The server remained stopped.'],
    ['resolved', 'The server was returned to its stopped state.', 'The previous Minecraft runtime was verified and kept. The server is stopped.'],
    ['rolled_back', '', 'The previous Minecraft runtime was restored and verified.'],
  ]) {
    const version = operationPresentation().operationFrame({operation_id:'resolved-operation', operation_type:'minecraft_update', state, status});
    assert.equal(version.children[0].textContent, 'Update not applied');
    assert.equal(assertOperationNotice(version, 'warning').textContent, text);
  }
  const operation = {operation_id:'resolved-operation',state:'resolved',status:''};
  for (const [kind, title] of [['container','Container update stopped — current runtime kept.'], ['switch','Current version kept']]) {
    const frame = operationPresentation(new Map([[operation.operation_id, kind]])).operationFrame(operation);
    assert.equal(frame.children[0].textContent, title);
    assertOperationNotice(frame, 'success');
  }
});
test('render shows journal progress once inside the operation frame and preserves unrelated messages', async () => {
  const operation = { operation_id: 'persisted', state: 'running', status: 'Creating cold backup.' };
  const context = operationPresentation();
  const root = new Element('div');
  root.append(context.operationFrame(operation));
  Object.assign(context, { root, operation, pending: {}, containerPending: {}, content: new Element('div'), state: new Element("p"), failed: false, quiet: false, current: () => true, watchUpdate: () => {}, updateOperation: '', initializePreview: undefined, settleSelectChange: async () => {} });
  assert.ok(versionRenderTail >= 0);
  const finish = source.slice(versionRenderTail, source.indexOf('    } catch (failure)', versionRenderTail));
  for (const [message, expected] of [
    ['', ''], [operation.status, ''], ['Response lost', 'Response lost'],
    ['Verification failed.', 'Verification failed.'],
    ['Current version kept. Review changes again when ready.', 'Current version kept. Review changes again when ready.'],
  ]) {
    context.message = message;
    await vm.runInContext('(async () => {\n' + finish + '\n})()', context);
    assert.equal(context.state.textContent, expected);
    assert.equal(context.content.all().filter(node => node.textContent === operation.status).length, 1);
    assert.equal(context.content.children[0].children[0].children[1].textContent, operation.status);
    assert.ok(!context.content.all().some(node => node.textContent === 'Server update started.'));
  }
});
const css = readFileSync(path.join(__dirname, '../webui/internal/server/static/app.css'), 'utf8');
function cssRule(selector) {
  const start = css.indexOf(selector + '{');
  assert.ok(start >= 0, selector);
  return css.slice(start + selector.length + 1, css.indexOf('}', start));
}
test('Version configuration warnings span the shared preview grid', () => {
  assert.equal(cssRule('.version-workspace-body [data-version-preview] > .notice.warning'), 'grid-column:1 / -1');
});
test('Minecraft overview keeps game status separate and gives the waiting version a full desktop line', () => {
  const start = source.indexOf('        const panel = card("Minecraft Version");');
  const end = source.indexOf('        panel.appendChild(grid);', start);
  const selectionStart = source.indexOf('      const nativeBedrock =');
  const selection = source.slice(selectionStart, source.indexOf('      const operation =', selectionStart));
  const context = vm.createContext({
    document:{createElement:tag=>new Element(tag)},
    minecraft:{version_mode:'recommended'},
    status:{server_type:'paper',installed:'26.2',available:'26.3',recommended:'26.2',crossplay_enabled:true,policy:'recommended',minecraft_state:'up_to_date',stack_state:'updates_available',image_state:'updates_available'},
    policyLabel:value=>value,releaseLabel:value=>value,stackLabel:value=>value,
  });
  const helpers = source.slice(source.indexOf('  const line ='), source.indexOf('  const stackLabel ='));
  vm.runInContext(helpers + selection + source.slice(start,end) + '\nglobalThis.grid = grid;', context);
  const entry = label => context.grid.children.find(row => row.children[0].textContent === label);
  assert.equal(entry('Minecraft update').children[1].textContent, 'up_to_date');
  const waiting = entry('New Minecraft version');
  assert.ok(waiting.className.includes('version-new-minecraft'));
  assert.equal(waiting.children[1].textContent, '26.3 · Waiting for cross-play support');
  assert.match(cssRule('.version-workspace-body .version-status-grid>.version-new-minecraft'), /grid-column:1 \/ -1/);
  assert.match(cssRule('.version-workspace-body .version-new-minecraft strong'), /white-space:nowrap;overflow-wrap:normal/);
  assert.doesNotMatch(cssRule('.version-workspace-body .version-new-minecraft strong'), /font-size/);
  assert.ok(!context.grid.all().some(node=>['button','input','select'].includes(node.tag)));

});
test('Minecraft Update uses the shared green and yellow notices in dark and light themes', () => {
  assert.equal(cssRule('.version-workspace-body .version-operation-status'), 'border:0;background:none;box-shadow:none');
  assert.doesNotMatch(css, /--version-operation-accent|\.version-operation-status\.(?:notice|is-)/);
  const green = '.workspace-notification:is([data-notification="busy"],[data-notification="success"])';
  const yellow = '.workspace-notification:is([data-notification="error"],[data-notification="warning"])';
  const spinner = '.workspace-notification[data-notification="busy"]::before';
  assert.match(cssRule(green), /border-color:#4f8b69;background:#22382c/);
  assert.match(cssRule(yellow), /border-color:#ab873e;background:#4a3b22/);
  assert.match(cssRule(spinner), /content:"".*animation:migration-spin/);
  // Both palettes and the spinner use the same top-level rules under either
  // color scheme, with no theme-specific notification selectors or overrides.
  const notificationStyles = [...css.matchAll(/([^{}]*\.workspace-notification[^{}]*)\{/g)]
    .map(match => match[1].trim());
  assert.deepEqual(notificationStyles, [
    '.migration-workspace-state:empty,.workspace-notification:empty',
    '.workspace-notification[data-notification]',
    green, yellow, spinner,
  ]);
  for (const selector of ['.version-workspace-body .version-operation-status', green, yellow, spinner]) {
    const precedingCSS = css.slice(0, css.indexOf(selector + '{'))
      .replace(/\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/g, '');
    assert.equal(precedingCSS.split('{').length, precedingCSS.split('}').length, selector);
  }
  assert.ok(!source.includes('state.textContent = operation?.status'));
  assert.ok(source.includes('const progress = operationFrame(operation)'));
});

test('failed operation keeps recovery acknowledgement and reconnect polling stays intact', async () => {
  const start = source.indexOf('      const operation = pending.operation || confirmedOperation;');
  const end = source.indexOf('      {\n        const panel = card("Minecraft Version");', start);
  for (const outcome of ['resolved', 'rolling_back', 'error']) {
    const calls = [];
    const root = new Element('div');
    const context = vm.createContext({
      root, pending:{operation:{operation_id:'persisted',state:'needs_attention',status:'Recovery evidence retained.'}},
      confirmedOperation:null,completedOperation:null,updateOperation:'',csrf:'csrf',URLSearchParams,state:{},
      selection:0, justVoxelSelectionGeneration:{version:0},
      currentTab:'minecraft', maintenanceRequest:null,
      current:()=>context.justVoxelSelectionGeneration.version===0,
      document:{createElement:tag=>new Element(tag)},
      card:() => new Element('section'), operationKinds:new Map(),
      request: async (url, options) => {
        calls.push({url, body: options.body});
        if (outcome === 'error') throw new Error('Verification failed.');
        return {operation: {operation_id: 'persisted', state: outcome}};
      },
      render:async (message, operation)=>calls.push({message, operation}),
      watchUpdate:id=>calls.push({watch:id}),
    });
    vm.runInContext(operationStateSource + operationFrameSource + source.slice(start,end),context);
    const acknowledge = root.all().find(node=>node.tag==='button');
    assert.equal(acknowledge.textContent,'Keep current version');
    const frame = root.children[0];
    const notice = assertOperationNotice(frame, 'error');
    assert.deepEqual(frame.children, [notice]);
    assert.equal(notice.children[0].textContent, 'Recovery evidence retained.');
    assert.equal(acknowledge.parent.className, 'action-row');
    assert.equal(acknowledge.parent.parent, notice);
    assert.match(cssRule('.version-workspace-body .version-recovery-notice[data-notification]'), /flex-wrap:wrap/);
    assert.match(cssRule('.version-workspace-body .version-recovery-notice>.action-row'), /margin:0 0 0 auto/);
    context.justVoxelSelectionGeneration.version++;
    await acknowledge.listeners.click();
    assert.equal(calls.length, 0);
    context.justVoxelSelectionGeneration.version--;
    await acknowledge.listeners.click();
    assert.equal(calls[0].url,'/api/version/workspace/update');
    assert.equal(calls[0].body.get('operation_id'),'persisted');
    assert.equal(calls[0].body.get('acknowledge'),'yes');
    assert.equal(calls[0].body.has('plan_fingerprint'),false);
    if (outcome === 'error') {
      assert.equal(context.state.textContent,'Verification failed.');
      assert.equal(acknowledge.disabled,false);
      assert.equal(calls.length,1);
    } else if (outcome === 'rolling_back') {
      assert.deepEqual(calls.slice(1), [{message: '', operation: {operation_id:'persisted', state:outcome}}, {watch:'persisted'}]);
    } else {
      assert.equal(calls[1].message,'');
      assert.deepEqual(calls[1].operation, {operation_id:'persisted', state:'resolved'});
    }
  }
  assert.ok(source.includes('completedOperation = operation;'));
  assert.ok(source.includes('confirmedOperation = completedOperation'));
  assert.ok(source.includes('watchUpdate(operation.operation_id)'));
});

test('stopped Version recovery binds the startup confirmation to the selected operation', async () => {
  const start = source.indexOf('      const operation = pending.operation || confirmedOperation;');
  const end = source.indexOf('      {\n        const panel = card("Minecraft Version");', start);
  for (const decision of ['cancel', 'confirm', 'server changed']) {
    const requests = [];
    const generation = {version: 0};
    const root = new Element('div');
    const operation = {operation_id:'persisted',operation_type:'minecraft_update',state:'needs_attention',status:'Recovery required.'};
    const context = vm.createContext({
      root, pending:{operation}, confirmedOperation:null, completedOperation:null, updateOperation:'', csrf:'csrf',
      URLSearchParams, state:new Element('p'), selection:0, justVoxelSelectionGeneration:generation,
      currentTab:'minecraft', maintenanceRequest:null, current:()=>generation.version === 0,
      document:{createElement:tag=>new Element(tag)}, card:()=>new Element('section'), operationKinds:new Map(),
      jvConfirmPopup: async (_category, title, message) => {
        assert.equal(title, 'Keep current version');
        assert.match(message, /temporarily for verification/);
        if (decision === 'server changed') generation.version++;
        return decision !== 'cancel';
      },
      request:async (_url, options)=>{
        requests.push(new URLSearchParams(options.body));
        if (requests.length === 1) return {confirm_recovery_start:true};
        return {operation:{...operation,state:'rolling_back'}};
      },
      render:async () => {},
      watchUpdate:id=>assert.equal(id, operation.operation_id),
    });
    vm.runInContext(operationStateSource + operationFrameSource + source.slice(start,end),context);
    await root.all().find(node=>node.tag==='button').listeners.click();
    assert.equal(requests[0].has('confirm_recovery_start'), false);
    assert.equal(requests.length, decision === 'confirm' ? 2 : 1);
    if (decision === 'confirm') {
      assert.equal(requests[1].get('confirm_recovery_start'), 'yes');
      assert.equal(requests[1].get('operation_id'), operation.operation_id);
      assert.equal(requests[1].get('csrf'), 'csrf');
    }
  }
});

test('selection generation detaches scheduled update watching without cancelling the backend operation', async () => {
  const requests = [];
  let nextPoll;
  const context = vm.createContext({
    justVoxelSelectionGeneration: {version: 0}, URLSearchParams, updateOperation:'', completedOperation:null,
    currentTab:'minecraft',
    state:new Element("p"), content:{querySelector:()=>null},
    request:async url => {
      requests.push(url);
      return {operation:{operation_id:'old-operation',state:'running'}};
    },
    setTimeout:callback=>{nextPoll=callback;},
  });
  const start = source.indexOf('  const watchUpdate =');
  const end = source.indexOf('  // Let the native select', start);
  vm.runInContext(operationStateSource + source.slice(start,end) + '\nglobalThis.watch = watchUpdate;', context);
  await context.watch('old-operation');
  assert.equal(requests.length,1);
  context.justVoxelSelectionGeneration.version++;
  context.state.textContent = 'New server';
  await nextPoll();
  assert.equal(requests.length,1, 'old watcher must not request the operation through the new selection');
  assert.equal(context.state.textContent,'New server');
  assert.ok(requests.every(url=>url.startsWith('/api/version/workspace/update-operation?')));
});

test('Version contains only Container and Version tabs and no software switching branch', () => {
  const html=readFileSync(path.join(__dirname,'../webui/internal/server/templates/header.html'),'utf8');
  assert.deepEqual([...html.matchAll(/data-version-tab="[^"]+"[^>]*>([^<]+)<\/button>/g)].map(match=>match[1]),['Container','Version']);
  assert.deepEqual([...html.matchAll(/data-version-tab="([^"]+)"/g)].map(match=>match[1]),['container','minecraft']);
  assert.doesNotMatch(source, /currentTab === "software"|version-software-choice|Switch Available/);
});

class ContainerElement extends Element {
  set textContent(value) { this.ownText = String(value); this.children = []; }
  get textContent() { return (this.ownText || '') + this.children.map(child => child.textContent).join(' '); }
  set innerHTML(_) { throw new Error('Container output must use textContent'); }
}
function containerWorkspace({status = 'up_to_date', running = true, pending, statusReply, traceReply, selected = 'jv-family1', previousImages = [], retentionCount = 1, retentionReply, operationReply, serverType = 'paper', imageTag = 'stable', runtimeReply, channelPlanReply, channelStatusReply, channelApplyReply, reviewedPending, online = 0} = {}) {
  const calls = [], timers = [], renders = [];
  const content = new ContainerElement('div');
  const context = vm.createContext({
    URLSearchParams, encodeURIComponent, Number, Boolean, String,
    justVoxelSelectionGeneration: {version: 0}, currentTab: 'container', sequence: 1,
    csrf: 'csrf', content, state: new ContainerElement("p"), operationKinds: new Map(), completedOperation: null, updateOperation: '',
    maintenanceRequest: null,
    selectTab: tab => { context.currentTab = tab; },
    statusURL: (policy='',version='',server_type='',image_tag='') => '/api/version/workspace/status?' + new URLSearchParams({policy,version,server_type,image_tag}),
    stackLabel: value => value, policyLabel: value => value,
    watchUpdate: id => {calls.push({watch:id});},
    justVoxelStaleSelection: () => Object.assign(new Error('Stale selection'), {staleSelection:true}),
    versionDialog: {querySelector: () => ({selectedOptions:[{textContent:'22222'}]})},
    document: {createElement: tag => new ContainerElement(tag), createElementNS: (_, tag) => new ContainerElement(tag)},
    card: title => {
      const panel=new ContainerElement('section');panel.className='panel details';
      if (title) panel.append(Object.assign(new ContainerElement('h2'),{textContent:title}));
      return panel;
    },
    line: (label,value) => {const row=new ContainerElement('div');row.append(Object.assign(new ContainerElement('span'),{textContent:label}),Object.assign(new ContainerElement('strong'),{textContent:value||'Unavailable'}));return row;},
    window: {confirm: () => true},
    request: async (url,options) => {
      calls.push({url,body:options?.body});
      if(url==='/api/version/container/status') return statusReply ? statusReply() : {instance_id:selected,server_name:'22222',image:'docker.io/itzg/minecraft-server:stable',state:status,running,plan_fingerprint:status==='unavailable'?'':'reviewed',restore_fingerprint:'local-reviewed',keep_previous_images:retentionCount,previous_images:previousImages};
      if(url.startsWith('/api/version/container/operation')) return {operation:operationReply ? operationReply(url) : pending};
      if(url.startsWith('/api/version/workspace/status?')) {
        const tag = new URLSearchParams(url.split('?')[1]).get('image_tag');
        const runtime = {server_type:serverType,configured_server_type:serverType,server_software:serverType==='spigot'?'Spigot':serverType,image_tag:tag||imageTag,configured_image_tag:imageTag,policy:'pinned',configured_version:'26.3',installed:'26.3',server_supported:true,stack_state:'updates_available',image_state:'updates_available',plan_fingerprint:'channel-reviewed'};
        return tag ? (channelStatusReply ? channelStatusReply(runtime) : runtime) : (runtimeReply ? runtimeReply(runtime) : runtime);
      }
      if(url==='/api/version/workspace/update-operation') return {operation:reviewedPending};
      if(url==='/api/minecraft/workspace/settings/plan') {
        const plan = {review:'channel-reviewed',changes:[{field:'image_tag',before:imageTag,after:options.body.get('image_tag')}]};
        return channelPlanReply ? channelPlanReply(plan) : plan;
      }
      if(url==='/api/version/workspace/update') return channelApplyReply ? channelApplyReply(options.body) : {operation:{operation_id:'channel-1',state:'running'}};
      if(url==='/api/minecraft/workspace/snapshot') return {players:{online}};
      if(url==='/api/version/container/retention') return retentionReply ? retentionReply() : {ok:true};
      if(url==='/api/version/container/acknowledge') { pending = undefined; return {operation:{state:'resolved'}}; }
      if(url==='/api/version/container/update') return {operation:{operation_id:'container-1',state:'running'}};
      throw new Error(url);
    },
    fetch: async url => {calls.push({trace:url});return {ok:true,text:async()=>traceReply?traceReply():'Copying blob one\nCopying config one\nWriting manifest one'};},
    setTimeout: (fn,delay) => {assert.equal(delay,2000);timers.push(fn);},
    render: async () => {renders.push('refresh');},
  });
  const start=source.indexOf('  let containerCompleted =');
  const end=source.indexOf('  const render = async',start);
  vm.runInContext(operationStateSource + operationFrameSource + reviewSource + source.slice(start,end)+'\nglobalThis.mount = renderContainer;',context);
  return {context,content,calls,timers,renders,mount:()=>context.mount(context.sequence,context.justVoxelSelectionGeneration.version,''),
    toggles:()=>content.all().filter(node=>node.tag==='input'&&node.type==='checkbox'),
    update:()=>content.all().find(node=>node.tag==='button'&&node.textContent==='Update'),
    terminal:()=>content.all().find(node=>'containerTerminal' in node.dataset)};
}
for(const [status,label,disabled] of [['up_to_date','Up to date',true],['update_available','Update available',false],['image_missing','Download required',false],['unavailable','Unable to check',true]]) {
  test('Container '+status+' uses approved rows and bounded actions',async()=>{
    const page=containerWorkspace({status});await page.mount();
    const rows=page.content.all().filter(node=>'containerRow' in node.dataset);
    assert.deepEqual(rows.map(row=>row.dataset.containerRow),['identity','controls']);
    assert.match(rows[0].textContent,/Server 22222.*Image docker.io\/itzg\/minecraft-server:stable/);
    assert.match(rows[0].textContent,new RegExp('Status '+label));
    assert.equal(rows[0].className,'version-status-grid version-container-row version-container-summary');
    assert.equal(rows[0].children.length,3);
    assert.equal(page.update().disabled,disabled);
    assert.ok(page.toggles().every(input=>input.disabled===disabled&&!input.checked));
    assert.equal(page.timers.length,0,'idle availability must not poll');
    assert.equal(page.calls.filter(call=>call.url?.startsWith('/api/version/workspace/status?')).length,1,'runtime metadata is read once without polling');
  });
}
test('Container backup and restart coupling, stopped state, and restart-only action',async()=>{
  const page=containerWorkspace({status:'update_available'});await page.mount();
  const [restart,backup]=page.toggles();
  backup.checked=true;backup.listeners.change();assert.equal(restart.checked,true);
  restart.checked=false;restart.listeners.change();assert.equal(backup.checked,false);
  const stopped=containerWorkspace({status:'image_missing',running:false});await stopped.mount();
  assert.ok(stopped.toggles().every(input=>input.disabled&&!input.checked));
  assert.equal(stopped.update().disabled,false);
  assert.match(stopped.content.textContent,/next server start/);
  const deferred=containerWorkspace({status:'restart_needed'});await deferred.mount();
  assert.equal(deferred.update().disabled,true);
  deferred.toggles()[0].checked=true;deferred.toggles()[0].listeners.change();
  assert.equal(deferred.update().disabled,false);
});
test('Container polling replaces real trace text and refreshes on completion',async()=>{
  let trace='Copying blob first';
  const op={operation_id:'container-1',state:'running'};
  const page=containerWorkspace({pending:op,traceReply:()=>trace});await page.mount();
  await new Promise(resolve=>setImmediate(resolve));
  assertOperationNotice(page.content.querySelector('[data-version-operation]'), 'busy');
  assert.equal(page.terminal().textContent,trace);
  assert.ok(page.calls.some(call=>call.trace==='/api/operations/container-1/trace'));
  trace='Copying blob first\nCopying config final\nWriting manifest final';
  op.state='succeeded';await page.timers.shift()();
  assertOperationNotice(page.content.querySelector('[data-version-operation]'), 'success');
  assert.equal(page.terminal().textContent,trace);
  assert.equal(page.renders.length,1);
});
test('Container stale status and stale trace cannot replace a new selection',async()=>{
  let resolveStatus;
  const page=containerWorkspace({statusReply:()=>new Promise(resolve=>{resolveStatus=resolve;})});
  const old=page.mount();
  page.context.justVoxelSelectionGeneration.version++;page.context.sequence++;
  const replacement=new ContainerElement('div');replacement.textContent='Server B';page.content.replaceChildren(replacement);
  resolveStatus({state:'update_available',server_name:'Server A',image:'old-image'});await old;
  assert.equal(page.content.textContent,'Server B');
  let resolveTrace;
  const active=containerWorkspace({pending:{operation_id:'old-op',state:'running'},traceReply:()=>new Promise(resolve=>{resolveTrace=resolve;})});
  const oldTrace=active.mount();await new Promise(resolve=>setImmediate(resolve));
  active.context.justVoxelSelectionGeneration.version++;active.context.sequence++;
  active.content.replaceChildren(Object.assign(new ContainerElement('div'),{textContent:'New server terminal'}));
  resolveTrace('Old server trace');await oldTrace;
  assert.equal(active.content.textContent,'New server terminal');assert.equal(active.timers.length,0);
});

const retainedImage = digest => ({digest,image:'docker.io/itzg/minecraft-server:stable',retained_at:'2026-10-27T12:00:00Z',size:1048576});
const containerMetrics = page => Object.fromEntries(page.content.all().find(node=>node.className==='backup-library-summary').children.map(cell=>cell.children.map(node=>node.textContent)));
const retentionInput = page => page.content.all().find(node=>node.type==='number');
const changeRetention = (page,value) => {const input=retentionInput(page);input.value=value;input.listeners.input();};
test('Container frames summary, configuration and history with separate action lanes',async()=>{
 const page=containerWorkspace();await page.mount();
 const root=page.content.children[0], panel=root.children[0];
 const configuration=panel.children.find(node=>node.className==='version-container-configuration');
 const controls=configuration.children.find(node=>node.dataset.containerRow==='controls');
 const identity=panel.children.find(node=>node.dataset.containerRow==='identity');
 const history=panel.children.find(node=>node.className==='version-container-history');
 assert.deepEqual(page.content.all().filter(node=>node.tag==='h2').map(node=>node.textContent),['Minecraft Container','Container configuration','Previous Container Images']);
 assert.deepEqual(identity.children.map(cell=>cell.children[0].textContent),['Server','Image','Status']);
 assert.ok(identity.children.every(cell=>cell.children[1].tag==='strong'));
 assert.equal(identity.className,'version-status-grid version-container-row version-container-summary');
 assert.deepEqual(controls.children.map(node=>node.children[0].textContent),['Server update channel','Keep previous images','Restart server now','Create backup before restart','Update']);
 assert.equal(retentionInput(page).parent,controls.children[1]);
 const lane=controls.children.at(-1);
 assert.equal(lane.className,'version-container-action-lane');
 assert.equal(page.update().parent,lane);
 assert.ok(!identity.all().includes(page.update()));
 assert.ok(controls.all().includes(page.update()));
 const [header, configurationControls] = configuration.children;
 assert.equal(header.className,'version-container-configuration-header');
 assert.equal(configurationControls,controls);
 const [heading, helper] = header.children;
 assert.equal(heading.textContent,'Container configuration');
 assert.equal(helper.className,'muted compact');
 assert.equal(helper.textContent,'The new image will be used on the next server start.');
 assert.equal(helper.hidden,true);
 assert.equal(page.terminal().parent,root);assert.equal(root.children.at(-1),page.terminal());
 assert.equal(page.terminal().hidden,true);
 assert.equal(history.children[1].className,'backup-file-grid');
 assert.equal(history.children[1].children[0].className,'backup-library-empty');
 assert.match(history.textContent,/No previous container images\./);
 const footer=history.children.at(-1);
 assert.equal(footer.className,'backup-command-bar version-container-footer');
 assert.equal(footer.children[0].className,'backup-library-summary');
 assert.deepEqual(footer.children[0].children.map(cell=>cell.children[0].textContent),['Images','Total size','Selected','Status']);
 assert.equal(footer.children[1].className,'backup-command-actions');
 assert.equal(footer.children[1].children[0].textContent,'Restore selected');
 assert.ok(!history.all().includes(retentionInput(page)));
 assert.ok(!page.content.all().some(node=>node.tag==='button'&&node.textContent==='Save'));
});
test('Container reuses Version framing and typography with responsive information grids',()=>{
 assert.ok(css.includes('.version-status-grid{grid-template-columns:repeat(4,minmax(0,1fr));gap:0;padding:.15rem var(--jv-space-sm);border:1px solid var(--jv-border);border-radius:var(--jv-radius);background:var(--jv-surface-sunken)}'));
 assert.ok(css.includes('.version-status-grid span{color:var(--jv-muted);font-size:.75rem}'));
 assert.ok(css.includes('.version-status-grid strong{font-size:.89rem;line-height:1.3;overflow-wrap:anywhere}'));
 const summary=cssRule('.version-container-panel .version-container-summary');
 assert.match(summary,/grid-template-columns:repeat\(3,minmax\(0,1fr\)\)/);
 assert.doesNotMatch(summary,/background:transparent|border:0|border-radius:0/);
 const framing=/border:1px solid var\(--jv-border\);border-radius:var\(--jv-radius\);background:var\(--jv-surface-sunken\)/;
 for(const selector of ['.version-container-panel .version-container-summary>div','.version-container-configuration,.version-container-history','.version-container-panel .version-container-controls>label','.version-container-footer .backup-library-summary>div']) assert.match(cssRule(selector),framing);
 for(const selector of ['.version-container-panel .version-container-controls','.version-container-footer .backup-library-summary']) {
  assert.match(cssRule(selector),/display:grid;grid-template-columns:repeat\(4,minmax\(0,1fr\)\)/);
  assert.doesNotMatch(cssRule(selector),/display:flex/);
 }
 assert.match(cssRule('.version-container-panel .version-container-controls>label'),/white-space:normal/);
 assert.match(cssRule('.version-container-controls>label>span'),/font-size:\.75rem/);
 assert.match(cssRule('.version-container-footer .backup-library-summary span'),/color:var\(--jv-muted\);font-size:\.75rem;text-transform:none;letter-spacing:normal/);
 assert.match(cssRule('.version-container-footer .backup-library-summary strong'),/font-size:\.89rem;line-height:1\.3;overflow-wrap:anywhere/);
 assert.match(cssRule('.version-container-channel :is(select,input)'),/width:100%;max-width:100%;min-width:0/);
 assert.match(cssRule('.version-container-action-lane'),/justify-content:flex-end/);
 assert.match(cssRule('.version-container-panel .version-container-controls'),/repeat\(4,minmax\(0,1fr\)\) auto/);
 assert.match(cssRule('.version-container-action-lane button'),/min-height:32px/);
 assert.match(cssRule('.version-container-footer .backup-command-actions'),/justify-content:flex-end/);
 assert.match(cssRule('.version-container-panel .version-container-footer'),/display:grid;grid-template-columns:minmax\(0,1fr\) auto;align-items:center/);
 assert.match(cssRule('.version-container-footer .backup-command-actions'),/padding:0;border:0/);
 assert.match(cssRule('.version-container-footer .backup-command-actions button'),/min-height:32px;width:auto;padding:\.38rem \.65rem;font-size:\.8rem/);

 assert.match(cssRule('.version-container-configuration-header'),/display:flex;align-items:baseline;flex-wrap:wrap/);
 assert.match(cssRule('.version-container-panel .version-container-configuration-header>h2'),/margin:0;font-size:1rem/);
 assert.match(cssRule('.version-container-configuration-header>.muted.compact'),/color:var\(--jv-muted\);font-size:\.75rem;line-height:1\.35;margin:0/);
 assert.match(cssRule('.version-container-panel'),/container-type:inline-size/);
 for(const kind of ['media','container']) for(const [width,columns] of [[700,'repeat(2,minmax(0,1fr))'],[420,'minmax(0,1fr)']]) {
  const start=css.indexOf('@'+kind+'(max-width:'+width+'px){.version-container-panel');
  assert.ok(start>=0);
  const rules=css.slice(start,css.indexOf('\n',start));
  assert.ok(rules.includes('.version-container-panel .version-container-controls,.version-container-footer .backup-library-summary{grid-template-columns:'+columns+'}'));
  if(width===700) {
   assert.ok(rules.includes('.version-container-history .backup-file-grid{grid-template-columns:1fr}'));
   assert.ok(rules.includes('.version-container-panel .version-container-footer{grid-template-columns:minmax(0,1fr)}'));
  }
 }
 const empty=cssRule('.version-container-history .backup-library-empty');
 assert.match(empty,/grid-column:1 \/ -1/);assert.match(empty,/min-height:62px/);
 assert.match(empty,/border:1px dashed var\(--jv-border-strong\)/);
});
test('Container helper keeps its stopped-server visibility and remains inside configuration',async()=>{
 for(const [running,status,hidden] of [[true,'update_available',true],[false,'update_available',false],[false,'unavailable',true]]) {
  const page=containerWorkspace({running,status});await page.mount();
  const configuration=page.content.all().find(node=>node.className==='version-container-configuration');
  const helper=configuration.children[0].children.find(node=>node.className==='muted compact');
  assert.equal(helper.hidden,hidden);
  assert.equal(helper.textContent,'The new image will be used on the next server start.');
 }
});
test('Container diagnostics stay hidden while idle and visible for every operation state',async()=>{
 for(const status of ['up_to_date','update_available','image_missing','restart_needed','unavailable']) {
  const page=containerWorkspace({status});await page.mount();assert.equal(page.terminal().hidden,true);
 }
 for(const state of ['running','succeeded','resolved','failed','needs_attention']) {
  const page=containerWorkspace({pending:{operation_id:'container-1',state}});await page.mount();
  assert.equal(page.terminal().hidden,false);assert.match(page.terminal().textContent,/Copying blob/);
 }
 for(const restoring of [false,true]) {
  const page=containerWorkspace({status:'update_available',previousImages:[retainedImage('sha256:'+'a'.repeat(64))]});await page.mount();
  if(restoring) {const select=page.content.all().find(node=>node.name==='previous-container-image');select.checked=true;select.listeners.change();}
  const button=restoring?page.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected'):page.update();
  await button.listeners.click();assert.equal(page.terminal().hidden,false);
 }
});
test('Container retention is limited to one or two and missing defaults to one',async()=>{
 const page=containerWorkspace({statusReply:()=>({state:'up_to_date'})});await page.mount();
 const number=retentionInput(page);
 assert.equal(number.value,'1');assert.equal(number.min,'1');assert.equal(number.max,'2');assert.equal(number.step,'1');
 assert.ok(!number.parent.all().some(node=>node.tag==='select'));
 for(const valid of ['1','2']){
  const validPage=containerWorkspace({retentionCount:valid==='1'?2:1});await validPage.mount();
  changeRetention(validPage,valid);assert.equal(validPage.update().disabled,false);
  await validPage.update().listeners.click();
  const sent=validPage.calls.find(call=>call.url==='/api/version/container/retention');
  assert.equal(sent.body.get('keep_previous_images'),valid);assert.equal(sent.body.get('csrf'),'csrf');
 }
 for(const invalid of ['','0','3','12345','-1','1.5','one','Infinity','NaN']){
  const invalidPage=containerWorkspace({status:'update_available'});await invalidPage.mount();
  changeRetention(invalidPage,invalid);
  assert.equal(invalidPage.update().disabled,true);
  await invalidPage.update().listeners.click();
  assert.ok(!invalidPage.calls.some(call=>call.body));
  assert.equal(invalidPage.context.state.textContent,'Keep previous images must be 1 or 2.');
 }
});
test('Container retention dirty state enables the single apply action and resets when reverted',async()=>{
 const page=containerWorkspace();await page.mount();
 assert.equal(page.update().disabled,true);
 changeRetention(page,'2');assert.equal(page.update().disabled,false);
 changeRetention(page,'1');assert.equal(page.update().disabled,true);
 await page.update().listeners.click();assert.ok(!page.calls.some(call=>call.body));
});
test('Container retention-only apply saves and refreshes without update or restart',async()=>{
 for(const status of ['up_to_date','restart_needed','unavailable']){
  const page=containerWorkspace({status});await page.mount();
  changeRetention(page,'2');await page.update().listeners.click();
  assert.deepEqual(page.calls.filter(call=>call.body).map(call=>call.url),['/api/version/container/retention']);
  assert.ok(!page.calls.some(call=>call.url==='/api/minecraft/workspace/snapshot'));
  assert.equal(page.renders.length,1);
 }
});
test('Container update-only preserves fingerprint and restart and backup choices',async()=>{
 const page=containerWorkspace({status:'update_available'});await page.mount();
 const [restart,backup]=page.toggles();backup.checked=true;backup.listeners.change();
 assert.equal(restart.checked,true);
 await page.update().listeners.click();
 const posts=page.calls.filter(call=>call.body);assert.equal(posts.length,1);
 assert.equal(posts[0].url,'/api/version/container/update');
 assert.equal(posts[0].body.get('plan_fingerprint'),'reviewed');
 assert.equal(posts[0].body.get('restart_now'),'yes');assert.equal(posts[0].body.get('backup_before_restart'),'yes');
});
test('Container combined apply persists retention before the existing update',async()=>{
 const page=containerWorkspace({status:'update_available'});await page.mount();
 changeRetention(page,'2');await page.update().listeners.click();
 assert.deepEqual(page.calls.filter(call=>call.body).map(call=>call.url),['/api/version/container/retention','/api/version/container/update']);
 const body=page.calls.find(call=>call.url==='/api/version/container/update').body;
 assert.equal(body.get('plan_fingerprint'),'reviewed');assert.equal(body.get('restart_now'),'no');
});
test('Container failed retention save stops combined apply and shows the bounded error',async()=>{
 const page=containerWorkspace({status:'update_available',retentionReply:()=>{throw new Error('Retention save failed.');}});await page.mount();
 changeRetention(page,'2');await page.update().listeners.click();
 assert.deepEqual(page.calls.filter(call=>call.body).map(call=>call.url),['/api/version/container/retention']);
 assert.equal(page.context.state.textContent,'Retention save failed.');assert.equal(page.update().disabled,false);
 assert.equal(page.renders.length,0);
});
test('Container selection change during retention save prevents the following update',async()=>{
 let finish;
 const page=containerWorkspace({status:'update_available',retentionReply:()=>new Promise(resolve=>{finish=resolve;})});await page.mount();
 changeRetention(page,'2');const saving=page.update().listeners.click();
 assert.equal(page.update().disabled,true);
 page.context.justVoxelSelectionGeneration.version++;finish({ok:true});await saving;
 assert.ok(!page.calls.some(call=>call.url==='/api/version/container/update'));assert.equal(page.renders.length,0);
});
test('Container lists real previous images and exact selection enables restore',async()=>{
 const digest='sha256:'+'a'.repeat(64);
 for(const running of [true,false]){
  const page=containerWorkspace({running,previousImages:[retainedImage(digest)]});await page.mount();
  const restore=page.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected');
  assert.equal(restore.disabled,true);
  const selectors=page.content.all().filter(node=>node.className==='backup-file-checkbox');assert.equal(selectors.length,1);
  assert.ok(page.content.textContent.includes('sha256:aaaaaaaaaaaa…'));
  assert.ok(!page.content.textContent.includes(digest));
  selectors[0].checked=true;selectors[0].listeners.change();assert.equal(restore.disabled,false);
  await restore.listeners.click();
  const sent=page.calls.find(call=>call.url==='/api/version/container/update');
  assert.equal(sent.body.get('restore_digest'),digest);assert.equal(sent.body.get('plan_fingerprint'),'local-reviewed');
  assert.equal(sent.body.get('restart_now'),running?'yes':'no');
  assert.equal(page.calls.some(call=>call.url==='/api/minecraft/workspace/snapshot'),running);
 }
 const empty=containerWorkspace();await empty.mount();
 assert.equal(empty.content.all().filter(node=>node.className==='backup-file-checkbox').length,0);
 assert.equal(containerMetrics(empty)['Images'],'0');
 assert.equal(empty.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected').disabled,true);
});
test('Container keep-current action replaces Restore selected in the history footer',async()=>{
 const page=containerWorkspace({status:'update_available',pending:{operation_id:'failed-update',state:'needs_attention'}});await page.mount();
 const keep=page.content.all().find(node=>node.tag==='button'&&node.textContent==='Keep current version');
 assert.ok(keep);assert.equal(keep.parent.className,'backup-command-actions');
 assert.equal(containerMetrics(page)['Images'],'0');
 assert.equal(containerMetrics(page)['Status'],'needs_attention');
 assert.equal(keep.parent.children.at(-1),keep);
 assert.ok(!page.content.all().some(node=>node.tag==='button'&&node.textContent==='Restore selected'));
 assert.deepEqual(page.update().parent.children,[page.update()]);
 assert.ok(!page.content.textContent.includes('Verify and keep current server'));
 await keep.listeners.click();
 assert.ok(page.calls.some(call=>call.url==='/api/version/container/acknowledge'));
 await page.mount();
 assert.ok(page.content.all().some(node=>node.tag==='button'&&node.textContent==='Restore selected'));
 assert.ok(!page.content.all().some(node=>node.tag==='button'&&node.textContent==='Keep current version'));
});
test('Container output grows inside a responsive workspace',()=>{
 assert.match(cssRule('.version-container-workspace'),/display:flex;flex:1;flex-direction:column;min-height:0/);
 assert.match(cssRule('.version-container-workspace>.log-box'),/flex:1;min-height:140px;height:auto;max-height:none;overflow:auto/);
 assert.match(cssRule('.version-workspace-body:has(.version-container-workspace) [data-version-content]'),/flex:1;min-height:0/);
 assert.doesNotMatch(cssRule('.version-container-workspace>.log-box'),/resize:/);
});
test('Version Container rules precede the Minecraft Network-only CSS region',()=>{
 const marker='/* Compact Minecraft Network presentation; shared Players rules stay unchanged. */';
 const networkStart=css.indexOf(marker);
 assert.ok(networkStart>=0);
 for(const selector of [
  '.version-workspace-body:has(.version-container-workspace)',
  '.version-workspace-body:has(.version-container-workspace) [data-version-content]',
  '.version-container-workspace',
  '.version-container-workspace>.log-box',
  '.version-container-workspace>.panel,.version-container-workspace>[data-version-operation]',
  '.version-container-action-lane',
  '.version-container-retention',
  '.version-container-retention input',
  '.version-container-history .backup-file-grid',
  '.version-container-history .backup-file-copy',
  '.version-container-footer .backup-library-summary',
  '.version-container-workspace .version-container-history .backup-file-card',
 ]) {
  const start=css.indexOf(selector+'{');
  assert.ok(start>=0&&start<networkStart,selector);
 }
 assert.doesNotMatch(css.slice(networkStart),/\.version-/);
});
test('Old container restore selection and retention callbacks cannot submit for a new server',async()=>{
 const page=containerWorkspace({previousImages:[retainedImage('sha256:'+'a'.repeat(64))]});await page.mount();
 const select=page.content.all().find(node=>node.className==='backup-file-checkbox');
 select.checked=true;select.listeners.change();
 const restore=page.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected');
 changeRetention(page,'2');
 const apply=page.update();
 page.context.justVoxelSelectionGeneration.version++;
 await restore.listeners.click();await apply.listeners.click();select.listeners.change();
 assert.ok(!page.calls.some(call=>call.url==='/api/version/container/update'||call.url==='/api/version/container/retention'));
});

test('Container rebuild preserves submitted switches only for the same unresolved operation and selection',async()=>{
 for (const submittedBackup of [false,true]) {
  let operation;
  const page=containerWorkspace({status:'update_available', operationReply:()=>operation});
  await page.mount();
  page.toggles()[0].checked=true;
  page.toggles()[1].checked=submittedBackup;
  await page.update().listeners.click();
  const post=page.calls.find(call=>call.url==='/api/version/container/update');
  assert.equal(post.body.get('restart_now'),'yes');
  assert.equal(post.body.get('backup_before_restart'),submittedBackup?'yes':'no');
  for(const state of ['running','needs_attention','failed']) {
   operation={operation_id:'container-1',state};
   await page.mount();
   assert.deepEqual(page.toggles().map(node=>node.checked),[true,submittedBackup]);
   assert.ok(page.toggles().every(node=>node.disabled));
  }
  operation={operation_id:'other-operation',state:'running'};
  await page.mount();
  assert.deepEqual(page.toggles().map(node=>node.checked),[false,false]);
 }
});
test('Container submitted switches clear on success, resolution, fresh state and server selection',async()=>{
 for(const finished of ['succeeded','resolved','fresh','selection']) {
  let operation;
  let running=true;
  const page=containerWorkspace({status:'update_available', operationReply:()=>operation,
   statusReply:()=>({state:'update_available',running,plan_fingerprint:'reviewed',previous_images:[]})});
  await page.mount();page.toggles()[0].checked=true;
  await page.update().listeners.click();
  operation={operation_id:'container-1',state:'running'};
  running=false;
  await page.mount();
  assert.deepEqual(page.toggles().map(node=>node.checked),[true,false]);
  if(finished==='selection') page.context.justVoxelSelectionGeneration.version++;
  else if(finished==='fresh') operation=undefined;
  else operation.state=finished;
  await page.mount();
  assert.deepEqual(page.toggles().map(node=>node.checked),[false,false]);
  operation={operation_id:'container-1',state:'needs_attention'};
  await page.mount();
  assert.deepEqual(page.toggles().map(node=>node.checked),[false,false]);
 }
});

test('Container operation results use one semantic line and warning styling', () => {
 const context = operationPresentation(new Map([['container-1','container']]));
 for(const [state,status,text,variant] of [
  ['succeeded','Container update succeeded.','Container update succeeded.','success'],
  ['succeeded','Container updated successfully — previous-image history needs attention.','Container updated successfully — previous-image history needs attention.','warning'],
  ['resolved','Already-running committed runtime independently verified.','Container update stopped — current runtime kept.','success'],
  ['needs_attention','Update stopped.','Container update needs attention — check the details below.','error'],
  ['failed','Update stopped.','Container update needs attention — check the details below.','error'],
 ]) {
  const frame=context.operationFrame({operation_id:'container-1',state,status});
  const notice=assertOperationNotice(frame,variant);
  assert.equal(frame.children.length,1);
  assert.equal(notice.tag,'p');assert.equal(notice.textContent,text);
  if(state==='succeeded') assert.doesNotMatch(notice.textContent,/Current version kept|update stopped|rolled back/i);
 }
});
test('Version and Switch keep active and failure variants and report their distinct recovery outcomes', () => {
 for (const kind of ['version', 'switch']) {
  const context = operationPresentation(new Map([['update-1', kind]]));
  for (const [state, variant] of [
   ['running', 'busy'], ['succeeded', 'success'], ['running', 'busy'],
   ['needs_attention', 'error'], ['running', 'busy'], ['failed', 'error'], ['resolved', kind === 'version' ? 'warning' : 'success'],
  ]) {
   const status = 'Recorded operation status.';
   const frame = context.operationFrame({operation_id:'update-1', state, status});
   assert.equal(assertOperationNotice(frame, variant).textContent, variant === 'warning' ? 'The previous Minecraft runtime was verified and kept.' : status);
  }
 }
});
test('Container polling shows needs attention and a reviewed retry shows busy again', async () => {
 let op = {operation_id:'previous-op',state:'running'};
 const page = containerWorkspace({status:'update_available', operationReply:()=>op});
 const frame = () => page.content.querySelector('[data-version-operation]');
 await page.mount();
 await new Promise(resolve=>setImmediate(resolve));
 assertOperationNotice(frame(), 'busy');
 op.state='needs_attention';
 await page.timers.shift()();
 assertOperationNotice(frame(), 'error');
 await page.mount();
 const keep = page.content.all().find(node=>node.tag==='button'&&node.textContent==='Keep current version');
 assert.ok(keep);
 await keep.listeners.click();
 op=undefined;
 await page.mount();
 op={operation_id:'container-1',state:'running'};
 await page.update().listeners.click();
 assertOperationNotice(frame(), 'busy');
 await new Promise(resolve=>setImmediate(resolve));
 op.state='succeeded';
 op.status='Container updated successfully — previous-image history needs attention.';
 await page.timers.shift()();
 assertOperationNotice(frame(), 'warning');
});
test('Container retained cards reuse backup selection and icon patterns and restore the chosen image',async()=>{
 const first=retainedImage('sha256:'+'a'.repeat(64));
 const second=retainedImage('sha256:'+'b'.repeat(64));
 const page=containerWorkspace({previousImages:[first,second]});await page.mount();
 const cards=page.content.all().filter(node=>node.className==='backup-file-card backup-file-selectable');
 assert.equal(cards.length,2);
 const selectors=cards.map(card=>card.children[0]);
 assert.ok(selectors.every(input=>input.type==='checkbox'&&input.role==='switch'));
 assert.ok(!page.content.all().some(node=>node.type==='radio'));
 assert.equal(selectors[0].name,selectors[1].name);
 assert.equal(selectors[0].name,'previous-container-image');
 for(const [i,card] of cards.entries()) {
  const image=[first,second][i];
  assert.equal(card.children.length,3);
  assert.equal(card.children[1].className,'backup-file-icon');
  assert.equal(card.children[1]['aria-hidden'],'true');
  const icon=card.children[1].children[0];
  assert.equal(icon.tag,'svg');assert.equal(icon.width,'18');assert.equal(icon.height,'18');
  assert.equal(icon.fill,'none');assert.equal(icon.stroke,'currentColor');
  const backups=readFileSync(path.join(__dirname,'../webui/internal/server/templates/backups_workspace.html'),'utf8');
  for(const shape of icon.children) assert.ok(backups.includes('d="'+shape.d+'"'),'reuse the Backups file icon');
  assert.equal(card.children[2].className,'backup-file-copy');
  assert.equal(card.children[2].children[0].textContent,image.image);
  assert.equal(card.children[2].children[1].title,image.digest);
  assert.ok(card.textContent.includes(new Date(image.retained_at).toLocaleString()));
  assert.match(card.textContent,/1 MB/);
 }
 const restore=page.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected');
 selectors[0].checked=true;selectors[0].listeners.change();
 assert.equal(restore.disabled,false);
 assert.equal(containerMetrics(page)['Selected'],'1');
 // The Container change handler must deselect the first switch itself.
 selectors[1].checked=true;selectors[1].listeners.change();
 assert.equal(selectors[0].checked,false);
 assert.equal(containerMetrics(page)['Selected'],'1');
 selectors[1].checked=false;selectors[1].listeners.change();
 assert.equal(containerMetrics(page)['Selected'],'0');assert.equal(restore.disabled,true);
 selectors[1].checked=true;selectors[1].listeners.change();
 assert.equal(selectors.filter(input=>input.checked).length,1);
 await restore.listeners.click();
 assert.equal(page.calls.find(call=>call.url==='/api/version/container/update').body.get('restore_digest'),second.digest);
 assert.match(cssRule('.version-container-workspace .version-container-history .backup-file-card'),/grid-template-columns:42px 30px minmax\(0,1fr\)/);
});

test('Container retained grid keeps empty columns and uses compact Backups sizing without opening Backups',()=>{
 const grid=cssRule('.version-container-history .backup-file-grid');
 assert.match(grid,/display:grid;grid-template-columns:repeat\(auto-fill,minmax\(min\(100%,310px\),1fr\)\)/);
 assert.doesNotMatch(grid,/auto-fit/);
 const backupsCSS=readFileSync(path.join(__dirname,'../webui/internal/server/static/new-backups.css'),'utf8');
 assert.ok(backupsCSS.includes('grid-template-columns:repeat(auto-fill,minmax(min(100%,310px),1fr))'));
 assert.match(cssRule('.version-container-history .backup-file-icon'),/width:30px;height:30px/);
 assert.match(cssRule('.version-container-history .backup-file-icon svg'),/width:18px;height:18px;fill:none;stroke:currentColor/);
 assert.match(cssRule('.version-container-history .backup-file-copy strong'),/font-size:\.82rem/);
 assert.match(cssRule('.version-container-history .backup-file-copy span'),/font-size:\.74rem/);
 const card=cssRule('.version-container-workspace .version-container-history .backup-file-card');
 assert.match(card,/min-height:56px;margin:0;padding:\.4rem \.5rem;gap:\.45rem/);
 assert.match(card,/border:1px solid var\(--jv-border\);border-radius:10px;background:var\(--jv-surface\)/);
 // Keep hover and selection specific enough to override the scoped card background.
 const hover=cssRule('.version-container-workspace .version-container-history .backup-file-selectable:hover');
 const selected=cssRule('.version-container-workspace .version-container-history .backup-file-selectable:has(.backup-file-checkbox:checked)');
 assert.match(hover,/border-color:var\(--jv-accent\);background:/);
 assert.match(selected,/border-color:var\(--jv-accent\);background:/);
 assert.match(selected,/box-shadow:inset 0 0 0 1px var\(--jv-accent\)/);
 assert.doesNotMatch(source,/M12 3 3 7\.5/);
});
test('Container footer sums retained sizes and reflects existing operation state including polling',async()=>{
 const first=retainedImage('sha256:'+'a'.repeat(64));
 const second={...retainedImage('sha256:'+'b'.repeat(64)),size:2*1048576};
 const idle=containerWorkspace({previousImages:[first,second]});await idle.mount();
 assert.deepEqual(containerMetrics(idle),{'Images':'2','Total size':'3 MB','Selected':'0','Status':'Up to date'});
 for(const state of ['succeeded','resolved','needs_attention','failed']) {
  const page=containerWorkspace({pending:{operation_id:'container-1',state}});await page.mount();
  assert.equal(containerMetrics(page)['Status'],state);
 }
 const operation={operation_id:'container-1',state:'running'};
 const active=containerWorkspace({pending:operation});await active.mount();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(containerMetrics(active)['Status'],'running');
 operation.state='succeeded';await active.timers.shift()();
 assert.equal(containerMetrics(active)['Status'],'succeeded');
});
test('Container operation notice spacing is compact and scoped',()=>{
 assert.match(cssRule('.version-workspace-body .version-container-workspace .version-operation-status'),/padding:\.45rem \.65rem;margin:0/);
 assert.match(cssRule('.version-container-workspace .version-operation-status>p'),/margin:0;line-height:1\.35/);
});

const channelSelect = page => page.content.all().find(node=>node.name==='channel');
const customTagInput = page => page.content.all().find(node=>node.name==='custom_tag');
const chooseChannel = (page,value) => { const input=channelSelect(page);input.value=value;input.listeners.change(); };
const channelReview = page => page.content.all().find(node=>'versionReview' in node.dataset);
const reviewAction = (page,label) => channelReview(page)?.all().find(node=>node.tag==='button'&&node.textContent===label);
const channelMutations = page => page.calls.filter(call=>['/api/version/container/retention','/api/version/workspace/update','/api/version/container/update'].includes(call.url));

test('Paper, Purpur and Vanilla share Advanced Setup channel choices in the first equal cell',async()=>{
 for(const serverType of ['paper','purpur','vanilla']) {
  const page=containerWorkspace({serverType});await page.mount();
  const select=channelSelect(page);
  assert.equal(select.parent.children[0].textContent,'Server update channel');
  assert.deepEqual(select.children.map(option=>[option.textContent,option.value]),[['Stable (recommended)','stable'],['Latest','latest'],['Custom','custom']]);
  assert.equal(select.value,'stable');assert.equal(customTagInput(page).hidden,true);
  assert.equal(select.parent,retentionInput(page).parent.parent.children[0]);
  assert.deepEqual(page.update().parent.children,[page.update()]);
  assert.ok(!page.content.all().some(node=>node.tag==='button'&&/Review change|Save channel|Apply channel/.test(node.textContent)));
 }
});

test('Configured latest and custom channels initialize truthfully with Custom input in the same cell',async()=>{
 for(const imageTag of ['latest','some-supported-tag']) {
  const page=containerWorkspace({imageTag});await page.mount();
  const select=channelSelect(page),custom=customTagInput(page);
  assert.equal(select.value,imageTag==='latest'?'latest':'custom');
  assert.equal(custom.hidden,imageTag==='latest');assert.equal(custom.parent,select.parent);
  if(imageTag!=='latest') assert.equal(custom.value,imageTag);
  assert.equal(page.update().disabled,true);
 }
});

test('Channel dirty state enables Update, disables manual toggles, and reverting restores normal controls',async()=>{
 const page=containerWorkspace({status:'restart_needed'});await page.mount();
 assert.equal(page.update().disabled,true);assert.ok(page.toggles().every(input=>!input.disabled));
 chooseChannel(page,'latest');
 assert.equal(page.update().disabled,false);assert.ok(page.toggles().every(input=>input.disabled));
 assert.equal(retentionInput(page).disabled,false);
 chooseChannel(page,'stable');
 assert.equal(page.update().disabled,true);assert.ok(page.toggles().every(input=>!input.disabled));
 chooseChannel(page,'custom');assert.equal(customTagInput(page).hidden,false);
 assert.equal(page.update().disabled,true);
 const custom=customTagInput(page);custom.value='   ';custom.listeners.input();
 await page.update().listeners.click();assert.equal(channelMutations(page).length,0);assert.equal(channelReview(page),undefined);
 custom.value='release_1.2-3';custom.listeners.input();assert.equal(page.update().disabled,false);
 custom.value='stable';custom.listeners.input();assert.equal(page.update().disabled,true);
 assert.ok(page.toggles().every(input=>!input.disabled));
});

test('Channel Update reviews the exact tag and applies only the existing fingerprint-bound operation',async()=>{
 for(const [configured,target] of [['stable','latest'],['latest','stable'],['stable','release_1.2-3']]) {
  const page=containerWorkspace({imageTag:configured});await page.mount();
  chooseChannel(page,['stable','latest'].includes(target)?target:'custom');
  if(target==='release_1.2-3') { const custom=customTagInput(page);custom.value=target;custom.listeners.input(); }
  await page.update().listeners.click();
  assert.ok(channelReview(page));assert.equal(channelMutations(page).length,0);
  const plan=page.calls.find(call=>call.url==='/api/minecraft/workspace/settings/plan');
  assert.equal(plan.body.get('image_tag'),target);
  const status=page.calls.find(call=>call.url?.startsWith('/api/version/workspace/status?')&&new URLSearchParams(call.url.split('?')[1]).get('image_tag')===target);
  assert.ok(status);
  await reviewAction(page,'Apply changes').listeners.click();
  const posts=channelMutations(page);assert.equal(posts.length,1);
  assert.equal(posts[0].url,'/api/version/workspace/update');
  assert.equal(posts[0].body.get('image_tag'),target);assert.equal(posts[0].body.get('plan_fingerprint'),'channel-reviewed');
  assert.equal(posts[0].body.has('restart_now'),false);assert.equal(posts[0].body.has('backup_before_restart'),false);
  assert.ok(page.calls.some(call=>call.watch==='channel-1'));
  assert.equal(page.context.currentTab,'minecraft');
 }
});

test('Unverified or mismatched channel candidates cannot apply',async()=>{
 for(const override of [{plan_fingerprint:''},{plan_fingerprint:'different-plan'},{image_tag:'other-tag'},{server_supported:false},{installed:''},{stack_state:'unavailable'},{crossplay_enabled:true,crossplay_compatible:false}]) {
  const page=containerWorkspace({channelStatusReply:status=>({...status,...override})});await page.mount();
  chooseChannel(page,'latest');await page.update().listeners.click();
  assert.ok(channelReview(page));assert.equal(reviewAction(page,'Apply changes'),undefined);
  assert.equal(channelMutations(page).length,0);
  reviewAction(page,'Cancel review').listeners.click();assert.equal(channelReview(page),undefined);assert.equal(page.update().disabled,false);
 }
});

test('Channel plus retention reviews first and cancel never mutates retention',async()=>{
 const page=containerWorkspace();await page.mount();chooseChannel(page,'latest');changeRetention(page,'2');
 await page.update().listeners.click();assert.equal(channelMutations(page).length,0);
 reviewAction(page,'Cancel review').listeners.click();assert.equal(channelMutations(page).length,0);
 assert.equal(retentionInput(page).value,'2');assert.equal(retentionInput(page).disabled,false);
 await page.update().listeners.click();await reviewAction(page,'Apply changes').listeners.click();
 assert.deepEqual(channelMutations(page).map(call=>call.url),['/api/version/container/retention','/api/version/workspace/update']);
 assert.equal(channelMutations(page)[0].body.get('keep_previous_images'),'2');
 assert.equal(channelMutations(page)[1].body.get('image_tag'),'latest');
});

test('Retention failure during channel Apply prevents the reviewed update',async()=>{
 const page=containerWorkspace({retentionReply:()=>{throw new Error('Retention save failed.');}});await page.mount();
 chooseChannel(page,'latest');changeRetention(page,'2');await page.update().listeners.click();
 await reviewAction(page,'Apply changes').listeners.click();
 assert.deepEqual(channelMutations(page).map(call=>call.url),['/api/version/container/retention']);
 assert.equal(page.context.state.textContent,'Retention save failed.');
 assert.equal(reviewAction(page,'Cancel review').disabled,false);
});

test('Stale channel controls, reviews, and delayed retention saves cannot update another selection',async()=>{
 const stale=containerWorkspace();await stale.mount();chooseChannel(stale,'latest');
 stale.context.justVoxelSelectionGeneration.version++;await stale.update().listeners.click();
 assert.ok(!stale.calls.some(call=>call.body));
 const reviewed=containerWorkspace();await reviewed.mount();chooseChannel(reviewed,'latest');changeRetention(reviewed,'2');
 await reviewed.update().listeners.click();reviewed.context.justVoxelSelectionGeneration.version++;
 await reviewAction(reviewed,'Apply changes').listeners.click();assert.equal(channelMutations(reviewed).length,0);
 let finish;
 const saving=containerWorkspace({retentionReply:()=>new Promise(resolve=>{finish=resolve;})});await saving.mount();
 chooseChannel(saving,'latest');changeRetention(saving,'2');await saving.update().listeners.click();
 const applying=reviewAction(saving,'Apply changes').listeners.click();
 saving.context.justVoxelSelectionGeneration.version++;finish({ok:true});await applying;
 assert.deepEqual(channelMutations(saving).map(call=>call.url),['/api/version/container/retention']);
});

test('Delayed channel preview cannot attach a review to a new selection',async()=>{
 let finish;
 const page=containerWorkspace({channelPlanReply:plan=>new Promise(resolve=>{finish=()=>resolve(plan);})});await page.mount();
 chooseChannel(page,'latest');const checking=page.update().listeners.click();
 page.context.justVoxelSelectionGeneration.version++;finish();await checking;
 assert.equal(channelReview(page),undefined);assert.equal(channelMutations(page).length,0);
});

test('Exact and fixed runtimes display the actual status tag without channel controls',async()=>{
 for(const serverType of ['spigot','pufferfish','leaf','forge','neoforge','fabric','quilt','bedrock','unknown']) {
  const imageTag=serverType==='spigot'?'java25-jdk':serverType==='bedrock'?'fixed-bedrock':'resolved-runtime-tag';
  const page=containerWorkspace({serverType,imageTag});await page.mount();
  const cell=retentionInput(page).parent.parent.children[0];
  assert.equal(cell.children[0].textContent,'Runtime image');assert.equal(cell.children[1].textContent,imageTag);
  assert.equal(cell.children[2].textContent,`Managed for ${serverType==='spigot'?'Spigot':serverType}`);
  assert.equal(channelSelect(page),undefined);assert.equal(customTagInput(page),undefined);
  assert.ok(!cell.all().some(node=>node.tag==='select'||node.tag==='option'));
 }
});

test('Container respects reviewed channel maintenance without displaying its operation or recovery',async()=>{
 for(const state of ['running','needs_attention','failed']) {
  const page=containerWorkspace({reviewedPending:{operation_id:'channel-pending',state}});await page.mount();
  assert.equal(page.update().disabled,true);assert.equal(retentionInput(page).disabled,true);
  assert.equal(page.content.querySelector('[data-version-operation]'),null);
  assert.equal(page.terminal().hidden,true);
  if(state==='running') assert.ok(page.calls.some(call=>call.watch==='channel-pending'));
  assert.ok(!page.content.all().some(node=>node.tag==='button'&&node.textContent==='Keep current version'));
  assert.equal(channelMutations(page).length,0);
 }
});

test('Channel review keeps existing online-player consent and prevents repeated Apply after a lost response',async()=>{
 const page=containerWorkspace({online:2,channelApplyReply:()=>{throw new Error('Response lost');}});await page.mount();
 chooseChannel(page,'latest');changeRetention(page,'2');await page.update().listeners.click();
 const apply=reviewAction(page,'Apply changes');
 const consent=channelReview(page).all().find(node=>node.tag==='input'&&node.type==='checkbox');
 assert.ok(consent);assert.equal(apply.disabled,true);
 await apply.listeners.click();assert.equal(channelMutations(page).length,0);
 consent.checked=true;consent.listeners.change();await apply.listeners.click();
 assert.deepEqual(channelMutations(page).map(call=>call.url),['/api/version/container/retention','/api/version/workspace/update']);
 assert.equal(channelMutations(page)[1].body.get('confirm_players'),'yes');
 await apply.listeners.click();assert.equal(channelMutations(page).length,2);
 assert.equal(page.renders.length,1);
});

class UpdateWorkspaceElement extends ContainerElement {
 set innerHTML(value) {
  Object.getOwnPropertyDescriptor(Element.prototype, 'innerHTML').set.call(this, value);
  const review = new Element('button');
  review.type = 'submit';
  this.append(review);
 }
 querySelectorAll(selector) {
  assert.equal(selector, 'form input, form select, form button');
  return this.all().filter(node=>node.tag==='form').flatMap(form=>form.all().slice(1).filter(node=>['input','select','button'].includes(node.tag)));
 }
}

const workspaceIdle = () => new Promise(resolve=>setImmediate(resolve));
const deferred = () => {
 let resolve;
 let reject;
 const promise=new Promise((done,fail)=>{resolve=done;reject=fail;});
 return {promise,resolve,reject};
};
const operationEndpoints = {
 container:'/api/version/container/operation',
 minecraft:'/api/version/workspace/update-operation',
};
const updateEndpoints = {
 container:'/api/version/container/update',
 minecraft:'/api/version/workspace/update',
};
const recoveryEndpoints = {...updateEndpoints, container:'/api/version/container/acknowledge'};

function updateWorkspace(initial = {}) {
 const content=new UpdateWorkspaceElement('div');
 const state=new UpdateWorkspaceElement('p');
 const tabs=['container','minecraft'].map(tab=>Object.assign(new Element('button'),{dataset:{versionTab:tab}}));
 tabs[0].setAttribute('aria-selected','true');
 tabs[1].setAttribute('aria-selected','false');
 const refresh=new Element('button');
 const close=new Element('button');
 const launcher=new Element('button');
 const slot=new Element('div');
 const calls=[], polls=[], listeners={};
 const operations={...initial};
 const hooks={};
 let server='jv-family1';
 const dialog={open:true,querySelectorAll:()=>tabs,querySelector:selector=>({
  '[data-version-content]':content,'[data-version-state]':state,'[data-version-refresh]':refresh,
  '[data-version-close]':close,'[data-server-selector-slot]':slot,
 })[selector]};
 const context=vm.createContext({
  URLSearchParams,
  document:{
   querySelector:selector=>({'[data-version-open]':launcher,'[data-version-workspace-dialog]':dialog})[selector],
   createElement:tag=>new UpdateWorkspaceElement(tag),
   createElementNS:(_,tag)=>new UpdateWorkspaceElement(tag),
  },
  window:{addEventListener:(name,listener)=>{listeners[name]=listener;}},
  setupWorkspaceWindow:()=>({}),
  readWorkspaceWindowState:()=>({open:false}),
  justVoxelSelectionGeneration:{version:0},
  justVoxelServerSelection:()=>hooks.refresh?.() || Promise.resolve(),
  justVoxelSelectedURL:url=>url+(url.includes('?')?'&':'?')+new URLSearchParams({server}),
  justVoxelStaleSelection:()=>Object.assign(new Error('Stale selection'),{staleSelection:true}),
  setTimeout:(callback,delay)=>{if(delay===0) queueMicrotask(callback);else {assert.equal(delay,2000);polls.push(callback);}},
  fetch:async (url,options)=>{
   const {pathname,searchParams}=new URL(url,'http://justvoxel.test');
   const call={path:pathname,server:searchParams.get('server'),id:searchParams.get('id'),body:options?.body};
   calls.push(call);
   const reply=payload=>({ok:true,json:async()=>payload});
   const tab=Object.keys(operationEndpoints).find(tab=>operationEndpoints[tab]===pathname);
   if(tab) {
    const operation=operations[tab] && {...operations[tab]};
    if(call.id) return reply(await (hooks.poll?.(tab,operation) ?? {operation}));
    return reply(await (hooks.pending?.(tab,operation) ?? {
     operation:operation && !['succeeded','resolved'].includes(operation.state) ? operation : undefined,
    }));
   }
   if(pathname.endsWith('/trace')) return {ok:true,text:async()=>`Container trace for ${call.server}`};
   if(pathname==='/api/version/container/status') return reply({
    image:'minecraft:stable',state:'update_available',running:false,plan_fingerprint:'container-plan',
    restore_fingerprint:'restore-plan',previous_images:[retainedImage('sha256:'+'a'.repeat(64))],
   });
   if(pathname==='/api/version/workspace/status') return reply(statusFor(
    '26.3',{server_type:'paper',policy:'pinned',configured_version:'26.2',image_tag:searchParams.get('image_tag')||'stable',
     image_state:'updates_available',server_supported:true,plan_fingerprint:'reviewed'},
   ));
   if(pathname==='/api/minecraft/workspace/settings') return reply({minecraft:{version_mode:'pinned',version:'26.2'}});
   if(pathname==='/api/minecraft/workspace/snapshot') return reply({players:{online:0}});
   if(pathname==='/api/minecraft/workspace/settings/plan') return reply({
    review:'reviewed',changes:call.body.get('image_tag')==='latest'
     ? [{field:'image_tag',before:'stable',after:'latest'}] : [policyChange],
   });
   const owner=Object.keys(updateEndpoints).find(tab=>updateEndpoints[tab]===pathname||recoveryEndpoints[tab]===pathname);
   if(owner && (pathname===recoveryEndpoints.container || call.body.get('acknowledge')==='yes')) {
    await hooks.acknowledge?.();
    const operation={...operations[owner],state:'resolved',status:'Current runtime kept.'};
    delete operations[owner];
    return reply({operation});
   }
   if(owner) {
    await hooks.submit?.();
    operations[owner]={operation_id:owner+'-operation',state:'running',status:owner+' operation in progress.'};
    return reply({operation:{...operations[owner]}});
   }
   throw new Error(url);
  },
 });
 vm.runInContext(source,context);
 return {
  context,calls,polls,content,state,operations,hooks,
  activeTab:()=>tabs.find(tab=>tab['aria-selected']==='true').dataset.versionTab,
  switchTab:async tab=>{tabs.find(button=>button.dataset.versionTab===tab).listeners.click();await workspaceIdle();},
  refresh:()=>refresh.listeners.click(),
  selectServer:async id=>{
   server=id;
   context.justVoxelSelectionGeneration.version++;
   delete operations.container;
   delete operations.minecraft;
   listeners['justvoxel:server-selection-changed']({detail:{workspace:'version'}});
   await workspaceIdle();
  },
  frame:()=>content.querySelector('[data-version-operation]'),
  frames:()=>content.all().filter(node=>'versionOperation' in node.dataset),
  terminal:()=>content.all().find(node=>'containerTerminal' in node.dataset),
  update:()=>content.all().find(node=>node.tag==='button'&&node.textContent==='Update'),
  form:()=>content.all().find(node=>node.tag==='form'),
  recovery:()=>content.all().find(node=>node.tag==='button'&&node.textContent==='Keep current version'),
 };
}

for(const owner of ['container','minecraft']) {
 const other=owner==='container'?'minecraft':'container';
 const operation=state=>({operation_id:owner+'-operation',state,status:owner+' operation '+state+'.'});
 const locked=(page,tab)=>tab==='container'?page.update().disabled:page.form().elements.policy.disabled;

 test(`${owner} progress reconnects across tabs and refresh, and completion stays on its own tab`,async()=>{
  const page=updateWorkspace({[owner]:operation('running')});
  await page.switchTab(owner);
  assertOperationNotice(page.frame(),'busy');
  if(owner==='container') assert.match(page.terminal().textContent,/Container trace for jv-family1/);
  await page.refresh();
  assert.equal(page.frames().length,1);
  assertOperationNotice(page.frame(),'busy');
  const delayed=deferred();
  page.hooks.poll=()=>delayed.promise;
  const polling=page.polls.shift()();
  const switching=page.switchTab(other);
  assert.equal(page.activeTab(),other);
  assert.equal(page.content.children.length,0);
  await switching;
  assert.equal(page.frame(),null);
  assert.equal(locked(page,other),true);
  page.state.textContent='Notice on the selected tab';
  delayed.resolve({operation:operation('running')});
  await polling;
  assert.equal(page.frame(),null);
  assert.equal(page.state.textContent,'Notice on the selected tab');
  delete page.hooks.poll;
  page.operations[owner]=operation('succeeded');
  await page.polls.shift()();
  assert.equal(page.frame(),null);
  assert.equal(locked(page,other),false);
  assert.equal(page.state.textContent,'Notice on the selected tab');
  if(other==='container') assert.equal(page.terminal().hidden,true);
  await page.switchTab(owner);
  assert.equal(page.frames().length,1);
  assertOperationNotice(page.frame(),'success');
 });

 for(const failure of ['failed','needs_attention']) {
  test(`${owner} ${failure} recovery is confined to its tab even when acknowledgement returns later`,async()=>{
   const page=updateWorkspace({[owner]:operation(failure)});
   await page.switchTab(other);
   assert.equal(page.frame(),null);
   assert.equal(page.recovery(),undefined);
   assert.equal(locked(page,other),true);
   await page.switchTab(owner);
   assertOperationNotice(page.frame(),'error');
   const keep=page.recovery();
   assert.equal(keep.parent.className,owner==='container'?'backup-command-actions':'action-row');
   const delayed=deferred();
   page.hooks.acknowledge=()=>delayed.promise;
   const acknowledging=keep.listeners.click();
   await page.switchTab(other);
   assert.equal(page.recovery(),undefined);
   page.state.textContent='Notice on the selected tab';
   delayed.resolve();
   await acknowledging;
   assert.equal(page.frame(),null);
   assert.equal(locked(page,other),false);
   assert.equal(page.state.textContent,'Notice on the selected tab');
   const recovery=page.calls.find(call=>call.path===recoveryEndpoints[owner]&&call.body);
   assert.equal(recovery.body.get('operation_id'),operation(failure).operation_id);
   if(owner==='minecraft') assert.equal(recovery.body.get('acknowledge'),'yes');
   await page.switchTab(owner);
   assert.equal(page.recovery(),undefined);
   if(owner==='minecraft') assertOperationNotice(page.frame(),'warning');
  });
 }

 test(`${owner} delayed operation poll cannot update another selected server`,async()=>{
  const page=updateWorkspace({[owner]:operation('running')});
  await page.switchTab(owner);
  const delayed=deferred();
  page.hooks.poll=()=>delayed.promise;
  const polling=page.polls.shift()();
  await page.selectServer('jv-family2');
  delayed.resolve({operation:operation('needs_attention')});
  await polling;
  assert.equal(page.frame(),null);
  assert.equal(page.recovery(),undefined);
  assert.equal(locked(page,owner),false);
  assert.equal(page.polls.length,0);
  assert.equal(page.calls.filter(call=>call.server==='jv-family2'&&call.id).length,0);
 });

 for(const change of ['tab','server']) {
  test(`${owner} delayed submission remains bound to its owner after changing ${change}`,async()=>{
   const page=updateWorkspace();
   await page.switchTab(owner);
   const delayed=deferred();
   page.hooks.submit=()=>delayed.promise;
   let apply;
   if(owner==='container') {
    const retained=page.content.all().find(node=>node.name==='previous-container-image');
    retained.checked=true;
    retained.listeners.change();
    apply=page.content.all().find(node=>node.tag==='button'&&node.textContent==='Restore selected');
   } else {
    await page.form().listeners.submit({preventDefault(){}});
    apply=reviewAction(page,'Apply changes');
   }
   const submitting=apply.listeners.click();
   await workspaceIdle();
   if(change==='tab') {
    await page.switchTab(other);
    assert.equal(locked(page,other),true);
   } else await page.selectServer('jv-family2');
   page.state.textContent='Notice on the selected tab';
   delayed.resolve();
   await submitting;
   await workspaceIdle();
   assert.equal(page.frame(),null);
   assert.equal(page.state.textContent,'Notice on the selected tab');
   const post=page.calls.find(call=>call.path===updateEndpoints[owner]);
   assert.equal(post.server,'jv-family1');
   if(owner==='container') assert.equal(post.body.get('restore_digest'),'sha256:'+'a'.repeat(64));
   if(change==='tab') {
    assert.equal(locked(page,other),true);
    await page.switchTab(owner);
    assertOperationNotice(page.frame(),'busy');
   } else {
    assert.equal(page.polls.length,0);
    assert.equal(locked(page,owner),false);
   }
  });
 }
}

test('a combined channel update selects Version and only Version presents its operation',async()=>{
 const page=updateWorkspace();
 await page.refresh();
 chooseChannel(page,'latest');
 await page.update().listeners.click();
 assert.ok(channelReview(page));
 await reviewAction(page,'Apply changes').listeners.click();
 assert.equal(page.activeTab(),'minecraft');
 assert.equal(page.frames().length,1);
 assert.match(assertOperationNotice(page.frame(),'busy').textContent,/minecraft operation in progress/);
 assert.equal(page.terminal(),undefined);
 const post=page.calls.find(call=>call.path===updateEndpoints.minecraft);
 assert.equal(post.body.get('preserve_version_preference'),'yes');
 assert.equal(post.body.get('image_tag'),'latest');
 await page.switchTab('container');
 assert.equal(page.frame(),null);
 assert.equal(page.terminal().hidden,true);
 assert.equal(page.update().disabled,true);
});

test('a delayed refresh error stays with the tab that requested the refresh',async()=>{
 const page=updateWorkspace();
 await page.refresh();
 const delayed=deferred();
 page.hooks.refresh=()=>delayed.promise;
 const refreshing=page.refresh();
 await page.switchTab('minecraft');
 delayed.reject(new Error('Container refresh failed'));
 await refreshing;
 assert.equal(page.activeTab(),'minecraft');
 assert.equal(page.state.textContent,'');
 assert.equal(page.frame(),null);
});
