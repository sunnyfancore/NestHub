const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');

const portalBody = (tenantId = 'tenant-id') => ({
  isAuthenticated: true, canEdit: true,
  tenant: { id: tenantId, name: '我的空间' },
  editor: { categoryOptions: [{ id: 'category-id', name: '工具', level: 0 }] }
});
/**
 * Loads popup.js against mocked chrome APIs.
 * options.respond(url, init): custom fetch reply { status, body }; options.recover / options.sync: fake background
 * replies for session-recover / session-sync (default: recovery rejected, which clears the stored connection).
 * options.query: href query string of the popup page.
 */
async function setup(unauthorized = false, sourceTab = false, initialStorage = {}, permissionsGranted = true, options = {}) {
  const elements = new Map();
  const requests = [];
  const permissionRequests = [];
  const messages = [];
  const runtimeListeners = [];
  const storage = { connection: { site: 'https://nest.example', token: 'test-token' }, ...initialStorage };
  for (const key of Object.keys(storage)) if (storage[key] === undefined) delete storage[key];
  function element(id) {
    if (!elements.has(id)) elements.set(id, {
      value: '', options: [], handlers: {}, checked: false,
      classList: { toggle() {} },
      setAttribute(name, value) { this[name] = value; },
      addEventListener(name, handler) { this.handlers[name] = handler; },
      replaceChildren() { this.options = []; this.value = ''; },
      append(option) { this.options.push(option); if (!this.value) this.value = option.value; }
    });
    return elements.get(id);
  }
  let ready;
  const completed = new Promise(resolve => { ready = resolve; });
  const context = vm.createContext({
    URL, AbortSignal, location: { href: `chrome-extension://test/popup.html${options.query ?? (sourceTab ? '?sourceTab=7&floatingNonce=nonce-7' : '')}` },
    document: { body: { dataset: {} }, documentElement: { dataset: {} }, getElementById: element, createElement: () => ({}) },
    chrome: {
      storage: { local: {
        setAccessLevel: async () => {}, get: async () => ({ ...storage }),
        set: async data => Object.assign(storage, data),
        remove: async keys => keys.forEach(key => delete storage[key])
      } },
      tabs: {
        query: async query => {
          if (typeof options.tabsQuery === 'function') return options.tabsQuery(query);
          return query.url ? [{ id: 9, url: 'https://nest.example/' }] : [{ id: 3, title: 'Example', url: 'https://example.com/', favIconUrl: 'https://example.com/branding/icon.png' }];
        },
        get: async id => { assert.equal(id, 7); return { title: 'Source page', url: 'https://source.example/' }; }
      },
      bookmarks: options.bookmarks || undefined,
      permissions: {
        contains: async value => typeof options.permissionsContains === 'function' ? options.permissionsContains(value) : permissionsGranted,
        request: async value => { permissionRequests.push(value); return permissionsGranted; }
      },
      scripting: { executeScript: async options => {
        assert.equal(options.target.tabId, 9);
        assert.equal(options.args[0], 'https://nest.example');
        return [{ result: { token: 'website-token', expiresAt: '2030-01-01T00:00:00Z' } }];
      } },
      runtime: {
        sendMessage: async message => {
          messages.push(message);
          if (message.type === 'settings-save') Object.assign(storage, message.settings);
          if (message.type === 'floating-claim') return { ok: message.sourceTab === 7 && message.nonce === 'nonce-7' };
          if (message.type === 'session-sync') return options.sync ? options.sync(message, storage) : { ok: false, status: 'no-site' };
          if (message.type === 'session-recover') {
            if (options.recover) return options.recover(message, storage);
            delete storage.connection; delete storage.categoryCache;
            return { ok: false, status: 'rejected' };
          }
          return { ok: true };
        },
        onMessage: { addListener: listener => runtimeListeners.push(listener) }
      }
    },
    fetch: async (url, init) => {
      requests.push({ url, options: init });
      const reply = options.respond ? options.respond(url, init) : { status: unauthorized ? 401 : 200, body: portalBody() };
      return { ok: reply.status >= 200 && reply.status < 300, status: reply.status, json: async () => reply.body };
    },
    ready
  });
  const source = fs.readFileSync(path.join(__dirname, '../nesthub/popup.js'), 'utf8');
  vm.runInContext(source.replace('init().catch(fail);', 'init().catch(fail).finally(ready);'), context);
  await completed;
  const broadcast = async message => { for (const listener of runtimeListeners) listener(message); for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve)); };
  return { element, requests, storage, context, permissionRequests, messages, broadcast };
}

test('restores token, reads current page and saves into portal tenant/category', async () => {
  const { element, requests, storage, messages } = await setup();
  assert.equal(element('title').value, 'Example');
  assert.equal(element('url').value, 'https://example.com/');
  assert.equal(element('saveForm').hidden, false);
  await element('saveForm').handlers.submit({ preventDefault() {} });
  const request = requests.at(-1);
  assert.equal(request.url, 'https://nest.example/api/links?targetTenantId=tenant-id');
  assert.equal(request.options.headers.Authorization, 'Bearer test-token');
  assert.equal(JSON.parse(request.options.body).categoryId, 'category-id');
  assert.equal(storage.lastCategory, 'category-id');
  assert.equal(JSON.parse(request.options.body).iconUrl, 'https://example.com/branding/icon.png');
  assert.match(element('status').textContent, /收藏成功/);
  assert.ok(messages.some(message => message.type === 'bookmark-saved'));
  await element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(requests.length, 2, 'same popup must not submit saved URL twice');
});

test('401 clears token and asks for a replacement', async () => {
  const { element, storage } = await setup(true);
  assert.equal(storage.connection, undefined);
  assert.equal(element('connectionForm').hidden, false);
  assert.equal(element('saveForm').hidden, true);
  assert.match(element('status').textContent, /API 令牌无效或已过期/);
});

test('connects with pasted Bearer token without requesting account credentials', async () => {
  const { element, requests, storage } = await setup();
  element('site').value = 'https://other.example';
  element('token').value = 'Bearer pasted-token';
  await element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(storage.connection.token, 'pasted-token');
  assert.equal(storage.connection.site, 'https://other.example');
  assert.equal(requests.at(-1).options.headers.Authorization, 'Bearer pasted-token');
  assert.equal(requests.some(request => request.url.includes('auth/login')), false);
  assert.equal(element('token').value, '');
});

test('floating collection window reads source webpage instead of itself', async () => {
  const { element } = await setup(false, true);
  assert.equal(element('title').value, 'Source page');
  assert.equal(element('url').value, 'https://source.example/');
});

const sessionConnection = { site: 'https://nest.example', token: 'test-token', authMode: 'session', source: 'website', expiresAtUtc: null, tenantId: 'cached-tenant', sessionVersion: 1 };
const categoryCache = {
  site: 'https://nest.example', tenantId: 'cached-tenant', sessionVersion: 1,
  tenant: { id: 'cached-tenant', name: '缓存空间' },
  editor: { categoryOptions: [{ id: 'cached-category', name: '缓存分类', level: 0 }] }
};
test('cached categories open without a request and manual refresh replaces them', async () => {
  const app = await setup(false, false, { connection: sessionConnection, categoryCache, lastCategory: 'cached-category' });
  assert.equal(app.requests.length, 0);
  assert.equal(app.element('saveForm').hidden, false);
  assert.equal(app.element('category').value, 'cached-category');
  await app.element('refresh').handlers.click();
  assert.equal(app.requests.length, 1);
  assert.equal(app.element('category').value, 'category-id');
  assert.equal(app.storage.categoryCache.tenant.id, 'tenant-id');
  assert.equal(app.element('refresh').disabled, false);
});
test('legacy caches holding a token or caches of another session version are never reused', async () => {
  for (const cache of [{ ...categoryCache, token: 'test-token' }, { ...categoryCache, sessionVersion: 2 }, { ...categoryCache, tenantId: 'other' }]) {
    const app = await setup(false, false, { connection: sessionConnection, categoryCache: cache });
    assert.equal(app.requests.length, 1);
    assert.equal(app.element('category').value, 'category-id');
    assert.equal('token' in app.storage.categoryCache, false);
  }
});
test('expired token when saving with cache clears cached categories too', async () => {
  const app = await setup(true, false, { connection: sessionConnection, categoryCache });
  assert.equal(app.requests.length, 0);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.storage.categoryCache, undefined);
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.element('connectionForm').hidden, false);
});
test('theme updates the website using PATCH and startup reuses the connected address', async () => {
  const app = await setup();
  app.element('theme').value = 'blackgold';
  await app.element('theme').handlers.change();
  assert.equal(app.storage.theme, 'blackgold');
  assert.equal(app.requests.at(-1).url, 'https://nest.example/api/site/theme');
  assert.equal(app.requests.at(-1).options.method, 'PATCH');
  assert.equal(JSON.parse(app.requests.at(-1).options.body).themeName, 'blackgold');
  app.element('openOnStartup').checked = true;
  await app.element('saveStartup').handlers.click();
  assert.equal(app.storage.startupUrl, 'https://nest.example/');
  assert.equal(app.storage.openOnStartup, true);
  await app.element('disconnect').handlers.click();
  app.element('site').value = 'javascript://alert(1)';
  await app.element('saveStartup').handlers.click();
  assert.equal(app.storage.startupUrl, 'https://nest.example/');
});

test('failed candidate validation keeps an existing usable connection and cache', async () => {
  const app = await setup(true, false, { connection: sessionConnection, categoryCache });
  app.element('site').value = 'https://other.example/admin';
  app.element('token').value = 'wrong-token';
  await app.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app.storage.connection.site, 'https://nest.example');
  assert.equal(app.storage.categoryCache.tenant.id, 'cached-tenant');
  assert.equal(app.storage.draftToken, undefined, 'unvalidated tokens are never persisted');
  assert.equal(app.messages.some(message => message.type === 'session-recover'), false, 'a candidate token is never recovered');
  assert.equal(app.requests.at(-1).url, 'https://other.example/api/portal?publicView=false');
});

test('a new connection replaces stale startup URLs and accepts a hostname', async () => {
  const app = await setup(false, false, { startupUrl: 'https://old.example/' });
  app.element('site').value = 'new.example/admin';
  app.element('token').value = 'new-token';
  await app.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app.storage.connection.site, 'https://new.example');
  assert.equal(app.storage.startupUrl, 'https://new.example/');
  assert.equal(app.storage.draftToken, undefined);
});
test('explicit website connection validates the imported login token with the selected site', async () => {
  const app = await setup();
  app.element('site').value = 'https://nest.example';
  await app.element('connectFromSite').handlers.click();
  assert.equal(app.storage.connection.token, 'website-token');
  assert.equal(app.storage.connection.source, 'website');
  assert.equal(app.storage.connection.authMode, 'session');
  assert.equal(app.storage.connection.expiresAtUtc, '2030-01-01T00:00:00Z');
  assert.equal(app.storage.connection.tenantId, 'tenant-id');
  assert.equal(app.requests.at(-1).options.headers.Authorization, 'Bearer website-token');
  assert.equal(JSON.stringify(app.storage.categoryCache).includes('website-token'), false);
  assert.equal(app.element('token').value, '');
});

