const $ = id => document.getElementById(id);
// Same order and names as the Portal theme registry (src/NestHub.Web/src/themes/registry.ts).
const themeNames = ['default2', 'ocean', 'neon', 'paper', 'sakura', 'lime', 'blackgold', 'liquid', 'directory', 'workspace', 'launchpad', 'sunset'];
const themeAliases = { coral: 'default2', nord: 'ocean', glass: 'liquid', midnight: 'blackgold' };
const themeDescriptions = {
  default2: '靛蓝强调、白色面板与精细网格，经典清晰耐看。',
  ocean: '海洋蓝按钮与清透浅蓝底色，层次清爽，适合专注工作。',
  neon: '深夜底色与薄荷霓虹高光，鲜明利落，带一点未来感。',
  paper: '暖色纸张与棕褐细节，温润自然，适合阅读与笔记。',
  sakura: '樱花粉与奶油白，点点星光轻盈飘落，柔和可爱。',
  lime: '雾白底色与青柠色按钮，深绿文字保证清晰对比。',
  blackgold: '曜石黑底色与香槟金细节，克制层次，沉稳精致。',
  liquid: '冰透渐变与液态玻璃面板，柔和高光，清透灵动。',
  directory: '白底深蓝链接与紧凑分隔，适合大量网址快速查找。',
  workspace: '靛紫强调与整齐卡片，适合工作资源和团队常用工具。',
  launchpad: '森绿点缀与宽松留白，适合作为个人浏览器起始页。',
  sunset: '暖杏暮霞与琥珀余晖，温柔通透，适合沉浸桌面起始页。'
};
/** Resolves a stored or requested theme, including legacy aliases, to one of the 12 Portal themes. */
const resolveTheme = value => {
  const name = themeAliases[value] || value;
  return themeNames.includes(name) ? name : 'default2';
};
const newTabThemeHintKey = 'nesthub.newtab.theme';
/** Stores only the non-secret theme slug in extension localStorage so newtab.html paints the matching boot background synchronously. */
function syncNewTabThemeHint(theme) {
  if (typeof localStorage === 'undefined') return;
  try {
    localStorage.setItem(newTabThemeHintKey, resolveTheme(theme));
  } catch { /* Restricted storage must never break popup actions. */ }
}
function applyTheme(theme) {
  document.documentElement.dataset.theme = theme;
  for (const name of themeNames) $('theme-' + name).setAttribute('aria-pressed', String(name === theme));
  $('themeDescription').textContent = themeDescriptions[theme];
  $('themeDescription').title = themeDescriptions[theme];
}
// The floating window passes its theme so the embedded page paints in the right colours before storage loads.
{
  const requested = new URL(location.href).searchParams.get('theme');
  if (requested) document.documentElement.dataset.theme = resolveTheme(requested);
}
let connection = null;
let sourcePageUrl = '';
let sourcePageIcon = null;
let targetTenantId = null;
let savedUrl = null;
let connecting = false;
let saving = false;
let categoryRequest = 0;
let sessionNotice = '';
/** Normalized URL -> category name of links already in the current space (portal snapshot plus recent saves). */
const knownLinks = new Map();
/** Category id -> plain name of the rendered category options. */
const categoryNames = new Map();
const maxIndexedLinks = 3000;
const maxRecentSaves = 30;
const sessionChangedMessage = '登录账号或空间已变化，未保存到新空间，请确认分类后再收藏。';
function status(message, error = false) {
  $('status').textContent = message;
  $('status').title = message;
  $('status').classList.toggle('error', error);
  $('status').classList.toggle('success', !error && message.startsWith('收藏成功'));
}
function showConnection() {
  $('connectionForm').hidden = false;
  $('saveForm').hidden = true;
  $('disconnect').hidden = true;
  $('space').hidden = true;
  updateDuplicate();
}
const validToken = value => typeof value === 'string' && value.length > 0 && value.length <= 8192 && !/\s/.test(value);
/**
 * Upgrades a stored connection to { site, token, authMode, source, expiresAtUtc, tenantId, sessionVersion }.
 * Legacy `{ site, token }` records become manual sessions; `nh_` tokens are API keys.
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
const sameSession = (a, b) => a?.site === b?.site && a?.tenantId === b?.tenantId && a?.sessionVersion === b?.sessionVersion;
/** Normalizes an http(s) address with `new URL().href`, keeping query and hash; returns null for anything else. */
function normalizeLinkUrl(raw) {
  try {
    const url = new URL(String(raw ?? '').trim());
    return ['http:', 'https:'].includes(url.protocol) ? url.href : null;
  } catch { return null; }
}
/**
 * Builds the token-free bookmark index from an already fetched `/api/portal` response: categories[].links, nested
 * children[].links (any depth) and featuredLinks, bounded to maxIndexedLinks. Returns
 * { links: { normalizedUrl: categoryName }, entries: [{ t: title, u: url, c: categoryName }] }; `links` feeds the
 * duplicate hint, `entries` the background omnibox search, one-click save dedupe and the optional saved badge.
 */
