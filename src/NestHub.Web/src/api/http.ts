import { AUTH_TOKEN_KEY, useAuthStore } from '@/stores/auth'

export interface HttpRequestConfig {
  params?: Record<string, unknown>
  headers?: Record<string, string>
  timeout?: number
  signal?: AbortSignal
  responseType?: 'json' | 'blob' | 'text'
  validateStatus?: (status: number) => boolean
  data?: unknown
}

export interface HttpResponse<T = any> {
  data: T
  status: number
  headers: Record<string, string>
}

export class HttpError<T = any> extends Error {
  readonly isHttpError = true
  readonly code?: string
  readonly response?: HttpResponse<T>

  constructor(message: string, options?: { code?: string; response?: HttpResponse<T> }) {
    super(message)
    this.name = 'HttpError'
    this.code = options?.code
    this.response = options?.response
  }
}

export function isHttpError(error: unknown): error is HttpError {
  return Boolean(error && typeof error === 'object' && (error as { isHttpError?: boolean }).isHttpError === true)
}

interface InternalRequest extends HttpRequestConfig {
  method: string
  url: string
  body?: unknown
  _retried?: boolean
  _sessionVersion?: number
}

interface ClientOptions {
  baseURL: string
  timeout?: number
  auth?: boolean
}

const AUTH_SKIP_REFRESH_PATHS = new Set([
  '/auth/renew',
  '/auth/login',
  '/auth/request-reset',
  '/auth/confirm-reset',
  '/auth/forgot-password',
  '/auth/reset-password',
  '/auth/passkeys/login/options',
  '/auth/passkeys/login/verify',
])

function buildUrl(baseURL: string, path: string, params?: Record<string, unknown>): string {
  const base = baseURL.replace(/\/+$/, '')
  const rel = path.startsWith('/') ? path : `/${path}`
  const full = /^https?:\/\//i.test(path) ? path : `${base}${rel}`
  if (!params) return full
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null) continue
    if (Array.isArray(value)) {
      for (const item of value) {
        if (item !== undefined && item !== null) search.append(key, String(item))
      }
    } else {
      search.append(key, String(value))
    }
  }
  const qs = search.toString()
  if (!qs) return full
  return full.includes('?') ? `${full}&${qs}` : `${full}?${qs}`
}

function headersToRecord(headers: Headers): Record<string, string> {
  const record: Record<string, string> = {}
  headers.forEach((value, key) => {
    record[key.toLowerCase()] = value
  })
  return record
}

async function parseResponseBody(response: Response, responseType?: 'json' | 'blob' | 'text'): Promise<any> {
  if (response.status === 204 || response.status === 304) return undefined
  if (responseType === 'blob') return response.blob()
  if (responseType === 'text') return response.text()
  const text = await response.text()
  if (!text) return undefined
  const ct = response.headers.get('content-type') || ''
  if (ct.includes('application/json') || text.startsWith('{') || text.startsWith('[') || text === 'null' || text === 'true' || text === 'false') {
    try {
      return JSON.parse(text)
    } catch {
      return text
    }
  }
  return text
}

