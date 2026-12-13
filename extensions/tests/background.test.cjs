const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname, '../nesthub/background.js'), 'utf8');
/**
 * Loads background.js against a mocked chrome API.
 * options.windows: browser windows ({ id, type, incognito, focused }); defaults to one normal window per tab windowId.
 * options.settings: initial storage values; app.hooks.* can delay or mutate state inside mocked async calls.
 * options.pages: tabId -> { origin, storage } page model read by injected functions (missing tab = not injectable).
 * options.fetch(url, init): returns { status, body } or an Error to throw; without it every request fails like a network error.
 */
function setup(initialTabs = [{ id: 7, url: 'https://example.com/' }], failRegistration = false, options = {}) {
  const listeners = {};
  const on = name => ({ addListener: handler => { (listeners[name] ||= []).push(handler); } });
  const emit = (name, ...args) => (listeners[name] || []).forEach(handler => handler(...args));
  const raw = { connection: { token: 'secret' }, ...options.settings };
  // Top-level writes behave like chrome.storage: they fire storage.onChanged for the local area.
  const storage = new Proxy(raw, {
    set(target, key, value) { const oldValue = target[key]; target[key] = value; emit('storage.onChanged', { [key]: { oldValue, newValue: value } }, 'local'); return true; },
    deleteProperty(target, key) { const oldValue = target[key]; delete target[key]; emit('storage.onChanged', { [key]: { oldValue } }, 'local'); return true; }
  });
  const tabs = initialTabs;
  tabs.forEach(tab => { if (tab.windowId == null) tab.windowId = 1; });
  const browserWindows = options.windows || [...new Set([1, ...tabs.map(tab => tab.windowId)])].map((id, index) => ({ id, type: 'normal', incognito: false, focused: index === 0 }));
  const perms = { tabs: true, origins: true };
  const calls = { storageGet: 0, permissionsContains: 0, windowsGet: 0, windowsGetAll: 0, tabsGet: 0 };
  const hooks = {};
  const clock = { now: 1_000_000 };
  const registered = [], windows = [], injected = [], removed = [];
  const openedTabs = [], updatedTabs = [], fetches = [], broadcasts = [];
  const pages = options.pages || {};
  let listener, nextTabId = 1000;
  vm.runInNewContext(source, {
    console, URL, AbortSignal, crypto,
    Date: class extends Date { static now() { return clock.now; } },
    fetch: async (url, init) => {
      fetches.push({ url, init });
      if (hooks.fetch) await hooks.fetch(url, init);
      const reply = options.fetch ? await options.fetch(url, init) : new TypeError('Failed to fetch');
      if (reply instanceof Error) throw reply;
      return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body };
    },
    chrome: {
      storage: {
        local: {
          setAccessLevel: async () => {},
          get: async () => { calls.storageGet++; if (hooks.storageGet) await hooks.storageGet(); return storage; },
          set: async data => Object.assign(storage, data),
          remove: async keys => keys.forEach(key => delete storage[key])
        },
        onChanged: on('storage.onChanged')
      },
      runtime: {
        getURL: file => `chrome-extension://test/${file}`,
        onInstalled: on('runtime.onInstalled'), onStartup: on('runtime.onStartup'),
        onMessage: { addListener: handler => { listener = handler; } },
        sendMessage: async message => { broadcasts.push(message); }
      },
      permissions: {
        contains: async query => { calls.permissionsContains++; if (hooks.permissionsContains) await hooks.permissionsContains(); return query.permissions ? perms.tabs : perms.origins; },
        onAdded: on('permissions.onAdded'), onRemoved: on('permissions.onRemoved')
      },
      scripting: {
        getRegisteredContentScripts: async (filter = {}) => registered.filter(script => !filter.ids || filter.ids.includes(script.id)),
        registerContentScripts: async scripts => { if (failRegistration) { failRegistration = false; throw new Error('Registration failed'); } registered.push(...scripts); },
        updateContentScripts: async scripts => { for (const script of scripts) registered.splice(registered.findIndex(item => item.id === script.id), 1, script); },
        unregisterContentScripts: async (filter = {}) => { for (let i = registered.length - 1; i >= 0; i--) if (!filter.ids || filter.ids.includes(registered[i].id)) registered.splice(i, 1); },
        executeScript: async details => {
          injected.push(details);
          const page = pages[details.target.tabId];
          if (!page || !details.func) return [];
          // Runs the injected function against the page model, as Chrome would inside that tab.
          const result = vm.runInNewContext('(' + details.func.toString() + ')(...args)', {
            args: details.args || [], location: { origin: page.origin },
            localStorage: { getItem: key => page.storage?.[key] ?? null }
          });
          return [{ result }];
        }
      },
      tabs: {
        create: async options => {
          openedTabs.push(options);
          const tab = { id: nextTabId++, windowId: options.windowId ?? 1, url: options.url };
          tabs.push(tab);
          return { ...tab };
        },
        query: async (query = {}) => tabs.filter(tab => query.windowId == null || tab.windowId === query.windowId),
        get: async id => {
          calls.tabsGet++;
          if (hooks.tabsGet) await hooks.tabsGet(id);
          const tab = tabs.find(tab => tab.id === id);
          if (!tab) throw new Error(`No tab with id: ${id}.`);
          return { ...tab };
        },
        update: async (id, options) => {
          updatedTabs.push({ id, ...options });
          const tab = tabs.find(tab => tab.id === id);
          if (tab) { tab.url = options.url; delete tab.pendingUrl; }
        },
        onCreated: on('tabs.onCreated'), onUpdated: on('tabs.onUpdated'), onRemoved: on('tabs.onRemoved'),
        sendMessage: async (...args) => removed.push(args)
      },
      windows: {
        create: async options => windows.push(options),
        get: async id => {
          calls.windowsGet++;
          const window = browserWindows.find(window => window.id === id);
          if (!window) throw new Error(`No window with id: ${id}.`);
          return { ...window };
        },
        getAll: async (query = {}) => {
          calls.windowsGetAll++;
          return browserWindows
            .filter(window => !query.windowTypes || query.windowTypes.includes(window.type))
            .map(window => ({ ...window, ...(query.populate ? { tabs: tabs.filter(tab => tab.windowId === window.id).map(tab => ({ ...tab })) } : {}) }));
        },
        onCreated: on('windows.onCreated'), onRemoved: on('windows.onRemoved')
      }
    }
  });
  const send = (message, sender) => new Promise(resolve => {
    if (listener(message, sender, resolve) === false) resolve(null);
  });
  const app = {
    storage, registered, windows, injected, removed, send, openedTabs, updatedTabs, tabs, browserWindows, perms, calls, hooks, clock,
    fetches, broadcasts, pages,
    startup: () => emit('runtime.onStartup'),
    createdTab: tab => emit('tabs.onCreated', tab),
    updatedTab: (id, change, tab) => emit('tabs.onUpdated', id, change, tab),
    /** Adds a tab to the browser model, then fires tabs.onCreated like Chrome does. */
    createTab: tab => {
      const created = { windowId: 1, ...tab };
      tabs.push(created);
      emit('tabs.onCreated', { ...created });
      return created;
    },
    /** Applies a change to a known tab, then fires tabs.onUpdated with the updated snapshot. */
    updateTab: (id, change) => {
      const tab = tabs.find(tab => tab.id === id);
      Object.assign(tab, change);
      emit('tabs.onUpdated', id, { ...change }, { ...tab });
    },
    removeTab: id => { tabs.splice(tabs.findIndex(tab => tab.id === id), 1); emit('tabs.onRemoved', id, {}); },
    openWindow: window => { const created = { type: 'normal', incognito: false, focused: false, ...window }; browserWindows.push(created); emit('windows.onCreated', { ...created }); return created; },
    grantTabs: value => { perms.tabs = value; emit(value ? 'permissions.onAdded' : 'permissions.onRemoved', { permissions: ['tabs'] }); },
    emit
  };
  return app;
}
const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve)); };
function deferred() {
  let resolve;
  const promise = new Promise(done => { resolve = done; });
  return { promise, resolve };
}
const nav = 'https://nav.example/';
/** New-tab feature on, saved site configured, a single normal window 1. */
function newTabApp(tabs = [], options = {}) {
  return setup(tabs, false, { ...options, settings: { connection: { token: 'secret', site: 'https://nav.example' }, openOnNewTab: true, ...options.settings } });
}
const popup = { url: 'chrome-extension://test/popup.html' };
const webpage = { tab: { id: 7 }, frameId: 0, url: 'https://example.com/' };

