/**
 * 门户书签/分类发生写操作后广播轻量无令牌事件，供浏览器扩展 site-sync.js 监听并静默刷新本地 Omnibox 索引。
 */
export function notifyPortalDataChanged() {
  if (typeof window === 'undefined') return
  try {
    window.dispatchEvent(new CustomEvent('nesthub-portal-changed'))
  } catch {
    // 忽略不支持 CustomEvent 的异常环境
  }
}