test('editing the collected URL does not attach the original page icon', async () => {
  const { element, requests } = await setup();
  element('url').value = 'https://different.example/';
  await element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(JSON.parse(requests.at(-1).options.body).iconUrl, null);
});


test('concurrent submit sends only one bookmark request', async () => {
  const app = await setup();
  let release;
  const original = app.context.fetch;
  app.context.fetch = async (...args) => { await new Promise(resolve => { release = resolve; }); return original(...args); };
  const first = app.element('saveForm').handlers.submit({ preventDefault() {} });
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  release(); await first;
  assert.equal(app.requests.filter(r => r.url.includes('/links?')).length, 1);
});

test('disconnect while categories refresh prevents stale response restoring the session', async () => {
  const app = await setup();
  let release;
  const original = app.context.fetch;
  app.context.fetch = async (...args) => { await new Promise(resolve => { release = resolve; }); return original(...args); };
  const refresh = app.element('refresh').handlers.click();
  await app.element('disconnect').handlers.click();
  release(); await refresh;
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.storage.categoryCache, undefined);
  assert.equal(app.element('saveForm').hidden, true);
  assert.equal(app.element('save').disabled, true);
});

test('successful bookmark stays successful when remembering category fails', async () => {
  const app = await setup();
  app.context.chrome.storage.local.set = async () => { throw new Error('storage unavailable'); };
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.match(app.element('status').textContent, /收藏成功/);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.filter(r => r.url.includes('/links?')).length, 1);
});

test('401 while saving keeps the save button disabled after disconnect', async () => {
  const app = await setup();
  app.context.fetch = async () => ({ok: false, status: 401, json: async () => ({})});
  await app.element('saveForm').handlers.submit({preventDefault() {}});
  assert.equal(app.element('save').disabled, true);
  assert.equal(app.storage.connection, undefined);
});


test('malformed cached category triggers fresh read instead of crashing popup', async () => {
  const app = await setup(false, false, {connection: { ...sessionConnection, tenantId: 'tenant-id' }, categoryCache: {
    site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, tenant: {id: 'tenant-id', name: '我的空间'},
    editor: {categoryOptions: [null]}
  }});
  assert.equal(app.requests.length, 1);
  assert.equal(app.element('saveForm').hidden, false);
  assert.equal(app.element('category').value, 'category-id');
});

test('theme choices select directly and reflect the active theme', async () => {
  const { element, storage } = await setup();
  assert.equal(element('theme-default2')['aria-pressed'], 'true');
  await element('theme-lime').handlers.click();
  assert.equal(storage.theme, 'lime');
  assert.equal(element('theme-lime')['aria-pressed'], 'true');
  assert.equal(element('theme-default2')['aria-pressed'], 'false');
});


test('checkboxes stage settings and saving requests all permissions once', async () => {
  const app = await setup();
  for (const id of ['openOnStartup', 'openOnNewTab', 'floating']) {
    app.element(id).checked = true;
    await app.element(id).handlers.change();
  }
  assert.equal(app.permissionRequests.length, 0);
  assert.equal(app.storage.floatingEnabled, undefined);
  await app.element('saveStartup').handlers.click();
  assert.equal(app.permissionRequests.length, 1);
  assert.deepEqual(Array.from(app.permissionRequests[0].permissions), ['tabs']);
  assert.deepEqual(Array.from(app.permissionRequests[0].origins), ['http://*/*', 'https://*/*']);
  assert.equal(app.storage.floatingEnabled, true);
  assert.equal(app.storage.openOnNewTab, true);
});
test('denied combined permissions leave saved settings untouched and allow retry', async () => {
  const app = await setup(false, false, { openOnStartup: false, floatingEnabled: false }, false);
  app.element('openOnStartup').checked = true;
  app.element('floating').checked = true;
  await app.element('saveStartup').handlers.click();
  assert.equal(app.storage.openOnStartup, false);
  assert.equal(app.storage.floatingEnabled, false);
  assert.ok(!app.messages.some(message => message.type === 'settings-save'));
  assert.equal(app.element('saveStartup').disabled, false);
});

test('openOnNewTab alone saves without requesting tabs permission and stores only theme hint in localStorage', async () => {
  const app = await setup(false, false, { openOnStartup: false, openOnNewTab: false, floatingEnabled: false, theme: 'sunset' }, false);
  const store = new Map();
  app.context.localStorage = { getItem: k => store.get(k) ?? null, setItem: (k, v) => store.set(k, String(v)) };
  app.element('openOnNewTab').checked = true;
  await app.element('saveStartup').handlers.click();
  assert.equal(app.permissionRequests.length, 0);
  assert.equal(app.storage.openOnNewTab, true);
  assert.equal(app.storage.startupUrl, 'https://nest.example/');
  assert.equal(store.get('nesthub.newtab'), undefined, 'URL is never mirrored into localStorage');
});

test('manual openNavigation strips path, query and hash to the root origin', async () => {
  const app = await setup(false, false, { connection: undefined });
  const created = [];
  app.context.chrome.tabs.create = async options => created.push({ url: options.url, active: options.active });
  app.element('site').value = 'https://nest.example/admin?token=leak#section';
  await app.element('openNavigation').handlers.click();
  assert.deepEqual(created, [{ url: 'https://nest.example/', active: true }]);
});

const settle = async () => { for (let i = 0; i < 10; i++) await new Promise(resolve => setImmediate(resolve)); };
const autoConnection = { site: 'https://nest.example', token: 'auto-token', authMode: 'session', source: 'website', expiresAtUtc: '2030-01-01T00:00:00Z', tenantId: 'tenant-id', sessionVersion: 1 };

test('opening the popup without a connection auto-connects from the website login state', async () => {
  const app = await setup(false, false, { connection: undefined }, true, {
    sync: (message, storage) => { storage.connection = autoConnection; return { ok: true, status: 'connected', connection: autoConnection, portal: portalBody() }; }
  });
  const sync = app.messages.find(message => message.type === 'session-sync');
  assert.equal(sync.tabId, 3, 'the active tab is offered for the activeTab probe');
  assert.equal(app.requests.length, 0, 'the validated portal from the background is reused');
  assert.equal(app.element('saveForm').hidden, false);
  assert.equal(app.element('site').value, 'https://nest.example');
  assert.match(app.element('status').textContent, /自动连接/);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.at(-1).options.headers.Authorization, 'Bearer auto-token');
});

test('a non-NestHub active page fails silently and keeps the clean connection form', async () => {
  const app = await setup(false, false, { connection: undefined }, true, { sync: () => ({ ok: false, status: 'not-nesthub' }) });
  assert.equal(app.element('connectionForm').hidden, false);
  assert.equal(app.element('status').textContent, '连接你的 NestHub，即可收藏当前网页。');
  assert.equal(app.element('site').value, '');
  assert.equal(app.requests.length, 0);
});

test('connection hints guide the user when signed out, paused or detected', async () => {
  const signedOut = await setup(false, false, { connection: undefined, site: 'https://nest.example' }, true, { sync: () => ({ ok: false, status: 'signed-out', site: 'https://nest.example' }) });
  assert.match(signedOut.element('status').textContent, /打开网站登录/);
  const paused = await setup(false, false, { connection: undefined }, true, { sync: () => ({ ok: false, status: 'paused' }) });
  assert.match(paused.element('status').textContent, /已断开自动连接/);
  const detected = await setup(false, false, { connection: undefined }, true, { sync: () => ({ ok: false, status: 'detected', site: 'https://found.example' }) });
  assert.equal(detected.element('site').value, 'https://found.example');
});

test('manual disconnect pauses auto-connect and website connect resumes it', async () => {
  const app = await setup();
  await app.element('disconnect').handlers.click();
  assert.equal(app.storage.autoConnectPaused, true);
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.storage.site, undefined, 'disconnect does not invent a site');
  app.element('site').value = 'https://nest.example';
  await app.element('connectFromSite').handlers.click();
  assert.equal(app.storage.autoConnectPaused, undefined);
  assert.equal(app.storage.connection.source, 'website');
});

test('manual token submit clears a paused auto-connect and stores a manual session', async () => {
  const app = await setup(false, false, { connection: undefined, autoConnectPaused: true }, true, { sync: () => ({ ok: false, status: 'paused' }) });
  app.element('site').value = 'https://nest.example';
  app.element('token').value = 'pasted-jwt';
  await app.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app.storage.autoConnectPaused, undefined);
  assert.deepEqual({ ...app.storage.connection, sessionVersion: undefined }, { site: 'https://nest.example', token: 'pasted-jwt', authMode: 'session', source: 'manual', expiresAtUtc: null, tenantId: 'tenant-id', sessionVersion: undefined });
  app.element('token').value = 'nh_api_key';
  await app.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app.storage.connection.authMode, 'apiKey');
  assert.equal(app.storage.connection.source, 'manual');
});

test('Enter in the site field with manual entry folded uses the website login', async () => {
  const app = await setup(false, false, { connection: undefined });
  app.element('site').value = 'https://nest.example';
  await app.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app.storage.connection.token, 'website-token');
});

for (const [name, staleReply] of [['401', { status: 401, body: {} }], ['anonymous portal downgrade', { status: 200, body: { isAuthenticated: false, canEdit: false, tenant: { id: 'tenant-id', name: '我的空间' } } }]]) {
  test(`${name} silently recovers once and retries with the renewed token`, async () => {
    const recovered = { site: 'https://nest.example', token: 'renewed-token', authMode: 'session', source: 'manual', expiresAtUtc: null, tenantId: null, sessionVersion: 1 };
    const app = await setup(false, false, {}, true, {
      respond: (url, init) => init.headers.Authorization === 'Bearer test-token' ? staleReply : { status: 200, body: portalBody() },
      recover: (message, storage) => { assert.equal(message.token, 'test-token'); storage.connection = recovered; return { ok: true, status: 'recovered', connection: recovered }; }
    });
    assert.equal(app.messages.filter(message => message.type === 'session-recover').length, 1);
    assert.deepEqual(app.requests.map(request => request.options.headers.Authorization), ['Bearer test-token', 'Bearer renewed-token']);
    assert.equal(app.element('saveForm').hidden, false);
    assert.equal(app.element('category').value, 'category-id');
    await app.element('saveForm').handlers.submit({ preventDefault() {} });
    assert.equal(app.requests.at(-1).options.headers.Authorization, 'Bearer renewed-token');
    assert.match(app.element('status').textContent, /收藏成功/);
  });
}

