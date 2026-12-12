<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { UiButton, UiDialog, UiInput, UiSelect, UiSwitch, UiTextarea } from '@/components/ui'
import { resolveTheme, themeOptions } from '@/themes/registry'
import type { PortalSite, SaveSiteSettingsRequest } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  site: PortalSite
  submitting?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  submit: [payload: SaveSiteSettingsRequest]
}>()

const form = ref<SaveSiteSettingsRequest>({
  title: '',
  subtitle: '',
  description: '',
  logoText: '',
  logoUrl: '',
  searchPlaceholder: '',
  footerText: '',
  themeName: '',
  mobileThemeName: '',
  logoMode: 'compact',
  showBottomDock: true,
})

const titleError = ref('')

const themeSelectOptions = computed(() =>
  themeOptions.map((theme) => ({ label: theme.title, value: theme.name })),
)

watch(
  () => [props.modelValue, props.site],
  () => {
    if (!props.modelValue) return
    titleError.value = ''
    form.value = {
      title: props.site.title,
      subtitle: props.site.subtitle,
      description: props.site.description,
      logoText: props.site.logoText,
      logoUrl: props.site.logoUrl ?? '',
      searchPlaceholder: props.site.searchPlaceholder,
      footerText: props.site.footerText,
      themeName: resolveTheme(props.site.themeName),
      mobileThemeName: resolveTheme(props.site.mobileThemeName),
      logoMode: props.site.logoMode ?? 'compact',
      showBottomDock: props.site.showBottomDock ?? true,
    }
  },
  { immediate: true },
)

function handleSubmit() {
  if (props.submitting) return
  if (!form.value.title.trim()) {
    titleError.value = '请输入站点标题。'
    return
  }
  titleError.value = ''
  emit('submit', {
    ...form.value,
    title: form.value.title.trim(),
    subtitle: form.value.subtitle?.trim() || '',
    description: form.value.description?.trim() || '',
    logoText: form.value.logoText?.trim() || '',
    logoUrl: form.value.logoUrl?.trim() || '',
    searchPlaceholder: form.value.searchPlaceholder?.trim() || '',
    footerText: form.value.footerText?.trim() || '',
    themeName: form.value.themeName?.trim() || '',
    mobileThemeName: form.value.mobileThemeName?.trim() || '',
    logoMode: form.value.logoMode?.trim() || 'compact',
    showBottomDock: form.value.showBottomDock ?? true,
  })
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    title="站点设置"
    max-width="640px"
    :close-on-backdrop="false"
    :prevent-close="Boolean(submitting)"
    @update:open="emit('update:modelValue', $event)"
  >
    <form class="space-y-4" @submit.prevent="handleSubmit">
      <div class="grid gap-4 sm:grid-cols-3">
        <div class="space-y-1.5 sm:col-span-2">
          <label for="site-dlg-title" class="block text-[13px] font-medium text-[var(--ui-text)]">
            站点标题 <span class="text-[var(--ui-danger)]">*</span>
          </label>
          <UiInput
            id="site-dlg-title"
            v-model="form.title"
            :maxlength="120"
            :disabled="submitting"
            @update:model-value="titleError = ''"
          />
          <p v-if="titleError" class="m-0 text-xs text-[var(--ui-danger)]">{{ titleError }}</p>
        </div>

        <div class="space-y-1.5">
          <label for="site-dlg-logo-text" class="block text-[13px] font-medium text-[var(--ui-text)]">Logo 文字</label>
          <UiInput id="site-dlg-logo-text" v-model="form.logoText" :maxlength="32" :disabled="submitting" />
        </div>
      </div>

      <div class="space-y-1.5">
        <label for="site-dlg-subtitle" class="block text-[13px] font-medium text-[var(--ui-text)]">副标题</label>
        <UiInput id="site-dlg-subtitle" v-model="form.subtitle" :maxlength="255" :disabled="submitting" />
      </div>

      <div class="space-y-1.5">
        <label for="site-dlg-desc" class="block text-[13px] font-medium text-[var(--ui-text)]">站点描述</label>
        <UiTextarea id="site-dlg-desc" v-model="form.description" :rows="3" :maxlength="500" :disabled="submitting" />
      </div>

      <div class="grid gap-4 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">搜索框提示词</label>
          <UiInput v-model="form.searchPlaceholder" :maxlength="120" :disabled="submitting" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">桌面主题</label>
          <UiSelect v-model="form.themeName" :options="themeSelectOptions" :disabled="submitting" />
        </div>
      </div>

      <div class="grid gap-4 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">手机主题</label>
          <UiSelect v-model="form.mobileThemeName" :options="themeSelectOptions" :disabled="submitting" />
        </div>
        <div class="space-y-1.5">
          <label class="block text-[13px] font-medium text-[var(--ui-text)]">底部按钮区</label>
          <div class="flex h-9 items-center">
            <UiSwitch v-model="form.showBottomDock" :disabled="submitting" active-text="显示" inactive-text="隐藏" />
          </div>
        </div>
      </div>

      <div class="space-y-1.5">
        <label class="block text-[13px] font-medium text-[var(--ui-text)]">页脚文案</label>
        <UiInput v-model="form.footerText" :maxlength="255" :disabled="submitting" />
      </div>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="handleSubmit">保存</UiButton>
    </template>
  </UiDialog>
</template>
