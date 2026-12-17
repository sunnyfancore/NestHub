<script setup lang="ts">
import { AlertTriangle, Check, ChevronRight, Clock3, Copy, Download, ExternalLink, Loader2, RefreshCw, Save, Wifi, Zap } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiInput } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { http } from '@/api/http'

interface UpdateStatus {
  currentRevision: string; latestRevision: string; publishedAt: string | null
  hasUpdate: boolean; updateEnabled: boolean; workflowUrl: string; disabledReason?: string | null
  updateState?: string | null; updateStage?: string | null; updateMessage?: string | null
  updateStartedAt?: string | null; downloadedBytes?: number | null; totalBytes?: number | null; updateTaskUpdatedAt?: string | null
  serverTime?: string | null
}
interface MirrorProbeItem {
  label: string
  url: string
  ok: boolean
  latencyMs: number
  error?: string
}
interface MirrorProbeResult {
  targetPackageUrl?: string
  recommendedUrl: string | null
  recommendedLabel?: string
  fastestMs?: number
  results: MirrorProbeItem[]
}
const info = ref<UpdateStatus | null>(null)
const network = ref({ proxyUrl: '', mirrorUrl: '' })
const networkReady = ref(false)
const networkBusy = ref(false)
const probing = ref(false)
const networkMessage = ref('')
const networkError = ref(false)
const probeResults = ref<MirrorProbeItem[]>([])
const probeMap = computed(() => {
  const map: Record<string, MirrorProbeItem> = {}
  for (const item of probeResults.value) map[item.url] = item
  return map
})
const customProbeItem = computed(() => {
  const current = network.value.mirrorUrl.trim().replace(/\/+$/, '')
  if (!current) return null
  if (networkPresets.some(p => p.url === current)) return null
  return probeMap.value[current] || null
})
const networkPresets = [
  { label: 'GitHub 直连', url: '' },
  { label: 'Akams CDN', url: 'https://github.akams.cn' },
  { label: 'HomeBoyc', url: 'https://ghproxy.homeboyc.cn' },
  { label: 'HK GH-Proxy', url: 'https://hk.gh-proxy.org' },
  { label: 'CDN GH-Proxy', url: 'https://cdn.gh-proxy.org' },
  { label: 'GHFast', url: 'https://ghfast.top' },
  { label: 'GH-Proxy', url: 'https://gh-proxy.com' },
  { label: 'GHProxy.net', url: 'https://ghproxy.net' },
  { label: 'GH-Proxy.org', url: 'https://gh-proxy.org' },
  { label: 'GHProxy.vip', url: 'https://ghproxy.vip' },
]
async function loadNetwork() {
  try { network.value = (await http.get('/system-updates/network')).data; networkReady.value = true }
  catch { networkError.value = true; networkMessage.value = '下载设置读取失败，请刷新重试。' }
}
// test 为 true 时只测试连接，保存成功后强制刷新版本信息。
async function configureNetwork(test: boolean) {
  if (networkBusy.value || probing.value || !networkReady.value) return
  networkBusy.value = true; networkMessage.value = ''; networkError.value = false
  try {
    const result = test
      ? await http.post('/system-updates/network/test', network.value, { timeout: 30000 })
      : await http.put('/system-updates/network', network.value)
    networkMessage.value = result.data.message
    if (!test) { info.value = null; await check(true) }
  } catch (error: any) {
    networkError.value = true
    networkMessage.value = error?.response?.data?.message || '操作失败，请检查网络后重试。'
  } finally { networkBusy.value = false }
}
async function probeMirrors() {
  if (networkBusy.value || probing.value || !networkReady.value) return
  probing.value = true; networkMessage.value = ''; networkError.value = false
  try {
    const { data } = await http.post<MirrorProbeResult>('/system-updates/network/probe', {
      proxyUrl: network.value.proxyUrl,
      mirrorUrl: network.value.mirrorUrl,
      candidates: networkPresets,
    }, { timeout: 45000 })
    if (disposed) return
    probeResults.value = data.results || []
    if (data.recommendedUrl !== null && data.recommendedUrl !== undefined) {
      network.value.mirrorUrl = data.recommendedUrl
      const okCount = probeResults.value.filter(r => r.ok).length
      networkMessage.value = `测速完成（${okCount}/${probeResults.value.length} 可用）：已自动选中最快节点「${data.recommendedLabel || 'GitHub 直连'}」（${data.fastestMs} ms），点击“保存下载设置”即可生效。`
    } else {
      networkError.value = true
      networkMessage.value = '所有候选节点均测速失败，请检查服务器网络、配置代理或部署下方自建 Worker 专属加速。'
    }
  } catch (error: any) {
    if (disposed) return
    networkError.value = true
    networkMessage.value = error?.response?.data?.message || '节点测速失败，请检查网络后重试。'
  } finally { probing.value = false }
}
const checking = ref(false)
const updating = ref(false)
const uncertain = ref(false)
const disconnected = ref(false)
const checkError = ref('')
const hint = ref('')
const now = ref(Date.now())
const startedAt = ref(0)
const finishedAt = ref(0)
const clockOffset = ref(0)
const localFailure = ref(false)
const stageNames = ['启动任务', '下载应用包', '校验与切换', '健康检查', '完成']
const activeStates = ['pulling', 'replacing', 'checking', 'rollingBack']
const stage = computed(() => ({ pulling: 1, replacing: 2, checking: 3, rollingBack: 3, success: 4 }[info.value?.updateStage || info.value?.updateState || ''] ?? 0))
const elapsed = computed(() => startedAt.value ? Math.max(0, Math.floor(((finishedAt.value || now.value + clockOffset.value) - startedAt.value) / 1000)) : 0)
const failed = computed(() => localFailure.value || info.value?.updateState === 'failed')
const completed = computed(() => info.value?.updateState === 'success' && !updating.value && !info.value?.hasUpdate)
const statusTitle = computed(() => uncertain.value ? '等待确认任务状态' : updating.value ? disconnected.value ? '应用正在重新连接' : info.value?.updateState === 'rollingBack' ? '正在恢复原版本' : '更新正在进行' : failed.value ? '更新未完成' : checkError.value ? '版本信息待确认' : completed.value ? '更新已完成' : info.value?.updateState === 'unchanged' ? '发布包尚未就绪' : info.value?.hasUpdate && info.value?.latestRevision ? '有新版本可用' : info.value?.latestRevision ? '当前版本已就绪' : checking.value ? '正在获取版本信息' : '尚未发布应用包')
function size(bytes?: number | null) { return ((bytes || 0) / 1024 / 1024).toFixed(1) + ' MB' }
const elapsedTimer = setInterval(() => { now.value = Date.now() }, 1000)
let timer: ReturnType<typeof setTimeout> | undefined
let disposed = false
let baseline = ''
let requestedAt = 0
function revision(value?: string) { return value && value !== 'local' ? value.slice(0, 7) : '本地构建' }
function reloadPage() { window.location.reload() }
function timestamp(value?: string | null) { return value ? Date.parse(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : value + 'Z') : NaN }
function syncClock(result: UpdateStatus) {
  const serverTime = timestamp(result.serverTime)
  if (Number.isFinite(serverTime)) clockOffset.value = serverTime - Date.now()
  const start = timestamp(result.updateStartedAt)
  if (Number.isFinite(start)) {
    // Older servers may have a clock ahead of the browser; don't reset the timer on every poll.
    startedAt.value = Number.isFinite(serverTime) ? start : Math.min(start, requestedAt || Date.now())
  }
  if (activeStates.includes(result.updateState || '')) finishedAt.value = 0
}
function schedule() { if (!disposed) timer = setTimeout(poll, 2000) }
function mergeProgress(result: UpdateStatus) {
  const latestRevision = info.value?.latestRevision || ''
  info.value = {
    ...info.value!,
    ...result,
    latestRevision,
    publishedAt: info.value?.publishedAt || null,
    workflowUrl: info.value?.workflowUrl || '',
    hasUpdate: latestRevision ? Boolean(info.value?.hasUpdate) : false,
  }
  if (completed.value && info.value.latestRevision) {
    info.value.hasUpdate = info.value.currentRevision !== info.value.latestRevision
  }
}
function consume(result: UpdateStatus) {
  const identity = result.updateStartedAt || result.updateTaskUpdatedAt || ''
  if (!identity || identity === baseline) return false
  mergeProgress(result)
  syncClock(result)
  hint.value = result.updateMessage || '更新任务正在执行。'
  if (['failed', 'unchanged', 'success'].includes(result.updateState || '')) {
    updating.value = false
    uncertain.value = false
    const end = timestamp(result.updateTaskUpdatedAt)
    const start = timestamp(result.updateStartedAt)
    finishedAt.value = Number.isFinite(end) && Number.isFinite(start)
      ? startedAt.value + Math.max(0, end - start)
      : Date.now() + clockOffset.value
    if (result.updateState === 'success') {
      info.value!.hasUpdate = info.value!.currentRevision !== info.value!.latestRevision
      hint.value = '更新完成，请刷新页面使用新版。'
      toast.success('应用更新完成。')
    }
    return true
  }
  return false
}
async function check(force = false) {
  if (checking.value) return
  checking.value = true
  checkError.value = ''
  try {
    const result = (await http.get<UpdateStatus>('/system-updates', { params: { force }, timeout: 35000 })).data
    if (disposed) return
    info.value = result
    localFailure.value = false
    hint.value = ''
    disconnected.value = false
    if (!updating.value && activeStates.includes(result.updateState || '')) resume()
  } catch (error: any) {
    if (disposed) return
    checkError.value = error?.response?.data?.message || '版本查询失败，请检查网络后重试。'
    // Local task status remains available even when GitHub cannot be reached.
    try {
      const progress = (await http.get<UpdateStatus>('/system-updates/progress', { timeout: 5000 })).data
      if (!disposed) { mergeProgress(progress); if (activeStates.includes(progress.updateState || '')) resume() }
    } catch { /* Keep the last visible state and show the retry action. */ }
  } finally { checking.value = false }
}
function resume() {
  if (timer) clearTimeout(timer)
  baseline = ''
  requestedAt = Date.now()
  if (info.value) syncClock(info.value)
  if (!startedAt.value) startedAt.value = requestedAt + clockOffset.value
  finishedAt.value = 0
  uncertain.value = false
  updating.value = true
  hint.value = info.value?.updateMessage || '正在恢复更新进度。'
  schedule()
}
async function poll() {
  if (disposed) return
  try {
    const result = (await http.get<UpdateStatus>('/system-updates/progress', { timeout: 5000 })).data
    if (disposed) return
    disconnected.value = false
    if (consume(result)) return
  } catch (error: any) {
    if (disposed) return
    if ([401, 403].includes(error?.response?.status)) {
      updating.value = false
      uncertain.value = true
      hint.value = '登录状态已失效，请重新登录后查看更新进度；后台任务会继续执行。'
      return
    }
    disconnected.value = true
  }
  if (Date.now() - requestedAt > 20 * 60 * 1000) {
    updating.value = false
    uncertain.value = true
    hint.value = '暂未确认任务结束。请继续查看进度或检查应用日志，避免重复发起更新。'
    return
  }
  if (Date.now() - requestedAt > 60000 && !info.value?.updateState) hint.value = '尚未收到任务进度，正在继续查询。请检查应用日志，勿重复发起。'
  schedule()
}
async function apply() {
  if (!info.value?.updateEnabled || !info.value.hasUpdate || updating.value || uncertain.value) return
  const confirmed = await confirmDialog({
    title: '更新到最新版', message: '更新期间应用会短暂重启，数据库与上传文件保留。建议先完成数据备份。',
    confirmText: '开始更新', variant: 'warning',
  })
  if (!confirmed || disposed) return
  baseline = info.value.updateStartedAt || info.value.updateTaskUpdatedAt || ''
  requestedAt = Date.now()
  updating.value = true
  uncertain.value = false
  disconnected.value = false
  localFailure.value = false
  startedAt.value = requestedAt + clockOffset.value
  finishedAt.value = 0
  hint.value = '正在启动更新任务。离开页面后，任务仍会继续执行。'
  info.value = { ...info.value, updateState: undefined, updateStage: undefined, downloadedBytes: null, totalBytes: null }
  try { await http.post('/system-updates', undefined, { timeout: 60000 }) }
  catch (error: any) {
    if (disposed) return
    if (error.response) {
      updating.value = false
      localFailure.value = true
      finishedAt.value = Date.now() + clockOffset.value
      hint.value = error.response.data?.message || '更新请求失败，请检查部署配置。'
      return
    }
    disconnected.value = true
    hint.value = '暂未收到启动确认，正在查询后台任务状态。'
  }
  schedule()
}
onMounted(() => { void check(); void loadNetwork() })
onBeforeUnmount(() => { disposed = true; if (timer) clearTimeout(timer); clearInterval(elapsedTimer) })

