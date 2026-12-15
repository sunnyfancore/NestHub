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
  const calls = { storageGet: 0, navStorageGet: 0, permissionsContains: 0, windowsGet: 0, windowsGetAll: 0, tabsGet: 0 };
  const hooks = {};
  const clock = { now: 1_000_000 };
  const registered = [], windows = [], injected = [], removed = [];
  const openedTabs = [], updatedTabs = [], fetches = [], broadcasts = [];
  const pages = options.pages || {};
  // v1.8.0 surfaces: context menus, omnibox suggestions, toolbar badges and fake timers for the 2 s badge flash.
  const menus = [], suggestions = [], badges = [], icons = [], titles = [], timers = [];
  let defaultSuggestion = null;
  let listener, nextTabId = 1000;
  vm.runInNewContext(source, {
    console, URL, AbortSignal, crypto, Intl,
    // Short startup re-checks run on the next tick; the 2 s badge flash is captured so tests control it.
    setTimeout: (fn, ms) => { if (ms < 1000) { setImmediate(fn); return null; } const timer = { fn, ms, cleared: false }; timers.push(timer); return timer; },
    clearTimeout: timer => { if (timer && typeof timer === 'object' && 'cleared' in timer) timer.cleared = true; else clearTimeout(timer); },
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
          get: async keys => { calls.storageGet++; if (Array.isArray(keys) && keys.includes('openOnStartup')) calls.navStorageGet++; if (hooks.storageGet) await hooks.storageGet(keys); return storage; },
          set: async data => Object.assign(storage, data),
          remove: async keys => keys.forEach(key => delete storage[key])
        },
        onChanged: on('storage.onChanged')
      },
      contextMenus: {
        removeAll: async () => { menus.length = 0; },
        create: (item, callback) => { menus.push(item); callback?.(); },
        onClicked: on('contextMenus.onClicked')
      },
      omnibox: {
        setDefaultSuggestion: value => { defaultSuggestion = value; },
        onInputChanged: on('omnibox.onInputChanged'), onInputEntered: on('omnibox.onInputEntered')
      },
      action: {
        setIcon: async value => { icons.push({ ...value }); },
        setBadgeText: async value => { badges.push({ ...value }); },
        setBadgeBackgroundColor: async () => {},
        setBadgeTextColor: async () => {},
        setTitle: async value => { titles.push({ ...value }); }
      },
      runtime: {
        lastError: undefined,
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
          if (typeof id === 'object') { options = id; id = undefined; }
          updatedTabs.push({ id, ...options });
          const tab = tabs.find(tab => tab.id === id);
          if (tab) { tab.url = options.url; delete tab.pendingUrl; }
        },
        onCreated: on('tabs.onCreated'), onUpdated: on('tabs.onUpdated'), onRemoved: on('tabs.onRemoved'), onActivated: on('tabs.onActivated'),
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
    fetches, broadcasts, pages, menus, suggestions, badges, icons, titles, timers,
    get defaultSuggestion() { return defaultSuggestion; },
    /** Types into the `nh` omnibox keyword and resolves with the suggestions Chrome would show. */
    omniboxInput: text => new Promise(resolve => emit('omnibox.onInputChanged', text, list => { suggestions.push(list); resolve(list); })),
    omniboxEnter: (text, disposition = 'currentTab') => emit('omnibox.onInputEntered', text, disposition),
    clickMenu: (info, tab) => emit('contextMenus.onClicked', info, tab),
    /** Runs pending badge-flash timers, like two seconds passing. */
    flushTimers: () => { for (const timer of timers.splice(0)) if (!timer.cleared) timer.fn(); },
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

test('startup avoids duplicating an already-open chrome://newtab, extension newtab, or same-origin navigation tab', async () => {
  for (const existingUrl of ['chrome://newtab/', 'edge://newtab/', 'chrome-extension://test/newtab.html']) {
    const app = setup([{ id: 1, windowId: 1, url: existingUrl }]);
    app.storage.connection.site = 'https://nav.example';
    app.storage.startupUrl = 'https://obsolete.example/';
    app.storage.openOnStartup = true;
    app.startup(); app.startup();
    await settle();
    // When openOnNewTab is enabled (default), chrome_url_overrides already redirects the startup newtab — zero duplicate tabs.
    assert.equal(app.openedTabs.length, 0, `must not open duplicate tab for ${existingUrl}`);
    assert.equal(app.updatedTabs.length, 0, `must not double-update ${existingUrl}`);
    // When openOnNewTab is paused, openOnStartup reuses that startup newtab cleanly.
    app.storage.openOnNewTab = false;
    app.startup();
    await settle();
    assert.equal(app.openedTabs.length, 0);
    assert.equal(app.updatedTabs.length, 1);
    assert.equal(app.updatedTabs[0].url, nav);
    assert.equal('active' in app.updatedTabs[0], false);
  }
  const sameOrigin = setup([{ id: 2, windowId: 1, url: 'https://nav.example/admin' }]);
  sameOrigin.storage.connection.site = 'https://nav.example';
  sameOrigin.storage.openOnStartup = true;
  sameOrigin.startup();
  await settle();
  assert.equal(sameOrigin.openedTabs.length, 0);
});

