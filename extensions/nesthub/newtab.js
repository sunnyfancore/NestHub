/**
 * NestHub New Tab entry (chrome_url_overrides.newtab).
 * - localStorage holds ONLY the non-secret theme slug for immediate zero-flash boot background paint.
 * - chrome.storage.local is ALWAYS the single source of truth for redirect state and destination URL,
 *   so background site switches, disconnects, or settings rollbacks can never leave stale redirects.
 */
(() => {
  const themeHintKey = 'nesthub.newtab.theme';
  const legacyMirrorKey = 'nesthub.newtab';
  const themeNames = new Set([
    'default2', 'ocean', 'neon', 'paper', 'sakura', 'lime',
    'blackgold', 'liquid', 'directory', 'workspace', 'launchpad', 'sunset'
  ]);
  const themeAliases = { coral: 'default2', nord: 'ocean', glass: 'liquid', midnight: 'blackgold' };

  function resolveTheme(value) {
    const name = themeAliases[value] || value;
    return themeNames.has(name) ? name : 'default2';
  }

  /**
   * Normalizes a navigation address to its root origin (`https://host/` or loopback `http://localhost/`).
   * Rejects credentials, remote plaintext HTTP, non-http(s) schemes, paths, queries and hashes so redirects
   * can never self-loop or leak sensitive URL parameters.
   */
  function safeNavigationUrl(raw) {
    if (typeof raw !== 'string' || !raw.trim()) return null;
    let parsed;
    try { parsed = new URL(raw.trim()); } catch { return null; }
    if (!['http:', 'https:'].includes(parsed.protocol) || parsed.username || parsed.password) return null;
    if (parsed.protocol === 'http:' && !['localhost', '127.0.0.1', '[::1]'].includes(parsed.hostname)) return null;
    return `${parsed.origin}/`;
  }

  function applyTheme(theme) {
    document.documentElement.dataset.theme = resolveTheme(theme);
  }

  function readThemeHint() {
    try {
      // Drop any legacy URL-bearing mirror from earlier local builds.
      if (localStorage.getItem(legacyMirrorKey) !== null) localStorage.removeItem(legacyMirrorKey);
      return resolveTheme(localStorage.getItem(themeHintKey));
    } catch {
      return 'default2';
    }
  }

  function writeThemeHint(theme) {
    try {
      localStorage.setItem(themeHintKey, resolveTheme(theme));
    } catch { /* Restricted storage must never block navigation. */ }
  }

  // Paint the matched theme background synchronously before CSS applies.
  applyTheme(readThemeHint());

  function updateClock() {
    const clockEl = document.getElementById('clock');
    const dateEl = document.getElementById('date');
    if (!clockEl || !dateEl) return;
    const now = new Date();
    const pad = n => String(n).padStart(2, '0');
    clockEl.textContent = `${pad(now.getHours())}:${pad(now.getMinutes())}`;
    const weekdays = ['星期日', '星期一', '星期二', '星期三', '星期四', '星期五', '星期六'];
    dateEl.textContent = `${now.getMonth() + 1}月${now.getDate()}日 ${weekdays[now.getDay()]}`;
  }

  function renderFallback(state) {
    const show = () => {
      document.documentElement.dataset.state = 'ready';
      updateClock();
      setInterval(updateClock, 15000);

      const heading = document.getElementById('heading');
      const hint = document.getElementById('hint');
      const actions = document.getElementById('actions');
      const openSite = document.getElementById('openSite');
      const enableBtn = document.getElementById('enableRedirect');

      if (state.disconnected) {
        if (heading) heading.textContent = '已断开 NestHub 连接';
        if (hint) hint.textContent = state.url
          ? `已暂停自动打开 ${state.url}。点击扩展图标重新连接后将自动恢复。`
          : '点击浏览器右上角的 NestHub 扩展图标重新连接。';
        if (openSite && state.url) {
          openSite.href = state.url;
          openSite.textContent = '打开导航站点';
          openSite.hidden = false;
        }
        if (actions) actions.hidden = !state.url;
      } else if (state.url) {
        if (heading) heading.textContent = '已暂停自动打开 NestHub 导航';
        if (hint) hint.textContent = `当前已连接站点：${state.url}`;
        if (openSite) {
          openSite.href = state.url;
          openSite.textContent = '前往我的导航';
          openSite.hidden = false;
        }
        if (enableBtn) {
          enableBtn.hidden = false;
          enableBtn.addEventListener('click', async () => {
            enableBtn.disabled = true;
            hint?.classList.remove('is-error');
            try {
              // Always re-read authoritative storage so an older open tab never overwrites a newer site.
              const latest = await chrome.storage.local.get(['connection', 'site', 'startupUrl', 'autoConnectPaused']);
              const target = safeNavigationUrl(latest.connection?.site || latest.site || latest.startupUrl);
              if (!target || (latest.autoConnectPaused === true && !latest.connection)) {
                throw new Error('当前站点连接已变更或已断开，请点击扩展图标重新连接。');
              }
              await chrome.storage.local.set({ openOnNewTab: true });
              window.location.replace(target);
            } catch (error) {
              enableBtn.disabled = false;
              if (hint) {
                hint.textContent = error?.message || '恢复自动打开失败，请在扩展设置中重试。';
                hint.classList.add('is-error');
              }
            }
          });
        }
        if (actions) actions.hidden = false;
      } else {
        if (heading) heading.textContent = '尚未连接 NestHub 导航站点';
        if (hint) hint.textContent = '点击浏览器右上角的 NestHub 扩展图标完成连接后，新标签页将自动直达你的导航页。';
        if (actions) actions.hidden = true;
      }
    };

    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', show, { once: true });
    else show();
  }

  // Always read authoritative state from chrome.storage.local (~1-3ms in-process, zero SW wake-up).
  chrome.storage.local.get(['connection', 'site', 'startupUrl', 'openOnNewTab', 'autoConnectPaused', 'theme']).then(settings => {
    const theme = resolveTheme(settings.theme);
    applyTheme(theme);
    writeThemeHint(theme);
    const disconnected = settings.autoConnectPaused === true && !settings.connection;
    const url = safeNavigationUrl(settings.connection?.site || settings.site || settings.startupUrl);
    const openOnNewTab = settings.openOnNewTab !== false;
    if (!disconnected && openOnNewTab && url) {
      window.location.replace(url);
      return;
    }
    renderFallback({ openOnNewTab, url, theme, disconnected });
  }).catch(() => {
    renderFallback({ openOnNewTab: false, url: null, theme: readThemeHint(), disconnected: false });
  });
})();