test('opt-in registers floating button, opens original tab collection window and disables injection', async () => {
  const app = setup();
  assert.equal((await app.send({ type: 'floating-toggle', enabled: true }, popup)).ok, true);
  assert.equal(app.registered.length, 1);
  assert.equal(app.registered[0].runAt, 'document_start');
  // Existing installs must also receive the earlier injection timing.
  app.registered[0].runAt = 'document_idle';
  await app.send({ type: 'floating-toggle', enabled: true }, popup);
  assert.equal(app.registered[0].runAt, 'document_start');
  assert.equal(app.injected[0].target.tabId, 7);
  assert.equal((await app.send({ type: 'floating-open' }, webpage)).ok, true);
  assert.match((await app.send({ type: 'floating-open' }, webpage)).url, /^chrome-extension:\/\/test\/popup\.html\?embedded=1&sourceTab=7&floatingNonce=[\w-]{36}$/);
  assert.equal(app.windows.length, 0);
  await app.send({ type: 'floating-toggle', enabled: false }, popup);
  assert.equal(app.registered.length, 0);
  assert.equal(app.removed.length, 1);
  assert.equal((await app.send({ type: 'floating-open' }, webpage)).ok, false);
});

test('startup reuses the blank tab and simultaneous events do not open duplicate pages', async () => {
  const app = setup([{ id: 1, windowId: 1, url: 'chrome://newtab/' }]);
  app.storage.connection.site = 'https://nav.example';
  app.storage.startupUrl = 'https://obsolete.example/';
  app.storage.openOnStartup = true;
  app.startup(); app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 0);
  assert.equal(app.updatedTabs.length, 1);
  assert.equal(app.updatedTabs[0].url, nav);
  assert.equal('active' in app.updatedTabs[0], false);
});

test('new-tab navigation updates only blank tabs and is opt-in', async () => {
  const app = setup();
  app.storage.connection.site = 'https://nav.example';
  app.createTab({ id: 2, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
  app.storage.openOnNewTab = true;
  app.createTab({ id: 3, url: 'chrome://newtab/' });
  app.createTab({ id: 4, url: 'https://work.example/' });
  await settle();
  assert.equal(app.updatedTabs.length, 1);
  assert.equal(app.updatedTabs[0].id, 3);
  assert.equal(app.openedTabs.length, 0);
});

test('startup navigation is opt-in, uses the saved address, and avoids an existing matching tab', async () => {
  const app = setup();
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 0);
  app.storage.openOnStartup = true;
  app.storage.startupUrl = nav;
  app.startup();
  await settle();
  assert.equal(app.openedTabs[0].url, nav);
  app.storage.startupUrl = 'https://example.com/';
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1);
  app.storage.startupUrl = 'javascript:alert(1)';
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1);
});

test('webpage receives only floating settings and cannot change global toggle', async () => {
  const app = setup();
  const result = await app.send({ type: 'floating-state' }, webpage);
  assert.equal(result.connection, undefined);
  assert.equal(JSON.stringify(result).includes('secret'), false);
  assert.equal(await app.send({ type: 'floating-toggle', enabled: true }, webpage), null);
  assert.equal((await app.send({ type: 'floating-position', side: 'right', ratio: 2 }, webpage)).ok, false);
  assert.equal((await app.send({ type: 'floating-position', side: 'left', ratio: 0.3 }, webpage)).ok, true);
  assert.equal(app.storage.floatingPosition.ratio, 0.3);
});