test('background never navigates from tabs.onCreated or tabs.onUpdated so webpage redirects and OAuth popups are never touched', async () => {
  const app = setup();
  app.storage.connection.site = 'https://nav.example';
  app.storage.openOnNewTab = true;
  app.createTab({ id: 2, url: 'chrome://newtab/' });
  app.createTab({ id: 3, url: 'about:blank' });
  app.updateTab(3, { url: 'https://accounts.example/oauth/authorize' });
  await settle();
  assert.equal(app.updatedTabs.length, 0);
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

test('malformed saved navigation address does not crash startup handling', async () => {
  const app = setup();
  app.storage.openOnStartup = true;
  app.storage.connection.site = 'not a url';
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 0);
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

test('openOnNewTab settings save does not require tabs permission while openOnStartup does', async () => {
  const app = setup();
  app.perms.tabs = false;
  const newTabOnly = await app.send({ type: 'settings-save', settings: { openOnStartup: false, openOnNewTab: true, startupUrl: 'https://nest.example/', floatingEnabled: false } }, popup);
  assert.equal(newTabOnly.ok, true);
  assert.equal(app.storage.openOnNewTab, true);
  const startupRes = await app.send({ type: 'settings-save', settings: { openOnStartup: true, openOnNewTab: true, startupUrl: 'https://nest.example/', floatingEnabled: false } }, popup);
  assert.equal(startupRes.ok, false);
});

test('openOnStartup alone never opens pages on later ordinary windows', async () => {
  const app = setup([{ id: 120, windowId: 1, url: 'https://restored.example/' }], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1);
  app.openWindow({ id: 2 });
  await settle();
  assert.equal(app.openedTabs.length, 1);
});

test('startup without a ready window waits once for the first normal window only, respecting TTL', async () => {
  const app = setup([], false, { windows: [], settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 0);
  app.openWindow({ id: 3, type: 'popup' });
  app.openWindow({ id: 4, type: 'normal', incognito: true });
  await settle();
  assert.equal(app.openedTabs.length, 0);
  app.openWindow({ id: 5, type: 'normal', incognito: false });
  await settle();
  assert.equal(app.openedTabs.length, 1);
  assert.equal(app.openedTabs[0].windowId, 5);
  app.openWindow({ id: 6, type: 'normal', incognito: false });
  await settle();
  assert.equal(app.openedTabs.length, 1);

  const late = setup([], false, { windows: [], settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  late.startup();
  await settle();
  late.clock.now += 8001;
  late.openWindow({ id: 7, type: 'normal', incognito: false });
  await settle();
  assert.equal(late.openedTabs.length, 0);
});

test('session restore keeps restored tabs, preserves focus, and never overwrites a navigating extension tab', async () => {
  const restored = [
    { id: 160, windowId: 1, url: 'https://a.example/' },
    { id: 161, windowId: 1, url: 'chrome-extension://test/newtab.html', pendingUrl: 'https://typed.example/' },
    { id: 162, windowId: 2, url: 'https://b.example/' }
  ];
  const app = setup(restored, false, { settings: { connection: { site: 'https://nav.example/admin?secret=1#top' }, openOnStartup: true, openOnNewTab: false } });
  app.startup(); app.startup();
  await settle();
  assert.equal(app.updatedTabs.length, 0, 'a newtab navigating to a real pendingUrl is never overwritten');
  assert.deepEqual(app.openedTabs.map(({ url, windowId, active }) => ({ url, windowId, active })), [{ url: nav, windowId: 1, active: false }]);
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 1, 'an already open navigation page is not duplicated');
});

test('startup rejects remote plaintext http URLs and allows loopback http', async () => {
  const remoteHttp = setup([{ id: 165, windowId: 1, url: 'https://a.example/' }], false, { settings: { connection: { site: 'http://insecure.example' }, openOnStartup: true } });
  remoteHttp.startup();
  await settle();
  assert.equal(remoteHttp.openedTabs.length, 0);

  const localHttp = setup([{ id: 166, windowId: 1, url: 'https://a.example/' }], false, { settings: { connection: { site: 'http://localhost:5173/admin' }, openOnStartup: true } });
  localHttp.startup();
  await settle();
  assert.equal(localHttp.openedTabs[0].url, 'http://localhost:5173/');
});

test('startup does not auto-open a disconnected site while autoConnectPaused is active', async () => {
  const app = setup([{ id: 168, windowId: 1, url: 'https://a.example/' }], false, {
    settings: { connection: null, site: 'https://nav.example', startupUrl: 'https://nav.example/', autoConnectPaused: true, openOnStartup: true }
  });
  app.startup();
  await settle();
  assert.equal(app.openedTabs.length, 0);
  assert.equal(app.updatedTabs.length, 0);
});

test('startup config cache is invalidated by relevant storage and permission changes only', async () => {
  const app = setup([{ id: 170, windowId: 1, url: 'https://a.example/' }], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  app.startup();
  await settle();
  const reads = app.calls.navStorageGet;
  app.emit('storage.onChanged', { theme: { newValue: 'dark' } }, 'local');
  app.emit('storage.onChanged', { openOnStartup: { newValue: false } }, 'sync');
  app.startup();
  await settle();
  assert.equal(app.calls.navStorageGet, reads, 'unrelated changes keep the cache');
  app.storage.connection = { site: 'https://moved.example' };
  app.startup();
  await settle();
  assert.equal(app.calls.navStorageGet, reads + 1);
  assert.equal(app.openedTabs.at(-1).url, 'https://moved.example/');
});

test('a startup settings load that finishes after an invalidation never overwrites newer settings', async () => {
  const app = setup([{ id: 180, windowId: 1, url: 'https://a.example/' }], false, { settings: { connection: { site: 'https://nav.example' }, openOnStartup: true } });
  const gate = deferred();
  app.hooks.storageGet = keys => {
    if (Array.isArray(keys) && keys.includes('openOnStartup')) { app.hooks.storageGet = null; return gate.promise; }
  };
  app.startup();
  await settle();
  app.storage.openOnStartup = false;
  gate.resolve();
  await settle();
  assert.equal(app.openedTabs.length, 0);
  assert.equal(app.calls.navStorageGet, 2);
});

test('startup queries windows and config in parallel', async () => {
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

// ---------------------------------------------------------------------------------------------------------------
// v1.8.0: one-click context-menu save, `nh` omnibox search and the optional saved badge.
// ---------------------------------------------------------------------------------------------------------------
const quickConnection = { site: 'https://nav.example', token: 'session-token', authMode: 'session', source: 'website', expiresAtUtc: '2030-01-01T00:00:00Z', tenantId: 't1', sessionVersion: 1 };
const quickIdentity = { site: 'https://nav.example', tenantId: 't1', sessionVersion: 1 };
const quickCache = { ...quickIdentity, tenant: { id: 't1', name: '我的空间' }, editor: { categoryOptions: [{ id: 'c-first', name: '常用', level: 0 }, { id: 'c-last', name: '工具', level: 0 }] } };
const quickEntries = [
  { t: 'GitHub 代码托管', u: 'https://github.com/', c: '开发工具' },
  { t: '百度翻译', u: 'https://fanyi.baidu.com/', c: '工具' },
  { t: '<Script> & "Quotes"', u: 'https://x.example/?a=1&b=<2>', c: '测试 & 转义' }
];
/** A connected background with categories, a remembered category and a token-free bookmark index of one session. */
function quickApp(options = {}) {
  return setup([{ id: 7, url: 'https://example.com/page', title: 'Example page' }], false, {
    ...options,
    settings: {
      connection: { ...quickConnection }, categoryCache: quickCache, lastCategory: 'c-last',
      linkIndex: { ...quickIdentity, links: Object.fromEntries(quickEntries.map(entry => [entry.u, entry.c])), entries: quickEntries },
      ...options.settings
    }
  });
}
const linkPosts = app => app.fetches.filter(request => request.url.includes('/api/links?'));
const pageTab = { id: 7, url: 'https://example.com/page', title: 'Example page', favIconUrl: 'https://example.com/favicon.ico' };

test('install registers the 「收藏到 NestHub」 context menu on pages and links only', async () => {
  const app = quickApp();
  app.emit('runtime.onInstalled');
  await settle();
  assert.deepEqual(app.menus.map(menu => [menu.id, menu.title, [...menu.contexts]]), [
    ['nesthub-save-page', '收藏到 NestHub', ['page']],
    ['nesthub-save-link', '收藏到 NestHub', ['link']]
  ]);
  assert.deepEqual([...app.menus[1].targetUrlPatterns], ['http://*/*', 'https://*/*']);
});

test('context menu saves the current page in one step with the remembered category and flashes ✓ for 2 seconds', async () => {
  const app = quickApp({ fetch: () => ({ status: 200, body: { id: 'new-link' } }) });
  app.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: 'https://example.com/page' }, pageTab);
  await settle();
  const [post] = linkPosts(app);
  assert.equal(post.url, 'https://nav.example/api/links?targetTenantId=t1');
  assert.equal(post.init.method, 'POST');
  assert.equal(post.init.headers.Authorization, 'Bearer session-token');
  assert.equal(post.init.credentials, 'omit');
  assert.deepEqual({ ...JSON.parse(post.init.body) }, {
    categoryId: 'c-last', title: 'Example page', url: 'https://example.com/page', iconUrl: 'https://example.com/favicon.ico',
    description: '', tags: '', isPinned: false
  });
  assert.equal(app.icons.at(-1).tabId, 7);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-saved-32.png');
  assert.deepEqual(app.badges.at(-1), { tabId: 7, text: '' });
  assert.equal(app.timers.at(-1).ms, 2000);
  assert.deepEqual({ ...app.storage.recentSaves.items[0] }, { url: 'https://example.com/page', categoryName: '工具', title: 'Example page' });
  assert.equal(JSON.stringify(app.storage.recentSaves).includes('session-token'), false, 'the index never stores the token');
  app.flushTimers();
  await settle();
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-32.png', 'the flash resets to default icon after two seconds');
  assert.deepEqual(app.badges.at(-1), { tabId: 7, text: '' }, 'the flash clears after two seconds');
  // The page is now known in this space, so another click never posts a duplicate.
  app.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: 'https://example.com/page' }, pageTab);
  await settle();
  assert.equal(linkPosts(app).length, 1);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-saved-32.png');
});

test('concurrent clicks share one request and link targets fall back to the first cached category', async () => {
  const gate = deferred();
  const app = quickApp({ settings: { lastCategory: 'deleted-category' }, fetch: async () => { await gate.promise; return { status: 200, body: {} }; } });
  const info = { menuItemId: 'nesthub-save-link', linkUrl: 'https://other.example/doc#part', pageUrl: pageTab.url, selectionText: '  设计文档  ' };
  app.clickMenu(info, pageTab);
  app.clickMenu(info, pageTab);
  await settle();
  gate.resolve();
  await settle();
  const posts = linkPosts(app);
  assert.equal(posts.length, 1, 'a double click never posts twice');
  const body = JSON.parse(posts[0].init.body);
  assert.equal(body.categoryId, 'c-first');
  assert.equal(body.url, 'https://other.example/doc#part');
  assert.equal(body.title, '设计文档');
  assert.equal(body.iconUrl, null, 'a link target never borrows the current page icon');
});

test('a 401 during one-click save recovers the same session once and retries with the renewed token', async () => {
  const app = quickApp({ fetch: (url, init) => {
    if (url.endsWith('/api/auth/renew')) return { status: 200, body: { token: 'renewed-token', expiresAtUtc: '2031-01-01T00:00:00Z', tenant: { id: 't1' } } };
    return init.headers.Authorization === 'Bearer renewed-token' ? { status: 200, body: {} } : { status: 401, body: null };
  } });
  app.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: pageTab.url }, pageTab);
  await settle();
  const posts = linkPosts(app);
  assert.deepEqual(posts.map(post => post.init.headers.Authorization), ['Bearer session-token', 'Bearer renewed-token']);
  assert.equal(app.storage.connection.token, 'renewed-token');
  assert.equal(app.icons.at(-1).tabId, 7);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-saved-32.png');
});

test('one-click save fails visibly with ! when disconnected, rejected, switched or not a web page', async () => {
  const offline = quickApp({ settings: { connection: undefined } });
  offline.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: pageTab.url }, pageTab);
  await settle();
  assert.equal(offline.fetches.length, 0);
  assert.deepEqual(offline.badges.at(-1), { tabId: 7, text: '!' });
  assert.match(offline.titles.at(-1).title, /尚未连接/);

  const revoked = quickApp({ settings: { connection: { ...quickConnection, token: 'nh_key', authMode: 'apiKey', expiresAtUtc: null } }, fetch: () => ({ status: 401, body: null }) });
  revoked.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: pageTab.url }, pageTab);
  await settle();
  assert.equal(linkPosts(revoked).length, 1, 'a revoked API key is never retried');
  assert.equal(revoked.storage.connection.token, 'nh_key', 'API keys are never cleared by recovery');
  assert.deepEqual(revoked.badges.at(-1), { tabId: 7, text: '!' });

  const switched = quickApp({ fetch: url => url.endsWith('/api/auth/renew')
    ? { status: 200, body: { token: 'other-token', tenant: { id: 't2' } } } : { status: 401, body: null } });
  switched.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: pageTab.url }, pageTab);
  await settle();
  assert.equal(linkPosts(switched).length, 1, 'a save is never replayed into another tenant');
  assert.deepEqual(switched.badges.at(-1), { tabId: 7, text: '!' });

  const internal = quickApp();
  internal.clickMenu({ menuItemId: 'nesthub-save-page', pageUrl: 'chrome://settings/' }, { id: 8, url: 'chrome://settings/' });
  await settle();
  assert.equal(internal.fetches.length, 0);
  assert.deepEqual(internal.badges.at(-1), { tabId: 8, text: '!' });
});

