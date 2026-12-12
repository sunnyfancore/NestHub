<script setup lang="ts">
import { ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Compass, Lock, Mail } from 'lucide-vue-next'
import { UiButton, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { useAuthStore } from '@/stores/auth'

const router = useRouter()
const route = useRoute()
const authStore = useAuthStore()
const loading = ref(false)

const loginForm = ref({
  email: '',
  password: '',
})

/** 保留站内目标的查询参数和锚点，拒绝外部地址和登录页回环。 */
function loginDestination() {
  const target = route.query.redirect
  if (typeof target !== 'string' || !/^\/(?!\/)/.test(target) || /[\\\x00-\x1f]/.test(target)) return '/'
  const path = new URL(target, window.location.origin).pathname
  if (path.startsWith('//') || router.resolve(path).name === 'login') return '/'
  return target
}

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
    await router.replace(loginDestination())
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '请求失败，请稍后重试。')
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main class="min-h-dvh bg-[var(--ui-canvas)] text-[var(--ui-text)] grid grid-cols-1 max-lg:content-center lg:grid-cols-[1.1fr_0.9fr]">
    <section class="flex min-w-0 flex-col justify-center px-5 pt-6 pb-4 sm:px-12 sm:py-10 max-lg:mx-auto max-lg:w-full max-lg:max-w-xl lg:px-16">
      <div class="max-w-xl">
        <div
          class="inline-flex items-center gap-2 rounded-full border border-[var(--ui-border)] bg-[var(--ui-bg)] px-3.5 py-1.5 text-xs font-semibold text-[var(--ui-accent)] shadow-2xs"
        >
          <Compass class="size-3.5" />
          <span>NestHub 导航门户</span>
        </div>
        <h1 class="mt-4 text-[clamp(1.25rem,6.5vw,1.75rem)] font-bold tracking-tight leading-tight sm:mt-6 sm:text-4xl lg:text-5xl lg:leading-[1.12]">
          把导航站当成首页，<br />而不是只做一个书签表。
        </h1>
        <p class="mt-3 text-sm leading-relaxed sm:mt-5 sm:text-base text-[var(--ui-text-muted)]">
          登录后即可管理你的分类、链接、主题外观与同步书签，打造专属的高效起始页。
        </p>
      </div>
    </section>

    <section class="flex min-w-0 items-center justify-center px-4 pb-6 sm:p-10">
      <div
        class="w-full min-w-0 max-w-md rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-5 sm:p-8 shadow-sm"
      >
        <div class="mb-4 sm:mb-6">
          <h2 class="m-0 text-2xl font-bold tracking-tight">登录账号</h2>
          <p class="m-0 mt-1.5 text-sm text-[var(--ui-text-muted)]">使用已有邮箱和密码进入导航站。</p>
        </div>

        <form class="space-y-4" @submit.prevent="submit">
          <div class="space-y-1.5">
            <label for="login-email" class="block text-[13px] font-medium text-[var(--ui-text)]">邮箱</label>
            <UiInput
              id="login-email"
              class="max-sm:h-11 max-sm:text-base"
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
                class="max-sm:min-h-10 text-xs font-medium text-[var(--ui-accent)] hover:underline cursor-pointer"
                @click="router.push('/reset-password')"
              >
                忘记密码？
              </button>
            </div>
            <UiInput
              id="login-password"
              class="max-sm:h-11 max-sm:text-base max-sm:[&_button]:size-10 max-sm:[&_button]:mr-0"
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

        <div class="mt-4 border-t border-[var(--ui-border)] pt-2 sm:mt-6 sm:pt-4 flex justify-center">
          <button
            type="button"
            class="inline-flex max-sm:min-h-10 items-center gap-1.5 text-[13px] text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] transition-colors cursor-pointer"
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
