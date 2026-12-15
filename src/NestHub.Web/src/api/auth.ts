import { http } from '@/api/http'
import type { ActiveSessionItem, AuthResponse, ProfileResponse, TotpRequiredResponse, TwoFactorSetup, TwoFactorStatus } from '@/types/models'

/** 登录；账号开启两步验证且未携带 totpCode 时返回 requiresTotp 而非令牌。 */
export async function login(payload: {
  email: string
  password: string
  totpCode?: string
}): Promise<AuthResponse | TotpRequiredResponse> {
  const { data } = await http.post<AuthResponse | TotpRequiredResponse>('/auth/login', payload)
  return data
}

export async function renewToken(): Promise<AuthResponse> {
  const { data } = await http.post<AuthResponse>('/auth/renew')
  return data
}

export async function getProfile(): Promise<ProfileResponse> {
  const { data } = await http.get<ProfileResponse>('/profile')
  return data
}

export async function changePassword(currentPassword: string, newPassword: string): Promise<void> {
  await http.post('/auth/change-password', { currentPassword, newPassword })
}

export async function requestPasswordReset(email: string): Promise<void> {
  await http.post('/auth/request-reset', { email })
}

export async function confirmPasswordReset(token: string, newPassword: string): Promise<void> {
  await http.post('/auth/confirm-reset', { token, newPassword })
}

export async function getTwoFactorStatus(): Promise<TwoFactorStatus> {
  const { data } = await http.get<TwoFactorStatus>('/auth/2fa/status')
  return data
}

/** 生成新的待确认 TOTP 密钥，需调用 enableTwoFactor 校验验证码后才生效。 */
export async function setupTwoFactor(): Promise<TwoFactorSetup> {
  const { data } = await http.post<TwoFactorSetup>('/auth/2fa/setup')
  return data
}

export async function enableTwoFactor(code: string): Promise<{ recoveryCodes: string[] }> {
  const { data } = await http.post<{ recoveryCodes: string[] }>('/auth/2fa/enable', { code })
  return data
}

export async function disableTwoFactor(password: string, code: string): Promise<{ message: string }> {
  const { data } = await http.post<{ message: string }>('/auth/2fa/disable', { password, code })
  return data
}

export async function regenerateRecoveryCodes(password: string, code: string): Promise<{ recoveryCodes: string[] }> {
  const { data } = await http.post<{ recoveryCodes: string[] }>('/auth/2fa/recovery-codes', { password, code })
  return data
}

export async function listActiveSessions(): Promise<ActiveSessionItem[]> {
  const { data } = await http.get<ActiveSessionItem[]>('/auth/sessions')
  return data
}

export async function revokeSession(id: string): Promise<void> {
  await http.delete(`/auth/sessions/${encodeURIComponent(id)}`)
}

export async function revokeOtherSessions(): Promise<{ revoked: number }> {
  const { data } = await http.post<{ revoked: number }>('/auth/sessions/revoke-others', {})
  return data
}
