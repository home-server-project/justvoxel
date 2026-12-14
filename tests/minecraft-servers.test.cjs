const assert = require('node:assert/strict');
const { readFileSync } = require('./helpers/webui-i18n.cjs');
const { test } = require('node:test');
const vm = require('node:vm');
const root = `${__dirname}/../webui/internal/server/`;
const source = readFileSync(`${root}static/minecraft-servers.js`, 'utf8');
const key = 'justvoxel:minecraft-server-order:v1';
const ids = ['jv-family1', 'jv-kids001', 'jv-new0001'];

// Small DOM fixture for the page script's native buttons, visibility and moves.
class Element {
  constructor(selector, dataset = {}) {
    const classes = () => new Set((this.className || '').split(/\s+/).filter(Boolean));
    const toggle = (name, enabled = !classes().has(name)) => {
      const names = classes();
      if (enabled) names.add(name);
      else names.delete(name);
      this.className = [...names].join(' ');
      return enabled;
    };
    this.classList = {add: name => toggle(name, true), toggle, contains: name => classes().has(name)};
    this.selector = selector;
    this.dataset = dataset;
    this.children = [];
    this.listeners = {};
    this.hidden = false;
    this.disabled = false;
    this.inert = false;
  }
  appendChild(child) {
    if (child.parent) child.parent.children.splice(child.parent.children.indexOf(child), 1);
    child.parent = this;
    this.children.push(child);
    return child;
  }
  insertBefore(child, reference) {
    child.parent.children.splice(child.parent.children.indexOf(child), 1);
    this.children.splice(this.children.indexOf(reference), 0, child);
    child.parent = this;
  }
  querySelectorAll(selector) {
    return this.children.flatMap(child => [
      ...(child.selector === selector ? [child] : []), ...child.querySelectorAll(selector),
    ]);
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0] || null; }
  addEventListener(type, handler, capture = false) {
    (this.listeners[type] ||= []).push({ handler, capture });
  }
  fire(type) {
    const event = {
      prevented: false, stopped: false,
      preventDefault() { this.prevented = true; },
      stopImmediatePropagation() { this.stopped = true; },
    };
    const ancestors = [];
    for (let node = this; node; node = node.parent) ancestors.unshift(node);
    for (const node of ancestors) {
      for (const { handler, capture } of node.listeners[type] || []) {
        if (capture && !event.stopped) handler(event);
      }
    }
    if (!event.stopped && !this.disabled) {
      for (const { handler, capture } of this.listeners[type] || []) {
        if (!capture && !event.stopped) handler(event);
      }
    }
    return event;
  }
  focus() { Element.focused = this; }
}

function page({ saved = null, readFails = false, accessFails = false, writeFails = false, inventory = ids } = {}) {
  const document = new Element('document');
  const list = document.appendChild(new Element('.minecraft-server-entries'));
  const arrange = document.appendChild(new Element('[data-server-arrange]'));
  const done = document.appendChild(new Element('[data-server-arrange-done]'));
  arrange.hidden = done.hidden = true;
  const cards = inventory.map(id => {
    const card = list.appendChild(new Element('[data-minecraft-server-card]', { serverId: id }));
    // Deliberately identical display names: identity must come from data-server-id.
    card.name = 'Same friendly name';
    const normal = card.appendChild(new Element('[data-server-normal-actions]'));
    const details = normal.appendChild(new Element('details'));
    details.open = true;
    const link = normal.appendChild(new Element('a'));
    link.href = `/?workspace=minecraft&server=${id}`;
    const form = normal.appendChild(new Element('form'));
    form.action = `/minecraft/servers/view/${id}/stop`;
    form.method = 'post';
    form.csrf = 'csrf-token';
    const moves = card.appendChild(new Element('[data-server-arrange-actions]'));
    moves.hidden = true;
    moves.appendChild(new Element('[data-server-move-earlier]'));
    moves.appendChild(new Element('[data-server-move-later]'));
    return card;
  });
  const writes = [];
  const localStorage = {
    getItem(requested) {
      assert.equal(requested, key);
      if (readFails) throw new Error('read denied');
      return saved;
    },
    setItem(requested, value) {
      assert.equal(requested, key);
      if (writeFails) throw new Error('write denied');
      writes.push(value);
    },
  };
  const context = { document, window: { get localStorage() {
    if (accessFails) throw new Error('storage access denied');
    return localStorage;
  } }, setInterval: () => 1, clearInterval: () => {} };
  vm.runInNewContext(source, context);
  return {
    initialize: () => context.justVoxelMinecraftServers(document),
    list, arrange, done, cards, writes,
    order: () => list.querySelectorAll('[data-minecraft-server-card]').map(card => card.dataset.serverId),
  };
}
const earlier = card => card.querySelector('[data-server-move-earlier]');
const later = card => card.querySelector('[data-server-move-later]');

test('saved order reconciles only actual unique immutable identities and preserves unlisted cards', () => {
  for (const [stored, expected] of [
    [[ids[1], ids[0]], [ids[1], ids[0], ids[2]]],
    [[ids[1]], [ids[1], ids[0], ids[2]]],
    [[ids[1], 'jv-deleted1', ids[1], null, 42, {}, 'Family', 'jv-UPPER01', 'jv-short', 'jv-1234567890123', ids[0]], [ids[1], ids[0], ids[2]]],
    [[], ids],
    [['jv-deleted1'], ids],
  ]) {
    const p = page({ saved: JSON.stringify(stored) });
    assert.deepEqual(p.order(), expected);
    assert.equal(p.writes.length, 0);
    assert.equal(new Set(p.order()).size, ids.length);
  }
});

test('invalid JSON, nonarrays and unavailable storage retain fallback order', () => {
  for (const saved of ['{broken', '{}', 'null', '42', '"jv-kids001"']) {
    assert.deepEqual(page({ saved }).order(), ids);
  }
  assert.deepEqual(page({ readFails: true }).order(), ids);
  assert.deepEqual(page({ accessFails: true }).order(), ids);
});

test('Arrange moves real cards only, respects boundaries and persists ID arrays only', () => {
  const p = page();
  assert.equal(p.arrange.hidden, false);
  assert.equal(p.done.hidden, true);
  assert.equal(earlier(p.cards[0]).disabled, true);
  assert.equal(later(p.cards[2]).disabled, true);
  const actions = p.cards.map(card => {
    const form = card.querySelector('form');
    return [card.dataset.serverId, card.name, form.action, form.method, form.csrf, card.querySelector('a').href];
  });
  // Hidden move buttons cannot act before Arrange is entered.
  later(p.cards[0]).fire('click');
  assert.deepEqual(p.order(), ids);
  p.arrange.fire('click');
  assert.equal(p.arrange.hidden, true);
  assert.equal(p.done.hidden, false);
  assert.equal(Element.focused, p.done);
  earlier(p.cards[0]).fire('click');
  assert.deepEqual(p.order(), ids);
  later(p.cards[0]).fire('click');
  assert.deepEqual(p.order(), [ids[1], ids[0], ids[2]]);
  earlier(p.cards[0]).fire('click');
  assert.deepEqual(p.order(), ids);
  earlier(p.cards[2]).fire('click');
  assert.deepEqual(p.order(), [ids[0], ids[2], ids[1]]);
  assert.equal(later(p.cards[1]).disabled, true);
  assert.equal(p.writes.length, 3);
  for (const saved of p.writes) {
    const value = JSON.parse(saved);
    assert.equal(value.length, ids.length);
    for (const id of value) assert.match(id, /^jv-[a-z0-9]{6,12}$/);
    assert.ok(!value.includes(undefined));
  }
  assert.deepEqual(JSON.parse(p.writes.at(-1)), p.order());
  assert.deepEqual(p.cards.map(card => {
    const form = card.querySelector('form');
    return [card.dataset.serverId, card.name, form.action, form.method, form.csrf, card.querySelector('a').href];
  }), actions);
  assert.deepEqual(page({ saved: p.writes.at(-1) }).order(), p.order());
});

test('Arrange suppresses normal links and lifecycle submission; Done restores them', () => {
  const p = page();
  p.arrange.fire('click');
  for (const card of p.cards) {
    const normal = card.querySelector('[data-server-normal-actions]');
    assert.equal(normal.hidden, true);
    assert.equal(normal.inert, true);
    assert.equal(card.querySelector('details').open, false);
    assert.equal(card.querySelector('[data-server-arrange-actions]').hidden, false);
    for (const [target, type] of [[card.querySelector('a'), 'click'], [card.querySelector('form'), 'submit']]) {
      const event = target.fire(type);
      assert.equal(event.prevented, true);
      assert.equal(event.stopped, true);
    }
  }
  p.done.fire('click');
  assert.equal(Element.focused, p.arrange);
  assert.equal(p.done.hidden, true);
  assert.equal(p.arrange.hidden, false);
  for (const card of p.cards) {
    const normal = card.querySelector('[data-server-normal-actions]');
    assert.equal(normal.hidden, false);
    assert.equal(normal.inert, false);
    assert.equal(card.querySelector('[data-server-arrange-actions]').hidden, true);
    assert.equal(card.querySelector('a').fire('click').prevented, false);
    assert.equal(card.querySelector('form').fire('submit').prevented, false);
  }
});

test('write failure retains usable DOM ordering and controls', () => {
  const p = page({ writeFails: true });
  p.arrange.fire('click');
  assert.doesNotThrow(() => later(p.cards[0]).fire('click'));
  assert.deepEqual(p.order(), [ids[1], ids[0], ids[2]]);
  p.done.fire('click');
  assert.equal(p.cards[0].querySelector('a').fire('click').prevented, false);
});

test('empty and single inventories order only real servers', () => {
  const empty = page({ inventory: [] });
  assert.equal(empty.arrange.hidden, true);
  assert.deepEqual(empty.list.children, []);
  const single = page({ inventory: [ids[0]] });
  single.arrange.fire('click');
  assert.equal(earlier(single.cards[0]).disabled, true);
  assert.equal(later(single.cards[0]).disabled, true);
  assert.equal(single.list.children[0], single.cards[0]);
});

