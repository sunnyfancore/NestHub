<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Code, Save, Timer } from 'lucide-vue-next'
import { getTransitionSetting, updateTransitionSetting, type TransitionSetting } from '@/api/transition'
import { UiAlert, UiBadge, UiButton, UiInput, UiSpinner, UiSwitch, UiTextarea } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const route = useRoute()
const targetTenantId = computed(() => (route.meta?.targetTenantId as string) || undefined)
let loadSeq = 0

const loading = ref(true)
const ready = ref(false)
const saving = ref(false)
const form = ref<TransitionSetting>({
  isEnabled: false,
  visitorStaySeconds: 5,
  adminStaySeconds: 1,
  adScript1: '',
  adScript2: '',
})

/** 数字输入框返回字符串，这里转换回秒数。 */
function secondsModel(key: 'visitorStaySeconds' | 'adminStaySeconds') {
  return computed({
    get: () => String(form.value[key] ?? ''),
    set: (value: string) => { form.value[key] = value === '' ? NaN : Number(value) },
  })
}
const visitorSeconds = secondsModel('visitorStaySeconds')
const adminSeconds = secondsModel('adminStaySeconds')

function validSeconds(value: number) {
  return Number.isInteger(value) && value >= 0 && value <= 86400
}

async function load() {
  const seq = ++loadSeq
  const tenant = targetTenantId.value
  loading.value = true
  ready.value = false

  try {
    const res = await getTransitionSetting(tenant)
    if (seq !== loadSeq || tenant !== targetTenantId.value) return
    form.value = res
    ready.value = true
  } catch (error: any) {
    if (seq === loadSeq) toast.error(error?.response?.data?.message || '获取过滤页设置失败。')
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function submit() {
  if (!ready.value || saving.value) return
  if (!validSeconds(form.value.visitorStaySeconds) || !validSeconds(form.value.adminStaySeconds)) {
    toast.warning('停留时间需为 0 - 86400 之间的整数秒。')
    return
  }
  const tenant = targetTenantId.value
  saving.value = true

  try {
    const updated = await updateTransitionSetting(form.value, tenant)
    if (tenant !== targetTenantId.value) return
    form.value = updated
    toast.success(tenant ? '公共空间过滤页设置已保存。' : '过滤页设置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '过滤页设置保存失败。')
  } finally {
    saving.value = false
  }
}

watch(targetTenantId, () => {
  void load()
}, { immediate: true })

const cardClass = 'relative rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-4xl grid-cols-1 gap-4 sm:gap-5">
    <header>
      <div class="flex flex-wrap items-center gap-2">
        <h1 class="text-xl font-semibold tracking-tight text-[var(--ui-text)] sm:text-2xl">{{ targetTenantId ? '公共过滤页面' : '过滤页面' }}</h1>
        <UiBadge v-if="targetTenantId" variant="accent">公共空间</UiBadge>
      </div>
      <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">访客打开外部链接前的中转停留页。</p>
    </header>

    <UiAlert
      variant="info"
      description="过滤页用于在访客点击外部链接时先展示一个停留页，你可以控制访客与管理员的停留时间，并配置两段扩展广告脚本。"
    />

    <UiAlert v-if="!loading && !ready" variant="danger" title="过滤页设置读取失败，请重新加载后再保存。">
      <template #action><UiButton size="sm" @click="load">重试</UiButton></template>
    </UiAlert>

    <form :class="cardClass" :inert="!ready" @submit.prevent="submit">
      <UiSpinner v-if="loading" overlay label="正在读取设置…" />

      <!-- Toggle header -->
      <div class="flex items-center justify-between gap-4 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="min-w-0">
          <h2 class="text-[15px] font-semibold text-[var(--ui-text)]">启用过滤页</h2>
          <p :class="hintClass">关闭后点击链接将直接跳转到目标网站。</p>
        </div>
        <UiSwitch v-model="form.isEnabled" active-text="已开启" inactive-text="已关闭" class="shrink-0 max-sm:min-h-10" />
      </div>

      <!-- Stay seconds -->
      <div class="grid gap-5 border-b border-[var(--ui-border)] p-4 sm:p-6">
        <div class="flex items-center gap-2 text-[13px] font-semibold text-[var(--ui-text)]">
          <Timer class="size-4 text-[var(--ui-accent)]" aria-hidden="true" />停留时间
        </div>
        <div class="grid gap-5 sm:grid-cols-2">
          <div class="grid content-start gap-1.5">
            <label for="transition-visitor" :class="labelClass">访客停留时间</label>
            <UiInput class="max-sm:h-11 max-sm:text-base" id="transition-visitor" v-model="visitorSeconds" type="number" :min="0" :max="86400" :step="1">
              <template #suffix><span class="text-xs">秒</span></template>
            </UiInput>
            <p :class="hintClass">未登录访客在过滤页的倒计时。</p>
          </div>
          <div class="grid content-start gap-1.5">
            <label for="transition-admin" :class="labelClass">管理员停留时间</label>
            <UiInput class="max-sm:h-11 max-sm:text-base" id="transition-admin" v-model="adminSeconds" type="number" :min="0" :max="86400" :step="1">
              <template #suffix><span class="text-xs">秒</span></template>
            </UiInput>
            <p :class="hintClass">已登录管理员在过滤页的倒计时。</p>
          </div>
        </div>
      </div>

      <!-- Scripts -->
      <div class="grid gap-5 p-4 sm:p-6">
        <div class="flex items-center gap-2 text-[13px] font-semibold text-[var(--ui-text)]">
          <Code class="size-4 text-[var(--ui-accent)]" aria-hidden="true" />扩展广告脚本
        </div>
        <div class="grid gap-1.5">
          <label for="transition-script-1" :class="labelClass">广告脚本 1</label>
          <UiTextarea class="min-w-0 max-sm:text-base" id="transition-script-1" v-model="form.adScript1" :rows="5" mono placeholder="<script>…</script> 或 HTML 片段" />
        </div>
        <div class="grid gap-1.5">
          <label for="transition-script-2" :class="labelClass">广告脚本 2</label>
          <UiTextarea class="min-w-0 max-sm:text-base" id="transition-script-2" v-model="form.adScript2" :rows="5" mono placeholder="<script>…</script> 或 HTML 片段" />
        </div>
      </div>

      <div class="flex justify-end rounded-b-2xl border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6">
        <UiButton class="max-sm:min-h-10 max-sm:w-full" type="submit" variant="primary" :loading="saving" :disabled="!ready">
          <Save v-if="!saving" class="size-4" aria-hidden="true" />保存过滤页设置
        </UiButton>
      </div>
    </form>
  </div>
</template>
