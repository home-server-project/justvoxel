'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {test} = require('node:test');
const vm = require('node:vm');

const root = path.join(__dirname, '../webui/internal/server');
const read = relative => fs.readFileSync(path.join(root, relative), 'utf8');
const runtime = read('static/i18n.js');

const staticPopups = {
  'backups_workspace.html': ['backup-restore-dialog', 'backup-delete-dialog'],
  'header.html': ['gateway-level4-dialog', 'gateway-token-dialog', 'terminal-settings-dialog', 'files-settings-dialog', 'display-dialog', 'system-action-dialog'],
  'how_to_connect.html': ['connect-invitation'],
  'language.html': ['language-dialog'],
  'migration_workspace_recovery_review.html': ['recovery-confirmation-dialog'],
  'setup_review.html': ['setup-password-dialog', 'setup-eula-dialog'],
  'storage_browser.html': ['storage-detail-dialog', 'storage-free-detail-dialog', 'storage-whole-disk-dialog', 'storage-minecraft-dialog', 'storage-create-dialog', 'storage-action-dialog'],
};

const dynamicPopups = {
  'app.js': [
    'instance-id-dialog', 'migration-smb-password-dialog', 'minecraft-delete-dialog',
    'system-user-action-', 'two-factor-action-title', 'system-account-security-title',
    'ups-options-popup', 'plugins-popup-title',
  ],
  'i18n.js': ['titleText'],
  'minecraft-servers.js': ['port-forwarding-title-', 'plugins.recovery.title', 'ui.2614b42d8452'],
  'network-workspace.js': ['playit-account-title', 'nord-login-title', 'nord-login-choice-title'],
  'new-backups.js': ['backup-workflow-review-dialog'],
};