test('script scopes every backend request to an immutable card and preserves local ordering', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const header = readFileSync(`${root}templates/header.html`, 'utf8');
  assert.equal((header.match(/src="\/static\/minecraft-servers.js"/g) || []).length, 1);
  assert.ok(!template.includes('minecraft-add-server-card'));
  assert.ok(!source.includes('innerHTML'));
  assert.ok(source.includes('new URLSearchParams({server: id})'));
  assert.match(source, /JSON\.stringify\(cards\(\)\.map\(card => card\.dataset\.serverId\)/);
  for (const forbidden of ['podman', 'cgroup', 'SIGKILL', 'force stop', 'dragstart']) assert.ok(!source.includes(forbidden));
});

test('dynamic inventory initialization is idempotent', () => {
  const p = page();
  p.initialize(); p.initialize();
  assert.equal(p.arrange.listeners.click.length, 1);
  p.arrange.fire('click');
  later(p.cards[0]).fire('click');
  assert.deepEqual(p.order(), [ids[1], ids[0], ids[2]]);
  assert.equal(p.writes.length, 1);
});

// Exercise the production card coordination without starting the whole dashboard.
function cardHarness({member = false, responses = [], liveResponses = [], bootChecked = false, runningChecked = false, connected = true, helperAvailable = true, launcherAvailable = true} = {}) {
  const card = new Element('card', {serverId: ids[1], serverName: 'Kids Creative', networkMember: String(member), serverConfigured: 'true'});
  card.isConnected = connected;
  const status = card.appendChild(new Element('.minecraft-server-state'));
  status.textContent = runningChecked ? 'Running' : 'Stopped';
  status.className = 'minecraft-server-state ' + (runningChecked ? 'success' : 'error');
  const runtimeLogs = card.appendChild(new Element('[data-server-runtime-logs]'));
  runtimeLogs.hidden = true;
  const running = card.appendChild(new Element('[data-server-running]')); running.checked = runningChecked;
  const runningLabel = card.appendChild(new Element('[data-server-running-label]'));
  const boot = card.appendChild(new Element('[data-server-boot]')); boot.checked = bootChecked;
  const restart = card.appendChild(new Element('[data-server-restart]'));
  const remove = card.appendChild(new Element('[data-server-delete]'));
  const invite = card.appendChild(new Element('[data-server-invite]'));
  const queryAll = card.querySelectorAll.bind(card);
  card.querySelectorAll = selector => selector === 'input, button' ? [running, boot, restart, remove, invite] : queryAll(selector);
  const menu = card.appendChild(new Element('details')); menu.open = true;
  menu.appendChild(new Element('summary'));
  const choices = menu.appendChild(new Element('[popover]'));
  choices.matches = () => menu.open;
  choices.hidePopover = () => { menu.open = false; };
  const links = ['minecraft', 'backups', 'version', 'plugins'].map(workspace => {
    const link = menu.appendChild(new Element('a[data-server-workspace]', {serverWorkspace: workspace}));
    link.href = `/?workspace=${workspace}&server=${ids[1]}`;
    return link;
  });
  const guide = menu.appendChild(new Element('a'));
  guide.href = `/minecraft/how-to-connect?server=${ids[1]}`;
  const feedback = new Element('feedback');
  const calls = [], deletes = [], dialogs = [], selections = [], launches = [], copied = [], runtimeSelections = [];
  const dashboard = {dataset: {selectedMinecraftId: ids[0]}};
  const dropdowns = ['minecraft','version','plugins','backups','migration'].map(workspace => ({workspace,value:ids[0],syncServerSelection(id) { this.value = id; }}));
  const selectionEvents = [];
  const location = {href: `https://justvoxel.test/?workspace=minecraft-servers&server=${ids[0]}&operation=stale`, origin: 'https://justvoxel.test', search: `?workspace=minecraft-servers&server=${ids[0]}&operation=stale`};
  let refreshes = 0;
  let poll;
  const inventoryRoot = {
    querySelector: selector => selector === '[data-server-csrf]' ? {dataset: {serverCsrf: 'csrf-token'}} : feedback,
    justVoxelRefreshServers: async () => {
      refreshes++;
      status.textContent = runningChecked ? 'Running' : 'Stopped';
      status.className = 'minecraft-server-state ' + (runningChecked ? 'success' : 'error');
    },
  };
  const create = tag => {
    const node = new Element(tag);
    node.setAttribute = () => {};
    node.append = (...nodes) => nodes.forEach(child => node.appendChild(child));
    node.showModal = () => { node.open = true; dialogs.push(node); };
    node.close = () => { node.open = false; node.fire('close'); };
    node.pressEscape = () => fire(node, 'cancel');
    node.getClientRects = () => node.hidden ? [] : [{}];
    node.click = () => { if (!node.disabled) fire(node, 'click'); };
    if (tag === 'dialog') {
      const queryAll = node.querySelectorAll.bind(node);
      node.querySelectorAll = selector => selector.includes('data-popup-dismiss')
        ? queryAll('button').concat(queryAll('[data-delete-cancel]'))
            .filter(button => button.type === 'button' && Object.hasOwn(button.dataset, 'popupDismiss'))
        : queryAll(selector);
    }
    node.remove = () => { node.removed = true; };
    node.getBoundingClientRect = () => ({left: 100, right: 500, top: 100, bottom: 500});
    return node;
  };
  const context = vm.createContext({URLSearchParams,
    setInterval(callback) { poll = callback; return 1; }, clearInterval() {},
    location,
    URL,
    CustomEvent: class { constructor(type, options) { this.type = type; this.detail = options.detail; } },
    window: {location, history: {state: {}, replaceState(_, __, target) { location.href = target.href; location.search = target.search; }}, dispatchEvent: event => selectionEvents.push(event)},
    navigator: {clipboard: {writeText: async text => { copied.push(text); }}},
    document: {createElement: create, body: create('body'),
      querySelectorAll: selector => dropdowns.filter(control => selector.includes(`data-server-workspace="${control.workspace}"`)),
      querySelector: selector => selector === '#dashboard[data-dashboard-status]' ? dashboard :
        launcherAvailable ? {click() { assert.equal(menu.open, false); launches.push(selector); }} : null},
    justVoxelOpenDeleteServer: options => deletes.push(options),
    fetch: async (url, options) => {
      if (url === '/api/minecraft/servers/live-memory') {
        const response = liveResponses.shift();
        const rows = await (typeof response === 'function' ? response() : response);
        return {ok: true, redirected: false, json: async () => rows};
      }
      calls.push({url, body: options.body});
      const response = responses.shift() ?? {ok: true};
      const result = await (typeof response === 'function' ? response() : response);
      if (result instanceof Error) throw result;
      return {ok: !result.error, redirected: false, json: async () => result};
    },
  });
  context.window.JustVoxelSystem = {openRuntimeLogs: id => runtimeSelections.push(id)};
  const app = readFileSync(`${root}static/app.js`, 'utf8');
  const sharedStart = app.indexOf('const workspaceUsername =');
  const sharedEnd = app.indexOf('globalThis.justVoxelServerSelection =', sharedStart);
  vm.runInContext('const selectionDashboard = document.querySelector("#dashboard[data-dashboard-status]"); const dashboardURL = null;\n' + app.slice(sharedStart, sharedEnd).replace('if (selectionDashboard && workspaceRestoreAllowed())', 'if (false)'), context);
  const selectServer = context.justVoxelSelectServer;
  context.justVoxelSelectServer = helperAvailable ? (...args) => {
    assert.equal(menu.open, false);
    selections.push(args);
    return selectServer(...args);
  } : undefined;
  const end = source.indexOf("  window.addEventListener?.('resize'");
  const recoveryStart = source.indexOf('  const matchesRecovery =');
  const stopStart = app.indexOf('globalThis.justVoxelStopServer =');
  vm.runInContext(app.slice(stopStart, app.indexOf('document.addEventListener("submit"', stopStart)) +
    source.slice(recoveryStart, end) + '\nglobalThis.initialize = initializeCard; globalThis.initializeLive = initializeLiveMemory;', context);
  let arranging = false;
  context.initialize(card, inventoryRoot, () => arranging);
  const fire = (control, type, fields = {}) => {
    const event = {button: 0, target: control, defaultPrevented: false,
      preventDefault() { this.defaultPrevented = true; }, ...fields};
    for (const {handler} of control.listeners[type] || []) handler(event);
    return event;
  };
  return {card, status, running, runningLabel, boot, restart, remove, invite, feedback, calls, deletes, dialogs, menu, links, guide, selections, launches, copied, context, location, dashboard, dropdowns, selectionEvents,
    runtimeLogs, runtimeSelections,
    startLive: () => context.initializeLive({isConnected: true}, () => [card]),
    poll: () => poll(),
    fire, arrange: () => { arranging = true; }, refreshes: () => refreshes,
    // operation() runs asynchronously from the native change/click handler.
    settle: async () => { for (let i = 0; i < 25; i++) await Promise.resolve(); },
  };
}

test('card running switch reverts until authoritative refresh, posts only start/stop and prevents duplicates', async () => {
  for (const current of [false, true]) {
    const f = cardHarness({runningChecked: current});
    f.running.checked = !current; f.fire(f.running, 'change');
    assert.equal(f.running.checked, current);
    assert.equal(f.running.disabled, true);
    f.fire(f.restart, 'click');
    await f.settle();
    assert.equal(f.calls.length, 1);
    assert.equal(f.calls[0].url, '/api/minecraft/servers/lifecycle?server=jv-kids001');
    assert.equal(f.calls[0].body.get('action'), current ? 'stop' : 'start');
    assert.equal(f.calls[0].body.get('csrf'), 'csrf-token');
    assert.equal(f.calls[0].body.has('review_stop'), false);
    assert.equal(f.refreshes(), 1);
  }
});

