<script setup lang="ts">
import { Code2, Copy, Download, ExternalLink, KeyRound, Plus, Puzzle, RefreshCw, ShieldCheck, Trash2 } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiDialog, UiEmpty, UiInput, UiSelect, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { computed, onMounted, ref } from 'vue'
import { createApiKey, getApiKeys, revokeApiKey } from '@/api/apiKeys'
import { useAuthStore } from '@/stores/auth'
import type { ApiKeyItem, ApiKeyScope, CreatedApiKey } from '@/types/models'

const authStore = useAuthStore()
const chromeStoreUrl = 'https://chromewebstore.google.com/detail/nesthub/anlhoeladccnfaehoinbofpjiakgiiff'
const siteAddress = window.location.origin

async function copyAddress(value: string) {
  if (await copyText(value)) toast.success('已复制到剪贴板。')
  else toast.error('复制失败，请手动复制页面中的内容。')
}

const apiExamples = computed(() => {
  const tenantId = authStore.tenant?.id || '<tenant-id>'
  return [
    {
      title: '获取门户数据',
      method: 'GET',
      url: '/api/portal',
    },
    {
      title: '获取分类列表',
      method: 'GET',
      url: '/api/admin/categories',
    },
    {
      title: '获取链接列表',
      method: 'GET',
      url: '/api/admin/links',
    },
    {
      title: '查询指定租户的链接（仅超级管理员）',
      method: 'GET',
      url: `/api/admin/links?targetTenantId=${tenantId}`,
    },
  ]
})

// ── 长期 API Key ──
const keys = ref<ApiKeyItem[]>([])
const keysLoading = ref(false)
const keysError = ref('')
const createVisible = ref(false)
const creating = ref(false)
const createdKey = ref<CreatedApiKey | null>(null)
const revokingId = ref('')
const keyForm = ref<{ name: string; scopes: string; expires: string }>({ name: '', scopes: 'write', expires: '365' })
const keyNameError = ref('')

const scopeOptions = [
  { value: 'write', label: '可写（读取 + 添加/修改链接）' },
  { value: 'read', label: '只读（仅读取数据）' },
]
const expiresOptions = [
  { value: '30', label: '30 天' },
  { value: '90', label: '90 天' },
  { value: '180', label: '180 天' },
  { value: '365', label: '1 年' },
  { value: 'never', label: '永不过期' },
]

function formatTime(value?: string | null, empty = '—') {
  if (!value) return empty
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? empty : date.toLocaleString()
}

function isExpired(item: ApiKeyItem) {
  return !!item.expiresAt && new Date(item.expiresAt).getTime() < Date.now()
}

function scopeLabel(scopes: string) {
  return scopes === 'write' ? '可写' : scopes === 'read' ? '只读' : scopes
}

async function loadKeys() {
  keysLoading.value = true
  keysError.value = ''
  try {
    keys.value = await getApiKeys()
  } catch (error: any) {
    keysError.value = error?.response?.data?.message || 'API 密钥列表读取失败。'
  } finally {
    keysLoading.value = false
  }
}

function openCreateKey() {
  keyForm.value = { name: '', scopes: 'write', expires: '365' }
  keyNameError.value = ''
  createVisible.value = true
}

async function submitCreateKey() {
  if (creating.value) return
  const name = keyForm.value.name.trim()
  if (!name) {
    keyNameError.value = '请输入设备或用途名称。'
    return
  }
  creating.value = true
  try {
    const expires = keyForm.value.expires
    const created = await createApiKey({
      name: name.slice(0, 64),
      scopes: (keyForm.value.scopes === 'read' ? 'read' : 'write') as ApiKeyScope,
      expiresInDays: expires === 'never' ? null : Number(expires),
    })
    createVisible.value = false
    createdKey.value = created
    const { plainKey: _plain, ...item } = created
    keys.value = [item, ...keys.value.filter(key => key.id !== item.id)]
  } catch (error: any) {
    toast.error(error?.response?.data?.message || 'API 密钥创建失败。')
  } finally {
    creating.value = false
  }
}