test('bookmark notification reaches only configured site and rejects webpage senders', async () => {
  const app = setup([{id:1,url:'https://nav.example/app/'},{id:2,url:'https://nav.example/other'},{id:3,url:'https://evil.example/app/'}]);
  app.storage.connection.site = 'https://nav.example/app';
  assert.equal(await app.send({type:'bookmark-saved'},webpage),null);
  assert.equal((await app.send({type:'bookmark-saved'},popup)).ok,true);
  assert.deepEqual(app.injected.map(x=>x.target.tabId),[1]);
  assert.equal(app.injected[0].world,'MAIN');
  const events=[], removed=[];
  vm.runInNewContext('('+app.injected[0].func.toString()+')()', {localStorage:{removeItem:k=>removed.push(k)},window:{dispatchEvent:e=>{events.push(e.type);return false}},Event:class{constructor(type){this.type=type}}});
  assert.deepEqual(events,['nesthub-bookmark-saved']);
  assert.deepEqual(removed,['nesthub-portal-cache']);
  let reloads=0;
  vm.runInNewContext('('+app.injected[0].func.toString()+')()', {localStorage:{removeItem(){}},window:{dispatchEvent:()=>true},location:{reload:()=>reloads++},Event:class{}});
  assert.equal(reloads,1,'legacy page reloads when no receiver acknowledges');
});
test('overlapping floating toggles do not register the same content script twice', async () => {
  const app = setup();
  const results = await Promise.all([
    app.send({type: 'floating-toggle', enabled: true}, popup),
    app.send({type: 'floating-toggle', enabled: true}, popup)
  ]);
  assert.ok(results.every(r => r.ok));
  assert.equal(app.registered.length, 1);
});

test('malformed saved navigation address does not crash new-tab handling', async () => {
  const app = setup();
  app.storage.openOnNewTab = true;
  app.storage.connection.site = 'not a url';
  app.createTab({id: 30, url: 'chrome://newtab/'});
  await settle();
  assert.equal(app.updatedTabs.length, 0);
});


test('combined settings save persists all options and registers the floating script', async () => {
  const app = setup();
  const result = await app.send({ type: 'settings-save', settings: { openOnStartup: true, openOnNewTab: true, startupUrl: 'https://nest.example/', floatingEnabled: true } }, popup);
  assert.equal(result.ok, true);
  assert.equal(app.storage.openOnStartup, true);
  assert.equal(app.storage.openOnNewTab, true);
  assert.equal(app.storage.floatingEnabled, true);
  assert.equal(app.registered.length, 1);
});


test('registration failure rolls back all combined settings', async () => {
  const app = setup([], true);
  Object.assign(app.storage, { openOnStartup: false, openOnNewTab: false, floatingEnabled: false, startupUrl: 'https://old.example/' });
  const result = await app.send({ type: 'settings-save', settings: { openOnStartup: true, openOnNewTab: true, startupUrl: 'https://new.example/', floatingEnabled: true } }, popup);
  assert.equal(result.ok, false);
  assert.equal(app.storage.openOnStartup, false);
  assert.equal(app.storage.openOnNewTab, false);
  assert.equal(app.storage.floatingEnabled, false);
  assert.equal(app.storage.startupUrl, 'https://old.example/');
});

test('browser new-tab URLs (including third-party NTP and transient about:blank) are taken over without forcing focus', async () => {
  const app = newTabApp();
  const blanks = ['chrome://newtab/', 'chrome://new-tab-page/', 'chrome://new-tab-page-third-party/', 'edge://newtab/', 'edge://new-tab-page-third-party/', 'about:newtab'];
  blanks.forEach((url, index) => app.createTab({ id: 10 + index, url }));
  blanks.forEach((pendingUrl, index) => app.createTab({ id: 20 + index, url: '', pendingUrl, active: false }));
  app.createTab({ id: 30, url: 'about:blank', pendingUrl: 'chrome://newtab/' });
  app.createTab({ id: 31, url: 'chrome://newtab' });
  await settle();
  assert.deepEqual(
    app.updatedTabs.map(update => update.id).sort((a, b) => a - b),
    [10, 11, 12, 13, 14, 15, 20, 21, 22, 23, 24, 25, 30, 31]
  );
  assert.ok(app.updatedTabs.every(update => update.url === nav && !('active' in update)));
});

test('about:blank, window.open and OAuth popup redirects are never taken over', async () => {
  const app = newTabApp();
  app.createTab({ id: 40, url: 'about:blank' });
  app.createTab({ id: 41, url: '', pendingUrl: 'about:blank' });
  app.createTab({ id: 42 });
  app.updateTab(42, { url: 'about:blank' });
  app.updateTab(42, { url: 'https://accounts.example/oauth/authorize' });
  app.updateTab(42, { url: 'chrome://newtab/' });
  app.createTab({ id: 43, url: 'about:blank' });
  app.updateTab(43, { url: 'https://pay.example/checkout' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
});

test('tabs with openerTabId redirect only for explicit browser new-tab pages, never for webpage popups', async () => {
  const app = newTabApp();
  // "New tab to the right" / tab-group "+" have openerTabId with an explicit browser NTP URL.
  app.createTab({ id: 50, url: 'chrome://newtab/', openerTabId: 0 });
  app.createTab({ id: 51, pendingUrl: 'chrome://newtab/', openerTabId: 9 });
  app.createTab({ id: 52, openerTabId: 0 });
  app.updateTab(52, { url: 'chrome://newtab/' });
  // Webpage window.open / OAuth popups carry about:blank or http(s) URLs and must never be taken over.
  app.createTab({ id: 53, url: 'about:blank', openerTabId: 3 });
  app.createTab({ id: 54, pendingUrl: 'https://accounts.example/oauth', openerTabId: 3 });
  app.createTab({ id: 55, openerTabId: 3 });
  app.updateTab(55, { url: 'about:blank' });
  app.updateTab(55, { url: 'https://pay.example/checkout' });
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => update.id).sort((a, b) => a - b), [50, 51, 52]);
});