test('lifecycle failure refreshes state and shows refusal without claiming success', async () => {
  const f = cardHarness({responses: [{error: 'Players are online.'}]});
  f.running.checked = true; f.fire(f.running, 'change'); await f.settle();
  assert.equal(f.running.checked, false);
  assert.equal(f.refreshes(), 1);
  assert.equal(f.feedback.textContent, 'Players are online.');
});

test('boot uses exact selected ID and reviewed plan without extra confirmations', async () => {
  const f = cardHarness({responses: [{review: 'real-fingerprint'}, {applied: true}]});
  f.boot.checked = true; f.fire(f.boot, 'change'); await f.settle();
  assert.equal(f.boot.checked, false);
  assert.deepEqual(f.calls.map(call => call.url), ['plan','apply'].map(action => `/api/minecraft/workspace/settings/${action}?server=jv-kids001`));
  assert.equal(f.calls[1].body.get('review'), 'real-fingerprint');
  assert.equal(f.calls[1].body.get('tab'), 'overview');
  assert.equal(f.calls[1].body.get('start_on_boot'), 'true');
  assert.deepEqual([...f.calls[1].body.keys()].sort(), ['csrf','review','start_on_boot','tab']);
  assert.equal(f.refreshes(), 1);
});

for (const flag of ['confirmation_required','memory_restart_required','restart_required','players_confirmation_required']) {
  test(`boot directs ${flag} into existing Settings without applying`, async () => {
    const f = cardHarness({responses: [{review: 'review', [flag]: true}]});
    f.boot.checked = true; f.fire(f.boot, 'change'); await f.settle();
    assert.equal(f.calls.length, 1); assert.equal(f.boot.checked, false);
    assert.equal(f.feedback.children[0].href, '/?workspace=minecraft&server=jv-kids001');
    assert.equal(f.refreshes(), 1);
  });
}

test('missing review and unapplied settings preserve boot truth and expose error', async () => {
  for (const responses of [[{}], [{review:'review'}, {applied:false, error:'Settings changed.'}]]) {
    const f = cardHarness({responses});
    f.boot.checked = true; f.fire(f.boot, 'change'); await f.settle();
    assert.equal(f.boot.checked, false); assert.ok(f.feedback.textContent);
    assert.equal(f.refreshes(), 1);
  }
});

test('card delete delegates to shared two-stage helper and fixes immutable identity', async () => {
  const f = cardHarness(); f.fire(f.remove, 'click');
  assert.equal(f.calls.length, 0);
  const options = f.deletes[0];
  assert.equal(options.name, 'Kids Creative'); assert.equal(options.isCurrent(), true);
  await options.request('/api/minecraft/workspace/delete', {method:'POST', body: new URLSearchParams({confirm_name: options.name})});
  assert.equal(f.calls[0].url, '/api/minecraft/workspace/delete?server=jv-kids001');
  f.card.isConnected = false; assert.equal(options.isCurrent(), false);
  const shared = readFileSync(`${root}static/app.js`, 'utf8');
  assert.equal((shared.match(/dialog.className = "jv-popup minecraft-delete-dialog"/g) || []).length, 1);
  assert.ok(shared.includes('Number(slider.value) < 100 || !toggle.checked'));
});

function installSharedCardDeleteDialog(f) {
  const app = readFileSync(`${root}static/app.js`, 'utf8');
  const start = app.indexOf('globalThis.justVoxelOpenDeleteServer =');
  const end = app.indexOf('const minecraftDialog =', start);
  const document = f.context.document;
  const create = document.createElement;
  document.createElement = tag => {
    const element = create(tag);
    if (tag !== 'dialog') return element;
    Object.defineProperty(element, 'innerHTML', {set(html) {
      const form = element.appendChild(create('form'));
      for (const [, attribute] of html.matchAll(/\s(data-[\w-]+)(?=[ =>])/g)) {
        const selector = `[${attribute}]`;
        if (!form.querySelector(selector)) {
          const node = create(selector);
          if (attribute === 'data-delete-cancel') {
            node.type = 'button';
            node.dataset.popupDismiss = '';
          }
          node.replaceChildren = () => { node.children = []; };
          form.appendChild(node);
        }
      }
    }});
    return element;
  };
  f.context.window.addEventListener = () => {};
  f.context.window.removeEventListener = () => {};
  vm.runInContext(app.slice(start, end), f.context);
  f.fire(f.remove, 'click');
  const dialog = f.dialogs[0], form = dialog.querySelector('form');
  return {
    dialog,
    slider: dialog.querySelector('[data-destructive-slider]'),
    toggle: dialog.querySelector('[data-destructive-toggle]'),
    feedback: dialog.querySelector('[data-delete-error]'),
    submit: () => form.listeners.submit[0].handler({preventDefault() {}}),
  };
}

function clickBackdrop(f, popup) {
  const point = {clientX: 99, clientY: 200, isPrimary: true, pointerId: 1};
  for (const type of ['pointerdown', 'pointerup', 'click']) f.fire(popup, type, point);
}

test('Servers Delete cancels without posting through Cancel, Escape and the backdrop', () => {
  for (const dismiss of [
    (f, popup) => f.fire(popup.querySelector('[data-delete-cancel]'), 'click'),
    (_, popup) => assert.equal(popup.pressEscape().defaultPrevented, true),
    clickBackdrop,
  ]) {
    const f = cardHarness();
    const {dialog} = installSharedCardDeleteDialog(f);
    dismiss(f, dialog);
    assert.equal(dialog.open, false);
    assert.equal(dialog.removed, true);
    assert.equal(f.calls.length, 0);
  }
});

const cardDeleteConfirmation = {ok: false, id: ids[1], action: 'delete',
  confirmation_required: true, reason: 'players_online', online: 1, players: ['Alex']};

test('Servers Delete shares the player review and refreshes only after confirmed success', async () => {
  let reply;
  const f = cardHarness({responses: [() => new Promise(resolve => { reply = resolve; }), {ok: true}]});
  const review = installSharedCardDeleteDialog(f);
  review.slider.value = '100';
  await review.submit();
  assert.equal(f.calls.length, 0);
  review.toggle.checked = true;
  const first = review.submit();
  assert.equal(review.feedback.dataset.notification, 'busy');
  assert.equal(review.toggle.disabled, true);
  assert.equal(review.dialog.querySelector('[data-delete-cancel]').disabled, true);
  review.dialog.pressEscape();
  clickBackdrop(f, review.dialog);
  assert.equal(review.dialog.open, true);
  await review.submit();
  assert.equal(f.calls.length, 1);
  reply(cardDeleteConfirmation);
  await first;
  assert.equal(review.dialog.open, true);
  assert.equal(review.toggle.checked, false);
  assert.equal(f.refreshes(), 0);
  assert.equal(review.feedback.dataset.notification, undefined);
  await review.submit();
  assert.equal(f.calls.length, 1);
  review.toggle.checked = true;
  const confirmed = review.submit();
  assert.equal(review.feedback.dataset.notification, 'busy');
  await confirmed;
  assert.deepEqual(f.calls.map(call => call.url), Array(2).fill('/api/minecraft/workspace/delete?server=jv-kids001'));
  assert.deepEqual(f.calls.map(call => call.body.get('confirm_players')), [null, 'true']);
  assert.ok(f.calls.every(call => call.body.get('confirm_name') === 'Kids Creative' && call.body.get('csrf') === 'csrf-token'));
  assert.equal(review.feedback.dataset.notification, undefined);
  assert.equal(review.dialog.open, false);
  assert.equal(f.refreshes(), 1);
});

test('Servers Delete keeps a shutdown failure visible and refuses confirmation from a stale card', async () => {
  for (const stale of [false, true]) {
    const f = cardHarness({responses: [cardDeleteConfirmation, {error: 'Shutdown could not be verified.'}]});
    const review = installSharedCardDeleteDialog(f);
    review.slider.value = '100'; review.toggle.checked = true;
    await review.submit();
    assert.equal(review.toggle.checked, false);
    review.toggle.checked = true;
    if (stale) f.card.isConnected = false;
    await review.submit();
    assert.equal(f.refreshes(), 0);
    if (stale) {
      assert.equal(f.calls.length, 1);
      assert.equal(review.dialog.open, false);
    } else {
      assert.equal(f.calls.length, 2);
      assert.equal(review.dialog.open, true);
      assert.equal(review.toggle.checked, false);
      assert.equal(review.feedback.dataset.notification, 'error');
      assert.equal(f.feedback.textContent, 'Shutdown could not be verified.');
    }
  }
});

test('card invitation opens only a popup with Close before primary Copy', async () => {
  const f = cardHarness({responses: [{name:'Kids Creative', invitation:'Join my Minecraft Kids Creative on JustVoxel\n\nLocal connection IPv4\nJava: 192.0.2.10:25568'}]});
  f.fire(f.invite, 'click'); await f.settle();
  assert.equal(f.calls[0].url, '/api/minecraft/servers/invitation?server=jv-kids001');
  assert.equal(f.refreshes(), 0);
  assert.equal(f.dialogs.length, 1);
  const actions = f.dialogs[0].children[0].children.find(node => node.classList.contains('jv-popup-actions'));
  assert.deepEqual(actions.children.map(node => node.textContent), ['Close','Copy invitation']);
  assert.equal(actions.children[0].className, 'secondary');
  assert.equal(actions.children[1].className, undefined);
});

test('the invitation response cannot open a popup for a removed card', async () => {
  let reply;
  const f = cardHarness({responses: [() => new Promise(resolve => { reply = resolve; })]});
  f.fire(f.invite, 'click');
  f.card.isConnected = false;
  reply({name: 'Kids Creative', invitation: 'Java: 192.0.2.10:25568'});
  await f.settle();
  assert.equal(f.calls[0].url, '/api/minecraft/servers/invitation?server=jv-kids001');
  assert.equal(f.dialogs.length, 0);
});