/** Strips the three tags Chrome allows; anything left that looks like markup or a bare & would break the omnibox XML. */
const assertOmniboxXml = description => {
  const text = description.replace(/<\/?(match|dim|url)>/g, '');
  assert.equal(/[<>]/.test(text), false, description);
  assert.equal(/&(?!(amp|lt|gt|quot|apos);)/.test(text), false, description);
};

test('nh omnibox searches the local index by title, address, category and pinyin or English initials', async () => {
  const app = quickApp();
  assert.match(app.defaultSuggestion.description, /NestHub/);
  const byTitle = await app.omniboxInput('git');
  assert.equal(byTitle[0].content, 'https://github.com/');
  assert.match(byTitle[0].description, /^<match>Git<\/match>Hub 代码托管/);
  assert.equal((await app.omniboxInput('bdfy'))[0].content, 'https://fanyi.baidu.com/', 'pinyin initials');
  assert.equal((await app.omniboxInput('fanyi.baidu'))[0].content, 'https://fanyi.baidu.com/', 'address substring');
  assert.equal((await app.omniboxInput('kfgj'))[0].content, 'https://github.com/', 'category pinyin initials');
  assert.equal((await app.omniboxInput('gh dm'))[0].content, 'https://github.com/', 'English initials with several terms');
  assert.equal((await app.omniboxInput('没有这个书签')).length, 0);
  assert.equal(app.fetches.length, 0, 'searching never touches the network');
  for (const list of app.suggestions) for (const item of list) assertOmniboxXml(item.description);
});