test('popup, app, devtools and incognito windows or tabs are rejected', async () => {
  const app = newTabApp([], { windows: [
    { id: 1, type: 'normal', incognito: false, focused: true },
    { id: 2, type: 'popup', incognito: false },
    { id: 3, type: 'app', incognito: false },
    { id: 4, type: 'devtools', incognito: false },
    { id: 5, type: 'normal', incognito: true }
  ] });
  for (const windowId of [2, 3, 4, 5, 99]) app.createTab({ id: 60 + windowId, windowId, url: 'chrome://newtab/' });
  app.createTab({ id: 70, windowId: 1, url: 'chrome://newtab/', incognito: true });
  app.createTab({ id: 71, windowId: 1, incognito: true });
  app.updateTab(71, { url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
  app.createTab({ id: 72, windowId: 1, url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => update.id), [72]);
});

test('a blank url mixed with a real pendingUrl (or the reverse) is rejected', async () => {
  const app = newTabApp();
  app.createTab({ id: 80, url: 'chrome://newtab/', pendingUrl: 'https://site.example/' });
  app.createTab({ id: 81, url: 'https://site.example/', pendingUrl: 'chrome://newtab/' });
  app.createTab({ id: 82, url: 'chrome://newtab/', pendingUrl: 'about:blank' });
  app.createTab({ id: 83 });
  app.updateTab(83, { url: 'chrome://newtab/', pendingUrl: 'https://site.example/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
});

test('an address-less new tab is decided once by its first address, within the TTL', async () => {
  const app = newTabApp();
  app.createTab({ id: 90 });
  app.updateTab(90, { status: 'loading' });
  app.updateTab(90, { url: 'chrome://newtab/' });
  app.createTab({ id: 91 });
  app.updateTab(91, { url: 'https://real.example/' });
  app.updateTab(91, { url: 'chrome://newtab/' });
  app.createTab({ id: 92 });
  app.clock.now += 4001;
  app.updateTab(92, { url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => update.id), [90]);
  // The redirected tab is not taken over again when it later shows a new-tab page.
  app.updateTab(90, { url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 1);
});

test('existing tabs navigating to a new-tab page are never taken over', async () => {
  const app = newTabApp([{ id: 100, url: 'https://old.example/' }]);
  app.updateTab(100, { url: 'chrome://newtab/' });
  app.updatedTab(101, { url: 'chrome://newtab/' }, { id: 101, windowId: 1, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
});

test('a tab that starts navigating, closes or turns into about:blank while settings load is left alone', async () => {
  const app = newTabApp();
  app.hooks.tabsGet = async id => {
    const tab = app.tabs.find(tab => tab.id === id);
    if (id === 110) tab.pendingUrl = 'https://typed.example/';
    if (id === 111) app.removeTab(111);
    if (id === 112) tab.url = 'https://redirected.example/';
    if (id === 113) tab.url = 'about:blank';
  };
  for (const id of [110, 111, 112, 113]) app.createTab({ id, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
});

test('openOnStartup alone never takes over later windows or new tabs', async () => {
  const app = setup([{ id: 120, windowId: 1, url: 'https://restored.example/' }], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1);
  app.openWindow({ id: 2 });
  app.createTab({ id: 121, windowId: 2, url: 'chrome://newtab/' });
  app.createTab({ id: 122, windowId: 1, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
  assert.equal(app.openedTabs.length, 1);
});

test('startup without a ready window waits once for the first normal window only', async () => {
  const app = setup([], false, { windows: [], settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length + app.updatedTabs.length, 0);
  app.openWindow({ id: 3, type: 'popup' });
  app.openWindow({ id: 4 });
  app.createTab({ id: 130, windowId: 3, url: 'chrome://newtab/' });
  app.createTab({ id: 131, windowId: 4 });
  app.updateTab(131, { url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => update.id), [131]);
  app.openWindow({ id: 5 });
  app.createTab({ id: 132, windowId: 5, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 1);
});

test('startup wait is cleared by a real first tab or by expiry', async () => {
  const settings = { connection: { site: 'https://nav.example' }, openOnStartup: true };
  const linked = setup([], false, { windows: [], settings });
  linked.startup();
  await settle();
  linked.openWindow({ id: 6 });
  linked.createTab({ id: 140, windowId: 6, url: 'https://clicked-link.example/' });
  linked.createTab({ id: 141, windowId: 6, url: 'chrome://newtab/' });
  await settle();
  assert.equal(linked.updatedTabs.length, 0);
  const late = setup([], false, { windows: [], settings });
  late.startup();
  await settle();
  late.clock.now += 8001;
  late.openWindow({ id: 7 });
  late.createTab({ id: 142, windowId: 7, url: 'chrome://newtab/' });
  await settle();
  assert.equal(late.updatedTabs.length, 0);
});

test('concurrent startup, created and updated events produce a single redirect', async () => {
  for (const openOnNewTab of [false, true]) {
    const app = setup([], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true, openOnNewTab } });
    app.createTab({ id: 150, url: 'chrome://newtab/' });
    app.startup();
    app.updatedTab(150, { url: 'chrome://newtab/' }, { id: 150, windowId: 1, url: 'chrome://newtab/' });
    app.startup();
    await settle();
    assert.deepEqual(app.updatedTabs.map(update => update.id), [150], `openOnNewTab=${openOnNewTab}`);
    assert.equal(app.openedTabs.length, 0);
  }
});

test('session restore keeps restored tabs and opens exactly one navigation tab', async () => {
  const restored = [{ id: 160, windowId: 1, url: 'https://a.example/' }, { id: 161, windowId: 1, url: 'about:blank' }, { id: 162, windowId: 2, url: 'https://b.example/' }];
  const app = setup(restored, false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup(); app.startup();
  await settle();
  assert.equal(app.updatedTabs.length, 0);
  assert.deepEqual(app.openedTabs.map(({ url, windowId, active }) => ({ url, windowId, active })), [{ url: nav, windowId: 1, active: undefined }]);
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1, 'an already open navigation page is not duplicated');
});

test('navigation cache is invalidated by storage and permission changes only', async () => {
  const app = newTabApp();
  app.createTab({ id: 170, url: 'chrome://newtab/' });
  await settle();
  const reads = app.calls.storageGet;
  app.emit('storage.onChanged', { theme: { newValue: 'dark' } }, 'local');
  app.emit('storage.onChanged', { openOnNewTab: { newValue: false } }, 'sync');
  app.createTab({ id: 171, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.calls.storageGet, reads, 'unrelated changes keep the cache');
  app.storage.openOnNewTab = false;
  app.createTab({ id: 172, url: 'chrome://newtab/' });
  await settle();
  app.storage.openOnNewTab = true;
  app.grantTabs(false);
  app.createTab({ id: 173, url: 'chrome://newtab/' });
  await settle();
  app.grantTabs(true);
  app.storage.connection = { site: 'https://moved.example' };
  app.createTab({ id: 174, url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => [update.id, update.url]), [[170, nav], [171, nav], [174, 'https://moved.example/']]);
});

test('a settings load that finishes after an invalidation never overwrites newer settings', async () => {
  const app = newTabApp();
  const gate = deferred();
  app.hooks.storageGet = () => { app.hooks.storageGet = null; return gate.promise; };
  app.createTab({ id: 180, url: 'chrome://newtab/' });
  await settle();
  app.storage.openOnNewTab = false;
  gate.resolve();
  await settle();
  app.createTab({ id: 181, url: 'chrome://newtab/' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
  assert.equal(app.calls.storageGet, 2);
});

test('hot path: a cached config and window skip storage, permission and window IPCs', async () => {
  const app = newTabApp();
  app.createTab({ id: 190, url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual([app.calls.storageGet, app.calls.permissionsContains, app.calls.windowsGet], [1, 1, 1]);
  app.createTab({ id: 191, url: 'chrome://newtab/' });
  app.createTab({ id: 192, url: 'chrome://newtab/' });
  await settle();
  assert.deepEqual([app.calls.storageGet, app.calls.permissionsContains, app.calls.windowsGet], [1, 1, 1]);
  assert.equal(app.updatedTabs.length, 3);
  const cold = setup([], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  const order = [];
  cold.hooks.storageGet = async () => { order.push('storage'); await new Promise(resolve => setImmediate(resolve)); };
  cold.hooks.permissionsContains = async () => { order.push('permissions'); };
  cold.startup();
  assert.equal(cold.calls.windowsGetAll, 1, 'windows are queried without waiting for settings');
  assert.deepEqual(order, ['storage', 'permissions']);
});

// ---- Round 2: login-state acquisition, renewal and real-time website sync ----
const site = 'https://nest.example';
const future = '2030-01-01T00:00:00.000Z';
const portalFor = tenantId => ({ isAuthenticated: true, canEdit: true, tenant: { id: tenantId, name: '空间' }, editor: { categoryOptions: [{ id: `${tenantId}-c`, name: '工具', level: 0 }] } });
const loggedIn = (token, expiresAt = future) => ({ origin: site, storage: { 'nesthub.token': token, 'nesthub.expiresAt': expiresAt } });
const bearer = init => init.headers.Authorization.replace('Bearer ', '');
/** Fake NestHub API: tokens maps a bearer token to its tenant; renew maps a token to { status?, body } or an Error. */
function nestApi({ tokens = {}, renew = {} } = {}) {
  return (url, init) => {
    const token = bearer(init);
    if (url === `${site}/api/portal?publicView=false`) {
      return tokens[token] ? { status: 200, body: portalFor(tokens[token]) } : { status: 200, body: { isAuthenticated: false, canEdit: false, tenant: { id: 'public', name: '公开' } } };
    }
    if (url === `${site}/api/auth/renew` && init.method === 'POST') {
      const reply = renew[token];
      if (reply instanceof Error) return reply;
      return reply || { status: 401, body: {} };
    }
    return { status: 404, body: null };
  };
}
function sessionApp({ tabs = [{ id: 9, url: `${site}/home`, active: true }], settings = {}, pages = {}, api = {} } = {}) {
  return setup(tabs, false, { settings: { connection: undefined, ...settings }, pages, fetch: nestApi(api) });
}
const websiteConnection = (extra = {}) => ({ site, token: 'old-token', authMode: 'session', source: 'website', expiresAtUtc: future, tenantId: 't1', sessionVersion: 3, ...extra });
const oldCache = { site, tenantId: 't1', sessionVersion: 3, tenant: { id: 't1', name: '空间' }, editor: { categoryOptions: [] } };
const siteTab = { tab: { id: 9, url: `${site}/home` }, frameId: 0, url: `${site}/home`, origin: site };
const hasToken = value => JSON.stringify(value ?? null).includes('token');

test('popup open auto-connects from an authorized bound site tab with zero clicks', async () => {
  const app = sessionApp({ tabs: [{ id: 8, url: 'https://other.example/' }, { id: 9, url: `${site}/home` }], settings: { site }, pages: { 8: loggedIn('foreign'), 9: loggedIn('web-token') }, api: { tokens: { 'web-token': 't1' } } });
  const result = await app.send({ type: 'session-sync' }, popup);
  assert.equal(result.ok, true);
  assert.deepEqual({ ...app.storage.connection }, { site, token: 'web-token', authMode: 'session', source: 'website', expiresAtUtc: future, tenantId: 't1', sessionVersion: 1 });
  assert.equal(result.portal.tenant.id, 't1');
  assert.deepEqual(app.injected.map(details => details.target.tabId), [9], 'unrelated tabs are never read');
  assert.equal(app.injected[0].world, undefined, 'tokens are read in the isolated world');
  assert.ok(app.fetches.every(({ init }) => init.credentials === 'omit' && init.redirect === 'error'));
  assert.equal(hasToken(app.storage.categoryCache), false, 'categoryCache never stores a token');
  assert.deepEqual({ ...app.storage.categoryCache, tenant: undefined, editor: undefined }, { site, tenantId: 't1', sessionVersion: 1, tenant: undefined, editor: undefined });
  await settle();
  const script = app.registered.find(item => item.id === 'nesthub-site-sync');
  assert.deepEqual([...script.matches], [`${site}/*`]);
});

test('a page whose real origin differs from the bound site is never trusted', async () => {
  const app = sessionApp({ settings: { site }, pages: { 9: { origin: 'https://evil.example', storage: { 'nesthub.token': 'planted' } } }, api: { tokens: { planted: 't1' } } });
  const result = await app.send({ type: 'session-sync' }, popup);
  assert.equal(result.status, 'signed-out');
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.fetches.length, 0);
});

test('without a configured site the activeTab probe binds an editable NestHub page', async () => {
  const found = 'https://found.example';
  const app = setup([{ id: 5, url: `${found}/dash` }], false, {
    settings: { connection: undefined },
    pages: { 5: { origin: found, storage: { 'nesthub.token': 'tab-token' } } },
    fetch: (url, init) => url === `${found}/api/portal?publicView=false` && bearer(init) === 'tab-token' ? { status: 200, body: portalFor('t9') } : { status: 404, body: null }
  });
  const result = await app.send({ type: 'session-sync', tabId: 5 }, popup);
  assert.equal(result.ok, true);
  assert.equal(app.storage.site, found);
  assert.equal(app.storage.startupUrl, `${found}/`);
  assert.equal(app.storage.connection.source, 'website');
  assert.equal(app.storage.connection.tenantId, 't9');
});

test('the activeTab probe fails silently on non-NestHub pages', async () => {
  const pages = {
    6: { origin: 'https://news.example', storage: {} },
    7: { origin: 'https://blog.example', storage: { 'nesthub.token': 'look-alike' } },
    8: { origin: 'http://plain.example', storage: { 'nesthub.token': 'clear-text' } }
  };
  const tabs = [{ id: 6, url: 'https://news.example/' }, { id: 7, url: 'https://blog.example/' }, { id: 8, url: 'http://plain.example/' }, { id: 10, url: 'chrome://settings/' }];
  const app = setup(tabs, false, { settings: { connection: undefined }, pages, fetch: () => ({ status: 404, body: null }) });
  for (const tabId of [6, 7, 8, 10, 99]) assert.deepEqual({ ...await app.send({ type: 'session-sync', tabId }, popup) }, { ok: false, status: 'not-nesthub' });
  assert.deepEqual(app.fetches.map(item => item.url), ['https://blog.example/api/portal?publicView=false'], 'only a page holding a token is validated, never over plain HTTP');
  assert.equal(app.storage.site, undefined);
  assert.equal(app.storage.connection, undefined);
  const offline = setup([{ id: 5, url: `${site}/` }], false, { settings: { connection: undefined }, pages: { 5: loggedIn('tab-token') } });
  const detected = await offline.send({ type: 'session-sync', tabId: 5 }, popup);
  assert.deepEqual({ ...detected }, { ok: false, status: 'detected', site });
  assert.equal(offline.storage.connection, undefined);
});

test('manual disconnect pause prevents automatic reconnection from tabs and website events', async () => {
  const app = sessionApp({ settings: { site, autoConnectPaused: true }, pages: { 9: loggedIn('web-token') }, api: { tokens: { 'web-token': 't1' } } });
  assert.equal((await app.send({ type: 'session-sync' }, popup)).status, 'paused');
  assert.equal((await app.send({ type: 'site-auth-changed', authenticated: true }, siteTab)).ok, true);
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.fetches.length, 0);
});

test('401 recovery prefers a fresher token from an open bound tab', async () => {
  const app = sessionApp({ settings: { site, connection: websiteConnection(), categoryCache: oldCache }, pages: { 9: loggedIn('fresh-token') }, api: { tokens: { 'fresh-token': 't1' } } });
  const result = await app.send({ type: 'session-recover', token: 'old-token' }, popup);
  assert.equal(result.ok, true);
  assert.equal(result.changed, false);
  assert.equal(app.storage.connection.token, 'fresh-token');
  assert.equal(app.storage.connection.sessionVersion, 3, 'same account and tenant keep the session version');
  assert.equal(app.fetches.some(item => item.url.endsWith('/auth/renew')), false);
  assert.equal(hasToken(app.storage.categoryCache), false);
  assert.ok(app.broadcasts.some(message => message.type === 'session-updated'));
});

test('anonymous website token falls back to a single renew shared by concurrent recoveries', async () => {
  const gate = deferred();
  const app = sessionApp({
    settings: { site, connection: websiteConnection(), categoryCache: oldCache, lastCategory: 'x' },
    pages: { 9: loggedIn('stale-tab-token') },
    api: { renew: { 'old-token': { status: 200, body: { token: 'renewed-token', expiresAtUtc: '2031-01-01T00:00:00Z', user: { id: 'u1' }, tenant: { id: 't1' } } } } }
  });
  app.hooks.fetch = url => url.endsWith('/auth/renew') ? gate.promise : null;
  const pending = [app.send({ type: 'session-recover', token: 'old-token' }, popup), app.send({ type: 'session-recover', token: 'old-token' }, popup)];
  await settle();
  gate.resolve();
  const results = await Promise.all(pending);
  assert.ok(results.every(result => result.ok && result.connection.token === 'renewed-token'));
  assert.equal(app.fetches.filter(item => item.url === `${site}/api/auth/renew`).length, 1);
  assert.equal(app.fetches.find(item => item.url.endsWith('/auth/renew')).init.method, 'POST');
  assert.equal(app.storage.connection.expiresAtUtc, '2031-01-01T00:00:00Z');
  assert.equal(app.storage.connection.sessionVersion, 3);
  assert.equal(app.storage.categoryCache, oldCache, 'same tenant keeps its categories');
  assert.equal(app.storage.lastCategory, 'x');
  const late = await app.send({ type: 'session-recover', token: 'old-token' }, popup);
  assert.equal(late.connection.token, 'renewed-token', 'late callers reuse the completed recovery');
  assert.equal(app.fetches.filter(item => item.url.endsWith('/auth/renew')).length, 1);
});

test('an account or tenant switch during recovery bumps the session and clears categories', async () => {
  const app = sessionApp({
    tabs: [], settings: { site, connection: websiteConnection(), categoryCache: oldCache, lastCategory: 't1-c' },
    api: { renew: { 'old-token': { status: 200, body: { token: 'switched-token', expiresAtUtc: future, tenant: { id: 't2' } } } } }
  });
  const result = await app.send({ type: 'session-recover', token: 'old-token' }, popup);
  assert.equal(result.ok, true);
  assert.equal(result.changed, true);
  assert.equal(app.storage.connection.tenantId, 't2');
  assert.equal(app.storage.connection.sessionVersion, 4);
  assert.equal(app.storage.categoryCache, undefined);
  assert.equal(app.storage.lastCategory, undefined);
});

test('explicit rejection clears the token and categories but keeps the bound site', async () => {
  for (const expiresAtUtc of [future, '1970-01-01T00:00:00Z']) {
    const app = sessionApp({ tabs: [], settings: { site, startupUrl: `${site}/`, connection: websiteConnection({ expiresAtUtc }), categoryCache: oldCache }, api: { renew: { 'old-token': { status: 403, body: {} } } } });
    const result = await app.send({ type: 'session-recover', token: 'old-token' }, popup);
    assert.deepEqual({ ...result }, { ok: false, status: 'rejected' });
    assert.equal(app.storage.connection, undefined);
    assert.equal(app.storage.categoryCache, undefined);
    assert.equal(app.storage.site, site);
    assert.equal(app.storage.startupUrl, `${site}/`);
    assert.equal(app.fetches.length, expiresAtUtc === future ? 1 : 0, 'an expired token is not sent to renew');
  }
});

test('network errors, timeouts and 5xx keep the saved connection', async () => {
  const timeout = Object.assign(new Error('timed out'), { name: 'TimeoutError' });
  for (const reply of [new TypeError('Failed to fetch'), timeout, { status: 503, body: {} }, { status: 500, body: null }]) {
    const app = sessionApp({ tabs: [], settings: { site, connection: websiteConnection(), categoryCache: oldCache }, api: { renew: { 'old-token': reply } } });
    const result = await app.send({ type: 'session-recover', token: 'old-token' }, popup);
    assert.equal(result.ok, false);
    assert.equal(result.status, 'unavailable');
    assert.ok(result.error);
    assert.equal(app.storage.connection.token, 'old-token');
    assert.equal(app.storage.categoryCache, oldCache);
  }
});

test('API keys are never renewed, replaced or cleared by session recovery', async () => {
  const apiKey = { site, token: 'nh_key', authMode: 'apiKey', source: 'manual', tenantId: 't1', sessionVersion: 1 };
  const app = sessionApp({ settings: { site, connection: apiKey }, pages: { 9: loggedIn('web-token') }, api: { tokens: { 'web-token': 't1' } } });
  const result = await app.send({ type: 'session-recover', token: 'nh_key' }, popup);
  assert.equal(result.status, 'invalid-key');
  assert.equal(app.storage.connection.token, 'nh_key');
  assert.equal(app.fetches.length, 0);
});

test('legacy { site, token } connections are recovered as manual sessions', async () => {
  const app = sessionApp({ tabs: [], settings: { connection: { site, token: 'legacy' } }, api: { renew: { legacy: { status: 200, body: { token: 'renewed', expiresAtUtc: future, tenant: { id: 't1' } } } } } });
  const result = await app.send({ type: 'session-recover', token: 'legacy' }, popup);
  assert.equal(result.ok, true);
  assert.deepEqual({ ...app.storage.connection }, { site, token: 'renewed', authMode: 'session', source: 'manual', expiresAtUtc: future, tenantId: 't1', sessionVersion: 1 });
});

test('popup open proactively renews a session expiring within 7 days', async () => {
  const soon = new Date(1_000_000 + 86400000).toISOString();
  const app = sessionApp({ tabs: [], settings: { site, connection: websiteConnection({ expiresAtUtc: soon }) }, api: { renew: { 'old-token': { status: 200, body: { token: 'renewed', expiresAtUtc: future, tenant: { id: 't1' } } } } } });
  const result = await app.send({ type: 'session-sync' }, popup);
  assert.equal(result.status, 'renewed');
  assert.equal(app.storage.connection.token, 'renewed');
  const fresh = sessionApp({ tabs: [], settings: { site, connection: websiteConnection() } });
  assert.equal((await fresh.send({ type: 'session-sync' }, popup)).status, 'connected');
  assert.equal(fresh.fetches.length, 0);
});

test('explicit website logout clears only a website session and notifies open popups', async () => {
  const app = sessionApp({ settings: { site, connection: websiteConnection(), categoryCache: oldCache }, pages: { 9: { origin: site, storage: {} } } });
  const reply = await app.send({ type: 'site-auth-changed', authenticated: false }, siteTab);
  assert.deepEqual({ ...reply }, { ok: true }, 'webpages never receive connection details');
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.storage.categoryCache, undefined);
  assert.equal(app.storage.site, site);
  assert.ok(app.broadcasts.some(message => message.type === 'session-updated'));
  for (const connection of [{ site, token: 'nh_key', authMode: 'apiKey', source: 'manual' }, websiteConnection({ source: 'manual' })]) {
    const kept = sessionApp({ settings: { site, connection }, pages: { 9: { origin: site, storage: {} } } });
    await kept.send({ type: 'site-auth-changed', authenticated: false }, siteTab);
    assert.equal(kept.storage.connection.token, connection.token);
    assert.equal(kept.broadcasts.length, 0);
  }
});

test('website login connects or switches the session after verifying the token itself', async () => {
  const app = sessionApp({ settings: { site }, pages: { 9: loggedIn('web-token') }, api: { tokens: { 'web-token': 't1', 'other-account': 't2' } } });
  await app.send({ type: 'site-auth-changed', authenticated: true }, siteTab);
  assert.equal(app.storage.connection.token, 'web-token');
  assert.equal(app.storage.connection.source, 'website');
  app.storage.categoryCache = { ...oldCache, sessionVersion: 1 };
  app.pages[9] = loggedIn('other-account');
  await app.send({ type: 'site-auth-changed', authenticated: true }, siteTab);
  assert.equal(app.storage.connection.tenantId, 't2');
  assert.equal(app.storage.connection.sessionVersion, 2);
  assert.equal(app.storage.categoryCache, undefined, 'a switched account never reuses old categories');
  const anonymous = sessionApp({ settings: { site }, pages: { 9: loggedIn('not-accepted') }, api: { tokens: {} } });
  await anonymous.send({ type: 'site-auth-changed', authenticated: true }, siteTab);
  assert.equal(anonymous.storage.connection, undefined, 'a token the server treats as anonymous is ignored');
});

test('forged site-auth-changed from other origins, subframes or webpages is rejected', async () => {
  const forged = [
    { tab: { id: 4, url: 'https://evil.example/' }, frameId: 0, url: 'https://evil.example/', origin: 'https://evil.example' },
    { ...siteTab, frameId: 2 },
    { ...siteTab, origin: 'https://evil.example' },
    { frameId: 0, url: `${site}/` }
  ];
  const app = sessionApp({ tabs: [{ id: 4, url: 'https://evil.example/' }, { id: 9, url: `${site}/` }], settings: { site, connection: websiteConnection() }, pages: { 4: { origin: 'https://evil.example', storage: {} }, 9: { origin: site, storage: {} } } });
  for (const sender of forged) assert.equal((await app.send({ type: 'site-auth-changed', authenticated: false }, sender))?.ok ?? false, false);
  assert.equal(app.injected.length, 0);
  assert.equal(app.storage.connection.token, 'old-token');
  for (const type of ['session-recover', 'session-sync', 'floating-claim']) assert.equal(await app.send({ type }, siteTab), null, `${type} is popup-only`);
  assert.equal(await app.send({ type: 'site-auth-changed', authenticated: false }, popup), null, 'popups cannot fake website events');
});

test('site-sync.js is registered only for the bound site while its permission is granted', async () => {
  const app = sessionApp({ tabs: [{ id: 9, url: `${site}/home` }, { id: 4, url: 'https://evil.example/' }], settings: { site, connection: websiteConnection() } });
  app.emit('runtime.onInstalled');
  await settle();
  let script = app.registered.find(item => item.id === 'nesthub-site-sync');
  assert.deepEqual([...script.matches], [`${site}/*`]);
  assert.equal(script.allFrames, false);
  assert.deepEqual(app.injected.filter(details => details.files).map(details => [details.target.tabId, ...details.files]), [[9, 'site-sync.js']]);
  app.storage.connection = websiteConnection({ site: 'https://moved.example' });
  await settle();
  script = app.registered.find(item => item.id === 'nesthub-site-sync');
  assert.deepEqual([...script.matches], ['https://moved.example/*']);
  assert.equal(app.registered.filter(item => item.id === 'nesthub-site-sync').length, 1);
  app.perms.origins = false;
  app.emit('permissions.onRemoved', { origins: ['https://moved.example/*'] });
  await settle();
  assert.equal(app.registered.some(item => item.id === 'nesthub-site-sync'), false);
});

test('site-sync.js forwards only a token-free hint on auth events', async () => {
  const code = fs.readFileSync(path.join(__dirname, '../nesthub/site-sync.js'), 'utf8');
  const listeners = {}, sent = [];
  const timers = [];
  const context = {
    localStorage: { getItem: key => key === 'nesthub.token' ? 'super-secret' : null },
    window: { addEventListener: (name, handler) => { listeners[name] = handler; } },
    chrome: { runtime: { sendMessage: async message => { sent.push(message); } } },
    setTimeout: handler => { timers.push(handler); return timers.length; }, clearTimeout: () => {}
  };
  context.globalThis = context;
  vm.runInNewContext(code, context);
  vm.runInNewContext(code, context);
  listeners['nesthub-auth-changed']({});
  listeners.storage({ key: 'unrelated' });
  listeners.storage({ key: 'nesthub.token' });
  timers.at(-1)();
  assert.equal(timers.length, 2, 'unrelated storage keys are ignored and reinjection adds no listeners');
  assert.equal(JSON.stringify(sent), JSON.stringify([{ type: 'site-auth-changed', authenticated: true }]));
  assert.equal(JSON.stringify(sent).includes('super-secret'), false);
});

test('embedded panels get a one-time nonce bound to their source tab', async () => {
  const app = setup([{ id: 7, url: 'https://example.com/' }], false, { settings: { floatingEnabled: true } });
  const { url } = await app.send({ type: 'floating-open' }, webpage);
  const nonce = new URL(url).searchParams.get('floatingNonce');
  const panel = { url, tab: { id: 7 }, frameId: 3 };
  assert.equal((await app.send({ type: 'floating-claim', sourceTab: 8, nonce }, panel)).ok, false, 'another tab cannot be claimed');
  const second = new URL((await app.send({ type: 'floating-open' }, webpage)).url).searchParams.get('floatingNonce');
  assert.equal((await app.send({ type: 'floating-claim', sourceTab: 7, nonce: second }, { ...panel, tab: { id: 4 } })).ok, false, 'a panel hosted in another tab is rejected');
  const third = new URL((await app.send({ type: 'floating-open' }, webpage)).url).searchParams.get('floatingNonce');
  assert.equal((await app.send({ type: 'floating-claim', sourceTab: 7, nonce: third }, panel)).ok, true);
  assert.equal((await app.send({ type: 'floating-claim', sourceTab: 7, nonce: third }, panel)).ok, false, 'nonces are single use');
  const expired = new URL((await app.send({ type: 'floating-open' }, webpage)).url).searchParams.get('floatingNonce');
  app.clock.now += 60001;
  assert.equal((await app.send({ type: 'floating-claim', sourceTab: 7, nonce: expired }, panel)).ok, false, 'nonces expire');
});
