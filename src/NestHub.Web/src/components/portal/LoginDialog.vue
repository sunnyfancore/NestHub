<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Lock, Mail } from 'lucide-vue-next'
import { UiButton, UiDialog, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { useAuthStore } from '@/stores/auth'

defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  success: []
}>()

const router = useRouter()
const authStore = useAuthStore()
const loading = ref(false)

const loginForm = ref({
  email: '',
  password: '',
})

async function submit() {
  if (loading.value) return
  if (!loginForm.value.email.trim() || !loginForm.value.password) {
    toast.warning('请填写邮箱和密码。')
    return
  }
  loading.value = true
  try {
    await authStore.login(loginForm.value)
    toast.success('登录成功。')
    emit('update:modelValue', false)
    emit('success')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '登录失败，请检查账号密码。')
  } finally {
    loading.value = false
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
    title="登录"
    description="登录后可管理您的导航分类和链接。"
    max-width="420px"
    :prevent-close="loading"
    @update:open="emit('update:modelValue', $event)"
  >
    <form id="portal-login-form" class="space-y-4" @submit.prevent="submit">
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
    </form>

    <template #footer>
      <UiButton variant="outline" :disabled="loading" @click="emit('update:modelValue', false)">取消</UiButton>
      <UiButton type="submit" form="portal-login-form" variant="primary" :loading="loading">
        登录
      </UiButton>
    </template>
  </UiDialog>
</template>
