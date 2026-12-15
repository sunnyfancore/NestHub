import { isHttpError } from '@/api/http'
import { defineStore } from 'pinia'
import { getProfile, login, renewToken } from '@/api/auth'
import { getPasskeyLoginOptions, verifyPasskeyLogin } from '@/api/passkeys'
import { getPasskeyAssertion } from '@/lib/webauthn'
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
const RENEW_WINDOW = 7 * 86400000
const NAME_ID_CLAIM = 'http://schemas.xmlsoap.org/ws/2005/05/identity/claims/nameidentifier'

// 仅解码 JWT 负载中的主体声明用于身份比较，不做签名校验，也不持久化任何内容。
function tokenSubject(token: string | null | undefined): string | null {
  try {
    const part = token?.split('.')[1]
    if (!part) return null
    const base64 = part.replace(/-/g, '+').replace(/_/g, '/')
    const claims = JSON.parse(atob(base64.padEnd(Math.ceil(base64.length / 4) * 4, '=')))
    const subject = claims?.sub ?? claims?.[NAME_ID_CLAIM]
    return typeof subject === 'string' && subject ? subject : null
  } catch {
    return null
  }
}

function tokenExpired(expiresAtUtc: string | null): boolean {
  const expires = Date.parse(expiresAtUtc ?? '')
  return Number.isFinite(expires) && expires <= Date.now()
}

type RenewalListener = (previousToken: string, nextToken: string) => void
const renewalListeners = new Set<RenewalListener>()

/** 同一身份续期成功后通知订阅者（门户缓存据此把旧令牌摘要迁移到新令牌），返回取消订阅函数。 */
export function onSameIdentityRenewal(listener: RenewalListener): () => void {
  renewalListeners.add(listener)
  return () => renewalListeners.delete(listener)
}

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
      if (!token || !Number.isFinite(expires) || expires - Date.now() >= RENEW_WINDOW) return
      // 未过期令牌的主动续期在后台完成，首屏直接使用当前令牌与缓存；已过期令牌必须等待续期结果。
      if (expires > Date.now()) {
        void this.renewSession()
        return
      }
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
    /** 等待恢复；仅当前令牌已过期时等待进行中的续期，未过期令牌的后台续期不阻塞首屏。 */
    async ensureSessionReady() {
      await this.restore()
      if (renewPromise && tokenExpired(this.expiresAtUtc)) await renewPromise
    },
    /** 恢复、401 重试及匿名降级共用一次续期，仅明确拒绝时清除会话。 */
    async renewSession(): Promise<boolean> {
      if (renewPromise) return renewPromise
      const token = this.token
      const current = () => this.token === token && localStorage.getItem(AUTH_TOKEN_KEY) === token
      if (!token || !current()) return false

      const pending = renewToken().then(payload => {
        if (!current() || renewPromise !== pending) return false
        const session = this.sessionVersion
        this.applyAuth(payload, true)
        const subject = tokenSubject(token)
        if (session === this.sessionVersion && subject && subject === tokenSubject(payload.token)) {
          for (const listener of renewalListeners) {
            try { listener(token, payload.token) } catch { /* 订阅者失败不影响续期结果。 */ }
          }
        }
        return true
      }).catch(error => {
        const status = isHttpError(error) && error.response?.status
        if ((status === 401 || status === 403) && current() && renewPromise === pending) this.clear()
        return false
      }).finally(() => {
        if (renewPromise === pending) renewPromise = null
      })
      renewPromise = pending
      return pending
    },
    /** 续期可替换令牌。登录或用户、租户（含 JWT 主体声明）变更必须隔离旧门户数据。 */
    applyAuth(payload: AuthResponse | ProfileResponse, renewal = false) {
      const previousSubject = tokenSubject(this.token)
      const nextSubject = 'token' in payload ? tokenSubject(payload.token) : null
      const changed = ('token' in payload && !renewal) || (this.user !== null &&
        (this.user.id !== payload.user.id || this.tenant?.id !== payload.tenant?.id)) ||
        (previousSubject !== null && nextSubject !== null && previousSubject !== nextSubject)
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
    /**
     * 登录成功后统一更新本地身份。
     * 账号开启两步验证且未提供 totpCode 时返回 { requiresTotp: true }，不改动当前会话状态。
     */
    async login(credentials: { email: string; password: string; totpCode?: string }) {
      const payload = await login(credentials)
      if (!('token' in payload) || !payload.token) return { requiresTotp: true as const }
      this.applyAuth(payload)
      return payload
    },
    /** 使用通行密钥（WebAuthn / 指纹 / Face ID / Windows Hello）免密登录。 */
    async loginWithPasskey(email?: string): Promise<AuthResponse> {
      const options = await getPasskeyLoginOptions(email)
      const assertion = await getPasskeyAssertion(options)
      const payload = await verifyPasskeyLogin(assertion)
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