test('unavailable invitation offers selected guide without inventing an address', async () => {
  const f = cardHarness({responses: [{error:'No default invitation is available.'}]});
  f.fire(f.invite, 'click'); await f.settle();
  assert.equal(f.dialogs.length, 0);
  assert.equal(f.feedback.children[0].href, '/minecraft/how-to-connect?server=jv-kids001');
});

test('arranging prevents card actions', async () => {
  const f = cardHarness(); f.arrange();
  f.fire(f.invite, 'click'); f.fire(f.restart, 'click'); f.fire(f.remove, 'click');
  await f.settle(); assert.equal(f.calls.length, 0); assert.equal(f.deletes.length, 0);
});

test('Inventory reuses the actual Storage menu and bounded responsive card grid', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const css = readFileSync(`${root}static/minecraft-servers.css`, 'utf8');
  const header = readFileSync(`${root}templates/header.html`, 'utf8');
  for (const name of ['storage-action-menu', 'storage-action-menu-popover', 'storage-action-danger']) assert.ok(template.includes(name));
  assert.match(template, />⋯<\/summary>/);
  assert.doesNotMatch(template, />\.\.\.<\/summary>|<span>Server<\/span>|Enabled ·/);
  assert.match(template, /<span data-server-running-label>{{if and \.RecoveryStop \.Running}}Stop{{else}}Server running{{end}}<\/span>/);
  const bedrockPort = [
    '<span>{{if .NetworkMember}}Bedrock via Network{{else}}Bedrock port{{end}}</span><strong>',
    '{{if and .NativeBedrock (not .NetworkMember)}}',
    '{{if .NativeBedrockTCPPort}}{{.NativeBedrockTCPPort}}{{else}}Unavailable{{end}}',
    '{{else if .ConnectionAvailable}}',
    '{{if .ConnectionBedrockEnabled}}{{.ConnectionBedrockPort}}{{else}}Disabled{{end}}',
    '{{else}}Unavailable{{end}}</strong>',
  ].join('');
  assert.ok(template.includes(bedrockPort));
  for (const page of [template, header]) assert.ok(page.includes('href="/static/storage-browser.css"'));
  assert.doesNotMatch(css, /minecraft-server-more>summary/);
  const menuSurface = css.match(/\.minecraft-server-more \.minecraft-server-more-items \{([^}]+)\}/)[1];
  assert.doesNotMatch(menuSurface, /background|border|color|font/);
  assert.match(css, /\.minecraft-server-more \.minecraft-server-more-items \{[^}]*box-shadow: none;/);
  assert.doesNotMatch(css, /repeat\(2,minmax\(0,1fr\)\)/);
  assert.match(css, /repeat\(auto-fill,minmax\(min\(100%,420px\),420px\)\)/);
  assert.match(css, /@container \(max-width: 600px\)[^\n]*grid-template-columns: min\(100%,420px\)/);
  const shared = readFileSync(`${root}static/storage-browser.css`, 'utf8');
  assert.match(shared, /storage-action-menu\[open\]>summary/);
  assert.match(shared, /\.storage-action-menu-popover\{[^}]*box-shadow:0 14px 36px #0008/);
  assert.match(shared, /\.storage-action-menu-popover\{[^}]*box-shadow:0 14px 36px #0003/);
  const typography = shared.match(/\.storage-action-menu-popover :is\(button,a\)\{([^}]+)\}/)[1];
  for (const declaration of ['font-family:inherit', 'font-size:.82rem', 'font-weight:650', 'line-height:normal', 'text-align:left', 'align-items:center', 'padding:.58rem .65rem']) assert.ok(typography.includes(declaration));
  assert.match(shared, /\.storage-action-menu-popover \.storage-action-danger\{color:#ffb29a\}/);
});

test('Runtime shortcut layout only affects the header when the shortcut is visible', () => {
  const css = ['app.css', 'minecraft-servers.css']
    .map(name => readFileSync(`${root}static/${name}`, 'utf8')).join('\n');
  const neighborRules = Array.from(css.matchAll(/([^{}]+)\{([^{}]+)\}/g))
    .filter(([, selector]) => selector.includes('.minecraft-server-heading')
      && selector.includes('[data-server-runtime-logs]')
      && /\bh2\b|\.minecraft-server-state/.test(selector));
  assert.ok(neighborRules.length > 0);
  for (const [, selector] of neighborRules) {
    assert.match(selector, /:has\(\s*>\s*\[data-server-runtime-logs\]:not\(\[hidden\]\)\s*\)/);
  }
  assert.ok(neighborRules.some(([, , declarations]) => /text-overflow:\s*ellipsis/.test(declarations)));
});

test('Inventory action lane is between workspace header and body, without tab roles', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const header = readFileSync(`${root}templates/header.html`, 'utf8');
  const workspace = header.slice(header.indexOf('data-workspace-window="minecraft-servers"'), header.indexOf('data-workspace-window="minecraft"'));
  const heading = workspace.indexOf('class="minecraft-workspace-header"');
  const slot = workspace.indexOf('<div data-minecraft-servers-actions></div>');
  const body = workspace.indexOf('class="minecraft-workspace-body minecraft-servers-body"');
  assert.ok(heading >= 0 && heading < slot && slot < body);
  const actions = template.match(/<nav[^>]*aria-label="Minecraft Servers actions"[\s\S]*?<\/nav>/)[0];
  assert.match(actions, /class="minecraft-workspace-tabs minecraft-server-arrange-toolbar"/);
  assert.doesNotMatch(actions, /role="tab|aria-selected/);
  assert.ok(actions.indexOf('>Add Server<') < actions.indexOf('>Rearrange<'));
  assert.ok(actions.indexOf('>Add Server<') < actions.indexOf('>Network<'));
  assert.ok(actions.indexOf('>Network<') < actions.indexOf('>Rearrange<'));
  assert.doesNotMatch(actions, /Import|data-server-import/);
  // The fragment retains the lane for standalone pages; workspace mounting moves it.
  assert.ok(template.indexOf('<section class="minecraft-server-inventory"') < template.indexOf(actions));
});

function inventoryWorkspace({ restore = false, pendingAuth = false, deferClose = false } = {}) {
  const app = readFileSync(`${root}static/app.js`, 'utf8');
  const start = app.indexOf('  const content = minecraftServersDialog.querySelector');
  const end = app.indexOf('\n}\n\n// Both Minecraft Network', start);
  class Node {
    constructor(selector) {
      this.selector = selector;
      this.children = [];
      this.writes = 0;
    }
    replaceChildren(...nodes) {
      this.writes++;
      this.children.forEach(node => { node.parent = null; });
      this.children = [];
      for (const node of nodes.flatMap(node => node.fragment ? [...node.children] : [node])) {
        if (node.parent) node.parent.children.splice(node.parent.children.indexOf(node), 1);
        this.children.push(node); node.parent = this;
      }
    }
    querySelector(selector) {
      return this.children.find(node => node.selector === selector) || null;
    }
    addEventListener(type, callback) {
      assert.equal(type, 'click');
      this.click = callback;
    }
  }
  const toolbar = '.minecraft-server-arrange-toolbar';
  const marker = '[data-minecraft-inventory-error]';
  const card = '[data-minecraft-server-card]';
  const content = new Node(), slot = new Node(), state = {}, launcher = new Node(), refresh = new Node(), close = new Node();
  const requests = [], initializations = [], notifications = [];
  const timers = new Map();
  let time = 0, nextTimer = 0, authObserver, notifyClosed;
  let role = pendingAuth ? 'role-pending' : 'role-administrator';
  const dialog = {open: false, querySelector: selector => ({
    '[data-minecraft-servers-content]': content, '[data-minecraft-servers-state]': state,
    '[data-minecraft-servers-actions]': slot, '[data-minecraft-servers-close]': close,
    '[data-minecraft-servers-refresh]': refresh,
  })[selector]};
  const context = vm.createContext({
    URLSearchParams, AbortController,
    window: {
      location: {search: '?created=yes'},
      setTimeout(callback, delay) {
        assert.equal(delay, 5000);
        timers.set(++nextTimer, {callback, at: time + delay});
        return nextTimer;
      },
      clearTimeout: id => timers.delete(id),
    },
    minecraftServersDialog: dialog, minecraftServersOpen: launcher, controlCenter: null,
    setupWorkspaceWindow: (element, {onOpen, onClose}) => ({
      open() { element.open = true; return onOpen(); },
      close() {
        element.open = false;
        if (deferClose) notifyClosed = onClose;
        else onClose();
      },
    }),
    readWorkspaceWindowState: () => ({open: restore}),
    MutationObserver: class {
      constructor(callback) { authObserver = callback; }
      observe() {}
      disconnect() { authObserver = null; }
    },
    document: {body: {classList: {contains: name => name === role}}, createRange: () => ({
      selectNodeContents() {},
      createContextualFragment(html) {
        const fragment = new Node();
        fragment.fragment = true;
        fragment.replaceChildren(new Node(toolbar), ...html.map(selector => new Node(selector)));
        return fragment;
      },
    })},
    fetch: (url, options) => new Promise((resolve, reject) => {
      assert.equal(url, '/workspace/minecraft-servers?created=yes');
      assert.equal(options.redirect, 'manual');
      requests.push({resolve, reject, signal: options.signal});
    }),
    jvNotify: (element, kind = '', message = '') => {
      element.textContent = message;
      notifications.push(kind);
    },
    justVoxelMinecraftServers: root => { initializations.push(root.querySelector(toolbar)); },
  });
  vm.runInContext(app.slice(start, end), context);
  const settle = () => new Promise(resolve => setImmediate(resolve));
  return {
    content, slot, state, requests, initializations, notifications, timers, marker, card,
    open: () => launcher.click(),
    close: () => close.click(),
    deliverClose: () => notifyClosed(),
    refresh: () => refresh.click(),
    authenticate() { role = 'role-administrator'; authObserver(); },
    async advance(ms) {
      time += ms;
      for (const [id, timer] of timers) {
        if (timer.at > time) continue;
        timers.delete(id);
        await timer.callback();
      }
    },
    async respond(request, html = [], options = {}) {
      requests[request].resolve({ok: true, status: 200, text: async () => html, ...options});
      await settle();
    },
    async reject(request) {
      requests[request].reject(new Error('offline'));
      await settle();
    },
  };
}

test('Workspace Refresh moves the current actions into the slot once and replaces old actions', async () => {
  const f = inventoryWorkspace();
  const {content, slot, state, initializations} = f;
  f.open();
  await f.respond(0, [f.card]);
  assert.equal(slot.children.length, 1);
  const first = slot.children[0];
  assert.equal(content.querySelector('.minecraft-server-arrange-toolbar'), null);
  f.refresh();
  await f.respond(1, [f.card]);
  assert.equal(slot.children.length, 1);
  assert.notEqual(slot.children[0], first);
  assert.equal(first.parent, null);
  assert.deepEqual(initializations, [first, slot.children[0]]);
  assert.equal(state.textContent, '');
  assert.equal(f.timers.size, 0);
});

test('Refresh after a card action waits for the in-flight request before loading current state', async () => {
  const f = inventoryWorkspace();
  f.open();
  await f.respond(0, [f.card]);
  f.refresh();
  const refreshed = f.content.justVoxelRefreshServers();
  assert.equal(f.requests.length, 2);
  await f.respond(1, [f.card]);
  assert.equal(f.requests.length, 3);
  await f.respond(2, [f.card]);
  await refreshed;
});

test('Authenticated restoration retries a marked inventory failure after five seconds without flickering', async () => {
  const f = inventoryWorkspace({restore: true, pendingAuth: true});
  assert.equal(f.requests.length, 0);
  f.authenticate();
  await f.respond(0, [f.marker]);
  const warning = f.content.querySelector(f.marker);
  const toolbar = f.slot.children[0];
  const writes = f.content.writes;
  const notifications = f.notifications.length;
  assert.ok(warning);
  assert.equal(f.initializations.length, 0);
  assert.equal(f.timers.size, 1);
  await f.advance(4999);
  assert.equal(f.requests.length, 1);
  const retry = f.advance(1);
  assert.equal(f.requests.length, 2);
  f.refresh();
  assert.equal(f.requests.length, 2);
  await f.respond(1, [f.marker]);
  await retry;
  assert.equal(f.content.writes, writes);
  assert.equal(f.notifications.length, notifications);
  assert.equal(f.content.querySelector(f.marker), warning);
  assert.equal(f.slot.children[0], toolbar);
  assert.equal(f.timers.size, 1);

  f.refresh();
  f.refresh();
  assert.equal(f.requests.length, 3);
  assert.equal(f.timers.size, 0);
  await f.respond(2, [f.card, '[data-server-configuration-warning]']);
  assert.ok(f.content.querySelector(f.card));
  assert.equal(f.content.querySelector(f.marker), null);
  assert.notEqual(f.slot.children[0], toolbar);
  await f.advance(10000);
  assert.equal(f.requests.length, 3);
});

test('HTTP and network failures remove stale controls, preserve the warning, and recover to empty inventory', async () => {
  const f = inventoryWorkspace();
  f.open();
  await f.respond(0, [f.card]);
  f.refresh();
  await f.respond(1, [], {ok: false, status: 503});
  assert.equal(f.content.querySelector(f.card), null);
  assert.equal(f.slot.children.length, 0);
  const warning = f.state.textContent;
  const writes = f.content.writes;
  assert.ok(warning);
  const retry = f.advance(5000);
  await f.reject(2);
  await retry;
  assert.equal(f.state.textContent, warning);
  assert.equal(f.content.writes, writes);
  const recovery = f.advance(5000);
  await f.respond(3);
  await recovery;
  assert.equal(f.state.textContent, '');
  assert.equal(f.content.querySelector(f.card), null);
  assert.equal(f.slot.children.length, 1);
  assert.equal(f.timers.size, 0);
});

test('Closure cancels retries and discards outdated responses after reopening', async () => {
  const f = inventoryWorkspace();
  f.open();
  await f.respond(0, [f.marker]);
  f.close();
  assert.equal(f.timers.size, 0);
  await f.advance(5000);
  assert.equal(f.requests.length, 1);

  f.open();
  let finishBody;
  await f.respond(1, [], {text: () => new Promise(resolve => { finishBody = resolve; })});
  f.close();
  assert.equal(f.requests[1].signal.aborted, true);
  f.open();
  await f.respond(2, [f.card]);
  const writes = f.content.writes;
  finishBody([f.marker]);
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(f.content.writes, writes);
  assert.ok(f.content.querySelector(f.card));
  assert.equal(f.timers.size, 0);

  f.refresh();
  f.close();
  const closedWrites = f.content.writes;
  await f.respond(3, [f.card]);
  assert.equal(f.content.writes, closedWrites);
  assert.equal(f.timers.size, 0);
});

test('A queued native close event does not clear a reopened workspace or abort its request', async () => {
  const f = inventoryWorkspace({deferClose: true});
  f.open();
  f.close();
  f.open();
  f.deliverClose();
  assert.equal(f.requests.length, 2);
  assert.equal(f.requests[0].signal.aborted, true);
  assert.equal(f.requests[1].signal.aborted, false);
  await f.respond(0, [f.marker]);
  await f.respond(1, [f.card]);
  assert.ok(f.content.querySelector(f.card));
  assert.equal(f.timers.size, 0);
});

test('Authorization refusals and login redirects stop recovery without scheduling another request', async () => {
  for (const response of [
    {ok: false, status: 401},
    {ok: false, status: 403},
    {ok: false, status: 0, type: 'opaqueredirect'},
    {ok: true, status: 200, redirected: true, url: 'https://example.test/login'},
  ]) {
    const f = inventoryWorkspace();
    f.open();
    await f.respond(0, [f.marker]);
    const retry = f.advance(5000);
    await f.respond(1, [], response);
    await retry;
    assert.equal(f.timers.size, 0);
    await f.advance(5000);
    assert.equal(f.requests.length, 2);
  }
});

test('Discover capacity uses workspace geometry and retains resize pagination reset', () => {
  const app = readFileSync(`${root}static/app.js`, 'utf8');
  const start = app.indexOf('  const discoverCapacity =');
  const end = app.indexOf('  const updateCapacity =', start);
  for (const [columns, rows, expected] of [[1, 2, 2], [2, 3, 6], [4, 4, 16], [5, 4, 20], [5, 6, 30], [12, 12, 144]]) {
    const results = {};
    const workspaceBody = {clientWidth: columns * 300, clientHeight: rows * 144 + (rows - 1) * 8 + 16 + 40 + 44 + 16};
    const context = vm.createContext({
      results, workspaceBody, pageLimit: 8,
      form: {getBoundingClientRect: () => ({height: 40})},
      pagination: {getBoundingClientRect: () => ({height: 44})},
      getComputedStyle: node => node === results
        ? {gridTemplateColumns: Array(columns).fill('300px').join(' '), gridAutoRows: '144px', rowGap: '8px'}
        : {paddingTop: '8px', paddingBottom: '8px', rowGap: '8px'},
    });
    vm.runInContext(app.slice(start, end) + '\nglobalThis.capacity = discoverCapacity;', context);
    assert.equal(context.capacity(), expected);
  }
  const observer = '  capacityObserver.observe(workspaceBody);';
  const capacity = app.slice(start, app.indexOf(observer, end) + observer.length);
  assert.ok(capacity.includes(observer));
  assert.match(capacity, /new ResizeObserver/);
  assert.match(capacity, /if \(newLimit === pageLimit\) return;/);
  assert.match(capacity, /pageLimit = newLimit;\s*resetCursors\(\);\s*if \(reload && searchTimer === null\) load\(\)/);
  const css = readFileSync(`${root}static/app.css`, 'utf8');
  for (const selector of ['.plugins-search', '.plugins-results', '.plugins-pagination']) {
    const start = css.indexOf(selector + '{');
    assert.doesNotMatch(css.slice(start, css.indexOf('}', start)), /1080px/);
  }
  for (const columns of [4, 5]) assert.ok(css.includes(`.plugins-results{grid-template-columns:repeat(${columns},minmax(0,1fr))}`));
  assert.match(css, /\.plugins-results\{grid-template-columns:repeat\(auto-fill,/);
});

for (const workspace of ['minecraft', 'backups', 'version', 'plugins']) {
  test(`${workspace} card menu selects in place through the shared helper and existing launcher`, () => {
    const f = cardHarness();
    const link = f.links.find(link => link.dataset.serverWorkspace === workspace);
    const event = f.fire(link, 'click');
    assert.equal(event.defaultPrevented, true);
    assert.equal(f.menu.open, false);
    assert.deepEqual(f.selections, [[ids[1], workspace]]);
    assert.deepEqual(f.launches, [`[data-${workspace}-open]`]);
    assert.equal(f.dashboard.dataset.selectedMinecraftId, workspace === 'minecraft' ? ids[1] : ids[0]);
    assert.equal(new URL(f.location.href).searchParams.get('workspace'), workspace);
    assert.equal(new URL(f.location.href).searchParams.has('operation'), false);
    for (const dropdown of f.dropdowns) assert.equal(dropdown.value, dropdown.workspace === workspace ? ids[1] : ids[0]);
    assert.equal(f.context.justVoxelSelectionGeneration[workspace], 1);
    assert.equal(f.selectionEvents.length, 1);
    assert.equal(f.selectionEvents[0].detail.workspace, workspace);
    f.menu.open = true;
    f.fire(link, 'click');
    assert.equal(f.launches.length, 2);
    assert.equal(f.context.justVoxelSelectionGeneration[workspace], 1, 'same selection must not fabricate a server change');
    assert.equal(f.selectionEvents.length, 1);
    assert.equal(f.selectionEvents[0].detail.workspace, workspace);
    assert.equal(link.href, `/?workspace=${workspace}&server=${ids[1]}`);
    for (const fields of [{ctrlKey:true}, {metaKey:true}, {shiftKey:true}, {altKey:true}, {button:1}, {button:2}]) {
      f.menu.open = true;
      assert.equal(f.fire(link, 'click', fields).defaultPrevented, false);
      assert.equal(f.launches.length, 2);
      assert.equal(f.selections.length, 2);
    }
  });
}

test('workspace links retain browser fallback when helper or launcher is unavailable', () => {
  for (const options of [{helperAvailable:false}, {launcherAvailable:false}]) {
    const f = cardHarness(options);
    for (const link of f.links) assert.equal(f.fire(link, 'click').defaultPrevented, false);
    assert.equal(f.launches.length, 0);
    assert.equal(f.selections.length, 0);
  }
  assert.doesNotMatch(source, /location\.(?:reload|assign)|location\.href\s*=/);
});

test('menu markup retains immutable hrefs and opens only the guide in a new tab', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  for (const workspace of ['minecraft', 'backups', 'version', 'plugins']) {
    assert.ok(template.includes(`href="/?workspace=${workspace}&amp;server={{.ContextID}}" data-server-workspace="${workspace}"`));
  }
  const guide = template.match(/<a[^>]*href="\/minecraft\/how-to-connect\?server={{\.ContextID}}"[^>]*>/)[0];
  assert.match(guide, /target="_blank" rel="noopener"/);
  assert.doesNotMatch(guide, /data-server-workspace/);
  const f = cardHarness();
  assert.equal(f.fire(f.guide, 'click').defaultPrevented, false);
  assert.equal(f.selections.length, 0);
  // The popover delegates normal guide activation solely to closing the menu.
  f.fire(f.menu.querySelector('[popover]'), 'click', {target: {closest: () => f.guide}});
  assert.equal(f.menu.open, false);
  assert.equal(f.launches.length, 0);
});

test('invitation closes outside its rectangle, keeps internal clicks and copy open, and cleans up', async () => {
  const invitation = 'Join my Minecraft Kids Creative on JustVoxel\n\nLocal connection IPv4\nJava: 192.0.2.10:25568';
  const f = cardHarness({responses: Array.from({length: 6}, () => ({name:'Kids Creative', invitation}))});
  f.fire(f.invite, 'click'); await f.settle();
  assert.equal(f.menu.open, false);
  assert.equal(f.selections.length, 0);
  const dialog = f.dialogs[0];
  const text = dialog.querySelector('textarea');
  const buttons = dialog.querySelectorAll('button');
  const close = buttons.find(node => node.textContent === 'Close');
  const copy = buttons.find(node => node.textContent === 'Copy invitation');
  for (const target of [dialog, text, copy, dialog.children[0]]) {
    f.fire(dialog, 'click', {target, clientX:101, clientY:101});
    assert.equal(dialog.open, true, 'inside padding and contents stay open');
  }
  f.fire(copy, 'click'); await f.settle();
  assert.deepEqual(f.copied, [invitation]);
  assert.equal(dialog.open, true);
  f.fire(close, 'click');
  assert.equal(dialog.open, false);
  assert.equal(dialog.removed, true);
  for (const point of [{clientX:99,clientY:200}, {clientX:501,clientY:200}, {clientX:200,clientY:99}, {clientX:200,clientY:501}]) {
    f.fire(f.invite, 'click'); await f.settle();
    const popup = f.dialogs.at(-1);
    f.fire(popup, 'pointerdown', {...point, isPrimary: true, pointerId: 1});
    f.fire(popup, 'pointerup', {...point, isPrimary: true, pointerId: 1});
    f.fire(popup, 'click', point);
    assert.equal(popup.open, false);
    assert.equal(popup.removed, true);
  }
  f.fire(f.invite, 'click'); await f.settle();
  const popup = f.dialogs.at(-1);
  assert.equal(popup.pressEscape().defaultPrevented, true);
  assert.equal(popup.open, false);
  assert.equal(popup.removed, true);
  assert.doesNotMatch(source, /document\.addEventListener\(['"]click/);
});

for (const runningChecked of [false, true]) {
  for (const failed of [false, true]) {
    test(`card shows ${runningChecked ? 'Stopping' : 'Starting'} until authoritative refresh, failure=${failed}`, async () => {
      let resolve;
      const f = cardHarness({runningChecked, responses: [() => new Promise(done => { resolve = done; })]});
      f.running.checked = !runningChecked;
      f.fire(f.running, 'change');
      assert.equal(f.status.textContent, runningChecked ? 'Stopping' : 'Starting');
      assert.equal(f.status.className, 'minecraft-server-state warning');
      assert.equal(f.running.checked, runningChecked);
      assert.equal(f.running.disabled, true);
      assert.equal(f.refreshes(), 0);
      resolve(failed ? {error: 'Lifecycle refused.'} : {ok: true});
      await f.settle();
      assert.equal(f.refreshes(), 1);
      assert.equal(f.status.textContent, runningChecked ? 'Running' : 'Stopped');
      if (failed) assert.equal(f.feedback.textContent, 'Lifecycle refused.');
    });
  }
}

test('card metrics keep equal tracks and center exact Bedrock port labels and values', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const css = readFileSync(`${root}static/minecraft-servers.css`, 'utf8');
  assert.match(template, /<span>{{if \.NetworkMember}}Bedrock via Network{{else}}Bedrock port{{end}}<\/span>/);
  assert.match(css, /\.minecraft-server-metrics \{[^}]*grid-template-columns: repeat\(3,minmax\(0,1fr\)\)/);
  assert.match(css, /\.minecraft-server-metrics>div \{[^}]*text-align: center/);
  assert.match(css, /repeat\(auto-fill,minmax\(min\(100%,420px\),420px\)\)/);
  assert.doesNotMatch(css, /380px/);
  for (const query of ['@media (max-width: 700px)', '@container (max-width: 600px)']) {
    assert.ok(css.includes(query + ' { .minecraft-server-inventory .minecraft-server-entries { grid-template-columns: min(100%,420px); } }'));
  }
});

test('Minecraft menu scopes a full separator before the success/danger action group', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const css = readFileSync(`${root}static/minecraft-servers.css`, 'utf8');
  const menu = template.slice(template.indexOf('class="storage-action-menu-popover'), template.indexOf('</details>'));
  let previous = -1;
  for (const token of ['>Settings<', '>Backups<', '>Update<', '>Plugins &amp; Mods<', '>Invite friends<', '>How to connect<', 'data-server-port-forwarding', '<hr>', '>Stop<', '>Restart<', '>Delete server<']) {
    const index = menu.indexOf(token);
    assert.ok(index > previous, token); previous = index;
  }
  const actionGroup = menu.slice(menu.indexOf('<hr>')).split('\n').map(line => line.trim()).filter(Boolean);
  assert.deepEqual(actionGroup.slice(0, 3), [
    '<hr>',
    '<button type="button" data-server-recovery-stop{{if not (and .RecoveryStop .CanStart)}} hidden{{end}}>Stop</button>',
    '<button type="button" data-server-restart{{if not .CanRestart}} hidden{{end}}>Restart</button>',
  ]);
  assert.match(css, /\.minecraft-server-more \.minecraft-server-more-items>hr \{[^}]*width: 100%;[^}]*height: 0;[^}]*border: 0;[^}]*border-top: 1px solid var\(--jv-border\)/);
  for (const [action, color] of [['restart', 'success'], ['delete', 'error']]) {
    assert.match(css, new RegExp(`\\.minecraft-server-more \\.minecraft-server-more-items>\\[data-server-${action}\\]\\s*\\{[^}]*\\bcolor:\\s*var\\(--jv-${color}\\);[^}]*\\}`));
  }
  assert.match(css, /\.minecraft-server-more \.minecraft-server-more-items \{[^}]*box-shadow: none/);
});