test('a lost session that stays lost after one retry is not retried again', async () => {
  const recovered = { site: 'https://nest.example', token: 'renewed-token' };
  const app = await setup(true, false, {}, true, { recover: () => ({ ok: true, status: 'recovered', connection: recovered }) });
  assert.equal(app.requests.length, 2);
  assert.equal(app.messages.filter(message => message.type === 'session-recover').length, 1);
});

test('an account or space switch during save is not replayed into the new tenant', async () => {
  const switched = { ...sessionConnection, token: 'other-token', tenantId: 'other-tenant', sessionVersion: 2 };
  const app = await setup(false, false, { connection: { ...sessionConnection, tenantId: 'tenant-id' }, categoryCache: { ...categoryCache, tenantId: 'tenant-id', tenant: { id: 'tenant-id', name: '我的空间' } } }, true, {
    respond: (url, init) => init.headers.Authorization === 'Bearer test-token' ? { status: 401, body: {} } : { status: 200, body: portalBody('other-tenant') },
    recover: (message, storage) => { storage.connection = switched; delete storage.categoryCache; delete storage.lastCategory; return { ok: true, status: 'recovered', connection: switched, changed: true }; }
  });
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.filter(request => request.url.includes('/links?')).length, 1, 'the bookmark is never replayed');
  assert.match(app.element('status').textContent, /未保存到新空间/);
  assert.equal(app.requests.at(-1).url, 'https://nest.example/api/portal?publicView=false');
  assert.equal(app.storage.categoryCache.tenantId, 'other-tenant');
  assert.equal(app.storage.categoryCache.sessionVersion, 2);
  assert.equal(app.element('save').disabled, false, 'the user can confirm a category of the new space');
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.at(-1).url, 'https://nest.example/api/links?targetTenantId=other-tenant');
});

test('network failure or 5xx during recovery keeps the saved connection and offers a retry', async () => {
  const app = await setup(true, false, {}, true, { recover: () => ({ ok: false, status: 'unavailable', error: '暂时无法连接站点，已保留当前连接，请稍后重试。' }) });
  assert.equal(app.storage.connection.token, 'test-token');
  assert.match(app.element('status').textContent, /已保留当前连接/);
  assert.equal(app.element('saveForm').hidden, false);
  assert.equal(app.element('connectionForm').hidden, true);
  assert.equal(app.element('save').disabled, true);
  const server = await setup(false, false, {}, true, { respond: () => ({ status: 503, body: { message: '维护中' } }) });
  assert.equal(server.storage.connection.token, 'test-token');
  assert.equal(server.messages.some(message => message.type === 'session-recover'), false, '5xx is not an auth failure');
});

test('website logout broadcast resets the popup and a later login reconnects live', async () => {
  const app = await setup();
  assert.equal(app.element('saveForm').hidden, false);
  delete app.storage.connection;
  await app.broadcast({ type: 'session-updated' });
  assert.equal(app.element('connectionForm').hidden, false);
  assert.match(app.element('status').textContent, /退出登录/);
  app.storage.connection = autoConnection;
  await app.broadcast({ type: 'session-updated' });
  assert.equal(app.element('saveForm').hidden, false);
  assert.match(app.element('status').textContent, /已同步网站登录状态/);
});

test('a renewed token with the same session updates silently without reloading categories', async () => {
  const app = await setup();
  const before = app.requests.length;
  app.storage.connection = { ...app.storage.connection, token: 'renewed-token' };
  await app.broadcast({ type: 'session-updated' });
  assert.equal(app.requests.length, before);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.at(-1).options.headers.Authorization, 'Bearer renewed-token');
});

test('categoryCache never stores a plaintext token and legacy draft tokens are dropped', async () => {
  const app = await setup(false, false, { draftToken: 'leftover' });
  await settle();
  assert.equal(app.storage.draftToken, undefined);
  assert.equal('token' in app.storage.categoryCache, false);
  assert.equal(JSON.stringify(app.storage.categoryCache).includes('test-token'), false);
  assert.equal(app.storage.categoryCache.tenantId, 'tenant-id');
  assert.equal(app.storage.connection.tenantId, 'tenant-id', 'legacy connections learn their tenant');
});

test('an embedded panel without a valid one-time nonce never reads the claimed tab', async () => {
  const app = await setup(false, false, {}, true, { query: '?sourceTab=7&floatingNonce=forged' });
  assert.equal(app.element('url').value, 'https://example.com/');
  const missing = await setup(false, false, {}, true, { query: '?sourceTab=7' });
  assert.equal(missing.element('url').value, 'https://example.com/');
});

test('a near-expiry session asks the background to renew proactively', async () => {
  const soon = new Date(Date.now() + 86400000).toISOString();
  const app = await setup(false, false, { connection: { ...sessionConnection, tenantId: 'tenant-id', expiresAtUtc: soon } });
  assert.ok(app.messages.some(message => message.type === 'session-sync'));
  const later = await setup(false, false, { connection: { ...sessionConnection, expiresAtUtc: '2099-01-01T00:00:00Z' } });
  assert.equal(later.messages.some(message => message.type === 'session-sync'), false);
});

// ── Round 3: theme parity, duplicate detection and quick submit ──
const repoRoot = path.join(__dirname, '../..');
const readText = file => fs.readFileSync(path.join(repoRoot, file), 'utf8');
const portalThemes = ['default2', 'ocean', 'neon', 'paper', 'sakura', 'lime', 'blackgold', 'liquid', 'directory', 'workspace', 'launchpad', 'sunset'];
/** Reads the first (light or dark-only) Portal palette block of `theme` from palettes.css. */
function portalPalette(theme) {
  const css = readText('src/NestHub.Web/src/styles/tokens/palettes.css');
  // The first block with an accent is the light (or dark-only) palette; the shared dark-semantics block has none.
  const block = [...css.matchAll(/([^{}]+)\{([^}]*)\}/g)]
    .find(([, selector, body]) => selector.includes(`:root[data-portal-theme="${theme}"]`) && body.includes('--nh-accent:'))[2];
  const token = name => block.match(new RegExp(`${name}:\\s*([^;]+);`))[1].trim();
  return { bg: token('--nh-bg'), accent: token('--nh-accent'), onAccent: token('--nh-text-on-accent'), accentInk: token('--nh-accent-ink'), focus: token('--nh-focus') };
}
function collectorTokens(theme) {
  const block = readText('extensions/nesthub/themes.css').match(new RegExp(`\\[data-theme=${theme}\\]\\{([^}]*)\\}`))[1];
  return name => block.match(new RegExp(`(?:^|[;\\s])${name}:([^;]+);`))[1].trim();
}

