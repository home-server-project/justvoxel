const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
require('./helpers/webui-i18n.cjs');

const source = path.resolve(__dirname, '../webui/internal/server');
const app = fs.readFileSync(path.join(source, 'static/app.js'), 'utf8');
const css = fs.readFileSync(path.join(source, 'static/app.css'), 'utf8');
const viewer = app.slice(app.indexOf('  const runtimeStates ='), app.indexOf('  let requestedRuntime ='));
const shared = app.slice(app.indexOf('const liveConsoleRefreshDelay ='), app.indexOf('// One explicit-open diagnostic viewer'));
const first = 'jv-ab1234', second = 'jv-cd5678';
const flush = async () => { for (let i = 0; i < 12; i++) await Promise.resolve(); };
const stamp = '2026-11-23T16:30:00Z';

class RuntimeElement {
  constructor(tag, ownerDocument) {
    this.tag = tag;
    this.tagName = tag.toUpperCase();
    this.ownerDocument = ownerDocument;
    this.children = [];
    this.attrs = {};
    this.events = {};
    this.dataset = {};
    this.style = {};
    this.className = '';
    this.text = '';
    if (tag === 'details') this.open = false;
    this.clientHeight = 100;
    this.scrollTop = 0;
    this.value = '';
  }
  get textContent() { return this.text + this.children.map(node => node.textContent).join(''); }
  set textContent(text) { this.replaceChildren(); this.text = String(text); }
  set innerHTML(_) { throw new Error('Runtime should use safe DOM nodes'); }
  get scrollHeight() { return this.tag === 'pre' ? Math.max(200, this.children.length * 48) : 200; }
  get scrollTop() { return Math.min(this.scrollHeight - this.clientHeight, this._scrollTop); }
  set scrollTop(value) { this._scrollTop = Math.max(0, Math.min(this.scrollHeight - this.clientHeight, value)); }
  get classList() {
    return {
      add: name => { this.className = [...new Set([...this.className.split(' ').filter(Boolean), name])].join(' '); },
      remove: name => { this.className = this.className.split(' ').filter(value => value !== name).join(' '); },
      contains: name => this.className.split(' ').includes(name),
    };
  }
  append(...nodes) {
    for (const node of nodes) { node.remove(); node.parent = this; this.children.push(node); }
  }
  prepend(node) { node.remove(); node.parent = this; this.children.unshift(node); }
  appendChild(node) { this.append(node); }
  replaceChildren(...nodes) {
    for (const child of this.children) child.parent = null;
    this.children = [];
    this.text = '';
    this.append(...nodes);
  }
  remove() {
    if (this.parent) this.parent.children.splice(this.parent.children.indexOf(this), 1);
    this.parent = null;
  }
  setAttribute(name, value) { this.attrs[name] = String(value); }
  removeAttribute(name) { delete this.attrs[name]; }
  addEventListener(name, handler) { this.events[name] = handler; }
  fire(name, fields = {}) {
    if (name === 'click' && this.disabled) return;
    const event = {
      target: this, defaultPrevented: false, propagationStopped: false, ...fields,
      preventDefault() { this.defaultPrevented = true; },
      stopPropagation() { this.propagationStopped = true; },
    };
    const result = this.events[name]?.(event);
    if (name !== 'keydown') return result;
    for (let parent = this.parent; parent && !event.propagationStopped; parent = parent.parent) {
      parent.events[name]?.(event);
    }
    if (!event.defaultPrevented && this.tag === 'button' && ['Enter', ' '].includes(event.key)) this.fire('click');
  }
  focus() { if (!this.disabled) this.ownerDocument.activeElement = this; }
  select() {}
  contains(node) { return this.all().includes(node); }
  matches(selector) { return selector === ':popover-open' && this.ownerDocument.openPopover === this; }
  showPopover() {
    if (!this.attrs.popover) throw new Error('Missing popover attribute');
    this.ownerDocument.openPopover?.hidePopover();
    this.ownerDocument.openPopover = this;
    this.popoverSource = this.ownerDocument.activeElement;
    this.ownerDocument.queueToggle(this);
  }
  hidePopover({restoreFocus = true} = {}) {
    if (!this.matches(':popover-open')) return;
    this.ownerDocument.openPopover = null;
    if (restoreFocus && this.contains(this.ownerDocument.activeElement)) this.popoverSource?.focus();
    this.ownerDocument.queueToggle(this);
  }
  get offsetWidth() { return 240; }
  getBoundingClientRect() {
    if (this.rect) return this.rect;
    if (this.tag === 'mark') {
      const log = this.parent.parent;
      const top = log.getBoundingClientRect().top + log.children.indexOf(this.parent) * 48 - log.scrollTop;
      return {top, bottom: top + 18};
    }
    return {top: 20, bottom: 51, left: 12, width: 220};
  }
  all() { return [this, ...this.children.flatMap(node => node.all())]; }
}

