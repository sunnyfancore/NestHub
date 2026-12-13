(() => {
  if (globalThis.__nesthubFloating) return;
  globalThis.__nesthubFloating = true;
  const size = 36, margin = 14;
  // Mirrors the Portal palettes (src/NestHub.Web/src/styles/tokens/palettes.css): button fill/ink/border,
  // focus ring, drawer canvas and notice colours per theme.
  const themes = {
    default2: { fill: '#4353e8', ink: '#ffffff', edge: '#3644cf', focus: '#4353e8', bg: '#f4f6fa', surface: '#ffffff', text: '#3d4659', line: '#e5eaf2', dark: false },
    ocean: { fill: '#176792', ink: '#ffffff', edge: '#10557a', focus: '#176792', bg: '#eef5fa', surface: '#ffffff', text: '#36536b', line: '#d6e3ee', dark: false },
    neon: { fill: '#15131f', ink: '#5ef2c8', edge: '#5ef2c866', focus: '#5ef2c8', bg: '#0e0d18', surface: '#15131f', text: '#cfc8e6', line: '#2d2844', dark: true },
    paper: { fill: '#8a5a24', ink: '#ffffff', edge: '#714818', focus: '#8a5a24', bg: '#f4efe6', surface: '#fffcf6', text: '#5a4d3e', line: '#e6dccb', dark: false },
    sakura: { fill: '#b5306f', ink: '#ffffff', edge: '#9c2760', focus: '#b5306f', bg: '#fff4f8', surface: '#fffafc', text: '#6b4560', line: '#f0d0df', dark: false },
    lime: { fill: '#c9f36b', ink: '#1f2b14', edge: '#a9d14f', focus: '#3d6619', bg: '#f4f5ef', surface: '#ffffff', text: '#424c3a', line: '#e0e5d6', dark: false },
    blackgold: { fill: '#1b1a18', ink: '#d4b46c', edge: '#d4b46c80', focus: '#d4b46c', bg: '#121212', surface: '#1b1a18', text: '#d2c8b4', line: '#34302a', dark: true },
    liquid: { fill: '#2f6a99', ink: '#ffffff', edge: '#ffffff99', focus: '#2f6a99', bg: '#eaf2f8', surface: '#fbfdff', text: '#3e5a72', line: '#b5cadb', dark: false },
    directory: { fill: '#1a5f8c', ink: '#ffffff', edge: '#144c71', focus: '#1a5f8c', bg: '#f5f8fa', surface: '#ffffff', text: '#3f5666', line: '#dce5eb', dark: false },
    workspace: { fill: '#4b55c4', ink: '#ffffff', edge: '#3c46a6', focus: '#4b55c4', bg: '#f2f4f8', surface: '#ffffff', text: '#414c66', line: '#dfe4ee', dark: false },
    launchpad: { fill: '#3b6a4f', ink: '#ffffff', edge: '#2f5740', focus: '#3b6a4f', bg: '#f7f8f4', surface: '#ffffff', text: '#3f5547', line: '#dfe7df', dark: false },
    sunset: { fill: '#c24523', ink: '#ffffff', edge: '#a63719', focus: '#c24523', bg: '#fdf6f0', surface: '#fffcfa', text: '#5a3c32', line: '#f0dfd2', dark: false }
  };
  const aliases = { coral: 'default2', nord: 'ocean', glass: 'liquid', midnight: 'blackgold' };
  const resolveTheme = value => { const name = aliases[value] || value; return Object.hasOwn(themes, name) ? name : 'default2'; };
  let theme = 'default2';
  let host, panel, collect;
  let position = { side: 'right', ratio: 0.45 };
  let dragged = false;
  const viewport = window.visualViewport;
  const send = message => chrome.runtime.sendMessage(message);
  const remove = () => {
    panel?.remove();
    host?.remove();
    window.removeEventListener('resize', place);
    window.removeEventListener('keydown', onKeydown, true);
    viewport?.removeEventListener('resize', place);
    viewport?.removeEventListener('scroll', place);
    chrome.runtime.onMessage.removeListener(onMessage);
    globalThis.__nesthubFloating = false;
  };
  function bounds() {
    return { width: viewport?.width || window.innerWidth, height: viewport?.height || window.innerHeight,
      x: viewport?.offsetLeft || 0, y: viewport?.offsetTop || 0 };
  }
  function place() {
    if (!host) return;
    const view = bounds();
    const gap = Math.min(margin, Math.max(0, (view.height - size) / 2));
    const travel = Math.max(0, view.height - size - gap * 2);
    host.style.setProperty('top', `${view.y + gap + travel * position.ratio}px`, 'important');
    const left = position.side === 'left' ? 0 : Math.max(0, view.width - size);
    host.style.setProperty('left', `${view.x + left}px`, 'important');
    host.dataset.side = position.side;
    placePanel();
  }
  /** Keeps the open drawer beside the button and inside the visual viewport after resize, zoom or scroll. */
  function placePanel() {
    if (!panel || !host) return;
    const view = bounds(), rect = host.getBoundingClientRect();
    const width = Math.max(0, Math.min(380, view.width - 16)), height = Math.max(0, Math.min(600, view.height - 16));
    const left = position.side === 'right' ? rect.left - width - 8 : rect.right + 8;
    const set = (name, value) => panel.style.setProperty(name, value, 'important');
    set('left', `${view.x + Math.max(8, Math.min(left - view.x, view.width - width - 8))}px`);
    set('top', `${view.y + Math.max(8, Math.min(rect.top - view.y, view.height - height - 8))}px`);
    set('width', `${width}px`);
    set('height', `${height}px`);
  }
  /** Closes the drawer; `restoreFocus` returns keyboard focus to the floating button. */
  function closePanel(restoreFocus = false) {
    if (!panel) return;
    const open = panel;
    panel = null;
    if (open.matches?.(':popover-open')) try { open.hidePopover(); } catch { /* Already closed. */ }
    open.remove();
    if (restoreFocus) collect?.focus({ preventScroll: true });
  }
  function onKeydown(event) {
    if (event.key === 'Escape' && panel && !event.isComposing) { event.preventDefault(); closePanel(true); }
  }
  function applyTheme(value) {
    theme = resolveTheme(value);
    if (host) host.dataset.theme = theme;
    if (panel) panel.style.setProperty('background', themes[theme].bg, 'important');
  }
  function onMessage(message) {
    if (message?.type === 'floating-remove') remove();
    if (message?.type === 'floating-close') closePanel(true);
    if (message?.type === 'floating-theme') applyTheme(message.theme);
  }
  async function mountRoot() {
    if (document.documentElement) return document.documentElement;
    return new Promise(resolve => {
      const observer = new MutationObserver(() => {
        if (document.documentElement) { observer.disconnect(); resolve(document.documentElement); }
      });
      observer.observe(document, { childList: true });
    });
  }
  (async () => {
    const state = await send({ type: 'floating-state' });
    if (!state?.enabled) { globalThis.__nesthubFloating = false; return; }
    if (state.position && ['left', 'right'].includes(state.position.side) && Number.isFinite(state.position.ratio)) {
      position = { side: state.position.side, ratio: Math.min(1, Math.max(0, state.position.ratio)) };
    }
    const root = await mountRoot();
    host = document.createElement('div');
    host.setAttribute('data-nesthub-floating', '');
    applyTheme(state.theme);
    // A top-layer popover escapes page transforms and clipping without blocking the page.
    const topLayer = typeof host.showPopover === 'function';
    if (topLayer) host.setAttribute('popover', 'manual');
    host.style.cssText = `all:initial!important;position:fixed!important;inset:auto!important;margin:0!important;padding:0!important;border:0!important;background:transparent!important;overflow:visible!important;z-index:2147483647!important;width:${size}px!important;height:${size}px!important;display:block!important;transform:none!important;box-sizing:border-box!important;opacity:1!important;visibility:visible!important;pointer-events:auto!important;`;
    const shadow = host.attachShadow({ mode: 'closed' });
    const style = document.createElement('style');
    style.textContent = `
      :host{color-scheme:light;--fab-fill:#4353e8;--fab-ink:#fff;--fab-edge:#3644cf;--fab-focus:#4353e8;--note-bg:#fff;--note-text:#3d4659;--note-line:#e5eaf2}
      :host::backdrop{background:transparent;pointer-events:none}
      ${Object.entries(themes).map(([name, t]) => `:host([data-theme=${name}]){--fab-fill:${t.fill};--fab-ink:${t.ink};--fab-edge:${t.edge};--fab-focus:${t.focus};--note-bg:${t.surface};--note-text:${t.text};--note-line:${t.line};color-scheme:${t.dark ? 'dark' : 'light'}}`).join('\n')}
      *{box-sizing:border-box}section{position:relative;width:36px;height:36px;font:13px "Microsoft YaHei",system-ui,sans-serif}
      button{font:inherit;cursor:pointer;border:0}button:focus-visible{outline:2px solid var(--fab-focus);outline-offset:2px}
      .collect{display:flex;align-items:center;justify-content:center;width:36px;height:36px;padding:0;border:1px solid var(--fab-edge);border-radius:10px;background:var(--fab-fill);color:var(--fab-ink);box-shadow:0 2px 8px rgb(0 0 0 / .14);touch-action:none;user-select:none;transition:box-shadow .16s ease,filter .16s ease}
      :host([data-side=right]) .collect{border-right:0;border-top-right-radius:0;border-bottom-right-radius:0}:host([data-side=left]) .collect{border-left:0;border-top-left-radius:0;border-bottom-left-radius:0}
      .collect svg{width:18px;height:18px;pointer-events:none;transition:transform .16s ease}
      .collect:hover{box-shadow:0 3px 12px rgb(0 0 0 / .2);filter:brightness(1.04)}
      :host([data-side=right]) .collect:hover svg{transform:translateX(-2px)}:host([data-side=left]) .collect:hover svg{transform:translateX(2px)}
      .collect:disabled{cursor:wait;opacity:.7}
      :host([data-theme=liquid]) .collect{-webkit-backdrop-filter:blur(8px);backdrop-filter:blur(8px);box-shadow:inset 0 1px 0 rgb(255 255 255 / .3),0 2px 8px rgb(47 106 153 / .2)}
      :host([data-dragging]) *{transition:none!important}:host([data-dragging]) .collect{cursor:grabbing}:host([data-dragging]) .collect svg{transform:none!important}
      .message{position:absolute;right:46px;top:0;width:210px;border-radius:10px;padding:10px 12px;background:var(--note-bg);border:1px solid var(--note-line);box-shadow:0 4px 18px rgb(0 0 0 / .14);color:var(--note-text);font:12px/1.6 "Microsoft YaHei",system-ui,sans-serif}
      :host([data-side=left]) .message{right:auto;left:46px}
      @media(prefers-reduced-motion:reduce){*{transition:none!important}}
    `;
    const section = document.createElement('section');
    collect = document.createElement('button');
    collect.className = 'collect';
    collect.setAttribute('aria-label', '收藏到 NestHub');
    const icon = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    icon.setAttribute('viewBox', '0 0 24 24');
    icon.setAttribute('fill', 'none');
    icon.setAttribute('stroke', 'currentColor');
    icon.setAttribute('stroke-width', '1.8');
    icon.setAttribute('aria-hidden', 'true');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', 'M7 4h10a1 1 0 0 1 1 1v15l-6-4-6 4V5a1 1 0 0 1 1-1Z');
    icon.append(path);
    collect.append(icon);
    collect.addEventListener('pointerdown', event => {
      if (event.button !== 0) return;
      const startX = event.clientX, startY = event.clientY;
      dragged = false;
      collect.setPointerCapture(event.pointerId);
      const move = next => {
        if (!dragged && Math.hypot(next.clientX - startX, next.clientY - startY) > 5) { dragged = true; host.setAttribute('data-dragging', ''); }
        if (!dragged) return;
        const view = bounds();
        position = { side: next.clientX < view.width / 2 ? 'left' : 'right',
          ratio: Math.min(1, Math.max(0, (next.clientY - size / 2 - margin) / Math.max(1, view.height - size - margin * 2))) };
        place();
      };
      const finish = () => {
        // Snap to the edge without easing; transitions resume on the next frame.
        requestAnimationFrame(() => host?.removeAttribute('data-dragging'));
        collect.removeEventListener('pointermove', move);
        collect.removeEventListener('pointerup', finish);
        collect.removeEventListener('pointercancel', finish);
        if (dragged) send({ type: 'floating-position', ...position }).catch(() => {});
      };
      collect.addEventListener('pointermove', move);
      collect.addEventListener('pointerup', finish);
      collect.addEventListener('pointercancel', finish);
    });
    collect.addEventListener('click', async event => {
      if (dragged) { dragged = false; return; }
      collect.disabled = true;
      try {
        if (panel) { closePanel(); return; }
        const result = await send({ type: 'floating-open' });
        if (!result?.ok) throw new Error(result?.error || '打开失败');
        shadow.querySelector('.message')?.remove();
        const palette = themes[theme];
        const opened = panel = document.createElement('div');
        panel.setAttribute('popover', 'auto');
        // The drawer canvas uses the theme background so dark themes never flash white while loading.
        panel.style.cssText = `position:fixed!important;inset:auto!important;box-sizing:border-box!important;margin:0!important;padding:0!important;border:1px solid ${palette.line}!important;border-radius:14px!important;overflow:hidden!important;box-shadow:0 12px 40px rgb(0 0 0 / ${palette.dark ? '.5' : '.18'})!important;background:${palette.bg}!important;color-scheme:light!important;`;
        placePanel();
        const frame = document.createElement('iframe');
        const src = new URL(result.url);
        src.searchParams.set('theme', theme);
        frame.src = src.href; frame.title = 'NestHub 快捷收藏';
        frame.style.cssText = 'display:block;width:100%;height:100%;border:0;background:transparent;color-scheme:light;';
        panel.append(frame); root.append(panel);
        panel.addEventListener('toggle', event => {
          if (event.newState !== 'closed' || panel !== opened) return;
          panel = null; opened.remove();
        });
        panel.showPopover();

      } catch {
        let notice = shadow.querySelector('.message');
        if (!notice) { notice = document.createElement('div'); notice.className = 'message'; notice.setAttribute('role', 'status'); shadow.append(notice); }
        notice.textContent = '打开失败，请重新加载插件或点击工具栏收藏图标。';
        if (panel && !panel.isConnected) panel = null;
      } finally { collect.disabled = false; }
    });
    section.append(collect); shadow.append(style, section);
    root.append(host); place();
    if (topLayer) host.showPopover();
    window.addEventListener('resize', place);
    window.addEventListener('keydown', onKeydown, true);
    viewport?.addEventListener('resize', place);
    viewport?.addEventListener('scroll', place);
    chrome.runtime.onMessage.addListener(onMessage);
  })().catch(() => { host?.remove(); globalThis.__nesthubFloating = false; });
})();
