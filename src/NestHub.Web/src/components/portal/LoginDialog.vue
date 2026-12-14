<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, Fingerprint, KeyRound, Lock, Mail } from 'lucide-vue-next'
import { UiButton, UiDialog, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { formatPasskeyError, isPasskeySupported } from '@/lib/webauthn'
import { useAuthStore } from '@/stores/auth'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  success: []
}>()

const router = useRouter()
const authStore = useAuthStore()
const loading = ref(false)
const passkeyLoading = ref(false)
const passkeySupported = isPasskeySupported()

const loginForm = ref({
  email: '',
  password: '',
})
/** 账号开启两步验证后进入验证码步骤。 */
const totpStep = ref(false)
const totpCode = ref('')

function backToCredentials() {
  totpStep.value = false
  totpCode.value = ''
}

// 每次重新打开弹窗都从账号密码步骤开始。
watch(() => props.modelValue, open => { if (open) backToCredentials() })

async function submit() {
  if (loading.value) return
  if (!loginForm.value.email.trim() || !loginForm.value.password) {
    toast.warning('请填写邮箱和密码。')
    totpStep.value = false
    return
  }
  const code = totpCode.value.replace(/[\s-]/g, '')
  if (totpStep.value && !/^(\d{6}|[A-Za-z0-9]{8})$/.test(code)) {
    toast.warning('请输入 6 位动态验证码或 8 位恢复码。')
    return
  }
  loading.value = true
  try {
    const result = await authStore.login({ ...loginForm.value, totpCode: totpStep.value ? code : undefined })
    if ('requiresTotp' in result) {
      if (totpStep.value) toast.error('验证码无效，请重试。')
      totpStep.value = true
      totpCode.value = ''
      await nextTick()
      document.getElementById('portal-login-totp')?.focus()
      return
    }
    toast.success('登录成功。')
    emit('update:modelValue', false)
    emit('success')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '登录失败，请检查账号密码。')
  } finally {
    loading.value = false
  }
}

async function submitPasskey() {
  if (loading.value || passkeyLoading.value) return
  passkeyLoading.value = true
  try {
    await authStore.loginWithPasskey(loginForm.value.email.trim() || undefined)
    toast.success('通行密钥登录成功。')
    emit('update:modelValue', false)
    emit('success')
  } catch (error) {
    toast.error(formatPasskeyError(error, '通行密钥登录失败，请重试。'))
  } finally {
    passkeyLoading.value = false
  }
}

function goResetPassword() {
  emit('update:modelValue', false)
  router.push('/reset-password')
}
</script>

<template>
  <UiDialog
    :open="modelValue"
    :title="totpStep ? '两步验证' : '登录'"
    :description="totpStep ? '请输入身份验证器中的 6 位动态验证码，或 8 位恢复码。' : '登录后可管理您的导航分类和链接。'"
    max-width="420px"
    :prevent-close="loading || passkeyLoading"
    @update:open="emit('update:modelValue', $event)"
  >
    <form id="portal-login-form" class="space-y-4" @submit.prevent="submit">
      <template v-if="totpStep">
        <p class="min-w-0 truncate rounded-lg bg-[var(--ui-subtle)] px-3 py-2 text-[13px] text-[var(--ui-text-muted)]" :title="loginForm.email">
          {{ loginForm.email }}
        </p>
        <div class="space-y-1.5">
          <label for="portal-login-totp" class="block text-[13px] font-medium text-[var(--ui-text)]">验证码</label>
          <UiInput
            id="portal-login-totp"
            class="[&_input]:font-mono [&_input]:tracking-[0.2em]"
            v-model="totpCode"
            autocomplete="one-time-code"
            :maxlength="12"
            placeholder="123456"
          >
            <template #prefix><KeyRound class="size-4" /></template>
          </UiInput>
        </div>
        <button
          type="button"
          :disabled="loading"
          class="inline-flex min-h-9 items-center gap-1.5 text-xs font-medium text-[var(--ui-accent-ink)] hover:underline cursor-pointer"
          @click="backToCredentials"
        >
          <ArrowLeft class="size-3.5" />返回修改邮箱或密码
        </button>
      </template>
      <template v-else>
      <div class="space-y-1.5">
        <label for="portal-login-email" class="block text-[13px] font-medium text-[var(--ui-text)]">邮箱</label>
        <UiInput
          id="portal-login-email"
          v-model="loginForm.email"
          type="email"
          autocomplete="email"
          placeholder="请输入邮箱"
        >
          <template #prefix><Mail class="size-4" /></template>
        </UiInput>
      </div>

      <div class="space-y-1.5">
        <div class="flex items-center justify-between">
          <label for="portal-login-password" class="block text-[13px] font-medium text-[var(--ui-text)]">密码</label>
          <button
            type="button"
            :disabled="loading"
            class="text-xs font-medium text-[var(--ui-accent-ink)] hover:underline cursor-pointer"
            @click="goResetPassword"
          >
            忘记密码？
          </button>
        </div>
        <UiInput
          id="portal-login-password"
          v-model="loginForm.password"
          type="password"
          show-password
          autocomplete="current-password"
          placeholder="请输入密码"
        >
          <template #prefix><Lock class="size-4" /></template>
        </UiInput>
      </div>

      <UiButton
        v-if="passkeySupported"
        type="button"
        variant="outline"
        class="w-full"
        :loading="passkeyLoading"
        :disabled="loading"
        @click="submitPasskey"
      >
        <Fingerprint v-if="!passkeyLoading" class="size-4" aria-hidden="true" />
        使用通行密钥（指纹 / 面容）免密登录
      </UiButton>
      </template>
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="loading || passkeyLoading" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton type="submit" form="portal-login-form" variant="primary" :loading="loading" :disabled="passkeyLoading">
        {{ totpStep ? '验证并登录' : '登录' }}
      </UiButton>
    </template>
  </UiDialog>
</template>
