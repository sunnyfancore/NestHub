import { isAxiosError } from 'axios'
import { defineStore } from 'pinia'
import { getProfile, login, renewToken } from '@/api/auth'
import type { AuthResponse, ProfileResponse } from '@/types/models'

export const AUTH_TOKEN_KEY = 'nesthub.token'

interface AuthState {
  isRestoring: boolean
  sessionVersion: number
  token: string | null
  expiresAtUtc: string | null
  user: AuthResponse['user'] | null
  tenant: AuthResponse['tenant'] | null
  isSuperAdmin: boolean
}

const EXPIRES_KEY = 'nesthub.expiresAt'
const SUPER_ADMIN_KEY = 'nesthub.isSuperAdmin'

function persistAuth(state: AuthState): void {
  if (state.token) {
    localStorage.setItem(AUTH_TOKEN_KEY, state.token)
  } else {
    localStorage.removeItem(AUTH_TOKEN_KEY)
  }

  if (state.expiresAtUtc) {
    localStorage.setItem(EXPIRES_KEY, state.expiresAtUtc)
  } else {
    localStorage.removeItem(EXPIRES_KEY)
  }

  if (state.isSuperAdmin) {
    localStorage.setItem(SUPER_ADMIN_KEY, 'true')
  } else {
    localStorage.removeItem(SUPER_ADMIN_KEY)
  }

  // Notify same-origin listeners (including the opt-in NestHub browser extension) without exposing any secret token.
  if (typeof window !== 'undefined') {
    window.dispatchEvent(
      new CustomEvent('nesthub-auth-changed', {
        detail: {
          authenticated: Boolean(state.token),
          expiresAtUtc: state.expiresAtUtc,
          sessionVersion: state.sessionVersion,
        },
      }),
    )
  }
}

let renewPromise: Promise<boolean> | null = null
let restorePromise: Promise<void> | null = null

// 身份切换使旧请求失效。普通续期保留当前视图和请求版本。
function resetIdentity(state: AuthState) {
  renewPromise = null
  restorePromise = null
  state.isRestoring = false
  state.user = null
  state.tenant = null
  localStorage.removeItem('nesthub-portal-cache')
  localStorage.removeItem('nesthub.public-view')
  state.sessionVersion++
}

export const useAuthStore = defineStore('auth', {
  state: (): AuthState => ({
    token: null,
    expiresAtUtc: null,
    user: null,
    tenant: null,
    isSuperAdmin: false,
    isRestoring: false,
    sessionVersion: 0,
  }),
  getters: {
    isAuthenticated: (state) => Boolean(state.token),
  },
  actions: {
    /** 首次进入需要会话的路由时恢复，分享页可以跳过此调用。 */
    async restore() {
      const token = localStorage.getItem(AUTH_TOKEN_KEY)
      if (this.token === token) return restorePromise ?? undefined

      const changed = this.sessionVersion > 0 || !!this.token
      this.token = token
      this.expiresAtUtc = token ? localStorage.getItem(EXPIRES_KEY) : null
      this.isSuperAdmin = !!token && localStorage.getItem(SUPER_ADMIN_KEY) === 'true'
      if (changed) resetIdentity(this.$state)
      else this.sessionVersion++

      const expires = Date.parse(this.expiresAtUtc ?? '')
      if (!token || !Number.isFinite(expires) || expires - Date.now() >= 7 * 86400000) return
      this.isRestoring = true
      const pending = this.renewSession().then(() => {}).finally(() => {
        if (restorePromise === pending) {
          this.isRestoring = false
          restorePromise = null
        }
      })
      restorePromise = pending
      return pending
    },
    /** 等待恢复和正在进行的续期，不主动重复刷新。 */
    async ensureSessionReady() {
      await this.restore()
      if (renewPromise) await renewPromise
    },
    /** 恢复、401 重试及匿名降级共用一次续期，仅明确拒绝时清除会话。 */
    async renewSession(): Promise<boolean> {
      if (renewPromise) return renewPromise
      const token = this.token
      const current = () => this.token === token && localStorage.getItem(AUTH_TOKEN_KEY) === token
      if (!token || !current()) return false

      const pending = renewToken().then(payload => {
        if (!current() || renewPromise !== pending) return false
        this.applyAuth(payload, true)
        return true
      }).catch(error => {
        const status = isAxiosError(error) && error.response?.status
        if ((status === 401 || status === 403) && current() && renewPromise === pending) this.clear()
        return false
      }).finally(() => {
        if (renewPromise === pending) renewPromise = null
      })
      renewPromise = pending
      return pending
    },
    /** 续期可替换令牌。登录或用户、租户变更必须隔离旧门户数据。 */
    applyAuth(payload: AuthResponse | ProfileResponse, renewal = false) {
      const changed = ('token' in payload && !renewal) || (this.user !== null &&
        (this.user.id !== payload.user.id || this.tenant?.id !== payload.tenant?.id))
      if ('token' in payload) {
        this.token = payload.token
        this.expiresAtUtc = payload.expiresAtUtc
        this.isSuperAdmin = payload.isSuperAdmin ?? false
      }
      if (changed) resetIdentity(this.$state)
      this.user = payload.user
      this.tenant = payload.tenant ?? null
      persistAuth(this.$state)
    },
    /** 登录成功后统一更新本地身份。 */
    async login(credentials: { email: string; password: string }) {
      const payload = await login(credentials)
      this.applyAuth(payload)
      return payload
    },
    /** 忽略其他会话发出的资料请求。 */
    async loadProfile() {
      if (!this.token) return
      const version = this.sessionVersion
      const payload = await getProfile()
      if (version === this.sessionVersion && this.token === localStorage.getItem(AUTH_TOKEN_KEY)) {
        this.applyAuth(payload)
      }
    },
    /** 注销并作废旧会话的待处理请求。 */
    clear() {
      this.token = null
      this.expiresAtUtc = null
      this.isSuperAdmin = false
      resetIdentity(this.$state)
      persistAuth(this.$state)
    },
  },
})
