import { http } from '@/api/http'
import type {
  PasskeyAssertionPayload,
  PasskeyAttestationPayload,
  ServerCreationOptions,
  ServerRequestOptions,
} from '@/lib/webauthn'
import type { AuthResponse, PasskeyDiagnostics, PasskeyItem } from '@/types/models'

export async function getPasskeyDiagnostics(): Promise<PasskeyDiagnostics> {
  const { data } = await http.get<PasskeyDiagnostics>('/auth/passkeys/diagnostics')
  return data
}

export async function listPasskeys(): Promise<PasskeyItem[]> {
  const { data } = await http.get<PasskeyItem[]>('/auth/passkeys')
  return data
}

export async function getPasskeyRegisterOptions(): Promise<ServerCreationOptions> {
  const { data } = await http.post<ServerCreationOptions>('/auth/passkeys/register/options', {})
  return data
}

export async function verifyPasskeyRegister(
  payload: PasskeyAttestationPayload & { name?: string },
): Promise<PasskeyItem> {
  const { data } = await http.post<PasskeyItem>('/auth/passkeys/register/verify', payload)
  return data
}

export async function deletePasskey(id: string): Promise<void> {
  await http.delete(`/auth/passkeys/${encodeURIComponent(id)}`)
}

export async function renamePasskey(id: string, name: string): Promise<PasskeyItem> {
  const { data } = await http.patch<PasskeyItem>(`/auth/passkeys/${encodeURIComponent(id)}`, { name })
  return data
}

export async function getPasskeyLoginOptions(email?: string): Promise<ServerRequestOptions> {
  const { data } = await http.post<ServerRequestOptions>(
    '/auth/passkeys/login/options',
    email?.trim() ? { email: email.trim() } : {},
  )
  return data
}

export async function verifyPasskeyLogin(payload: PasskeyAssertionPayload): Promise<AuthResponse> {
  const { data } = await http.post<AuthResponse>('/auth/passkeys/login/verify', payload)
  return data
}