test('all 12 collector themes use the exact Portal palette tokens, swatches and order', () => {
  const registry = readText('src/NestHub.Web/src/themes/registry.ts');
  assert.deepEqual([...registry.matchAll(/\{ name: '(\w+)', title:/g)].map(match => match[1]), portalThemes);
  const html = readText('extensions/nesthub/popup.html');
  assert.deepEqual([...html.matchAll(/id="theme-(\w+)"/g)].map(match => match[1]), portalThemes, 'theme grid follows the Portal order');
  const floating = readText('extensions/nesthub/floating.js');
  for (const theme of portalThemes) {
    const portal = portalPalette(theme);
    const token = collectorTokens(theme);
    assert.equal(token('--page'), portal.bg, `${theme} background`);
    assert.equal(token('--accent'), portal.accent, `${theme} accent`);
    assert.equal(token('--on-accent'), portal.onAccent, `${theme} text on accent`);
    assert.equal(token('--accent-text'), portal.accentInk, `${theme} accent ink`);
    assert.equal(token('--focus'), portal.focus, `${theme} focus ring`);
    assert.match(html, new RegExp(`id="theme-${theme}"[^>]*--swatch:${portal.accent}"`), `${theme} swatch`);
    const fab = floating.match(new RegExp(`\\b${theme}: \\{([^}]*)\\}`))[1];
    assert.match(fab, new RegExp(`bg: '${portal.bg}'`), `${theme} drawer background`);
    assert.match(fab, new RegExp(`focus: '${portal.focus}'`), `${theme} floating focus ring`);
  }
  const lime = collectorTokens('lime');
  assert.equal(lime('--accent'), '#c9f36b');
  assert.equal(lime('--accent-text'), '#3d6619', 'lime text and links never use the light fill colour');
  assert.equal(lime('--focus'), '#3d6619');
  assert.match(floating, /neon: \{ fill: '#15131f', ink: '#5ef2c8'.*bg: '#0e0d18'/);
  assert.match(floating, /blackgold: \{ fill: '#1b1a18', ink: '#d4b46c'.*bg: '#121212'/);
});

test('legacy coral colours and stale alias styles are gone from the collector', () => {
  for (const file of ['popup.css', 'themes.css', 'popup.html', 'floating.js', 'popup.js']) {
    const source = readText(`extensions/nesthub/${file}`).toLowerCase();
    for (const legacy of ['#ff535e', '#cb3d52', '#ed5363', '#f8a6af', '#ef5261', '珊瑚'])
      assert.equal(source.includes(legacy), false, `${file} still contains ${legacy}`);
    assert.equal(/data-theme=(coral|nord|glass|midnight)/.test(source), false, `${file} keeps a stale alias style`);
  }
  assert.equal(/\[data-theme=/.test(readText('extensions/nesthub/popup.css')), false, 'theme colours live only in themes.css');
  assert.match(readText('extensions/nesthub/floating.js'), /let theme = 'default2'/);
  assert.match(readText('extensions/nesthub/popup.css'), /\.theme-swatch\{width:9px;height:9px/);
});

test('theme descriptions cover the 12 Portal themes and legacy aliases migrate', async () => {
  const app = await setup();
  assert.equal(app.element('themeDescription').textContent, '靛蓝强调、白色面板与精细网格，经典清晰耐看。');
  const seen = new Set();
  for (const theme of portalThemes.slice(1)) {
    await app.element('theme-' + theme).handlers.click();
    assert.equal(app.context.document.documentElement.dataset.theme, theme);
    const description = app.element('themeDescription').textContent;
    assert.ok(description && !seen.has(description), `${theme} has its own description`);
    assert.equal(app.element('themeDescription').title, description, 'the one-line description keeps a full tooltip');
    seen.add(description);
  }
  for (const [legacy, theme] of [['coral', 'default2'], ['nord', 'ocean'], ['glass', 'liquid'], ['midnight', 'blackgold'], ['unknown', 'default2']]) {
    const migrated = await setup(false, false, { theme: legacy });
    assert.equal(migrated.context.document.documentElement.dataset.theme, theme, `${legacy} -> ${theme}`);
  }
});

const nestedPortal = (tenantId = 'tenant-id') => ({
  ...portalBody(tenantId),
  categories: [{
    name: '工具', links: [{ url: 'https://example.com/', categoryName: '工具' }],
    children: [{ name: '设计', links: [{ url: 'https://nested.example/path?q=1#top' }], children: [{ name: '图标', links: [{ url: 'https://deep.example/a' }] }] }]
  }],
  featuredLinks: [{ url: 'https://featured.example', categoryName: '精选' }, { url: 'javascript:alert(1)' }]
});
const editUrl = (app, value) => { app.element('url').value = value; app.element('url').handlers.input(); };

test('duplicate URLs are detected from the fetched portal across nested categories and featured links', async () => {
  const app = await setup(false, false, {}, true, { respond: url => ({ status: 200, body: url.includes('/portal?') ? nestedPortal() : {} }) });
  assert.equal(app.requests.length, 1, 'the duplicate index reuses the category request');
  assert.equal(app.element('duplicate').hidden, false);
  assert.equal(app.element('duplicate').textContent, '已收藏至「工具」');
  assert.match(app.element('duplicate').title, /仍可再次保存/);
  editUrl(app, 'https://nested.example/path?q=1#top');
  assert.equal(app.element('duplicate').textContent, '已收藏至「设计」');
  editUrl(app, 'https://nested.example/path?q=1');
  assert.equal(app.element('duplicate').hidden, true, 'query and hash are part of the identity');
  editUrl(app, 'https://deep.example/a');
  assert.equal(app.element('duplicate').textContent, '已收藏至「图标」');
  editUrl(app, '  https://FEATURED.example  ');
  assert.equal(app.element('duplicate').textContent, '已收藏至「精选」', 'addresses are normalized with new URL().href');
  editUrl(app, 'not a url');
  assert.equal(app.element('duplicate').hidden, true);
  assert.deepEqual({ ...app.storage.linkIndex, links: undefined, entries: undefined }, { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, links: undefined, entries: undefined });
  assert.equal(Object.keys(app.storage.linkIndex.links).length, 4, 'non-http links are skipped');
  editUrl(app, 'https://example.com/');
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.at(-1).url, 'https://nest.example/api/links?targetTenantId=tenant-id', 'a duplicate can still be saved intentionally');
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.filter(request => request.url.includes('/links?')).length, 1, 'the same-session double-click guard stays');
});

test('recent saves flag duplicates on the next open from cache without any request', async () => {
  const app = await setup(false, false, {}, true, { respond: url => ({ status: 200, body: url.includes('/portal?') ? nestedPortal() : {} }) });
  editUrl(app, 'https://fresh.example/page?x=1');
  assert.equal(app.element('duplicate').hidden, true);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.element('duplicate').textContent, '已收藏至「工具」');
  assert.deepEqual({ ...app.storage.recentSaves.items[0] }, { url: 'https://fresh.example/page?x=1', categoryName: '工具', title: 'Example' });
  const reopened = await setup(false, false, { ...app.storage });
  assert.equal(reopened.requests.length, 0, 'a category cache hit never triggers a request');
  editUrl(reopened, 'https://fresh.example/page?x=1');
  assert.equal(reopened.element('duplicate').textContent, '已收藏至「工具」');
  editUrl(reopened, 'https://example.com/');
  assert.equal(reopened.element('duplicate').textContent, '已收藏至「工具」', 'the stored portal index is reused from cache too');
});

test('recent saves are bounded per session', async () => {
  const items = Array.from({ length: 30 }, (_, i) => ({ url: `https://old.example/${i}`, categoryName: '旧' }));
  const app = await setup(false, false, { recentSaves: { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, items } });
  editUrl(app, 'https://new.example/');
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.storage.recentSaves.items.length, 30);
  assert.equal(app.storage.recentSaves.items[0].url, 'https://new.example/');
});

test('duplicate indexes of another tenant or session are never used and disconnect clears them', async () => {
  const connection = { ...sessionConnection, tenantId: 'tenant-id' };
  const cache = { ...categoryCache, tenantId: 'tenant-id', tenant: { id: 'tenant-id', name: '我的空间' } };
  const foreign = { site: 'https://nest.example', tenantId: 'other-tenant', sessionVersion: 1 };
  const app = await setup(false, false, {
    connection, categoryCache: cache,
    linkIndex: { ...foreign, links: { 'https://example.com/': '别人的分类' } },
    recentSaves: { ...foreign, items: [{ url: 'https://example.com/', categoryName: '别人的分类' }] }
  });
  assert.equal(app.requests.length, 0);
  assert.equal(app.element('duplicate').hidden, true, 'another tenant never leaks into this space');
  const stale = await setup(false, false, { connection, categoryCache: cache, linkIndex: { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 2, links: { 'https://example.com/': '旧会话' } } });
  assert.equal(stale.element('duplicate').hidden, true, 'another session version is ignored');
  const own = await setup(false, false, { connection, categoryCache: cache, linkIndex: { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, links: { 'https://example.com/': '我的分类' } } });
  assert.equal(own.element('duplicate').textContent, '已收藏至「我的分类」');
  await own.element('disconnect').handlers.click();
  assert.equal(own.storage.linkIndex, undefined);
  assert.equal(own.storage.recentSaves, undefined);
  assert.equal(own.element('duplicate').hidden, true);
});

test('a tenant switch drops the previous duplicate indexes and indexes the new space', async () => {
  const app = await setup(false, false, {
    connection: { ...sessionConnection, tenantId: 'old-tenant' },
    linkIndex: { site: 'https://nest.example', tenantId: 'old-tenant', sessionVersion: 1, links: { 'https://example.com/': '旧空间' } },
    recentSaves: { site: 'https://nest.example', tenantId: 'old-tenant', sessionVersion: 1, items: [{ url: 'https://example.com/', categoryName: '旧空间' }] }
  }, true, { respond: url => ({ status: 200, body: url.includes('/portal?') ? nestedPortal('tenant-id') : {} }) });
  assert.equal(app.storage.connection.sessionVersion, 2);
  assert.equal(app.storage.recentSaves, undefined);
  assert.equal(app.storage.linkIndex.tenantId, 'tenant-id');
  assert.equal(app.storage.linkIndex.sessionVersion, 2);
  assert.equal(app.element('duplicate').textContent, '已收藏至「工具」', 'only the new space is reported');
});

test('Ctrl/Cmd+Enter submits the save form while IME, repeat, saving and plain Enter are ignored', async () => {
  const app = await setup();
  const submits = [];
  app.element('saveForm').requestSubmit = submitter => submits.push(submitter);
  const press = init => {
    const event = { key: 'Enter', ctrlKey: false, metaKey: false, isComposing: false, repeat: false, keyCode: 13, prevented: false, preventDefault() { this.prevented = true; }, ...init };
    app.element('saveForm').handlers.keydown(event);
    return event;
  };
  assert.equal(press({ ctrlKey: true }).prevented, true);
  assert.equal(submits.length, 1);
  assert.equal(submits[0], app.element('save'), 'the save button is the submitter');
  press({ metaKey: true });
  assert.equal(submits.length, 2);
  assert.equal(press({}).prevented, false, 'plain Enter keeps its newline in the description');
  assert.equal(press({ ctrlKey: true, isComposing: true }).prevented, false, 'IME composition confirms text first');
  press({ ctrlKey: true, keyCode: 229 });
  press({ ctrlKey: true, repeat: true });
  press({ key: 'a', ctrlKey: true });
  assert.equal(submits.length, 2);
  app.element('save').disabled = true;
  press({ ctrlKey: true });
  assert.equal(submits.length, 2, 'a disabled save button blocks the shortcut');
  app.element('save').disabled = false;
  let release;
  const original = app.context.fetch;
  app.context.fetch = async (...args) => { await new Promise(resolve => { release = resolve; }); return original(...args); };
  const pending = app.element('saveForm').handlers.submit({ preventDefault() {} });
  press({ ctrlKey: true });
  assert.equal(submits.length, 2, 'no shortcut submit while saving');
  release(); await pending;
  assert.match(readText('extensions/nesthub/popup.html'), /<kbd id="saveShortcut"[^>]*>Ctrl\+↵<\/kbd>/);
});

test('the connection pill shows the space and sync state with a full tooltip', async () => {
  const app = await setup(false, false, { connection: { ...sessionConnection, tenantId: 'tenant-id' }, categoryCache: { ...categoryCache, tenantId: 'tenant-id', tenant: { id: 'tenant-id', name: '一个名字非常非常长的团队导航空间' } } });
  assert.equal(app.element('space').hidden, false);
  assert.equal(app.element('spaceName').textContent, '一个名字非常非常长的团队导航空间');
  assert.equal(app.element('syncState').textContent, '已同步');
  assert.match(app.element('space').title, /一个名字非常非常长的团队导航空间/);
  app.element('url').value = 'https://example.com/' + 'x'.repeat(2000);
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.element('status').title, app.element('status').textContent, 'long status messages keep a full tooltip');
});

test('the bookmark index stores titles for omnibox search without any token', async () => {
  const app = await setup(false, false, {}, true, { respond: url => ({ status: 200, body: url.includes('/portal?') ? {
    ...nestedPortal(), categories: [{ name: '工具', links: [{ url: 'https://example.com/', title: '示例 <站点>' }], children: [{ name: '设计', links: [{ url: 'https://nested.example/path?q=1#top', title: 'x'.repeat(200) }] }] }]
  } : {} }) });
  const entries = app.storage.linkIndex.entries.map(entry => ({ ...entry }));
  assert.deepEqual(entries[0], { t: '示例 <站点>', u: 'https://example.com/', c: '工具' });
  assert.equal(entries[1].t.length, 120, 'titles are bounded');
  assert.equal(entries[1].c, '设计');
  assert.deepEqual(entries.at(-1), { t: '', u: 'https://featured.example/', c: '精选' });
  assert.equal(JSON.stringify(app.storage.linkIndex).includes('test-token'), false);
  assert.equal(JSON.stringify(app.storage.categoryCache).includes('test-token'), false);
});

