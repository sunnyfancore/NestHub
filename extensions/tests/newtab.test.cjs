const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const source = fs.readFileSync(path.join(__dirname, '../nesthub/newtab.js'), 'utf8');
const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve)); };

function runNewTab({ themeHint = null, legacyMirror = null, storage = {}, failSet = false } = {}) {
  const localMap = new Map();
  if (themeHint !== null) localMap.set('nesthub.newtab.theme', themeHint);
  if (legacyMirror !== null) localMap.set('nesthub.newtab', JSON.stringify(legacyMirror));
  const stored = { ...storage };
  const replaced = [];
  const calls = { storageGet: 0, storageSet: 0 };
  const elements = new Map();

  function makeEl(id) {
    if (!elements.has(id)) {
      const classes = new Set();
      elements.set(id, {
        id, textContent: '', href: '', hidden: true, disabled: false,
        classList: {
          add: c => classes.add(c),
          remove: c => classes.delete(c),
          has: c => classes.has(c)
        },
        handlers: {},
        addEventListener(type, fn) { this.handlers[type] = fn; }
      });
    }
    return elements.get(id);
  }

  const documentElement = { dataset: { state: 'loading' } };
  const context = vm.createContext({
    URL, Date,
    setInterval: () => 0,
    window: { location: { replace: url => replaced.push(url) } },
    localStorage: {
      getItem: key => localMap.has(key) ? localMap.get(key) : null,
      setItem: (key, val) => localMap.set(key, String(val)),
      removeItem: key => localMap.delete(key)
    },
    document: {
      readyState: 'complete',
      documentElement,
      getElementById: makeEl,
      addEventListener: () => {}
    },
    chrome: {
      storage: {
        local: {
          get: async () => { calls.storageGet++; return { ...stored }; },
          set: async data => {
            calls.storageSet++;
            if (failSet) throw new Error('storage write failed');
            Object.assign(stored, data);
          }
        }
      }
    }
  });
  vm.runInContext(source, context);
  return { replaced, calls, localMap, stored, documentElement, el: makeEl };
}

test('paints theme hint synchronously, drops legacy URL mirror, and always redirects from authoritative chrome.storage.local', async () => {
  const app = runNewTab({
    themeHint: 'sunset',
    legacyMirror: { openOnNewTab: true, url: 'https://stale.example/' },
    storage: { connection: { site: 'https://nav.sunnyfan.cn/path?token=leak#frag', token: 'secret-jwt' }, theme: 'blackgold' }
  });
  assert.equal(app.documentElement.dataset.theme, 'sunset', 'theme hint applies synchronously before storage resolves');
  assert.equal(app.localMap.has('nesthub.newtab'), false, 'legacy URL-bearing mirror is removed');
  assert.equal(app.replaced.length, 0, 'never redirects blindly from localStorage');
  await settle();
  assert.deepEqual(app.replaced, ['https://nav.sunnyfan.cn/'], 'normalizes to root origin without path/query/hash');
  assert.equal(app.documentElement.dataset.theme, 'blackgold');
  assert.equal(app.localMap.get('nesthub.newtab.theme'), 'blackgold');
  assert.equal(app.localMap.size, 1, 'only the theme slug is written to localStorage');
});

test('disconnected state pauses auto-redirect even when site remains stored', async () => {
  const app = runNewTab({
    storage: { site: 'https://nav.sunnyfan.cn', autoConnectPaused: true, openOnNewTab: true, theme: 'ocean' }
  });
  await settle();
  assert.equal(app.replaced.length, 0);
  assert.equal(app.documentElement.dataset.state, 'ready');
  assert.match(app.el('heading').textContent, /已断开/);
  assert.equal(app.el('openSite').href, 'https://nav.sunnyfan.cn/');
  assert.equal(app.el('enableRedirect').hidden, true);
});

