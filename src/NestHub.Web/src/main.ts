import { createApp } from 'vue'
import './styles/layers.css'
import './styles/base.css'
import './styles/tokens/contract.css'
import './styles/tokens/palettes.css'
import App from './App.vue'
import { router } from './router'
import { pinia } from './stores'
import { useAuthStore } from './stores/auth'

const app = createApp(App)

app.use(pinia)
app.use(router)

const authStore = useAuthStore()
if (!window.location.pathname.startsWith('/share/')) {
  void authStore.restore()
}

app.mount('#app')