test('omnibox descriptions escape <, >, & and quotes and return at most six suggestions', async () => {
  const many = Array.from({ length: 10 }, (_, i) => ({ t: `Site ${i}`, u: `https://s${i}.example/`, c: '批量' }));
  const app = quickApp({ settings: { linkIndex: { ...quickIdentity, links: {}, entries: [...quickEntries, ...many] } } });
  const [escaped] = await app.omniboxInput('script');
  assert.equal(escaped.content, 'https://x.example/?a=1&b=%3C2%3E');
  assert.match(escaped.description, /&lt;<match>Script<\/match>&gt; &amp; &quot;Quotes&quot;/);
  assert.match(escaped.description, /<dim>· 测试 &amp; 转义<\/dim>/);
  assertOmniboxXml(escaped.description);
  assert.equal((await app.omniboxInput('site')).length, 6);
});

test('omnibox ignores indexes of another tenant or session and never exposes the token', async () => {
  const app = quickApp({ settings: { linkIndex: { ...quickIdentity, tenantId: 'other', links: {}, entries: quickEntries }, recentSaves: { ...quickIdentity, sessionVersion: 9, items: [{ url: 'https://github.com/', categoryName: '旧', title: 'GitHub' }] } } });
  assert.equal((await app.omniboxInput('git')).length, 0);
  const own = quickApp();
  const all = await own.omniboxInput('h');
  assert.equal(JSON.stringify(all).includes('session-token'), false);
});

