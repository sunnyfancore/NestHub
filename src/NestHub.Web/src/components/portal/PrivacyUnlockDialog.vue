<script setup lang="ts">
import { ref, watch } from 'vue'
import { Lock } from 'lucide-vue-next'
import { UiButton, UiDialog, UiInput } from '@/components/ui'
import { unlockPrivacy } from '@/api/portal'

const props = defineProps<{
  modelValue: boolean
  hasPrivacyPin?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  unlocked: [payload: { token: string; expiresAtUtc: string }]
}>()

const secret = ref('')
const submitting = ref(false)
const error = ref('')

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      secret.value = ''
      error.value = ''
    }
  },
)

async function handleUnlock() {
  const value = secret.value.trim()
  if (!value) {
    error.value = props.hasPrivacyPin ? '请输入隐私解锁密码。' : '请输入登录密码。'
    return
  }
  submitting.value = true
  error.value = ''
  try {
    const res = await unlockPrivacy(props.hasPrivacyPin ? { pin: value } : { password: value })
    secret.value = ''
    emit('unlocked', { token: res.unlockToken, expiresAtUtc: res.expiresAtUtc })
    emit('update:modelValue', false)
  } catch (err: any) {
    error.value = err?.response?.data?.message || err?.message || '解锁失败，请检查密码后重试。'
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    title="解锁私密分类"
    max-width="420px"
    :prevent-close="submitting"
    @update:open="emit('update:modelValue', $event)"
  >
    <form class="space-y-4" @submit.prevent="handleUnlock">
      <div class="flex items-start gap-2.5 rounded-lg bg-[var(--ui-surface-2)] p-3 text-xs leading-relaxed text-[var(--ui-text-muted)]">
        <Lock class="mt-0.5 size-4 shrink-0 text-[var(--ui-accent-ink)]" aria-hidden="true" />
        <p class="m-0">
          {{
            hasPrivacyPin
              ? '输入你在安全设置中配置的隐私解锁密码，即可在当前页面临时展开隐藏分类（刷新或点击上锁后自动隐藏）。'
              : '你尚未配置独立隐私密码，可直接使用账号登录密码临时解锁私密分类（可在后台「安全设置」配置独立隐私 PIN）。'
          }}
        </p>
      </div>

      <div class="space-y-1.5">
        <label for="privacy-unlock-input" class="block text-[13px] font-medium text-[var(--ui-text)]">
          {{ hasPrivacyPin ? '隐私解锁密码' : '账号登录密码' }}
        </label>
        <UiInput
          id="privacy-unlock-input"
          v-model="secret"
          type="password"
          autocomplete="off"
          :disabled="submitting"
          :placeholder="hasPrivacyPin ? '输入隐私 PIN' : '输入当前登录密码'"
          @update:model-value="error = ''"
        />
        <p v-if="error" role="alert" class="m-0 text-xs text-[var(--ui-danger)]">{{ error }}</p>
      </div>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="submitting" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton variant="primary" :loading="submitting" @click="handleUnlock">解锁展开</UiButton>
    </template>
  </UiDialog>
</template>
