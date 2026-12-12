import axios from 'axios'
import { AUTH_TOKEN_KEY, useAuthStore } from '@/stores/auth'

export const http = axios.create({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api',
  timeout: 15000,
})

// 同步捕获请求发出时的身份，禁止在切换账号后重放旧请求。
http.interceptors.request.use(config => {
  const auth = useAuthStore()
  const token = localStorage.getItem(AUTH_TOKEN_KEY)
  if (token) config.headers.Authorization = `Bearer ${token}`
  return Object.assign(config, { sessionVersion: auth.sessionVersion })
}, undefined, { synchronous: true })

http.interceptors.response.use(
  response => response,
  async error => {
    const request = error.config
    if (error.response?.status !== 401 || !request || request._retried ||
        ['/auth/renew', '/auth/login', '/auth/request-reset', '/auth/confirm-reset'].includes(request.url)) {
      throw error
    }

    const auth = useAuthStore()
    const current = () => request.sessionVersion === auth.sessionVersion && auth.token &&
      auth.token === localStorage.getItem(AUTH_TOKEN_KEY) && !request.signal?.aborted
    if (!current() || !request.headers.Authorization) throw error

    // 较晚返回的 401 可以直接使用同一会话已经更新的令牌。
    if (request.headers.Authorization === `Bearer ${auth.token}` && !await auth.renewSession()) throw error
    if (!current()) throw error
    request._retried = true
    return http(request)
  },
)
