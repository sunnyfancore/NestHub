<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Bell, Check, Copy, Fingerprint, History, KeyRound, Laptop, Lock, LogOut, Mail, Pencil, Plus, RefreshCw, Save, Send, ShieldCheck, ShieldOff, Trash2, X } from 'lucide-vue-next'
import { getNotificationConfig, getPrivacyPinStatus, getSecurityAuditLogs, testNotificationConfig, updateNotificationConfig, updatePrivacyPin } from '@/api/admin'
import { disableTwoFactor, enableTwoFactor, getTwoFactorStatus, listActiveSessions, regenerateRecoveryCodes, revokeOtherSessions, revokeSession, setupTwoFactor } from '@/api/auth'
import { deletePasskey, getPasskeyDiagnostics, getPasskeyRegisterOptions, listPasskeys, renamePasskey, verifyPasskeyRegister } from '@/api/passkeys'
import { getSmtpConfig, testSmtp, updateSmtpConfig } from '@/api/security'
import { UiAlert, UiBadge, UiButton, UiDialog, UiEmpty, UiInput, UiSelect, UiSpinner, UiSwitch } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { qrCodeSvg } from '@/lib/qrcode'
import { cn, copyText } from '@/lib/utils'
import { createPasskeyCredential, formatPasskeyError, isPasskeySupported } from '@/lib/webauthn'
import { useAuthStore } from '@/stores/auth'
import type { ActiveSessionItem, NotificationConfig, NotificationWebhookType, PasskeyDiagnostics, PasskeyItem, SecurityAuditLog, TwoFactorSetup, TwoFactorStatus } from '@/types/models'

const authStore = useAuthStore()
const route = useRoute()
const router = useRouter()

type SecurityTab = 'auth' | 'privacy' | 'alerts' | 'audit'
const securityTabs = computed<Array<{ id: SecurityTab; label: string }>>(() => {
  const base: Array<{ id: SecurityTab; label: string }> = [
    { id: 'auth', label: '登录与验证' },
    { id: 'privacy', label: '隐私密码' },
  ]
  if (authStore.isSuperAdmin) {
    base.push(
      { id: 'alerts', label: '邮件与告警' },
      { id: 'audit', label: '审计日志' },
    )
  }
  return base
})

function parseSecurityTab(raw: unknown): SecurityTab {
  if (raw === 'privacy') return 'privacy'
  if (authStore.isSuperAdmin && (raw === 'alerts' || raw === 'audit')) return raw
  return 'auth'
}
const activeTab = ref<SecurityTab>(parseSecurityTab(route.query.tab))
watch([() => route.query.tab, () => authStore.isSuperAdmin], ([next]) => {
  activeTab.value = parseSecurityTab(next)
})
function selectTab(tab: SecurityTab) {
  activeTab.value = tab
  const nextQuery = { ...route.query }
  if (tab === 'auth') delete nextQuery.tab
  else nextQuery.tab = tab
  void router.replace({ query: nextQuery })
}

const loading = ref(true)
const ready = ref(false)
const saving = ref(false)
const sending = ref(false)
const testEmail = ref('')

const form = ref({
  host: '',
  port: 465,
  useSsl: true,
  username: '',
  password: '',
  fromEmail: '',
  fromName: 'NestHub',
})

const hasExistingPassword = ref(false)
const savedForm = ref({ ...form.value })
const hasChanges = computed(() => ready.value && (Object.keys(savedForm.value) as (keyof typeof form.value)[])
  .some(key => form.value[key] !== savedForm.value[key]))

/** 数字输入框返回字符串，这里转换回端口数字。 */
const portModel = computed({
  get: () => String(form.value.port ?? ''),
  set: (value: string) => { form.value.port = value === '' ? NaN : Number(value) },
})

