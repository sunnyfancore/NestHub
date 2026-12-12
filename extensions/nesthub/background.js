const scriptId = 'nesthub-floating';
const matches = ['http://*/*', 'https://*/*'];
let floatingSync = Promise.resolve();
function syncFloating() {
  const task = floatingSync.catch(() => {}).then(syncFloatingNow);
  floatingSync = task;
  return task;
}
async function syncFloatingNow() {
  await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
  const { floatingEnabled } = await chrome.storage.local.get('floatingEnabled');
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
chrome.runtime.onInstalled.addListener(() => { syncFloating().catch(console.error); });
// Only real browser new-tab pages are taken over. about:blank is deliberately excluded: it is the transient
// state of window.open(), OAuth/SSO popups, payment redirects and target="_blank" script tabs.
const blankNewTabUrls = new Set(['chrome://newtab/', 'chrome://new-tab-page/', 'edge://newtab/', 'about:newtab']);
const navSettingKeys = ['connection', 'site', 'startupUrl', 'openOnStartup', 'openOnNewTab'];
const pendingTabTtl = 4000;
const startupWaitTtl = 8000;
const pendingNewTabs = new Map(); // tabId -> expiry for tabs created without any address yet
const windowInfo = new Map(); // windowId -> { type, incognito }; both are immutable for a window's lifetime
const tabFlights = new Map(); // per-tab lock shared by the startup and new-tab paths
const redirectedTabs = new Set(); // a tab is taken over at most once
let startupPending = null; // { windowId, expires }: one-shot wait when onStartup saw no usable window/tab yet
let startupFlight = null;
let navCache = null;
let navCacheFlight = null;
let navCacheVersion = 0;
const now = () => Date.now();
function navigationUrl(settings) {
  const address = settings.connection?.site || settings.site || settings.startupUrl;
  if (!address) return null;
  let url;
  try { url = new URL(address); } catch { return null; }
  return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url.href : null;
}
function invalidateNavCache() {
  navCacheVersion += 1;
  navCache = null;
  navCacheFlight = null;
}
/**
 * Returns the normalized navigation config ({ openOnStartup, openOnNewTab, url, hasTabs }) from memory,
 * loading storage and the tabs permission in parallel on a miss. Secrets are never cached here.
 * A load that finishes after an invalidation is discarded and reloaded instead of overwriting newer state.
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
      openOnNewTab: settings.openOnNewTab === true,
      url: navigationUrl(settings),
      hasTabs: hasTabs === true
    };
    return navCache;
  }).finally(() => { if (navCacheFlight === flight) navCacheFlight = null; });
  navCacheFlight = flight;
  return flight;
}
chrome.storage.onChanged?.addListener((changes, area) => {
  if (area === 'local' && navSettingKeys.some(key => key in changes)) invalidateNavCache();
});
chrome.permissions.onAdded?.addListener(invalidateNavCache);
/** Strict snapshot check: no opener, not incognito, and every non-empty url/pendingUrl is a blank new-tab page. */
function isBlankNewTab(tab) {
  if (!tab || tab.id == null || tab.incognito || tab.openerTabId != null) return false;
  const urls = [tab.url, tab.pendingUrl].filter(Boolean);
  return urls.length > 0 && urls.every(url => blankNewTabUrls.has(url));
}
function rememberWindow(window) {
  if (window?.id == null) return null;
  const info = { type: window.type, incognito: window.incognito === true };
  windowInfo.set(window.id, info);
  return info;
}
async function isNormalWindow(windowId) {
  if (windowId == null || windowId < 0) return false;
  let info = windowInfo.get(windowId);
  if (!info) info = rememberWindow(await chrome.windows.get(windowId).catch(() => null));
  return info?.type === 'normal' && !info.incognito;
}
function startupWaiting(windowId) {
  if (startupPending && now() > startupPending.expires) startupPending = null;
  return Boolean(startupPending) && (startupPending.windowId == null || startupPending.windowId === windowId);
}
/**
 * Navigates a strictly blank new tab to the saved address, at most once per tab.
 * `startup` allows the redirect when only openOnStartup is enabled (browser startup reuse).
 * Calls for the same tab are serialized so the startup and new-tab paths never race each other.
 */
function redirectBlankTab(tab, startup = false) {
  if (!isBlankNewTab(tab) || redirectedTabs.has(tab.id)) return Promise.resolve(false);
  const previous = tabFlights.get(tab.id) || Promise.resolve(false);
  const task = previous.catch(() => false).then(() => redirectedTabs.has(tab.id) ? false : attemptRedirect(tab, startup));
  tabFlights.set(tab.id, task);
  task.catch(() => {}).finally(() => { if (tabFlights.get(tab.id) === task) tabFlights.delete(tab.id); });
  return task;
}
async function attemptRedirect(tab, startup) {
  const [config, normal] = await Promise.all([loadNavConfig(), isNormalWindow(tab.windowId)]);
  if (!normal || !config.url || !config.hasTabs) return false;
  if (!config.openOnNewTab && !(config.openOnStartup && (startup || startupWaiting(tab.windowId)))) return false;
  // Re-verify right before navigating: the tab may have closed, started loading a real page, or moved meanwhile.
  const current = chrome.tabs.get ? await chrome.tabs.get(tab.id).catch(() => null) : tab;
  if (!isBlankNewTab(current) || current.windowId !== tab.windowId || redirectedTabs.has(tab.id)) return false;
  redirectedTabs.add(tab.id);
  // No `active: true`: background tabs stay in the background and focus is never stolen.
  await chrome.tabs.update(tab.id, { url: config.url });
  if (startupWaiting(tab.windowId)) startupPending = null;
  return true;
}
/** Handles the first known address of a new tab: redirect a blank new tab, otherwise abandon it for good. */
function handleTabAddress(tab) {
  if (isBlankNewTab(tab)) return redirectBlankTab(tab);
  // A real page (or about:blank / opened-by-page tab) showed up first: the browser was not started blank.
  if (startupWaiting(tab.windowId)) startupPending = null;
  return Promise.resolve(false);
}
function openStartupPage() {
  if (!startupFlight) startupFlight = runStartupPage().finally(() => { startupFlight = null; });
  return startupFlight;
}
async function runStartupPage() {
  const [config, windows] = await Promise.all([
    loadNavConfig(),
    chrome.windows.getAll({ windowTypes: ['normal'], populate: true })
  ]);
  windows.forEach(rememberWindow);
  if (!config.openOnStartup || !config.url || !config.hasTabs) return;
  const candidates = windows.filter(window => window.type === 'normal' && !window.incognito);
  const tabsOf = window => window.tabs || [];
  if (candidates.some(window => tabsOf(window).some(tab => tab.url === config.url || tab.pendingUrl === config.url))) {
    startupPending = null;
    return;
  }
  const target = candidates.find(window => window.focused) || candidates[0];
  if (!target || !tabsOf(target).length) {
    startupPending = { windowId: target?.id ?? null, expires: now() + startupWaitTtl };
    return;
  }
  startupPending = null;
  const blanks = tabsOf(target).filter(isBlankNewTab);
  const blank = blanks.find(tab => tab.active) || blanks[0];
  if (blank) { await redirectBlankTab(blank, true); return; }
  // Session-restored pages stay untouched; add a single navigation tab next to them.
  await chrome.tabs.create({ url: config.url, windowId: target.id });
}
chrome.windows.onCreated?.addListener(window => {
  rememberWindow(window);
  // Never opens pages by itself: it only binds a pending startup wait to the first normal window.
  if (window?.type !== 'normal' || window.incognito || !startupWaiting(window.id)) return;
  if (startupPending.windowId == null) startupPending.windowId = window.id;
});
chrome.windows.onRemoved?.addListener(id => {
  windowInfo.delete(id);
  if (startupPending?.windowId === id) startupPending = null;
});
chrome.tabs.onCreated?.addListener(tab => {
  if (tab?.id == null) return;
  if (tab.url || tab.pendingUrl) { handleTabAddress(tab).catch(console.error); return; }
  if (tab.openerTabId != null || tab.incognito) return;
  const time = now();
  for (const [id, expires] of pendingNewTabs) if (time > expires) pendingNewTabs.delete(id);
  pendingNewTabs.set(tab.id, time + pendingTabTtl);
});
chrome.tabs.onUpdated?.addListener((tabId, change, tab) => {
  // Existing tabs are never taken over; only tabs created without an address are inspected, once.
  const expires = pendingNewTabs.get(tabId);
  if (expires == null) return;
  const snapshot = { ...tab, id: tabId, url: change?.url || tab?.url };
  if (!snapshot.url && !snapshot.pendingUrl) {
    if (now() > expires) pendingNewTabs.delete(tabId);
    return;
  }
  pendingNewTabs.delete(tabId);
  if (now() > expires) return;
  handleTabAddress(snapshot).catch(console.error);
});
chrome.tabs.onRemoved?.addListener(id => {
  pendingNewTabs.delete(id);
  redirectedTabs.delete(id);
});
chrome.runtime.onStartup.addListener(() => {
  syncFloating().catch(console.error);
  openStartupPage().catch(console.error);
});
chrome.permissions.onRemoved.addListener(() => {
  invalidateNavCache();
  syncFloating().catch(console.error);
});
chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  const fromPopup = sender.url?.split('?')[0] === chrome.runtime.getURL('popup.html');
  const fromWebpage = Boolean(sender.tab) && !fromPopup;
  const accepted = fromWebpage
    ? ['floating-state', 'floating-position', 'floating-open'].includes(message?.type)
    : fromPopup && ['floating-toggle', 'theme-sync', 'settings-save', 'floating-close', 'bookmark-saved'].includes(message?.type);
  if (!accepted) return false;
  (async () => {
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
      return { ok: true, url: `${chrome.runtime.getURL('popup.html')}?embedded=1&sourceTab=${sender.tab.id}` };
    }
    let nextSettings;
    if (message.type === 'settings-save') {
      const value = message.settings;
      if (!value || ['openOnStartup', 'openOnNewTab', 'floatingEnabled'].some(key => typeof value[key] !== 'boolean') || typeof value.startupUrl !== 'string') throw new Error('无效设置');
      if ((value.openOnStartup || value.openOnNewTab) && !navigationUrl({ startupUrl: value.startupUrl })) throw new Error('请先连接有效的导航站点。');
      if ((value.openOnStartup || value.openOnNewTab) && !await chrome.permissions.contains({ permissions: ['tabs'] })) throw new Error('缺少标签页权限，设置未保存。');
      if (value.floatingEnabled && !await chrome.permissions.contains({ origins: matches })) throw new Error('缺少网页访问权限，设置未保存。');
      nextSettings = { openOnStartup: value.openOnStartup, openOnNewTab: value.openOnNewTab, startupUrl: value.startupUrl, floatingEnabled: value.floatingEnabled };
    } else {
    if (typeof message.enabled !== 'boolean') throw new Error('无效设置');
      nextSettings = { floatingEnabled: message.enabled };
    }
    const previous = { ...await chrome.storage.local.get(Object.keys(nextSettings)) };
    await chrome.storage.local.set(nextSettings);
    let enabled;
    try { enabled = await syncFloating(); }
    catch (error) {
      const absent = Object.keys(nextSettings).filter(key => !(key in previous));
      await chrome.storage.local.set(previous);
      if (absent.length) await chrome.storage.local.remove(absent);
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
