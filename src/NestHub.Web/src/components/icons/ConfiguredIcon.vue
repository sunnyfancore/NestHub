<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ensureFontAwesome, normalizeFaClass } from '@/composables/useFontAwesome'
import UiIcon, { type UiIconName } from './UiIcon.vue'

const props = defineProps<{ icon?: string | null; fallback: UiIconName; iconClass?: string }>()
const fa = computed(() => normalizeFaClass(props.icon))
const failed = ref(false)
watch(fa, name => {
  failed.value = false
  if (name) void ensureFontAwesome().catch(() => { failed.value = true })
}, { immediate: true })
</script>

<template>
  <i v-if="fa && !failed" :class="[fa, iconClass]" aria-hidden="true" />
  <UiIcon v-else :name="fallback" :class="iconClass" />
</template>