test('the saved badge checkbox is staged, merges the tabs permission request and is saved with the settings', async () => {
  const app = await setup(false, false, { openOnStartup: false, floatingEnabled: false });
  assert.equal(app.element('savedBadge').checked, false, 'off by default');
  app.element('savedBadge').checked = true;
  await app.element('savedBadge').handlers.change();
  assert.match(app.element('status').textContent, /尚未保存/);
  assert.equal(app.permissionRequests.length, 0);
  app.element('floating').checked = true;
  await app.element('saveStartup').handlers.click();
  assert.equal(app.permissionRequests.length, 1, 'tabs and site access are requested together once');
  assert.deepEqual(Array.from(app.permissionRequests[0].permissions), ['tabs']);
  assert.deepEqual(Array.from(app.permissionRequests[0].origins), ['http://*/*', 'https://*/*']);
  assert.equal(app.messages.at(-1).settings.showSavedBadge, true);
  assert.equal(app.storage.showSavedBadge, true);
  const reopened = await setup(false, false, { showSavedBadge: true });
  assert.equal(reopened.element('savedBadge').checked, true);
});

test('a denied tabs permission keeps the saved badge off', async () => {
  const app = await setup(false, false, { showSavedBadge: false }, false);
  app.element('savedBadge').checked = true;
  await app.element('saveStartup').handlers.click();
  assert.equal(app.storage.showSavedBadge, false);
  assert.ok(!app.messages.some(message => message.type === 'settings-save'));
  assert.equal(app.element('savedBadge').disabled, false);
});

test('a pasted long-lived nh_ API key connects as an API key and the form explains it', async () => {
  const html = fs.readFileSync(path.join(__dirname, '../nesthub/popup.html'), 'utf8');
  assert.match(html, /nh_<\/code> 开头的长期 API Key/);
  assert.match(html, /placeholder="粘贴 nh_ 开头的长期 API Key 或 JWT"/);
  assert.match(html, /id="savedBadge"/);
  const { element, storage } = await setup();
  element('site').value = 'https://nest.example';
  element('token').value = 'nh_long_lived_key';
  await element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(storage.connection.authMode, 'apiKey');
  assert.equal(storage.connection.source, 'manual');
  assert.equal(storage.connection.expiresAtUtc, null);
});

test('v1.9.0 duplicate bookmark can be edited inline via PUT /api/links/{id}', async () => {
  let putRequest = null;
  const app = await setup(false, false, {}, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) {
        return {
          status: 200,
          body: {
            ...portalBody(),
            categories: [{
              id: 'category-id', name: '工具',
              links: [{ id: 'link-42', categoryId: 'category-id', title: 'Old Title', url: 'https://example.com/', description: 'Old desc', tags: 'dev', isPinned: true }],
              children: []
            }]
          }
        };
      }
      if (init.method === 'PUT' && url.includes('/api/links/link-42')) {
        putRequest = { url, body: JSON.parse(init.body) };
        return { status: 200, body: { id: 'link-42' } };
      }
      return { status: 200, body: {} };
    }
  });
  assert.equal(app.element('editExisting').hidden, false);
  await app.element('editExisting').handlers.click();
  assert.equal(app.element('title').value, 'Old Title');
  assert.equal(app.element('tags').value, 'dev');
  assert.equal(app.element('pinned').checked, true);
  assert.equal(app.element('saveLabel').textContent, '更新已有收藏');

  app.element('title').value = 'Updated Title';
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.ok(putRequest, 'submitted PUT request for existing link');
  assert.equal(putRequest.body.title, 'Updated Title');
  assert.match(app.element('status').textContent, /已更新/);
});

test('v1.9.0 network failure enqueues offline pending save and retries with exact same X-Idempotency-Key', async () => {
  let failPost = true;
  const sentKeys = [];
  const app = await setup(false, false, {}, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (init.method === 'POST' && url.includes('/api/links')) {
        sentKeys.push(init.headers['X-Idempotency-Key']);
        if (failPost) throw new TypeError('Failed to fetch');
        return { status: 200, body: { id: 'saved-1' } };
      }
      return { status: 200, body: {} };
    }
  });
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  const queues = app.storage.pendingQueues;
  assert.ok(queues && Object.keys(queues).length === 1);
  const [queueKey] = Object.keys(queues);
  assert.equal(queues[queueKey].length, 1);
  assert.equal(app.element('pendingBox').hidden, false);
  assert.match(app.element('status').textContent, /离线待同步队列/);

  const queuedKey = queues[queueKey][0].idempotencyKey;
  assert.ok(queuedKey && queuedKey.length >= 8);
  assert.equal(sentKeys[0], queuedKey, 'initial failed POST and queued item share the exact same idempotency key');

  failPost = false;
  await app.element('retryPending').handlers.click();
  assert.equal(sentKeys.length, 2);
  assert.equal(sentKeys[1], sentKeys[0], 'retried offline save preserves the initial POST idempotency key');
  assert.equal(app.storage.pendingQueues, undefined);
  assert.equal(app.element('pendingBox').hidden, true);
});

test('v1.9.0 multi-site profile switcher switches connection and isolates caches', async () => {
  const siteProfiles = [
    { site: 'https://nest.example', tenantId: 'tenant-id', tenantName: '空间 A', token: 'tok-a', authMode: 'apiKey', source: 'manual', expiresAtUtc: null },
    { site: 'https://work.example', tenantId: 'tenant-b', tenantName: '公司空间', token: 'tok-b', authMode: 'apiKey', source: 'manual', expiresAtUtc: null }
  ];
  const app = await setup(false, false, { siteProfiles }, true, {
    respond: url => {
      if (url.startsWith('https://work.example/api/portal')) {
        return { status: 200, body: { isAuthenticated: true, canEdit: true, tenant: { id: 'tenant-b', name: '公司空间' }, editor: { categoryOptions: [{ id: 'cat-b', name: '内网', level: 0 }] } } };
      }
      return { status: 200, body: portalBody() };
    }
  });
  assert.equal(app.element('profilesSection').hidden, false);
  app.element('profileSelect').value = 'https://work.example\0tenant-b';
  await app.element('switchProfile').handlers.click();
  assert.equal(app.storage.connection.site, 'https://work.example');
  assert.equal(app.storage.connection.tenantId, 'tenant-b');
  assert.equal(app.element('spaceName').textContent, '公司空间');
  assert.equal(app.element('category').value, 'cat-b');
});

test('v1.9.0 audit P1-1: disconnect removes active profile credentials and removing active profile disconnects', async () => {
  const siteProfiles = [
    { site: 'https://nest.example', tenantId: 'tenant-id', tenantName: '空间 A', token: 'test-token', authMode: 'apiKey', source: 'manual', expiresAtUtc: null },
    { site: 'https://work.example', tenantId: 'tenant-b', tenantName: '公司空间', token: 'tok-b', authMode: 'apiKey', source: 'manual', expiresAtUtc: null }
  ];
  const app = await setup(false, false, { siteProfiles });
  await app.element('disconnect').handlers.click();
  assert.equal(app.storage.connection, undefined);
  assert.equal(app.storage.siteProfiles.length, 1);
  assert.equal(app.storage.siteProfiles[0].site, 'https://work.example', 'active profile token must be purged on disconnect');

  const app2 = await setup(false, false, { siteProfiles });
  app2.element('profileSelect').value = 'https://nest.example\0tenant-id';
  await app2.element('removeProfile').handlers.click();
  assert.equal(app2.storage.connection, undefined, 'removing active profile must disconnect active session');
  assert.equal(app2.element('connectionForm').hidden, false);
  assert.equal(app2.storage.siteProfiles.length, 1);
});

test('v1.9.0 audit P1-2: failed profile switch (denied permission or bad token) preserves original connection and categories', async () => {
  const siteProfiles = [
    { site: 'https://nest.example', tenantId: 'tenant-id', tenantName: '空间 A', token: 'tok-a', authMode: 'apiKey', source: 'manual', expiresAtUtc: null },
    { site: 'https://work.example', tenantId: 'tenant-b', tenantName: '公司空间', token: 'tok-b', authMode: 'apiKey', source: 'manual', expiresAtUtc: null }
  ];
  const app = await setup(false, false, { siteProfiles }, false, {
    permissionsContains: value => value.origins[0] === 'https://nest.example/*'
  });
  app.element('profileSelect').value = 'https://work.example\0tenant-b';
  await app.element('switchProfile').handlers.click();
  assert.equal(app.permissionRequests.length, 1, 'must request missing target origin permission');
  assert.equal(app.storage.connection.site, 'https://nest.example', 'denied switch must keep original connection');
  assert.equal(app.element('spaceName').textContent, '我的空间');
  assert.equal(app.element('category').value, 'category-id');
  assert.match(app.element('status').textContent, /已保留当前连接/);
});

test('v1.9.0 audit P1-4 & P2-1: concurrent flush preserves newly enqueued item, retries 429/503 and drops permanent 400', async () => {
  let releaseFirstFlush;
  let firstFlushEntered = false;
  let mode = 'slow-first';
  const app = await setup(false, false, {
    connection: { site: 'https://nest.example', token: 'test-token', tenantId: 'tenant-id', sessionVersion: 1 },
    pendingQueues: {
      'https://nest.example\ntenant-id\n1': [
        { idempotencyKey: 'item-key-1111', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'A', url: 'https://a.example/' }, categoryName: '工具', createdAt: 1 },
        { idempotencyKey: 'item-key-2222', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'B', url: 'https://b.example/' }, categoryName: '工具', createdAt: 2 },
        { idempotencyKey: 'item-key-3333', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'C', url: 'https://c.example/' }, categoryName: '工具', createdAt: 3 }
      ],
      'https://other.example\ntenant-x\n1': [
        { idempotencyKey: 'other-key-9999', targetTenant: 'tenant-x', payload: { categoryId: 'c', title: 'X', url: 'https://x.example/' }, categoryName: '其他', createdAt: 1 }
      ]
    }
  }, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (init.method === 'POST' && url.includes('/api/links')) {
        const key = init.headers['X-Idempotency-Key'];
        if (key === 'item-key-1111') return { status: 200, body: { id: 'ok-1' } };
        if (key === 'item-key-2222') return { status: 429, body: { message: 'rate limited' } };
        if (key === 'item-key-3333') return { status: 400, body: { message: 'invalid category' } };
        if (mode === 'offline-new') return { status: 503, body: { message: 'unavailable' } };
      }
      return { status: 200, body: {} };
    }
  });
  // Wait for the non-blocking init() auto-flush to settle.
  for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve));
  // After init auto-flush completes:
  // item-1 succeeded (removed), item-2 hit 429 (kept!), item-3 hit 400 (dropped!), other session's queue untouched!
  const ownQueue = app.storage.pendingQueues['https://nest.example\ntenant-id\n1'];
  assert.equal(ownQueue.length, 1);
  assert.equal(ownQueue[0].idempotencyKey, 'item-key-2222', '429 transient error must be kept while 400 permanent error is dropped');
  assert.equal(app.storage.pendingQueues['https://other.example\ntenant-x\n1'].length, 1, 'other site queue must remain isolated');

  // Now simulate concurrent enqueue while a manual flush is in-flight
  const origFetch = app.context.fetch;
  app.context.fetch = async (url, init) => {
    if (init?.method === 'POST' && init?.headers?.['X-Idempotency-Key'] === 'item-key-2222' && !firstFlushEntered) {
      firstFlushEntered = true;
      await new Promise(resolve => { releaseFirstFlush = resolve; });
      return { ok: true, status: 200, json: async () => ({ id: 'ok-2' }) };
    }
    return origFetch(url, init);
  };
  mode = 'offline-new';
  const flushPromise = app.element('retryPending').handlers.click();
  for (let i = 0; i < 5 && !firstFlushEntered; i++) await new Promise(resolve => setImmediate(resolve));
  assert.equal(firstFlushEntered, true);
  // While item-2 is mid-flush, user submits a new URL that hits 503 and enqueues
  app.element('url').value = 'https://new-offline.example/';
  app.element('title').value = 'New Offline';
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  releaseFirstFlush();
  await flushPromise;

  const afterQueue = app.storage.pendingQueues['https://nest.example\ntenant-id\n1'];
  assert.equal(afterQueue.length, 1, 'newly enqueued item during flush must NOT be overwritten');
  assert.equal(afterQueue[0].payload.url, 'https://new-offline.example/');
});

