<script setup lang="ts">
import { computed, ref } from 'vue'
import { CheckCircle2 } from 'lucide-vue-next'
import { changePassword, requestPasswordReset } from '@/api/auth'
import { UiButton, UiDialog, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { useAuthStore } from '@/stores/auth'

defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const authStore = useAuthStore()
const mode = ref<'password' | 'email'>('password')
const userEmail = computed(() => authStore.user?.email || '')

const pwLoading = ref(false)
const pwForm = ref({ currentPassword: '', newPassword: '', confirmPassword: '' })

async function submitByPassword() {
  if (pwLoading.value) return
  if (!pwForm.value.currentPassword) {
    toast.warning('请输入当前密码。')
    return
  }
  if (pwForm.value.newPassword.length < 6) {
    toast.warning('新密码至少 6 位。')
    return
  }
  if (pwForm.value.newPassword !== pwForm.value.confirmPassword) {
    toast.warning('两次输入的新密码不一致。')
    return
  }
  pwLoading.value = true
  try {
    await changePassword(pwForm.value.currentPassword, pwForm.value.newPassword)
    toast.success('密码已修改。')
    handleClose()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '密码修改失败。')
  } finally {
    pwLoading.value = false
  }
}

const emailSending = ref(false)
const emailSent = ref(false)

async function submitByEmail() {
  if (!userEmail.value) {
    toast.error('无法获取当前用户邮箱。')
    return
  }
  emailSending.value = true
  try {
    await requestPasswordReset(userEmail.value)
    emailSent.value = true
    toast.success('验证邮件已发送。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '发送验证邮件失败。')
  } finally {
    emailSending.value = false
  }
}

function handleClose() {
  mode.value = 'password'
  pwForm.value = { currentPassword: '', newPassword: '', confirmPassword: '' }
  emailSent.value = false
  emit('update:modelValue', false)
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    title="修改密码"
    max-width="440px"
    :prevent-close="pwLoading || emailSending"
    @update:open="(v) => { if (!v) handleClose() }"
  >
    <div class="mb-5 grid grid-cols-2 rounded-lg bg-[var(--ui-subtle)] p-1 text-[13px] font-medium">
      <button
        type="button"
        class="rounded-md py-1.5 transition-colors cursor-pointer"
        :class="
          mode === 'password'
            ? 'bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-2xs'
            : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]'
        "
        @click="mode = 'password'"
      >
        当前密码验证
      </button>
      <button
        type="button"
        class="rounded-md py-1.5 transition-colors cursor-pointer"
        :class="
          mode === 'email'
            ? 'bg-[var(--ui-bg)] text-[var(--ui-text)] shadow-2xs'
            : 'text-[var(--ui-text-muted)] hover:text-[var(--ui-text)]'
        "
        @click="mode = 'email'"
      >
        邮箱验证
      </button>
    </div>

    <form v-if="mode === 'password'" class="space-y-4" @submit.prevent="submitByPassword">
      <div class="space-y-1.5">
        <label for="cp-current-pw" class="block text-[13px] font-medium text-[var(--ui-text)]">当前密码</label>
        <UiInput
          id="cp-current-pw"
          v-model="pwForm.currentPassword"
          type="password"
          show-password
          autocomplete="current-password"
          placeholder="请输入当前密码"
        />
      </div>
      <div class="space-y-1.5">
        <label for="cp-new-pw" class="block text-[13px] font-medium text-[var(--ui-text)]">新密码</label>
        <UiInput
          id="cp-new-pw"
          v-model="pwForm.newPassword"
          type="password"
          show-password
          autocomplete="new-password"
          placeholder="至少 6 位"
        />
      </div>
      <div class="space-y-1.5">
        <label for="cp-confirm-pw" class="block text-[13px] font-medium text-[var(--ui-text)]">确认新密码</label>
        <UiInput
          id="cp-confirm-pw"
          v-model="pwForm.confirmPassword"
          type="password"
          show-password
          autocomplete="new-password"
          placeholder="再次输入新密码"
        />
      </div>
      <UiButton type="submit" variant="primary" class="w-full" :loading="pwLoading">确认修改</UiButton>
    </form>

    <div v-else>
      <template v-if="!emailSent">
        <p class="m-0 mb-4 text-sm leading-relaxed text-[var(--ui-text-muted)]">
          点击下方按钮，系统将向您的邮箱 <strong class="text-[var(--ui-text)]">{{ userEmail }}</strong> 发送一封验证邮件，请通过邮件中的链接设置新密码。
        </p>
        <UiButton variant="primary" class="w-full" :loading="emailSending" @click="submitByEmail">
          发送验证邮件
        </UiButton>
      </template>
      <div v-else class="flex flex-col items-center text-center py-4 gap-3">
        <div class="flex size-11 items-center justify-center rounded-full bg-[var(--ui-success-soft)] text-[var(--ui-success)]">
          <CheckCircle2 class="size-6" />
        </div>
        <p class="m-0 text-sm leading-relaxed text-[var(--ui-text)]">
          验证邮件已发送到 <strong>{{ userEmail }}</strong>，请在 30 分钟内点击邮件中的链接重置密码。
        </p>
        <p class="m-0 text-xs text-[var(--ui-text-subtle)]">如果没有收到，请检查垃圾邮件文件夹。</p>
      </div>
    </div>

    <template #footer>
      <UiButton variant="outline" :disabled="pwLoading || emailSending" @click="handleClose">
        {{ emailSent ? '关闭' : '取消' }}
      </UiButton>
    </template>
  </UiDialog>
</template>