test('card software icon is small, proportional and precedes the existing text', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  const css = readFileSync(`${root}static/minecraft-servers.css`, 'utf8');
  assert.match(template, /{{if \.SoftwareIcon}}<img class="minecraft-server-software-icon" src="{{\.SoftwareIcon}}" alt="">{{end}}<span>{{\.Software}} · {{\.Version}}<\/span>/);
  assert.match(css, /\.minecraft-server-software-icon \{[^}]*width: 1\.1rem; height: 1\.1rem; object-fit: contain; flex: none; align-self: center;/);
  assert.match(css, /\.minecraft-server-software-row>p \{[^}]*align-items: baseline/);
});

test('Migration is scoped per server and the global Import launcher is removed', () => {
  const template = readFileSync(`${root}templates/minecraft_servers.html`, 'utf8');
  assert.match(template, /href="\/\?workspace=migration&amp;server={{\.ContextID}}" data-server-workspace="migration">Migration<\/a>/);
  assert.doesNotMatch(template + source, /data-server-import|const importLink/);
});

// Deterministic clock/network fixture; no real polling timers or browser storage.
function liveMemoryHarness(states = ['Running', 'Running', 'Stopped', 'Starting']) {
  const list = {isConnected: true};
  const cards = states.map((state, index) => {
    const card = new Element('card', {serverId: ids[index] || 'jv-start01', serverName: 'Test Server', serverConfigured: 'true'});
    const status = card.appendChild(new Element('.minecraft-server-state'));
    status.textContent = state;
    card.appendChild(new Element('[data-server-running]'));
    const menu = card.appendChild(new Element('details')); menu.open = true;
    const boot = card.appendChild(new Element('[data-server-boot]')); boot.checked = true;
    const tile = card.appendChild(new Element('[data-server-ram]', {serverState: state.toLowerCase()}));
    tile.appendChild(new Element('[data-server-ram-value]'));
    const graph = tile.appendChild(new Element('[data-server-ram-graph]'));
    graph.replaceChildren = () => { graph.children = []; };
    return card;
  });
  const calls = [], intervals = [], cleared = [], responses = [];
  let now = 0;
  const context = vm.createContext({
    Date: {now: () => now},
    document: {createElementNS(namespace, tag) {
      assert.equal(namespace, 'http://www.w3.org/2000/svg');
      assert.equal(tag, 'polyline');
      const node = new Element(tag); node.attributes = {};
      node.setAttribute = (name, value) => { node.attributes[name] = value; };
      return node;
    }},
    fetch: async (url, options) => {
      calls.push({url, options});
      const next = responses.shift() ?? [];
      if (next instanceof Error) throw next;
      if (typeof next === 'function') return next();
      return {ok: true, redirected: false, json: async () => next};
    },
    setInterval(callback, delay) { intervals.push({callback, delay}); return intervals.length; },
    clearInterval: id => cleared.push(id),
    list, cards: () => cards,
  });
  const start = source.indexOf('  const cardOperations =');
  const end = source.indexOf('  function initializeCard(', start);
  vm.runInContext(source.slice(start, end) + '\nglobalThis.initialize = () => initializeLiveMemory(list, cards);', context);
  const settle = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
  return {
    list, cards, calls, intervals, cleared, responses, settle,
    start: () => context.initialize(),
    async tick() { now += 2000; await intervals[0].callback(); await settle(); },
    value: index => cards[index].querySelector('[data-server-ram-value]').textContent,
    points: index => cards[index].querySelector('[data-server-ram-graph]').children[0]?.attributes.points,
  };
}

