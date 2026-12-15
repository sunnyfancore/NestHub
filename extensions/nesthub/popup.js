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
let sourcePageTitle = '';
let sourcePageIcon = null;
let targetTenantId = null;
let savedUrl = null;
let editingLinkId = null;
let editingOriginalUrl = null;
let editingPreviousCategoryId = null;
let connecting = false;
let saving = false;
let switchingProfile = false;
let flushingPending = false;
let categoryRequest = 0;
let profileOpSeq = 0;
let pendingQueueLock = Promise.resolve();
let sessionNotice = '';
/** Normalized URL -> category name of links already in the current space (portal snapshot plus recent saves). */
const knownLinks = new Map();
/** Normalized URL -> editable metadata ({ id, categoryId, categoryName, title, description, tags, isPinned }). */
const knownLinkMeta = new Map();
/** Category id -> plain name of the rendered category options. */
const categoryNames = new Map();
const maxIndexedLinks = 3000;
const maxRecentSaves = 30;
const maxPendingSaves = 20;
const maxSiteProfiles = 6;
const makeIdempotencyKey = () => (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
  ? crypto.randomUUID() : `nh-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`);
const isTransientFailure = error => error?.name === 'TimeoutError'
  || error?.message === 'Failed to fetch'
  || error?.retryable === true
  || error?.status === 408
  || error?.status === 429
  || (typeof error?.status === 'number' && error.status >= 500);
const isPermanentClientError = error => typeof error?.status === 'number'
  && error.status >= 400 && error.status < 500
  && error.status !== 401 && error.status !== 408 && error.status !== 429;
