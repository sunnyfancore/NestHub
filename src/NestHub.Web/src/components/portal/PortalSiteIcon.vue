<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { iconCacheKey, iconFailed, rememberIconFailure, serviceSiteIcons, safeIconSource, rememberedIcon, rememberIcon } from './siteIcons'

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
const cacheKey = computed(() => iconCacheKey(props.url, props.iconUrl))
const remembered = ref('')
const candidates = computed(() => [...new Set([
  remembered.value,
  ...(props.iconUrl ? [props.iconUrl] : []),
  ...serviceSiteIcons(props.url),
].map(safeIconSource).filter(Boolean))])
const source = computed(() => candidates.value.find(candidate => !failed.value.has(candidate) && !iconFailed(candidate)))
const letter = computed(() => Array.from(props.title.trim())[0]?.toLocaleUpperCase() || '?')
const monoBg = computed(() => {
  const seed = `${props.title}:${props.url}`
  let hash = 0
  for (let i = 0; i < seed.length; i++) {
    hash = ((hash << 5) - hash + seed.charCodeAt(i)) | 0
  }
  return MONO_PALETTES[Math.abs(hash) % MONO_PALETTES.length]
})

watch(() => [props.url, props.iconUrl], () => {
  failed.value = new Set()
  remembered.value = rememberedIcon(cacheKey.value)
}, { immediate: true })

function rejectSource(attempted: string) {
  rememberIconFailure(cacheKey.value, attempted)
  failed.value = new Set([...failed.value, attempted])
}

function onError(event: Event) {
  const attempted = (event.target as HTMLImageElement).getAttribute('src')
  if (!attempted || attempted !== source.value) return
  rejectSource(attempted)
}

function onLoad(event: Event) {
  const img = event.target as HTMLImageElement
  const loaded = img.getAttribute('src')
  if (!loaded || loaded !== source.value) return
  // Google faviconV2 returns a 16x16 generic globe when requesting size=64 for unknown/intranet domains.
  if (loaded.includes('t0.gstatic.cn/faviconV2') && img.naturalWidth <= 16 && img.naturalHeight <= 16) {
    rejectSource(loaded)
    return
  }
  if (img.naturalWidth <= 1 || img.naturalHeight <= 1) {
    rejectSource(loaded)
    return
  }
  rememberIcon(cacheKey.value, loaded)
}
</script>

<template>
  <img
    v-if="source"
    :key="source"
    :src="source"
    :alt="title"
    width="24"
    height="24"
    loading="lazy"
    decoding="async"
    referrerpolicy="no-referrer"
    @error="onError"
    @load="onLoad"
  />
  <span v-else class="portal-card__fallback" :style="{ '--mono-bg': monoBg }">{{ letter }}</span>
</template>