test('v1.9.0 audit P2-2: editing URL stays in PUT edit mode and cancelEdit restores original page fields', async () => {
  let putRequest = null;
  const app = await setup(false, false, {}, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) {
        return {
          status: 200,
          body: {
            ...portalBody(),
            categories: [{
              id: 'category-id', name: '工具',
              links: [{ id: 'link-99', categoryId: 'category-id', title: 'Old Title', url: 'https://example.com/', description: 'Old desc', tags: 'dev', isPinned: false }],
              children: []
            }]
          }
        };
      }
      if (init.method === 'PUT' && url.includes('/api/links/link-99')) {
        putRequest = { url, body: JSON.parse(init.body) };
        return { status: 200, body: { id: 'link-99' } };
      }
      return { status: 200, body: {} };
    }
  });
  await app.element('editExisting').handlers.click();
  editUrl(app, 'https://example.com/moved');
  assert.equal(app.element('saveLabel').textContent, '更新已有收藏', 'changing URL in edit mode must keep edit mode');
  assert.equal(app.element('cancelEdit').hidden, false);

  // Cancel restores original source page URL & title
  await app.element('cancelEdit').handlers.click();
  assert.equal(app.element('url').value, 'https://example.com/');
  assert.equal(app.element('title').value, 'Example');
  assert.equal(app.element('saveLabel').textContent, '添加到 NestHub');

  // Re-enter edit mode, change URL, and submit -> MUST send PUT to link-99!
  await app.element('editExisting').handlers.click();
  editUrl(app, 'https://example.com/updated-path');
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.ok(putRequest, 'must submit PUT even after URL was modified');
  assert.equal(putRequest.body.url, 'https://example.com/updated-path');
});

test('v1.9.0 audit P1-1 & P1-2: switchSiteProfile blocks submit while switching and cannot resurrect credentials after disconnect', async () => {
  let releasePortal;
  let portalPending = false;
  const siteProfiles = [
    { site: 'https://nest.example', tenantId: 'tenant-id', tenantName: '空间 A', token: 'tok-a', authMode: 'apiKey', source: 'manual', expiresAtUtc: null },
    { site: 'https://work.example', tenantId: 'tenant-b', tenantName: '公司空间', token: 'tok-b', authMode: 'apiKey', source: 'manual', expiresAtUtc: null }
  ];
  const app = await setup(false, false, { siteProfiles });
  const origFetch = app.context.fetch;
  app.context.fetch = async (url, init) => {
    if (url.startsWith('https://work.example/api/portal')) {
      portalPending = true;
      await new Promise(resolve => { releasePortal = resolve; });
      return {
        ok: true, status: 200,
        json: async () => ({ isAuthenticated: true, canEdit: true, tenant: { id: 'tenant-b', name: '公司空间' }, editor: { categoryOptions: [{ id: 'cat-b', name: '内网', level: 0 }] } })
      };
    }
    return origFetch(url, init);
  };
  app.element('profileSelect').value = 'https://work.example\0tenant-b';
  const switchPromise = app.element('switchProfile').handlers.click();
  for (let i = 0; i < 10 && !portalPending; i++) await new Promise(resolve => setImmediate(resolve));
  assert.equal(portalPending, true);
  assert.equal(app.element('save').disabled, true, 'save button must stay disabled while switching');
  const beforeRequests = app.requests.length;
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  assert.equal(app.requests.length, beforeRequests, 'saveForm submit must be ignored while switchingProfile is active');

  // Disconnect while switchSiteProfile is still awaiting portal response
  await app.element('disconnect').handlers.click();
  releasePortal();
  await switchPromise;
  assert.equal(app.storage.connection, undefined, 'in-flight switchSiteProfile must never resurrect credentials after disconnect');
  assert.equal(app.element('connectionForm').hidden, false);
});

test('v1.9.0 audit P2-1 & legacy migration: 408 enqueues offline save and legacy pendingSaves migrates cleanly', async () => {
  const syncedKeys = [];
  const app = await setup(false, false, {
    connection: { site: 'https://nest.example', token: 'test-token', tenantId: 'tenant-id', sessionVersion: 1 },
    pendingSaves: {
      site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1,
      items: [{ idempotencyKey: 'legacy-key-0001', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'Legacy', url: 'https://legacy.example/' }, categoryName: '工具', createdAt: 1 }]
    }
  }, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (init.method === 'POST' && url.includes('/api/links')) {
        const key = init.headers['X-Idempotency-Key'];
        syncedKeys.push(key);
        if (key === 'legacy-key-0001') return { status: 200, body: { id: 'migrated-1' } };
        return { status: 408, body: { message: 'Request Timeout' } };
      }
      return { status: 200, body: {} };
    }
  });
  for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve));
  assert.ok(syncedKeys.includes('legacy-key-0001'), 'legacy pendingSaves item must be migrated and synced');
  assert.equal(app.storage.pendingSaves, undefined, 'legacy key is removed after sync');

  // Submitting a new URL that returns 408 must enqueue into pendingQueues
  app.element('url').value = 'https://timeout408.example/';
  app.element('title').value = 'Timeout 408';
  await app.element('saveForm').handlers.submit({ preventDefault() {} });
  const queue = app.storage.pendingQueues?.['https://nest.example\ntenant-id\n1'];
  assert.equal(queue?.length, 1, 'HTTP 408 must be treated as transient and enqueued');
  assert.equal(queue[0].payload.url, 'https://timeout408.example/');
});

test('v1.9.0 audit P2-2: cancelEdit restores the category selected prior to entering edit mode', async () => {
  const app = await setup(false, false, {}, true, {
    respond: url => {
      if (url.includes('/api/portal')) {
        return {
          status: 200,
          body: {
            isAuthenticated: true, canEdit: true,
            tenant: { id: 'tenant-id', name: '我的空间' },
            editor: { categoryOptions: [{ id: 'cat-1', name: '默认分类', level: 0 }, { id: 'cat-2', name: '收藏分类', level: 0 }] },
            categories: [{
              id: 'cat-2', name: '收藏分类',
              links: [{ id: 'link-cat2', categoryId: 'cat-2', title: 'Saved', url: 'https://example.com/' }],
              children: []
            }]
          }
        };
      }
      return { status: 200, body: {} };
    }
  });
  assert.equal(app.element('category').value, 'cat-1');
  await app.element('editExisting').handlers.click();
  assert.equal(app.element('category').value, 'cat-2', 'edit mode switches to the existing link category');
  await app.element('cancelEdit').handlers.click();
  assert.equal(app.element('category').value, 'cat-1', 'cancelEdit must restore the prior category selection');
});

