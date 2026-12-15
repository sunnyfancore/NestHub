<script setup lang="ts">
import { createHttpClient, http } from '@/api/http'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import ConfiguredIcon from '@/components/icons/ConfiguredIcon.vue'
import PortalSiteIcon from '@/components/portal/PortalSiteIcon.vue'
import { AUTH_TOKEN_KEY } from '@/stores/auth'
import '@/styles/share.css'

interface Info { categoryName: string; requiresPassword: boolean; expireAt: string | null }
interface ShareLinkItem { title: string; url: string; description?: string; iconUrl?: string | null; fontIcon?: string | null }
interface Content { categories: { name: string; links: ShareLinkItem[] }[]; importToken?: string }
const route = useRoute()
// Public password failures must not trigger the application's login/token renewal interceptor.
const client = createHttpClient({ baseURL: import.meta.env.VITE_API_BASE_URL || '/api', timeout: 15000, auth: false })
const info = ref<Info | null>(null), content = ref<Content | null>(null)
const password = ref(''), error = ref(''), loading = ref(false), keyword = ref('')
const passwordError = ref('')
const retrySeconds = ref(0)
const isDark = ref(false)
const importing = ref(false)
const importNotice = ref('')
const isLoggedIn = ref(Boolean(typeof localStorage !== 'undefined' && localStorage.getItem(AUTH_TOKEN_KEY)))

const SHARE_DARK_KEY = 'nesthub.share-dark'
function applyShareDark(dark: boolean) {
  isDark.value = dark
  document.documentElement.classList.toggle('dark', dark)
}
function toggleShareDark() {
  const next = !isDark.value
  applyShareDark(next)
  try { localStorage.setItem(SHARE_DARK_KEY, next ? '1' : '0') } catch { /* ignore */ }
}

async function importToMySpace() {
  if (importing.value || !content.value) return
  importing.value = true
  importNotice.value = ''
  try {
    const { data } = await http.post<{ categoriesCreated: number; linksCreated: number; linksSkipped: number }>(
      `/shares/public/${encodeURIComponent(code.value)}/import`,
      { password: password.value || undefined, importToken: content.value.importToken || undefined },
      { timeout: 60000 },
    )
    importNotice.value = `已转存到你的空间：新建分类 ${data.categoriesCreated} 个，导入链接 ${data.linksCreated} 条，跳过重复 ${data.linksSkipped} 条。`
  } catch (e: any) {
    importNotice.value = e?.response?.data?.message || '转存失败，请确认登录状态后重试。'
  } finally {
    importing.value = false
  }
}
let retryTimer: ReturnType<typeof setInterval> | undefined
let controller: AbortController | null = null
const code = computed(() => String(route.params.code || ''))
const groups = computed(() => content.value?.categories.map(group => ({ ...group, links: group.links.filter(link =>
  `${link.title} ${link.description || ''} ${link.url}`.toLocaleLowerCase().includes(keyword.value.trim().toLocaleLowerCase()),
) })).filter(group => group.links.length) || [])
const count = computed(() => content.value?.categories.reduce((total, group) => total + group.links.length, 0) || 0)
const matchedCount = computed(() => groups.value.reduce((total, group) => total + group.links.length, 0))
function safeUrl(url: string) { try { const parsed = new URL(url); return ['http:', 'https:'].includes(parsed.protocol) && !parsed.username && !parsed.password ? parsed.href : undefined } catch { return undefined } }
function expiry(value: string) { return new Date(/[zZ]|[+-]\d\d:\d\d$/.test(value) ? value : value + 'Z').toLocaleString() }
function clearRetry() { if (retryTimer) clearInterval(retryTimer); retryTimer = undefined; retrySeconds.value = 0 }
/** 密码错误留在解锁表单内，其他失败沿用通用提示和限流倒计时。 */
function handleFailure(e: any, fallback: string) {
  if (e.response?.status === 403 && info.value) {
    content.value = null
    info.value.requiresPassword = true
    passwordError.value = e.response.data?.message || '访问密码不正确。'
    nextTick(() => document.querySelector<HTMLInputElement>('#share-password')?.focus())
    return
  }
  error.value = e.response?.data?.message || fallback
  if ([403, 404].includes(e.response?.status)) content.value = null
  if (e.response?.status === 404) { info.value = null; password.value = '' }
  if (e.response?.status === 429) {
    clearRetry()
    const delay = Number(e.response.headers?.['retry-after'])
    retrySeconds.value = Number.isFinite(delay) && delay > 0 ? Math.min(Math.ceil(delay), 300) : 60
    retryTimer = setInterval(() => { if (--retrySeconds.value <= 0) clearRetry() }, 1000)
  }
}