test('all template modals use the shared header, scroll area and final action row', () => {
  const inventory = {};
  for (const file of fs.readdirSync(path.join(root, 'templates')).filter(name => name.endsWith('.html'))) {
    const source = read('templates/' + file);
    for (const match of source.matchAll(/<dialog\b[^>]*>[\s\S]*?<\/dialog>/g)) {
      const opener = match[0].split('\n')[0];
      if (opener.includes('data-workspace-window=')) {
        assert.doesNotMatch(opener, /jv-popup/);
        assert.match(match[0], /workspace-header-close[^>]*>[\s\S]*?<svg/);
        continue;
      }
      const key = staticPopups[file]?.find(selector => new RegExp('\\bdata-' + selector + '(?:\\s|>)').test(opener));
      assert.ok(key, 'Classify the new modal in ' + file + ' and in docs/WEBUI.md');
      (inventory[file] ||= []).push(key);
      assert.match(opener, /class="jv-popup\b/);
      assert.match(opener, /aria-labelledby="/);
      const markup = match[0].replace(/{{template "(storage_(?:partition|free)_operation)" \.}}/, (_, partial) => {
        return source.split('{{define "' + partial + '"}}')[1].split('{{end}}')[0];
      });
      assert.match(markup, /jv-popup-card[\s\S]*?jv-popup-heading"><p class="eyebrow">[^<]+<\/p><h2[^>]*>/);
      const footer = markup.match(/<div class="[^"]*jv-popup-actions">([\s\S]*?)<\/div>/);
      assert.ok(footer, key);
      assert.equal((markup.match(/\bjv-popup-actions\b/g) || []).length, 1, key);
      assert.ok(markup.indexOf('jv-popup-body') < footer.index);
      if (key === 'terminal-settings-dialog') {
        assert.match(footer[1], /^\s*<button\b[^>]*\sdata-terminal-settings-reset(?=\s|>)[^>]*>[^<]*<\/button>\s*<button\b(?=[^>]*class="secondary")(?=[^>]*type="button")(?=[^>]*\sdata-popup-dismiss(?:\s|>))/);
      } else if (key === 'storage-detail-dialog' || key === 'storage-free-detail-dialog') {
        assert.match(markup.slice(footer.index), /<\/details>\s*<\/div>\s*<button(?=[^>]*class="secondary")(?=[^>]*type="button")(?=[^>]*data-popup-dismiss)[^>]*>[^<]*<\/button>\s*<\/div>/);
      } else {
        assert.match(footer[1], /^\s*<button(?=[^>]*class="secondary")(?=[^>]*type="button")(?=[^>]*data-popup-dismiss)/);
      }
      assert.doesNotMatch(markup, /<button\b[^>]*>\s*(?:×|✕|✖)\s*<\/button>/);
    }
  }
  for (const [file, keys] of Object.entries(staticPopups)) assert.deepEqual(inventory[file]?.sort(), keys.sort(), file);
});

test('all generated modal definitions and former native confirmations use the shared contract', () => {
  const confirms = {};
  for (const file of fs.readdirSync(path.join(root, 'static')).filter(name => name.endsWith('.js'))) {
    const source = read('static/' + file);
    assert.doesNotMatch(source, /window\.(?:confirm|alert|prompt)\(|setAttribute\(["']aria-modal|role=["']alert?dialog/);
    if (file !== 'i18n.js') assert.doesNotMatch(source, /\.showModal\(/);
    const definitions = [...source.matchAll(/document\.createElement\(["']dialog["']\)/g)];
    assert.equal(definitions.length, dynamicPopups[file]?.length || 0, file);
    definitions.forEach((match, i) => {
      const block = source.slice(match.index, definitions[i + 1]?.index ?? source.length);
      assert.ok(block.includes(dynamicPopups[file][i]), file + ' popup ' + i);
      assert.match(block, /className = ["']jv-popup\b/);
      assert.match(block, /jvOpenPopup\(/);
      assert.match(block, /\b(?:jvPopupFrame\(|jv-popup-card)\b|jvPopupFrame\(/);
      assert.match(block, /(?:data-popup-dismiss|dataset\.popupDismiss)/);
      assert.doesNotMatch(block.split(/\bjvOpenPopup\(/)[0], /<button\b[^>]*>\s*×\s*<\/button>/);
    });
    const count = (source.match(/\bjvConfirmPopup\(/g) || []).length;
    if (count) confirms[file] = count;
  }
  assert.deepEqual(confirms, {'agent-gateway.js': 1, 'app.js': 3, 'network-workspace.js': 1, 'version-workspace.js': 2});
  const backup = read('static/new-backups.js');
  assert.match(backup, /\.backup-restore-review,\.backup-automatic-review,\.backup-destination-review/);
  assert.match(backup, /form\?\.reset\(\);\s*reviewDialog\.close/);
  const app = read('static/app.js');
  assert.match(app, /recoveryActions\.append\(close, download, copy\)/);
  assert.match(app, /actions\.replaceChildren\(close, authSubmit, passwordSubmit\)/);
  assert.match(app, /overlayActions\(panelDismiss\(jvT\("ui\.19766ed6ccb2"\)\), install\)/);
});

test('shared CSS bounds the dialog, scrolls only the body and sizes compact actions', () => {
  const css = read('static/app.css');
  assert.match(css, /dialog\.jv-popup \{[^}]*max-height: calc\(100dvh - 1rem\)[^}]*overflow: hidden/);
  assert.match(css, /dialog\.jv-popup\[open\] \{[^}]*grid-template-rows: minmax\(0, 1fr\)/);
  assert.match(css, /\.jv-popup-body \{[^}]*min-height: 0[^}]*overflow: auto[^}]*overscroll-behavior: contain/);
  assert.match(css, /\.jv-popup \.jv-popup-heading \{[^}]*border-bottom: 1px solid var\(--jv-border\)/);
  assert.match(css, /\.jv-popup \.jv-popup-heading \.eyebrow \{[^}]*color: var\(--jv-success\)[^}]*font-size: \.72rem[^}]*text-transform: uppercase/);
  assert.match(css, /\.jv-popup \.jv-popup-heading h2 \{[^}]*font-size: 1\.1rem/);
  assert.match(css, /\.jv-popup \.jv-popup-actions \{[^}]*flex: none[^}]*flex-wrap: wrap[^}]*justify-content: flex-end/);
  assert.match(css, /\.jv-popup :is\(button[^}]*width: auto[^}]*min-width: 0[^}]*min-height: 34px[^}]*padding: \.38rem \.7rem[^}]*font-size: \.84rem/);
  assert.match(css, /dialog\.jv-popup \{[^}]*background: var\(--jv-surface\)[^}]*color: var\(--jv-text\)/);
  assert.match(css, /@media \(prefers-color-scheme: light\) \{\s*dialog\.jv-popup[^}]*\}\s*dialog\.jv-popup::backdrop/);
  assert.match(css, /\[data-notification="busy"\],\[data-notification="success"\]\)\{[^}]*background:#22382c/);
  assert.match(css, /\[data-notification="error"\],\[data-notification="warning"\]\)\{[^}]*background:#4a3b22/);
  assert.match(css, /\[data-notification="busy"\]::before\{[^}]*animation:/);
  assert.doesNotMatch(css, /\[data-notification="(?:success|warning|error)"\]::before\{[^}]*animation:/);
});

function browser() {
  let active;
  class Node {
    constructor(tag) {
      this.tag = tag;
      this.listeners = {};
      this.children = [];
      this.dataset = {};
      this.isConnected = true;
      this.classList = {add() {}};
    }
    append(...children) { this.children.push(...children); }
    replaceChildren(...children) { this.children = children; }
    setAttribute() {}
    remove() { this.isConnected = false; }
    addEventListener(type, handler) { (this.listeners[type] ||= []).push(handler); }
    emit(type, values = {}) {
      const event = {target: this, ...values, preventDefault() { this.prevented = true; }};
      this.listeners[type]?.forEach(handler => handler(event));
      return event;
    }
    nodes() { return [this, ...this.children.flatMap(child => child.nodes())]; }
    querySelectorAll(selector) {
      assert.equal(selector, 'button[type=button][data-popup-dismiss], a[data-popup-dismiss]');
      return this.nodes().filter(node => (node.tag === 'a' || (node.tag === 'button' && node.type === 'button')) &&
        Object.hasOwn(node.dataset, 'popupDismiss'));
    }
    matches(selector) { return selector === ':modal' && this.open; }
    getClientRects() { return this.hidden ? [] : [{}]; }
    getBoundingClientRect() { return {left: 100, top: 100, right: 300, bottom: 300}; }
    click() { if (!this.disabled) this.emit('click'); }
    showModal() { this.returnFocus = active; this.open = true; active = this; }
    close() { this.open = false; active = this.returnFocus; this.emit('close'); }
  }
  const body = new Node('body');
  const opener = new Node('button');
  active = opener;
  const messages = JSON.parse(read('locales/en.json'));
  const context = vm.createContext({
    URLSearchParams,
    justVoxelLanguage: {messages, source: messages},
    document: {body, createElement: tag => new Node(tag), addEventListener() {}},
  });
  vm.runInContext(runtime, context);
  const modal = (label = 'Cancel') => {
    const dialog = new Node('dialog');
    const action = new Node('button');
    action.type = 'button';
    action.textContent = label;
    action.dataset.popupDismiss = '';
    const confirm = new Node('button');
    confirm.type = 'submit';
    confirm.dataset.popupDismiss = ''; // An incorrect marker must never authorize submission.
    let submissions = 0;
    confirm.addEventListener('click', () => { submissions++; });
    const secret = new Node('input');
    secret.value = 'temporary credential';
    let cancellations = 0;
    action.addEventListener('click', () => {
      if (action.disabled) return;
      secret.value = '';
      cancellations++;
      dialog.close();
    });
    dialog.append(confirm, secret, action);
    context.jvOpenPopup(dialog);
    return {dialog, action, secret, submissions: () => submissions, cancellations: () => cancellations};
  };
  return {context, modal, active: () => active, opener, body};
}

const inside = {clientX: 150, clientY: 150};
const outside = {clientX: 80, clientY: 80};
function gesture(dialog, start, end, startTarget = dialog) {
  dialog.emit('pointerdown', {...start, target: startTarget, button: 0, pointerId: 3, isPrimary: true});
  dialog.emit('pointerup', {...end, pointerId: 3, isPrimary: true});
  dialog.emit('click', end);
}

test('explicit dismissal, Escape and backdrop all run the same cleanup and restore focus', () => {
  for (const label of ['Cancel', 'Close']) {
    for (const method of ['explicit', 'escape', 'backdrop']) {
      const b = browser();
      const m = b.modal(label);
      if (method === 'explicit') m.action.click();
      if (method === 'escape') assert.equal(m.dialog.emit('cancel').prevented, true);
      if (method === 'backdrop') gesture(m.dialog, outside, outside);
      assert.equal(m.cancellations(), 1);
      assert.equal(m.submissions(), 0);
      assert.equal(m.secret.value, '');
      assert.equal(m.dialog.open, false);
      assert.equal(b.active(), b.opener);
    }
  }
});

test('inside clicks, dragging out, pointer cancellation and busy dismissal leave the popup open', () => {
  const m = browser().modal();
  gesture(m.dialog, inside, inside);
  gesture(m.dialog, inside, outside, m.secret);
  gesture(m.dialog, outside, inside);
  m.dialog.emit('pointerdown', {...outside, button: 0, pointerId: 3, isPrimary: true});
  m.dialog.emit('pointercancel');
  m.dialog.emit('pointerup', {...outside, pointerId: 3});
  m.dialog.emit('click', outside);
  assert.equal(m.dialog.open, true);
  m.action.disabled = true;
  m.action.click();
  gesture(m.dialog, outside, outside);
  assert.equal(m.dialog.emit('cancel').prevented, true);
  assert.equal(m.dialog.open, true);
  assert.equal(m.cancellations(), 0);
  assert.equal(m.submissions(), 0);
  assert.equal(m.secret.value, 'temporary credential');
});

test('nested dismissal only affects the active modal', () => {
  const b = browser();
  const parent = b.modal();
  const child = b.modal();
  parent.dialog.emit('cancel');
  gesture(parent.dialog, outside, outside);
  assert.equal(parent.cancellations(), 0);
  child.dialog.emit('cancel');
  assert.equal(child.cancellations(), 1);
  assert.equal(parent.dialog.open, true);
  assert.equal(b.active(), parent.dialog);
  gesture(parent.dialog, outside, outside);
  assert.equal(parent.cancellations(), 1);
  assert.equal(b.active(), b.opener);
});

test('native-confirm replacements resolve cancellation without approving anything', async () => {
  const b = browser();
  const confirm = b.context.jvConfirmPopup('System', 'Confirm removal', 'Reviewed target', 'Remove');
  const popup = b.body.children.at(-1);
  popup.emit('cancel');
  assert.equal(await confirm, false);
  assert.equal(popup.open, false);
});

for (const decision of ['confirm', 'cancel', 'stale']) {
  test(`reviewed runtime Stop handles ${decision} through the shared confirmation`, async () => {
    const b = browser();
    const app = read('static/app.js');
    const validation = app.slice(app.indexOf('const validServerID ='), app.indexOf('\n\nlet serverSelectionInventoryLoading'));
    const start = app.indexOf('globalThis.justVoxelStopServer =');
    vm.runInContext(validation + '\n' + app.slice(start, app.indexOf('document.addEventListener("submit"', start)), b.context);
    const id = 'jv-family1';
    const operationID = '1b786c19-3a65-4c76-a314-41dfa977d84b';
    const challenge = '0123456789abcdef'.repeat(4);
    const calls = [];
    let current = id;
    b.context.fetch = async (url, options) => {
      calls.push({url, body: new URLSearchParams(options.body)});
      const target = {id, operation_id: operationID, action: 'stop'};
      const result = calls.length === 1
        ? {...target, confirmation_required: true, reason: 'players_unknown', stop_confirmation: challenge, server_name: 'Family'}
        : {...target, ok: true};
      return {ok: true, redirected: false, json: async () => result};
    };
    const stop = b.context.justVoxelStopServer({id, csrf: 'csrf-token', operationID, isCurrent: () => current === id});
    await new Promise(resolve => setImmediate(resolve));
    const popup = b.body.children.at(-1);
    assert.equal(popup.open, true);
    assert.ok(popup.nodes().some(node => node.tag === 'p' && node.textContent?.includes('Family')));
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, '/api/minecraft/servers/lifecycle?server=jv-family1');
    assert.equal(calls[0].body.get('action'), 'stop');
    assert.equal(calls[0].body.get('review_stop'), 'yes');
    assert.equal(calls[0].body.get('operation_id'), operationID);
    assert.equal(calls[0].body.has('stop_confirmation'), false);
    if (decision === 'stale') current = 'jv-kids001';
    if (decision === 'cancel') popup.emit('cancel');
    else popup.nodes().find(node => node.className === 'danger').click();
    const result = await stop;
    assert.equal(popup.open, false);
    assert.equal(popup.isConnected, false);
    if (decision !== 'confirm') {
      assert.equal(result, null);
      assert.equal(calls.length, 1);
      return;
    }
    assert.equal(result.ok, true);
    assert.equal(calls.length, 2);
    assert.equal(calls[1].url, calls[0].url);
    assert.equal(calls[1].body.get('csrf'), 'csrf-token');
    assert.equal(calls[1].body.get('operation_id'), operationID);
    assert.equal(calls[1].body.get('stop_confirmation'), challenge);
  });
}