function portalLinkIndex(portal) {
  const links = {};
  const entries = [];
  const add = (link, categoryName) => {
    const url = entries.length < maxIndexedLinks ? normalizeLinkUrl(link?.url) : null;
    if (!url || Object.hasOwn(links, url)) return;
    const name = (typeof categoryName === 'string' && categoryName ? categoryName : typeof link.categoryName === 'string' ? link.categoryName : '').slice(0, 80);
    links[url] = name;
    entries.push({ t: typeof link.title === 'string' ? link.title.slice(0, 120) : '', u: url, c: name });
  };
  const walk = (categories, depth) => {
    if (!Array.isArray(categories) || depth > 20) return;
    for (const category of categories) {
      if (!category || typeof category !== 'object') continue;
      for (const link of Array.isArray(category.links) ? category.links : []) add(link, category.name);
      walk(category.children, depth + 1);
    }
  };
  walk(portal?.categories, 0);
  for (const link of Array.isArray(portal?.featuredLinks) ? portal.featuredLinks : []) add(link, null);
  return { links, entries };
}
/** linkIndex / recentSaves entries are keyed by session identity, like the category cache. */
const sessionIdentity = selected => ({ site: selected.site, tenantId: selected.tenantId, sessionVersion: selected.sessionVersion });
const indexMatches = (index, selected) => Boolean(index && selected) && index.site === selected.site
  && index.tenantId === selected.tenantId && index.sessionVersion === selected.sessionVersion;
/** Rebuilds the in-memory duplicate index from stored entries of the active session; foreign entries are ignored. */
function loadKnownLinks(selected, linkIndex, recentSaves) {
  knownLinks.clear();
  if (indexMatches(linkIndex, selected) && linkIndex.links && typeof linkIndex.links === 'object')
    for (const [url, name] of Object.entries(linkIndex.links)) if (typeof name === 'string') knownLinks.set(url, name);
  if (indexMatches(recentSaves, selected) && Array.isArray(recentSaves.items))
    for (const item of recentSaves.items) if (typeof item?.url === 'string' && typeof item.categoryName === 'string') knownLinks.set(item.url, item.categoryName);
  updateDuplicate();
}
/** Shows a calm "already saved" badge while #url matches a known link of the connected space. */
function updateDuplicate() {
  const url = connection && targetTenantId ? normalizeLinkUrl($('url').value) : null;
  const category = url ? knownLinks.get(url) : undefined;
  const badge = $('duplicate');
  badge.hidden = category === undefined;
  badge.textContent = category === undefined ? '' : category ? `已收藏至「${category}」` : '已收藏过此网址';
  badge.title = category === undefined ? '' : `${badge.textContent}，仍可再次保存一份。`;
}
/** Records a successful save for this session (bounded, most recent first) so reopening the popup still flags it. */
async function rememberSave(selected, url, categoryName, title = '') {
  knownLinks.set(url, categoryName);
  updateDuplicate();
  const { recentSaves } = await chrome.storage.local.get('recentSaves');
  const items = indexMatches(recentSaves, selected) && Array.isArray(recentSaves.items) ? recentSaves.items.filter(item => item?.url !== url) : [];
  await chrome.storage.local.set({ recentSaves: { ...sessionIdentity(selected), items: [{ url, categoryName, title: title.slice(0, 120) }, ...items].slice(0, maxRecentSaves) } });
}
/** Category cache entries are keyed by session identity and never hold the token. */
const categoryCacheFor = (selected, portal) => ({
  site: selected.site, tenantId: selected.tenantId, sessionVersion: selected.sessionVersion,
  tenant: portal.tenant, editor: { categoryOptions: portal.editor.categoryOptions }
});
const cacheMatches = (cache, selected) => Boolean(cache) && !('token' in cache) && cache.site === selected.site
  && cache.tenantId === selected.tenantId && cache.sessionVersion === selected.sessionVersion
  && cache.tenant?.id === selected.tenantId && validCategories(cache.editor?.categoryOptions);