async function read() {
  if (loading.value || retrySeconds.value) return
  controller?.abort()
  const request = new AbortController(); controller = request
  loading.value = true; error.value = ''; passwordError.value = ''
  try {
    const response = await client.post<Content>(`/shares/public/${encodeURIComponent(code.value)}/access`, { password: password.value }, { signal: request.signal })
    if (!request.signal.aborted) content.value = response.data
  } catch (e: any) {
    if (request.signal.aborted) return
    handleFailure(e, '读取失败，请检查网络后重试。已显示的内容可能不是最新版本。')
  } finally { if (!request.signal.aborted) loading.value = false }
}
async function load() {
  clearRetry()
  passwordError.value = ''
  controller?.abort()
  const request = new AbortController(); controller = request
  loading.value = true; error.value = ''; info.value = null; content.value = null; password.value = ''; keyword.value = ''
  try { const response = await client.get<Info>(`/shares/public/${encodeURIComponent(code.value)}`, { signal: request.signal }); if (!request.signal.aborted) info.value = response.data }
  catch (e: any) { if (!request.signal.aborted) handleFailure(e, '无法读取分享，请检查网络后重试。') }
  finally { if (!request.signal.aborted) loading.value = false }
  if (!request.signal.aborted && info.value && !info.value.requiresPassword) await read()
}
let previousReferrer: string | null = null, referrerMeta: HTMLMetaElement | null = null, addedReferrer = false
let robotsMeta: HTMLMetaElement | null = null
let previousDark = false
onMounted(() => {
  previousDark = document.documentElement.classList.contains('dark')
  try {
    const saved = localStorage.getItem(SHARE_DARK_KEY)
    applyShareDark(saved === '1' || (saved === null && window.matchMedia('(prefers-color-scheme: dark)').matches))
  } catch { /* ignore */ }
  referrerMeta = document.querySelector('meta[name="referrer"]')
  previousReferrer = referrerMeta?.content ?? null
  if (!referrerMeta) { referrerMeta = document.createElement('meta'); referrerMeta.name = 'referrer'; document.head.append(referrerMeta); addedReferrer = true }
  referrerMeta.content = 'no-referrer'
  robotsMeta = document.createElement('meta'); robotsMeta.name = 'robots'; robotsMeta.content = 'noindex,nofollow'; document.head.append(robotsMeta)
})
onBeforeUnmount(() => { document.documentElement.classList.toggle('dark', previousDark); controller?.abort(); clearRetry(); password.value = ''; robotsMeta?.remove(); if (addedReferrer) referrerMeta?.remove(); else if (referrerMeta && previousReferrer !== null) referrerMeta.content = previousReferrer })
watch(code, load, { immediate: true })
</script>