const profileKeyOf = item => `${item.site}\0${item.tenantId || ''}`;
const pendingQueueKey = selected => `${selected.site}\n${selected.tenantId || ''}\n${selected.sessionVersion}`;
const withPendingQueueLock = fn => {
  const run = pendingQueueLock.then(fn, fn);
  pendingQueueLock = run.catch(() => {});
  return run;
};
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
    const entry = { t: typeof link.title === 'string' ? link.title.slice(0, 120) : '', u: url, c: name };
    if (typeof link.id === 'string' && link.id) entry.id = link.id;
    if (typeof link.categoryId === 'string' && link.categoryId) entry.cid = link.categoryId;
    if (typeof link.description === 'string' && link.description) entry.d = link.description.slice(0, 500);
    if (typeof link.tags === 'string' && link.tags) entry.tags = link.tags.slice(0, 255);
    if (link.isPinned === true) entry.pin = true;
    entries.push(entry);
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
  knownLinkMeta.clear();
  if (indexMatches(linkIndex, selected)) {
    if (linkIndex.links && typeof linkIndex.links === 'object') {
      for (const [url, name] of Object.entries(linkIndex.links)) if (typeof name === 'string') knownLinks.set(url, name);
    }
    if (Array.isArray(linkIndex.entries)) {
      for (const item of linkIndex.entries) {
        if (typeof item?.u === 'string' && typeof item?.id === 'string' && item.id) {
          knownLinkMeta.set(item.u, {
            id: item.id,
            categoryId: typeof item.cid === 'string' ? item.cid : '',
            categoryName: typeof item.c === 'string' ? item.c : '',
            title: typeof item.t === 'string' ? item.t : '',
            description: typeof item.d === 'string' ? item.d : '',
            tags: typeof item.tags === 'string' ? item.tags : '',
            isPinned: item.pin === true
          });
        }
      }
    }
  }
  if (indexMatches(recentSaves, selected) && Array.isArray(recentSaves.items))
    for (const item of recentSaves.items) if (typeof item?.url === 'string' && typeof item.categoryName === 'string') knownLinks.set(item.url, item.categoryName);
  updateDuplicate();
}
function setEditMode(meta, restoreForm = false) {
  const wasEditing = Boolean(editingLinkId);
  if (meta && !wasEditing) editingPreviousCategoryId = $('category').value || null;
  editingLinkId = meta?.id || null;
  editingOriginalUrl = meta ? normalizeLinkUrl($('url').value) : null;
  const saveLabel = $('saveLabel');
  if (saveLabel) saveLabel.textContent = editingLinkId ? '更新已有收藏' : '添加到 NestHub';
  if ($('cancelEdit')) $('cancelEdit').hidden = !editingLinkId;
  if (meta) {
    if (meta.title) $('title').value = meta.title;
    if (meta.categoryId && [...$('category').options].some(option => option.value === meta.categoryId)) $('category').value = meta.categoryId;
    $('description').value = meta.description || '';
    $('tags').value = meta.tags || '';
    $('pinned').checked = Boolean(meta.isPinned);
    status('已载入已有收藏，修改后点击「更新已有收藏」保存。');
  } else if (restoreForm) {
    if (sourcePageUrl) $('url').value = sourcePageUrl;
    if (sourcePageTitle) $('title').value = sourcePageTitle;
    if (editingPreviousCategoryId && [...$('category').options].some(option => option.value === editingPreviousCategoryId)) {
      $('category').value = editingPreviousCategoryId;
    }
    editingPreviousCategoryId = null;
    $('description').value = '';
    $('tags').value = '';
    $('pinned').checked = false;
    status('已取消编辑，恢复为新增收藏。');
  } else {
    editingPreviousCategoryId = null;
  }
  updateDuplicate();
}
/** Shows a calm "already saved" badge while #url matches a known link of the connected space. */
function updateDuplicate() {
  const url = connection && targetTenantId ? normalizeLinkUrl($('url').value) : null;
  const category = url ? knownLinks.get(url) : undefined;
  const meta = url ? knownLinkMeta.get(url) : undefined;
  const badge = $('duplicate');
  badge.hidden = category === undefined;
  badge.textContent = category === undefined ? '' : category ? `已收藏至「${category}」` : '已收藏过此网址';
  badge.title = category === undefined ? '' : `${badge.textContent}，仍可再次保存一份。`;
  // Keep editingLinkId pinned during URL edits so users can update a bookmark's URL without silently turning PUT into POST.
  if ($('editExisting')) $('editExisting').hidden = !meta || Boolean(editingLinkId);
  if ($('cancelEdit')) $('cancelEdit').hidden = !editingLinkId;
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
  ++batchOpSeq;
  connection = null;
  targetTenantId = null;
  savedUrl = null;
  editingLinkId = null;
  editingOriginalUrl = null;
  editingPreviousCategoryId = null;
  knownLinks.clear();
  knownLinkMeta.clear();
  if ($('saveLabel')) $('saveLabel').textContent = '添加到 NestHub';
  if ($('pendingBox')) $('pendingBox').hidden = true;
  $('save').disabled = true;
  $('token').value = '';
  showConnection();
}
async function disconnect() {
  const active = connection;
  const opSeq = ++profileOpSeq;
  resetConnectionView();
  const { connection: stored, siteProfiles } = await chrome.storage.local.get(['connection', 'siteProfiles']);
  const keysToRemove = new Set();
  if (active) keysToRemove.add(profileKeyOf(active));
  const storedConn = normalizeConnection(stored);
  if (storedConn) keysToRemove.add(profileKeyOf(storedConn));
  // Remove active profile credentials so disconnect never leaves the active token behind in siteProfiles.
  if (opSeq === profileOpSeq && Array.isArray(siteProfiles) && keysToRemove.size) {
    const remaining = siteProfiles.filter(p => p && typeof p.site === 'string' && validToken(p.token) && !keysToRemove.has(profileKeyOf(p)));
    if (remaining.length) await chrome.storage.local.set({ siteProfiles: remaining });
    else await chrome.storage.local.remove(['siteProfiles']);
    renderSiteProfiles(remaining);
  }
  await migrateLegacyPendingSaves();
  if (active) await clearPendingQueueFor(active);
  else if (storedConn) await clearPendingQueueFor(storedConn);
  // An explicit disconnect pauses automatic reconnection until the user connects again.
  await chrome.storage.local.set({ autoConnectPaused: true });
  await chrome.storage.local.remove(['connection', 'categoryCache', 'lastCategory', 'email', 'draftToken', 'linkIndex', 'recentSaves']);
  resetConnectionView();
}
async function request(path, body, method, selected, extraHeaders = {}) {
  const response = await fetch(`${selected.site}/api/${path}`, {
    method,
    headers: { 'Content-Type': 'application/json', ...(selected.token ? { Authorization: `Bearer ${selected.token}` } : {}), ...extraHeaders },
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
      throw Object.assign(new Error('登录状态或 API 令牌无效或已过期，请在 NestHub 网站重新登录，或重新填写令牌。'), { status: 401 });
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
async function api(path, body, method = body === undefined ? 'GET' : 'POST', selected = connection, extraHeaders = {}) {
  if (!selected?.site) throw new Error('请先连接导航站点。');
  let result = await request(path, body, method, selected, extraHeaders);
  if (lostSession(path, result)) {
    const authStatus = result.response.status === 401 ? 401 : 401;
    if (selected.candidate) throw Object.assign(new Error('令牌无效或已过期，请确认站点与令牌是否匹配。'), { status: authStatus });
    const recovered = await recoverSession(selected);
    if (!sameSession(selected, recovered) && method !== 'GET') throw Object.assign(new Error(sessionChangedMessage), { sessionChanged: true, status: authStatus });
    result = await request(path, body, method, recovered, extraHeaders);
    if (lostSession(path, result)) throw Object.assign(new Error('登录状态已失效，请重新连接 NestHub。'), { status: result.response.status === 401 ? 401 : 401 });
  }
  const { response, data } = result;
  if (response.status === 404 && path === 'site/theme') throw Object.assign(new Error('当前网站版本尚不支持主题同步，请更新网站后重试。'), { status: 404 });
  if (!response.ok) throw Object.assign(
    new Error(data?.message || Object.values(data?.errors || {}).flat().join('；') || `请求失败（${response.status}）`),
    { status: response.status }
  );
  return data;
}

// ── v1.9.0: Offline pending queue (session-isolated & lock-serialized) & multi-site profile switcher ──
function sanitizePendingItems(items) {
  return Array.isArray(items)
    ? items.filter(item => item && typeof item.idempotencyKey === 'string' && item.idempotencyKey.length >= 8 && item.payload && typeof item.payload.url === 'string')
    : [];
}
async function loadPendingQueuesMap() {
  const { pendingQueues, pendingSaves } = await chrome.storage.local.get(['pendingQueues', 'pendingSaves']);
  const queues = pendingQueues && typeof pendingQueues === 'object' && !Array.isArray(pendingQueues) ? { ...pendingQueues } : {};
  // Migrate any legacy v1.9.0-pre single-key `pendingSaves` into the session-isolated `pendingQueues` map without dropping items.
  if (pendingSaves && typeof pendingSaves.site === 'string' && Array.isArray(pendingSaves.items)) {
    const legacyItems = sanitizePendingItems(pendingSaves.items);
    if (legacyItems.length) {
      const legacyKey = pendingQueueKey({
        site: pendingSaves.site,
        tenantId: typeof pendingSaves.tenantId === 'string' ? pendingSaves.tenantId : null,
        sessionVersion: Number.isInteger(pendingSaves.sessionVersion) && pendingSaves.sessionVersion > 0 ? pendingSaves.sessionVersion : 1
      });
      const current = sanitizePendingItems(queues[legacyKey]);
      const seen = new Set(current.map(item => item.idempotencyKey));
      const merged = [...current];
      for (const item of legacyItems) {
        if (!seen.has(item.idempotencyKey)) {
          seen.add(item.idempotencyKey);
          merged.push({ ...item, migrated: true });
        }
      }
      // Preserve every migrated legacy item losslessly even when the new queue is already at capacity.
      queues[legacyKey] = merged;
    }
  }
  return queues;
}
async function migrateLegacyPendingSaves() {
  await withPendingQueueLock(async () => {
    const { pendingSaves } = await chrome.storage.local.get('pendingSaves');
    if (pendingSaves === undefined) return;
    const queues = await loadPendingQueuesMap();
    await persistPendingQueuesMap(queues);
  });
}
async function persistPendingQueuesMap(queues) {
  const keys = Object.keys(queues);
  if (!keys.length) {
    await chrome.storage.local.remove(['pendingQueues', 'pendingSaves']);
    return;
  }
  // Keep total stored session queues bounded.
  if (keys.length > maxSiteProfiles * 2) {
    for (const staleKey of keys.slice(0, keys.length - maxSiteProfiles * 2)) delete queues[staleKey];
  }
  await chrome.storage.local.set({ pendingQueues: queues });
  // Remove legacy key only after migrated queues have been safely persisted to pendingQueues.
  await chrome.storage.local.remove(['pendingSaves']);
}
async function readPendingQueue(selected = connection) {
  if (!selected) return [];
  const queues = await loadPendingQueuesMap();
  return sanitizePendingItems(queues[pendingQueueKey(selected)]);
}
async function clearPendingQueueFor(selected) {
  if (!selected) return;
  await withPendingQueueLock(async () => {
    const queues = await loadPendingQueuesMap();
    const key = pendingQueueKey(selected);
    if (Object.hasOwn(queues, key)) {
      delete queues[key];
      await persistPendingQueuesMap(queues);
    }
    if (connection && sameSession(connection, selected)) renderPendingQueue([]);
  });
}
function renderPendingQueue(items) {
  const box = $('pendingBox');
  if (!box) return;
  box.hidden = !items.length || !connection;
  if ($('pendingLabel')) $('pendingLabel').textContent = `待同步离线收藏（${items.length} 条）`;
}
async function enqueuePendingSave(selected, targetTenant, payload, categoryName, idempotencyKey) {
  return withPendingQueueLock(async () => {
    // Re-verify active session under lock so a late failure never writes into a switched or disconnected session.
    if (!selected || !connection || !sameSession(connection, selected)) return false;
    const key = pendingQueueKey(selected);
    const queues = await loadPendingQueuesMap();
    const all = sanitizePendingItems(queues[key]);
    const nextItem = {
      idempotencyKey: idempotencyKey || makeIdempotencyKey(),
      targetTenant,
      payload,
      categoryName,
      createdAt: Date.now()
    };
    // Deduplicate and cap only non-migrated items; keep all migrated legacy items untouched until synced.
    const fresh = [nextItem, ...all.filter(item => !item.migrated && item.payload.url !== payload.url)].slice(0, maxPendingSaves);
    const migrated = all.filter(item => item.migrated);
    const bounded = [...fresh, ...migrated];
    queues[key] = bounded;
    await persistPendingQueuesMap(queues);
    renderPendingQueue(bounded);
    return true;
  });
}
async function flushPendingQueue(manual = false) {
  // Set guard synchronously BEFORE any await to eliminate concurrent flush entry windows.
  if (flushingPending || !connection?.token) return 0;
  flushingPending = true;
  const selected = connection;
  const key = pendingQueueKey(selected);
  let synced = 0;
  let droppedPermanent = 0;
  const resolvedKeys = new Set();
  try {
    const snapshot = await withPendingQueueLock(async () => {
      if (!connection || !sameSession(connection, selected)) return [];
      const items = await readPendingQueue(selected);
      renderPendingQueue(items);
      return items;
    });
    if (!snapshot.length) return 0;
    for (const item of snapshot) {
      if (!connection || !sameSession(connection, selected)) break;
      try {
        await api(`links?targetTenantId=${encodeURIComponent(item.targetTenant || selected.tenantId)}`, item.payload, 'POST', selected, { 'X-Idempotency-Key': item.idempotencyKey });
        resolvedKeys.add(item.idempotencyKey);
        synced += 1;
        try { await rememberSave(selected, item.payload.url, item.categoryName || '', item.payload.title || ''); } catch { /* best effort */ }
      } catch (error) {
        if (isPermanentClientError(error)) {
          resolvedKeys.add(item.idempotencyKey);
          droppedPermanent += 1;
        }
        // Transient failures (network/timeout/429/5xx) and auth interruptions remain queued for retry.
      }
    }
    const remaining = await withPendingQueueLock(async () => {
      const queues = await loadPendingQueuesMap();
      const latest = sanitizePendingItems(queues[key]);
      const next = latest.filter(item => !resolvedKeys.has(item.idempotencyKey));
      if (next.length) queues[key] = next;
      else delete queues[key];
      await persistPendingQueuesMap(queues);
      if (connection && sameSession(connection, selected)) renderPendingQueue(next);
      return next;
    });
    if (synced > 0) {
      chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
      if (manual) {
        const extra = [
          droppedPermanent ? `已跳过 ${droppedPermanent} 条无效记录` : '',
          remaining.length ? `剩余 ${remaining.length} 条待重试` : ''
        ].filter(Boolean).join('，');
        status(`已同步 ${synced} 条离线收藏${extra ? `，${extra}` : ''}。`);
      }
    } else if (manual && droppedPermanent > 0) {
      status(`已清理 ${droppedPermanent} 条无法重试的无效离线收藏${remaining.length ? `，剩余 ${remaining.length} 条待重试` : ''}。`, remaining.length > 0);
    } else if (manual && remaining.length) {
      status('离线收藏重试失败，请检查网络连接后再试。', true);
    }
    return synced;
  } finally {
    flushingPending = false;
  }
}

async function saveSiteProfile(selected, tenantName) {
  if (!selected?.site || !selected?.token) return;
  const opSeq = ++profileOpSeq;
  const { siteProfiles } = await chrome.storage.local.get('siteProfiles');
  // Prevent a late async save from resurrecting credentials after disconnect/remove/switch.
  if (opSeq !== profileOpSeq || !connection || !sameSession(connection, selected)) return;
  const existing = Array.isArray(siteProfiles) ? siteProfiles.filter(p => p && typeof p.site === 'string' && validToken(p.token)) : [];
  const next = [{
    site: selected.site,
    tenantId: selected.tenantId || null,
    tenantName: typeof tenantName === 'string' && tenantName ? tenantName : selected.site,
    token: selected.token,
    authMode: selected.authMode,
    source: selected.source,
    expiresAtUtc: selected.expiresAtUtc || null
  }, ...existing.filter(p => profileKeyOf(p) !== profileKeyOf(selected))].slice(0, maxSiteProfiles);
  await chrome.storage.local.set({ siteProfiles: next });
  renderSiteProfiles(next);
}
function renderSiteProfiles(profiles) {
  const section = $('profilesSection');
  const select = $('profileSelect');
  if (!section || !select) return;
  const list = Array.isArray(profiles) ? profiles.filter(p => p && typeof p.site === 'string' && validToken(p.token)) : [];
  section.hidden = list.length < 2;
  select.replaceChildren();
  for (const profile of list) {
    const option = document.createElement('option');
    option.value = profileKeyOf(profile);
    const active = connection && profileKeyOf(connection) === profileKeyOf(profile);
    option.textContent = `${profile.tenantName || profile.site} (${new URL(profile.site).host})${active ? ' · 当前' : ''}`;
    select.append(option);
  }
}
async function switchSiteProfile(key) {
  if (switchingProfile) return;
  switchingProfile = true;
  const opSeq = ++profileOpSeq;
  ++batchOpSeq;
  if ($('switchProfile')) $('switchProfile').disabled = true;
  $('save').disabled = true;
  try {
    const { siteProfiles } = await chrome.storage.local.get(['siteProfiles']);
    const list = Array.isArray(siteProfiles) ? siteProfiles : [];
    const target = list.find(p => profileKeyOf(p) === key);
    if (!target || !validToken(target.token)) return;
    const site = normalizeSite(target.site);
    const originPattern = `${site.origin}/*`;
    const hasPermission = typeof chrome.permissions?.contains === 'function'
      ? await chrome.permissions.contains({ origins: [originPattern] })
      : true;
    if (opSeq !== profileOpSeq) return;
    if (!hasPermission && !await chrome.permissions.request({ origins: [originPattern] })) {
      throw new Error('需要允许访问目标 NestHub 站点才能切换，已保留当前连接。');
    }
    if (opSeq !== profileOpSeq) return;
    // Validate the target site & token BEFORE mutating any persisted connection or active UI state.
    const portal = await api('portal?publicView=false', undefined, 'GET', { site: site.origin, token: target.token, candidate: true });
    if (opSeq !== profileOpSeq) return;
    if (!portal?.isAuthenticated || !portal.canEdit || !validCategories(portal.editor?.categoryOptions) || !portal.tenant?.id) {
      throw new Error('目标站点令牌已失效或无编辑权限，已保留当前连接。');
    }
    // Re-check persisted profiles & sequence right before commit so concurrent disconnect/remove can never be resurrected.
    const { siteProfiles: latestProfiles, connection: latestStored } = await chrome.storage.local.get(['siteProfiles', 'connection']);
    if (opSeq !== profileOpSeq) return;
    const latestList = Array.isArray(latestProfiles) ? latestProfiles : [];
    const stillExists = latestList.some(p => profileKeyOf(p) === key && p.token === target.token);
    if (!stillExists) return;
    const next = normalizeConnection({
      ...target,
      site: site.origin,
      tenantId: portal.tenant.id,
      sessionVersion: (normalizeConnection(latestStored)?.sessionVersion || 0) + 1
    });
    if (!next) return;
    const linkIndex = { ...sessionIdentity(next), ...portalLinkIndex(portal) };
    await chrome.storage.local.set({
      connection: next,
      site: next.site,
      startupUrl: `${next.site}/`,
      categoryCache: categoryCacheFor(next, portal),
      linkIndex
    });
    await chrome.storage.local.remove(['lastCategory', 'recentSaves', 'autoConnectPaused']);
    ++categoryRequest;
    connection = next;
    savedUrl = null;
    editingLinkId = null;
    editingOriginalUrl = null;
    editingPreviousCategoryId = null;
    $('site').value = next.site;
    $('startupAddress').textContent = `导航地址：${next.site}`;
    renderCategories(portal);
    loadKnownLinks(next, linkIndex, null);
    renderSiteProfiles(latestList);
    renderPendingQueue(await readPendingQueue(next));
    flushPendingQueue(false).catch(() => {});
    status(`已切换到「${portal.tenant.name || target.tenantName || next.site}」。`);
  } finally {
    switchingProfile = false;
    if ($('switchProfile')) $('switchProfile').disabled = false;
    $('save').disabled = saving || !connection || !targetTenantId || !$('category').options.length;
  }
}
async function removeSiteProfile(key) {
  const isActive = Boolean(connection && profileKeyOf(connection) === key);
  const opSeq = ++profileOpSeq;
  if (isActive) ++batchOpSeq;
  const { siteProfiles } = await chrome.storage.local.get('siteProfiles');
  if (opSeq !== profileOpSeq) return;
  const list = Array.isArray(siteProfiles) ? siteProfiles : [];
  const remaining = list.filter(p => profileKeyOf(p) !== key);
  if (remaining.length) await chrome.storage.local.set({ siteProfiles: remaining });
  else await chrome.storage.local.remove(['siteProfiles']);
  renderSiteProfiles(remaining);
  if (isActive) {
    await disconnect();
    status('已移除当前站点并断开连接，已清除本地令牌。');
  } else {
    status('已从保存站点列表移除。');
  }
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
  $('save').disabled = saving || switchingProfile || !$('category').options.length;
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
    if (request === categoryRequest) $('save').disabled = saving || switchingProfile || !connection || !targetTenantId || !$('category').options.length;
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
  await migrateLegacyPendingSaves().catch(() => {});
  ++categoryRequest;
  ++profileOpSeq;
  ++batchOpSeq;
  connection = candidate;
  renderCategories(portal);
  loadKnownLinks(candidate, linkIndex, null);
  saveSiteProfile(candidate, portal.tenant.name).catch(() => {});
  renderPendingQueue([]);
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
  if (saving || switchingProfile) return;
  saving = true;
  $('save').disabled = true;
  let queuedPayload = null;
  const activeConnection = connection;
  const activeTenantId = targetTenantId;
  try {
    if (!activeConnection?.token || !activeTenantId || !$('category').value) throw new Error('请先连接站点并选择分类。');
    const url = new URL($('url').value.trim());
    const title = $('title').value.trim();
    if (!['http:', 'https:'].includes(url.protocol)) throw new Error('只能收藏 HTTP 或 HTTPS 网页。');
    if (!title) throw new Error('请填写标题。');
    const categoryId = $('category').value;
    const payload = {
      categoryId, title, url: url.href,
      iconUrl: url.href === sourcePageUrl ? sourcePageIcon : null,
      description: $('description').value.trim(), tags: $('tags').value.trim(), isPinned: $('pinned').checked
    };
    if (editingLinkId) {
      await api(`links/${encodeURIComponent(editingLinkId)}?targetTenantId=${encodeURIComponent(activeTenantId)}`, payload, 'PUT');
      const updatedId = editingLinkId;
      if (editingOriginalUrl && editingOriginalUrl !== url.href) {
        knownLinkMeta.delete(editingOriginalUrl);
        knownLinks.delete(editingOriginalUrl);
      }
      editingLinkId = null;
      editingOriginalUrl = null;
      editingPreviousCategoryId = null;
      if ($('saveLabel')) $('saveLabel').textContent = '添加到 NestHub';
      if ($('cancelEdit')) $('cancelEdit').hidden = true;
      knownLinkMeta.set(url.href, {
        id: updatedId, categoryId, categoryName: categoryNames.get(categoryId) || '',
        title, description: payload.description, tags: payload.tags, isPinned: payload.isPinned
      });
      chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
      try { await rememberSave(activeConnection, url.href, categoryNames.get(categoryId) || '', title); } catch { /* best effort */ }
      status('收藏已更新。');
    } else {
      if (savedUrl === url.href) throw new Error('本次已保存此地址。');
      const idempotencyKey = makeIdempotencyKey();
      queuedPayload = { idempotencyKey, payload, categoryName: categoryNames.get(categoryId) || '' };
      await api(`links?targetTenantId=${encodeURIComponent(activeTenantId)}`, payload, 'POST', activeConnection, { 'X-Idempotency-Key': idempotencyKey });
      savedUrl = url.href;
      // Notification failure must not turn a successful server save into an error.
      chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
      try { await chrome.storage.local.set({ lastCategory: categoryId }); } catch { /* A successful server save must never be reported as failed due to a local preference. */ }
      try { await rememberSave(activeConnection, url.href, categoryNames.get(categoryId) || '', title); } catch { /* The duplicate hint is best effort. */ }
      status('收藏成功，已添加到 NestHub。');
    }
  } catch (error) {
    if (queuedPayload && activeConnection && isTransientFailure(error)) {
      try {
        const queued = await enqueuePendingSave(activeConnection, activeTenantId, queuedPayload.payload, queuedPayload.categoryName, queuedPayload.idempotencyKey);
        if (queued) status('网络不可达，已加入离线待同步队列，恢复网络后将自动重试。', true);
        else fail(error);
      } catch {
        fail(error);
      }
    } else {
      // The bookmark was not saved: show the categories of the new space and let the user confirm again.
      if (error.sessionChanged) { saving = false; await loadCategories().catch(() => {}); }
      fail(error);
    }
  } finally { saving = false; $('save').disabled = switchingProfile || !connection || !targetTenantId || !$('category').options.length; }
});
$('editExisting')?.addEventListener('click', () => {
  const url = normalizeLinkUrl($('url').value);
  const meta = url ? knownLinkMeta.get(url) : null;
  if (meta) setEditMode(meta);
});
$('cancelEdit')?.addEventListener('click', () => setEditMode(null, true));
$('retryPending')?.addEventListener('click', () => flushPendingQueue(true).catch(fail));
$('clearPending')?.addEventListener('click', () => clearPendingQueueFor(connection).catch(fail));
$('switchProfile')?.addEventListener('click', () => {
  const value = $('profileSelect')?.value;
  return value ? switchSiteProfile(value).catch(fail) : undefined;
});
$('removeProfile')?.addEventListener('click', () => {
  const value = $('profileSelect')?.value;
  return value ? removeSiteProfile(value).catch(fail) : undefined;
});

// ── v2.0.0: Batch-collect current window tabs & optional Chrome bookmarks sync ──
let batchBusy = false;
let batchOpSeq = 0;
let chromeBookmarkFolders = [];
const BATCH_CHUNK_SIZE = 100;
const MIRROR_STORAGE_KEY = 'chromeBookmarkMirrors';

function assertBatchContext(opSeq, activeConn, activeTenant) {
  if (opSeq !== batchOpSeq || switchingProfile || !connection || !sameSession(connection, activeConn) || targetTenantId !== activeTenant) {
    throw Object.assign(new Error('当前连接或空间已切换，批量操作已取消。'), { batchCancelled: true });
  }
  return connection;
}
function bookmarkMirrorKey(selected, tenantId) {
  return `${selected.site}|${tenantId}`;
}
async function getBookmarkNode(id) {
  if (!id || typeof chrome.bookmarks?.get !== 'function') return null;
  try {
    const list = await chrome.bookmarks.get(String(id));
    return Array.isArray(list) && list[0] ? list[0] : null;
  } catch {
    return null;
  }
}
async function readBookmarkMirrors() {
  const stored = await chrome.storage.local.get(MIRROR_STORAGE_KEY);
  const raw = stored?.[MIRROR_STORAGE_KEY];
  return raw && typeof raw === 'object' && !Array.isArray(raw) ? { ...raw } : {};
}
async function writeBookmarkMirror(key, record, guard) {
  if (guard) guard();
  const map = await readBookmarkMirrors();
  if (guard) guard();
  map[key] = record;
  await chrome.storage.local.set({ [MIRROR_STORAGE_KEY]: map });
}
async function ensureOptionalPermission(permissionName, denyMessage) {
  const query = { permissions: [permissionName] };
  const has = typeof chrome.permissions?.contains === 'function'
    ? await chrome.permissions.contains(query).catch(() => false)
    : false;
  if (has) return true;
  if (!await chrome.permissions.request(query)) throw new Error(denyMessage);
  return true;
}
async function collectCurrentWindowTabs() {
  if (batchBusy || saving || switchingProfile) return;
  if (!connection?.token || !targetTenantId) throw new Error('请先连接导航站点。');
  const activeConn = connection;
  const activeTenant = targetTenantId;
  const opSeq = ++batchOpSeq;
  batchBusy = true;
  if ($('collectAllTabs')) $('collectAllTabs').disabled = true;
  try {
    await ensureOptionalPermission('tabs', '需要允许标签页权限才能收拢当前窗口的全部网页。');
    assertBatchContext(opSeq, activeConn, activeTenant);
    const tabs = await chrome.tabs.query({ currentWindow: true });
    assertBatchContext(opSeq, activeConn, activeTenant);
    const siteOrigin = activeConn.site;
    const seen = new Set();
    const links = [];
    for (const tab of Array.isArray(tabs) ? tabs : []) {
      const url = normalizeLinkUrl(tab?.url);
      if (!url || seen.has(url)) continue;
      try {
        if (new URL(url).origin === siteOrigin) continue;
      } catch { continue; }
      seen.add(url);
      const iconUrl = tab.favIconUrl && /^https?:\/\//i.test(tab.favIconUrl) && tab.favIconUrl.length <= 1024 ? tab.favIconUrl : null;
      links.push({ title: String(tab.title || url).trim().slice(0, 120) || url, url, iconUrl, description: '', tags: '' });
    }
    if (!links.length) throw new Error('当前窗口没有可收拢的网页标签。');
    const newCategoryName = ($('batchCategoryName')?.value || '').trim().slice(0, 80);
    let categoryId = newCategoryName ? '' : ($('category')?.value || '');
    if (!newCategoryName && !categoryId) throw new Error('请选择目标分类或输入新分组名。');
    let created = 0;
    let skipped = 0;
    let categoryName = newCategoryName || categoryNames.get(categoryId) || '目标分类';
    for (let i = 0; i < links.length; i += BATCH_CHUNK_SIZE) {
      const conn = assertBatchContext(opSeq, activeConn, activeTenant);
      const chunk = links.slice(i, i + BATCH_CHUNK_SIZE);
      const result = await api(
        `admin/links/batch-create?targetTenantId=${encodeURIComponent(activeTenant)}`,
        categoryId ? { categoryId, links: chunk } : { newCategoryName, links: chunk },
        'POST',
        conn
      );
      if (result?.categoryId) categoryId = result.categoryId;
      if (result?.categoryName) categoryName = result.categoryName;
      created += Number(result?.created || 0);
      skipped += Number(result?.skipped || 0);
    }
    assertBatchContext(opSeq, activeConn, activeTenant);
    if ($('batchCategoryName')) $('batchCategoryName').value = '';
    chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
    if (newCategoryName) await loadCategories().catch(() => {});
    status(`已收拢 ${created} 个标签页到「${categoryName}」${skipped ? `，跳过重复 ${skipped} 个` : ''}。`);
  } finally {
    batchBusy = false;
    if ($('collectAllTabs')) $('collectAllTabs').disabled = false;
  }
}
function flattenBookmarkFolders(nodes, prefix = '', out = []) {
  for (const node of Array.isArray(nodes) ? nodes : []) {
    if (!node) continue;
    const title = String(node.title || '').trim();
    const nextPrefix = title ? (prefix ? `${prefix} / ${title}` : title) : prefix;
    if (Array.isArray(node.children)) {
      const links = [];
      for (const child of node.children) {
        const url = normalizeLinkUrl(child?.url);
        if (url) links.push({ title: String(child.title || url).trim().slice(0, 120) || url, url });
      }
      if (links.length) out.push({ id: String(node.id), name: title || '未命名书签夹', path: nextPrefix || '书签栏', links });
      flattenBookmarkFolders(node.children, nextPrefix, out);
    }
  }
  return out;
}
async function loadChromeBookmarkFolders() {
  if (batchBusy || switchingProfile) return;
  if (!connection?.token || !targetTenantId) throw new Error('请先连接导航站点。');
  const activeConn = connection;
  const activeTenant = targetTenantId;
  const opSeq = ++batchOpSeq;
  batchBusy = true;
  if ($('loadChromeBookmarks')) $('loadChromeBookmarks').disabled = true;
  try {
    await ensureOptionalPermission('bookmarks', '需要允许书签权限才能读取 Chrome 书签。');
    assertBatchContext(opSeq, activeConn, activeTenant);
    if (!chrome.bookmarks?.getTree) throw new Error('当前浏览器不支持书签接口。');
    const tree = await chrome.bookmarks.getTree();
    assertBatchContext(opSeq, activeConn, activeTenant);
    chromeBookmarkFolders = flattenBookmarkFolders(tree);
    const select = $('chromeFolderSelect');
    const row = $('chromeFolderRow');
    if (!select || !row) return;
    select.replaceChildren();
    if (!chromeBookmarkFolders.length) {
      row.hidden = true;
      status('未在 Chrome 书签中找到可导入的网页链接。', true);
      return;
    }
    for (const folder of chromeBookmarkFolders) {
      const option = document.createElement('option');
      option.value = folder.id;
      option.textContent = `${folder.path}（${folder.links.length} 条）`;
      select.append(option);
    }
    row.hidden = false;
    status(`已读取 ${chromeBookmarkFolders.length} 个 Chrome 书签夹，选择后点击「导入」。`);
  } finally {
    batchBusy = false;
    if ($('loadChromeBookmarks')) $('loadChromeBookmarks').disabled = false;
  }
}
async function importSelectedChromeFolder() {
  if (batchBusy || saving || switchingProfile) return;
  if (!connection?.token || !targetTenantId) throw new Error('请先连接导航站点。');
  const folderId = $('chromeFolderSelect')?.value;
  const folder = chromeBookmarkFolders.find(f => f.id === folderId);
  if (!folder || !folder.links.length) throw new Error('请先读取并选择一个 Chrome 书签夹。');
  const activeConn = connection;
  const activeTenant = targetTenantId;
  const opSeq = ++batchOpSeq;
  batchBusy = true;
  if ($('importChromeFolder')) $('importChromeFolder').disabled = true;
  try {
    let created = 0;
    let skipped = 0;
    let categoryId = '';
    for (let i = 0; i < folder.links.length; i += BATCH_CHUNK_SIZE) {
      const conn = assertBatchContext(opSeq, activeConn, activeTenant);
      const chunk = folder.links.slice(i, i + BATCH_CHUNK_SIZE);
      const res = await api(
        `admin/links/batch-create?targetTenantId=${encodeURIComponent(activeTenant)}`,
        categoryId ? { categoryId, links: chunk } : { newCategoryName: folder.name.slice(0, 80), links: chunk },
        'POST',
        conn
      );
      if (res?.categoryId) categoryId = res.categoryId;
      created += Number(res?.created || 0);
      skipped += Number(res?.skipped || 0);
    }
    assertBatchContext(opSeq, activeConn, activeTenant);
    chrome.runtime.sendMessage({ type: 'bookmark-saved' }).catch(() => {});
    await loadCategories().catch(() => {});
    status(`已导入「${folder.name}」：新增 ${created} 条，跳过重复 ${skipped} 条。`);
  } finally {
    batchBusy = false;
    if ($('importChromeFolder')) $('importChromeFolder').disabled = false;
  }
}
/**
 * Safely mirrors NestHub bookmarks into a dedicated Chrome bookmark folder tracked strictly by
 * NestHub-created node IDs per site/tenant. Never deletes folders by name and never removes
 * user-added bookmarks or non-empty folders.
 */
async function exportSpaceToChromeBookmarks() {
  if (batchBusy || saving || switchingProfile) return;
  if (!connection?.token || !targetTenantId) throw new Error('请先连接导航站点。');
  const activeConn = connection;
  const activeTenant = targetTenantId;
  const opSeq = ++batchOpSeq;
  batchBusy = true;
  if ($('exportToChromeBookmarks')) $('exportToChromeBookmarks').disabled = true;
  const mirrorKey = bookmarkMirrorKey(activeConn, activeTenant);
  let recordRootId = null;
  let prevFolders = {};
  let prevLinks = {};
  let nextFolders = {};
  let nextLinks = {};
  let createdAnyNode = false;
  try {
    await ensureOptionalPermission('bookmarks', '需要允许书签权限才能镜像到 Chrome 书签。');
    const conn = assertBatchContext(opSeq, activeConn, activeTenant);
    if (!chrome.bookmarks?.getTree || !chrome.bookmarks?.create) throw new Error('当前浏览器不支持书签接口。');
    const portal = await api('portal?publicView=false', undefined, 'GET', conn);
    assertBatchContext(opSeq, activeConn, activeTenant);
    const spaceTitle = `NestHub 导航 · ${(portal?.tenant?.name || '我的空间').slice(0, 40)}`;
    const mirrors = await readBookmarkMirrors();
    assertBatchContext(opSeq, activeConn, activeTenant);
    const existingRecord = mirrors[mirrorKey];
    prevFolders = existingRecord?.folders && typeof existingRecord.folders === 'object' ? { ...existingRecord.folders } : {};
    prevLinks = existingRecord?.links && typeof existingRecord.links === 'object' ? { ...existingRecord.links } : {};
    const existingRoot = existingRecord?.rootId ? await getBookmarkNode(existingRecord.rootId) : null;
    assertBatchContext(opSeq, activeConn, activeTenant);
    if (existingRoot && !existingRoot.url) {
      recordRootId = String(existingRoot.id);
      if (existingRoot.title !== spaceTitle && typeof chrome.bookmarks.update === 'function') {
        await chrome.bookmarks.update(recordRootId, { title: spaceTitle }).catch(() => {});
        assertBatchContext(opSeq, activeConn, activeTenant);
      }
    } else {
      const tree = await chrome.bookmarks.getTree();
      assertBatchContext(opSeq, activeConn, activeTenant);
      const roots = Array.isArray(tree?.[0]?.children) ? tree[0].children : [];
      const hostFolder = roots.find(n => n.id === '2') || roots.find(n => n.id === '1') || roots[0];
      if (!hostFolder?.id) throw new Error('未找到可用的 Chrome 书签根目录。');
      const createdRoot = await chrome.bookmarks.create({ parentId: hostFolder.id, title: spaceTitle });
      recordRootId = String(createdRoot.id);
      createdAnyNode = true;
      prevFolders = {};
      prevLinks = {};
      assertBatchContext(opSeq, activeConn, activeTenant);
    }
    let total = 0;
    const writeCategories = async (categories, parentId, depth = 0) => {
      if (!Array.isArray(categories) || depth > 8) return;
      for (const cat of categories) {
        assertBatchContext(opSeq, activeConn, activeTenant);
        if (!cat?.name) continue;
        const catKey = String(cat.id || `${depth}:${cat.name}`);
        const desiredTitle = String(cat.name).slice(0, 80);
        let folderNode = prevFolders[catKey] ? await getBookmarkNode(prevFolders[catKey]) : null;
        assertBatchContext(opSeq, activeConn, activeTenant);
        if (folderNode && !folderNode.url && String(folderNode.parentId) === String(parentId)) {
          if (folderNode.title !== desiredTitle && typeof chrome.bookmarks.update === 'function') {
            await chrome.bookmarks.update(folderNode.id, { title: desiredTitle }).catch(() => {});
            assertBatchContext(opSeq, activeConn, activeTenant);
          }
        } else {
          folderNode = await chrome.bookmarks.create({ parentId, title: desiredTitle });
          createdAnyNode = true;
          nextFolders[catKey] = String(folderNode.id);
          assertBatchContext(opSeq, activeConn, activeTenant);
        }
        nextFolders[catKey] = String(folderNode.id);
        for (const link of Array.isArray(cat.links) ? cat.links : []) {
          assertBatchContext(opSeq, activeConn, activeTenant);
          const url = normalizeLinkUrl(link?.url);
          if (!url) continue;
          const linkKey = `${catKey}:${link.id || url}`;
          const desiredLinkTitle = String(link.title || url).slice(0, 120);
          let linkNode = prevLinks[linkKey] ? await getBookmarkNode(prevLinks[linkKey]) : null;
          assertBatchContext(opSeq, activeConn, activeTenant);
          if (linkNode && linkNode.url && String(linkNode.parentId) === String(folderNode.id)) {
            if ((linkNode.title !== desiredLinkTitle || linkNode.url !== url) && typeof chrome.bookmarks.update === 'function') {
              await chrome.bookmarks.update(linkNode.id, { title: desiredLinkTitle, url }).catch(() => {});
              assertBatchContext(opSeq, activeConn, activeTenant);
            }
          } else {
            linkNode = await chrome.bookmarks.create({ parentId: folderNode.id, title: desiredLinkTitle, url });
            createdAnyNode = true;
            nextLinks[linkKey] = String(linkNode.id);
            assertBatchContext(opSeq, activeConn, activeTenant);
          }
          nextLinks[linkKey] = String(linkNode.id);
          total += 1;
        }
        await writeCategories(cat.children, String(folderNode.id), depth + 1);
      }
    };
    await writeCategories(portal?.categories, recordRootId, 0);
    assertBatchContext(opSeq, activeConn, activeTenant);
    // Remove only stale NestHub-managed bookmarks; retain any node whose removal fails so next sync retries.
    const retainedLinks = { ...nextLinks };
    const retainedFolders = { ...nextFolders };
    let pruneFailures = 0;
    if (typeof chrome.bookmarks.remove === 'function') {
      for (const [oldKey, oldNodeId] of Object.entries(prevLinks)) {
        if (oldKey in nextLinks) continue;
        assertBatchContext(opSeq, activeConn, activeTenant);
        const node = await getBookmarkNode(oldNodeId);
        assertBatchContext(opSeq, activeConn, activeTenant);
        if (node && node.url) {
          try {
            await chrome.bookmarks.remove(String(node.id));
          } catch {
            retainedLinks[oldKey] = String(oldNodeId);
            pruneFailures += 1;
          }
          assertBatchContext(opSeq, activeConn, activeTenant);
        }
      }
      // Remove stale managed folders only if they are completely empty (preserves any user-added content inside).
      const staleFolders = Object.entries(prevFolders)
        .filter(([oldKey]) => !(oldKey in nextFolders))
        .reverse();
      for (const [oldKey, oldFolderId] of staleFolders) {
        assertBatchContext(opSeq, activeConn, activeTenant);
        const node = await getBookmarkNode(oldFolderId);
        assertBatchContext(opSeq, activeConn, activeTenant);
        if (!node || node.url) continue;
        let children = null;
        if (typeof chrome.bookmarks.getChildren === 'function') {
          try {
            children = await chrome.bookmarks.getChildren(String(node.id));
          } catch {
            children = null;
          }
          assertBatchContext(opSeq, activeConn, activeTenant);
        }
        if (children === null) {
          retainedFolders[oldKey] = String(oldFolderId);
          pruneFailures += 1;
        } else if (children.length > 0) {
          // Non-empty folder (contains user-added bookmarks): preserve folder & retain tracking ID.
          retainedFolders[oldKey] = String(oldFolderId);
        } else {
          try {
            await chrome.bookmarks.remove(String(node.id));
          } catch {
            retainedFolders[oldKey] = String(oldFolderId);
            pruneFailures += 1;
          }
          assertBatchContext(opSeq, activeConn, activeTenant);
        }
      }
    }
    const guardContext = () => assertBatchContext(opSeq, activeConn, activeTenant);
    guardContext();
    await writeBookmarkMirror(mirrorKey, { rootId: recordRootId, folders: retainedFolders, links: retainedLinks }, guardContext);
    createdAnyNode = false;
    if (pruneFailures > 0) {
      status(`已镜像 ${total} 条书签到「${spaceTitle}」，但有 ${pruneFailures} 个旧条目清理失败，已保留跟踪记录将在下次同步重试。`, true);
    } else {
      status(`已镜像 ${total} 条书签到 Chrome 书签「${spaceTitle}」（保留目录内自定义书签）。`);
    }
  } catch (error) {
    // Persist newly created node IDs merged with prior managed IDs only if the original context is still active.
    if (createdAnyNode && recordRootId && !error?.batchCancelled) {
      await writeBookmarkMirror(
        mirrorKey,
        {
          rootId: recordRootId,
          folders: { ...prevFolders, ...nextFolders },
          links: { ...prevLinks, ...nextLinks }
        },
        () => assertBatchContext(opSeq, activeConn, activeTenant)
      ).catch(() => {});
    }
    throw error;
  } finally {
    batchBusy = false;
    if ($('exportToChromeBookmarks')) $('exportToChromeBookmarks').disabled = false;
  }
}
$('collectAllTabs')?.addEventListener('click', () => collectCurrentWindowTabs().catch(fail));
$('loadChromeBookmarks')?.addEventListener('click', () => loadChromeBookmarkFolders().catch(fail));
$('importChromeFolder')?.addEventListener('click', () => importSelectedChromeFolder().catch(fail));
$('exportToChromeBookmarks')?.addEventListener('click', () => exportSpaceToChromeBookmarks().catch(fail));
if (typeof window !== 'undefined') window.addEventListener('online', () => { flushPendingQueue(false).catch(() => {}); });
$('url').addEventListener('input', updateDuplicate);
/** Ctrl/Cmd+Enter submits from any field; plain Enter keeps its default (newline in the description). */
$('saveForm').addEventListener('keydown', event => {
  if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || event.isComposing || event.keyCode === 229) return;
  // Also suppresses the browser's implicit submission so a shortcut never submits twice.
  event.preventDefault();
  if (event.repeat || saving || switchingProfile || $('save').disabled || $('saveForm').hidden) return;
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
  const settings = await chrome.storage.local.get(['connection', 'site', 'startupUrl', 'floatingEnabled', 'categoryCache', 'lastCategory', 'linkIndex', 'recentSaves', 'pendingSaves', 'pendingQueues', 'siteProfiles', 'theme', 'openOnStartup', 'openOnNewTab', 'showSavedBadge', 'draftToken']);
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
    sourcePageTitle = (tab.title || tab.url).slice(0, 120);
    sourcePageIcon = tab.favIconUrl && /^https?:\/\//i.test(tab.favIconUrl) && tab.favIconUrl.length <= 1024
      ? tab.favIconUrl : null;
    $('url').value = tab.url;
    $('title').value = sourcePageTitle;
    updateDuplicate();
  }
  await migrateLegacyPendingSaves().catch(() => {});
  const saved = normalizeConnection(settings.connection);
  if (saved) {
    await openConnection(saved, settings.categoryCache, settings.lastCategory, settings);
    renderSiteProfiles(settings.siteProfiles);
    renderPendingQueue(await readPendingQueue(saved));
    flushPendingQueue(false).catch(() => {});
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
