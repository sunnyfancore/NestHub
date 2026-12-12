<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, Compass, Lock, Mail } from 'lucide-vue-next'
import { UiButton, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { useAuthStore } from '@/stores/auth'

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
    toast.success('欢迎回来。')
    await router.push('/')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '请求失败，请稍后重试。')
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
        <h1 class="mt-6 text-3xl font-bold tracking-tight sm:text-5xl leading-[1.12]">
          把导航站当成首页，<br class="hidden sm:inline" />而不是只做一个书签表。
        </h1>
        <p class="mt-5 text-base leading-relaxed text-[var(--ui-text-muted)]">
          登录后即可管理你的分类、链接、主题外观与同步书签，打造专属的高效起始页。
        </p>
      </div>
    </section>

    <section class="flex items-center justify-center p-6 sm:p-10">
      <div
        class="w-full max-w-md rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-7 sm:p-8 shadow-sm"
      >
        <div class="mb-6">
          <h2 class="m-0 text-2xl font-bold tracking-tight">登录账号</h2>
          <p class="m-0 mt-1.5 text-sm text-[var(--ui-text-muted)]">使用已有邮箱和密码进入导航站。</p>
        </div>

        <form class="space-y-4" @submit.prevent="submit">
          <div class="space-y-1.5">
            <label for="login-email" class="block text-[13px] font-medium text-[var(--ui-text)]">邮箱</label>
            <UiInput
              id="login-email"
              v-model="loginForm.email"
              type="email"
              autocomplete="email"
              placeholder="name@example.com"
            >
              <template #prefix><Mail class="size-4" /></template>
            </UiInput>
          </div>

          <div class="space-y-1.5">
            <div class="flex items-center justify-between">
              <label for="login-password" class="block text-[13px] font-medium text-[var(--ui-text)]">密码</label>
              <button
                type="button"
                class="text-xs font-medium text-[var(--ui-accent)] hover:underline cursor-pointer"
                @click="router.push('/reset-password')"
              >
                忘记密码？
              </button>
            </div>
            <UiInput
              id="login-password"
              v-model="loginForm.password"
              type="password"
              show-password
              autocomplete="current-password"
              placeholder="请输入密码"
            >
              <template #prefix><Lock class="size-4" /></template>
            </UiInput>
          </div>

          <UiButton type="submit" variant="primary" size="lg" class="w-full mt-2" :loading="loading">
            登录
          </UiButton>
        </form>

        <div class="mt-6 border-t border-[var(--ui-border)] pt-4 flex justify-center">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 text-[13px] text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] transition-colors cursor-pointer"
            @click="router.push('/')"
          >
            <ArrowLeft class="size-3.5" />
            <span>返回门户首页</span>
          </button>
        </div>
      </div>
    </section>
  </main>
</template>
