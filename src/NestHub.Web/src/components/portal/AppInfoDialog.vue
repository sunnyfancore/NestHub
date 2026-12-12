<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { getAppInfo, type AppInfo } from '@/api/app'
import { UiButton, UiDialog, UiSpinner } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()

const loading = ref(false)
const appInfo = ref<AppInfo | null>(null)

async function loadInfo() {
  loading.value = true
  try {
    appInfo.value = await getAppInfo()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取系统信息失败。')
  } finally {
    loading.value = false
  }
}

watch(
  () => props.modelValue,
  (value) => {
    if (value) void loadInfo()
  },
)

onMounted(() => {
  if (props.modelValue) void loadInfo()
})
</script>

<template>
  <UiDialog
    :open="modelValue"
    title="系统信息"
    max-width="480px"
    @update:open="emit('update:modelValue', $event)"
  >
    <div class="relative grid gap-2.5 min-h-40">
      <UiSpinner v-if="loading" overlay />
      <div
        v-for="row in [
          { label: '当前租户', value: appInfo?.tenantName || '--' },
          { label: '运行时版本', value: appInfo?.runtimeVersion || '--' },
          { label: '应用版本', value: appInfo?.appVersion || '--' },
          { label: '分类数量', value: String(appInfo?.categoryCount ?? 0) },
          { label: '链接数量', value: String(appInfo?.linkCount ?? 0) },
        ]"
        :key="row.label"
        class="flex items-center justify-between gap-4 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)]/60 px-4 py-3 text-sm"
      >
        <span class="text-[var(--ui-text-muted)]">{{ row.label }}</span>
        <strong class="font-semibold tabular-nums text-[var(--ui-text)]">{{ row.value }}</strong>
      </div>
    </div>

    <template #footer>
      <UiButton variant="outline" @click="emit('update:modelValue', false)">关闭</UiButton>
    </template>
  </UiDialog>
</template>
