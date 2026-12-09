'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {install, englishPresentationSource} = require('./helpers/webui-i18n.cjs');
const root = path.resolve(__dirname, '../webui/internal/server');
const english = JSON.parse(fs.readFileSync(path.join(root, 'locales/en.json'), 'utf8'));
const keyFor = text => {
  const key = Object.keys(english).find(key => english[key] === text);
  assert.ok(key, `missing canonical English copy: ${text}`);
  return key;
};
test('shared VM and eval runtime uses canonical messages, opaque interpolation and source lookup', () => {
  const context = vm.createContext({key: keyFor('Delete {v0}'), values: {v0: 'Close {v1}<world>'}});
  assert.equal(vm.runInContext('jvT(key, values)', context), 'Delete Close {v1}<world>');
  assert.equal(vm.runInNewContext('jvS("Close")'), 'Close');
  assert.equal(vm.runInContext('jvS("unlisted provider description")', context), 'unlisted provider description');
  assert.equal(vm.runInContext('jvC("Close")', context), 'Close');
  assert.equal(vm.runInContext('jvH(key, {v0: "&lt;world&gt;"})', context), 'Delete &lt;world&gt;');
  assert.equal(vm.runInContext('eval("jvT(key, values)")', context), 'Delete Close {v1}<world>');
  assert.equal(new Function('key', 'return jvT(key);')(keyFor('Close')), 'Close');
  assert.equal(install(context), context, 'install is safe to repeat');
});
test('source assertions resolve the referenced catalog entry and reject missing keys', () => {
  const key = keyFor('Close');
  assert.equal(englishPresentationSource(`aria-label="{{t "${key}"}}"`, 'fixture.html'), 'aria-label="Close"');
  assert.throws(() => englishPresentationSource('{{t "missing.key"}}', 'fixture.html'), /Unknown English catalog key/);
});
test('production runtime retains source translation and safe HTML interpolation', () => {
  const messages = {...english, [keyFor('Delete {v0}')]: 'Supprimer {v0}'};
  for (const [key, source] of Object.entries(english)) {
    if (source === 'Close') messages[key] = 'Fermer';
  }
  const context = {justVoxelLanguage: {locale: 'fr-CA', source: english, messages}, document: {addEventListener() {}}};
  // Explicit globals prevent the English test prelude from replacing this locale.
  for (const name of ['jvT','jvS','jvH','jvC']) Object.defineProperty(context, name, {configurable: true, value: undefined});
  vm.runInNewContext(fs.readFileSync(path.join(root, 'static/i18n.js'), 'utf8'), context);
  assert.equal(context.jvS('Close'), 'Fermer');
  assert.equal(context.jvC('Fermer'), 'Close');
  assert.equal(context.jvT(keyFor('Delete {v0}'), {v0: 'Close {v1}'}), 'Supprimer Close {v1}');
  assert.equal(context.jvH(keyFor('Delete {v0}'), {v0: '&lt;world&gt;'}), 'Supprimer &lt;world&gt;');
});

test('VM prelude exposes English language and preserves fixture language objects', () => {
  const context = vm.createContext({});
  assert.equal(context.justVoxelLanguage.locale, 'en');
  assert.deepEqual(context.justVoxelLanguage.source, english);
  assert.deepEqual(context.justVoxelLanguage.messages, english);
  const language = {locale: 'fr-CA', source: english, messages: {}};
  assert.equal(install({justVoxelLanguage: language}).justVoxelLanguage, language);
});
test('duplicate English sources have identical translations in each locale', () => {
  for (const filename of fs.readdirSync(path.join(root, 'locales')).filter(name => name.endsWith('.json'))) {
    const messages = JSON.parse(fs.readFileSync(path.join(root, 'locales', filename), 'utf8'));
    const translations = new Map();
    for (const [key, source] of Object.entries(english)) {
      if (translations.has(source)) assert.equal(messages[key], translations.get(source), `${filename}: conflicting translation for ${JSON.stringify(source)} (${key})`);
      translations.set(source, messages[key]);
    }
  }
});