const composeConfig = `environment:
  Updates__Enabled: "true"
  # 可选：访问 GitHub 的代理
  # Updates__ProxyUrl: http://代理地址:端口
volumes:
  - ./data/app:/app/AppData`
const workerScript = `export default {
  async fetch(request) {
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return new Response('Method Not Allowed', { status: 405 })
    }
    const url = new URL(request.url)
    if (url.pathname === '/' || url.pathname === '/health') {
      return new Response('NestHub GitHub Mirror Ready', { status: 200 })
    }
    const target = url.pathname.slice(1) + url.search
    if (!/^https:\\/\\/(github\\.com\\/sunnyfancore\\/NestHub\\/|api\\.github\\.com\\/repos\\/sunnyfancore\\/NestHub\\/)/i.test(target)) {
      return new Response('Forbidden', { status: 403 })
    }
    const headers = new Headers()
    headers.set('User-Agent', 'NestHub-Updates/2.0')
    const range = request.headers.get('range')
    if (range) headers.set('Range', range)
    const accept = request.headers.get('accept')
    if (accept) headers.set('Accept', accept)
    const upstream = await fetch(target, {
      method: request.method,
      headers,
      redirect: 'follow',
    })
    return new Response(upstream.body, {
      status: upstream.status,
      statusText: upstream.statusText,
      headers: upstream.headers,
    })
  },
}`
async function copyConfig() {
  if (await copyText(composeConfig)) toast.success('部署配置已复制。')
  else toast.warning('复制失败，请手动复制配置。')
}
async function copyWorkerScript() {
  if (await copyText(workerScript)) toast.success('Cloudflare Worker 模板代码已复制。')
  else toast.warning('复制失败，请手动复制代码。')
}

