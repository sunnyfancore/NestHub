const scriptId = 'nesthub-floating';
const matches = ['http://*/*', 'https://*/*'];
let floatingSync = Promise.resolve();
function syncFloating(overrideEnabled) {
  const task = floatingSync.catch(() => {}).then(() => syncFloatingNow(overrideEnabled));
  floatingSync = task;
  return task;
}
async function syncFloatingNow(overrideEnabled) {
  await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
  const floatingEnabled = typeof overrideEnabled === 'boolean'
    ? overrideEnabled
    : (await chrome.storage.local.get('floatingEnabled')).floatingEnabled;
  const allowed = await chrome.permissions.contains({ origins: matches });
  const scripts = await chrome.scripting.getRegisteredContentScripts({ ids: [scriptId] });
  if (floatingEnabled && allowed) {
    const registration = {
      id: scriptId, matches, js: ['floating.js'], runAt: 'document_start', allFrames: false,
      persistAcrossSessions: true
    };
    if (!scripts.length) await chrome.scripting.registerContentScripts([registration]);
    else await chrome.scripting.updateContentScripts([registration]);
  } else if (scripts.length) {
    await chrome.scripting.unregisterContentScripts({ ids: [scriptId] });
  }
  return floatingEnabled === true && allowed;
}
const siteScriptId = 'nesthub-site-sync';
const tokenKey = 'nesthub.token';
const expiresKey = 'nesthub.expiresAt';
const renewWindow = 7 * 86400000;
const requestTimeout = 15000;
const floatingTokenTtl = 60000;
const floatingTokens = new Map(); // one-time nonce -> { tabId, expires } for embedded collection panels
let siteScriptSync = Promise.resolve();
let sessionQueue = Promise.resolve();
let recoverFlight = null;
let renewFlight = null; // { token, promise }
/** Returns the http(s) origin of an address without credentials, or null. */
function siteOrigin(address) {
  let url;
  try { url = new URL(address); } catch { return null; }
  return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url.origin : null;
}
/** Like siteOrigin, but plain HTTP is only accepted for loopback hosts so tokens never travel in clear text. */
function secureOrigin(address) {
  const origin = siteOrigin(address);
  if (!origin) return null;
  const { protocol, hostname } = new URL(origin);
  return protocol === 'https:' || ['localhost', '127.0.0.1', '[::1]'].includes(hostname) ? origin : null;
}
const validToken = value => typeof value === 'string' && value.length > 0 && value.length <= 8192 && !/\s/.test(value);
const expiryOf = connection => Date.parse(connection?.expiresAtUtc ?? '');
const isExpired = value => { const expires = Date.parse(value ?? ''); return Number.isFinite(expires) && expires <= now(); };
function validCategories(options) {
  return Array.isArray(options) && options.every(item => item && typeof item.id === 'string' && typeof item.name === 'string' && Number.isInteger(item.level) && item.level >= 0 && item.level <= 20);
}
/**
 * Upgrades a stored connection to the structured model. Legacy `{ site, token }` records become manual sessions;
 * `nh_` tokens are API keys, which website login/logout never replaces or clears.
 */