async function load() {
  if (!authStore.isSuperAdmin) { loading.value = false; return }
  loading.value = true
  ready.value = false
  try {
    const config = await getSmtpConfig()
    form.value.host = config.host || ''
    form.value.port = config.port || 465
    form.value.useSsl = config.useSsl ?? true
    form.value.username = config.username || ''
    form.value.password = ''
    form.value.fromEmail = config.fromEmail || ''
    form.value.fromName = config.fromName || 'NestHub'
    hasExistingPassword.value = config.hasPassword
    savedForm.value = { ...form.value }
    ready.value = true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取 SMTP 配置失败。')
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  if (!ready.value || saving.value) return
  if (!form.value.host.trim()) {
    toast.warning('请填写 SMTP 服务器地址。')
    return
  }
  const port = form.value.port
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    toast.warning('端口需为 1 - 65535 之间的整数。')
    return
  }
  saving.value = true
  try {
    // 只记录本次提交的配置，保留请求期间继续编辑的内容。
    const { password, ...config } = form.value
    await updateSmtpConfig({ ...config, password: password.trim() ? password : undefined })
    savedForm.value = { ...config, password: '' }
    if (password.trim()) hasExistingPassword.value = true
    if (form.value.password === password) form.value.password = ''
    toast.success('SMTP 配置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '保存 SMTP 配置失败。')
  } finally {
    saving.value = false
  }
}

async function handleTest() {
  if (!ready.value || saving.value || sending.value) return
  if (!testEmail.value.trim()) {
    toast.warning('请输入测试邮箱地址。')
    return
  }
  sending.value = true
  try {
    await testSmtp(testEmail.value.trim())
    toast.success('测试邮件已发送，请查收。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '发送测试邮件失败。')
  } finally {
    sending.value = false
  }
}

// ── 两步验证 ──

const twoFactor = ref<TwoFactorStatus | null>(null)
const twoFactorLoading = ref(false)
const setupOpen = ref(false)
const setupLoading = ref(false)
const setupData = ref<TwoFactorSetup | null>(null)
const setupCode = ref('')
const enabling = ref(false)
const recoveryCodes = ref<string[]>([])
const disableOpen = ref(false)
const disableForm = ref({ password: '', code: '' })
const disabling = ref(false)

const setupQr = computed(() => {
  const svg = setupData.value ? qrCodeSvg(setupData.value.otpauthUrl) : ''
  return svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}` : ''
})

async function loadTwoFactor() {
  twoFactorLoading.value = true
  try {
    twoFactor.value = await getTwoFactorStatus()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取两步验证状态失败。')
  } finally {
    twoFactorLoading.value = false
  }
}

async function openSetup() {
  setupData.value = null
  setupCode.value = ''
  recoveryCodes.value = []
  setupOpen.value = true
  setupLoading.value = true
  try {
    setupData.value = await setupTwoFactor()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '生成两步验证密钥失败。')
    setupOpen.value = false
  } finally {
    setupLoading.value = false
  }
}

async function confirmEnable() {
  if (enabling.value || !setupData.value) return
  const code = setupCode.value.replace(/\s/g, '')
  if (!/^\d{6}$/.test(code)) {
    toast.warning('请输入身份验证器中的 6 位验证码。')
    return
  }
  enabling.value = true
  try {
    const result = await enableTwoFactor(code)
    recoveryCodes.value = result.recoveryCodes ?? []
    setupData.value = null
    toast.success('两步验证已开启。')
    await loadTwoFactor()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '验证码无效，请重试。')
  } finally {
    enabling.value = false
  }
}

async function copyValue(value: string, message: string) {
  if (await copyText(value)) toast.success(message)
  else toast.warning('无法自动复制，请手动选择复制。')
}

function openDisable() {
  disableForm.value = { password: '', code: '' }
  disableOpen.value = true
}

async function confirmDisable() {
  if (disabling.value) return
  const code = disableForm.value.code.replace(/[\s-]/g, '')
  if (!disableForm.value.password || !code) {
    toast.warning('请输入登录密码和验证码。')
    return
  }
  disabling.value = true
  try {
    const { message } = await disableTwoFactor(disableForm.value.password, code)
    toast.success(message || '两步验证已关闭。')
    disableOpen.value = false
    await loadTwoFactor()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '关闭两步验证失败。')
  } finally {
    disabling.value = false
  }
}

// ── 安全审计日志（仅超管） ──

const auditLogs = ref<SecurityAuditLog[]>([])
const auditLoading = ref(false)
const auditLoaded = ref(false)

const ACTION_LABELS: Record<string, string> = {
  login_success: '登录成功',
  login_failed: '登录失败',
  rate_limited: '请求频率受限',
  password_changed: '修改密码',
  password_reset: '重置密码',
  '2fa_enabled': '开启两步验证',
  '2fa_disabled': '关闭两步验证',
  api_key_created: '创建 API 密钥',
  api_key_revoked: '撤销 API 密钥',
  json_restore: 'JSON 备份恢复',
  share_password_failed: '分享密码错误',
  tenant_active_changed: '变更租户状态',
  tenant_password_reset: '重置租户密码',
  passkey_registered: '注册通行密钥',
  passkey_deleted: '删除通行密钥',
  passkey_login: '通行密钥登录',
  '2fa_recovery_regenerated': '重置两步恢复码',
}

/** 将服务端事件标识翻译为中文，兼容大小写与点号写法，未知事件原样展示。 */
function actionLabel(action: string) {
  return ACTION_LABELS[action] ?? ACTION_LABELS[action.trim().toLowerCase().replace(/[.:-]/g, '_')] ?? action
}

function actionVariant(action: string): 'danger' | 'warning' | 'success' | 'default' {
  const key = action.toLowerCase()
  if (/fail|limited/.test(key)) return 'danger'
  if (/disabled|revoked|reset|restore|changed/.test(key)) return 'warning'
  if (/success|enabled|created/.test(key)) return 'success'
  return 'default'
}

function formatTime(value: string) {
  const time = new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : value + 'Z')
  return Number.isNaN(time.getTime()) ? value : time.toLocaleString()
}

async function loadAuditLogs() {
  if (!authStore.isSuperAdmin || auditLoading.value) return
  auditLoading.value = true
  try {
    auditLogs.value = await getSecurityAuditLogs(50)
    auditLoaded.value = true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取安全审计日志失败。')
  } finally {
    auditLoading.value = false
  }
}

// ── 通行密钥（Passkey / WebAuthn） ──

const passkeySupported = isPasskeySupported()
const passkeys = ref<PasskeyItem[]>([])
const passkeyDiagnostics = ref<PasskeyDiagnostics | null>(null)
const passkeysLoading = ref(false)
const passkeyName = ref('')
const passkeyRegistering = ref(false)
const passkeyDeletingId = ref('')
const editingPasskeyId = ref('')
const editingPasskeyName = ref('')
const renamingPasskey = ref(false)

async function loadPasskeys() {
  passkeysLoading.value = true
  try {
    const [list, diag] = await Promise.all([
      listPasskeys(),
      getPasskeyDiagnostics().catch(() => null),
    ])
    passkeys.value = list
    passkeyDiagnostics.value = diag
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取通行密钥列表失败。')
  } finally {
    passkeysLoading.value = false
  }
}

function startRenamePasskey(item: PasskeyItem) {
  editingPasskeyId.value = item.id
  editingPasskeyName.value = item.name || ''
}

function cancelRenamePasskey() {
  editingPasskeyId.value = ''
  editingPasskeyName.value = ''
}

async function confirmRenamePasskey(item: PasskeyItem) {
  if (renamingPasskey.value) return
  const trimmed = editingPasskeyName.value.trim()
  if (!trimmed || trimmed.length > 80) {
    toast.warning('名称长度需为 1 - 80 个字符。')
    return
  }
  renamingPasskey.value = true
  try {
    const updated = await renamePasskey(item.id, trimmed)
    passkeys.value = passkeys.value.map(entry => (entry.id === item.id ? updated : entry))
    cancelRenamePasskey()
    toast.success('通行密钥名称已更新。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '重命名失败。')
  } finally {
    renamingPasskey.value = false
  }
}

// ── 2FA 重生恢复码 ──
const regenOpen = ref(false)
const regenForm = ref({ password: '', code: '' })
const regenLoading = ref(false)

function openRegenCodes() {
  regenForm.value = { password: '', code: '' }
  regenOpen.value = true
}

async function confirmRegenCodes() {
  if (regenLoading.value) return
  const code = regenForm.value.code.replace(/\s/g, '')
  if (!regenForm.value.password || !/^\d{6}$/.test(code)) {
    toast.warning('请输入登录密码与当前 6 位动态验证码。')
    return
  }
  regenLoading.value = true
  try {
    const { recoveryCodes: fresh } = await regenerateRecoveryCodes(regenForm.value.password, code)
    regenOpen.value = false
    setupData.value = null
    recoveryCodes.value = fresh ?? []
    setupOpen.value = true
    toast.success('恢复码已重新生成，旧恢复码已失效。')
    await loadTwoFactor()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '重新生成恢复码失败。')
  } finally {
    regenLoading.value = false
  }
}

// ── 活跃登录设备会话管理 ──
const sessions = ref<ActiveSessionItem[]>([])
const sessionsLoading = ref(false)
const revokingSessionId = ref('')
const revokingOthers = ref(false)

function formatDeviceLabel(ua: string) {
  if (!ua) return '未知设备'
  const os = /Windows/i.test(ua) ? 'Windows' : /Macintosh|Mac OS/i.test(ua) ? 'macOS' : /iPhone|iPad/i.test(ua) ? 'iOS' : /Android/i.test(ua) ? 'Android' : /Linux/i.test(ua) ? 'Linux' : '未知系统'
  const browser = /Edg\//i.test(ua) ? 'Edge' : /Chrome\//i.test(ua) ? 'Chrome' : /Firefox\//i.test(ua) ? 'Firefox' : /Safari\//i.test(ua) ? 'Safari' : '浏览器'
  return `${os} · ${browser}`
}

async function loadSessions() {
  sessionsLoading.value = true
  try {
    sessions.value = await listActiveSessions()
  } catch {
    // 兼容未启会话管理的旧后端
  } finally {
    sessionsLoading.value = false
  }
}

async function handleRevokeSession(item: ActiveSessionItem) {
  if (revokingSessionId.value) return
  const confirmed = await confirmDialog({
    title: '下线设备',
    message: `确认将「${formatDeviceLabel(item.userAgent)} (${item.ip || '未知 IP'})」强制退出登录吗？`,
    confirmText: '强制下线',
    variant: 'danger',
  })
  if (!confirmed) return
  revokingSessionId.value = item.id
  try {
    await revokeSession(item.id)
    toast.success('该设备会话已失效。')
    await loadSessions()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '下线设备失败。')
  } finally {
    revokingSessionId.value = ''
  }
}

async function handleRevokeOthers() {
  if (revokingOthers.value) return
  const confirmed = await confirmDialog({
    title: '退出其他全部设备',
    message: '将撤销除当前设备外的全部活跃登录会话，其他设备需重新登录。确认继续？',
    confirmText: '全部退出',
    variant: 'danger',
  })
  if (!confirmed) return
  revokingOthers.value = true
  try {
    const { revoked } = await revokeOtherSessions()
    toast.success(`已退出其他 ${revoked} 台设备。`)
    await loadSessions()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '操作失败。')
  } finally {
    revokingOthers.value = false
  }
}

async function handleRegisterPasskey() {
  if (passkeyRegistering.value) return
  if (!passkeySupported) {
    toast.warning('当前浏览器不支持通行密钥（Passkey）。')
    return
  }
  passkeyRegistering.value = true
  try {
    const options = await getPasskeyRegisterOptions()
    const attestation = await createPasskeyCredential(options)
    const name = passkeyName.value.trim() || undefined
    await verifyPasskeyRegister({ ...attestation, name })
    passkeyName.value = ''
    toast.success('通行密钥已添加，下次登录可直接使用指纹或面容免密登录。')
    await loadPasskeys()
  } catch (error) {
    toast.error(formatPasskeyError(error, '添加通行密钥失败，请确认使用 HTTPS 或 localhost 访问。'))
  } finally {
    passkeyRegistering.value = false
  }
}

async function handleDeletePasskey(item: PasskeyItem) {
  if (passkeyDeletingId.value) return
  const confirmed = await confirmDialog({
    title: '删除通行密钥',
    message: `确认删除通行密钥「${item.name || '未命名设备'}」吗？删除后该设备将无法继续免密登录。`,
    confirmText: '删除',
    variant: 'danger',
  })
  if (!confirmed) return
  passkeyDeletingId.value = item.id
  try {
    await deletePasskey(item.id)
    toast.success('通行密钥已删除。')
    await loadPasskeys()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '删除通行密钥失败。')
  } finally {
    passkeyDeletingId.value = ''
  }
}

// ── 隐私分类解锁密码 ──
const privacyPinConfigured = ref(false)
const privacyCurrentPassword = ref('')
const privacyPin = ref('')
const privacySaving = ref(false)

async function loadPrivacyPin() {
  try {
    const res = await getPrivacyPinStatus()
    privacyPinConfigured.value = Boolean(res.configured)
  } catch { /* ignore */ }
}

async function handleSavePrivacyPin(clear = false) {
  if (privacySaving.value) return
  if (!privacyCurrentPassword.value.trim()) {
    toast.warning('请先输入当前登录密码以验证身份。')
    return
  }
  if (!clear && (privacyPin.value.trim().length < 4 || privacyPin.value.trim().length > 32)) {
    toast.warning('隐私解锁密码长度需为 4 到 32 位。')
    return
  }
  privacySaving.value = true
  try {
    const res = await updatePrivacyPin({
      currentPassword: privacyCurrentPassword.value,
      pin: clear ? '' : privacyPin.value.trim(),
    })
    privacyPinConfigured.value = Boolean(res.configured)
    privacyCurrentPassword.value = ''
    privacyPin.value = ''
    toast.success(clear ? '已清除独立隐私密码。' : '隐私解锁密码已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '更新隐私解锁密码失败。')
  } finally {
    privacySaving.value = false
  }
}

// ── 异常告警推送（仅超管） ──
const notifyConfig = ref<NotificationConfig & { webhookUrl: string; clearWebhookUrl: boolean }>({
  enabled: false,
  webhookType: 'generic',
  hasWebhookUrl: false,
  webhookUrlMasked: '',
  telegramChatId: '',
  notifyEmail: '',
  onDeadLink: true,
  onBackupFail: true,
  onNewLogin: false,
  webhookUrl: '',
  clearWebhookUrl: false,
})
const notifySaving = ref(false)
const notifyTesting = ref(false)
const webhookTypeOptions: Array<{ value: NotificationWebhookType; label: string }> = [
  { value: 'generic', label: '通用 JSON Webhook' },
  { value: 'bark', label: 'Bark 推送' },
  { value: 'feishu', label: '飞书群机器人' },
  { value: 'wecom', label: '企业微信机器人' },
  { value: 'telegram', label: 'Telegram Bot' },
]

async function loadNotifications() {
  if (!authStore.isSuperAdmin) return
  try {
    const cfg = await getNotificationConfig()
    notifyConfig.value = { ...cfg, webhookUrl: '', clearWebhookUrl: false }
  } catch { /* ignore */ }
}

async function handleSaveNotifications(clearWebhook = false) {
  if (notifySaving.value) return
  notifySaving.value = true
  try {
    const saved = await updateNotificationConfig({
      enabled: notifyConfig.value.enabled,
      webhookType: notifyConfig.value.webhookType,
      webhookUrl: clearWebhook ? undefined : (notifyConfig.value.webhookUrl.trim() || undefined),
      clearWebhookUrl: clearWebhook,
      telegramChatId: notifyConfig.value.telegramChatId.trim() || undefined,
      notifyEmail: notifyConfig.value.notifyEmail.trim() || undefined,
      onDeadLink: notifyConfig.value.onDeadLink,
      onBackupFail: notifyConfig.value.onBackupFail,
      onNewLogin: notifyConfig.value.onNewLogin,
    })
    notifyConfig.value = { ...saved, webhookUrl: '', clearWebhookUrl: false }
    toast.success('告警通知配置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '保存告警配置失败。')
  } finally {
    notifySaving.value = false
  }
}

async function handleTestNotification() {
  if (notifyTesting.value) return
  notifyTesting.value = true
  try {
    const res = await testNotificationConfig()
    if (res.ok) toast.success(res.message || '测试告警已发送。')
    else toast.error(res.message || '测试告警发送失败。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '测试告警发送失败。')
  } finally {
    notifyTesting.value = false
  }
}

onMounted(() => {
  void loadTwoFactor()
  void loadPasskeys()
  void loadSessions()
  void loadPrivacyPin()
  void load()
  void loadNotifications()
  void loadAuditLogs()
})

const cardClass = 'relative rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-4xl grid-cols-1 gap-4 sm:gap-5">
    <header class="flex flex-col gap-3">
      <div>
        <h1 class="text-xl font-semibold tracking-tight text-[var(--ui-text)] sm:text-2xl">安全设置</h1>
        <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">
          {{ authStore.isSuperAdmin ? '管理登录验证、活跃设备、私密解锁密码、邮件与异常告警以及审计日志。' : '管理两步验证、通行密钥、活跃设备与私密分类解锁密码。' }}
        </p>
      </div>
      <div
        role="tablist"
        aria-label="安全设置分组"
        class="inline-flex w-full flex-wrap gap-1 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-1 sm:w-fit"
      >
        <button
          v-for="tab in securityTabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :class="cn(
            'inline-flex h-8.5 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-[9px] px-3 text-[13px] font-medium transition-all sm:flex-none',
            activeTab === tab.id
              ? 'bg-[var(--ui-surface)] font-semibold text-[var(--ui-accent)] shadow-2xs'
              : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]',
          )"
          @click="selectTab(tab.id)"
        >
          <span>{{ tab.label }}</span>
        </button>
      </div>
    </header>

    <!-- 两步验证（所有用户可见） -->
    <section v-show="activeTab === 'auth'" :class="cardClass" aria-labelledby="twofa-title">
      <UiSpinner v-if="twoFactorLoading && !twoFactor" overlay label="正在读取状态…" />
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><ShieldCheck class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="twofa-title" class="text-[15px] font-semibold text-[var(--ui-text)]">两步验证 (2FA)</h2>
            <p :class="hintClass">登录时除密码外，还需输入身份验证器 App（如 Google Authenticator、Microsoft Authenticator）生成的动态码。</p>
          </div>
        </div>
        <UiBadge v-if="twoFactor" :variant="twoFactor.enabled ? 'success' : 'default'" dot>{{ twoFactor.enabled ? '已开启' : '未开启' }}</UiBadge>
      </div>
      <div class="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-6">
        <p v-if="twoFactor?.enabled" class="text-[13px] text-[var(--ui-text-muted)]">
          剩余恢复码
          <strong :class="twoFactor.recoveryCodesRemaining <= 2 ? 'text-[var(--ui-danger)]' : 'text-[var(--ui-text)]'">{{ twoFactor.recoveryCodesRemaining }}</strong>
          个。恢复码可在手机丢失时代替动态码登录，每个仅能使用一次。
        </p>
        <p v-else class="text-[13px] text-[var(--ui-text-muted)]">尚未开启两步验证，建议立即开启以防密码泄露。</p>
        <div v-if="twoFactor?.enabled" class="flex flex-wrap items-center gap-2 shrink-0">
          <UiButton variant="outline" class="max-sm:min-h-10" @click="openRegenCodes">
            <KeyRound class="size-4" aria-hidden="true" />重新生成恢复码
          </UiButton>
          <UiButton variant="danger-outline" class="max-sm:min-h-10" @click="openDisable">
            <ShieldOff class="size-4" aria-hidden="true" />关闭两步验证
          </UiButton>
        </div>
        <UiButton v-else variant="primary" class="shrink-0 max-sm:min-h-10" :disabled="!twoFactor" @click="openSetup">
          <ShieldCheck class="size-4" aria-hidden="true" />开启两步验证
        </UiButton>
      </div>
    </section>

    <!-- 通行密钥（Passkey / WebAuthn，所有用户可见） -->
    <section v-show="activeTab === 'auth'" :class="cardClass" aria-labelledby="passkey-title">
      <UiSpinner v-if="passkeysLoading && !passkeys.length" overlay label="正在读取通行密钥…" />
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Fingerprint class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="passkey-title" class="text-[15px] font-semibold text-[var(--ui-text)]">通行密钥 (Passkey)</h2>
            <p :class="hintClass">使用 Windows Hello、Touch ID、Face ID 或硬件安全密钥免密登录，无需输入密码和动态验证码。</p>
          </div>
        </div>
        <UiBadge :variant="passkeys.length ? 'success' : 'default'" dot>{{ passkeys.length ? `已绑定 ${passkeys.length} 个` : '未绑定' }}</UiBadge>
      </div>
      <div class="grid gap-4 p-4 sm:p-6">
        <div
          v-if="passkeyDiagnostics"
          class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3.5 py-2.5 text-xs"
        >
          <div class="min-w-0">
            <span class="font-medium text-[var(--ui-text)]">当前识别站点：</span>
            <code class="font-mono text-[var(--ui-text-muted)]">{{ passkeyDiagnostics.effectiveOrigin || '未配置' }}</code>
            <span class="ml-2 text-[var(--ui-text-subtle)]">RP ID: <code>{{ passkeyDiagnostics.effectiveRpId || '—' }}</code></span>
          </div>
          <UiBadge :variant="passkeyDiagnostics.httpsReady ? 'success' : 'warning'" dot>
            {{ passkeyDiagnostics.httpsReady ? 'HTTPS 就绪' : '反代/HTTPS 未就绪' }}
          </UiBadge>
          <p v-if="!passkeyDiagnostics.httpsReady && passkeyDiagnostics.hint" class="w-full text-[var(--ui-warning)]">
            {{ passkeyDiagnostics.hint }}
          </p>
        </div>
        <UiAlert
          v-if="!passkeySupported"
          variant="warning"
          description="当前浏览器或非 HTTPS 环境不支持 WebAuthn 通行密钥，请使用现代浏览器并通过 HTTPS 或 localhost 访问。"
        />
        <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center">
          <UiInput
            v-model="passkeyName"
            :disabled="!passkeySupported || passkeyRegistering"
            :maxlength="60"
            placeholder="设备名称（可选，例如：MacBook Touch ID / 办公室电脑）"
            aria-label="通行密钥设备名称"
            class="min-w-0 max-sm:h-11 max-sm:text-base sm:flex-1"
            @enter="handleRegisterPasskey"
          />
          <UiButton
            variant="primary"
            class="shrink-0 max-sm:min-h-10"
            :loading="passkeyRegistering"
            :disabled="!passkeySupported"
            @click="handleRegisterPasskey"
          >
            <Plus v-if="!passkeyRegistering" class="size-4" aria-hidden="true" />添加通行密钥
          </UiButton>
        </div>

        <ul v-if="passkeys.length" class="divide-y divide-[var(--ui-border)] rounded-xl border border-[var(--ui-border)]">
          <li
            v-for="item in passkeys"
            :key="item.id"
            class="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
          >
            <div v-if="editingPasskeyId === item.id" class="flex min-w-0 flex-1 items-center gap-2">
              <UiInput v-model="editingPasskeyName" :maxlength="80" class="h-8 flex-1" @enter="confirmRenamePasskey(item)" />
              <UiButton size="icon" variant="primary" class="size-8" :loading="renamingPasskey" aria-label="保存名称" @click="confirmRenamePasskey(item)">
                <Check v-if="!renamingPasskey" class="size-3.5" aria-hidden="true" />
              </UiButton>
              <UiButton size="icon" variant="ghost" class="size-8" :disabled="renamingPasskey" aria-label="取消" @click="cancelRenamePasskey">
                <X class="size-3.5" aria-hidden="true" />
              </UiButton>
            </div>
            <div v-else class="min-w-0">
              <p class="truncate text-[13px] font-medium text-[var(--ui-text)]">{{ item.name || '未命名通行密钥' }}</p>
              <p class="mt-0.5 text-xs text-[var(--ui-text-subtle)]">
                添加于 {{ formatTime(item.createdAt) }}
                <template v-if="item.lastUsedAt"> · 最近使用 {{ formatTime(item.lastUsedAt) }}</template>
              </p>
            </div>
            <div v-if="editingPasskeyId !== item.id" class="flex items-center gap-1.5">
              <UiButton size="sm" variant="ghost" aria-label="重命名通行密钥" @click="startRenamePasskey(item)">
                <Pencil class="size-3.5" aria-hidden="true" />改名
              </UiButton>
              <UiButton
                size="sm"
                variant="danger-outline"
                :loading="passkeyDeletingId === item.id"
                :disabled="Boolean(passkeyDeletingId && passkeyDeletingId !== item.id)"
                @click="handleDeletePasskey(item)"
              >
                <Trash2 v-if="passkeyDeletingId !== item.id" class="size-3.5" aria-hidden="true" />删除
              </UiButton>
            </div>
          </li>
        </ul>
        <p v-else-if="!passkeysLoading" :class="hintClass">暂未绑定通行密钥。添加后即可在登录页一键使用指纹、面容或安全密钥登录。</p>
      </div>
    </section>

    <!-- 活跃登录设备（所有用户可见） -->
    <section v-show="activeTab === 'auth'" :class="cardClass" aria-labelledby="sessions-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Laptop class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="sessions-title" class="text-[15px] font-semibold text-[var(--ui-text)]">活跃登录设备</h2>
            <p :class="hintClass">查看当前账号所有未过期的登录设备，可随时将异常或闲置设备强制下线。</p>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <UiButton v-if="sessions.filter(s => !s.current).length" size="sm" variant="danger-outline" :loading="revokingOthers" @click="handleRevokeOthers">
            <LogOut v-if="!revokingOthers" class="size-3.5" aria-hidden="true" />退出其他设备
          </UiButton>
          <UiButton size="sm" variant="ghost" :loading="sessionsLoading" @click="loadSessions">
            <RefreshCw v-if="!sessionsLoading" class="size-3.5" aria-hidden="true" />
          </UiButton>
        </div>
      </div>
      <div class="relative min-h-20 p-4 sm:p-6">
        <UiSpinner v-if="sessionsLoading && !sessions.length" overlay label="正在读取活跃会话…" />
        <ul v-if="sessions.length" class="divide-y divide-[var(--ui-border)] rounded-xl border border-[var(--ui-border)]">
          <li v-for="item in sessions" :key="item.id" class="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-[13px] font-medium text-[var(--ui-text)]">{{ formatDeviceLabel(item.userAgent) }}</span>
                <UiBadge v-if="item.current" variant="success" dot>当前设备</UiBadge>
                <span v-if="item.ip" class="font-mono text-xs text-[var(--ui-text-subtle)]">{{ item.ip }}</span>
              </div>
              <p class="mt-0.5 text-xs text-[var(--ui-text-subtle)]">
                登录于 {{ formatTime(item.createdAt) }} · 最近活跃 {{ formatTime(item.lastSeenAt) }}
              </p>
            </div>
            <UiButton
              v-if="!item.current"
              size="sm"
              variant="danger-outline"
              :loading="revokingSessionId === item.id"
              :disabled="Boolean(revokingSessionId && revokingSessionId !== item.id)"
              @click="handleRevokeSession(item)"
            >
              <LogOut v-if="revokingSessionId !== item.id" class="size-3.5" aria-hidden="true" />下线
            </UiButton>
          </li>
        </ul>
        <p v-else-if="!sessionsLoading" :class="hintClass">当前会话未记录设备列表，重新登录后将自动记录。</p>
      </div>
    </section>

    <!-- 隐私分类解锁密码（所有用户可见） -->
    <section v-show="activeTab === 'privacy'" :class="cardClass" aria-labelledby="privacy-pin-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Lock class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="privacy-pin-title" class="text-[15px] font-semibold text-[var(--ui-text)]">私密分类解锁密码</h2>
            <p :class="hintClass">设置后在首页按 <kbd class="rounded border border-[var(--ui-border)] px-1 font-mono text-[11px]">Ctrl+Shift+P</kbd> 或点击锁图标输入此密码即可展开私密分类；未设置时使用账号登录密码解锁。</p>
          </div>
        </div>
        <UiBadge :variant="privacyPinConfigured ? 'success' : 'default'" dot>{{ privacyPinConfigured ? '已设置独立 PIN' : '沿用登录密码' }}</UiBadge>
      </div>
      <form @submit.prevent="handleSavePrivacyPin(false)">
        <div class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:p-6">
          <div class="grid content-start gap-1.5">
            <label for="privacy-cur-pwd" :class="labelClass">当前登录密码</label>
            <UiInput id="privacy-cur-pwd" v-model="privacyCurrentPassword" type="password" autocomplete="current-password" placeholder="验证身份" />
          </div>
          <div class="grid content-start gap-1.5">
            <label for="privacy-new-pin" :class="labelClass">新隐私密码（4 - 32 位）</label>
            <UiInput id="privacy-new-pin" v-model="privacyPin" type="password" autocomplete="off" placeholder="输入独立解锁密码" />
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-end gap-2 rounded-b-2xl border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6">
          <UiButton v-if="privacyPinConfigured" type="button" variant="outline" size="sm" :disabled="privacySaving" @click="handleSavePrivacyPin(true)">
            清除独立 PIN
          </UiButton>
          <UiButton type="submit" variant="primary" size="sm" :loading="privacySaving">
            <Save v-if="!privacySaving" class="size-3.5" aria-hidden="true" />保存隐私密码
          </UiButton>
        </div>
      </form>
    </section>

    <template v-if="authStore.isSuperAdmin">
    <UiAlert v-if="!loading && !ready && activeTab === 'alerts'" variant="danger" title="SMTP 配置读取失败，请重新加载后再保存。">
      <template #action><UiButton size="sm" @click="load">重试</UiButton></template>
    </UiAlert>

    <!-- SMTP settings -->
    <form v-show="activeTab === 'alerts'" :class="cardClass" :inert="!ready" aria-labelledby="smtp-title" @submit.prevent="handleSave">
      <UiSpinner v-if="loading" overlay label="正在读取配置…" />
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Mail class="size-4" aria-hidden="true" /></span>
          <div>
            <h2 id="smtp-title" class="text-[15px] font-semibold text-[var(--ui-text)]">邮件服务 (SMTP)</h2>
            <p :class="hintClass">用于发送找回密码等系统邮件。</p>
          </div>
        </div>
        <UiBadge v-if="hasExistingPassword" variant="success" dot>已配置密码</UiBadge>
      </div>

      <div class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:gap-5 sm:p-6">
        <div class="grid content-start gap-1.5 sm:col-span-2">
          <label for="smtp-host" :class="labelClass">SMTP 服务器</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-host" v-model="form.host" placeholder="例如 smtp.qq.com" autocomplete="off" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-port" :class="labelClass">端口</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-port" v-model="portModel" type="number" :min="1" :max="65535" placeholder="465" />
          <p :class="hintClass">SSL 常用 465，STARTTLS 常用 587。</p>
        </div>
        <div class="grid content-start gap-1.5">
          <span :class="labelClass">加密连接</span>
          <div class="flex items-center sm:h-9">
            <UiSwitch class="max-sm:min-h-10" v-model="form.useSsl" active-text="使用 SSL" inactive-text="不使用 SSL" />
          </div>
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-username" :class="labelClass">用户名</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-username" v-model="form.username" placeholder="SMTP 登录用户名" autocomplete="off" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-password" :class="labelClass">{{ hasExistingPassword ? '密码（留空则不修改）' : '密码' }}</label>
          <UiInput
            id="smtp-password"
            class="max-sm:h-11 max-sm:text-base max-sm:[&_button]:size-10 max-sm:[&_button]:mr-0"
            v-model="form.password"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="hasExistingPassword ? '留空则保持原密码不变' : '请输入密码'"
          >
            <template #prefix><Lock class="size-3.5" aria-hidden="true" /></template>
          </UiInput>
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-from-email" :class="labelClass">发件人邮箱</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-from-email" v-model="form.fromEmail" placeholder="留空则使用用户名作为发件人" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-from-name" :class="labelClass">发件人名称</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-from-name" v-model="form.fromName" placeholder="NestHub" />
        </div>
      </div>

      <div class="flex justify-end border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6 rounded-b-2xl">
        <UiButton class="max-sm:min-h-10 max-sm:w-full" type="submit" variant="primary" :loading="saving" :disabled="!ready">
          <Save v-if="!saving" class="size-4" aria-hidden="true" />保存配置
        </UiButton>
      </div>
    </form>

    <!-- Test email -->
    <section v-show="activeTab === 'alerts'" :class="cardClass" aria-labelledby="smtp-test-title">
      <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]"><Send class="size-4" aria-hidden="true" /></span>
        <div>
          <h2 id="smtp-test-title" class="text-[15px] font-semibold text-[var(--ui-text)]">发送测试邮件</h2>
          <p v-if="hasChanges" role="status" class="text-xs text-[var(--ui-warning)]">有未保存的更改。测试邮件将使用上次保存的配置。</p>
          <p v-else :class="hintClass">保存配置后，输入邮箱地址以测试邮件发送是否正常。</p>
        </div>
      </div>
      <div class="flex flex-col gap-3 p-4 sm:flex-row sm:p-6">
        <UiInput
          v-model="testEmail"
          :disabled="!ready"
          type="email"
          placeholder="请输入邮箱地址"
          aria-label="测试邮箱地址"
          class="min-w-0 max-sm:h-11 max-sm:text-base sm:flex-1"
          @enter="handleTest"
        >
          <template #prefix><Mail class="size-3.5" aria-hidden="true" /></template>
        </UiInput>
        <UiButton variant="outline" :loading="sending" :disabled="!ready || saving" class="shrink-0 max-sm:min-h-10" @click="handleTest">
          <Send v-if="!sending" class="size-4" aria-hidden="true" />发送测试邮件
        </UiButton>
      </div>
    </section>

    <!-- 安全审计日志 -->
    <section v-show="activeTab === 'audit'" :class="cardClass" aria-labelledby="audit-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]"><History class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="audit-title" class="text-[15px] font-semibold text-[var(--ui-text)]">安全审计日志</h2>
            <p :class="hintClass">最近 50 条登录、密码、两步验证等安全相关事件。</p>
          </div>
        </div>
        <UiButton size="sm" class="max-sm:min-h-10" :loading="auditLoading" @click="loadAuditLogs">
          <RefreshCw v-if="!auditLoading" class="size-3.5" aria-hidden="true" />刷新
        </UiButton>
      </div>
      <div class="relative min-h-24">
        <UiSpinner v-if="auditLoading && !auditLogs.length" overlay label="正在加载日志…" />
        <div v-if="auditLogs.length" class="hidden max-h-[60vh] overflow-auto md:block">
          <table class="w-full text-left text-[13px] tabular-nums">
            <thead class="sticky top-0 z-10 bg-[var(--ui-subtle)] text-xs text-[var(--ui-text-muted)] [&_th]:px-4 [&_th]:py-2.5 [&_th]:font-medium">
              <tr>
                <th scope="col" class="whitespace-nowrap">时间</th>
                <th scope="col">操作者</th>
                <th scope="col">事件</th>
                <th scope="col">详情</th>
                <th scope="col" class="whitespace-nowrap">IP</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-[var(--ui-border)] [&_td]:px-4 [&_td]:py-2.5 [&_td]:align-top">
              <tr v-for="log in auditLogs" :key="log.id" class="hover:bg-[var(--ui-hover)]">
                <td class="whitespace-nowrap text-xs text-[var(--ui-text-muted)]">{{ formatTime(log.createdAt) }}</td>
                <td class="max-w-48 truncate" :title="log.actorEmail || ''">{{ log.actorEmail || '—' }}</td>
                <td class="whitespace-nowrap"><UiBadge :variant="actionVariant(log.action)" :title="log.action">{{ actionLabel(log.action) }}</UiBadge></td>
                <td class="max-w-72 break-all text-xs text-[var(--ui-text-muted)]">{{ log.detail || '—' }}</td>
                <td class="whitespace-nowrap font-mono text-xs text-[var(--ui-text-muted)]">{{ log.ip || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <ul v-if="auditLogs.length" class="divide-y divide-[var(--ui-border)] md:hidden">
          <li v-for="log in auditLogs" :key="log.id" class="grid min-w-0 gap-1.5 px-4 py-3 text-[13px]">
            <div class="flex min-w-0 flex-wrap items-center justify-between gap-2">
              <UiBadge :variant="actionVariant(log.action)" :title="log.action">{{ actionLabel(log.action) }}</UiBadge>
              <span class="text-xs tabular-nums text-[var(--ui-text-subtle)]">{{ formatTime(log.createdAt) }}</span>
            </div>
            <p class="min-w-0 truncate font-medium" :title="log.actorEmail || ''">{{ log.actorEmail || '未知操作者' }}</p>
            <p v-if="log.detail" class="min-w-0 break-all text-xs text-[var(--ui-text-muted)]">{{ log.detail }}</p>
            <p v-if="log.ip" class="font-mono text-xs text-[var(--ui-text-subtle)]">IP {{ log.ip }}</p>
          </li>
        </ul>
        <UiEmpty v-if="auditLoaded && !auditLogs.length && !auditLoading" title="暂无审计日志" description="发生登录、修改密码等安全事件后会记录在这里。" />
      </div>
    </section>

    <!-- 异常告警推送（超管） -->
    <section v-show="activeTab === 'alerts'" :class="cardClass" aria-labelledby="notify-title">
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Bell class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="notify-title" class="text-[15px] font-semibold text-[var(--ui-text)]">异常告警推送</h2>
            <p :class="hintClass">当定时巡检发现死链、自动备份失败或出现新设备登录时，自动推送告警到 Webhook 或邮箱。</p>
          </div>
        </div>
        <UiBadge :variant="notifyConfig.enabled ? 'success' : 'default'" dot>{{ notifyConfig.enabled ? '已开启' : '未开启' }}</UiBadge>
      </div>
      <div class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:p-6">
        <div class="flex items-center justify-between gap-3 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:col-span-2">
          <div>
            <p :class="labelClass">启用告警通知</p>
            <p :class="hintClass">异步发送，不阻塞正常业务请求。</p>
          </div>
          <UiSwitch v-model="notifyConfig.enabled" active-text="开启" inactive-text="关闭" />
        </div>
        <div class="grid gap-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">通道类型</label>
          <UiSelect v-model="notifyConfig.webhookType" :options="webhookTypeOptions" />
        </div>
        <div class="grid gap-1.5">
          <label for="notify-email" :class="labelClass">告警邮箱（可选，复用上方 SMTP）</label>
          <UiInput id="notify-email" v-model="notifyConfig.notifyEmail" type="email" placeholder="alert@example.com" />
        </div>
        <div class="grid gap-1.5 sm:col-span-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label for="notify-webhook" :class="labelClass">Webhook 地址</label>
            <span v-if="notifyConfig.hasWebhookUrl" class="max-w-full truncate font-mono text-xs text-[var(--ui-text-subtle)]">已保存：{{ notifyConfig.webhookUrlMasked }}</span>
          </div>
          <UiInput
            id="notify-webhook"
            v-model="notifyConfig.webhookUrl"
            type="url"
            autocomplete="off"
            :placeholder="notifyConfig.hasWebhookUrl ? '留空保持当前 Webhook 地址' : 'https://...'"
          />
        </div>
        <div v-if="notifyConfig.webhookType === 'telegram'" class="grid gap-1.5 sm:col-span-2">
          <label for="notify-tg-chat" :class="labelClass">Telegram Chat ID</label>
          <UiInput id="notify-tg-chat" v-model="notifyConfig.telegramChatId" placeholder="例如 -1001234567890" />
        </div>
        <div class="grid grid-cols-1 gap-2.5 pt-1 sm:col-span-2 sm:grid-cols-3">
          <div class="flex items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5">
            <span class="text-xs font-medium text-[var(--ui-text)]">发现死链告警</span>
            <UiSwitch v-model="notifyConfig.onDeadLink" />
          </div>
          <div class="flex items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5">
            <span class="text-xs font-medium text-[var(--ui-text)]">备份失败告警</span>
            <UiSwitch v-model="notifyConfig.onBackupFail" />
          </div>
          <div class="flex items-center justify-between gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5">
            <span class="text-xs font-medium text-[var(--ui-text)]">新设备登录告警</span>
            <UiSwitch v-model="notifyConfig.onNewLogin" />
          </div>
        </div>
      </div>
      <div class="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6 rounded-b-2xl">
        <UiButton variant="outline" size="sm" :loading="notifyTesting" :disabled="!notifyConfig.enabled" @click="handleTestNotification">
          <Send v-if="!notifyTesting" class="size-3.5" aria-hidden="true" />发送测试告警
        </UiButton>
        <div class="flex items-center gap-2">
          <UiButton v-if="notifyConfig.hasWebhookUrl" variant="ghost" size="sm" :disabled="notifySaving" @click="handleSaveNotifications(true)">
            清除 Webhook
          </UiButton>
          <UiButton variant="primary" size="sm" :loading="notifySaving" @click="handleSaveNotifications(false)">
            <Save v-if="!notifySaving" class="size-3.5" aria-hidden="true" />保存告警设置
          </UiButton>
        </div>
      </div>
    </section>
    </template>

    <!-- 开启两步验证 -->
    <UiDialog
      v-model:open="setupOpen"
      :title="recoveryCodes.length ? '保存恢复码' : '开启两步验证'"
      :description="recoveryCodes.length ? '恢复码只显示这一次，请立即保存到安全的位置。' : '使用身份验证器 App 扫描二维码，然后输入生成的 6 位验证码。'"
      max-width="440px"
      :prevent-close="enabling"
      :close-on-backdrop="false"
    >
      <div v-if="recoveryCodes.length" class="grid gap-3">
        <ul class="grid grid-cols-2 gap-2 rounded-xl bg-[var(--ui-subtle)] p-3 font-mono text-sm tracking-wider">
          <li v-for="code in recoveryCodes" :key="code" class="min-w-0 truncate text-center">{{ code }}</li>
        </ul>
        <UiAlert variant="warning" description="每个恢复码只能使用一次。手机丢失时可在登录验证步骤输入恢复码代替动态码。" />
      </div>
      <div v-else class="relative grid min-h-40 gap-4">
        <UiSpinner v-if="setupLoading" overlay label="正在生成密钥…" />
        <template v-if="setupData">
          <div class="mx-auto grid size-48 place-items-center rounded-xl border border-[var(--ui-border)] bg-white p-2">
            <img v-if="setupQr" :src="setupQr" alt="两步验证二维码" class="size-full" />
            <p v-else class="text-center text-xs text-[var(--ui-text-muted)]">二维码生成失败，请手动输入密钥。</p>
          </div>
          <div class="grid gap-1.5">
            <span :class="labelClass">无法扫码？手动输入密钥</span>
            <div class="flex min-w-0 items-center gap-2 rounded-lg border border-[var(--ui-border)] bg-[var(--ui-subtle)] py-1 pr-1 pl-3">
              <code class="min-w-0 flex-1 break-all font-mono text-xs">{{ setupData.secret }}</code>
              <UiButton size="icon" variant="ghost" aria-label="复制密钥" title="复制密钥" @click="copyValue(setupData.secret, '密钥已复制。')"><Copy class="size-4" /></UiButton>
            </div>
          </div>
          <form id="twofa-enable-form" class="grid gap-1.5" @submit.prevent="confirmEnable">
            <label for="twofa-code" :class="labelClass">6 位验证码</label>
            <UiInput id="twofa-code" v-model="setupCode" class="max-sm:h-11 max-sm:text-base [&_input]:font-mono [&_input]:tracking-[0.3em]" :maxlength="7" autocomplete="one-time-code" placeholder="123456">
              <template #prefix><KeyRound class="size-4" /></template>
            </UiInput>
          </form>
        </template>
      </div>
      <template #footer>
        <template v-if="recoveryCodes.length">
          <UiButton class="max-sm:min-h-10" @click="copyValue(recoveryCodes.join('\n'), '恢复码已复制。')"><Copy class="size-4" />复制全部</UiButton>
          <UiButton variant="primary" class="max-sm:min-h-10" @click="setupOpen = false">我已保存</UiButton>
        </template>
        <template v-else>
          <UiButton class="max-sm:min-h-10" :disabled="enabling" @click="setupOpen = false">取消</UiButton>
          <UiButton type="submit" form="twofa-enable-form" variant="primary" class="max-sm:min-h-10" :loading="enabling" :disabled="!setupData">确认开启</UiButton>
        </template>
      </template>
    </UiDialog>

    <!-- 关闭两步验证 -->
    <UiDialog v-model:open="disableOpen" title="关闭两步验证" description="请输入登录密码以及当前动态验证码（或恢复码）以确认身份。" max-width="420px" :prevent-close="disabling">
      <form id="twofa-disable-form" class="grid gap-4" @submit.prevent="confirmDisable">
        <div class="grid gap-1.5">
          <label for="twofa-disable-password" :class="labelClass">登录密码</label>
          <UiInput id="twofa-disable-password" v-model="disableForm.password" class="max-sm:h-11 max-sm:text-base max-sm:[&_button]:size-10 max-sm:[&_button]:mr-0" type="password" show-password autocomplete="current-password" placeholder="请输入登录密码">
            <template #prefix><Lock class="size-4" /></template>
          </UiInput>
        </div>
        <div class="grid gap-1.5">
          <label for="twofa-disable-code" :class="labelClass">验证码</label>
          <UiInput id="twofa-disable-code" v-model="disableForm.code" class="max-sm:h-11 max-sm:text-base [&_input]:font-mono [&_input]:tracking-[0.2em]" :maxlength="12" autocomplete="one-time-code" placeholder="6 位动态码或 8 位恢复码">
            <template #prefix><KeyRound class="size-4" /></template>
          </UiInput>
        </div>
      </form>
      <template #footer>
        <UiButton class="max-sm:min-h-10" :disabled="disabling" @click="disableOpen = false">取消</UiButton>
        <UiButton type="submit" form="twofa-disable-form" variant="danger" class="max-sm:min-h-10" :loading="disabling">确认关闭</UiButton>
      </template>
    </UiDialog>

    <!-- 重新生成恢复码 -->
    <UiDialog v-model:open="regenOpen" title="重新生成恢复码" description="验证密码和当前 6 位动态码后，将生成 8 个新恢复码并立即作废原有恢复码。" max-width="420px" :prevent-close="regenLoading">
      <form id="twofa-regen-form" class="grid gap-4" @submit.prevent="confirmRegenCodes">
        <div class="grid gap-1.5">
          <label for="twofa-regen-password" :class="labelClass">登录密码</label>
          <UiInput id="twofa-regen-password" v-model="regenForm.password" class="max-sm:h-11 max-sm:text-base" type="password" show-password autocomplete="current-password" placeholder="请输入登录密码">
            <template #prefix><Lock class="size-4" /></template>
          </UiInput>
        </div>
        <div class="grid gap-1.5">
          <label for="twofa-regen-code" :class="labelClass">6 位动态验证码</label>
          <UiInput id="twofa-regen-code" v-model="regenForm.code" class="max-sm:h-11 max-sm:text-base [&_input]:font-mono [&_input]:tracking-[0.2em]" :maxlength="7" autocomplete="one-time-code" placeholder="123456">
            <template #prefix><KeyRound class="size-4" /></template>
          </UiInput>
        </div>
      </form>
      <template #footer>
        <UiButton class="max-sm:min-h-10" :disabled="regenLoading" @click="regenOpen = false">取消</UiButton>
        <UiButton type="submit" form="twofa-regen-form" variant="primary" class="max-sm:min-h-10" :loading="regenLoading">生成新恢复码</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