function harness(selected = first) {
  const timers = new Map(), listeners = new Map(), requests = [], copied = [], downloads = [], navigation = [];
  const pendingToggles = new Set();
  const document = {
    activeElement: null,
    openPopover: null,
    queueToggle(node) { pendingToggles.add(node); },
    createElement(tag) {
      const node = new RuntimeElement(tag, this);
      if (tag === 'a') node.click = () => { downloads.at(-1).filename = node.download; };
      return node;
    },
    createTextNode(text) {
      const node = this.createElement('#text');
      node.textContent = text;
      return node;
    },
    addEventListener(name, handler) { listeners.set(name, handler); },
    removeEventListener(name) { listeners.delete(name); },
  };
  const root = document.createElement('section');
  let timerID = 0;
  let isVisible = true;
  const context = vm.createContext({
    AbortController, URLSearchParams, Blob,
    URL: {
      createObjectURL(blob) { downloads.push(blob); return 'blob:runtime'; },
      revokeObjectURL() {},
    },
    document,
    workspaceServerSelections: {minecraft: 'jv-saved01'},
    justVoxelSelectServer() { throw new Error('Runtime must keep its own selection'); },
    navigator: {clipboard: {async writeText(text) { copied.push(text); }}},
    window: {
      innerWidth: 800,
      innerHeight: 600,
      setTimeout(handler, delay) { timers.set(++timerID, {handler, delay}); return timerID; },
      clearTimeout(id) { timers.delete(id); },
      addEventListener(name, handler) { listeners.set(name, handler); },
      removeEventListener(name) { listeners.delete(name); },
      location: {assign(url) { navigation.push(url); }},
    },
    systemHandleAuth(response) {
      if (response.status !== 401) return false;
      navigation.push('/login');
      return true;
    },
    fetch(url, options) {
      return new Promise((resolve, reject) => { requests.push({url, signal: options.signal, resolve, reject}); });
    },
    root, selected, visible: () => isVisible,
  });
  const close = vm.runInContext(shared + viewer + '\ncreateRuntimeViewer(root, selected, visible)', context);
  return {
    root, document, window: context.window, timers, listeners, requests, copied, downloads, navigation,
    selections: context.workspaceServerSelections,
    settleDOM() {
      for (const node of pendingToggles) node.fire('toggle');
      pendingToggles.clear();
    },
    outsideClick(node) {
      document.openPopover?.hidePopover({restoreFocus: false});
      node.focus();
      node.fire('click');
      this.settleDOM();
    },
    background(hidden) { context.document.hidden = hidden; listeners.get('visibilitychange')?.(); },
    close() { isVisible = false; close(); },
    element(tag) { return root.all().find(node => node.tag === tag); },
    button(label) { return root.all().find(node => node.tag === 'button' && node.textContent === label); },
    byClass(name) { return root.all().find(node => node.classList.contains(name)); },
    get selector() { return this.byClass('runtime-service-trigger'); },
    get menu() { return this.byClass('runtime-service-menu'); },
    get options() { return this.menu.all().filter(node => node.attrs.role === 'option'); },
    selectService(id) {
      this.selector.focus();
      this.selector.fire('click');
      this.options.find(node => node.dataset.serviceId === id).fire('click');
      this.settleDOM();
    },
    get messages() { return this.element('pre').textContent; },
    get marks() { return this.element('pre').all().filter(node => node.tag === 'mark'); },
    get activeMark() { return this.marks.find(node => node.classList.contains('runtime-match-active')); },
    get count() { return this.byClass('runtime-match-count').textContent; },
    nav(label) { return root.all().find(node => node.attrs['aria-label'] === label); },
    search(value) {
      const input = this.element('input');
      if (this.byClass('runtime-search').hidden) this.button('Search').fire('click');
      input.value = value;
      input.fire('input');
      return input;
    },
    async tick(delay) {
      const [key, timer] = timers.entries().next().value;
      if (delay !== undefined) assert.equal(timer.delay, delay);
      timers.delete(key);
      timer.handler();
      await flush();
    },
    async answer(payload, status = 200) {
      requests.at(-1).resolve({ok: status === 200, status, json: async () => payload});
      await flush();
    },
    async inventory(services = [
      {id: first, instance_id: first, name: 'Survival', software: 'paper'},
      {id: second, instance_id: second, name: 'Creative', software: 'bedrock'},
    ]) {
      await this.tick(0);
      assert.equal(requests.at(-1).url, '/api/system/workspace/runtime');
      await this.answer({services});
      if (timers.size) await this.tick(0);
    },
  };
}
const entry = (cursor, message) => ({cursor, message, timestamp: stamp});
function snapshot(id, entries, flags = {}) {
  return {
    timestamp: stamp, release: '1.2.3', api_version: 'v1', boot_id: 'boot-one',
    service: {id, instance_id: id, name: id === first ? 'Survival' : 'Creative', software: 'paper', state: 'restarting',
      metadata: {unit: 'minecraft-' + id + '.service', automatic_restarts: '3'}},
    journal: {entries, cursor: entries.at(-1)?.cursor, ...flags},
  };
}

