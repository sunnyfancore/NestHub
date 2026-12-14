/**
 * Browser WebAuthn (Passkey) helpers — zero external dependencies.
 * Converts between base64url strings from the Go backend and ArrayBuffers required by
 * navigator.credentials.create() / navigator.credentials.get().
 */

export function isPasskeySupported(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.PublicKeyCredential !== 'undefined' &&
    typeof navigator !== 'undefined' &&
    typeof navigator.credentials?.create === 'function' &&
    typeof navigator.credentials?.get === 'function'
  )
}

export function base64urlToBuffer(value: string): ArrayBuffer {
  const padded = value.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (value.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes.buffer
}

export function bufferToBase64url(buffer: ArrayBuffer | Uint8Array): string {
  const bytes = buffer instanceof Uint8Array ? buffer : new Uint8Array(buffer)
  let binary = ''
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]!)
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')
}

export interface ServerCreationOptions {
  rp: PublicKeyCredentialRpEntity
  user: {
    id: string
    name: string
    displayName: string
  }
  challenge: string
  pubKeyCredParams: PublicKeyCredentialParameters[]
  timeout?: number
  attestation?: AttestationConveyancePreference
  authenticatorSelection?: AuthenticatorSelectionCriteria
  excludeCredentials?: Array<{
    id: string
    type: PublicKeyCredentialType
    transports?: AuthenticatorTransport[]
  }>
}

export interface ServerRequestOptions {
  challenge: string
  rpId?: string
  timeout?: number
  userVerification?: UserVerificationRequirement
  allowCredentials?: Array<{
    id: string
    type: PublicKeyCredentialType
    transports?: AuthenticatorTransport[]
  }>
}

export interface PasskeyAttestationPayload {
  id: string
  rawId: string
  type: string
  response: {
    clientDataJSON: string
    attestationObject: string
  }
}

export interface PasskeyAssertionPayload {
  id: string
  rawId: string
  type: string
  response: {
    clientDataJSON: string
    authenticatorData: string
    signature: string
    userHandle?: string
  }
}

export async function createPasskeyCredential(options: ServerCreationOptions): Promise<PasskeyAttestationPayload> {
  if (!isPasskeySupported()) {
    throw new Error('当前浏览器不支持通行密钥（Passkey）。')
  }
  const publicKey: PublicKeyCredentialCreationOptions = {
    rp: options.rp,
    user: {
      id: base64urlToBuffer(options.user.id),
      name: options.user.name,
      displayName: options.user.displayName,
    },
    challenge: base64urlToBuffer(options.challenge),
    pubKeyCredParams: options.pubKeyCredParams,
    timeout: options.timeout ?? 60000,
    attestation: options.attestation ?? 'none',
    authenticatorSelection: options.authenticatorSelection,
    excludeCredentials: options.excludeCredentials?.map(cred => ({
      id: base64urlToBuffer(cred.id),
      type: cred.type,
      transports: cred.transports,
    })),
  }
  const credential = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null
  if (!credential) {
    throw new Error('未完成通行密钥创建。')
  }
  const response = credential.response as AuthenticatorAttestationResponse
  return {
    id: credential.id,
    rawId: bufferToBase64url(credential.rawId),
    type: credential.type,
    response: {
      clientDataJSON: bufferToBase64url(response.clientDataJSON),
      attestationObject: bufferToBase64url(response.attestationObject),
    },
  }
}

export async function getPasskeyAssertion(options: ServerRequestOptions): Promise<PasskeyAssertionPayload> {
  if (!isPasskeySupported()) {
    throw new Error('当前浏览器不支持通行密钥（Passkey）。')
  }
  const publicKey: PublicKeyCredentialRequestOptions = {
    challenge: base64urlToBuffer(options.challenge),
    rpId: options.rpId,
    timeout: options.timeout ?? 60000,
    userVerification: options.userVerification ?? 'preferred',
    allowCredentials: options.allowCredentials?.map(cred => ({
      id: base64urlToBuffer(cred.id),
      type: cred.type,
      transports: cred.transports,
    })),
  }
  const credential = (await navigator.credentials.get({ publicKey })) as PublicKeyCredential | null
  if (!credential) {
    throw new Error('未选择通行密钥。')
  }
  const response = credential.response as AuthenticatorAssertionResponse
  return {
    id: credential.id,
    rawId: bufferToBase64url(credential.rawId),
    type: credential.type,
    response: {
      clientDataJSON: bufferToBase64url(response.clientDataJSON),
      authenticatorData: bufferToBase64url(response.authenticatorData),
      signature: bufferToBase64url(response.signature),
      userHandle: response.userHandle ? bufferToBase64url(response.userHandle) : undefined,
    },
  }
}

export function formatPasskeyError(error: unknown, fallback: string): string {
  if (error instanceof DOMException) {
    if (error.name === 'NotAllowedError') return '已取消通行密钥验证，或验证已超时。'
    if (error.name === 'InvalidStateError') return '该设备的通行密钥已注册，无需重复添加。'
    if (error.name === 'SecurityError') return '通行密钥仅在 HTTPS 或 localhost 环境下可用。'
    if (error.name === 'NotSupportedError') return '当前设备或浏览器不支持所请求的通行密钥算法。'
  }
  const anyErr = error as { response?: { data?: { message?: string } }; message?: string }
  return anyErr?.response?.data?.message || anyErr?.message || fallback
}