test('omnibox Enter opens the chosen bookmark, the best match, or the NestHub portal in the requested tab', async () => {
  const app = quickApp();
  app.omniboxEnter('https://github.com/', 'newForegroundTab');
  await settle();
  assert.deepEqual({ ...app.openedTabs.at(-1) }, { url: 'https://github.com/' });
  app.omniboxEnter('bdfy', 'currentTab');
  await settle();
  assert.equal(app.updatedTabs.at(-1).url, 'https://fanyi.baidu.com/');
  app.omniboxEnter('git', 'newBackgroundTab');
  await settle();
  assert.deepEqual({ ...app.openedTabs.at(-1) }, { url: 'https://github.com/', active: false });
  app.omniboxEnter('完全不存在', 'currentTab');
  await settle();
  assert.equal(app.updatedTabs.at(-1).url, 'https://nav.example/', 'no match opens the portal');
  app.omniboxEnter('javascript:alert(1)', 'currentTab');
  await settle();
  assert.equal(app.updatedTabs.at(-1).url, 'https://nav.example/', 'non-http input is never opened');
});

test('saved badge is off by default and never sets badges or touches tabs', async () => {
  const app = quickApp();
  app.emit('tabs.onActivated', { tabId: 7 });
  app.updateTab(7, { url: 'https://github.com/', status: 'complete' });
  await settle();
  assert.equal(app.badges.length, 0);
  assert.equal(app.calls.tabsGet, 0, 'the tab address is not read while the feature is off');
  assert.equal(app.updatedTabs.length + app.openedTabs.length, 0);
});