test('polls only the chosen service and discards an in-flight response on selection changes', async () => {
  const h = harness(second);
  await h.inventory();
  assert.equal(h.requests.at(-1).url, '/api/system/workspace/runtime/' + second);
  h.selectService(first);
  assert.equal(h.requests.at(-1).signal.aborted, true);
  assert.equal(h.timers.size, 0, 'replacement waits for the canceled request');
  await h.answer(snapshot(second, [entry('z', 'wrong service')]));
  await h.tick(0);
  assert.equal(h.requests.at(-1).url, '/api/system/workspace/runtime/' + first);
  await h.answer(snapshot(first, [entry('a', '<script>plain text</script>')]));
  assert.match(h.messages, /<script>plain text<\/script>/);
  assert.doesNotMatch(h.messages, /wrong service/);
  await h.tick(2500);
  const request = h.requests.at(-1);
  assert.match(request.url, /\?cursor=a$/);
  h.close();
  assert.equal(request.signal.aborted, true);
  await h.answer(snapshot(first, [entry('b', 'late journal entry')]));
  assert.doesNotMatch(h.messages, /late journal entry/);
  assert.equal(h.timers.size, 0);
});

test('pause and scroll preserve the transcript; resume follows when back at the bottom', async () => {
  const h = harness();
  await h.inventory();
  await h.answer(snapshot(first, [entry('a', 'first line')]));
  const log = h.element('pre');
  assert.equal(log.scrollTop, log.scrollHeight - log.clientHeight);
  log.scrollTop = 0;
  log.fire('scroll');
  h.button('Pause').fire('click');
  assert.equal(h.timers.size, 0);
  assert.match(h.messages, /first line/);
  h.button('Resume').fire('click');
  await h.tick(0);
  await h.answer(snapshot(first, [entry('a', 'duplicate line'), entry('b', 'second line')]));
  assert.equal(log.scrollTop, 0);
  assert.match(h.messages, /second line/);
  assert.doesNotMatch(h.messages, /duplicate line/);
  log.scrollTop = 95;
  log.fire('scroll');
  await h.tick(2500);
  h.requests.at(-1).reject(new Error('temporary failure'));
  await flush();
  assert.match(h.messages, /second line/);
  assert.ok(h.root.all().some(node => node.textContent === 'Reconnecting…'));
  await h.tick(2500);
  await h.answer(snapshot(first, [entry('c', 'third line')]));
  assert.equal(log.scrollTop, log.scrollHeight - log.clientHeight);
  h.close();
});