function normalizeConnection(value) {
  if (!value || typeof value.site !== 'string' || !validToken(value.token)) return null;
  const authMode = ['session', 'apiKey'].includes(value.authMode) ? value.authMode : value.token.startsWith('nh_') ? 'apiKey' : 'session';
  return {
    site: value.site, token: value.token, authMode,
    source: authMode === 'session' && value.source === 'website' ? 'website' : 'manual',
    expiresAtUtc: typeof value.expiresAtUtc === 'string' ? value.expiresAtUtc : null,
    tenantId: typeof value.tenantId === 'string' ? value.tenantId : null,
    sessionVersion: Number.isInteger(value.sessionVersion) && value.sessionVersion > 0 ? value.sessionVersion : 1
  };
}
/** Category cache keyed by session identity; it never contains the token. */
function categoryCacheFor(connection, portal) {
  return {
    site: connection.site, tenantId: connection.tenantId, sessionVersion: connection.sessionVersion,
    tenant: portal.tenant, editor: { categoryOptions: portal.editor.categoryOptions }
  };
}
function broadcastSession() {
  try { chrome.runtime.sendMessage?.({ type: 'session-updated' })?.catch?.(() => {}); } catch { /* No open extension page. */ }
}
function withSessionLock(task) {
  const run = sessionQueue.catch(() => {}).then(task);
  sessionQueue = run;
  return run;
}
const hasSitePermission = origin => chrome.permissions.contains({ origins: [`${origin}/*`] }).catch(() => false);
const networkError = error => error?.name === 'TimeoutError' ? '连接超时，请检查站点是否可访问，然后重试。' : '暂时无法连接站点，已保留当前连接，请稍后重试。';
/** Calls the NestHub API with the given bearer token; cookies are never sent and redirects are refused. */
async function siteRequest(site, path, token, method = 'GET') {
  const response = await fetch(`${site}/api/${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
    signal: AbortSignal.timeout(requestTimeout),
    credentials: 'omit',
    redirect: 'error'
  });
  return { status: response.status, ok: response.ok, data: await response.json().catch(() => null) };
}
/**
 * Validates a token against the editable portal. `/portal?publicView=false` answers anonymous callers with
 * 200 { isAuthenticated: false }, so that downgrade is treated as a rejection just like 401/403.
 * Returns { state: 'ok', portal } | { state: 'rejected' | 'forbidden' } | { state: 'unavailable', error }.
 */
async function validateSession(site, token) {
  let result;
  try { result = await siteRequest(site, 'portal?publicView=false', token); }
  catch (error) { return { state: 'unavailable', network: true, error: networkError(error) }; }
  if (result.status === 401 || result.status === 403) return { state: 'rejected' };
  if (!result.ok) return { state: 'unavailable', error: result.data?.message || `站点暂时不可用（${result.status}），已保留当前连接。` };
  const portal = result.data;
  if (!portal?.isAuthenticated) return { state: 'rejected' };
  if (!portal.canEdit || !portal.tenant?.id || !validCategories(portal.editor?.categoryOptions)) return { state: 'forbidden' };
  return { state: 'ok', portal };
}
/** POST /api/auth/renew with a single in-flight request per token. */
function renewToken(connection) {
  if (renewFlight?.token === connection.token) return renewFlight.promise;
  const promise = (async () => {
    let result;
    try { result = await siteRequest(connection.site, 'auth/renew', connection.token, 'POST'); }
    catch (error) { return { state: 'unavailable', error: networkError(error) }; }
    if (result.status === 401 || result.status === 403) return { state: 'rejected' };
    if (!result.ok || !validToken(result.data?.token)) return { state: 'unavailable', error: `站点暂时不可用（${result.status}），已保留当前连接。` };
    return {
      state: 'ok', token: result.data.token,
      expiresAtUtc: typeof result.data.expiresAtUtc === 'string' ? result.data.expiresAtUtc : null,
      tenantId: typeof result.data.tenant?.id === 'string' ? result.data.tenant.id : null
    };
  })().finally(() => { if (renewFlight?.promise === promise) renewFlight = null; });
  renewFlight = { token: connection.token, promise };
  return promise;
}
/**
 * Reads the website login state of one tab in the extension's isolated world, only when the page origin matches.
 * Returns { token, expiresAtUtc } (token may be null when signed out), or undefined when the tab cannot be read.
 */
async function readTabSession(tabId, origin) {
  try {
    const [frame] = await chrome.scripting.executeScript({
      target: { tabId },
      func: (expected, keys) => location.origin === expected
        ? { token: localStorage.getItem(keys[0]), expiresAt: localStorage.getItem(keys[1]) } : null,
      args: [origin, [tokenKey, expiresKey]]
    });
    const value = frame?.result;
    if (!value || typeof value !== 'object') return undefined;
    return { token: validToken(value.token) ? value.token : null, expiresAtUtc: typeof value.expiresAt === 'string' ? value.expiresAt : null };
  } catch { return undefined; }
}
/** Finds an unexpired website session in any open tab of `origin` (requires the site's host permission). */
async function findSiteSession(origin) {
  if (!origin || !await hasSitePermission(origin)) return null;
  const tabs = await chrome.tabs.query({ url: `${origin}/*` }).catch(() => []);
  const candidates = tabs.filter(tab => tab.id != null && siteOrigin(tab.url) === origin)
    .sort((a, b) => Number(Boolean(b.active)) - Number(Boolean(a.active)));
  for (const tab of candidates) {
    const session = await readTabSession(tab.id, origin);
    if (session?.token && !isExpired(session.expiresAtUtc)) return session;
  }
  return null;
}
/**
 * Persists a validated session. A different site or tenant than `previous` bumps sessionVersion and clears
 * categoryCache/lastCategory, so categories of another account or space are never reused. Returns { connection, changed }.
 */
async function storeSession(previous, next, portal) {
  const tenantId = next.tenantId ?? previous?.tenantId ?? null;
  const changed = Boolean(previous) && (previous.site !== next.site || Boolean(previous.tenantId && tenantId && previous.tenantId !== tenantId));
  const connection = { ...next, tenantId, sessionVersion: previous ? previous.sessionVersion + (changed ? 1 : 0) : 1 };
  const data = { connection };
  if (!previous || previous.site !== next.site) Object.assign(data, { site: next.site, startupUrl: `${next.site}/` });
  if (portal && !changed) data.categoryCache = categoryCacheFor(connection, portal);
  await chrome.storage.local.set(data);
  if (changed) await chrome.storage.local.remove(['categoryCache', 'lastCategory']);
  return { connection, changed };
}
async function clearSession() {
  // The bound site stays so the next website login can reconnect automatically.
  await chrome.storage.local.remove(['connection', 'categoryCache', 'lastCategory']);
}
const websiteSession = (site, session, portal) => ({
  site, token: session.token, authMode: 'session', source: 'website',
  expiresAtUtc: session.expiresAtUtc, tenantId: portal.tenant.id
});
async function connectFromSession(site, session) {
  const checked = await validateSession(site, session.token);
  if (checked.state !== 'ok') return { ok: false, status: checked.state, network: checked.network === true, error: checked.error, site };
  const stored = await storeSession(null, websiteSession(site, session, checked.portal), checked.portal);
  await chrome.storage.local.remove(['autoConnectPaused']);
  syncSiteScript().catch(console.error);
  broadcastSession();
  return { ok: true, status: 'connected', connection: stored.connection, portal: checked.portal };
}
/**
 * Flow A (popup open). Connected: proactively renews a session that expires within 7 days.
 * Not connected (and not paused by the user): imports the login state of an open tab of the configured site, or —
 * when no site is configured yet — probes the active tab granted by activeTab and binds it if it is an editable NestHub.
 */
async function syncSessionNow(message) {
  const settings = await chrome.storage.local.get(['connection', 'site', 'autoConnectPaused']);
  const current = normalizeConnection(settings.connection);
  if (current) {
    const expires = expiryOf(current);
    if (current.authMode === 'session' && Number.isFinite(expires) && expires > now() && expires - now() < renewWindow) {
      const renewed = await renewToken(current);
      if (renewed.state === 'ok') {
        const stored = await storeSession(current, { ...current, token: renewed.token, expiresAtUtc: renewed.expiresAtUtc, tenantId: renewed.tenantId });
        broadcastSession();
        return { ok: true, status: 'renewed', connection: stored.connection, changed: stored.changed };
      }
    }
    return { ok: true, status: 'connected', connection: current };
  }
  if (settings.autoConnectPaused === true) return { ok: false, status: 'paused' };
  const site = siteOrigin(settings.site);
  if (site) {
    if (!await hasSitePermission(site)) return { ok: false, status: 'needs-permission', site };
    const session = await findSiteSession(site);
    return session ? connectFromSession(site, session) : { ok: false, status: 'signed-out', site };
  }
  if (!Number.isInteger(message.tabId)) return { ok: false, status: 'no-site' };
  const tab = await chrome.tabs.get(message.tabId).catch(() => null);
  const origin = secureOrigin(tab?.url);
  if (!origin) return { ok: false, status: 'not-nesthub' };
  const session = await readTabSession(tab.id, origin);
  if (!session?.token || isExpired(session.expiresAtUtc)) return { ok: false, status: 'not-nesthub' };
  const result = await connectFromSession(origin, session);
  // Unrelated pages fail silently. A request blocked before any reply (typically no host permission yet) only
  // suggests the address; the site is bound once the user grants access with 「使用网站登录状态连接」.
  if (!result.ok) return result.network ? { ok: false, status: 'detected', site: origin } : { ok: false, status: 'not-nesthub' };
  return result;
}
/**
 * Flow B. Recovers the saved connection after a 401 or an anonymous portal downgrade: a fresher token from an open
 * tab of the bound site first, then /api/auth/renew. Explicit rejection clears the token (the site is kept);
 * network errors and 5xx keep the connection. `usedToken` lets late callers reuse an already completed recovery.
 */
async function recoverSessionNow(usedToken) {
  const { connection } = await chrome.storage.local.get('connection');
  const current = normalizeConnection(connection);
  if (!current) return { ok: false, status: 'rejected' };
  if (usedToken && current.token !== usedToken) return { ok: true, status: 'recovered', connection: current, changed: false };
  // API keys are never swapped for website sessions; the user decides whether to replace a revoked key.
  if (current.authMode === 'apiKey') return { ok: false, status: 'invalid-key', error: 'API 密钥无效或已被撤销，请断开连接后重新填写。' };
  const fresh = await findSiteSession(siteOrigin(current.site));
  if (fresh && fresh.token !== current.token) {
    const checked = await validateSession(current.site, fresh.token);
    if (checked.state === 'unavailable') return { ok: false, status: 'unavailable', error: checked.error };
    if (checked.state === 'ok') {
      const stored = await storeSession(current, websiteSession(current.site, fresh, checked.portal), checked.portal);
      broadcastSession();
      return { ok: true, status: 'recovered', ...stored };
    }
  }
  if (!isExpired(current.expiresAtUtc)) {
    const renewed = await renewToken(current);
    if (renewed.state === 'unavailable') return { ok: false, status: 'unavailable', error: renewed.error };
    if (renewed.state === 'ok') {
      const stored = await storeSession(current, { ...current, token: renewed.token, expiresAtUtc: renewed.expiresAtUtc, tenantId: renewed.tenantId });
      broadcastSession();
      return { ok: true, status: 'recovered', ...stored };
    }
  }
  await clearSession();
  broadcastSession();
  return { ok: false, status: 'rejected' };
}
function recoverSession(usedToken) {
  if (recoverFlight) return recoverFlight;
  const flight = withSessionLock(() => recoverSessionNow(usedToken)).finally(() => { if (recoverFlight === flight) recoverFlight = null; });
  recoverFlight = flight;
  return flight;
}
/**
 * Flow C. Handles the token-free hint from site-sync.js. Only the top frame of a tab on the bound site is trusted,
 * and the token is always re-read here in the isolated world instead of being taken from the message.
 */
async function handleSiteAuthChanged(message, sender) {
  if (sender.frameId !== 0 || sender.tab?.id == null || typeof message.authenticated !== 'boolean') return { ok: false };
  const settings = await chrome.storage.local.get(['connection', 'site', 'autoConnectPaused']);
  const current = normalizeConnection(settings.connection);
  const site = siteOrigin(current?.site || settings.site);
  if (!site || siteOrigin(sender.tab.url) !== site || (sender.origin && sender.origin !== site)) return { ok: false };
  if (current?.authMode === 'apiKey' || !await hasSitePermission(site)) return { ok: false };
  const session = await readTabSession(sender.tab.id, site);
  if (session === undefined) return { ok: false };
  if (!session.token) {
    if (message.authenticated || current?.source !== 'website') return { ok: true, status: 'ignored' };
    await clearSession();
    broadcastSession();
    return { ok: true, status: 'signed-out' };
  }
  if (settings.autoConnectPaused === true || isExpired(session.expiresAtUtc)) return { ok: true, status: 'ignored' };
  if (current?.token === session.token) {
    if (session.expiresAtUtc && session.expiresAtUtc !== current.expiresAtUtc) await chrome.storage.local.set({ connection: { ...current, expiresAtUtc: session.expiresAtUtc } });
    return { ok: true, status: 'unchanged' };
  }
  const checked = await validateSession(site, session.token);
  if (checked.state !== 'ok') return { ok: true, status: 'ignored' };
  await storeSession(current, websiteSession(site, session, checked.portal), checked.portal);
  broadcastSession();
  return { ok: true, status: 'updated' };
}
/** Registers site-sync.js only for the bound NestHub origin while its host permission is granted. */
function syncSiteScript() {
  const task = siteScriptSync.catch(() => {}).then(syncSiteScriptNow);
  siteScriptSync = task;
  return task;
}
async function syncSiteScriptNow() {
  const { connection, site } = await chrome.storage.local.get(['connection', 'site']);
  const origin = siteOrigin(connection?.site || site);
  const pattern = origin && `${origin}/*`;
  const allowed = Boolean(pattern) && await hasSitePermission(origin);
  const scripts = await chrome.scripting.getRegisteredContentScripts({ ids: [siteScriptId] });
  if (!allowed) {
    if (scripts.length) await chrome.scripting.unregisterContentScripts({ ids: [siteScriptId] });
    return false;
  }
  const registration = { id: siteScriptId, matches: [pattern], js: ['site-sync.js'], runAt: 'document_idle', allFrames: false, persistAcrossSessions: true };
  if (scripts.length && scripts[0].matches?.join() === pattern) return true;
  if (!scripts.length) await chrome.scripting.registerContentScripts([registration]);
  else await chrome.scripting.updateContentScripts([registration]);
  // Registered scripts only reach future loads; already open pages of the site are attached now.
  for (const tab of await chrome.tabs.query({ url: pattern }).catch(() => [])) {
    if (tab.id == null || siteOrigin(tab.url) !== origin) continue;
    try { await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ['site-sync.js'] }); } catch { /* Closed or navigating tab. */ }
  }
  return true;
}
/** Issues a one-time nonce binding an embedded collection panel to the tab that opened it. */
function issueFloatingToken(tabId) {
  const time = now();
  for (const [nonce, entry] of floatingTokens) if (entry.expires < time || entry.tabId === tabId) floatingTokens.delete(nonce);
  const nonce = crypto.randomUUID();
  floatingTokens.set(nonce, { tabId, expires: time + floatingTokenTtl });
  return nonce;
}
function claimFloatingToken(message, sender) {
  const entry = typeof message.nonce === 'string' ? floatingTokens.get(message.nonce) : null;
  if (entry) floatingTokens.delete(message.nonce);
  return { ok: Boolean(entry) && entry.expires >= now() && entry.tabId === message.sourceTab && sender.tab?.id === entry.tabId };
}
chrome.runtime.onInstalled.addListener(() => {
  syncFloating().catch(console.error);
  syncSiteScript().catch(console.error);
});
// New-tab navigation is handled directly by chrome_url_overrides (newtab.html + newtab.js), so background.js
// never listens to tabs.onCreated / tabs.onUpdated and can never hijack window.open(), OAuth or site redirects.
// Only optional browser-startup navigation (for session-restore users) runs here on runtime.onStartup.
const navSettingKeys = ['connection', 'site', 'startupUrl', 'openOnStartup', 'openOnNewTab', 'autoConnectPaused'];
const startupWaitTtl = 8000;
let startupPending = null; // { expires }: one-shot wait when onStartup fired before the first normal window opened
let startupFlight = null;
let navCache = null;
let navCacheFlight = null;
let navCacheVersion = 0;
const now = () => Date.now();
function navigationUrl(settings) {
  const address = settings.connection?.site || settings.site || settings.startupUrl;
  const origin = secureOrigin(address);
  return origin ? `${origin}/` : null;
}
function invalidateNavCache() {
  navCacheVersion += 1;
  navCache = null;
  navCacheFlight = null;
}
/**
 * Returns the normalized startup navigation config ({ openOnStartup, openOnNewTab, url, hasTabs }) from memory,
 * loading storage and the tabs permission in parallel on a miss. Secrets are never cached here.
 */