const memoryRow = (id, usage, limit = 1024 ** 3) => ({id, usage_bytes: usage, limit_bytes: limit});

test('one immediate authenticated RAM read serves all cards, then one 2000 ms timer', async () => {
  const f = liveMemoryHarness();
  const rows = [memoryRow(ids[0], 768 * 1024 ** 2), memoryRow(ids[1], 2.34 * 1024 ** 3), memoryRow(ids[2], 123), memoryRow('jv-start01', 256 * 1024 ** 2)];
  f.responses.push(rows); f.start();
  assert.equal(f.calls.length, 1, 'first read is immediate');
  await f.settle();
  assert.equal(f.intervals.length, 1);
  assert.equal(f.intervals[0].delay, 2000);
  assert.equal(f.calls[0].url, '/api/minecraft/servers/live-memory');
  assert.equal(f.calls[0].options.credentials, 'same-origin');
  assert.equal(f.calls[0].options.cache, 'no-store');
  assert.deepEqual(f.cards.map((_, index) => f.value(index)), ['768 MB', '2.34 GB', '---', '256 MB']);
  assert.equal(f.points(0), undefined, 'one point cannot draw a trend');
  f.responses.push(rows); await f.tick();
  assert.equal(f.calls.length, 2);
  assert.equal(f.points(2), undefined, 'stopped rows never add even a zero sample');
  assert.ok(f.points(3), 'transitional state may have live RAM');
  assert.equal(f.points(0), '112,3 116,3');
  assert.equal(f.points(1), '112,0 116,0', 'geometry clamps; displayed usage is measured');
  f.cards[2].querySelector('[data-server-ram]').dataset.serverState = 'running';
  f.responses.push(rows); await f.tick();
  assert.equal(f.points(2), undefined, 'stopped history must be empty when a new live run begins');
});