test('search changes the view only and the complete retained report is identical for copy and download', async () => {
  const h = harness();
  await h.inventory();
  await h.answer(snapshot(first, [entry('a', 'startup'), entry('b', 'shutdown')], {gap: true, limited: true}));
  await h.button('Copy').fire('click');
  h.search('startup');
  assert.match(h.messages, /startup/);
  assert.match(h.messages, /shutdown/);
  assert.equal(h.activeMark.textContent, 'startup');
  await h.button('Copy').fire('click');
  h.button('Download').fire('click');
  assert.equal(h.downloads[0].filename, 'justvoxel-runtime.txt');
  assert.equal(await h.downloads[0].text(), h.copied[0]);
  assert.equal(h.copied[1], h.copied[0]);
  assert.match(h.copied[0], /UTC.*2026-11-23T16:30/);
  assert.match(h.copied[0], /Minecraft|Survival/);
  assert.match(h.copied[0], /minecraft-jv-ab1234\.service/);
  assert.match(h.copied[0], /startup[\s\S]*shutdown/);
  assert.match(h.copied[0], /Some journal entries are no longer available/);
  assert.match(h.copied[0], /The journal is limited/);
  assert.doesNotMatch(h.copied[0], /<mark\b|1 \/ 1|Match 1 of 1/);
  h.close();
});

