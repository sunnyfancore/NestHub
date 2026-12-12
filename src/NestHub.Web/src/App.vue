<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import { useFeedbackState } from '@/composables/useFeedback'

const UiToaster = defineAsyncComponent(() => import('@/components/ui/UiToaster.vue'))
const { toasts, confirmState } = useFeedbackState()
</script>

<template>
  <RouterView />
  <UiToaster v-if="toasts.length > 0 || confirmState.open" />
</template>