/** Resets the popup to the connection form without touching storage. */
function resetConnectionView() {
  ++categoryRequest;
  connection = null;
  targetTenantId = null;
  savedUrl = null;
  knownLinks.clear();
  $('save').disabled = true;
  $('token').value = '';
  showConnection();
}
async function disconnect() {
  resetConnectionView();
  // An explicit disconnect pauses automatic reconnection until the user connects again.
  await chrome.storage.local.set({ autoConnectPaused: true });
  await chrome.storage.local.remove(['connection', 'categoryCache', 'lastCategory', 'email', 'draftToken', 'linkIndex', 'recentSaves']);
  resetConnectionView();
}
async function request(path, body, method, selected) {
  const response = await fetch(`${selected.site}/api/${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', ...(selected.token ? { Authorization: `Bearer ${selected.token}` } : {}) },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    signal: AbortSignal.timeout(15000),
    credentials: 'omit',
    redirect: 'error'
  });
  return { response, data: await response.json().catch(() => null) };
}
/** `/portal?publicView=false` answers an invalid token with 200 { isAuthenticated: false }; treat it like 401. */
const lostSession = (path, { response, data }) => response.status === 401
  || (response.ok && path.startsWith('portal?') && data?.isAuthenticated === false);
/**
 * Asks the background to recover the saved session (fresher website token, then /api/auth/renew).
 * Returns the recovered connection; throws when it was rejected (connection cleared) or the site is unreachable (kept).
 */
async function recoverSession(selected) {
  const result = await chrome.runtime.sendMessage({ type: 'session-recover', token: selected.token }).catch(() => null);
  const next = result?.ok ? normalizeConnection(result.connection) : null;
  if (!next) {
    if (result?.status === 'rejected') {
      if (connection) resetConnectionView();
      throw new Error('登录状态或 API 令牌无效或已过期，请在 NestHub 网站重新登录，或重新填写令牌。');
    }
    throw Object.assign(new Error(result?.error || '暂时无法验证登录状态，已保留当前连接，请稍后重试。'), { retryable: true });
  }
  if (!connection) throw new Error('连接已断开。');
  if (!sameSession(connection, next)) {
    targetTenantId = null;
    $('category').replaceChildren();
    $('space').hidden = true;
    $('save').disabled = true;
    knownLinks.clear();
    updateDuplicate();
    sessionNotice = sessionChangedMessage;
  }
  connection = next;
  return next;
}
/**
 * Calls the NestHub API. For the saved connection a lost session triggers one recovery and at most one retry;
 * writes are not replayed when the recovered session belongs to another account or space.
 */
async function api(path, body, method = body === undefined ? 'GET' : 'POST', selected = connection) {
  if (!selected?.site) throw new Error('请先连接导航站点。');
  let result = await request(path, body, method, selected);
  if (lostSession(path, result)) {
    if (selected.candidate) throw new Error('令牌无效或已过期，请确认站点与令牌是否匹配。');
    const recovered = await recoverSession(selected);
    if (!sameSession(selected, recovered) && method !== 'GET') throw Object.assign(new Error(sessionChangedMessage), { sessionChanged: true });
    result = await request(path, body, method, recovered);
    if (lostSession(path, result)) throw new Error('登录状态已失效，请重新连接 NestHub。');
  }
  const { response, data } = result;
  if (response.status === 404 && path === 'site/theme') throw new Error('当前网站版本尚不支持主题同步，请更新网站后重试。');
  if (!response.ok) throw new Error(data?.message || Object.values(data?.errors || {}).flat().join('；') || `请求失败（${response.status}）`);
  return data;
}
function validCategories(options) {
  return Array.isArray(options) && options.every(item => item && typeof item.id === 'string' && typeof item.name === 'string' && Number.isInteger(item.level) && item.level >= 0 && item.level <= 20);
}
function renderCategories(portal, previous) {
  targetTenantId = portal.tenant.id;
  const sync = connection?.source === 'website' ? '已同步' : '令牌';
  $('spaceName').textContent = portal.tenant.name;
  $('syncState').textContent = sync;
  $('space').setAttribute('data-state', 'ok');
  $('space').hidden = false;
  $('space').title = `保存到：${portal.tenant.name}（${connection?.source === 'website' ? '已同步网站登录状态' : 'API 令牌连接'}）`;
  $('category').replaceChildren();
  categoryNames.clear();
  for (const category of portal.editor.categoryOptions) {
    categoryNames.set(category.id, category.name);
    const option = document.createElement('option');
    option.value = category.id;
    option.textContent = `${'　'.repeat(category.level)}${category.name}`;
    $('category').append(option);
  }
  if ([...$('category').options].some(option => option.value === previous)) $('category').value = previous;
  $('connectionForm').hidden = true;
  $('saveForm').hidden = false;
  $('disconnect').hidden = false;
  $('save').disabled = !$('category').options.length;
  updateDuplicate();
  const notice = sessionNotice;
  sessionNotice = '';
  status($('category').options.length ? notice || '确认标题和分类后即可收藏。' : '此空间暂无分类，请先在 NestHub 中创建分类，再刷新。', Boolean(notice));
}
/** Stores the tenant learned from the portal; a different tenant than recorded starts a new session version. */
async function rememberTenant(selected, tenantId) {
  if (selected.tenantId === tenantId) return selected;
  const next = { ...selected, tenantId, sessionVersion: selected.sessionVersion + (selected.tenantId ? 1 : 0) };
  const { connection: stored } = await chrome.storage.local.get('connection');
  // Never overwrite a token the background renewed meanwhile.
  if (stored?.token === selected.token) await chrome.storage.local.set({ connection: next });
  if (selected.tenantId) await chrome.storage.local.remove(['lastCategory', 'linkIndex', 'recentSaves']);
  return next;
}
async function loadCategories() {
  const request = ++categoryRequest;
  $('save').disabled = true;
  try {
    const portal = await api('portal?publicView=false');
    if (request !== categoryRequest || !connection) return;
    if (!portal?.isAuthenticated || !portal.canEdit || !portal.editor) {
      await chrome.storage.local.remove(['categoryCache']);
      targetTenantId = null;
      showConnection();
      throw Object.assign(new Error('当前账号无法编辑此空间。'), { cannotEdit: true });
    }
    if (!portal.tenant?.id || !validCategories(portal.editor.categoryOptions)) throw new Error('站点返回的分类数据不完整，请更新网站后重试。');
    const selected = await rememberTenant(connection, portal.tenant.id);
    const { lastCategory, recentSaves } = await chrome.storage.local.get(['lastCategory', 'recentSaves']);
    if (request !== categoryRequest || !connection) return;
    connection = selected;
    const linkIndex = { ...sessionIdentity(selected), ...portalLinkIndex(portal) };
    renderCategories(portal, $('category').value || lastCategory);
    loadKnownLinks(selected, linkIndex, recentSaves);
    await chrome.storage.local.set({ categoryCache: categoryCacheFor(selected, portal), linkIndex });
  } finally {
    if (request === categoryRequest) $('save').disabled = saving || !connection || !targetTenantId || !$('category').options.length;
  }
}
function fail(error) {
  const message = error.name === 'TimeoutError' ? '连接超时，请检查站点是否可访问，然后重试。' : error.message === 'Failed to fetch' ? '无法连接站点，请检查地址、网络及服务是否已启动。' : error.message;
  status(message, true);
}
function normalizeSite(raw) {
  const value = raw.trim();
  const site = new URL(/^[a-z][a-z\d+.-]*:\/\//i.test(value) ? value : `https://${value}`);
  if (!['http:', 'https:'].includes(site.protocol) || site.username || site.password) throw new Error('请填写导航地址，例如 https://nav.example.com。');
  if (site.protocol === 'http:' && !['localhost', '127.0.0.1', '[::1]'].includes(site.hostname)) throw new Error('远程站点请使用 HTTPS，避免令牌明文传输。');
  return site;
}
/**
 * Validates `token` against `site` and saves it as the active connection.
 * source: 'website' for a token imported from a logged-in page, 'manual' for a pasted token; expiresAtUtc is optional.
 */
async function connectWithToken(site, token, source = 'manual', expiresAtUtc = null) {
  const portal = await api('portal?publicView=false', undefined, 'GET', { site: site.origin, token, candidate: true });
  if (!portal?.isAuthenticated || !portal.canEdit || !validCategories(portal.editor?.categoryOptions) || !portal.tenant?.id) throw new Error('当前账号无法编辑此空间，请确认站点与令牌是否匹配。');
  const { connection: stored } = await chrome.storage.local.get('connection');
  const authMode = token.startsWith('nh_') ? 'apiKey' : 'session';
  const candidate = {
    site: site.origin, token, authMode, source: authMode === 'session' ? source : 'manual',
    expiresAtUtc: authMode === 'session' ? expiresAtUtc : null, tenantId: portal.tenant.id,
    sessionVersion: (normalizeConnection(stored)?.sessionVersion || 0) + 1
  };
  // Persist the validated connection before displaying success. Popup closure cannot lose it.
  const linkIndex = { ...sessionIdentity(candidate), ...portalLinkIndex(portal) };
  await chrome.storage.local.set({ connection: candidate, site: site.origin, startupUrl: `${site.origin}/`, categoryCache: categoryCacheFor(candidate, portal), linkIndex });
  try { await chrome.storage.local.remove(['draftToken', 'lastCategory', 'email', 'autoConnectPaused', 'recentSaves']); } catch { /* Connection was already persisted; optional cleanup must not undo success. */ }
  ++categoryRequest;
  connection = candidate;
  renderCategories(portal);
  loadKnownLinks(candidate, linkIndex, null);
  $('site').value = site.origin;
  $('startupAddress').textContent = `导航地址：${site.origin}`;
  $('token').value = '';
  status('连接成功，可以直接收藏当前网页。');
}
async function connectFromSite() {
  if (connecting) return;
  connecting = true;
  $('connectFromSite').disabled = true;
  try {
    const site = normalizeSite($('site').value);
    const permission = chrome.permissions.request({ origins: [`${site.origin}/*`] });
    // Choosing website sync again resumes automatic reconnection after an earlier manual disconnect.
    await chrome.storage.local.set({ site: site.origin });
    await chrome.storage.local.remove(['autoConnectPaused']);
    if (!await permission) throw new Error('需要允许访问此 NestHub 站点才能连接。');
    const tabs = await chrome.tabs.query({ url: `${site.origin}/*` });
    let session = null;
    for (const tab of tabs.filter(tab => tab.id != null).sort((a, b) => Number(b.active) - Number(a.active))) {
      try {
        const results = await chrome.scripting.executeScript({
          target: { tabId: tab.id },
          func: origin => location.origin === origin
            ? { token: localStorage.getItem('nesthub.token'), expiresAt: localStorage.getItem('nesthub.expiresAt') } : null,
          args: [site.origin]
        });
        const value = results[0]?.result;
        if (validToken(value?.token)) { session = { token: value.token, expiresAtUtc: typeof value.expiresAt === 'string' ? value.expiresAt : null }; break; }
      } catch { /* A tab may close or navigate while checking its login state. */ }
    }
    if (!session) {
      if (!tabs.length) await chrome.tabs.create({ url: site.href });
      throw new Error('请先在打开的 NestHub 网站登录，登录后插件会自动连接。');
    }
    await connectWithToken(site, session.token, 'website', session.expiresAtUtc);
  } catch (error) { fail(error); } finally { connecting = false; $('connectFromSite').disabled = false; }
}
$('connectFromSite').addEventListener('click', connectFromSite);
$('connectionForm').addEventListener('submit', async event => {
  event.preventDefault();
  const token = $('token').value.trim().replace(/^Bearer\s+/i, '');
  // Pressing Enter in the site field while manual entry is folded means "use the website login".
  if (!token && !$('manualConnect').open) return connectFromSite();
  if (connecting) return;
  connecting = true;
  const button = event.submitter || $('connectionForm').querySelector('button[type=submit]');
  button.disabled = true;
  try {
    const site = normalizeSite($('site').value);
    if (!validToken(token)) throw new Error('请填写有效的 API 令牌。');
    const permission = chrome.permissions.request({ origins: [`${site.origin}/*`] });
    // The unvalidated token is kept in memory only, never in storage.
    await chrome.storage.local.set({ site: site.origin });
    const granted = await permission;
    if (!granted) throw new Error('需要允许访问此 NestHub 站点才能连接。');
    await connectWithToken(site, token);
  } catch (error) { fail(error); } finally { connecting = false; button.disabled = false; }
});
$('saveForm').addEventListener('submit', async event => {
  event.preventDefault();
  if (saving) return;
  saving = true;
  $('save').disabled = true;
  try {
    if (!connection?.token || !targetTenantId || !$('category').value) throw new Error('请先连接站点并选择分类。');
    const url = new URL($('url').value.trim());
    const title = $('title').value.trim();
    if (!['http:', 'https:'].includes(url.protocol)) throw new Error('只能收藏 HTTP 或 HTTPS 网页。');
    if (!title) throw new Error('请填写标题。');
    if (savedUrl === url.href) throw new Error('本次已保存此地址。');
    await api(`links?targetTenantId=${encodeURIComponent(targetTenantId)}`, {
      categoryId: $('category').value, title, url: url.href,
      iconUrl: url.href === sourcePageUrl ? sourcePageIcon : null,
      description: $('description').value.trim(), tags: $('tags').value.trim(), isPinned: $('pinned').checked
    });
    savedUrl = url.href;
    // Notification failure must not turn a successful server save into an error.
    chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
    const categoryId = $('category').value;
    try { await chrome.storage.local.set({ lastCategory: categoryId }); } catch { /* A successful server save must never be reported as failed due to a local preference. */ }
    try { await rememberSave(connection, url.href, categoryNames.get(categoryId) || '', title); } catch { /* The duplicate hint is best effort. */ }
    status('收藏成功，已添加到 NestHub。');
  } catch (error) {
    // The bookmark was not saved: show the categories of the new space and let the user confirm again.
    if (error.sessionChanged) { saving = false; await loadCategories().catch(() => {}); }
    fail(error);
  } finally { saving = false; $('save').disabled = !connection || !targetTenantId || !$('category').options.length; }
});
$('url').addEventListener('input', updateDuplicate);
/** Ctrl/Cmd+Enter submits from any field; plain Enter keeps its default (newline in the description). */
$('saveForm').addEventListener('keydown', event => {
  if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || event.isComposing || event.keyCode === 229) return;
  // Also suppresses the browser's implicit submission so a shortcut never submits twice.
  event.preventDefault();
  if (event.repeat || saving || $('save').disabled || $('saveForm').hidden) return;
  $('saveForm').requestSubmit($('save'));
});
if (/Mac|iPhone|iPad/i.test(globalThis.navigator?.userAgentData?.platform || globalThis.navigator?.platform || '')) $('saveShortcut').textContent = '⌘↵';
$('refresh').addEventListener('click', async () => {
  $('refresh').disabled = true;
  try { await loadCategories(); } catch (error) { fail(error); } finally { $('refresh').disabled = false; }
});
$('disconnect').addEventListener('click', async () => { try { await disconnect(); status('已断开连接并清除令牌，不会再自动连接。'); } catch (error) { fail(error); } });
async function changeTheme() {
  const theme = $('theme').value;
  if (!themeNames.includes(theme)) return;
  applyTheme(theme);
  $('theme').disabled = true;
  try {
    if (connection?.token) await api('site/theme', { themeName: theme }, 'PATCH');
    await chrome.storage.local.set({ theme });
    syncNewTabThemeHint(theme);
    const result = await chrome.runtime.sendMessage({ type: 'theme-sync', tenantId: targetTenantId });
    if (!result?.ok) throw new Error(result?.error || '主题已保存，刷新导航页面后生效。');
    status(connection?.token ? '主题已同步到导航页面与插件。' : '插件主题已保存，连接站点后可同步导航主题。');
  } catch (error) {
    const { theme: previous } = await chrome.storage.local.get('theme');
    const restored = resolveTheme(previous);
    applyTheme(restored); $('theme').value = restored;
    if (error.sessionChanged) await loadCategories().catch(() => {});
    fail(error);
  } finally { $('theme').disabled = false; }
}
$('theme').addEventListener('change', changeTheme);
for (const name of themeNames) {
  $('theme-' + name).addEventListener('click', () => {
    if ($('theme').disabled || document.documentElement.dataset.theme === name) return;
    $('theme').value = name;
    return changeTheme();
  });
}
let settingsSaving = false;
const settingControls = ['saveStartup', 'openOnStartup', 'openOnNewTab', 'floating', 'savedBadge'];
$('saveStartup').addEventListener('click', async () => {
  if (settingsSaving) return;
  const enabled = $('openOnStartup').checked;
  const newTabEnabled = $('openOnNewTab').checked;
  const floatingEnabled = $('floating').checked;
  const showSavedBadge = $('savedBadge').checked;
  settingsSaving = true;
  for (const id of settingControls) $(id).disabled = true;
  try {
    const raw = connection?.site || $('site').value.trim();
    let url = '';
    if (raw) url = `${normalizeSite(raw).origin}/`;
    if ((enabled || newTabEnabled) && !url) throw new Error('请先连接导航站点。');
    const permissions = {};
    // The saved badge must read the active tab's address, so it shares the optional tabs permission with startup.
    if (enabled || showSavedBadge) permissions.permissions = ['tabs'];
    if (floatingEnabled) permissions.origins = ['http://*/*', 'https://*/*'];
    // Request the complete set directly in the click gesture, before any other async work.
    if (Object.keys(permissions).length && !await chrome.permissions.request(permissions))
      throw new Error('未获得所需权限，设置未保存。可取消需要权限的选项后再保存。');
    const result = await chrome.runtime.sendMessage({ type: 'settings-save', settings: {
      openOnStartup: enabled, openOnNewTab: newTabEnabled, startupUrl: url, floatingEnabled, showSavedBadge
    } });
    if (!result?.ok) throw new Error(result?.error || '插件设置保存失败，请重试。');
    $('startupAddress').textContent = url ? `导航地址：${url}` : '连接导航站点后自动使用该地址。';
    status('插件设置已保存。');
  } catch (error) { fail(error); }
  finally {
    settingsSaving = false;
    for (const id of settingControls) $(id).disabled = false;
  }
});
$('openNavigation').addEventListener('click', async () => {
  try {
    const site = normalizeSite(connection?.site || $('site').value);
    await chrome.tabs.create({ url: `${site.origin}/`, active: true });
  } catch (error) { fail(error); }
});
for (const id of ['openOnStartup', 'openOnNewTab', 'floating', 'savedBadge']) {
  $(id).addEventListener('change', () => status('设置尚未保存，请点击「保存插件设置」。'));
}
for (const panel of ['collect', 'theme', 'settings']) {
  $('panel-' + panel).addEventListener('click', () => {
    document.body.dataset.panel = panel;
    for (const name of ['collect', 'theme', 'settings']) $('panel-' + name).setAttribute('aria-pressed', String(name === panel));
  });
}
/** Keeps the saved connection but offers "刷新分类" to retry after a temporary failure. */
function showRetry() {
  $('connectionForm').hidden = true;
  $('saveForm').hidden = false;
  $('disconnect').hidden = false;
  $('space').setAttribute('data-state', 'retry');
  $('syncState').textContent = '待重试';
  $('save').disabled = true;
}
/**
 * Opens a stored or freshly validated session. A matching category cache renders without any request;
 * `indexes` ({ linkIndex, recentSaves } from storage, or { portal } just fetched) feed the duplicate hint.
 */