const statusVariant = computed(() => {
  if (uncertain.value || disconnected.value || checkError.value) return 'warning'
  if (failed.value) return 'danger'
  if (updating.value || info.value?.hasUpdate) return 'accent'
  if (completed.value || info.value?.latestRevision) return 'success'
  return 'default'
})
const networkDisabled = computed(() => !networkReady.value || networkBusy.value || probing.value || updating.value || uncertain.value)

function stepStyle(index: number) {
  if (stage.value === index && failed.value) return 'bg-[var(--ui-danger-soft)] text-[var(--ui-danger)]'
  if (stage.value === index && (uncertain.value || disconnected.value)) return 'bg-[var(--ui-warning-soft)] text-[var(--ui-warning)]'
  if (index < stage.value || info.value?.updateState === 'success') return 'bg-[var(--ui-accent)] text-[var(--ui-accent-fg)]'
  if (stage.value === index && updating.value) return 'bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]'
  return 'bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]'
}
</script>

<template>
  <div class="mx-auto w-full min-w-0 max-w-5xl wrap-anywhere space-y-5 text-sm text-[var(--ui-text)]">
    <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">应用更新</h1>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-4 p-4 sm:p-6">
      <header class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="text-base font-semibold">版本与维护</h2>
        <UiBadge :variant="statusVariant" dot>{{ statusTitle }}</UiBadge>
      </header>
      <UiAlert v-if="checkError" :title="checkError" variant="warning" />
      <div class="grid grid-cols-2 gap-3">
        <div class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-4">
          <p class="text-xs text-[var(--ui-text-muted)]">当前版本</p>
          <p class="mt-1 font-mono text-lg font-semibold" :title="info?.currentRevision">{{ info ? revision(info.currentRevision) : '待检查' }}</p>
        </div>
        <div class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] p-4">
          <p class="text-xs text-[var(--ui-text-muted)]">最新版本</p>
          <p class="mt-1 font-mono text-lg font-semibold" :title="info?.latestRevision">{{ info?.latestRevision ? revision(info.latestRevision) : '待检查' }}</p>
        </div>
      </div>
      <p v-if="info?.publishedAt" class="text-xs text-[var(--ui-text-muted)]">最近发布于 {{ new Date(info.publishedAt).toLocaleString('zh-CN') }}</p>
      <UiAlert v-if="info && !info.updateEnabled" title="后台更新尚未启用" variant="warning"
        :description="info.disabledReason || '当前运行容器缺少更新配置。请按下方说明补齐 Compose 并重新创建容器，单独下载应用包不会启用此功能。'" />
      <div class="flex flex-col gap-2 sm:flex-row sm:flex-wrap max-md:[&>button]:min-h-10">
        <UiButton :loading="checking" :disabled="updating" @click="check(true)"><RefreshCw v-if="!checking" class="size-4" />检查更新</UiButton>
        <UiButton variant="primary" :loading="updating" :disabled="!info?.updateEnabled || !info?.hasUpdate || !info?.latestRevision || !!checkError || uncertain || checking || networkBusy || probing" @click="apply">
          <Download v-if="!updating" class="size-4" />{{ info && !info.updateEnabled ? '需先配置更新服务' : updating ? '更新中' : '更新到最新版' }}
        </UiButton>
        <UiButton v-if="uncertain" @click="resume">继续查看进度</UiButton>
        <UiButton v-if="hint === '更新完成，请刷新页面使用新版。'" @click="reloadPage">刷新页面</UiButton>
      </div>
      <div v-if="updating || uncertain || localFailure || info?.updateState" class="space-y-4 border-t border-[var(--ui-border)] pt-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="font-medium">{{ updating ? '当前更新任务' : '最近一次更新' }}</h3>
          <div v-if="startedAt" class="flex flex-wrap items-center gap-2 text-xs text-[var(--ui-text-muted)] tabular-nums">
            <Clock3 class="size-3.5" />已用时 {{ Math.floor(elapsed / 60) }} 分 {{ elapsed % 60 }} 秒
            <span v-if="info?.updateState === 'pulling' && info.downloadedBytes != null">
              已下载 {{ size(info.downloadedBytes) }}<template v-if="info.totalBytes"> / {{ size(info.totalBytes) }}</template>
            </span>
          </div>
        </div>
        <ol class="grid grid-cols-5 text-center text-xs text-[var(--ui-text-muted)]" aria-label="更新进度">
          <li v-for="(label, index) in stageNames" :key="label" class="relative flex flex-col items-center gap-2" :aria-current="index === stage ? 'step' : undefined">
            <span v-if="index" aria-hidden="true" class="absolute top-4 right-[calc(50%+1rem)] h-px w-[calc(100%-2rem)]"
              :class="index <= stage ? 'bg-[var(--ui-accent)]' : 'bg-[var(--ui-border)]'" />
            <span class="grid size-8 place-items-center rounded-full font-medium" :class="stepStyle(index)">
              <AlertTriangle v-if="index === stage && (failed || uncertain || disconnected)" class="size-4" />
              <Check v-else-if="index < stage || info?.updateState === 'success'" class="size-4" />
              <Loader2 v-else-if="updating && index === stage" class="size-4 animate-spin" />
              <template v-else>{{ index + 1 }}</template>
            </span>
            <span :class="{ 'font-semibold text-[var(--ui-text)]': index === stage }">{{ label }}</span>
          </li>
        </ol>
        <p v-if="updating && elapsed > 60 && info?.updateState === 'pulling'" class="text-[var(--ui-text-muted)]">正在下载应用包，应用仍可正常访问。代理速度和应用包大小会影响下载时间。</p>
        <p v-if="updating && info?.updateState === 'replacing'" class="text-[var(--ui-text-muted)]">正在重启应用，短暂断开属正常现象，恢复后继续获取进度。</p>
      </div>
      <UiAlert v-if="hint || info?.updateMessage" :title="hint || info?.updateMessage || ''"
        :variant="failed ? 'danger' : uncertain || disconnected ? 'warning' : completed ? 'success' : 'info'" />
      <p v-else-if="info && !info.hasUpdate" class="text-[var(--ui-text-muted)]">{{ info.currentRevision && info.currentRevision !== 'local' ? (info.latestRevision ? '当前无需更新。' : '应用包尚未发布，首次发布完成后即可检测更新。') : '本地构建请先使用正式 Docker 镜像。' }}</p>
    </section>

    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-4 p-4 sm:p-6">
      <header>
        <h2 class="text-base font-semibold">下载网络</h2>
        <p class="mt-1 text-[var(--ui-text-muted)]">选择应用包下载通道，保存后立即生效，无需修改 Compose 或重启容器。</p>
      </header>
      <fieldset :disabled="networkDisabled" class="min-w-0 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <legend class="font-medium">应用包加速</legend>
          <span v-if="probeResults.length" class="text-xs text-[var(--ui-text-muted)]">已测速 {{ probeResults.length }} 个节点（按首包响应耗时）</span>
        </div>
        <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap">
          <UiButton v-for="preset in networkPresets" :key="preset.label" size="sm" class="min-w-0 rounded-full max-md:min-h-10"
            :variant="network.mirrorUrl === preset.url ? 'primary' : 'outline'" :aria-pressed="network.mirrorUrl === preset.url"
            @click="network.mirrorUrl = preset.url">
            <span>{{ preset.label }}</span>
            <span v-if="probeMap[preset.url]" class="ml-1 rounded-full px-1.5 py-0.5 text-[11px] font-mono leading-none tabular-nums"
              :class="network.mirrorUrl === preset.url
                ? 'bg-white/20 text-current'
                : probeMap[preset.url]?.ok
                  ? 'bg-emerald-500/12 text-emerald-600 dark:text-emerald-400'
                  : 'bg-rose-500/10 text-rose-500'">
              {{ probeMap[preset.url]?.ok ? `${probeMap[preset.url]?.latencyMs}ms` : (probeMap[preset.url]?.error || '不可用') }}
            </span>
          </UiButton>
        </div>
        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <label for="update-mirror" class="block font-medium">自定义加速地址 / 自建 Worker</label>
            <span v-if="customProbeItem" class="rounded-full px-2 py-0.5 text-xs font-mono tabular-nums"
              :class="customProbeItem.ok ? 'bg-emerald-500/12 text-emerald-600 dark:text-emerald-400' : 'bg-rose-500/10 text-rose-500'">
              {{ customProbeItem.ok ? `自定义节点可用 · ${customProbeItem.latencyMs}ms` : `自定义节点异常 · ${customProbeItem.error || '不可用'}` }}
            </span>
          </div>
          <UiInput class="min-w-0 max-sm:h-11 max-sm:text-base" id="update-mirror" v-model="network.mirrorUrl" placeholder="https://gh.yourdomain.com 或公益加速地址，留空为直连" autocomplete="off" />
          <p class="text-xs leading-relaxed text-[var(--ui-text-muted)]">加速地址同时用于 GitHub API、更新清单（manifest.json）与应用包 ZIP；主通道超时或异常时会自动切换备用节点，全程校验 Ed25519 签名与 SHA-256。</p>
        </div>
        <div class="space-y-2">
          <label for="update-proxy" class="block font-medium">服务器网络代理（可选）</label>
          <UiInput class="min-w-0 max-sm:h-11 max-sm:text-base" id="update-proxy" v-model="network.proxyUrl" placeholder="http://192.168.1.10:7890 或 socks5://192.168.1.10:1080" autocomplete="off" />
          <p class="text-xs leading-relaxed text-[var(--ui-text-muted)]">Clash / Mihomo 常用 HTTP 7890、SOCKS5 7891，V2Ray 常用 SOCKS5 1080。请填写服务器能访问的代理 IP，容器内 127.0.0.1 指向容器自身。留空使用服务器默认网络。</p>
        </div>
        <div class="flex flex-col gap-2 sm:flex-row sm:flex-wrap max-md:[&>button]:min-h-10">
          <UiButton :loading="probing" :disabled="networkBusy" @click="probeMirrors"><Zap v-if="!probing" class="size-4" />一键测速选最快</UiButton>
          <UiButton :loading="networkBusy" :disabled="probing" @click="configureNetwork(true)"><Wifi v-if="!networkBusy" class="size-4" />测试当前连接</UiButton>
          <UiButton variant="primary" :loading="networkBusy" :disabled="probing" @click="configureNetwork(false)"><Save v-if="!networkBusy" class="size-4" />保存下载设置</UiButton>
        </div>
      </fieldset>
      <UiAlert v-if="networkMessage" :variant="networkError ? 'danger' : 'success'" :title="networkMessage" />
      <details class="group rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)]/50 p-3.5 sm:p-4">
        <summary class="-m-1 flex cursor-pointer list-none select-none items-center gap-2 rounded-lg p-1 text-sm font-medium outline-none transition-colors hover:text-[var(--ui-accent)] focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] [&::-webkit-details-marker]:hidden">
          <span class="grid size-5 shrink-0 place-items-center rounded-md bg-[var(--ui-bg)] text-[var(--ui-text-subtle)] transition-colors group-hover:text-[var(--ui-accent)]">
            <ChevronRight class="size-3.5 transition-transform duration-200 group-open:rotate-90" aria-hidden="true" />
          </span>
          自建 Cloudflare Worker 专属加速（晚高峰 24h 稳定，零成本）
        </summary>
        <div class="mt-3 space-y-3 text-xs leading-relaxed text-[var(--ui-text-muted)]">
          <p>公益加速在晚高峰容易限流或掉线。如果你有自己的域名与 Cloudflare 账号，5 分钟即可部署专属加速：仅代理 <code class="rounded bg-[var(--ui-bg)] px-1 py-0.5 text-[var(--ui-text)]">sunnyfancore/NestHub</code> 的 API 与 Release 下载，防止被他人盗刷，且同时加速版本检测与安装包。</p>
          <ol class="list-decimal space-y-1 pl-4">
            <li>登录 Cloudflare 控制台 → Workers &amp; Pages → 创建 Worker，粘贴下方代码并部署。</li>
            <li>在 Worker 的「设置 → 域和路由」中绑定自己的子域名（如 <code class="rounded bg-[var(--ui-bg)] px-1 py-0.5 text-[var(--ui-text)]">https://gh.yourdomain.com</code>，请勿使用默认 <code class="rounded bg-[var(--ui-bg)] px-1 py-0.5 text-[var(--ui-text)]">*.workers.dev</code>）。</li>
            <li>浏览器打开该域名看到 <code class="rounded bg-[var(--ui-bg)] px-1 py-0.5 text-[var(--ui-text)]">NestHub GitHub Mirror Ready</code> 后，填入上方「自定义加速地址」并保存即可。</li>
          </ol>
          <div class="rounded-xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-3">
            <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
              <span class="font-medium text-[var(--ui-text)]">Cloudflare Worker 模板（只放行 NestHub 仓库）</span>
              <UiButton size="sm" @click="copyWorkerScript"><Copy class="size-3.5" />复制 Worker 代码</UiButton>
            </div>
            <pre class="overflow-x-auto text-[11px] leading-5 text-[var(--ui-text)]"><code>{{ workerScript }}</code></pre>
          </div>
        </div>
      </details>
    </section>

    <details class="group rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs p-4 sm:p-6" :open="!!info && !info.updateEnabled">
      <summary class="-m-1.5 flex max-sm:min-h-10 cursor-pointer list-none select-none items-center gap-2.5 rounded-lg p-1.5 text-base font-semibold outline-none transition-colors hover:text-[var(--ui-accent)] focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)] [&::-webkit-details-marker]:hidden">
        <span class="grid size-6 shrink-0 place-items-center rounded-md bg-[var(--ui-subtle)] text-[var(--ui-text-subtle)] transition-colors group-hover:text-[var(--ui-accent)]">
          <ChevronRight class="size-4 transition-transform duration-200 group-open:rotate-90" aria-hidden="true" />
        </span>
        部署配置与更新说明
      </summary>
      <div class="mt-4 space-y-3 leading-relaxed text-[var(--ui-text-muted)] [overflow-wrap:anywhere]">
        <h3 class="font-semibold text-[var(--ui-text)]">首次启用后台更新</h3>
        <p>后台下载应用包、校验并重启应用。数据库、上传文件和配置保持在挂载目录中，新版本启动失败会自动恢复旧版本。</p>
        <div class="rounded-xl bg-[var(--ui-subtle)] p-4">
          <div class="mb-2 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <span class="font-medium">Docker Compose</span>
            <UiButton class="max-md:min-h-10" size="sm" @click="copyConfig"><Copy class="size-4" />复制配置</UiButton>
          </div>
          <pre class="overflow-x-auto text-xs leading-6 text-[var(--ui-text)]"><code>{{ composeConfig }}</code></pre>
        </div>
        <p>旧版首次需要更新一次基础镜像，安装应用启动器。之后日常更新无需 Docker socket、Watchtower 或额外更新容器。</p>
        <p>上方下载网络设置保存在 AppData/updates/network.json，优先于环境变量，随数据挂载保留。</p>
        <p>挂载目录需要允许容器用户（UID 1654）写入。应用版本保存在 AppData/updates，重建容器后仍会使用已更新版本。运行环境大版本升级时仍需更新基础镜像。</p>
        <a class="inline-flex max-sm:min-h-10 items-center gap-1 text-[var(--ui-accent)] hover:underline" href="https://github.com/sunnyfancore/NestHub/blob/main/docs/docker-deployment.md" target="_blank" rel="noopener noreferrer">查看完整部署说明<ExternalLink class="size-4" /></a>
      </div>
    </details>
  </div>
</template>