test('v1.9.0 audit legacy migration edge cases: lossless overflow merge, reconnect preservation, and cross-session disconnect safety', async () => {
  // 1. Coexistence & capacity overflow: 20 items in pendingQueues + 2 distinct items in legacy pendingSaves -> all 22 preserved & synced!
  const twentyItems = Array.from({ length: 20 }, (_, i) => ({
    idempotencyKey: `new-key-${String(i).padStart(4, '0')}`,
    targetTenant: 'tenant-id',
    payload: { categoryId: 'category-id', title: `New ${i}`, url: `https://new${i}.example/` },
    categoryName: '工具',
    createdAt: i + 1
  }));
  const legacyTwo = [
    { idempotencyKey: 'legacy-overflow-1', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'Leg1', url: 'https://leg1.example/' }, categoryName: '工具', createdAt: 100 },
    { idempotencyKey: 'legacy-overflow-2', targetTenant: 'tenant-id', payload: { categoryId: 'category-id', title: 'Leg2', url: 'https://leg2.example/' }, categoryName: '工具', createdAt: 101 }
  ];
  const synced = [];
  const app1 = await setup(false, false, {
    connection: { site: 'https://nest.example', token: 'test-token', tenantId: 'tenant-id', sessionVersion: 1 },
    pendingQueues: { 'https://nest.example\ntenant-id\n1': twentyItems },
    pendingSaves: { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, items: legacyTwo }
  }, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (init.method === 'POST' && url.includes('/api/links')) {
        synced.push(init.headers['X-Idempotency-Key']);
        return { status: 200, body: { id: 'ok' } };
      }
      return { status: 200, body: {} };
    }
  });
  for (let i = 0; i < 40; i++) await new Promise(resolve => setImmediate(resolve));
  assert.equal(synced.length, 22, 'all 20 new + 2 legacy items must survive lossless merge and sync');
  assert.ok(synced.includes('legacy-overflow-1') && synced.includes('legacy-overflow-2'));
  assert.equal(app1.storage.pendingSaves, undefined);
  assert.equal(app1.storage.pendingQueues, undefined);

  // 2. Reconnect via connectWithToken must migrate legacy pendingSaves instead of deleting it
  const app2 = await setup(false, false, {
    connection: undefined,
    pendingSaves: {
      site: 'https://other.example', tenantId: 'other-tenant', sessionVersion: 1,
      items: [{ idempotencyKey: 'other-legacy-01', targetTenant: 'other-tenant', payload: { categoryId: 'c1', title: 'Other', url: 'https://other.example/1' }, categoryName: '旧', createdAt: 1 }]
    }
  });
  app2.element('site').value = 'https://nest.example';
  app2.element('token').value = 'nh_new_token';
  await app2.element('connectionForm').handlers.submit({ preventDefault() {}, submitter: {} });
  assert.equal(app2.storage.pendingSaves, undefined);
  assert.equal(app2.storage.pendingQueues?.['https://other.example\nother-tenant\n1']?.length, 1, 'reconnect must migrate and preserve other session legacy queue');

  // 3. Disconnecting active session A must NOT delete session B's legacy pendingSaves
  const app3 = await setup(false, false, {
    connection: { site: 'https://nest.example', token: 'test-token', tenantId: 'tenant-id', sessionVersion: 1 },
    pendingSaves: {
      site: 'https://work.example', tenantId: 'tenant-b', sessionVersion: 1,
      items: [{ idempotencyKey: 'work-legacy-01', targetTenant: 'tenant-b', payload: { categoryId: 'c2', title: 'Work', url: 'https://work.example/1' }, categoryName: '工作', createdAt: 1 }]
    }
  });
  await app3.element('disconnect').handlers.click();
  assert.equal(app3.storage.pendingSaves, undefined);
  assert.equal(app3.storage.pendingQueues?.['https://work.example\ntenant-b\n1']?.length, 1, 'disconnecting A must preserve migrated legacy queue of B');

  // 4. 20 new + 20 legacy = 40 migrated items, then enqueue 1 more while offline -> all 20 legacy items + new item survive!
  const legacyTwenty = Array.from({ length: 20 }, (_, i) => ({
    idempotencyKey: `legacy-20-${String(i).padStart(2, '0')}`,
    targetTenant: 'tenant-id',
    payload: { categoryId: 'category-id', title: `Leg ${i}`, url: `https://legacy${i}.example/` },
    categoryName: '工具',
    createdAt: 200 + i
  }));
  const app4 = await setup(false, false, {
    connection: { site: 'https://nest.example', token: 'test-token', tenantId: 'tenant-id', sessionVersion: 1 },
    pendingQueues: { 'https://nest.example\ntenant-id\n1': twentyItems },
    pendingSaves: { site: 'https://nest.example', tenantId: 'tenant-id', sessionVersion: 1, items: legacyTwenty }
  }, true, {
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (init.method === 'POST' && url.includes('/api/links')) return { status: 503, body: { message: 'offline' } };
      return { status: 200, body: {} };
    }
  });
  for (let i = 0; i < 40; i++) await new Promise(resolve => setImmediate(resolve));
  const beforeQueue = app4.storage.pendingQueues['https://nest.example\ntenant-id\n1'];
  assert.equal(beforeQueue.length, 40, '20 new + 20 legacy must migrate losslessly to 40 items');
  app4.element('url').value = 'https://extra-41.example/';
  app4.element('title').value = 'Extra 41';
  await app4.element('saveForm').handlers.submit({ preventDefault() {} });
  const afterQueue = app4.storage.pendingQueues['https://nest.example\ntenant-id\n1'];
  const afterKeys = new Set(afterQueue.map(item => item.idempotencyKey));
  for (let i = 0; i < 20; i++) {
    assert.ok(afterKeys.has(`legacy-20-${String(i).padStart(2, '0')}`), `migrated legacy item ${i} must never be evicted by new enqueue`);
  }
  assert.ok(afterQueue.some(item => item.payload.url === 'https://extra-41.example/'), 'newly enqueued item must be preserved');

  // 5. Enqueuing a new offline save with the SAME URL as a migrated legacy item must NOT overwrite or drop the migrated item
  app4.element('url').value = 'https://legacy0.example/';
  app4.element('title').value = 'Duplicate Same URL';
  await app4.element('saveForm').handlers.submit({ preventDefault() {} });
  const afterSameUrl = app4.storage.pendingQueues['https://nest.example\ntenant-id\n1'];
  assert.ok(afterSameUrl.some(item => item.idempotencyKey === 'legacy-20-00' && item.migrated === true), 'same-URL new enqueue must not drop migrated legacy item');
  assert.ok(afterSameUrl.some(item => item.payload.url === 'https://legacy0.example/' && !item.migrated), 'new same-URL item is also queued');
});

test('v2.0.0 batch-collect current window tabs filters internal/self pages and posts to batch-create', async () => {
  let batchBody = null;
  const app = await setup(false, false, {}, true, {
    permissionsContains: () => false,
    tabsQuery: query => query.active
      ? [{ id: 1, title: 'Page A', url: 'https://a.example/' }]
      : [
          { id: 1, title: 'Page A', url: 'https://a.example/', favIconUrl: 'https://a.example/favicon.ico' },
          { id: 2, title: 'Duplicate A', url: 'https://a.example/' },
          { id: 3, title: 'NestHub Self', url: 'https://nest.example/admin' },
          { id: 4, title: 'Chrome Settings', url: 'chrome://settings' },
          { id: 5, title: 'Page B', url: 'https://b.example/docs' }
        ],
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (url.includes('/api/admin/links/batch-create')) {
        batchBody = JSON.parse(init.body);
        return { status: 200, body: { categoryId: 'new-cat', categoryName: '调研资料', created: 2, skipped: 0 } };
      }
      return { status: 200, body: {} };
    }
  });
  app.element('batchCategoryName').value = '调研资料';
  await app.element('collectAllTabs').handlers.click();
  assert.equal(app.permissionRequests.length, 1);
  assert.deepEqual(Array.from(app.permissionRequests[0].permissions), ['tabs']);
  assert.equal(batchBody.newCategoryName, '调研资料');
  assert.equal(batchBody.links.length, 2, 'must deduplicate and skip self origin & chrome:// tabs');
  assert.deepEqual(batchBody.links.map(l => l.url), ['https://a.example/', 'https://b.example/docs']);
  assert.match(app.element('status').textContent, /已收拢 2 个标签页/);
});

test('v2.0.0 optional Chrome bookmarks import and safe incremental mirror export never delete user bookmarks', async () => {
  let batchBody = null;
  const removedTrees = [];
  const removedIds = [];
  let nextBmId = 100;
  // In-memory bookmark store simulating Chrome bookmarks API.
  const nodes = new Map([
    ['0', { id: '0', parentId: null, title: '' }],
    ['1', { id: '1', parentId: '0', title: '书签栏' }],
    ['10', { id: '10', parentId: '1', title: '前端工具' }],
    ['11', { id: '11', parentId: '10', title: 'Vue', url: 'https://vuejs.org/' }],
    ['12', { id: '12', parentId: '10', title: 'JS', url: 'javascript:void(0)' }],
    ['2', { id: '2', parentId: '0', title: '其他书签' }],
    // Pre-existing user folder with the EXACT SAME title as NestHub's mirror folder!
    ['20', { id: '20', parentId: '2', title: 'NestHub 导航 · 我的空间' }],
    ['201', { id: '201', parentId: '20', title: '用户自己建的同名目录书签', url: 'https://user-same-name.example/' }],
    ['21', { id: '21', parentId: '2', title: '个人保留', url: 'https://keep.example/' }]
  ]);
  const buildTree = id => {
    const node = nodes.get(id);
    if (!node) return null;
    if (node.url) return { ...node };
    const children = [...nodes.values()].filter(n => n.parentId === id).map(n => buildTree(n.id));
    return { ...node, children };
  };
  let failOnCreateTitle = null;
  const bookmarksMock = {
    getTree: async () => [buildTree('0')],
    get: async id => (nodes.has(String(id)) ? [{ ...nodes.get(String(id)) }] : Promise.reject(new Error('not found'))),
    getChildren: async id => [...nodes.values()].filter(n => n.parentId === String(id)).map(n => ({ ...n })),
    removeTree: async id => { removedTrees.push(String(id)); throw new Error('removeTree must NEVER be called'); },
    remove: async id => { removedIds.push(String(id)); nodes.delete(String(id)); },
    update: async (id, patch) => {
      const cur = nodes.get(String(id));
      if (!cur) throw new Error('not found');
      const next = { ...cur, ...patch };
      nodes.set(String(id), next);
      return { ...next };
    },
    create: async node => {
      if (failOnCreateTitle && node.title === failOnCreateTitle) throw new Error('simulated bookmark write error');
      const created = { id: String(++nextBmId), ...node };
      nodes.set(created.id, created);
      return { ...created };
    }
  };
  let portalCategories = [
    { id: 'c1', name: '常用', links: [{ id: 'l1', title: 'GitHub', url: 'https://github.com/' }, { id: 'l2', title: 'MDN', url: 'https://developer.mozilla.org/' }], children: [] },
    { id: 'c2', name: '待删分类', links: [{ id: 'l3', title: 'OldLink', url: 'https://old.example/' }], children: [] }
  ];
  const app = await setup(false, false, {}, true, {
    permissionsContains: () => false,
    bookmarks: bookmarksMock,
    respond: (url, init) => {
      if (url.includes('/api/portal')) {
        return { status: 200, body: { ...portalBody(), categories: portalCategories } };
      }
      if (url.includes('/api/admin/links/batch-create')) {
        batchBody = JSON.parse(init.body);
        return { status: 200, body: { categoryId: 'c-imp', categoryName: '前端工具', created: 1, skipped: 0 } };
      }
      return { status: 200, body: {} };
    }
  });
  await app.element('loadChromeBookmarks').handlers.click();
  assert.equal(app.element('chromeFolderRow').hidden, false);
  app.element('chromeFolderSelect').value = '10';
  await app.element('importChromeFolder').handlers.click();
  assert.equal(batchBody.newCategoryName, '前端工具');
  assert.deepEqual(batchBody.links.map(l => l.url), ['https://vuejs.org/'], 'non-http bookmarks must be filtered out');

  // 1st export: must NOT delete pre-existing same-name folder '20' or its child '201'.
  await app.element('exportToChromeBookmarks').handlers.click();
  assert.deepEqual(removedTrees, [], 'removeTree must NEVER be called');
  assert.ok(nodes.has('20') && nodes.has('201'), 'pre-existing same-name user folder and its bookmarks must remain untouched');
  const mirrorMap = app.storage.chromeBookmarkMirrors['https://nest.example|tenant-id'];
  assert.ok(mirrorMap?.rootId && mirrorMap.rootId !== '20', 'mirror creates its own tracked root ID');
  const c1FolderId = mirrorMap.folders.c1;
  const c2FolderId = mirrorMap.folders.c2;
  assert.ok(c1FolderId && c2FolderId);

  // User manually adds personal bookmarks inside both managed folders!
  nodes.set('901', { id: '901', parentId: c1FolderId, title: '用户手加书签A', url: 'https://user-a.example/' });
  nodes.set('902', { id: '902', parentId: c2FolderId, title: '用户手加书签B', url: 'https://user-b.example/' });

  // 2nd export: c1 removes l2 (MDN) and updates l1 title; c2 is removed from NestHub.
  portalCategories = [
    { id: 'c1', name: '常用精选', links: [{ id: 'l1', title: 'GitHub HQ', url: 'https://github.com/' }], children: [] }
  ];
  await app.element('exportToChromeBookmarks').handlers.click();
  assert.deepEqual(removedTrees, []);
  assert.ok(nodes.has('901'), 'user-added bookmark inside kept managed folder must survive re-export');
  assert.ok(nodes.has('902') && nodes.has(c2FolderId), 'managed folder containing user-added bookmark must NOT be deleted');
  assert.equal(nodes.get(c1FolderId).title, '常用精选', 'managed folder updated in-place');
  assert.equal(nodes.get(mirrorMap.links['c1:l1']).title, 'GitHub HQ', 'managed bookmark updated in-place');
  assert.ok(!nodes.has(mirrorMap.links['c1:l2']), 'removed NestHub bookmark l2 is pruned');
  assert.ok(!nodes.has(mirrorMap.links['c2:l3']), 'removed NestHub bookmark l3 is pruned');

  // 3rd export with partial write failure: existing bookmarks must remain intact!
  portalCategories = [
    { id: 'c1', name: '常用精选', links: [{ id: 'l1', title: 'GitHub HQ', url: 'https://github.com/' }, { id: 'l4', title: 'BoomLink', url: 'https://boom.example/' }], children: [] }
  ];
  failOnCreateTitle = 'BoomLink';
  await app.element('exportToChromeBookmarks').handlers.click();
  assert.match(app.element('status').textContent, /simulated bookmark write error/);
  assert.ok(nodes.has(mirrorMap.links['c1:l1']), 'existing managed bookmark must NOT be lost on partial failure');
  assert.ok(nodes.has('901') && nodes.has('201'), 'user bookmarks must remain intact on partial failure');
});