test('RAM history caps at 30 samples and scales against the container limit', async () => {
  const f = liveMemoryHarness(['Running']);
  const row = usage => [memoryRow(ids[0], usage, 100)];
  f.responses.push(row(50)); f.start(); await f.settle();
  for (let i = 0; i < 34; i++) { f.responses.push(row(25)); await f.tick(); }
  const points = f.points(0).split(' ');
  assert.equal(points.length, 30);
  assert.equal(points[0], '0,9');
  assert.equal(points.at(-1), '116,9');
  assert.equal(f.intervals.length, 1);
  assert.equal(f.calls.length, 35);
});

test('missing, invalid or failed RAM reads clear stale graphs without inventing zero', async () => {
  const f = liveMemoryHarness(['Running', 'Stopped', 'Stopping', 'Failed', 'Recovery required']);
  const rows = f.cards.map(card => memoryRow(card.dataset.serverId, 1024 ** 3));
  f.responses.push(rows); f.start(); await f.settle();
  f.responses.push(rows); await f.tick();
  assert.ok(f.points(0));
  for (const response of [[], new Error('offline'), [memoryRow(ids[0], -1)], [memoryRow(ids[0], NaN)], [memoryRow(ids[0], Infinity)], [memoryRow(ids[0], '12')]]) {
    f.responses.push(response); await f.tick();
    assert.deepEqual(f.cards.map((_, index) => f.value(index)), ['Unavailable', '---', 'Unavailable', 'Unavailable', 'Unavailable']);
    for (let i = 0; i < f.cards.length; i++) assert.equal(f.points(i), undefined);
  }
  f.responses.push(rows); await f.tick();
  assert.equal(f.points(0), undefined, 'no fabricated points survived a missing sample');
  assert.equal(f.points(1), undefined);
});

test('valid usage without a valid limit has no invented graph scale', async () => {
  const f = liveMemoryHarness(['Running']);
  f.start(); await f.settle();
  for (const limit of [undefined, null, 0, -1, NaN, Infinity, '1024']) {
    for (let i = 0; i < 2; i++) {
      f.responses.push([{id: ids[0], usage_bytes: 1024 ** 3, limit_bytes: limit}]); await f.tick();
      assert.equal(f.value(0), '1.00 GB');
      assert.equal(f.points(0), undefined);
    }
  }
});

test('disconnection stops the shared timer and outstanding reads never update removed cards', async () => {
  const f = liveMemoryHarness(['Running']);
  let resolve;
  f.responses.push(() => new Promise(done => { resolve = done; }));
  f.start(); await f.tick();
  assert.equal(f.calls.length, 1, 'pending read does not overlap');
  f.list.isConnected = false; await f.tick();
  assert.ok(f.cleared.includes(1));
  resolve({ok: true, json: async () => [memoryRow(ids[0], 100)]});
  await f.settle();
  assert.equal(f.value(0), undefined);
  assert.equal(f.points(0), undefined);
  assert.equal(f.calls.length, 1);
  const replacement = liveMemoryHarness(['Running']);
  replacement.start(); await replacement.settle();
  assert.equal(replacement.calls.length, 1);
  assert.equal(replacement.intervals.length, 1);
});

const stateRow = (id, state, state_class, running, can_switch, card_health, fields = {}) => ({
  id, state, state_class, running, can_switch, card_health,
  runtime_state: state.toLowerCase(), can_start: state === 'Stopped' || state === 'Failed',
  can_restart: state === 'Running', recovery_stop: ['Starting', 'Restart pending', 'Failed'].includes(state),
  ...fields,
});

test('a restart-loop warning toggles the header shortcut and opens the exact server journal', async () => {
  const healthy = stateRow(ids[1], 'Running', 'success', true, true, 'success');
  const loop = stateRow(ids[1], 'Restart loop', 'warning', true, true, 'warning',
    {runtime_state: 'running', runtime_loop: true});
  const f = cardHarness({runningChecked: true, liveResponses: [[healthy], [loop], [healthy]]});
  f.startLive();
  await f.settle();
  assert.equal(f.runtimeLogs.hidden, true);
  await f.poll();
  assert.equal(f.status.textContent, 'Restart loop');
  assert.equal(f.status.className, 'minecraft-server-state warning');
  assert.equal(f.runtimeLogs.hidden, false);
  assert.equal(f.fire(f.runtimeLogs, 'click').defaultPrevented, true);
  assert.deepEqual(f.runtimeSelections, [ids[1]]);
  await f.poll();
  assert.equal(f.status.textContent, 'Running');
  assert.equal(f.runtimeLogs.hidden, true);
});

for (const [display, runtimeState] of [['Starting', 'starting'], ['Restart pending', 'restart_pending']]) {
  test(`an open Network server card offers reviewed Stop when it enters ${display}`, async () => {
    const startup = stateRow(ids[1], display, 'warning', true, true, 'warning', {runtime_state: runtimeState});
    const healthy = stateRow(ids[1], 'Running', 'success', true, true, 'success');
    let finishStop, finishPoll;
    const f = cardHarness({
      member: true, runningChecked: true,
      liveResponses: [[healthy], [startup], () => new Promise(resolve => { finishPoll = resolve; }), [healthy]],
      responses: [() => new Promise(resolve => { finishStop = resolve; })],
    });
    f.startLive();
    await f.settle();
    assert.equal(f.runningLabel.textContent, 'Server running');
    await f.poll();
    assert.equal(f.status.textContent, display);
    assert.equal(f.running.checked, true);
    assert.equal(f.running.disabled, false);
    assert.equal(f.runningLabel.textContent, 'Stop');
    assert.equal(f.running.ariaLabel, 'Stop');
    assert.equal(Object.hasOwn(f.running.dataset, 'recoveryStop'), true);
    assert.equal(f.restart.hidden, true);

    const poll = f.poll();
    f.running.checked = false;
    f.fire(f.running, 'change');
    assert.equal(f.running.disabled, true);
    assert.equal(f.status.textContent, 'Stopping');
    assert.equal(f.calls.length, 1);
    assert.equal(f.calls[0].url, '/api/minecraft/servers/lifecycle?server=jv-kids001');
    assert.equal(f.calls[0].body.get('review_stop'), 'yes');
    assert.equal(f.calls[0].body.get('action'), 'stop');
    assert.equal(f.calls[0].body.has('stop_confirmation'), false);
    finishPoll([healthy]);
    await poll;
    assert.equal(f.status.textContent, 'Stopping');
    assert.equal(f.running.disabled, true);
    assert.equal(Object.hasOwn(f.running.dataset, 'recoveryStop'), true);
    finishStop({ok: true, id: ids[1], action: 'stop'});
    await f.settle();

    await f.poll();
    assert.equal(f.status.textContent, 'Running');
    assert.equal(f.runningLabel.textContent, 'Server running');
    assert.equal(f.running.ariaLabel, 'Server running for Kids Creative');
    assert.equal(Object.hasOwn(f.running.dataset, 'recoveryStop'), false);
    assert.equal(f.restart.hidden, false);
    f.running.checked = false;
    f.fire(f.running, 'change');
    await f.settle();
    assert.equal(f.running.checked, true);
    assert.equal(f.calls.length, 1, 'healthy Network server refused an ordinary Stop');
  });
}

