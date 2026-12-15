import { createApp } from 'vue'
import './styles/layers.css'
import './styles/base.css'
import './styles/tokens/contract.css'
import './styles/tokens/palettes.css'
import App from './App.vue'
import { prefetchPortal } from './composables/usePortalResource'
import { router } from './router'
import { pinia } from './stores'
import { useAuthStore } from './stores/auth'
import { resolveInitialTheme } from './themes/boot'
import { loadThemeSkin } from './themes/registry'

const app = createApp(App)

app.use(pinia)

const authStore = useAuthStore()
if (!window.location.pathname.startsWith('/share/')) {
  void authStore.restore()
}

// 首页在路由解析前就发起门户数据与主题皮肤加载；路由组件加载器的同名调用会被去重。
if (window.location.pathname === '/') {
  const preview = new URLSearchParams(window.location.search).get('preview')
  void prefetchPortal()
  void loadThemeSkin(document.documentElement.dataset.portalTheme || resolveInitialTheme(preview))
}

app.use(router)
app.mount('#app')

// 仅生产环境安静注册 Service Worker，提供离线应用壳；检测到新版本激活时派发温和提示事件。
if (import.meta.env.PROD && 'serviceWorker' in navigator) {
  const hadController = Boolean(navigator.serviceWorker.controller)
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (hadController) {
      window.dispatchEvent(new Event('nesthub-sw-updated'))
    }
  })
  window.addEventListener('load', () => {
    void navigator.serviceWorker.register('/sw.js').catch(() => {})
  })
}
