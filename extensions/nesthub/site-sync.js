// Registered only for the bound NestHub origin. It never reads or sends the token: the background re-reads the
// login state itself after verifying this tab, so a message only says "the login state or portal data may have changed".
(() => {
  if (globalThis.__nesthubSiteSync) return;
  globalThis.__nesthubSiteSync = true;
  const keys = new Set(['nesthub.token', 'nesthub.expiresAt']);
  let timer = 0;
  let portalTimer = 0;
  const notify = () => {
    clearTimeout(timer);
    // Login, renewal and logout write several keys in a row; report the settled state once.
    timer = setTimeout(() => {
      try {
        chrome.runtime.sendMessage({ type: 'site-auth-changed', authenticated: Boolean(localStorage.getItem('nesthub.token')) })
          .catch(() => {});
      } catch { /* The extension was reloaded or removed; this page keeps working without it. */ }
    }, 150);
  };
  const notifyPortal = () => {
    clearTimeout(portalTimer);
    portalTimer = setTimeout(() => {
      try {
        chrome.runtime.sendMessage({ type: 'site-portal-changed' }).catch(() => {});
      } catch { /* Extension reloaded or removed. */ }
    }, 250);
  };
  window.addEventListener('nesthub-auth-changed', notify);
  window.addEventListener('nesthub-portal-changed', notifyPortal);
  window.addEventListener('storage', event => {
    if (event.key === null || keys.has(event.key)) notify();
  });
})();