test('opt-in saved badge marks bookmarked pages with corner-checked icon and clears others without redirecting', async () => {
  const app = quickApp({ settings: { showSavedBadge: true } });
  app.updateTab(7, { url: 'https://github.com/', status: 'complete' });
  await settle();
  assert.equal(app.icons.at(-1).tabId, 7);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-saved-32.png');
  assert.deepEqual(app.badges.at(-1), { tabId: 7, text: '' });
  app.updateTab(7, { url: 'https://accounts.example/oauth/authorize' });
  await settle();
  assert.equal(app.icons.at(-1).tabId, 7);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-32.png');
  app.tabs.push({ id: 9, windowId: 1, url: 'https://fanyi.baidu.com/' });
  app.emit('tabs.onActivated', { tabId: 9 });
  await settle();
  assert.equal(app.icons.at(-1).tabId, 9);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-saved-32.png');
  assert.equal(app.updatedTabs.length + app.openedTabs.length, 0, 'the badge never navigates or reopens tabs');
  // Without the optional tabs permission the badge stays inert even when the setting is on.
  app.perms.tabs = false;
  const count = app.icons.length;
  app.updateTab(9, { url: 'https://github.com/', status: 'complete' });
  await settle();
  assert.equal(app.icons.length, count);
});

test('saving showSavedBadge requires the tabs permission and switching it off clears badges', async () => {
  const app = quickApp();
  app.perms.tabs = false;
  const denied = await app.send({ type: 'settings-save', settings: { openOnStartup: false, openOnNewTab: true, startupUrl: 'https://nav.example/', floatingEnabled: false, showSavedBadge: true } }, popup);
  assert.equal(denied.ok, false);
  assert.match(denied.error, /标签页权限/);
  assert.equal(app.storage.showSavedBadge, undefined);
  app.perms.tabs = true;
  assert.equal((await app.send({ type: 'settings-save', settings: { openOnStartup: false, openOnNewTab: true, startupUrl: 'https://nav.example/', floatingEnabled: false, showSavedBadge: true } }, popup)).ok, true);
  assert.equal(app.storage.showSavedBadge, true);
  assert.equal((await app.send({ type: 'settings-save', settings: { openOnStartup: false, openOnNewTab: true, startupUrl: 'https://nav.example/', floatingEnabled: false, showSavedBadge: 'yes' } }, popup)).ok, false);
  await app.send({ type: 'settings-save', settings: { openOnStartup: false, openOnNewTab: true, startupUrl: 'https://nav.example/', floatingEnabled: false, showSavedBadge: false } }, popup);
  await settle();
  assert.equal(app.storage.showSavedBadge, false);
  assert.equal(app.icons.at(-1).tabId, 7);
  assert.equal(app.icons.at(-1).path[32], 'icons/icon-32.png', 'turning the badge off resets icon on open tabs');
  assert.deepEqual(app.badges.at(-1), { tabId: 7, text: '' }, 'turning the badge off clears it from open tabs');
});

