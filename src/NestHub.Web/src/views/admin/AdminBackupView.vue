<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Bookmark, Check, CloudUpload, Download, FileJson, HardDrive, Lock, Play, PlugZap, RefreshCw, Save, Upload } from 'lucide-vue-next'
import {
  exportBackup,
  exportBookmarkHtml,
  getBackupConfig,
  listServerBackupFiles,
  previewRestore,
  previewServerBackupFile,
  restoreBackup,
  restoreServerBackupFile,
  runBackupNow,
  testBackupWebdav,
  updateBackupConfig,
} from '@/api/admin'
import { UiAlert, UiBadge, UiButton, UiInput, UiSelect, UiSpinner, UiSwitch } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { useAuthStore } from '@/stores/auth'
import { notifyPortalDataChanged } from '@/lib/portalEvents'
import type { RestoreMode, RestorePreview, RestoreResult, RestoreShareStrategy, ServerBackupFileItem } from '@/types/models'

const authStore = useAuthStore()

const loadingJson = ref(false)
const loadingHtml = ref(false)

async function handleExportJson() {
  loadingJson.value = true
  try {
    const payload = await exportBackup()
    const blob = new Blob([JSON.stringify(payload, null, 2)], {
      type: 'application/json;charset=utf-8',
    })
    downloadBlob(blob, `nesthub-backup-${dateStr()}.json`)
    toast.success('JSON 备份已导出。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '导出失败。')
  } finally {
    loadingJson.value = false
  }
}

async function handleExportHtml() {
  loadingHtml.value = true
  try {
    const blob = await exportBookmarkHtml()
    downloadBlob(blob, `bookmarks_${dateStr()}.html`)
    toast.success('书签文件已导出，可直接导入 Chrome 书签管理器。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '导出失败。')
  } finally {
    loadingHtml.value = false
  }
}

function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

function dateStr() {
  return new Date().toISOString().slice(0, 10)
}

const exports = [
  {
    key: 'html',
    title: '导出书签 (HTML)',
    description: '导出为 Netscape HTML 书签格式，可直接导入 Chrome / Edge / Firefox 等浏览器。',
    features: ['保留分类层级结构', '兼容主流浏览器书签管理器'],
    file: 'bookmarks_YYYY-MM-DD.html',
    action: '导出书签 HTML',
    icon: Bookmark,
  },
  {
    key: 'json',
    title: '导出导航数据 (JSON)',
    description: '导出当前租户的站点设置、分类和链接，用于备份归档或数据迁移。',
    features: ['包含 Logo 设置、底部 Dock 显示选项和默认搜索引擎', '保留桌面与移动主题、分类图标和链接字体图标'],
    file: 'nesthub-backup-YYYY-MM-DD.json',
    action: '导出 JSON 备份',
    icon: FileJson,
  },
] as const

function runExport(key: 'html' | 'json') {
  return key === 'html' ? handleExportHtml() : handleExportJson()
}

function isLoading(key: 'html' | 'json') {
  return key === 'html' ? loadingHtml.value : loadingJson.value
}

// ── JSON 备份恢复 ──

const fileInput = ref<HTMLInputElement>()
const restoreFileName = ref('')
const restorePayload = ref<unknown>(null)
/** 非空时表示从服务器本地自动备份目录直选恢复，无需重新上传。 */
const selectedServerFile = ref('')
const serverBackupFiles = ref<ServerBackupFileItem[]>([])
const serverFilesLoading = ref(false)
const selectedSourceTenantId = ref('')
const preview = ref<RestorePreview | null>(null)
const previewing = ref(false)
const restoring = ref(false)
const restoreMode = ref<RestoreMode>('merge')
const restoreSite = ref(false)
const restoreWidgets = ref(false)
const shareStrategy = ref<RestoreShareStrategy>('revoke')
const restoreResult = ref<RestoreResult | null>(null)
let previewSequence = 0

const sourceTenantOptions = computed(() =>
  (preview.value?.availableTenants ?? []).map(item => ({
    value: item.tenantId,
    label: `${item.tenantName || item.tenantId}（${item.categoriesCount} 分类 / ${item.linksCount} 链接）`,
  })),
)

const restoreReady = computed(() =>
  Boolean(
    preview.value
    && (restorePayload.value || selectedServerFile.value)
    && !previewing.value
    && !restoreResult.value
    && (!preview.value.isMultiTenant
      || (selectedSourceTenantId.value && preview.value.selectedTenantId === selectedSourceTenantId.value)),
  ),
)

function resetRestore() {
  ++previewSequence
  restoreFileName.value = ''
  restorePayload.value = null
  selectedServerFile.value = ''
  selectedSourceTenantId.value = ''
  preview.value = null
  restoreResult.value = null
  restoreMode.value = 'merge'
  restoreSite.value = false
  restoreWidgets.value = false
  shareStrategy.value = 'revoke'
  previewing.value = false
  if (fileInput.value) fileInput.value.value = ''
}

function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 / 1024).toFixed(2)} MB`
}

async function loadServerBackupFiles() {
  if (!authStore.isSuperAdmin || serverFilesLoading.value) return
  serverFilesLoading.value = true
  try {
    serverBackupFiles.value = await listServerBackupFiles()
  } catch {
    // 列表失败不阻断手动上传恢复
  } finally {
    serverFilesLoading.value = false
  }
}

async function runRestorePreview(parsed: unknown, sourceTenantId?: string, existingSeq?: number) {
  const sequence = existingSeq ?? ++previewSequence
  const previousSelected = preview.value?.selectedTenantId ?? ''
  previewing.value = true
  restoreResult.value = null
  try {
    const result = selectedServerFile.value
      ? await previewServerBackupFile(selectedServerFile.value, sourceTenantId || undefined)
      : await previewRestore(parsed, undefined, sourceTenantId || undefined)
    if (sequence !== previewSequence) return
    if (!selectedServerFile.value) restorePayload.value = parsed
    preview.value = result
    selectedSourceTenantId.value = result.selectedTenantId ?? sourceTenantId ?? ''
    restoreSite.value = false
    restoreWidgets.value = Boolean(result.hasWidgets)
    shareStrategy.value = 'revoke'
  } catch (error: any) {
    if (sequence !== previewSequence) return
    if (sourceTenantId && preview.value?.isMultiTenant) {
      selectedSourceTenantId.value = previousSelected
    } else {
      preview.value = null
      selectedSourceTenantId.value = ''
    }
    toast.error(error?.response?.data?.message || '解析备份失败。')
  } finally {
    if (sequence === previewSequence) previewing.value = false
  }
}

async function handleSelectServerFile(fileName: string) {
  const sequence = ++previewSequence
  restorePayload.value = null
  selectedServerFile.value = fileName
  restoreFileName.value = `服务器备份：${fileName}`
  selectedSourceTenantId.value = ''
  preview.value = null
  restoreResult.value = null
  if (fileInput.value) fileInput.value.value = ''
  await runRestorePreview(null, undefined, sequence)
}

async function handleSourceTenantChange(tenantId: string) {
  selectedSourceTenantId.value = tenantId
  if (!restorePayload.value && !selectedServerFile.value) return
  await runRestorePreview(restorePayload.value, tenantId)
}

/** 读取并解析所选 JSON 文件，随后调用服务端预览。 */
async function handleRestoreFile(event: Event) {
  const file = (event.target as HTMLInputElement).files?.[0]
  if (!file) return
  const sequence = ++previewSequence
  selectedServerFile.value = ''
  restoreFileName.value = file.name
  restorePayload.value = null
  selectedSourceTenantId.value = ''
  preview.value = null
  restoreResult.value = null
  if (file.size > 10 * 1024 * 1024) {
    toast.warning('上传文件超过 10 MB；若为自动备份包，可直接在下方「服务器本地备份」中免上传恢复。')
    return
  }
  let parsed: unknown
  try {
    const text = await file.text()
    if (sequence !== previewSequence) return
    parsed = JSON.parse(text)
  } catch {
    if (sequence === previewSequence) toast.error('文件不是有效的 JSON 备份。')
    return
  }
  if (sequence !== previewSequence) return
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    toast.error('备份文件格式不正确。')
    return
  }
  await runRestorePreview(parsed, undefined, sequence)
}

async function handleRestore() {
  if (!restoreReady.value || restoring.value || !preview.value || (!restorePayload.value && !selectedServerFile.value)) return
  const version = previewSequence
  if (restoreMode.value === 'replace') {
    const confirmed = await confirmDialog({
      title: '覆盖恢复',
      message: '覆盖模式会先删除当前租户的全部分类与链接，再写入备份内容，此操作无法撤销。建议先导出一份 JSON 备份。确认继续？',
      confirmText: '确认覆盖',
      variant: 'danger',
    })
    if (!confirmed || version !== previewSequence || !restoreReady.value || !preview.value) return
  }
  restoring.value = true
  try {
    const common = {
      mode: restoreMode.value,
      restoreSite: restoreSite.value && preview.value.hasSite,
      restoreWidgets: restoreWidgets.value && Boolean(preview.value.hasWidgets),
      shareStrategy: restoreMode.value === 'replace' ? shareStrategy.value : undefined,
      sourceTenantId: preview.value.isMultiTenant ? preview.value.selectedTenantId || undefined : undefined,
    }
    const result = selectedServerFile.value
      ? await restoreServerBackupFile(selectedServerFile.value, common)
      : await restoreBackup({ ...common, backup: restorePayload.value })
    if (version !== previewSequence) return
    restoreResult.value = result
    notifyPortalDataChanged()
    toast.success('备份已恢复，刷新页面后可查看最新数据。')
  } catch (error: any) {
    if (version === previewSequence) toast.error(error?.response?.data?.message || '恢复失败。')
  } finally {
    restoring.value = false
  }
}

function reloadPage() { window.location.reload() }

// ── WebDAV 自动备份（仅超管） ──

const configLoading = ref(false)
const configReady = ref(false)
const configSaving = ref(false)
const webdavTesting = ref(false)
const runningNow = ref(false)
const hasWebdavPassword = ref(false)
const lastRun = ref<{ at: string | null; status: string | null; error: string | null }>({ at: null, status: null, error: null })
const backupForm = ref({
  enabled: false,
  intervalHours: '24',
  keepLocalCount: '7',
  webdavUrl: '',
  webdavUsername: '',
  webdavPassword: '',
  webdavPath: '',
})
const savedBackupForm = ref({ ...backupForm.value })
const backupDirty = computed(() => configReady.value && (Object.keys(savedBackupForm.value) as (keyof typeof backupForm.value)[])
  .some(key => backupForm.value[key] !== savedBackupForm.value[key]))

async function loadBackupConfig() {
  if (!authStore.isSuperAdmin) return
  configLoading.value = true
  configReady.value = false
  try {
    const config = await getBackupConfig()
    backupForm.value = {
      enabled: config.enabled,
      intervalHours: String(config.intervalHours || 24),
      keepLocalCount: String(config.keepLocalCount || 7),
      webdavUrl: config.webdavUrl || '',
      webdavUsername: config.webdavUsername || '',
      webdavPassword: '',
      webdavPath: config.webdavPath || '',
    }
    savedBackupForm.value = { ...backupForm.value }
    hasWebdavPassword.value = config.hasWebdavPassword
    lastRun.value = { at: config.lastRunAt, status: config.lastStatus, error: config.lastError }
    configReady.value = true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取自动备份配置失败。')
  } finally {
    configLoading.value = false
  }
}

async function saveBackupConfig() {
  if (!configReady.value || configSaving.value) return
  const interval = Number(backupForm.value.intervalHours)
  const keep = Number(backupForm.value.keepLocalCount)
  if (!Number.isInteger(interval) || interval < 1 || interval > 720) {
    toast.warning('备份间隔需为 1 - 720 之间的整数小时。')
    return
  }
  if (!Number.isInteger(keep) || keep < 1 || keep > 365) {
    toast.warning('本地保留份数需为 1 - 365 之间的整数。')
    return
  }
  const url = backupForm.value.webdavUrl.trim()
  if (url && !/^https?:\/\//i.test(url)) {
    toast.warning('WebDAV 地址需以 http:// 或 https:// 开头。')
    return
  }
  configSaving.value = true
  const snapshot = { ...backupForm.value }
  try {
    const { message } = await updateBackupConfig({
      enabled: snapshot.enabled,
      intervalHours: interval,
      keepLocalCount: keep,
      webdavUrl: url,
      webdavUsername: snapshot.webdavUsername.trim(),
      webdavPassword: snapshot.webdavPassword ? snapshot.webdavPassword : undefined,
      webdavPath: snapshot.webdavPath.trim(),
    })
    if (snapshot.webdavPassword) hasWebdavPassword.value = true
    savedBackupForm.value = { ...snapshot, webdavPassword: '' }
    if (backupForm.value.webdavPassword === snapshot.webdavPassword) backupForm.value.webdavPassword = ''
    toast.success(message || '自动备份配置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '保存自动备份配置失败。')
  } finally {
    configSaving.value = false
  }
}

async function handleWebdavTest() {
  if (!configReady.value || webdavTesting.value) return
  webdavTesting.value = true
  try {
    const { message } = await testBackupWebdav()
    toast.success(message || 'WebDAV 连接正常。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || 'WebDAV 连接失败。')
  } finally {
    webdavTesting.value = false
  }
}

async function handleRunNow() {
  if (!configReady.value || runningNow.value) return
  runningNow.value = true
  try {
    const result = await runBackupNow()
    toast.success(result.message || (result.uploadedToWebdav ? `备份 ${result.fileName} 已上传到 WebDAV。` : `备份 ${result.fileName} 已保存到本地。`))
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '立即备份失败。')
  } finally {
    runningNow.value = false
    await loadBackupConfig()
    await loadServerBackupFiles()
  }
}

function formatTime(value: string | null) {
  if (!value) return '尚未执行'
  const time = new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : value + 'Z')
  return Number.isNaN(time.getTime()) ? value : time.toLocaleString()
}

const lastStatusOk = computed(() => !lastRun.value.error && /^(ok|success|succeeded|成功)/i.test(lastRun.value.status ?? ''))

onMounted(() => {
  void loadBackupConfig()
  void loadServerBackupFiles()
})

const cardClass = 'relative min-w-0 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-4xl grid-cols-1 gap-4 sm:gap-5">
    <header>
      <h1 class="text-xl font-semibold tracking-[-0.01em] text-[var(--ui-text)]">数据备份</h1>
      <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">将导航数据导出到本地，或从 JSON 备份恢复，用于浏览器书签同步、备份归档或迁移。</p>
    </header>

    <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <section
        v-for="item in exports"
        :key="item.key"
        class="flex min-w-0 flex-col rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 shadow-[0_1px_2px_rgba(17,32,30,0.04)] transition-[border-color,box-shadow] duration-200 hover:border-[var(--ui-border-strong)] hover:shadow-[0_10px_28px_-18px_rgba(17,32,30,0.3)] sm:p-6"
        :aria-labelledby="`backup-${item.key}-title`"
      >
        <span
          :class="[
            'grid size-10 place-items-center rounded-xl',
            item.key === 'html' ? 'bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]' : 'bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]',
          ]"
        >
          <component :is="item.icon" class="size-5" :stroke-width="1.85" aria-hidden="true" />
        </span>
        <h2 :id="`backup-${item.key}-title`" class="mt-4 text-[15px] font-semibold text-[var(--ui-text)]">{{ item.title }}</h2>
        <p class="mt-1.5 text-[13px] leading-relaxed text-[var(--ui-text-muted)]">{{ item.description }}</p>
        <ul class="my-4 grid gap-1.5">
          <li v-for="feature in item.features" :key="feature" class="flex items-center gap-2 text-xs text-[var(--ui-text-muted)]">
            <Check class="size-3.5 shrink-0 text-[var(--ui-success)]" aria-hidden="true" />{{ feature }}
          </li>
        </ul>
        <div class="mt-auto flex flex-col gap-3 border-t border-[var(--ui-border)] pt-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
          <code class="min-w-0 self-start break-all sm:self-auto rounded-md bg-[var(--ui-subtle)] px-2 py-1 font-mono text-[11px] text-[var(--ui-text-subtle)]">{{ item.file }}</code>
          <UiButton
            :variant="item.key === 'html' ? 'primary' : 'outline'"
            size="sm"
            class="max-md:min-h-10"
            :loading="isLoading(item.key)"
            @click="runExport(item.key)"
          >
            <Download v-if="!isLoading(item.key)" class="size-3.5" aria-hidden="true" />{{ item.action }}
          </UiButton>
        </div>
      </section>
    </div>

    <UiAlert
      variant="info"
      description="HTML 书签可导入 Chrome 书签管理器。JSON 备份保存 Logo 和图标的地址，不包含独立的图片文件。请妥善保管备份。"
    />

    <!-- JSON 恢复 -->
    <section :class="cardClass" aria-labelledby="restore-title">
      <UiSpinner v-if="previewing" overlay label="正在解析备份…" />
      <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Upload class="size-4" aria-hidden="true" /></span>
        <div class="min-w-0">
          <h2 id="restore-title" class="text-[15px] font-semibold text-[var(--ui-text)]">从 JSON 备份恢复</h2>
          <p :class="hintClass">选择由「导出 JSON 备份」生成的文件，先预览再决定合并或覆盖。</p>
        </div>
      </div>
      <div class="grid gap-4 p-4 sm:p-6">
        <div class="flex min-w-0 flex-col gap-3 sm:flex-row sm:items-center">
          <input ref="fileInput" type="file" accept=".json,application/json" class="hidden" @change="handleRestoreFile" />
          <UiButton variant="outline" class="shrink-0 max-sm:min-h-10" :disabled="restoring || previewing" @click="fileInput?.click()">
            <FileJson class="size-4" aria-hidden="true" />选择 JSON 文件
          </UiButton>
          <span class="min-w-0 truncate text-[13px] text-[var(--ui-text-muted)]" :title="restoreFileName">{{ restoreFileName || '尚未选择文件' }}</span>
          <UiButton v-if="restoreFileName" variant="ghost" size="sm" class="shrink-0 self-start sm:ml-auto sm:self-auto" :disabled="restoring" @click="resetRestore">清除</UiButton>
        </div>

        <div
          v-if="authStore.isSuperAdmin && serverBackupFiles.length"
          class="grid gap-2 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)]/70 p-3"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--ui-text)]">
              <HardDrive class="size-3.5 text-[var(--ui-accent)]" aria-hidden="true" />
              服务器本地自动备份（免上传，支持大文件直选恢复）
            </span>
            <UiButton size="sm" variant="ghost" class="h-7 px-2 text-xs" :loading="serverFilesLoading" @click="loadServerBackupFiles">
              <RefreshCw v-if="!serverFilesLoading" class="size-3" aria-hidden="true" />刷新
            </UiButton>
          </div>
          <ul class="divide-y divide-[var(--ui-border)] rounded-lg border border-[var(--ui-border)] bg-[var(--ui-surface)]">
            <li
              v-for="item in serverBackupFiles.slice(0, 6)"
              :key="item.fileName"
              class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
            >
              <div class="min-w-0">
                <span class="block truncate font-mono font-medium text-[var(--ui-text)]">{{ item.fileName }}</span>
                <span class="text-[var(--ui-text-subtle)]">{{ formatBytes(item.sizeBytes) }} · {{ formatTime(item.modifiedAt) }}</span>
              </div>
              <UiButton
                size="sm"
                :variant="selectedServerFile === item.fileName ? 'primary' : 'outline'"
                class="h-7 shrink-0"
                :disabled="previewing || restoring"
                @click="handleSelectServerFile(item.fileName)"
              >
                {{ selectedServerFile === item.fileName ? '已载入' : '载入预览' }}
              </UiButton>
            </li>
          </ul>
        </div>

        <template v-if="preview">
          <div
            v-if="preview.isMultiTenant && sourceTenantOptions.length"
            class="grid gap-2 rounded-xl border border-[var(--ui-accent)]/35 bg-[var(--ui-accent-soft)]/50 p-3.5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <span :class="labelClass">检测到全租户自动备份包（共 {{ sourceTenantOptions.length }} 个租户）</span>
              <UiBadge variant="accent">自动备份</UiBadge>
            </div>
            <p :class="hintClass">请选择要提取并恢复到当前空间的来源租户，切换后下方预览统计会同步刷新。</p>
            <UiSelect
              :model-value="selectedSourceTenantId"
              :options="sourceTenantOptions"
              :disabled="previewing || restoring"
              placeholder="选择要恢复的来源租户"
              aria-label="选择来源租户"
              @update:model-value="handleSourceTenantChange"
            />
          </div>

          <dl class="grid grid-cols-2 gap-2 sm:grid-cols-4">
            <div class="min-w-0 rounded-xl bg-[var(--ui-subtle)] px-3 py-2.5">
              <dt :class="hintClass">备份分类</dt><dd class="text-lg font-semibold tabular-nums">{{ preview.categoriesCount }}</dd>
            </div>
            <div class="min-w-0 rounded-xl bg-[var(--ui-subtle)] px-3 py-2.5">
              <dt :class="hintClass">备份链接</dt><dd class="text-lg font-semibold tabular-nums">{{ preview.linksCount }}</dd>
            </div>
            <div class="min-w-0 rounded-xl bg-[var(--ui-subtle)] px-3 py-2.5">
              <dt :class="hintClass">现有分类 / 链接</dt><dd class="text-lg font-semibold tabular-nums">{{ preview.existingCategories }} / {{ preview.existingLinks }}</dd>
            </div>
            <div class="min-w-0 rounded-xl bg-[var(--ui-subtle)] px-3 py-2.5">
              <dt :class="hintClass">重复链接</dt>
              <dd :class="['text-lg font-semibold tabular-nums', preview.duplicateLinks ? 'text-[var(--ui-warning)]' : '']">{{ preview.duplicateLinks }}</dd>
            </div>
          </dl>
          <UiAlert v-if="preview.warnings?.length" variant="warning" title="备份存在以下注意事项">
            <ul class="mt-1 list-disc space-y-0.5 pl-4 text-xs break-words">
              <li v-for="(warning, index) in preview.warnings" :key="index">{{ warning }}</li>
            </ul>
          </UiAlert>

          <fieldset class="grid gap-2 sm:grid-cols-2" :disabled="restoring">
            <legend :class="[labelClass, 'mb-2']">恢复模式</legend>
            <label
              :class="['flex min-w-0 cursor-pointer gap-3 rounded-xl border p-3 transition-colors',
                restoreMode === 'merge' ? 'border-[var(--ui-accent)] bg-[var(--ui-accent-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-hover)]']"
            >
              <input v-model="restoreMode" type="radio" value="merge" class="mt-0.5 accent-[var(--ui-accent)]" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium">合并模式（推荐）</span>
                <span :class="['block', hintClass]">保留现有数据，按分类名合并，跳过 {{ preview.duplicateLinks }} 条重复链接。</span>
              </span>
            </label>
            <label
              :class="['flex min-w-0 cursor-pointer gap-3 rounded-xl border p-3 transition-colors',
                restoreMode === 'replace' ? 'border-[var(--ui-danger)] bg-[var(--ui-danger-soft)]' : 'border-[var(--ui-border)] hover:bg-[var(--ui-hover)]']"
            >
              <input v-model="restoreMode" type="radio" value="replace" class="mt-0.5 accent-[var(--ui-danger)]" />
              <span class="min-w-0">
                <span class="block text-[13px] font-medium text-[var(--ui-danger)]">覆盖模式（高危）</span>
                <span :class="['block', hintClass]">删除现有 {{ preview.existingCategories }} 个分类与 {{ preview.existingLinks }} 条链接后完整写入备份。</span>
              </span>
            </label>
          </fieldset>

          <UiSwitch
            v-model="restoreSite"
            :disabled="restoring || !preview.hasSite"
            class="max-sm:min-h-10"
            :label="preview.hasSite ? '同时恢复站点配置（含标题、Logo、主题与自定义搜索引擎）' : '备份中不含站点配置'"
          />

          <UiSwitch
            v-if="preview.hasWidgets"
            v-model="restoreWidgets"
            :disabled="restoring"
            class="max-sm:min-h-10"
            :label="`同时恢复桌面便签与待办（含 ${preview.widgetsTodoCount ?? 0} 条待办）`"
          />

          <div
            v-if="restoreMode === 'replace' && (preview.affectedSharesCount ?? 0) > 0"
            class="grid gap-2 rounded-xl border border-[var(--ui-warning)]/40 bg-[var(--ui-warning-soft,var(--ui-subtle))] p-3.5"
          >
            <p class="text-xs font-medium text-[var(--ui-text)]">
              当前空间存在 {{ preview.affectedSharesCount }} 个活跃分享链接。覆盖恢复将重建分类 ID，请选择处理方式：
            </p>
            <div class="flex flex-wrap gap-4 text-xs">
              <label class="inline-flex cursor-pointer items-center gap-1.5">
                <input v-model="shareStrategy" type="radio" value="revoke" class="accent-[var(--ui-accent)]" />
                <span>撤销全部失效分享（安全推荐）</span>
              </label>
              <label class="inline-flex cursor-pointer items-center gap-1.5">
                <input v-model="shareStrategy" type="radio" value="rebind" class="accent-[var(--ui-accent)]" />
                <span>按同名分类路径重新关联（无法匹配的撤销）</span>
              </label>
            </div>
          </div>

          <UiAlert v-if="preview.excludedNotes?.length" variant="info" title="安全凭证说明">
            <ul class="mt-1 list-disc space-y-0.5 pl-4 text-xs">
              <li v-for="(note, idx) in preview.excludedNotes" :key="idx">{{ note }}</li>
            </ul>
          </UiAlert>

          <UiAlert v-if="restoreResult" variant="success" title="恢复完成">
            <p class="text-xs">
              新建分类 {{ restoreResult.categoriesCreated }} 个，新建链接 {{ restoreResult.linksCreated }} 条，跳过 {{ restoreResult.linksSkipped }} 条{{ restoreResult.siteUpdated ? '，站点配置已更新' : '' }}{{ restoreResult.widgetsRestored ? '，便签/待办已恢复' : '' }}{{ restoreResult.sharesRebound ? `，重新关联 ${restoreResult.sharesRebound} 个分享` : '' }}{{ restoreResult.sharesRevoked ? `，撤销 ${restoreResult.sharesRevoked} 个失效分享` : '' }}。
            </p>
            <template #action><UiButton size="sm" @click="reloadPage">刷新页面</UiButton></template>
          </UiAlert>

          <div class="flex justify-end border-t border-[var(--ui-border)] pt-4">
            <UiButton
              :variant="restoreMode === 'replace' ? 'danger' : 'primary'"
              class="max-sm:min-h-10 max-sm:w-full"
              :loading="restoring"
              :disabled="!restoreReady"
              @click="handleRestore"
            >
              <Upload v-if="!restoring" class="size-4" aria-hidden="true" />{{ restoreMode === 'replace' ? '覆盖恢复' : '合并恢复' }}
            </UiButton>
          </div>
        </template>
      </div>
    </section>

    <!-- WebDAV 自动备份 -->
    <form v-if="authStore.isSuperAdmin" :class="cardClass" aria-labelledby="auto-backup-title" @submit.prevent="saveBackupConfig">
      <UiSpinner v-if="configLoading" overlay label="正在读取配置…" />
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex min-w-0 items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><CloudUpload class="size-4" aria-hidden="true" /></span>
          <div class="min-w-0">
            <h2 id="auto-backup-title" class="text-[15px] font-semibold text-[var(--ui-text)]">自动定时备份</h2>
            <p :class="hintClass">定时备份全部数据到服务器本地，并可同步上传到 WebDAV（如坚果云、Nextcloud）。</p>
          </div>
        </div>
        <UiBadge :variant="backupForm.enabled ? 'success' : 'default'" dot>{{ backupForm.enabled ? '已启用' : '未启用' }}</UiBadge>
      </div>

      <UiAlert v-if="!configLoading && !configReady" variant="danger" title="自动备份配置读取失败。" class="m-4 sm:m-6">
        <template #action><UiButton size="sm" @click="loadBackupConfig">重试</UiButton></template>
      </UiAlert>

      <div :inert="!configReady" class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:gap-5 sm:p-6">
        <div class="sm:col-span-2">
          <UiSwitch v-model="backupForm.enabled" class="max-sm:min-h-10" active-text="已启用自动备份" inactive-text="未启用自动备份" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="backup-interval" :class="labelClass">备份间隔（小时）</label>
          <UiInput id="backup-interval" class="max-sm:h-11 max-sm:text-base" v-model="backupForm.intervalHours" type="number" :min="1" :max="720" placeholder="24" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="backup-keep" :class="labelClass">本地保留份数</label>
          <UiInput id="backup-keep" class="max-sm:h-11 max-sm:text-base" v-model="backupForm.keepLocalCount" type="number" :min="1" :max="365" placeholder="7" />
        </div>
        <div class="grid content-start gap-1.5 sm:col-span-2">
          <label for="backup-webdav-url" :class="labelClass">WebDAV 地址（可选）</label>
          <UiInput id="backup-webdav-url" class="max-sm:h-11 max-sm:text-base" v-model="backupForm.webdavUrl" autocomplete="off" placeholder="例如 https://dav.jianguoyun.com/dav/" />
          <p :class="hintClass">留空则仅保存到服务器本地。</p>
        </div>
        <div class="grid content-start gap-1.5">
          <label for="backup-webdav-user" :class="labelClass">WebDAV 账号</label>
          <UiInput id="backup-webdav-user" class="max-sm:h-11 max-sm:text-base" v-model="backupForm.webdavUsername" autocomplete="off" placeholder="账号或邮箱" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="backup-webdav-password" :class="labelClass">{{ hasWebdavPassword ? 'WebDAV 密码（留空则不修改）' : 'WebDAV 密码' }}</label>
          <UiInput
            id="backup-webdav-password"
            class="max-sm:h-11 max-sm:text-base max-sm:[&_button]:size-10 max-sm:[&_button]:mr-0"
            v-model="backupForm.webdavPassword"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="hasWebdavPassword ? '留空则保持原密码不变' : '应用密码或登录密码'"
          >
            <template #prefix><Lock class="size-3.5" aria-hidden="true" /></template>
          </UiInput>
        </div>
        <div class="grid content-start gap-1.5 sm:col-span-2">
          <label for="backup-webdav-path" :class="labelClass">远端目录</label>
          <UiInput id="backup-webdav-path" class="max-sm:h-11 max-sm:text-base" v-model="backupForm.webdavPath" autocomplete="off" placeholder="例如 /nesthub-backups" />
        </div>
        <div class="grid min-w-0 gap-1 rounded-xl bg-[var(--ui-subtle)] px-3 py-2.5 text-xs sm:col-span-2">
          <div class="flex flex-wrap items-center gap-2">
            <span class="text-[var(--ui-text-muted)]">上次备份</span>
            <span class="font-medium tabular-nums">{{ formatTime(lastRun.at) }}</span>
            <UiBadge v-if="lastRun.status || lastRun.error" :variant="lastRun.error || lastRun.status === 'failed' ? 'danger' : lastStatusOk ? 'success' : 'default'">
              {{ lastRun.error || lastRun.status === 'failed' ? '失败' : lastStatusOk ? '成功' : lastRun.status }}
            </UiBadge>
          </div>
          <p v-if="lastRun.error" class="break-all text-[var(--ui-danger)]">{{ lastRun.error }}</p>
        </div>
      </div>

      <div class="flex flex-col gap-2 rounded-b-2xl border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:flex-row sm:flex-wrap sm:items-center sm:px-6">
        <p v-if="backupDirty" role="status" class="text-xs text-[var(--ui-warning)] sm:mr-auto">有未保存的更改，测试与立即备份使用已保存的配置。</p>
        <div class="grid grid-cols-2 gap-2 sm:ml-auto sm:flex">
          <UiButton variant="outline" class="max-sm:min-h-10" :loading="webdavTesting" :disabled="!configReady || configSaving" @click="handleWebdavTest">
            <PlugZap v-if="!webdavTesting" class="size-4" aria-hidden="true" />测试连接
          </UiButton>
          <UiButton variant="outline" class="max-sm:min-h-10" :loading="runningNow" :disabled="!configReady || configSaving" @click="handleRunNow">
            <Play v-if="!runningNow" class="size-4" aria-hidden="true" />立即备份
          </UiButton>
          <UiButton type="submit" variant="primary" class="col-span-2 max-sm:min-h-10" :loading="configSaving" :disabled="!configReady">
            <Save v-if="!configSaving" class="size-4" aria-hidden="true" />保存配置
          </UiButton>
        </div>
      </div>
    </form>
  </div>
</template>
