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
        query: async query => query.url ? [{ id: 9, url: 'https://nest.example/' }] : [{ id: 3, title: 'Example', url: 'https://example.com/', favIconUrl: 'https://example.com/branding/icon.png' }],
        get: async id => { assert.equal(id, 7); return { title: 'Source page', url: 'https://source.example/' }; }
      },
      permissions: { request: async value => { permissionRequests.push(value); return permissionsGranted; } },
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