test('site-portal-changed silently refreshes linkIndex and categoryCache for bound origin and rejects other origins', async () => {
  const app = quickApp({
    fetch: async url => {
      assert.match(String(url), /\/api\/portal\?publicView=false$/);
      return {
        status: 200,
        body: {
          isAuthenticated: true,
          canEdit: true,
          tenant: { id: 't1', name: 'Workspace' },
          editor: { categoryOptions: [{ id: 'c1', name: '开发', level: 0 }, { id: 'c2', name: '工具', level: 0 }] },
          featuredLinks: [],
          categories: [
            {
              id: 'c1',
              name: '开发',
              links: [{ id: 'l1', title: 'Go 官网', url: 'https://go.dev/', categoryName: '开发' }],
              children: []
            }
          ]
        }
      };
    }
  });
  const foreign = await app.send({ type: 'site-portal-changed' }, { tab: { id: 9, url: 'https://evil.example/' }, frameId: 0, origin: 'https://evil.example' });
  assert.equal(foreign.ok, false);
  const subframe = await app.send({ type: 'site-portal-changed' }, { tab: { id: 8, url: 'https://nav.example/' }, frameId: 2, origin: 'https://nav.example' });
  assert.equal(subframe.ok, false);

  const ok = await app.send({ type: 'site-portal-changed' }, { tab: { id: 8, url: 'https://nav.example/' }, frameId: 0, origin: 'https://nav.example' });
  assert.equal(ok.ok, true);
  assert.equal(app.storage.linkIndex.entries.length, 1);
  assert.equal(app.storage.linkIndex.entries[0].t, 'Go 官网');
  assert.equal('token' in app.storage.linkIndex, false, 'linkIndex never stores token');
  assert.equal(app.storage.categoryCache.editor.categoryOptions.length, 2);

  // Immediately searchable in omnibox without opening popup!
  const suggestions = await new Promise(resolve => app.emit('omnibox.onInputChanged', 'go', resolve));
  assert.equal(suggestions.length, 1);
  assert.equal(suggestions[0].content, 'https://go.dev/');
});

test('site-portal-changed schedules a trailing refresh when another edit arrives within the 3s throttle window', async () => {
  let version = 0;
  const app = quickApp({
    fetch: async () => {
      version += 1;
      return {
        status: 200,
        body: {
          isAuthenticated: true,
          canEdit: true,
          tenant: { id: 't1', name: 'Workspace' },
          editor: { categoryOptions: [{ id: 'c1', name: '开发', level: 0 }] },
          featuredLinks: [],
          categories: [{
            id: 'c1',
            name: '开发',
            links: [{ id: `l${version}`, title: version === 1 ? 'First' : 'Second', url: `https://v${version}.example/`, categoryName: '开发' }],
            children: []
          }]
        }
      };
    }
  });
  const sender = { tab: { id: 8, url: 'https://nav.example/' }, frameId: 0, origin: 'https://nav.example' };
  assert.equal((await app.send({ type: 'site-portal-changed' }, sender)).ok, true);
  assert.equal(app.storage.linkIndex.entries[0].t, 'First');

  // Second edit arrives 500ms later (inside 3s throttle window) -> must schedule a trailing timer instead of dropping it!
  app.clock.now += 500;
  assert.equal((await app.send({ type: 'site-portal-changed' }, sender)).ok, true);
  assert.equal(app.timers.length, 1);
  assert.equal(app.timers[0].ms, 2500);

  // When the trailing timer fires after the throttle window, the latest bookmark is synced!
  app.clock.now += 2500;
  app.timers[0].fn();
  await settle();
  assert.equal(version, 2);
  assert.equal(app.storage.linkIndex.entries[0].t, 'Second');
});