export function createHttpClient(options: ClientOptions) {
  const defaultTimeout = options.timeout ?? 15000

  async function execute<T = any>(req: InternalRequest): Promise<HttpResponse<T>> {
    const headers: Record<string, string> = {}
    if (req.headers) {
      for (const [k, v] of Object.entries(req.headers)) {
        if (v !== undefined && v !== null) headers[k] = v
      }
    }

    let sentAuthHeader: string | null = null
    if (options.auth) {
      const auth = useAuthStore()
      if (req._sessionVersion === undefined) {
        req._sessionVersion = auth.sessionVersion
      }
      const token = localStorage.getItem(AUTH_TOKEN_KEY)
      if (token) {
        sentAuthHeader = `Bearer ${token}`
        headers['Authorization'] = sentAuthHeader
      }
    }

    let bodyInit: BodyInit | undefined
    if (req.body !== undefined && req.method !== 'GET' && req.method !== 'HEAD') {
      if (req.body instanceof FormData) {
        bodyInit = req.body
        // Let the browser generate multipart boundary automatically.
        for (const key of Object.keys(headers)) {
          if (key.toLowerCase() === 'content-type') delete headers[key]
        }
      } else if (typeof req.body === 'string' || req.body instanceof Blob || req.body instanceof ArrayBuffer || req.body instanceof URLSearchParams) {
        bodyInit = req.body as BodyInit
      } else {
        bodyInit = JSON.stringify(req.body)
        if (!Object.keys(headers).some(k => k.toLowerCase() === 'content-type')) {
          headers['Content-Type'] = 'application/json'
        }
      }
    }

    const controller = new AbortController()
    const timeoutMs = req.timeout ?? defaultTimeout
    let timedOut = false
    const onExternalAbort = () => controller.abort()
    if (req.signal) {
      if (req.signal.aborted) controller.abort()
      else req.signal.addEventListener('abort', onExternalAbort, { once: true })
    }
    const timer = timeoutMs > 0
      ? window.setTimeout(() => {
          timedOut = true
          controller.abort()
        }, timeoutMs)
      : undefined

    let response: Response
    let data: any
    try {
      response = await fetch(buildUrl(options.baseURL, req.url, req.params), {
        method: req.method,
        headers,
        body: bodyInit,
        signal: controller.signal,
        credentials: 'same-origin',
      })
      data = await parseResponseBody(response, req.responseType)
    } catch (err: any) {
      if (timedOut) {
        throw new HttpError(`请求超时（${timeoutMs}ms）`, { code: 'ECONNABORTED' })
      }
      if (req.signal?.aborted || err?.name === 'AbortError') {
        throw new HttpError('请求已取消。', { code: 'ERR_CANCELED' })
      }
      throw new HttpError(err?.message || '网络请求失败，请检查网络连接。', { code: 'ERR_NETWORK' })
    } finally {
      if (timer !== undefined) window.clearTimeout(timer)
      if (req.signal) req.signal.removeEventListener('abort', onExternalAbort)
    }

    const result: HttpResponse<T> = {
      data,
      status: response.status,
      headers: headersToRecord(response.headers),
    }

    const valid = req.validateStatus
      ? req.validateStatus(response.status)
      : response.status >= 200 && response.status < 300

    if (valid) return result

    const httpError = new HttpError<T>(
      (data && typeof data === 'object' && 'message' in data && typeof data.message === 'string' && data.message)
        || `请求失败（HTTP ${response.status}）`,
      { response: result },
    )

    if (
      options.auth
      && response.status === 401
      && !req._retried
      && !AUTH_SKIP_REFRESH_PATHS.has(req.url)
      && sentAuthHeader
    ) {
      const auth = useAuthStore()
      const isCurrentSession = () =>
        req._sessionVersion === auth.sessionVersion
        && Boolean(auth.token)
        && auth.token === localStorage.getItem(AUTH_TOKEN_KEY)
        && !req.signal?.aborted
      if (!isCurrentSession()) throw httpError

      // 较晚返回的 401 可直接使用同一会话已经续期的新令牌；否则执行单飞续期。
      if (sentAuthHeader === `Bearer ${auth.token}` && !(await auth.renewSession())) {
        throw httpError
      }
      if (!isCurrentSession()) throw httpError
      req._retried = true
      return execute<T>(req)
    }

    throw httpError
  }

  return {
    get: <T = any>(url: string, config?: HttpRequestConfig) =>
      execute<T>({ ...config, method: 'GET', url }),
    delete: <T = any>(url: string, config?: HttpRequestConfig) =>
      execute<T>({ ...config, method: 'DELETE', url, body: config?.data }),
    post: <T = any>(url: string, body?: unknown, config?: HttpRequestConfig) =>
      execute<T>({ ...config, method: 'POST', url, body }),
    put: <T = any>(url: string, body?: unknown, config?: HttpRequestConfig) =>
      execute<T>({ ...config, method: 'PUT', url, body }),
    patch: <T = any>(url: string, body?: unknown, config?: HttpRequestConfig) =>
      execute<T>({ ...config, method: 'PATCH', url, body }),
  }
}

export const http = createHttpClient({
  baseURL: import.meta.env.VITE_API_BASE_URL || '/api',
  timeout: 15000,
  auth: true,
})