function loadNavConfig() {
  if (navCache) return Promise.resolve(navCache);
  if (navCacheFlight) return navCacheFlight;
  const version = navCacheVersion;
  const flight = Promise.all([
    chrome.storage.local.get(navSettingKeys),
    chrome.permissions.contains({ permissions: ['tabs'] })
  ]).then(([settings, hasTabs]) => {
    if (version !== navCacheVersion) return loadNavConfig();
    navCache = {
      openOnStartup: settings.openOnStartup === true,
      openOnNewTab: settings.openOnNewTab !== false,
      disconnected: settings.autoConnectPaused === true && !settings.connection,
      url: navigationUrl(settings),
      hasTabs: hasTabs === true
    };
    return navCache;
  }).finally(() => { if (navCacheFlight === flight) navCacheFlight = null; });
  navCacheFlight = flight;
  return flight;
}
chrome.storage.onChanged?.addListener((changes, area) => {
  if (area !== 'local') return;
  if (navSettingKeys.some(key => key in changes)) invalidateNavCache();
  const siteOf = value => siteOrigin(value?.site);
  if (('connection' in changes && siteOf(changes.connection.oldValue) !== siteOf(changes.connection.newValue))
    || ('site' in changes && siteOrigin(changes.site.oldValue) !== siteOrigin(changes.site.newValue))) syncSiteScript().catch(console.error);
});
chrome.permissions.onAdded?.addListener(invalidateNavCache);
chrome.permissions.onAdded?.addListener(() => { syncSiteScript().catch(console.error); });
// Chrome reports overridden new-tab pages as `chrome://newtab/` (or `edge://newtab/`) in the tabs API
// even while rendering chrome_url_overrides (`newtab.html`), so startup deduplication must recognize both.
const startupNewTabUrls = new Set([
  'chrome://newtab/',
  'chrome://newtab',
  'chrome://new-tab-page/',
  'chrome://new-tab-page',
  'chrome://new-tab-page-third-party/',
  'chrome://new-tab-page-third-party',
  'edge://newtab/',
  'edge://newtab',
  'edge://new-tab-page-third-party/',
  'edge://new-tab-page-third-party',
  'about:newtab'
]);
function isStartupNewTabUrl(url) {
  if (typeof url !== 'string' || !url) return false;
  const newTabUrl = chrome.runtime.getURL('newtab.html');
  if (url === newTabUrl || url.startsWith(`${newTabUrl}?`) || url.startsWith(`${newTabUrl}#`)) return true;
  return startupNewTabUrls.has(url.split(/[?#]/)[0].toLowerCase());
}
/** Strict check: the tab is exclusively a new-tab page (not navigating away to a real site). */
function isPureStartupNewTab(tab) {
  if (!tab || tab.id == null || tab.incognito) return false;
  const url = tab.url || '';
  const pending = tab.pendingUrl || '';
  if (pending) return isStartupNewTabUrl(pending) && (!url || url === 'about:blank' || isStartupNewTabUrl(url));
  return isStartupNewTabUrl(url);
}
function openStartupPage(retried = false) {
  if (!startupFlight) startupFlight = runStartupPage(retried).finally(() => { startupFlight = null; });
  return startupFlight;
}
async function runStartupPage(retried = false) {
  const [config, windows] = await Promise.all([
    loadNavConfig(),
    chrome.windows.getAll({ windowTypes: ['normal'], populate: true })
  ]);
  if (!config.openOnStartup || config.disconnected || !config.url || !config.hasTabs) {
    startupPending = null;
    return;
  }
  const targetOrigin = siteOrigin(config.url);
  const candidates = windows.filter(window => window.type === 'normal' && !window.incognito);
  const tabsOf = window => window.tabs || [];
  const hasNavOrNewTab = tab => {
    const urls = [tab.url, tab.pendingUrl].filter(Boolean);
    return urls.some(url => url === config.url || (targetOrigin && siteOrigin(url) === targetOrigin))
      || (config.openOnNewTab && isPureStartupNewTab(tab));
  };
  if (candidates.some(window => tabsOf(window).some(hasNavOrNewTab))) {
    startupPending = null;
    return;
  }
  const target = candidates.find(window => window.focused) || candidates[0];
  if (!target) {
    startupPending = { expires: now() + startupWaitTtl };
    return;
  }
  const targetTabs = tabsOf(target);
  if (!targetTabs.length && !retried && typeof setTimeout === 'function') {
    // Window exists at onStartup before Chrome finishes populating its tabs; re-check once after a short beat.
    await new Promise(resolve => setTimeout(resolve, 150));
    return runStartupPage(true);
  }
  startupPending = null;
  const blank = targetTabs.find(isPureStartupNewTab);
  if (blank?.id != null) {
    const current = chrome.tabs.get ? await chrome.tabs.get(blank.id).catch(() => null) : blank;
    if (isPureStartupNewTab(current) && current.windowId === target.id) {
      await chrome.tabs.update(blank.id, { url: config.url });
      return;
    }
  }
  // Session-restored pages stay untouched and keep keyboard focus.
  await chrome.tabs.create({ url: config.url, windowId: target.id, ...(targetTabs.length ? { active: false } : {}) });
}
chrome.windows.onCreated?.addListener(window => {
  // Never opens pages on ordinary new windows: only completes a pending runtime.onStartup wait once.
  if (window?.type !== 'normal' || window.incognito || !startupPending) return;
  if (now() > startupPending.expires) { startupPending = null; return; }
  startupPending = null;
  openStartupPage().catch(console.error);
});
chrome.runtime.onStartup.addListener(() => {
  syncFloating().catch(console.error);
  syncSiteScript().catch(console.error);
  openStartupPage().catch(console.error);
});
chrome.permissions.onRemoved.addListener(() => {
  invalidateNavCache();
  syncFloating().catch(console.error);
  syncSiteScript().catch(console.error);
});
chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  const fromPopup = sender.url?.split('?')[0] === chrome.runtime.getURL('popup.html');
  const fromWebpage = Boolean(sender.tab) && !fromPopup;
  const accepted = fromWebpage
    ? ['floating-state', 'floating-position', 'floating-open', 'site-auth-changed'].includes(message?.type)
    : fromPopup && ['floating-toggle', 'theme-sync', 'settings-save', 'floating-close', 'bookmark-saved',
      'floating-claim', 'session-sync', 'session-recover'].includes(message?.type);
  if (!accepted) return false;
  (async () => {
    if (message.type === 'session-sync') return withSessionLock(() => syncSessionNow(message));
    if (message.type === 'session-recover') return recoverSession(typeof message.token === 'string' ? message.token : null);
    if (message.type === 'floating-claim') return claimFloatingToken(message, sender);
    if (message.type === 'site-auth-changed') {
      // Webpages only learn whether the hint was accepted; connection details never leave trusted contexts.
      const result = await withSessionLock(() => handleSiteAuthChanged(message, sender));
      return { ok: result.ok === true };
    }
    if (message.type === 'bookmark-saved') {
      const { connection } = await chrome.storage.local.get('connection');
      const site = new URL(connection?.site);
      if (!['http:', 'https:'].includes(site.protocol)) throw new Error('无效站点');
      const basePath = site.pathname.replace(/\/$/, '');
      for (const tab of await chrome.tabs.query({ url: `${site.origin}/*` })) {
        if (!tab.id || !tab.url) continue;
        const url = new URL(tab.url);
        if (url.origin !== site.origin || (basePath && url.pathname !== basePath && !url.pathname.startsWith(`${basePath}/`))) continue;
        try {
          await chrome.scripting.executeScript({
            target: { tabId: tab.id }, world: 'MAIN',
            func: () => {
              localStorage.removeItem('nesthub-portal-cache');
              // Older already-open pages do not know this event yet.
              const handled = !window.dispatchEvent(new Event('nesthub-bookmark-saved', { cancelable: true }));
              if (!handled) location.reload();
            }
          });
        } catch { /* A closed or navigating tab will refresh on its next visit. */ }
      }
      return { ok: true };
    }
    if (message.type === 'floating-close') {
      if (sender.tab?.id) await chrome.tabs.sendMessage(sender.tab.id, { type: 'floating-close' }, { frameId: 0 });
      return { ok: true };
    }
    if (message.type === 'floating-state') {
      const { floatingEnabled, floatingPosition, theme } = await chrome.storage.local.get(['floatingEnabled', 'floatingPosition', 'theme']);
      return { enabled: floatingEnabled === true, position: floatingPosition, theme };
    }
    if (message.type === 'theme-sync') {
      const { theme, connection } = await chrome.storage.local.get(['theme', 'connection']);
      for (const tab of await chrome.tabs.query({})) {
        try { await chrome.tabs.sendMessage(tab.id, { type: 'floating-theme', theme }); } catch {}
        if (connection?.site && tab.url?.startsWith(`${connection.site}/`)) {
          try {
            await chrome.scripting.executeScript({
              target: { tabId: tab.id },
              func: (themeName, tenantId) => {
                localStorage.removeItem('nesthub-portal-cache');
                window.dispatchEvent(new CustomEvent('nesthub-theme-updated', { detail: { themeName, tenantId } }));
              }, args: [theme, message.tenantId], world: 'MAIN'
            });
          } catch { /* Closed or navigating tabs load the persisted theme on their next visit. */ }
        }
      }
      return { ok: true };
    }
    if (message.type === 'floating-position') {
      const { side, ratio } = message;
      if (!['left', 'right'].includes(side) || !Number.isFinite(ratio) || ratio < 0 || ratio > 1) throw new Error('无效位置');
      await chrome.storage.local.set({ floatingPosition: { side, ratio } });
      return { ok: true };
    }
    if (message.type === 'floating-open') {
      const { floatingEnabled } = await chrome.storage.local.get('floatingEnabled');
      if (!floatingEnabled || sender.frameId !== 0) throw new Error('浮窗未开启');
      const nonce = issueFloatingToken(sender.tab.id);
      return { ok: true, url: `${chrome.runtime.getURL('popup.html')}?embedded=1&sourceTab=${sender.tab.id}&floatingNonce=${encodeURIComponent(nonce)}` };
    }
    let nextSettings;
    if (message.type === 'settings-save') {
      const value = message.settings;
      if (!value || ['openOnStartup', 'openOnNewTab', 'floatingEnabled'].some(key => typeof value[key] !== 'boolean') || typeof value.startupUrl !== 'string') throw new Error('无效设置');
      const normalizedUrl = value.startupUrl ? navigationUrl({ startupUrl: value.startupUrl }) : '';
      if ((value.openOnStartup || value.openOnNewTab) && !normalizedUrl) throw new Error('请先连接有效的导航站点。');
      if (value.openOnStartup && !await chrome.permissions.contains({ permissions: ['tabs'] })) throw new Error('缺少标签页权限，设置未保存。');
      if (value.floatingEnabled && !await chrome.permissions.contains({ origins: matches })) throw new Error('缺少网页访问权限，设置未保存。');
      nextSettings = { openOnStartup: value.openOnStartup, openOnNewTab: value.openOnNewTab, startupUrl: normalizedUrl || '', floatingEnabled: value.floatingEnabled };
    } else {
      if (typeof message.enabled !== 'boolean') throw new Error('无效设置');
      nextSettings = { floatingEnabled: message.enabled };
    }
    // Apply content script registration BEFORE committing storage so a registration failure never leaves dirty settings.
    const enabled = await syncFloating(nextSettings.floatingEnabled);
    try {
      await chrome.storage.local.set(nextSettings);
      invalidateNavCache();
    } catch (error) {
      await syncFloating().catch(() => {});
      throw error;
    }
    for (const tab of await chrome.tabs.query({}).catch(() => [])) {
      if (!/^https?:\/\//i.test(tab.url || '')) continue;
      try {
        if (enabled) await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ['floating.js'] });
        else await chrome.tabs.sendMessage(tab.id, { type: 'floating-remove' });
      } catch { /* Restricted browser pages and closed tabs cannot be injected. */ }
    }
    return { ok: true };
  })().then(sendResponse, error => sendResponse({ ok: false, error: error.message }));
  return true;
});