test('v2.0.0 batch-collect chunks >100 tabs and cancels cleanly if disconnected mid-batch', async () => {
  const manyTabs = Array.from({ length: 125 }, (_, i) => ({
    id: i + 1, title: `Tab ${i + 1}`, url: `https://tab-${i + 1}.example/`
  }));
  const batchCalls = [];
  const app = await setup(false, false, {}, true, {
    permissionsContains: () => true,
    tabsQuery: query => query.active ? [manyTabs[0]] : manyTabs,
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (url.includes('/api/admin/links/batch-create')) {
        const body = JSON.parse(init.body);
        batchCalls.push(body);
        return { status: 200, body: { categoryId: 'cat-chunked', categoryName: '大量标签', created: body.links.length, skipped: 0 } };
      }
      return { status: 200, body: {} };
    }
  });
  app.element('batchCategoryName').value = '大量标签';
  await app.element('collectAllTabs').handlers.click();
  assert.equal(batchCalls.length, 2, '125 tabs must chunk into 2 batch-create requests (100 + 25)');
  assert.equal(batchCalls[0].links.length, 100);
  assert.equal(batchCalls[0].newCategoryName, '大量标签');
  assert.equal(batchCalls[1].links.length, 25);
  assert.equal(batchCalls[1].categoryId, 'cat-chunked', 'second chunk must reuse categoryId returned by first chunk');
  assert.match(app.element('status').textContent, /已收拢 125 个标签页/);

  // Disconnect mid-batch after chunk 1 -> chunk 2 must NOT be sent!
  let releaseChunk1;
  const chunk1Started = new Promise(resolve => { releaseChunk1 = resolve; });
  const abortBatchCalls = [];
  let resolveFetch1;
  const app2 = await setup(false, false, {}, true, {
    permissionsContains: () => true,
    tabsQuery: query => query.active ? [manyTabs[0]] : manyTabs,
    respond: (url, init) => {
      if (url.includes('/api/portal')) return { status: 200, body: portalBody() };
      if (url.includes('/api/admin/links/batch-create')) {
        abortBatchCalls.push(JSON.parse(init.body));
        releaseChunk1();
        return new Promise(resolve => { resolveFetch1 = () => resolve({ status: 200, body: { categoryId: 'cat-x', created: 100, skipped: 0 } }); });
      }
      return { status: 200, body: {} };
    }
  });
  app2.element('batchCategoryName').value = '中断测试';
  const batchPromise = app2.element('collectAllTabs').handlers.click();
  await chunk1Started;
  // User disconnects while chunk 1 is in-flight!
  await app2.element('disconnect').handlers.click();
  resolveFetch1();
  await batchPromise;
  assert.equal(abortBatchCalls.length, 1, 'chunk 2 must NOT be dispatched after disconnect');
});

test('v2.0.0 mirror export retains failed prune IDs for retry and halts pruning immediately on disconnect', async () => {
  const nodes = new Map([
    ['0', { id: '0', parentId: null, title: '' }],
    ['2', { id: '2', parentId: '0', title: '其他书签' }],
    ['100', { id: '100', parentId: '2', title: 'NestHub 导航 · 我的空间' }],
    ['101', { id: '101', parentId: '100', title: '常用' }],
    ['102', { id: '102', parentId: '101', title: 'Keep', url: 'https://keep.example/' }],
    ['103', { id: '103', parentId: '101', title: 'Stale1', url: 'https://stale1.example/' }],
    ['104', { id: '104', parentId: '101', title: 'Stale2', url: 'https://stale2.example/' }]
  ]);
  let failRemoveId = '103';
  const removedCalls = [];
  const buildTree = id => {
    const n = nodes.get(id);
    if (!n) return null;
    return n.url ? { ...n } : { ...n, children: [...nodes.values()].filter(c => c.parentId === id).map(c => buildTree(c.id)) };
  };
  const bookmarksMock = {
    getTree: async () => [buildTree('0')],
    get: async id => (nodes.has(String(id)) ? [{ ...nodes.get(String(id)) }] : Promise.reject(new Error('not found'))),
    getChildren: async id => [...nodes.values()].filter(c => c.parentId === String(id)).map(c => ({ ...c })),
    update: async (id, patch) => { const next = { ...nodes.get(String(id)), ...patch }; nodes.set(String(id), next); return next; },
    create: async node => { const created = { id: String(200 + nodes.size), ...node }; nodes.set(created.id, created); return created; },
    remove: async id => {
      removedCalls.push(String(id));
      if (String(id) === failRemoveId) throw new Error('temporary remove error');
      nodes.delete(String(id));
    }
  };
  const app = await setup(false, false, {
    chromeBookmarkMirrors: {
      'https://nest.example|tenant-id': {
        rootId: '100',
        folders: { c1: '101' },
        links: { 'c1:l1': '102', 'c1:l-stale1': '103', 'c1:l-stale2': '104' }
      }
    }
  }, true, {
    permissionsContains: () => true,
    bookmarks: bookmarksMock,
    respond: url => url.includes('/api/portal')
      ? { status: 200, body: { ...portalBody(), categories: [{ id: 'c1', name: '常用', links: [{ id: 'l1', title: 'Keep', url: 'https://keep.example/' }], children: [] }] } }
      : { status: 200, body: {} }
  });

  // 1. Prune fails on '103': must retain 'c1:l-stale1' -> '103' in mirror record & warn user!
  await app.element('exportToChromeBookmarks').handlers.click();
  const afterFail = app.storage.chromeBookmarkMirrors['https://nest.example|tenant-id'];
  assert.equal(afterFail.links['c1:l-stale1'], '103', 'failed prune node ID must be retained for retry');
  assert.equal(afterFail.links['c1:l-stale2'], undefined, 'successfully pruned node ID is cleared');
  assert.match(app.element('status').textContent, /1 个旧条目清理失败/);

  // 2. Next export succeeds and cleans up the previously failed node '103'!
  failRemoveId = null;
  await app.element('exportToChromeBookmarks').handlers.click();
  const afterRetry = app.storage.chromeBookmarkMirrors['https://nest.example|tenant-id'];
  assert.equal(afterRetry.links['c1:l-stale1'], undefined, 'retried prune succeeds and clears tracked ID');
  assert.ok(!nodes.has('103'));

  // 3. Disconnect mid-prune stops pruning remaining nodes immediately!
  nodes.set('105', { id: '105', parentId: '101', title: 'StaleA', url: 'https://a.example/' });
  nodes.set('106', { id: '106', parentId: '101', title: 'StaleB', url: 'https://b.example/' });
  app.storage.chromeBookmarkMirrors['https://nest.example|tenant-id'].links['c1:l-a'] = '105';
  app.storage.chromeBookmarkMirrors['https://nest.example|tenant-id'].links['c1:l-b'] = '106';
  let releasePrunePause;
  let resolveFirstRemove;
  const firstRemoveStarted = new Promise(resolve => { releasePrunePause = resolve; });
  const pruneCallsAfterCancel = [];
  bookmarksMock.remove = async id => {
    pruneCallsAfterCancel.push(String(id));
    if (String(id) === '105') {
      releasePrunePause();
      await new Promise(resolve => { resolveFirstRemove = resolve; });
      nodes.delete('105');
    } else {
      nodes.delete(String(id));
    }
  };
  const exportPromise = app.element('exportToChromeBookmarks').handlers.click();
  await firstRemoveStarted;
  await app.element('disconnect').handlers.click();
  resolveFirstRemove();
  await exportPromise;
  assert.deepEqual(pruneCallsAfterCancel, ['105'], 'disconnect during prune must halt before removing 106');
  assert.ok(nodes.has('106'), 'unpruned node 106 must not be removed after disconnect');

  // 4. Disconnect during write error recovery must NOT write stale chromeBookmarkMirrors!
  let releaseCreateFail;
  const createStarted = new Promise(resolve => { releaseCreateFail = resolve; });
  let rejectCreate;
  let createCalls = 0;
  const app3 = await setup(false, false, {}, true, {
    permissionsContains: () => true,
    bookmarks: {
      getTree: async () => [{ id: '0', title: '', children: [{ id: '2', title: '其他书签', children: [] }] }],
      get: async () => Promise.reject(new Error('not found')),
      getChildren: async () => [],
      create: async node => {
        createCalls += 1;
        if (createCalls === 1) return { id: '300', ...node };
        releaseCreateFail();
        return new Promise((_, reject) => { rejectCreate = () => reject(new Error('boom after disconnect')); });
      }
    },
    respond: url => url.includes('/api/portal')
      ? { status: 200, body: { ...portalBody(), categories: [{ id: 'c1', name: '常用', links: [{ id: 'l1', title: 'A', url: 'https://a.example/' }], children: [] }] } }
      : { status: 200, body: {} }
  });
  const failExportPromise = app3.element('exportToChromeBookmarks').handlers.click();
  await createStarted;
  await app3.element('disconnect').handlers.click();
  rejectCreate();
  await failExportPromise;
  assert.equal(app3.storage.chromeBookmarkMirrors, undefined, 'disconnect during create failure must NOT persist stale mirror record');
});
