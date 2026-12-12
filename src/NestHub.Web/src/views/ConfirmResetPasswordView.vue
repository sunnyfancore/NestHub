<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { AlertCircle, ArrowLeft, CheckCircle2, Compass, Lock } from 'lucide-vue-next'
import { confirmPasswordReset } from '@/api/auth'
import { UiButton, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const route = useRoute()
const router = useRouter()
const loading = ref(false)
const done = ref(false)
const error = ref('')
const token = ref('')

const form = ref({
  password: '',
  confirmPassword: '',
})

onMounted(() => {
  token.value = typeof route.query.token === 'string' ? route.query.token.trim() : ''
  if (!token.value) {
    error.value = '无效的重置链接，请重新申请密码重置。'
  }
})

async function submit() {
  if (loading.value || !token.value || error.value) return
  if (!form.value.password.trim() || form.value.password.length < 6 || form.value.password.length > 100) {
    toast.warning('密码需为 6 到 100 个字符，不能全为空格。')
    return
  }
  if (form.value.password !== form.value.confirmPassword) {
    toast.warning('两次输入的密码不一致。')
    return
  }
  loading.value = true
  try {
    await confirmPasswordReset(token.value, form.value.password)
    done.value = true
    toast.success('密码已重置。')
  } catch (err: any) {
    const message = err?.response?.data?.message
    if (err?.response?.status === 400 && message?.includes('重置链接')) {
      error.value = message
    } else {
      toast.error(message || '密码重置失败。')
    }
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main class="min-h-dvh bg-[var(--ui-canvas)] text-[var(--ui-text)] grid lg:grid-cols-[1.1fr_0.9fr]">
    <section class="flex flex-col justify-center px-6 py-10 sm:px-12 lg:px-16">
      <div class="max-w-xl">
        <div
          class="inline-flex items-center gap-2 rounded-full border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3.5 py-1.5 text-xs font-semibold text-[var(--ui-accent)] shadow-2xs"
        >
          <Compass class="size-3.5" />
          <span>NestHub 导航门户</span>
        </div>
        <h1 class="mt-6 text-3xl font-bold tracking-tight sm:text-5xl leading-[1.12]">重置密码</h1>
        <p class="mt-5 text-base leading-relaxed text-[var(--ui-text-muted)]">设置您的新密码以恢复账号访问。</p>
      </div>
    </section>

    <section class="flex items-center justify-center p-6 sm:p-10">
      <div class="w-full max-w-md rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-7 sm:p-8 shadow-sm">
        <div class="mb-6">
          <h2 class="m-0 text-2xl font-bold tracking-tight">设置新密码</h2>
          <p class="m-0 mt-1.5 text-sm text-[var(--ui-text-muted)]">请输入新密码完成重置。</p>
        </div>

        <div v-if="error" class="flex flex-col items-center text-center py-4 gap-3">
          <div class="flex size-12 items-center justify-center rounded-full bg-[var(--ui-danger-soft)] text-[var(--ui-danger)]">
            <AlertCircle class="size-6" />
          </div>
          <p role="alert" class="m-0 text-sm text-[var(--ui-text-muted)]">{{ error }}</p>
          <RouterLink to="/reset-password" class="text-sm font-medium text-[var(--ui-accent)] hover:underline">重新申请重置链接</RouterLink>
        </div>

        <form v-else-if="!done" class="space-y-4" @submit.prevent="submit">
          <div class="space-y-1.5">
            <label for="new-password" class="block text-[13px] font-medium text-[var(--ui-text)]">新密码</label>
            <UiInput
              id="new-password"
              v-model="form.password"
              type="password"
              show-password
              autocomplete="new-password"
              :maxlength="100"
              placeholder="6 到 100 个字符"
            >
              <template #prefix><Lock class="size-4" /></template>
            </UiInput>
          </div>

          <div class="space-y-1.5">
            <label for="confirm-password" class="block text-[13px] font-medium text-[var(--ui-text)]">确认新密码</label>
            <UiInput
              id="confirm-password"
              v-model="form.confirmPassword"
              type="password"
              show-password
              autocomplete="new-password"
              :maxlength="100"
              placeholder="再次输入新密码"
            >
              <template #prefix><Lock class="size-4" /></template>
            </UiInput>
          </div>

          <UiButton type="submit" variant="primary" size="lg" class="w-full" :loading="loading">
            重置密码
          </UiButton>
        </form>

        <div v-else class="flex flex-col items-center text-center py-4 gap-3">
          <div class="flex size-12 items-center justify-center rounded-full bg-[var(--ui-success-soft)] text-[var(--ui-success)]">
            <CheckCircle2 class="size-6" />
          </div>
          <p class="m-0 text-sm text-[var(--ui-text)]">密码重置成功！请使用新密码登录。</p>
        </div>

        <div class="mt-6 border-t border-[var(--ui-border)] pt-4 flex items-center justify-between text-[13px]">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] cursor-pointer"
            @click="router.push('/login')"
          >
            <ArrowLeft class="size-3.5" />
            <span>返回登录</span>
          </button>
          <button
            type="button"
            class="text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] cursor-pointer"
            @click="router.push('/')"
          >
            返回门户首页
          </button>
        </div>
      </div>
    </section>
  </main>
</template>
