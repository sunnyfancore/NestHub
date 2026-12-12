<script setup lang="ts">
import { RotateCw } from 'lucide-vue-next'
import { UiAlert, UiButton } from '@/components/ui'

defineProps<{ message: string; loading?: boolean }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <UiAlert v-if="message" variant="warning" title="读取未完成" :description="message" class="shrink-0">
    <template #action>
      <UiButton size="sm" variant="outline" :loading="loading" @click="$emit('retry')">
        <RotateCw v-if="!loading" class="size-3.5" aria-hidden="true" />
        重新加载
      </UiButton>
    </template>
  </UiAlert>
</template>