test('live runtime evidence cannot enable controls for a card with unverified configuration', async () => {
  const f = liveMemoryHarness(['Stopped']);
  const card = f.cards[0];
  card.dataset.serverConfigured = 'false';
  f.responses.push([stateRow(ids[0], 'Starting', 'warning', true, true, 'warning')]);
  f.start();
  await f.settle();
  const running = card.querySelector('[data-server-running]');
  assert.equal(running.disabled, true);
  assert.equal(Object.hasOwn(running.dataset, 'recoveryStop'), false);
});

for (const transition of [
  ['Starting', stateRow(ids[0], 'Running', 'success', true, true, 'success'), 'Unavailable'],
  ['Stopping', stateRow(ids[0], 'Stopped', 'error', false, true, 'neutral'), '---'],
  ['Running', stateRow(ids[0], 'Failed', 'error', false, false, 'error'), 'Unavailable'],
  ['Stopped', stateRow(ids[0], 'Starting', 'warning', true, true, 'warning'), 'Unavailable'],
  ['Stopped', stateRow(ids[0], 'Restart pending', 'warning', true, true, 'warning', {runtime_state: 'restart_pending'}), 'Unavailable'],
]) {
  test(`live lifecycle updates ${transition[0]} -> ${transition[1].state} in place without RAM`, async () => {
    const [initial, row, ram] = transition;
    const f = liveMemoryHarness([initial]);
    const card = f.cards[0];
    const status = card.querySelector('.minecraft-server-state');
    const running = card.querySelector('[data-server-running]');
    const tile = card.querySelector('[data-server-ram]');
    f.start(); await f.settle();
    f.responses.push([row]); await f.tick();
    assert.equal(f.cards[0], card);
    assert.equal(card.querySelector('.minecraft-server-state'), status);
    assert.equal(status.textContent, row.state);
    assert.equal(card.classList.contains(`minecraft-server-health-${row.card_health}`), true);
    assert.equal(['success', 'neutral', 'warning', 'error'].filter(health => card.classList.contains(`minecraft-server-health-${health}`)).length, 1);
    assert.equal(status.className, `minecraft-server-state ${row.state_class}`);
    assert.equal(running.checked, row.running);
    assert.equal(running.disabled, !row.can_switch);
    assert.equal(Object.hasOwn(running.dataset, 'recoveryStop'), row.recovery_stop);
    assert.equal(tile.dataset.serverState, row.runtime_state);
    assert.equal(f.value(0), ram);
    assert.equal(f.points(0), undefined);
    assert.equal(card.querySelector('details').open, true);
    assert.equal(card.querySelector('[data-server-boot]').checked, true);
    assert.equal(f.intervals.length, 1);
    assert.equal(f.calls.length, 2);
  });
}

test('live lifecycle and RAM share one response and preserve graph history across Starting -> Running', async () => {
  const f = liveMemoryHarness(['Stopped']);
  const row = (state, stateClass, usage) => [{
    ...stateRow(ids[0], state, stateClass, true, true, stateClass),
    ...memoryRow(ids[0], usage, 100),
  }];
  f.responses.push(row('Starting', 'warning', 25)); f.start(); await f.settle();
  assert.equal(f.value(0), '0 MB');
  f.responses.push(row('Running', 'success', 50)); await f.tick();
  assert.equal(f.points(0), '112,9 116,6');
  f.responses.push([stateRow(ids[0], 'Stopped', 'error', false, true, 'neutral')]); await f.tick();
  assert.equal(f.value(0), '---');
  assert.equal(f.points(0), undefined);
  f.responses.push(row('Running', 'success', 50)); await f.tick();
  assert.equal(f.points(0), undefined, 'stopped history is cleared');
});

test('memory-only rows and poll failures never infer or overwrite lifecycle state', async () => {
  const f = liveMemoryHarness(['Starting']);
  f.responses.push([stateRow(ids[0], 'Running', 'success', true, true, 'success')]);
  f.start(); await f.settle();
  for (const response of [[memoryRow(ids[0], 100)], [], new Error('offline'), [stateRow('jv-other01', 'Stopped', 'error', false, true)]]) {
    f.responses.push(response); await f.tick();
    assert.equal(f.cards[0].querySelector('.minecraft-server-state').textContent, 'Running');
    assert.equal(f.cards[0].querySelector('[data-server-running]').checked, true);
    assert.equal(f.cards[0].querySelector('[data-server-ram]').dataset.serverState, 'running');
  }
});

test('periodic live polling retains exactly one 2000 ms interval and never refreshes cards or workspace', () => {
  assert.equal((source.match(/setInterval\s*\(/g) || []).length, 1);
  const start = source.indexOf('  function initializeLiveMemory(');
  const end = source.indexOf('  function initializeCard(', start);
  const poll = source.slice(start, end);
  assert.match(poll, /setInterval\(poll, 2000\)/);
  assert.doesNotMatch(poll, /setTimeout|justVoxelRefreshServers|innerHTML|outerHTML|location\./);
  const app = readFileSync(`${root}static/app.js`, 'utf8');
  assert.ok(app.includes('minecraftServersDialog.querySelector("[data-minecraft-servers-refresh]").addEventListener("click", load)'));
});

test('Minecraft overflow menu uses Update with the existing version destination and uniform scoped typography',()=>{
 const template=readFileSync(`${root}templates/minecraft_servers.html`,'utf8');
 assert.match(template, /href="\/\?workspace=version&amp;server={{\.ContextID}}" data-server-workspace="version">Update<\/a>/);
 const menu=template.slice(template.indexOf('class="storage-action-menu-popover'),template.indexOf('</details>'));
 assert.doesNotMatch(menu,/>Version</);
 const css=readFileSync(`${root}static/app.css`,'utf8');
 const rule=css.match(/\.minecraft-server-inventory \.minecraft-server-more \.minecraft-server-more-items :is\(button,a\) \{([^}]+)\}/)[1];
 for(const declaration of ['font-family: inherit','font-size: .88rem','font-weight: 600','line-height: 1.3']) assert.ok(rule.includes(declaration));
 assert.doesNotMatch(rule,/(^|;)\s*(padding|width|height|background|color)\s*:/);
 const menuCSS=readFileSync(`${root}static/minecraft-servers.css`,'utf8');
 for(const [action,color] of [['restart','success'],['delete','error']]) {
  const semantic=menuCSS.match(new RegExp('\\.minecraft-server-more \\.minecraft-server-more-items>\\[data-server-'+action+'\\] \\{([^}]+)\\}'))[1];
  assert.ok(semantic.includes(`color: var(--jv-${color})`));
 }
 const storage=readFileSync(`${root}static/storage-browser.css`,'utf8');
 const shared=storage.match(/\.storage-action-menu-popover :is\(button,a\)\{([^}]+)\}/)[1];
 assert.ok(shared.includes('font-size:.82rem'));assert.ok(shared.includes('font-weight:650'));
});


test('Network running OFF restores ON, warns in yellow and sends no Stop', async () => {
  const f = cardHarness({member: true, runningChecked: true});
  f.running.checked = false;
  f.fire(f.running, 'change');
  await f.settle();
  assert.equal(f.running.checked, true);
  assert.equal(f.calls.length, 0);
  assert.equal(f.refreshes(), 0);
  assert.equal(f.feedback.className, 'notice warning workspace-notification');
  assert.equal(f.feedback.dataset.notification, undefined);
  assert.equal(f.feedback.hidden, false);
  assert.equal(f.feedback.textContent, 'Managed by Minecraft Network. Remove this server from Network or disable Minecraft Network before stopping it.');
  const css = readFileSync(`${root}static/minecraft-servers.css`, 'utf8');
  assert.match(css, /\[data-server-feedback\]\.notice\.warning[^}]*var\(--jv-warning\)/);
});

test('standalone Stop, stopped member Start, and member Restart retain mutations', async () => {
  for (const [member, runningChecked, action] of [[false, true, 'stop'], [true, false, 'start'], [true, true, 'restart']]) {
    const f = cardHarness({member, runningChecked});
    if (action === 'restart') f.fire(f.restart, 'click');
    else {
      f.running.checked = !runningChecked;
      f.fire(f.running, 'change');
    }
    await f.settle();
    assert.equal(f.calls.length, 1);
    const {url, body} = f.calls[0];
    if (action === 'restart') assert.ok(url.includes('/restart?server=' + ids[1]));
    else assert.equal(body.get('action'), action);
    assert.equal(body.get('csrf'), 'csrf-token');
    assert.equal(f.feedback.classList.contains('warning'), false);
  }
});


test('Network informational warning does not change backend error treatment', async () => {
  const f = cardHarness({member: true, runningChecked: true, responses: [{error: 'Restart could not be completed.'}]});
  f.running.checked = false;
  f.fire(f.running, 'change');
  assert.equal(f.feedback.className, 'notice warning workspace-notification');
  assert.equal(f.feedback.dataset.notification, undefined);
  f.fire(f.restart, 'click');
  await f.settle();
  assert.equal(f.calls.length, 1);
  assert.equal(f.feedback.className, 'notice error workspace-notification');
  assert.equal(f.feedback.dataset.notification, 'error');
  assert.equal(f.feedback.textContent, 'Restart could not be completed.');
});
