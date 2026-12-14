<script setup lang="ts">
import { nextTick, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Compass, Fingerprint, KeyRound, Lock, Mail, ShieldCheck } from 'lucide-vue-next'
import { UiButton, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { formatPasskeyError, isPasskeySupported } from '@/lib/webauthn'
import { useAuthStore } from '@/stores/auth'

const router = useRouter()
const route = useRoute()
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

/** 去除空格与连字符，便于粘贴恢复码。 */
function normalizedTotp() {
  return totpCode.value.replace(/[\s-]/g, '')
}

function backToCredentials() {
  totpStep.value = false
  totpCode.value = ''
}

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
    totpStep.value = false
    return
  }
  const code = normalizedTotp()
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
      document.getElementById('login-totp')?.focus()
      return
    }
    toast.success('欢迎回来。')
    await router.replace(loginDestination())
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '请求失败，请稍后重试。')
  } finally {
    loading.value = false
  }
}

async function submitPasskey() {
  if (loading.value || passkeyLoading.value) return
  passkeyLoading.value = true
  try {
    await authStore.loginWithPasskey(loginForm.value.email.trim() || undefined)
    toast.success('通行密钥登录成功，欢迎回来。')
    await router.replace(loginDestination())
  } catch (error) {
    toast.error(formatPasskeyError(error, '通行密钥登录失败，请重试。'))
  } finally {
    passkeyLoading.value = false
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
          <h2 class="m-0 text-2xl font-bold tracking-tight">{{ totpStep ? '两步验证' : '登录账号' }}</h2>
          <p class="m-0 mt-1.5 text-sm text-[var(--ui-text-muted)]">
            {{ totpStep ? '请打开身份验证器 App，输入 6 位动态验证码；也可使用 8 位恢复码。' : '使用已有邮箱和密码进入导航站。' }}
          </p>
        </div>

        <form v-if="totpStep" class="space-y-4" @submit.prevent="submit">
          <div class="flex min-w-0 items-center gap-2.5 rounded-xl border border-[var(--ui-border)] bg-[var(--ui-subtle)] px-3 py-2.5 text-[13px]">
            <ShieldCheck class="size-4 shrink-0 text-[var(--ui-accent)]" aria-hidden="true" />
            <span class="min-w-0 truncate text-[var(--ui-text-muted)]" :title="loginForm.email">{{ loginForm.email }}</span>
          </div>
          <div class="space-y-1.5">
            <label for="login-totp" class="block text-[13px] font-medium text-[var(--ui-text)]">验证码</label>
            <UiInput
              id="login-totp"
              class="max-sm:h-11 max-sm:text-base [&_input]:tracking-[0.2em] [&_input]:font-mono"
              v-model="totpCode"
              autocomplete="one-time-code"
              :maxlength="12"
              placeholder="123456"
            >
              <template #prefix><KeyRound class="size-4" /></template>
            </UiInput>
          </div>
          <UiButton type="submit" variant="primary" size="lg" class="w-full mt-2" :loading="loading">
            验证并登录
          </UiButton>
          <UiButton type="button" variant="ghost" class="w-full max-sm:min-h-10" :disabled="loading" @click="backToCredentials">
            <ArrowLeft class="size-3.5" />返回修改邮箱或密码
          </UiButton>
        </form>

        <form v-else class="space-y-4" @submit.prevent="submit">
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

          <UiButton type="submit" variant="primary" size="lg" class="w-full mt-2" :loading="loading" :disabled="passkeyLoading">
            登录
          </UiButton>

          <template v-if="passkeySupported">
            <div class="relative flex items-center py-1">
              <span class="flex-1 border-t border-[var(--ui-border)]" />
              <span class="px-3 text-xs text-[var(--ui-text-subtle)]">或</span>
              <span class="flex-1 border-t border-[var(--ui-border)]" />
            </div>
            <UiButton
              type="button"
              variant="outline"
              size="lg"
              class="w-full"
              :loading="passkeyLoading"
              :disabled="loading"
              @click="submitPasskey"
            >
              <Fingerprint v-if="!passkeyLoading" class="size-4" aria-hidden="true" />
              使用通行密钥登录
            </UiButton>
          </template>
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
