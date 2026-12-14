<script setup lang="ts">
import { Copy, ExternalLink, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiCheckbox, UiDialog, UiEmpty, UiInput, UiSelect, UiSpinner, UiTextarea } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getAdminCategories } from '@/api/admin'
import { createShareLink, deleteShareLink, getShareLinks, type ShareLinkItem } from '@/api/share'
import type { AdminCategoryItem } from '@/types/models'

const loading = ref(false)
const saving = ref(false)
const shares = ref<ShareLinkItem[]>([])
const categories = ref<AdminCategoryItem[]>([])
const dialogVisible = ref(false)
const ready = ref(false)
const loadError = ref('')
const removing = ref<string[]>([])
const now = ref(Date.now())
let loadSequence = 0
let expiryTimer: ReturnType<typeof setInterval> | undefined

// datetime-local 需要本地时间，提交时再转成 UTC。
function localExpiry(days: number) {
  const time = new Date(Date.now() + days * 86400000)
  return new Date(time.getTime() - time.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

function initialForm() {
  return { categoryId: '', password: '', note: '', expireAt: localExpiry(7), neverExpires: false, maxViews: '' }
}

/** 访问次数快捷预设，null 表示不限。 */
const viewPresets = [
  { label: '不限', value: null },
  { label: '1 次', value: 1 },
  { label: '10 次', value: 10 },
  { label: '50 次', value: 50 },
] as const
function selectMaxViews(value: number | null) { form.value.maxViews = value === null ? '' : String(value) }
function isViewPreset(value: number | null) { return form.value.maxViews === (value === null ? '' : String(value)) }
function viewProgress(item: ShareLinkItem) {
  const count = item.viewCount ?? 0
  return item.maxViews ? `${count} / ${item.maxViews} 次` : `${count} 次`
}
function viewsExhausted(item: ShareLinkItem) { return !!item.maxViews && (item.viewCount ?? 0) >= item.maxViews }

const form = ref(initialForm())
/** 访问密码的内联校验提示，修改密码后自动清除。 */
const passwordError = ref('')
watch(() => form.value.password, () => { passwordError.value = '' })
const preset = ref<number | null>(7)
function selectExpiry(days: number) {
  preset.value = days
  form.value.expireAt = localExpiry(days)
}

const categoryOptions = computed(() => categories.value.map(item => ({
  label: item.parentName ? `${item.parentName} / ${item.name}` : item.name,
  value: item.id,
})))

async function load() {
  const sequence = ++loadSequence
  loading.value = true
  loadError.value = ''

  try {
    const [folders, records] = await Promise.all([getAdminCategories(), getShareLinks()])
    if (sequence !== loadSequence) return
    categories.value = folders
    shares.value = records
    ready.value = true
  } catch (error: any) {
    if (sequence !== loadSequence) return
    loadError.value = error?.response?.data?.message || '获取分享列表失败。'
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

async function submit() {
  if (saving.value || !ready.value) return
  if (!form.value.categoryId) {
    toast.warning('请选择要分享的分类。')
    return
  }

  // 仅含空格的密码会被服务端视为空值，从而意外创建公开分享，需在提交前拦截。
  if (form.value.password.length > 0 && !form.value.password.trim()) {
    passwordError.value = '密码不能仅包含空格'
    toast.warning('密码不能仅包含空格，留空表示公开分享。')
    return
  }
  if (form.value.password.trim() && form.value.password.trim().length < 6) {
    passwordError.value = '访问密码至少 6 位'
    toast.warning('访问密码至少 6 位。')
    return
  }
  const maxViewsText = String(form.value.maxViews ?? '').trim()
  const maxViews = maxViewsText ? Number(maxViewsText) : null
  if (maxViews !== null && (!Number.isInteger(maxViews) || maxViews < 1 || maxViews > 1000000)) {
    toast.warning('最大访问次数需为 1 - 1000000 之间的整数，留空表示不限。')
    return
  }
  const expiry = new Date(form.value.expireAt)
  if (!form.value.neverExpires && !(expiry.getTime() > Date.now())) {
    toast.warning('请选择未来的过期时间。')
    return
  }
  saving.value = true

  try {
    await createShareLink({
      categoryId: form.value.categoryId,
      password: form.value.password || undefined,
      note: form.value.note || undefined,
      expireAt: form.value.neverExpires ? undefined : expiry.toISOString(),
      neverExpires: form.value.neverExpires,
      maxViews,
    })
    toast.success('分享链接已创建。')
    dialogVisible.value = false
    form.value = initialForm()
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '创建分享失败。')
  } finally {
    saving.value = false
  }
}

async function remove(item: ShareLinkItem) {
  if (removing.value.includes(item.id)) return
  removing.value.push(item.id)
  try {
    const confirmed = await confirmDialog({
      title: '撤销分享', message: '撤销后，此链接将无法继续访问。确认撤销？', confirmText: '撤销', variant: 'danger',
    })
    if (!confirmed) return
    await deleteShareLink(item.id)
    ++loadSequence
    loading.value = false
    shares.value = shares.value.filter(share => share.id !== item.id)
    toast.success('分享已撤销。')
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '删除分享失败。')
  } finally {
    removing.value = removing.value.filter(id => id !== item.id)
  }
}

async function copy(item: ShareLinkItem) {
  now.value = Date.now()
  if (expired(item)) { toast.warning('分享已过期，请重新创建。'); return }
  if (viewsExhausted(item)) { toast.warning('分享访问次数已用完，请重新创建。'); return }
  if (await copyText(shareUrl(item))) {
    toast.success(item.hasPassword ? '链接已复制，请单独告知接收者访问密码。' : '分享链接已复制。')
  } else {
    toast.warning('无法自动复制，请从分享地址中手动复制。')
  }
}

function shareUrl(item: ShareLinkItem) { return `${window.location.origin}/share/${item.shareCode}` }
function date(value: string) { return new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : value + 'Z') }
function expired(item: ShareLinkItem) { return item.expireAt ? date(item.expireAt).getTime() <= now.value : false }
function openCreate() {
  form.value = initialForm()
  passwordError.value = ''
  preset.value = 7
  dialogVisible.value = true
}

onMounted(() => { load(); expiryTimer = setInterval(() => { now.value = Date.now() }, 1000) })
onBeforeUnmount(() => { ++loadSequence; if (expiryTimer) clearInterval(expiryTimer) })
</script>

<template>
  <div class="min-w-0 space-y-5 text-[var(--ui-text)]">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">书签分享</h1>
      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap">
        <UiButton variant="primary" class="h-10 sm:h-9" :disabled="!ready || !categories.length || saving" @click="openCreate"><Plus class="size-4" />创建分享</UiButton>
        <UiButton class="h-10 sm:h-9" :loading="loading" @click="load"><RefreshCw v-if="!loading" class="size-4" />刷新</UiButton>
      </div>
    </header>
    <UiAlert variant="info" title="分享选定分类及其子分类，内容随原分类更新。"
      description="链接默认 7 天有效。访问密码不会再次显示，请单独告知接收者。" />
    <UiAlert v-if="loadError" variant="warning" :title="loadError">
      <template #action><UiButton size="sm" :loading="loading" @click="load">重新加载</UiButton></template>
    </UiAlert>
    <UiAlert v-if="ready && !categories.length" title="还没有可分享的分类，请先在分类管理中创建分类。" />
    <section class="relative min-h-24 overflow-hidden rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs">
      <UiSpinner v-if="loading" overlay label="正在加载分享" />
      <div v-if="shares.length" class="hidden max-h-[65vh] overflow-x-auto md:block">
        <table class="w-full text-left text-sm whitespace-nowrap tabular-nums">
          <thead class="sticky top-0 z-10 bg-[var(--ui-subtle)]/70 text-xs text-[var(--ui-text-muted)] backdrop-blur-md [&_th]:px-4 [&_th]:py-3 [&_th]:font-medium">
            <tr>
              <th scope="col">分类与分享地址</th>
              <th scope="col">状态</th>
              <th scope="col">访问方式</th>
              <th scope="col">访问次数</th>
              <th scope="col" class="hidden xl:table-cell">创建时间</th>
              <th scope="col">过期时间</th>
              <th scope="col" class="hidden xl:table-cell">备注</th>
              <th scope="col">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-[var(--ui-border)] [&_td]:px-4 [&_td]:py-3">
            <tr v-for="row in shares" :key="row.id" class="transition-colors hover:bg-[var(--ui-hover)]">
              <td class="max-w-72">
                <p class="truncate font-medium" :title="row.categoryName || '分类已删除'">{{ row.categoryName || '分类已删除' }}</p>
                <a :href="shareUrl(row)" target="_blank" rel="noopener noreferrer" class="block truncate text-[var(--ui-accent)] hover:underline" :title="shareUrl(row)">{{ shareUrl(row) }}</a>
              </td>
              <td><UiBadge dot :variant="expired(row) ? 'default' : 'success'">{{ expired(row) ? '已过期' : '有效' }}</UiBadge></td>
              <td><UiBadge :variant="row.hasPassword ? 'warning' : 'accent'">{{ row.hasPassword ? '密码保护' : '公开链接' }}</UiBadge></td>
              <td class="text-xs">
                <p :class="viewsExhausted(row) ? 'font-medium text-[var(--ui-danger)]' : 'font-medium'">{{ viewProgress(row) }}</p>
                <p class="text-[var(--ui-text-subtle)]" :title="row.lastViewedAt ? date(row.lastViewedAt).toLocaleString() : ''">{{ row.lastViewedAt ? `最近 ${date(row.lastViewedAt).toLocaleString()}` : '尚未访问' }}</p>
              </td>
              <td class="hidden text-xs text-[var(--ui-text-muted)] xl:table-cell">{{ date(row.createdAt).toLocaleString() }}</td>
              <td class="text-xs">{{ row.expireAt ? date(row.expireAt).toLocaleString() : '不过期' }}</td>
              <td class="hidden max-w-48 truncate xl:table-cell" :title="row.note || ''">{{ row.note || '—' }}</td>
              <td>
                <div class="flex">
                  <a :href="shareUrl(row)" target="_blank" rel="noopener noreferrer" title="打开分享" aria-label="打开分享" class="inline-flex h-8 items-center justify-center gap-1.5 rounded-lg text-[var(--ui-text-muted)] hover:bg-[var(--ui-hover)] w-8"><ExternalLink class="size-4" /></a>
                  <UiButton size="icon" variant="ghost" aria-label="复制分享链接" title="复制分享链接" :disabled="expired(row) || viewsExhausted(row) || removing.includes(row.id)" @click="copy(row)"><Copy class="size-4" /></UiButton>
                  <UiButton size="icon" variant="ghost" class="text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]" aria-label="撤销分享" title="撤销分享" :loading="removing.includes(row.id)" @click="remove(row)"><Trash2 v-if="!removing.includes(row.id)" class="size-4" /></UiButton>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-if="shares.length" class="grid grid-cols-1 gap-3 p-3 sm:grid-cols-2 md:hidden">
        <article v-for="row in shares" :key="row.id" class="min-w-0 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-surface)] text-sm tabular-nums">
          <div class="min-w-0 space-y-2 p-3">
            <h2 class="truncate font-semibold" :title="row.categoryName || '分类已删除'">{{ row.categoryName || '分类已删除' }}</h2>
            <div class="flex flex-wrap items-center gap-1.5">
              <UiBadge dot :variant="expired(row) ? 'default' : 'success'">{{ expired(row) ? '已过期' : '有效' }}</UiBadge>
              <UiBadge :variant="row.hasPassword ? 'warning' : 'accent'">{{ row.hasPassword ? '密码保护' : '公开链接' }}</UiBadge>
              <UiBadge v-if="viewsExhausted(row)" variant="danger">次数已用完</UiBadge>
              <UiBadge v-else-if="row.maxViews === 1" variant="warning">阅后即焚</UiBadge>
            </div>
            <a :href="shareUrl(row)" target="_blank" rel="noopener noreferrer" class="block break-all text-[13px] text-[var(--ui-accent)] hover:underline" :title="shareUrl(row)">{{ shareUrl(row) }}</a>
            <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-xs text-[var(--ui-text-muted)]">
              <dt>创建于</dt><dd class="min-w-0">{{ date(row.createdAt).toLocaleString() }}</dd>
              <dt>访问</dt><dd class="min-w-0">{{ viewProgress(row) }}</dd>
              <dt>最近访问</dt><dd class="min-w-0">{{ row.lastViewedAt ? date(row.lastViewedAt).toLocaleString() : '尚未访问' }}</dd>
              <dt>到期</dt><dd class="min-w-0">{{ row.expireAt ? date(row.expireAt).toLocaleString() : '不过期' }}</dd>
              <template v-if="row.note"><dt>备注</dt><dd class="min-w-0 break-all">{{ row.note }}</dd></template>
            </dl>
          </div>
          <div class="grid grid-cols-3 gap-2 border-t border-[var(--ui-border)] p-2">
            <a :href="shareUrl(row)" target="_blank" rel="noopener noreferrer" title="打开分享" aria-label="打开分享" class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg text-[13px] font-medium text-[var(--ui-text-muted)] transition-colors hover:bg-[var(--ui-hover)] hover:text-[var(--ui-text)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ui-ring)]"><ExternalLink class="size-4" />打开</a>
            <UiButton size="sm" variant="ghost" class="h-10" :disabled="expired(row) || viewsExhausted(row) || removing.includes(row.id)" @click="copy(row)"><Copy class="size-4" />复制</UiButton>
            <UiButton size="sm" variant="ghost" class="h-10 text-[var(--ui-danger)] hover:bg-[var(--ui-danger-soft)] hover:text-[var(--ui-danger)]" :loading="removing.includes(row.id)" @click="remove(row)"><Trash2 v-if="!removing.includes(row.id)" class="size-4" />撤销</UiButton>
          </div>
        </article>
      </div>
      <UiEmpty v-if="ready && !shares.length && !loading && !loadError" title="暂无分享" description="创建分享后，即可将链接发给朋友。" />
    </section>

    <UiDialog v-model:open="dialogVisible" title="创建分享" :prevent-close="saving" :close-on-backdrop="false">
      <div class="space-y-4 text-sm">
        <div class="space-y-2">
          <p class="font-medium">分享分类</p>
          <UiSelect v-model="form.categoryId" :options="categoryOptions" :disabled="saving" placeholder="请选择分类" aria-label="分享分类" class="[&_[role=combobox]]:h-10 sm:[&_[role=combobox]]:h-9" />
        </div>
        <UiCheckbox v-model="form.neverExpires" :disabled="saving" label="不过期（主动撤销前一直有效）" />
        <div v-if="!form.neverExpires" class="space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <label for="share-expiry" class="mr-auto font-medium">过期时间</label>
            <UiButton v-for="days in [1, 7, 30]" :key="days" size="xs" class="h-10 min-w-14 rounded-full sm:h-7 sm:min-w-0" :disabled="saving"
              :variant="preset === days ? 'primary' : 'outline'" :aria-pressed="preset === days" @click="selectExpiry(days)">{{ days }} 天</UiButton>
          </div>
          <input id="share-expiry" v-model="form.expireAt" type="datetime-local" :disabled="saving" @input="preset = null"
            class="h-10 w-full min-w-0 rounded-lg sm:h-9 border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3 shadow-2xs focus:border-[var(--ui-accent)] focus:ring-2 focus:ring-[var(--ui-ring)] focus:outline-none" />
        </div>
        <div class="space-y-2">
          <div class="flex flex-wrap items-center gap-2">
            <label for="share-max-views" class="mr-auto font-medium">最大访问次数（可选）</label>
            <UiButton v-for="item in viewPresets" :key="item.label" size="xs" class="h-10 min-w-14 rounded-full sm:h-7 sm:min-w-0" :disabled="saving"
              :variant="isViewPreset(item.value) ? 'primary' : 'outline'" :aria-pressed="isViewPreset(item.value)" @click="selectMaxViews(item.value)">{{ item.label }}</UiButton>
          </div>
          <UiInput id="share-max-views" class="h-10 sm:h-9" v-model="form.maxViews" type="number" :min="1" :step="1" :disabled="saving" placeholder="留空表示不限次数" />
          <p class="text-xs text-[var(--ui-text-subtle)]">{{ form.maxViews === '1' ? '阅后即焚：首次访问后链接立即失效。' : '达到次数后链接自动失效。' }}</p>
        </div>
        <div class="space-y-2">
          <label for="share-password" class="block font-medium">访问密码（可选）</label>
          <UiInput id="share-password" class="h-10 sm:h-9" v-model="form.password" type="password" show-password :disabled="saving" :maxlength="32" autocomplete="new-password" placeholder="6 至 32 位，留空表示公开分享" />
          <p v-if="passwordError" id="share-password-error" class="text-xs text-[var(--ui-danger)]" role="alert">{{ passwordError }}</p>
        </div>
        <div class="space-y-2">
          <label for="share-note" class="block font-medium">备注</label>
          <UiTextarea id="share-note" v-model="form.note" :disabled="saving" :maxlength="255" placeholder="仅自己可见，不会展示给访问者" />
        </div>
      </div>
      <template #footer>
        <UiButton class="h-10 flex-1 sm:h-9 sm:flex-none" :disabled="saving" @click="dialogVisible = false">取消</UiButton>
        <UiButton variant="primary" class="h-10 flex-1 sm:h-9 sm:flex-none" :loading="saving" @click="submit">创建分享</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
