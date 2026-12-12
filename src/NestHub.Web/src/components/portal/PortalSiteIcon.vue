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

const MONO_PALETTES = [
  'linear-gradient(135deg, #4f46e5, #6366f1)',
  'linear-gradient(135deg, #0d9488, #14b8a6)',
  'linear-gradient(135deg, #2563eb, #3b82f6)',
  'linear-gradient(135deg, #7c3aed, #8b5cf6)',
  'linear-gradient(135deg, #d97706, #f59e0b)',
  'linear-gradient(135deg, #db2777, #ec4899)',
  'linear-gradient(135deg, #059669, #10b981)',
  'linear-gradient(135deg, #e11d48, #f43f5e)',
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

const letter = computed(() => Array.from(props.title.trim())[0]?.toLocaleUpperCase() || '?')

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
    loaded.value = false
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
  loaded.value = false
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
  <span class="portal-card__fallback" :style="{ '--mono-bg': monoBg }" :aria-hidden="loaded ? 'true' : undefined">
    {{ letter }}
  </span>
  <img
    v-if="source"
    :key="source"
    :src="source"
    :alt="title"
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