test('workspace notices style busy, success, error and warning and collapse when idle', () => {
  const classes = new Set();
  const row = {classList: {add: value => classes.add(value)}, dataset: {}, textContent: ''};
  const css = fs.readFileSync(path.join(root, 'static/app.css'), 'utf8');
  const rule = selector => css.split('\n').find(line => line.startsWith(selector)) ?? '';
  const positive = '.workspace-notification:is([data-notification="busy"],[data-notification="success"])';
  const caution = '.workspace-notification:is([data-notification="error"],[data-notification="warning"])';
  assert.match(rule(positive + '{'), /background:#22382c/);
  assert.match(rule(caution + '{'), /background:#4a3b22/);
  const animated = css.split('\n').filter(line => line.startsWith('.workspace-notification') && line.includes('animation:'));
  assert.equal(animated.length, 1);
  assert.match(animated[0], /^\.workspace-notification\[data-notification="busy"\]::before\{[^}]*animation:migration-spin \.75s linear infinite/);
  assert.match(css, /\.workspace-notification:empty\{display:none!important\}/);
  jvNotify(row);
  assert.equal(row.textContent, '');
  assert.equal(row.dataset.notification, undefined);
  assert.equal(classes.has('workspace-notification'), true);
  jvNotify(row, 'busy', 'Loading the workspace…');
  assert.equal(row.dataset.notification, 'busy');
  assert.equal(row.textContent, 'Loading the workspace…');
  jvNotify(row, 'error', 'The verified storage is unavailable.');
  assert.equal(row.dataset.notification, 'error');
  assert.equal(row.textContent, 'The verified storage is unavailable.');
  jvNotify(row, 'busy', 'Checking storage…');
  assert.equal(row.dataset.notification, 'busy');
  assert.equal(row.textContent, 'Checking storage…');
  jvNotify(row, 'success', 'Storage is ready.');
  assert.equal(row.dataset.notification, 'success');
  assert.equal(row.textContent, 'Storage is ready.');
  jvNotify(row, 'warning', 'Storage needs review.');
  assert.equal(row.dataset.notification, 'warning');
  assert.equal(row.textContent, 'Storage needs review.');
  jvNotify(row);
  assert.equal(row.textContent, '');
  assert.equal(row.dataset.notification, undefined);
});

test('all WebUI languages present reset verification categories with opaque instance IDs', () => {
  const locales = [
    'da', 'de', 'en', 'es-419', 'es-ES', 'fr-CA', 'fr-FR', 'id', 'it', 'ja', 'ko',
    'nb', 'nl', 'pl', 'pt-BR', 'ru', 'sv', 'tr', 'uk', 'zh-Hans', 'zh-Hant',
  ];
  const files = fs.readdirSync(path.join(root, 'locales')).filter(name => name.endsWith('.json'));
  assert.deepEqual(files.sort(), locales.map(locale => locale + '.json').sort());
  const runtime = fs.readFileSync(path.join(root, 'static/i18n.js'), 'utf8');
  const categories = [
    'active', 'blocked', 'configuration', 'crossplay', 'final', 'historical_transaction', 'interrupted',
    'inventory', 'lock_acquiring', 'lock_busy', 'lock_unavailable', 'metadata', 'mixed_storage',
    'network', 'network_enabled', 'network_preservation', 'plan_changed', 'players', 'players_confirmation',
    'preserved_storage', 'retirement', 'revalidating', 'runtime', 'storage', 'transaction', 'unfinished',
  ].map(category => 'reset.verification.' + category);
  const identity = 'reset.verification.identity';
  for (const filename of files) {
    const messages = JSON.parse(fs.readFileSync(path.join(root, 'locales', filename), 'utf8'));
    const keys = Object.keys(messages).filter(key => key.startsWith('reset.verification.'));
    assert.deepEqual(keys.sort(), [...categories, identity].sort(), filename);
    const context = {justVoxelLanguage: {source: english, messages}, document: {addEventListener() {}}};
    vm.runInNewContext(runtime, context);
    for (const key of categories) {
      const id = 'jv-sample1';
      const actual = context.jvResetDiagnostic(english[key] + ' (' + id + ')');
      assert.ok(messages[key], filename + ' missing ' + key);
      assert.equal(actual, messages[identity].replace('{message}', messages[key]).replace('{id}', id));
      assert.equal(context.jvResetDiagnostic(english[key]), messages[key]);
    }
  }
});
