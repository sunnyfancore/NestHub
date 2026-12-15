<script setup lang="ts">
import { ref, watch } from 'vue'
import { Send } from 'lucide-vue-next'
import { UiButton, UiDialog, UiInput, UiTextarea } from '@/components/ui'
import { submitPublicLink } from '@/api/portal'
import { toast } from '@/composables/useFeedback'

const props = defineProps<{
  modelValue: boolean
  publicView?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()

const title = ref('')
const url = ref('')
const description = ref('')
const suggestedCategory = ref('')
const submitterName = ref('')
const submitting = ref(false)
const error = ref('')

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      title.value = ''
      url.value = ''
      description.value = ''
      suggestedCategory.value = ''
      submitterName.value = ''
      error.value = ''
    }
  },
)

async function handleSubmit() {
  const cleanTitle = title.value.trim()
  const cleanUrl = url.value.trim()
  if (!cleanTitle || !cleanUrl) {
    error.value = '请填写网站标题和完整网址。'
    return
  }
  try {
    const parsed = new URL(cleanUrl)
    if (!['http:', 'https:'].includes(parsed.protocol)) {
      error.value = '网址必须以 http:// 或 https:// 开头。'
      return
    }
  } catch {
    error.value = '请输入合法的网址，例如 https://example.com。'
    return
  }

  submitting.value = true
  error.value = ''
  try {
    const res = await submitPublicLink({
      title: cleanTitle,
      url: cleanUrl,
      description: description.value.trim() || undefined,
      suggestedCategory: suggestedCategory.value.trim() || undefined,
      submitterName: submitterName.value.trim() || undefined,
      publicView: props.publicView,
    })
    toast.success(res.message || '投稿已提交，等待站长审核。')
    emit('update:modelValue', false)
  } catch (err: any) {
    error.value = err?.response?.data?.message || err?.message || '提交失败，请稍后再试。'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    title="推荐好站"
    max-width="480px"
    :prevent-close="submitting"
    @update:open="emit('update:modelValue', $event)"
  >
    <form class="space-y-3.5" @submit.prevent="handleSubmit">
      <p class="m-0 text-xs leading-relaxed text-[var(--ui-text-muted)]">
        欢迎推荐优质工具或资源网站，站长审核通过后将收录到导航中。
      </p>

      <div class="space-y-1.5">
        <label for="sub-title" class="block text-[13px] font-medium text-[var(--ui-text)]">
          网站名称 <span class="text-[var(--ui-danger)]">*</span>
        </label>
        <UiInput id="sub-title" v-model="title" :maxlength="120" :disabled="submitting" placeholder="例如：Excalidraw" />
      </div>

      <div class="space-y-1.5">
        <label for="sub-url" class="block text-[13px] font-medium text-[var(--ui-text)]">
          网站地址 <span class="text-[var(--ui-danger)]">*</span>
        </label>
        <UiInput id="sub-url" v-model="url" type="url" :maxlength="1024" :disabled="submitting" placeholder="https://example.com" />
      </div>

      <div class="grid gap-3 sm:grid-cols-2">
        <div class="space-y-1.5">
          <label for="sub-cat" class="block text-[13px] font-medium text-[var(--ui-text)]">建议分类</label>
          <UiInput id="sub-cat" v-model="suggestedCategory" :maxlength="80" :disabled="submitting" placeholder="可选，如：设计工具" />
        </div>
        <div class="space-y-1.5">
          <label for="sub-name" class="block text-[13px] font-medium text-[var(--ui-text)]">你的昵称</label>
          <UiInput id="sub-name" v-model="submitterName" :maxlength="80" :disabled="submitting" placeholder="可选，匿名留空" />
        </div>
      </div>

      <div class="space-y-1.5">
        <label for="sub-desc" class="block text-[13px] font-medium text-[var(--ui-text)]">推荐理由 / 简介</label>
        <UiTextarea id="sub-desc" v-model="description" :rows="2" :maxlength="500" :disabled="submitting" placeholder="简短介绍这个网站的亮点" />
      </div>

      <p v-if="error" role="alert" class="m-0 text-xs text-[var(--ui-danger)]">{{ error }}</p>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="handleSubmit">
        <Send class="size-3.5" aria-hidden="true" />
        提交推荐
      </UiButton>
    </template>
  </UiDialog>
</template>