async function copyCreatedKey() {
  if (!createdKey.value) return
  if (await copyText(createdKey.value.plainKey)) toast.success('密钥已复制，请妥善保管。')
  else toast.error('复制失败，请手动选中复制。')
}

async function revokeKey(item: ApiKeyItem) {
  const confirmed = await confirmDialog({
    title: '吊销 API 密钥',
    message: `吊销后使用「${item.name}」的设备或扩展将立即失去访问权限，确认吊销吗？`,
    confirmText: '吊销',
    variant: 'danger',
  })
  if (!confirmed) return
  revokingId.value = item.id
  try {
    await revokeApiKey(item.id)
    keys.value = keys.value.filter(key => key.id !== item.id)
    toast.success('密钥已吊销。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '密钥吊销失败。')
  } finally {
    revokingId.value = ''
  }
}

onMounted(loadKeys)

async function copyToken() {
  if (!authStore.token) {
    toast.warning('当前没有可用的登录令牌。')
    return
  }

  if (await copyText(authStore.token)) toast.success('当前令牌已复制，请妥善保管。')
  else toast.error('无法复制，请允许浏览器访问剪贴板后重试。')
}
</script>

<template>
  <div class="mx-auto w-full min-w-0 max-w-5xl wrap-anywhere space-y-5 text-sm leading-relaxed text-[var(--ui-text)]">
    <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">浏览器扩展与 API</h1>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-4 p-4 sm:p-6">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div class="flex min-w-0 items-start gap-3">
          <span class="rounded-xl bg-[var(--ui-accent-soft)] p-2.5 text-[var(--ui-accent)]"><ShieldCheck class="size-5" /></span>
          <div class="min-w-0">
            <h2 class="text-base font-semibold">长期 API 密钥管理</h2>
            <p class="mt-1 text-[var(--ui-text-muted)]">为浏览器扩展、脚本或其他设备单独签发长期密钥，可随时吊销，不受网页登录过期影响。</p>
          </div>
        </div>
        <div class="grid grid-cols-2 gap-2 sm:flex sm:shrink-0">
          <UiButton class="max-md:min-h-10" size="sm" :loading="keysLoading" @click="loadKeys"><RefreshCw v-if="!keysLoading" class="size-4" />刷新</UiButton>
          <UiButton class="max-md:min-h-10" size="sm" variant="primary" @click="openCreateKey"><Plus class="size-4" />创建密钥</UiButton>
        </div>
      </header>
      <UiAlert v-if="keysError" variant="warning" :title="keysError">
        <template #action><UiButton size="sm" :loading="keysLoading" @click="loadKeys">重新加载</UiButton></template>
      </UiAlert>
      <div class="relative min-h-20">
        <UiSpinner v-if="keysLoading && !keys.length" overlay label="加载密钥中" />
        <ul v-if="keys.length" class="divide-y divide-[var(--ui-border)] rounded-xl border border-[var(--ui-border)]">
          <li v-for="item in keys" :key="item.id" class="flex min-w-0 flex-col gap-2 p-3 sm:flex-row sm:items-center sm:gap-4">
            <div class="min-w-0 flex-1 space-y-1">
              <div class="flex min-w-0 flex-wrap items-center gap-2">
                <span class="truncate font-medium" :title="item.name">{{ item.name }}</span>
                <UiBadge :variant="item.scopes === 'write' ? 'accent' : 'default'">{{ scopeLabel(item.scopes) }}</UiBadge>
                <UiBadge v-if="isExpired(item)" variant="danger">已过期</UiBadge>
              </div>
              <code class="block text-xs text-[var(--ui-text-muted)]">{{ item.keyPrefix }}…</code>
              <div class="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-[var(--ui-text-subtle)]">
                <span>最后使用：{{ formatTime(item.lastUsedAt, '从未使用') }}</span>
                <span>过期时间：{{ formatTime(item.expiresAt, '永不过期') }}</span>
                <span>创建于：{{ formatTime(item.createdAt) }}</span>
              </div>
            </div>
            <UiButton
              size="sm"
              variant="danger-outline"
              class="shrink-0 max-md:min-h-10"
              :loading="revokingId === item.id"
              :disabled="!!revokingId && revokingId !== item.id"
              @click="revokeKey(item)"
            ><Trash2 v-if="revokingId !== item.id" class="size-4" />吊销</UiButton>
          </li>
        </ul>
        <UiEmpty v-else-if="!keysLoading && !keysError" title="还没有长期 API 密钥" description="创建后可直接粘贴到浏览器扩展或脚本中使用。">
          <template #action><UiButton variant="primary" @click="openCreateKey"><Plus class="size-4" />创建密钥</UiButton></template>
        </UiEmpty>
      </div>
    </section>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-5 p-4 sm:p-6">
      <header class="flex items-start gap-3">
        <span class="rounded-xl bg-[var(--ui-accent-soft)] p-2.5 text-[var(--ui-accent)]"><Puzzle class="size-5" /></span>
        <div>
          <h2 class="text-base font-semibold">NestHub 快捷收藏</h2>
          <p class="mt-1 text-[var(--ui-text-muted)]">在 Chrome、Edge 或 Brave 中自动带入网页标题和地址，按分类保存到导航。</p>
        </div>
      </header>
      <div class="grid gap-4 md:grid-cols-2">
        <section class="space-y-3 rounded-xl border border-[var(--ui-border)] p-4">
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-semibold">商店安装</h3>
            <UiBadge variant="success">自动更新</UiBadge>
          </div>
          <p class="text-[var(--ui-text-muted)]">打开 Chrome 商店详情页，点击「添加至 Chrome」，再将扩展固定到工具栏。</p>
          <a :href="chromeStoreUrl" target="_blank" rel="noopener noreferrer"
            class="inline-flex h-10 w-full items-center justify-center sm:h-9 sm:w-auto gap-2 rounded-lg bg-[var(--ui-accent)] px-3.5 font-medium text-[var(--ui-accent-fg)] hover:bg-[var(--ui-accent-hover)]">
            前往 Chrome 商店 <ExternalLink class="size-4" />
          </a>
          <p class="text-xs text-[var(--ui-text-muted)]">扩展审核期间或商店暂不可用时，可手动安装。</p>
        </section>
        <section class="space-y-3 rounded-xl border border-[var(--ui-border)] p-4">
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-semibold">手动安装</h3>
            <UiBadge>本站发布包</UiBadge>
          </div>
          <p class="text-[var(--ui-text-muted)]">将压缩包解压到固定目录，复制下方对应地址，在浏览器地址栏打开扩展管理页。</p>
          <a href="/downloads/nesthub-extension.zip" download="nesthub-extension.zip"
            class="inline-flex h-10 w-full items-center justify-center sm:h-9 sm:w-auto gap-2 rounded-lg border border-[var(--ui-border-strong)] px-3.5 font-medium hover:bg-[var(--ui-hover)]">
            <Download class="size-4" />下载扩展 ZIP
          </a>
          <div class="space-y-1.5">
            <div v-for="url in ['chrome://extensions', 'edge://extensions']" :key="url" class="flex items-center gap-2 rounded-lg bg-[var(--ui-subtle)] py-1 pr-1 pl-3">
              <code class="min-w-0 flex-1 text-xs break-all">{{ url }}</code>
              <UiButton size="icon" class="shrink-0 max-md:size-10" variant="ghost" :aria-label="'复制 ' + url" title="复制地址" @click="copyAddress(url)"><Copy class="size-4" /></UiButton>
            </div>
          </div>
          <p class="text-xs leading-relaxed text-[var(--ui-text-muted)]">开启「开发者模式」，点击「加载已解压的扩展程序」，选择包含 manifest.json 的目录。安装后请保留该目录。</p>
        </section>
      </div>
      <section class="space-y-3">
        <h3 class="font-semibold">连接你的 NestHub</h3>
        <p class="text-[var(--ui-text-muted)]">从 v1.5.0 起，扩展可自动同步网站登录状态。授权后，登录本站即可连接，退出登录时会同步断开。</p>
        <div class="flex flex-col gap-2 rounded-xl sm:flex-row sm:flex-wrap sm:items-center bg-[var(--ui-subtle)] p-3">
          <code class="min-w-0 flex-auto break-all">{{ siteAddress }}</code>
          <UiButton class="max-md:min-h-10" size="sm" variant="primary" @click="copyAddress(siteAddress)"><Copy class="size-4" />复制站点地址</UiButton>
        </div>
        <ol class="list-decimal space-y-2 pl-5 text-[var(--ui-text-muted)] marker:text-[var(--ui-accent)]">
          <li>打开工具栏中的「NestHub 快捷收藏」，确认站点地址，点击「使用网站登录状态连接」并允许访问本站。如提示登录，请在打开的网页中登录。</li>
          <li>打开要收藏的网页，确认标题和地址，选择分类并点击「添加到 NestHub」。可在「添加描述和标签」中补充信息。</li>
          <li>如需贴边按钮，在「插件设置」中勾选「在网页上显示贴边收藏按钮」并授权。拖动到网页左侧或右侧后，位置会自动保存。</li>
        </ol>
        <details class="space-y-2 text-[var(--ui-text-muted)]">
          <summary class="max-sm:min-h-10 max-sm:py-2 cursor-pointer font-medium text-[var(--ui-text)]">无法自动同步？改用 API 密钥手动连接</summary>
          <p>推荐在上方「长期 API 密钥管理」中创建一个可写密钥，在扩展中填写站点地址，展开「改用 API 令牌手动连接」，直接粘贴以 <code>nh_</code> 开头的长期密钥并点击「验证并连接」。长期密钥不会随网站退出或登录过期而失效，不再需要时可随时吊销。</p>
          <p>也可临时复制当前登录令牌，但它会随登录过期，需要重新复制。</p>
          <UiButton class="max-md:min-h-10" size="sm" @click="copyToken"><KeyRound class="size-4" />复制 API 令牌</UiButton>
        </details>
        <details class="space-y-2 border-t border-[var(--ui-border)] pt-3 text-[var(--ui-text-muted)] [overflow-wrap:anywhere]">
          <summary class="max-sm:min-h-10 max-sm:py-2 cursor-pointer font-medium text-[var(--ui-text)]">快捷键与常见问题</summary>
          <p>快捷键未生效？在 <code>chrome://extensions/shortcuts</code> 或 <code>edge://extensions/shortcuts</code> 中绑定 <kbd>Alt+Shift+B</kbd>，有冲突时换一个组合。</p>
          <p>没有分类时请先在本站创建分类，再在扩展中刷新。</p>
          <p>看不到浮窗时，请确认已授权并刷新网页。浏览器内部页和扩展商店禁止注入浮窗。</p>
          <p>手动更新时，关闭扩展收藏窗口，将新版解压覆盖到原目录，点击扩展管理页的「重新加载」，再刷新已打开的网页。</p>
        </details>
      </section>
    </section>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-4 p-4 sm:p-6">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h2 class="flex items-center gap-2 text-base font-semibold"><Code2 class="size-5 text-[var(--ui-accent)]" />API 调用说明</h2>
        <UiButton class="max-md:min-h-10" variant="primary" size="sm" @click="copyToken"><Copy class="size-4" />复制当前 JWT</UiButton>
      </header>
      <p class="text-[var(--ui-text-muted)]">API 使用 Bearer 鉴权。在请求头中添加 <code>Authorization: Bearer &lt;令牌&gt;</code>，令牌可以是上方创建的长期 API 密钥（<code>nh_...</code>，推荐），也可以是当前登录的 JWT。只读密钥仅能调用读取类接口。</p>
      <p class="text-[var(--ui-text-muted)]">超级管理员查询其他租户时，请将示例中的 <code>targetTenantId</code> 查询参数替换为目标租户 ID。</p>
      <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
        <article v-for="item in apiExamples" :key="item.title" class="flex min-w-0 items-center gap-3 rounded-xl border border-[var(--ui-border)] p-3">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <UiBadge :variant="item.method === 'GET' ? 'accent' : 'default'">{{ item.method }}</UiBadge>
              <h3 class="font-medium">{{ item.title }}</h3>
            </div>
            <code class="mt-2 block text-xs break-all text-[var(--ui-text-muted)]">{{ item.url }}</code>
          </div>
          <UiButton size="icon" class="shrink-0 max-md:size-10" variant="ghost" :aria-label="'复制' + item.title" title="复制" @click="copyAddress(item.url)"><Copy class="size-4" /></UiButton>
        </article>
      </div>
    </section>

    <UiDialog
      :open="createVisible"
      title="创建长期 API 密钥"
      description="为每台设备或每个用途单独创建密钥，便于单独吊销。"
      :prevent-close="creating"
      @update:open="createVisible = $event"
    >
      <form class="space-y-4" @submit.prevent="submitCreateKey">
        <div class="space-y-1.5">
          <label for="api-key-name" class="block text-[13px] font-medium">名称 <span class="text-[var(--ui-danger)]">*</span></label>
          <UiInput id="api-key-name" v-model="keyForm.name" :maxlength="64" :disabled="creating" placeholder="例如：办公室 Chrome 扩展" @update:model-value="keyNameError = ''" />
          <p v-if="keyNameError" class="m-0 text-xs text-[var(--ui-danger)]">{{ keyNameError }}</p>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="space-y-1.5">
            <label class="block text-[13px] font-medium">权限</label>
            <UiSelect v-model="keyForm.scopes" :options="scopeOptions" :disabled="creating" />
          </div>
          <div class="space-y-1.5">
            <label class="block text-[13px] font-medium">有效期</label>
            <UiSelect v-model="keyForm.expires" :options="expiresOptions" :disabled="creating" />
          </div>
        </div>
      </form>
      <template #footer>
        <UiButton :disabled="creating" @click="createVisible = false">取消</UiButton>
        <UiButton variant="primary" :loading="creating" @click="submitCreateKey">创建</UiButton>
      </template>
    </UiDialog>

    <UiDialog
      :open="!!createdKey"
      title="密钥已创建"
      :close-on-backdrop="false"
      @update:open="!$event && (createdKey = null)"
    >
      <div v-if="createdKey" class="space-y-3 text-sm">
        <UiAlert variant="warning" title="完整密钥仅显示这一次，关闭后无法再次查看，请立即复制保存。" />
        <div class="flex min-w-0 flex-col gap-2 rounded-xl bg-[var(--ui-subtle)] p-3 sm:flex-row sm:items-center">
          <code class="min-w-0 flex-1 select-all break-all text-xs">{{ createdKey.plainKey }}</code>
          <UiButton size="sm" variant="primary" class="shrink-0 max-md:min-h-10" @click="copyCreatedKey"><Copy class="size-4" />复制密钥</UiButton>
        </div>
        <p class="text-xs text-[var(--ui-text-muted)]">名称：{{ createdKey.name }} · 权限：{{ scopeLabel(createdKey.scopes) }} · 过期：{{ formatTime(createdKey.expiresAt, '永不过期') }}</p>
      </div>
      <template #footer>
        <UiButton variant="primary" @click="createdKey = null">我已保存</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