test('re-enabling redirect on an older fallback tab reads the latest site and never overwrites startupUrl', async () => {
  const app = runNewTab({
    storage: { site: 'https://site-a.example', startupUrl: 'https://site-a.example/', openOnNewTab: false, theme: 'paper' }
  });
  await settle();
  assert.equal(app.replaced.length, 0);
  assert.equal(app.documentElement.dataset.state, 'ready');
  assert.equal(app.el('openSite').href, 'https://site-a.example/');

  // Meanwhile the user switches to site-b in another tab/popup.
  app.stored.connection = { site: 'https://site-b.example', token: 'new-jwt' };
  app.stored.site = 'https://site-b.example';
  app.stored.startupUrl = 'https://site-b.example/';

  await app.el('enableRedirect').handlers.click();
  assert.equal(app.stored.openOnNewTab, true);
  assert.equal(app.stored.startupUrl, 'https://site-b.example/', 'old tab never overwrites newer startupUrl');
  assert.deepEqual(app.replaced, ['https://site-b.example/']);
});

test('re-enable failure surfaces visible error text and re-enables button', async () => {
  const app = runNewTab({
    storage: { site: 'https://nav.sunnyfan.cn', openOnNewTab: false },
    failSet: true
  });
  await settle();
  await app.el('enableRedirect').handlers.click();
  assert.equal(app.el('enableRedirect').disabled, false);
  assert.equal(app.el('hint').classList.has('is-error'), true);
  assert.match(app.el('hint').textContent, /storage write failed|重试/);
});

test('unconfigured extension shows clean local page without redirecting', async () => {
  const app = runNewTab({ storage: {} });
  await settle();
  assert.equal(app.replaced.length, 0);
  assert.equal(app.documentElement.dataset.state, 'ready');
  assert.equal(app.el('actions').hidden, true);
});

test('unsafe, remote plaintext HTTP, or self-looping URLs are rejected while loopback HTTP is allowed', async () => {
  for (const bad of [
    'chrome://newtab/',
    'chrome-extension://abc/newtab.html',
    'edge://newtab/',
    'about:blank',
    'javascript:alert(1)',
    'http://insecure.example/',
    'https://user:pass@evil.example/'
  ]) {
    const app = runNewTab({ storage: { site: bad, openOnNewTab: true, theme: 'coral' } });
    await settle();
    assert.equal(app.replaced.length, 0, `must reject ${bad}`);
    assert.equal(app.documentElement.dataset.theme, 'default2');
    assert.equal(app.documentElement.dataset.state, 'ready');
  }
  const local = runNewTab({ storage: { site: 'http://localhost:5173/admin?x=1', openOnNewTab: true } });
  await settle();
  assert.deepEqual(local.replaced, ['http://localhost:5173/']);
});

test('manifest 2.0.0 keeps the new-tab override, saved corner icons, context menus, optional bookmarks and the nh omnibox keyword', () => {
  const manifest = JSON.parse(fs.readFileSync(path.join(__dirname, '../nesthub/manifest.json'), 'utf8'));
  assert.equal(manifest.version, '2.0.0');
  assert.equal(manifest.chrome_url_overrides.newtab, 'newtab.html');
  assert.deepEqual(manifest.omnibox, { keyword: 'nh' });
  assert.ok(manifest.permissions.includes('contextMenus'));
  assert.ok(!manifest.permissions.includes('tabs'), 'tabs stays optional for the opt-in saved badge and startup');
  assert.ok(!manifest.permissions.includes('bookmarks'), 'bookmarks stays optional for opt-in sync');
  assert.deepEqual(manifest.optional_permissions, ['tabs', 'bookmarks']);
  for (const file of [
    'background.js', 'popup.html', 'popup.js', 'popup.css', 'themes.css', 'newtab.html', 'newtab.js', 'floating.js', 'site-sync.js',
    'icons/icon-saved-16.png', 'icons/icon-saved-32.png', 'icons/icon-saved-48.png', 'icons/icon-saved-128.png'
  ])
    assert.ok(fs.existsSync(path.join(__dirname, '../nesthub', file)), `${file} ships with the extension`);
});