<template>
  <main class="share-page">
    <div class="share-page__inner">
      <header class="share-hero">
        <div class="share-hero__top">
          <span class="share-hero__brand"><span class="share-hero__dot" aria-hidden="true"></span>NestHub · 书签分享</span>
          <button class="share-btn share-theme-btn" type="button" @click="toggleShareDark">
            {{ isDark ? '切换亮色' : '切换暗色' }}
          </button>
        </div>
        <h1 class="share-hero__title">{{ info?.categoryName || '查看分享' }}</h1>
        <p v-if="info" class="share-hero__meta">{{ info.expireAt ? `有效期至 ${expiry(info.expireAt)}` : '分享长期有效' }}</p>
      </header>

      <section v-if="error" class="share-notice" role="alert">
        <p>{{ error }}</p>
        <button class="share-btn" type="button" :disabled="loading || retrySeconds > 0" @click="info ? read() : load()">{{ retrySeconds ? `${retrySeconds} 秒后可重试` : '重新尝试' }}</button>
      </section>

      <section v-if="info?.requiresPassword && !content" class="share-unlock" aria-labelledby="share-unlock-title">
        <h2 id="share-unlock-title" class="share-unlock__title">请输入访问密码</h2>
        <p class="share-unlock__hint">此分享受密码保护，无需登录 NestHub。</p>
        <form class="share-unlock__form" @submit.prevent="read">
          <label class="share-field__label" for="share-password">访问密码</label>
          <input
            id="share-password" v-model="password" class="share-input" type="password" maxlength="32" autocomplete="off"
            :disabled="loading" required :aria-invalid="!!passwordError"
            :aria-describedby="passwordError ? 'share-password-error' : undefined" @input="passwordError = ''"
          />
          <p v-if="passwordError" id="share-password-error" role="alert" class="m-0 text-sm text-[var(--nh-danger)]">{{ passwordError }}</p>
          <button class="share-btn share-btn--primary" type="submit" :disabled="loading || retrySeconds > 0">{{ loading ? '正在验证…' : '查看书签' }}</button>
        </form>
      </section>

      <p v-if="loading" class="share-status" role="status">正在读取分享…</p>

      <template v-if="content">
        <div class="share-toolbar">
          <label class="share-filter">
            <span class="share-filter__label">搜索分享内的书签</span>
            <input v-model="keyword" class="share-input" type="search" placeholder="搜索标题、描述或网址" />
          </label>
          <button class="share-btn" type="button" :disabled="loading || retrySeconds > 0" @click="read">{{ loading ? '正在刷新…' : '刷新内容' }}</button>
          <button
            v-if="isLoggedIn"
            class="share-btn share-btn--primary"
            type="button"
            title="将当前分享的分类与书签合并转存到你的空间（15 分钟内不重复扣减访问次数）"
            :disabled="importing || loading"
            @click="importToMySpace"
          >
            {{ importing ? '正在转存…' : '一键转存到我的空间' }}
          </button>
        </div>
        <p v-if="importNotice" class="share-import-notice" role="status">{{ importNotice }}</p>
        <p class="share-status" aria-live="polite">{{ keyword.trim() ? `找到 ${matchedCount} / ${count} 个书签` : `共 ${count} 个书签` }} · 分享内容随原分类更新</p>
        <section v-for="(group, index) in groups" :key="index" class="share-group">
          <h2 class="share-group__title">{{ group.name }}<span class="share-group__count">{{ group.links.length }}</span></h2>
          <div class="share-grid">
            <a v-for="(link, i) in group.links" :key="i" class="share-link" :href="safeUrl(link.url)" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">
              <div class="share-link__row">
                <span class="share-link__icon" aria-hidden="true">
                  <ConfiguredIcon v-if="link.fontIcon" :icon="link.fontIcon" fallback="link" />
                  <PortalSiteIcon v-else :url="link.url" :icon-url="link.iconUrl" :title="link.title" />
                </span>
                <div class="share-link__body">
                  <strong class="share-link__title">{{ link.title }}</strong>
                  <p v-if="link.description" class="share-link__desc">{{ link.description }}</p>
                  <small class="share-link__url">{{ link.url }}</small>
                </div>
              </div>
            </a>
          </div>
        </section>
        <p v-if="!groups.length" class="share-empty">{{ keyword ? '没有匹配的书签，试试其他关键词。' : '这个分类暂时没有可分享的书签。' }}</p>
      </template>

      <footer class="share-footer">仅展示分享者选定分类及其子分类 · 不包含后台管理权限</footer>
    </div>
  </main>
</template>