test('disabled Velocity keeps a neutral badge, native details, and a copyable journal', async () => {
  const h = harness('velocity');
  await h.inventory([{id: 'velocity'}]);
  assert.equal(h.requests.at(-1).url, '/api/system/workspace/runtime/velocity');
  const unit = 'justvoxel-velocity.service';
  const entries = [entry('a', 'Previous Velocity journal entry')];
  await h.answer({
    timestamp: stamp,
    service: {
      id: 'velocity', state: 'disabled',
      metadata: {unit, load_state: 'not-found', active_state: 'inactive', sub_state: 'dead'},
    },
    journal: {entries, cursor: 'a'},
  });
  const badge = h.byClass('badge');
  assert.equal(badge.textContent, 'Disabled');
  assert.equal(badge.dataset.runtimeState, 'disabled');
  assert.equal(badge.className, 'badge');
  assert.doesNotMatch(css, /\[data-runtime-state=["']?disabled\b/);
  const details = h.element('details').all().filter(node => node.tag === 'dd').map(node => node.textContent);
  for (const value of [unit, 'not-found', 'inactive', 'dead']) assert.ok(details.includes(value), value);
  assert.match(h.messages, /Previous Velocity journal entry/);
  await h.button('Copy').fire('click');
  h.button('Download').fire('click');
  assert.equal(await h.downloads[0].text(), h.copied[0]);
  assert.match(h.copied[0], /: Disabled\n/);
  assert.match(h.copied[0], /not-found[\s\S]*Previous Velocity journal entry/);
  h.close();
});

test('groups the complete inventory in display order with local service and software icons', async () => {
  const h = harness(first);
  const service = (id, name = id) => ({id, name, state: 'stopped'});
  const instance = (id, name, software) => ({id, instance_id: id, name, software, state: 'failed'});
  const inventory = [
    service('ups_server'), service('netbird', 'NetBird'), instance(first, 'Fabric', 'fabric'),
    service('management'), service('networkmanager', 'NetworkManager'), instance(second, '123', 'fabric'),
    service('webui'), instance('jv-vanilla', 'Vanilla', 'vanilla'), service('filebrowser'),
    service('tailscale', 'Tailscale'), service('playit', 'Playit.gg'), service('nordvpn', 'NordVPN Meshnet'),
    service('ups_monitor'), service('ups_drivers'), service('ups_driver'),
    instance('jv-survive', 'Survival', 'paper'), service('velocity'),
  ];
  await h.inventory(inventory);
  assert.deepEqual(h.menu.children.map(group => group.children[0].textContent), [
    'Minecraft Servers', 'JustVoxel Services', 'Networking & Remote Access', 'UPS',
  ]);
  assert.ok(h.menu.children.every(group => group.attrs.role === 'group' &&
    group.attrs['aria-labelledby'] === group.children[0].id && group.children[0].tag !== 'button'));
  assert.deepEqual(h.options.map(option => option.dataset.serviceId), [
    first, second, 'jv-vanilla', 'jv-survive', 'velocity', 'management', 'webui', 'filebrowser',
    'netbird', 'networkmanager', 'tailscale', 'playit', 'nordvpn',
    'ups_server', 'ups_monitor', 'ups_drivers', 'ups_driver',
  ]);
  assert.equal(h.options.length, inventory.length);
  assert.deepEqual(h.options.slice(0, 4).map(option => option.children[1].textContent),
    ['Fabric · Fabric', '123 · Fabric', 'Vanilla · Vanilla', 'Survival · Paper']);
  assert.deepEqual(h.options.slice(0, 5).map(option => option.children[0].src), [
    '/static/server-software/fabric.svg', '/static/server-software/fabric.svg',
    '/static/server-software/vanilla.svg', '/static/server-software/paper.svg', '/static/velocity_logo_blue.min.svg',
  ]);
  assert.equal(h.options.find(option => option.dataset.serviceId === 'playit').children[0].src, '/static/provider-icons/playit.svg');
  assert.ok(h.options.every(option => option.children[0].attrs['aria-hidden'] === 'true'));
  assert.deepEqual(h.options.filter(option => option.attrs['aria-selected'] === 'true').map(option => option.dataset.serviceId), [first]);
  assert.equal(h.byClass('runtime-service-value').textContent, 'Fabric · Fabric');
  assert.equal(h.byClass('runtime-service-value').children[0].src, '/static/server-software/fabric.svg');
  const sizingLabels = h.byClass('runtime-service-labels').children.slice(1);
  assert.equal(sizingLabels.length, inventory.length);
  assert.ok(sizingLabels.every(label => label.attrs['aria-hidden'] === 'true'));
  h.selectService(second);
  assert.deepEqual(h.byClass('runtime-service-labels').children.slice(1), sizingLabels);
  assert.equal(h.selector.title, '123 · Fabric');
  assert.equal(h.byClass('runtime-service-value').children[0].src, '/static/server-software/fabric.svg');
  assert.equal(h.selections.minecraft, 'jv-saved01');
  h.close();
});

test('uses the white Tailscale icon styling in the Runtime dropdown and selected value', async () => {
  const h = harness('netbird');
  await h.inventory([{id: 'netbird', name: 'NetBird'}, {id: 'tailscale', name: 'Tailscale'}]);
  const option = h.options.find(option => option.dataset.serviceId === 'tailscale');
  h.selectService('tailscale');

  const asset = '/static/provider-icons/tailscale.svg';
  for (const icon of [option.children[0], h.byClass('runtime-service-value').children[0]]) {
    assert.equal(icon.tag, 'img');
    assert.equal(icon.src, asset);
    assert.ok(icon.classList.contains('runtime-service-icon'));
    assert.ok(icon.classList.contains('server-selector-icon'));
  }
  assert.ok(css.includes(`.runtime-service-icon[src="${asset}"]{background:#fff;border-radius:4px}`));
  h.close();
});

test('suppresses empty groups and keeps missing selection and empty inventory states honest', async () => {
  const h = harness('jv-missing');
  await h.inventory([{id: 'webui', name: 'JustVoxel WebUI'}]);
  assert.equal(h.menu.children.length, 1);
  assert.equal(h.menu.children[0].children[0].textContent, 'JustVoxel Services');
  assert.equal(h.options.length, 1);
  assert.equal(h.selector.disabled, false);
  assert.equal(h.selector.title, 'Unavailable');
  assert.equal(h.requests.length, 1);
  h.close();
  const empty = harness();
  await empty.inventory([]);
  assert.equal(empty.menu.children.length, 0);
  assert.equal(empty.selector.disabled, true);
  assert.equal(empty.selector.title, 'No services available');
  empty.close();
});

test('unknown Minecraft software cannot supply an icon URL', async () => {
  const h = harness();
  await h.inventory([{
    id: first, instance_id: first, name: '<img>', software: 'https://example.invalid/file.svg',
    software_icon: 'https://example.invalid/file.svg',
  }]);
  assert.equal(h.options[0].children[0].tag, 'span');
  assert.equal(h.options[0].children[0].attrs['aria-hidden'], 'true');
  assert.equal(h.options[0].children[1].textContent.split(' · ')[0], '<img>');
  assert.equal(h.byClass('runtime-service-value').all().some(node => node.tag === 'img'), false);
  h.close();
});

test('service popover supports keyboard selection, Escape, outside dismissal and Runtime cleanup', async () => {
  const h = harness();
  await h.inventory();
  assert.equal(h.menu.attrs.popover, 'auto');
  h.selector.focus();
  h.selector.fire('keydown', {key: 'ArrowDown'});
  h.settleDOM();
  assert.equal(h.selector.attrs['aria-expanded'], 'true');
  assert.equal(h.document.activeElement, h.options[0]);
  assert.equal(h.menu.style.top, '54px');
  assert.equal(h.menu.style.maxHeight, '336px');
  h.document.activeElement.fire('keydown', {key: 'End'});
  assert.equal(h.document.activeElement, h.options[1]);
  h.document.activeElement.fire('keydown', {key: 'Home'});
  h.document.activeElement.fire('keydown', {key: 'ArrowDown'});
  h.document.activeElement.fire('keydown', {key: 'Enter'});
  assert.equal(h.document.activeElement, h.selector);
  assert.equal(h.selector.attrs['aria-expanded'], 'false');
  assert.equal(h.options[1].attrs['aria-selected'], 'true');

  h.window.innerHeight = 220;
  h.window.innerWidth = 250;
  h.selector.rect = {top: 180, bottom: 211, left: 14, width: 220};
  h.selector.fire('keydown', {key: 'Enter'});
  assert.equal(h.menu.style.bottom, '43px');
  assert.equal(h.menu.style.left, '6px');
  assert.equal(h.menu.style.maxHeight, '173px');
  h.document.activeElement.fire('keydown', {key: 'Escape'});
  assert.equal(h.document.activeElement, h.selector);
  assert.equal(h.document.openPopover, null);
  h.selector.fire('click');
  const outside = h.document.createElement('button');
  h.outsideClick(outside);
  assert.equal(h.document.activeElement, outside);
  assert.equal(h.selector.attrs['aria-expanded'], 'false');
  h.selector.focus();
  h.selector.fire('click');
  h.close();
  assert.equal(h.document.openPopover, null);
  assert.equal(h.selector.attrs['aria-expanded'], 'false');
  assert.equal(h.listeners.has('resize'), false);
  assert.equal(h.listeners.has('scroll'), false);
});

test('Runtime alone overrides the shared selector height cap', () => {
  assert.match(css, /\.runtime-service-menu\{[^}]*max-height:336px/);
  assert.match(css, /\.server-selector-menu\{[^}]*max-height:240px/);
  assert.match(app, /menu\.style\.maxHeight = .*Math\.min\(240,/);
});

test('Runtime styles size the selector intrinsically, constrain overflow and scope the Advanced cursor', () => {
  assert.match(css, /\.runtime-toolbar \.runtime-service-trigger\{[^}]*width:max-content;min-width:0;max-width:100%/);
  assert.match(css, /\.runtime-service-labels>\*\{grid-area:1\/1/);
  assert.match(css, /\.runtime-service-size\{visibility:hidden;padding-inline-start:calc\(18px \+ \.4rem\)/);
  assert.match(css, /\.runtime-service-labels:has\(>\.runtime-service-size\)>\.runtime-service-value\{contain:inline-size\}/);
  assert.match(css, /\.runtime-service-name\{[^}]*text-overflow:ellipsis/);
  assert.match(css, /\.runtime-service-menu\{[^}]*max-width:calc\(100vw - 8px\)/);
  assert.doesNotMatch(css, /\.runtime-toolbar select/);
  assert.match(css, /\.runtime-summary details>summary\{cursor:pointer\}/);
  assert.match(css, /\.runtime-transcript \.runtime-match\{background:#ffe36a;color:#231b06\}/);
  assert.match(css, /\.runtime-transcript \.runtime-match-active\{background:#ffab57\}/);
  assert.match(css, /\.runtime-search,\.runtime-search-field\{display:flex/);
  const h = harness();
  assert.equal(h.element('details').open, false);
  assert.equal(h.element('details').children[0].textContent, 'Advanced details');
  h.close();
});

test('search keeps every entry and highlights case-insensitive literal occurrences with safe text nodes', async () => {
  const h = harness();
  await h.inventory();
  await h.answer(snapshot(first, [
    entry('a', 'unrelated line'),
    {...entry('b', 'WARN [A]+ and [a]+\n  <img onerror=bad>'), priority: 4},
    entry('c', 'aaaa \\.*?'),
  ]));
  const complete = h.messages;
  const input = h.search('[a]+');
  assert.equal(h.document.activeElement, input);
  assert.equal(h.messages, complete);
  assert.deepEqual(h.marks.map(mark => mark.textContent), ['[A]+', '[a]+']);
  assert.equal(h.activeMark, h.marks[0]);
  assert.equal(h.activeMark.parent.className, 'runtime-log-warning');
  assert.equal(h.count, '1 / 2');
  assert.equal(h.byClass('runtime-match-status').textContent, 'Match 1 of 2');
  h.search('<img onerror=bad>');
  assert.equal(h.activeMark.textContent, '<img onerror=bad>');
  assert.ok(h.activeMark.parent.children.some(node => node.tag === '#text' && node.textContent.includes('\n  ')));
  assert.ok(h.element('pre').all().every(node => ['pre', 'span', '#text', 'mark'].includes(node.tag)));
  h.search('\\.*?');
  assert.deepEqual(h.marks.map(mark => mark.textContent), ['\\.*?']);
  h.search('not found');
  assert.equal(h.messages, complete);
  assert.equal(h.count, '0 / 0');
  assert.equal(h.marks.length, 0);
  assert.ok(h.nav('Previous match').disabled && h.nav('Next match').disabled);
  h.search('');
  assert.equal(h.messages, complete);
  assert.equal(h.marks.length, 0);
  h.close();
});

test('buttons and Enter navigate and wrap by occurrence without scrolling the workspace', async () => {
  const h = harness();
  await h.inventory();
  await h.answer(snapshot(first, [entry('a', 'one one'), entry('b', 'other'), entry('c', 'ONE')]));
  const input = h.search('one');
  const log = h.element('pre');
  assert.equal(h.count, '1 / 3');
  h.nav('Previous match').fire('click');
  assert.equal(h.count, '3 / 3');
  assert.equal(h.activeMark, h.marks[2]);
  assert.ok(log.scrollTop > 0);
  assert.equal(h.root.scrollTop, 0);
  log.fire('scroll');
  assert.match(h.byClass('runtime-footer').textContent, /Scroll to the bottom/);
  h.nav('Next match').fire('click');
  assert.equal(h.count, '1 / 3');
  input.fire('keydown', {key: 'Enter'});
  assert.equal(h.count, '2 / 3');
  assert.equal(h.activeMark, h.marks[1]);
  input.fire('keydown', {key: 'Enter', shiftKey: true});
  assert.equal(h.count, '1 / 3');
  h.button('Search').fire('click');
  assert.equal(input.value, '');
  assert.equal(h.marks.length, 0);
  assert.equal(h.count, '0 / 0');
  h.close();
});

test('live search anchors the occurrence by cursor and offset through polling and retention', async () => {
  const h = harness();
  await h.inventory();
  const filler = Array.from({length: 598}, (_, index) => entry('f' + index, 'other'));
  await h.answer(snapshot(first, [entry('a', 'hit'), entry('b', 'hit HIT'), ...filler]));
  h.search('hit');
  h.nav('Next match').fire('click');
  h.nav('Next match').fire('click');
  assert.equal(h.count, '3 / 3');
  assert.equal(h.activeMark.textContent, 'HIT');
  assert.equal(h.timers.size, 1);
  await h.tick(2500);
  const request = h.requests.at(-1);
  assert.match(request.url, /\?cursor=f597$/);
  h.nav('Previous match').fire('click');
  h.nav('Next match').fire('click');
  assert.equal(request.signal.aborted, false);
  await h.answer(snapshot(first, [entry('c', 'later hit')]));
  assert.equal(h.activeMark.textContent, 'HIT');
  assert.equal(h.count, '2 / 3');
  assert.equal(h.element('pre').scrollTop, 0);
  await h.tick(2500);
  await h.answer(snapshot(first, [entry('d', 'no match here')]));
  assert.equal(h.count, '1 / 1');
  assert.match(h.activeMark.parent.textContent, /later hit/);
  const log = h.element('pre');
  log.scrollTop = log.scrollHeight - log.clientHeight;
  log.fire('scroll');
  await h.tick(2500);
  await h.answer(snapshot(first, [entry('e', 'another hit')]));
  assert.equal(h.count, '1 / 2');
  assert.equal(log.scrollTop, log.scrollHeight - log.clientHeight);
  h.close();
});

test('switching Runtime services clears search and the old transcript during retrieval', async () => {
  const h = harness();
  await h.inventory();
  await h.answer(snapshot(first, [entry('a', 'first hit')]));
  const input = h.search('hit');
  await h.tick(2500);
  const stale = h.requests.at(-1);
  h.selectService(second);
  assert.equal(stale.signal.aborted, true);
  assert.equal(input.value, '');
  assert.equal(h.marks.length, 0);
  assert.equal(h.count, '0 / 0');
  assert.equal(h.messages, '');
  await h.answer(snapshot(first, [entry('b', 'stale hit')]));
  await h.tick(0);
  assert.equal(h.requests.at(-1).url, '/api/system/workspace/runtime/' + second);
  await h.answer(snapshot(second, [entry('c', 'second hit')]));
  assert.match(h.messages, /second hit/);
  assert.doesNotMatch(h.messages, /first hit|stale hit/);
  assert.equal(h.marks.length, 0);
  h.close();
});

test('closing, background tabs and unauthorized responses stop retrieval', async () => {
  const h = harness();
  await h.inventory();
  await h.answer({}, 401);
  assert.deepEqual(h.navigation, ['/login']);
  assert.equal(h.timers.size, 0);
  assert.equal(h.listeners.has('visibilitychange'), false);
  const forbidden = harness();
  await forbidden.inventory();
  await forbidden.answer({}, 403);
  assert.equal(forbidden.timers.size, 0);
  assert.deepEqual(forbidden.navigation, []);
  assert.equal(forbidden.listeners.has('visibilitychange'), false);
  const other = harness();
  await other.inventory();
  other.background(true);
  assert.equal(other.requests.at(-1).signal.aborted, true);
  await other.answer(snapshot(first, [entry('a', 'background response')]));
  assert.equal(other.timers.size, 0);
  assert.doesNotMatch(other.messages, /background response/);
  other.background(false);
  await other.tick(0);
  other.close();
  assert.equal(other.timers.size, 0);
});

test('Runtime is in the approved category position and shortcuts carry the immutable instance ID', () => {
  assert.match(app, /"Support", "Runtime", "Failed units"/);
  assert.match(app, /get\("log_group"\) === "runtime"[^\n]*get\("log_id"\)/);
  assert.match(app, /openRuntimeLogs: async \(id\)[\s\S]*?requestedRuntime = id;[\s\S]*?openTab\("logs"\)/);
  assert.match(app, /parkSettingsPanels\(\);\s*closeRuntimeViewer\(\);/);
  assert.match(app, /onClose: \(\) => \{ \+\+loadSequence; closeRuntimeViewer\(\);/);
  const cards = fs.readFileSync(path.join(source, 'templates/minecraft_servers.html'), 'utf8');
  assert.match(cards, /tab=logs&amp;log_group=runtime&amp;log_id={{\.ContextID}}/);
});

test('all supported catalogs contain the Runtime presentation keys', () => {
  const catalog = locale => JSON.parse(fs.readFileSync(path.join(source, 'locales', locale), 'utf8'));
  const keys = [...new Set([...viewer.matchAll(/"(runtime\.[a-z_]+)"/g)].map(match => match[1]))];
  keys.push('runtime.view_logs', 'runtime.health_warning', 'runtime.invalid_request');
  const locales = fs.readdirSync(path.join(source, 'locales'));
  assert.equal(locales.length, 21);
  keys.push('ui.d677190e0a99', 'ui.d9d8bd931a78', 'ui.75081b593d15');
  for (const locale of locales) {
    const messages = catalog(locale);
    for (const key of keys) {
      assert.equal(typeof messages[key], 'string', locale + ': ' + key);
      assert.ok(messages[key].trim(), locale + ': ' + key);
    }
    assert.deepEqual([...messages['runtime.match_count'].matchAll(/\{(\w+)\}/g)].map(match => match[1]).sort(),
      ['current', 'total'], locale);
  }
});
