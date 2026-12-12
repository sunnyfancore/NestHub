<script setup lang="ts">
import { useRouter } from 'vue-router'
import { ArrowLeft } from 'lucide-vue-next'
import { UiButton } from '@/components/ui'

const router = useRouter()
</script>

<template>
  <main class="grid min-h-dvh place-items-center bg-[var(--ui-canvas)] p-6 text-[var(--ui-text)]">
    <section
      class="w-full max-w-md rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] px-7 py-10 text-center shadow-sm"
    >
      <span class="block text-5xl font-bold tabular-nums tracking-tight text-[var(--ui-accent)]">404</span>
      <h1 class="mt-4 text-xl font-bold">这个页面暂时找不到了</h1>
      <p class="mt-2.5 mb-6 text-sm leading-relaxed text-[var(--ui-text-muted)]">
        地址可能已变更，请检查链接，或回到导航首页继续浏览。
      </p>
      <UiButton variant="primary" @click="router.push('/')">
        <ArrowLeft class="size-4" />
        <span>返回导航首页</span>
      </UiButton>
    </section>
  </main>
</template>
