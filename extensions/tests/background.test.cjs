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
  const openedTabs = [], updatedTabs = [];
  let listener, nextTabId = 1000;
  vm.runInNewContext(source, {
    console, URL, Date: { now: () => clock.now },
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
        onMessage: { addListener: handler => { listener = handler; } }
      },
      permissions: {
        contains: async query => { calls.permissionsContains++; if (hooks.permissionsContains) await hooks.permissionsContains(); return query.permissions ? perms.tabs : perms.origins; },
        onAdded: on('permissions.onAdded'), onRemoved: on('permissions.onRemoved')
      },
      scripting: {
        getRegisteredContentScripts: async () => registered,
        registerContentScripts: async scripts => { if (failRegistration) { failRegistration = false; throw new Error('Registration failed'); } registered.push(...scripts); },
        updateContentScripts: async scripts => { registered.splice(0, registered.length, ...scripts); },
        unregisterContentScripts: async () => { registered.length = 0; },
        executeScript: async target => injected.push(target)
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
  assert.equal((await app.send({ type: 'floating-open' }, webpage)).url, 'chrome-extension://test/popup.html?embedded=1&sourceTab=7');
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

test('all four blank new-tab URLs are taken over via url or pendingUrl, without forcing focus', async () => {
  const app = newTabApp();
  const blanks = ['chrome://newtab/', 'chrome://new-tab-page/', 'edge://newtab/', 'about:newtab'];
  blanks.forEach((url, index) => app.createTab({ id: 10 + index, url }));
  blanks.forEach((pendingUrl, index) => app.createTab({ id: 20 + index, url: '', pendingUrl, active: false }));
  await settle();
  assert.deepEqual(app.updatedTabs.map(update => update.id).sort(), [10, 11, 12, 13, 20, 21, 22, 23]);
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

test('tabs opened by another tab are rejected, including openerTabId 0', async () => {
  const app = newTabApp();
  app.createTab({ id: 50, url: 'chrome://newtab/', openerTabId: 0 });
  app.createTab({ id: 51, url: 'chrome://newtab/', openerTabId: 9 });
  app.createTab({ id: 52, openerTabId: 0 });
  app.updateTab(52, { url: 'chrome://newtab/' });
  app.createTab({ id: 53, pendingUrl: 'about:newtab', openerTabId: 3 });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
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

test('a tab that starts navigating, closes or gains an opener while settings load is left alone', async () => {
  const app = newTabApp();
  app.hooks.tabsGet = async id => {
    const tab = app.tabs.find(tab => tab.id === id);
    if (id === 110) tab.pendingUrl = 'https://typed.example/';
    if (id === 111) app.removeTab(111);
    if (id === 112) tab.openerTabId = 4;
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
