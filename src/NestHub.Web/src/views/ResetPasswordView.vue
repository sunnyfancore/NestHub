<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, CheckCircle2, Compass, Mail } from 'lucide-vue-next'
import { requestPasswordReset } from '@/api/auth'
import { UiButton, UiInput } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const router = useRouter()
const loading = ref(false)
const email = ref('')
const sent = ref(false)

async function submit() {
  if (loading.value) return
  if (!email.value.trim()) {
    toast.warning('请输入邮箱地址。')
    return
  }
  loading.value = true
  try {
    await requestPasswordReset(email.value.trim())
    sent.value = true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '发送重置邮件失败。')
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
        <h1 class="mt-4 text-[clamp(1.25rem,6.5vw,1.75rem)] font-bold tracking-tight leading-tight sm:mt-6 sm:text-4xl lg:text-5xl lg:leading-[1.12]">忘记密码？</h1>
        <p class="mt-3 text-sm leading-relaxed sm:mt-5 sm:text-base text-[var(--ui-text-muted)]">
          输入您的注册邮箱，我们将发送密码重置链接到您的邮箱。
        </p>
      </div>
    </section>

    <section class="flex min-w-0 items-center justify-center px-4 pb-6 sm:p-10">
      <div class="w-full min-w-0 max-w-md rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] p-5 sm:p-8 shadow-sm">
        <div class="mb-4 sm:mb-6">
          <h2 class="m-0 text-2xl font-bold tracking-tight">找回密码</h2>
          <p class="m-0 mt-1.5 text-sm text-[var(--ui-text-muted)]">通过邮箱验证重置您的密码。</p>
        </div>

        <form v-if="!sent" class="space-y-4" @submit.prevent="submit">
          <div class="space-y-1.5">
            <label for="reset-email" class="block text-[13px] font-medium text-[var(--ui-text)]">邮箱地址</label>
            <UiInput
              id="reset-email"
              class="max-sm:h-11 max-sm:text-base"
              v-model="email"
              type="email"
              autocomplete="email"
              placeholder="请输入注册时使用的邮箱"
            >
              <template #prefix><Mail class="size-4" /></template>
            </UiInput>
          </div>

          <UiButton type="submit" variant="primary" size="lg" class="w-full" :loading="loading">
            发送重置邮件
          </UiButton>
        </form>

        <div v-else class="flex flex-col items-center text-center py-4 gap-3">
          <div class="flex size-12 items-center justify-center rounded-full bg-[var(--ui-success-soft)] text-[var(--ui-success)]">
            <CheckCircle2 class="size-6" />
          </div>
          <p role="status" class="m-0 text-sm leading-relaxed text-[var(--ui-text)]">
            如果该邮箱已注册，我们已发送重置链接至 <strong class="break-all">{{ email }}</strong>。请在 30 分钟内点击链接重置密码。
          </p>
          <p class="m-0 text-xs text-[var(--ui-text-subtle)]">如果没有收到，请检查垃圾邮件文件夹。</p>
          <UiButton type="button" variant="outline" @click="sent = false">重新申请</UiButton>
        </div>

        <div class="mt-4 border-t border-[var(--ui-border)] pt-2 sm:mt-6 sm:pt-4 flex items-center justify-between text-[13px]">
          <button
            type="button"
            class="inline-flex max-sm:min-h-10 items-center gap-1.5 text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] cursor-pointer"
            @click="router.push('/login')"
          >
            <ArrowLeft class="size-3.5" />
            <span>返回登录</span>
          </button>
          <button
            type="button"
            class="max-sm:min-h-10 text-[var(--ui-text-muted)] hover:text-[var(--ui-text)] cursor-pointer"
            @click="router.push('/')"
          >
            返回门户首页
          </button>
        </div>
      </div>
    </section>
  </main>
</template>