async function openConnection(next, cache, lastCategory, indexes = {}) {
  connection = next;
  $('site').value = next.site;
  $('startupAddress').textContent = `导航地址：${next.site}`;
  if (cacheMatches(cache, next)) {
    renderCategories(cache, lastCategory);
    const linkIndex = indexes.portal ? { ...sessionIdentity(next), ...portalLinkIndex(indexes.portal) } : indexes.linkIndex;
    loadKnownLinks(next, linkIndex, indexes.recentSaves);
    if (indexes.portal) chrome.storage.local.set({ linkIndex }).catch(() => {});
    return;
  }
  try { await loadCategories(); } catch (error) {
    if (!connection || error.cannotEdit) showConnection(); else showRetry();
    throw error;
  }
}
/** The toolbar popup reads the active tab; an embedded panel only reads its source tab after the background confirms its one-time nonce. */
async function collectedTab() {
  const params = new URL(location.href).searchParams;
  const sourceTab = params.get('sourceTab');
  if (sourceTab && /^\d+$/.test(sourceTab)) {
    const claim = await chrome.runtime.sendMessage({ type: 'floating-claim', sourceTab: Number(sourceTab), nonce: params.get('floatingNonce') }).catch(() => null);
    if (claim?.ok) return chrome.tabs.get(Number(sourceTab)).catch(() => null);
  }
  return (await chrome.tabs.query({ active: true, currentWindow: true }).catch(() => []))[0];
}
const autoConnectHints = {
  paused: '已断开自动连接。点击「使用网站登录状态连接」可重新连接。',
  'signed-out': '未检测到 NestHub 网站登录状态，点击下方按钮打开网站登录，登录后自动连接。',
  'needs-permission': '点击「使用网站登录状态连接」并允许访问站点，即可自动同步登录状态。',
  detected: '检测到当前网页是 NestHub，点击「使用网站登录状态连接」完成授权。'
};
/** Flow A: lets the background import the website login state; unrelated pages fail silently. */
async function autoConnect(tab) {
  const result = await chrome.runtime.sendMessage({ type: 'session-sync', ...(Number.isInteger(tab?.id) ? { tabId: tab.id } : {}) }).catch(() => null);
  if (connection || connecting) return;
  const next = result?.ok ? normalizeConnection(result.connection) : null;
  if (next) {
    const portal = result.portal;
    const { lastCategory, recentSaves } = await chrome.storage.local.get(['lastCategory', 'recentSaves']);
    if (connection || connecting) return;
    const fresh = portal?.tenant?.id === next.tenantId && validCategories(portal.editor?.categoryOptions);
    await openConnection(next, fresh ? categoryCacheFor(next, portal) : null, lastCategory, fresh ? { portal, recentSaves } : {});
    status('已使用网站登录状态自动连接，可以直接收藏当前网页。');
    return;
  }
  if (result?.site && !$('site').value) $('site').value = result.site;
  if (autoConnectHints[result?.status]) status(autoConnectHints[result.status]);
}
/** Applies a session change broadcast by the background (website login/logout, renewal, recovery). */
async function syncFromStorage() {
  const settings = await chrome.storage.local.get(['connection', 'categoryCache', 'lastCategory', 'linkIndex', 'recentSaves']);
  const next = normalizeConnection(settings.connection);
  if (!next) {
    if (connection) { resetConnectionView(); status('NestHub 网站已退出登录，连接已断开；重新登录后会自动连接。'); }
    return;
  }
  if (connecting) return;
  const previous = connection;
  if (previous && sameSession(previous, next)) { connection = next; return; }
  if (previous) sessionNotice = sessionChangedMessage;
  await openConnection(next, settings.categoryCache, settings.lastCategory, settings);
  if (!previous) status('已同步网站登录状态，可以直接收藏当前网页。');
}
chrome.runtime.onMessage?.addListener(message => {
  if (message?.type === 'session-updated') syncFromStorage().catch(fail);
});
async function init() {
  // Keep the access token unavailable to content scripts.
  await chrome.storage.local.setAccessLevel({ accessLevel: 'TRUSTED_CONTEXTS' });
  const settings = await chrome.storage.local.get(['connection', 'site', 'startupUrl', 'floatingEnabled', 'categoryCache', 'lastCategory', 'linkIndex', 'recentSaves', 'theme', 'openOnStartup', 'openOnNewTab', 'showSavedBadge', 'draftToken']);
  // Unvalidated tokens are no longer persisted; drop the value older versions saved.
  if (settings.draftToken !== undefined) chrome.storage.local.remove(['draftToken']).catch(() => {});
  const theme = resolveTheme(settings.theme);
  applyTheme(theme);
  $('theme').value = theme;
  $('openOnStartup').checked = settings.openOnStartup === true;
  $('openOnNewTab').checked = settings.openOnNewTab !== false;
  $('startupAddress').textContent = settings.connection?.site ? `导航地址：${settings.connection.site}` : '连接导航站点后自动使用该地址。';
  $('floating').checked = settings.floatingEnabled === true;
  $('savedBadge').checked = settings.showSavedBadge === true;
  $('site').value = settings.connection?.site || settings.site || '';
  syncNewTabThemeHint(theme);
  const tab = await collectedTab();
  if (tab?.url && /^https?:\/\//i.test(tab.url)) {
    sourcePageUrl = new URL(tab.url).href;
    sourcePageIcon = tab.favIconUrl && /^https?:\/\//i.test(tab.favIconUrl) && tab.favIconUrl.length <= 1024
      ? tab.favIconUrl : null;
    $('url').value = tab.url;
    $('title').value = (tab.title || tab.url).slice(0, 120);
    updateDuplicate();
  }
  const saved = normalizeConnection(settings.connection);
  if (saved) {
    await openConnection(saved, settings.categoryCache, settings.lastCategory, settings);
    const expires = Date.parse(saved.expiresAtUtc ?? '');
    // Proactive renewal runs in the background; the popup follows through the session-updated broadcast.
    if (saved.authMode === 'session' && Number.isFinite(expires) && expires - Date.now() < 7 * 86400000)
      chrome.runtime.sendMessage({ type: 'session-sync' }).catch(() => {});
  } else {
    showConnection();
    status('连接你的 NestHub，即可收藏当前网页。');
    await autoConnect(tab);
  }
}
init().catch(fail);

if (new URL(location.href).searchParams.get('embedded') === '1') {
  document.documentElement.classList.add('embedded');
  const close = document.createElement('button'); close.type = 'button'; close.className = 'embedded-close'; close.textContent = '×'; close.setAttribute('aria-label', '关闭收藏面板');
  const closePanel = () => chrome.runtime.sendMessage({ type: 'floating-close' }).catch(() => {});
  close.addEventListener('click', closePanel);
  // Escape inside the embedded page closes the drawer; the host page restores focus to its button.
  document.addEventListener('keydown', event => { if (event.key === 'Escape' && !event.isComposing) closePanel(); });
  document.body.prepend(close);
}