test('site-portal-changed queued for a new connection while an older sync is in flight refreshes the new connection', async () => {
  let releaseFirst;
  let calls = 0;
  const app = quickApp({
    fetch: async url => {
      calls += 1;
      if (calls === 1) {
        await new Promise(resolve => { releaseFirst = resolve; });
        return {
          status: 200,
          body: {
            isAuthenticated: true, canEdit: true,
            tenant: { id: 't1', name: 'A' },
            editor: { categoryOptions: [{ id: 'c1', name: 'A', level: 0 }] },
            featuredLinks: [], categories: []
          }
        };
      }
      assert.match(String(url), /^https:\/\/b\.example\/api\/portal/);
      return {
        status: 200,
        body: {
          isAuthenticated: true, canEdit: true,
          tenant: { id: 't2', name: 'B' },
          editor: { categoryOptions: [{ id: 'c2', name: 'B', level: 0 }] },
          featuredLinks: [],
          categories: [{
            id: 'c2', name: 'B',
            links: [{ id: 'lb', title: 'Site B Link', url: 'https://siteb.example/', categoryName: 'B' }],
            children: []
          }]
        }
      };
    }
  });
  const senderA = { tab: { id: 8, url: 'https://nav.example/' }, frameId: 0, origin: 'https://nav.example' };
  const firstPromise = app.send({ type: 'site-portal-changed' }, senderA);
  await settle();

  // Switch active connection to Site B while Site A's sync is still in flight.
  app.storage.connection = { site: 'https://b.example', token: 'tok-b', authMode: 'session', source: 'website', expiresAtUtc: '2030-01-01T00:00:00Z', tenantId: 't2', sessionVersion: 2 };
  app.storage.site = 'https://b.example';
  const senderB = { tab: { id: 9, url: 'https://b.example/' }, frameId: 0, origin: 'https://b.example' };
  const queued = await app.send({ type: 'site-portal-changed' }, senderB);
  assert.equal(queued.ok, true);

  releaseFirst();
  await firstPromise;
  await settle();
  assert.equal(calls, 2);
  assert.equal(app.storage.linkIndex.site, 'https://b.example');
  assert.equal(app.storage.linkIndex.entries[0].t, 'Site B Link');
});

test('a stale site-portal-changed blocked on permissions.contains cannot overwrite a newer connection queued pending sync', async () => {
  let releaseFirstFetch;
  let releaseStalePerm;
  let permCalls = 0;
  let fetchCalls = 0;
  const app = quickApp({
    fetch: async url => {
      fetchCalls += 1;
      if (fetchCalls === 1) {
        await new Promise(resolve => { releaseFirstFetch = resolve; });
        return {
          status: 200,
          body: {
            isAuthenticated: true, canEdit: true,
            tenant: { id: 't1', name: 'A' },
            editor: { categoryOptions: [{ id: 'c1', name: 'A', level: 0 }] },
            featuredLinks: [], categories: []
          }
        };
      }
      assert.match(String(url), /^https:\/\/b\.example\/api\/portal/);
      return {
        status: 200,
        body: {
          isAuthenticated: true, canEdit: true,
          tenant: { id: 't2', name: 'B' },
          editor: { categoryOptions: [{ id: 'c2', name: 'B', level: 0 }] },
          featuredLinks: [],
          categories: [{
            id: 'c2', name: 'B',
            links: [{ id: 'lb2', title: 'Site B Fresh', url: 'https://siteb-fresh.example/', categoryName: 'B' }],
            children: []
          }]
        }
      };
    }
  });
  app.hooks.permissionsContains = async () => {
    permCalls += 1;
    // Block the 2nd permission check (the stale second message from site A) until after site B queues its sync.
    if (permCalls === 2) await new Promise(resolve => { releaseStalePerm = resolve; });
  };

  const senderA = { tab: { id: 8, url: 'https://nav.example/' }, frameId: 0, origin: 'https://nav.example' };
  const firstPromise = app.send({ type: 'site-portal-changed' }, senderA);
  await settle();

  // Second message from A blocks inside permissions.contains.
  const staleAPromise = app.send({ type: 'site-portal-changed' }, senderA);
  await settle();

  // Switch active connection to B and queue B's sync.
  app.storage.connection = { site: 'https://b.example', token: 'tok-b', authMode: 'session', source: 'website', expiresAtUtc: '2030-01-01T00:00:00Z', tenantId: 't2', sessionVersion: 2 };
  app.storage.site = 'https://b.example';
  const senderB = { tab: { id: 9, url: 'https://b.example/' }, frameId: 0, origin: 'https://b.example' };
  assert.equal((await app.send({ type: 'site-portal-changed' }, senderB)).ok, true);

  // Now release the stale A permission check: it must reject as stale and NOT clobber B's queued sync!
  releaseStalePerm();
  assert.equal((await staleAPromise).ok, false);

  // Complete A's first fetch -> trailing sync must refresh B!
  releaseFirstFetch();
  await firstPromise;
  await settle();
  assert.equal(fetchCalls, 2);
  assert.equal(app.storage.linkIndex.site, 'https://b.example');
  assert.equal(app.storage.linkIndex.entries[0].t, 'Site B Fresh');
});
