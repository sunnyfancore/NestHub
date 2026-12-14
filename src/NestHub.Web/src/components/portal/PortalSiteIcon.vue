<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  discoverSiteIcons,
  iconCacheKey,
  iconFailed,
  isPrivateHost,
  rememberIcon,
  rememberIconFailure,
  rememberedIcon,
  safeIconSource,
  serviceSiteIcons,
} from './siteIcons'

// 中等明度的柔和渐变：白色字形在亮/暗主题上都保持足够对比度。
const MONO_PALETTES = [
  'linear-gradient(135deg, #4f46e5, #6d6af0)',
  'linear-gradient(135deg, #1d4ed8, #3b82f6)',
  'linear-gradient(135deg, #0369a1, #0ea5e9)',
  'linear-gradient(135deg, #0e7490, #06a3b8)',
  'linear-gradient(135deg, #0f766e, #14a394)',
  'linear-gradient(135deg, #047857, #10a374)',
  'linear-gradient(135deg, #4d7c0f, #6a9a1f)',
  'linear-gradient(135deg, #b45309, #d97706)',
  'linear-gradient(135deg, #c2410c, #ea6a2a)',
  'linear-gradient(135deg, #be123c, #e5475f)',
  'linear-gradient(135deg, #be185d, #dd4b8c)',
  'linear-gradient(135deg, #a21caf, #c548d6)',
  'linear-gradient(135deg, #6d28d9, #8b5cf6)',
  'linear-gradient(135deg, #475569, #6b7a90)',
] as const

const props = defineProps<{ url: string; iconUrl?: string | null; title: string }>()
const failed = ref(new Set<string>())
const discovered = ref<string[]>([])
const discoveryAttempted = ref(false)
const loaded = ref(false)
let disposed = false

const cacheKey = computed(() => iconCacheKey(props.url, props.iconUrl))
const remembered = ref('')

const candidates = computed(() =>
  [
    ...new Set(
      [
        remembered.value,
        ...(props.iconUrl ? [props.iconUrl] : []),
        ...serviceSiteIcons(props.url),
        ...discovered.value,
      ]
        .map(safeIconSource)
        .filter(Boolean),
    ),
  ],
)

const source = computed(() =>
  candidates.value.find((candidate) => !failed.value.has(candidate) && !iconFailed(candidate)),
)

/**
 * 兜底首字：中日韩文字取首字；英文多词取前两词首字母，驼峰取前两个大写字母，否则取首字母。
 */
const letter = computed(() => {
  const title = props.title.trim()
  const chars = Array.from(title)
  const first = chars[0]
  if (!first) return '?'
  if (/[\u3040-\u30ff\u3400-\u9fff\uac00-\ud7af]/.test(first)) return first
  const words = title.split(/[\s\-_.·/|]+/).filter((word) => /^[A-Za-z0-9]/.test(word))
  if (words.length >= 2 && /^[A-Za-z]/.test(words[0]) && /^[A-Za-z0-9]/.test(words[1])) {
    return (words[0][0] + words[1][0]).toUpperCase()
  }
  const capitals = title.match(/[A-Z]/g)
  if (/^[A-Z]/.test(title) && capitals && capitals.length >= 2 && capitals.length <= 4 && /[a-z]/.test(title)) {
    return capitals[0] + capitals[1]
  }
  return first.toLocaleUpperCase()
})

const isDouble = computed(() => Array.from(letter.value).length > 1)

const monoBg = computed(() => {
  let seed = `${props.title}:${props.url}`
  try {
    const host = new URL(props.url).hostname.replace(/^www\./i, '').toLowerCase()
    if (host) seed = host
  } catch {
    // keep fallback seed
  }
  let hash = 0
  for (let i = 0; i < seed.length; i++) {
    hash = ((hash << 5) - hash + seed.charCodeAt(i)) | 0
  }
  return MONO_PALETTES[Math.abs(hash) % MONO_PALETTES.length]
})

function canDiscover(url: string): boolean {
  try {
    const site = new URL(url)
    return ['http:', 'https:'].includes(site.protocol) && !site.username && !site.password && !isPrivateHost(site.hostname)
  } catch {
    return false
  }
}

function maybeDiscoverFallback() {
  if (disposed || discoveryAttempted.value || props.iconUrl || !canDiscover(props.url)) return
  discoveryAttempted.value = true
  const targetUrl = props.url
  const run = () => {
    if (disposed || props.url !== targetUrl) return
    void discoverSiteIcons(targetUrl).then((icons) => {
      if (disposed || props.url !== targetUrl || !icons.length) return
      discovered.value = icons
    })
  }
  if (typeof window !== 'undefined' && 'requestIdleCallback' in window) {
    ;(window as Window & { requestIdleCallback: (cb: () => void, opts?: { timeout: number }) => number }).requestIdleCallback(
      run,
      { timeout: 2200 },
    )
  } else {
    setTimeout(run, 180)
  }
}

watch(
  () => [props.url, props.iconUrl],
  () => {
    failed.value = new Set()
    discovered.value = []
    discoveryAttempted.value = false
    remembered.value = rememberedIcon(cacheKey.value)
  },
  { immediate: true },
)

watch(source, (next, prev) => {
  if (next !== prev) loaded.value = false
  if (!next) maybeDiscoverFallback()
})

onBeforeUnmount(() => {
  disposed = true
})

function rejectSource(attempted: string) {
  rememberIconFailure(cacheKey.value, attempted)
  failed.value = new Set([...failed.value, attempted])
  if (!source.value) maybeDiscoverFallback()
}

function onError(event: Event) {
  const attempted = (event.target as HTMLImageElement).getAttribute('src')
  if (!attempted || attempted !== source.value) return
  rejectSource(attempted)
}

function onLoad(event: Event) {
  const img = event.target as HTMLImageElement
  const loadedSrc = img.getAttribute('src')
  if (!loadedSrc || loadedSrc !== source.value) return
  // Google faviconV2 returns a 16x16 generic globe when requesting size=64 for unknown/intranet domains.
  if (loadedSrc.includes('t0.gstatic.cn/faviconV2') && img.naturalWidth <= 16 && img.naturalHeight <= 16) {
    rejectSource(loadedSrc)
    return
  }
  if (img.naturalWidth <= 1 || img.naturalHeight <= 1) {
    rejectSource(loadedSrc)
    return
  }
  loaded.value = true
  rememberIcon(cacheKey.value, loadedSrc)
}
</script>

<template>
  <span class="portal-card__fallback" :style="{ '--mono-bg': monoBg }" aria-hidden="true">
    <span v-if="isDouble" style="font-size: 0.78em; letter-spacing: -0.02em">{{ letter }}</span>
    <template v-else>{{ letter }}</template>
  </span>
  <img
    v-if="source"
    :key="source"
    :src="source"
    alt=""
    class="portal-card__img"
    :class="{ 'is-loaded': loaded }"
    width="24"
    height="24"
    loading="lazy"
    decoding="async"
    referrerpolicy="no-referrer"
    @error="onError"
    @load="onLoad"
  />
</template>
