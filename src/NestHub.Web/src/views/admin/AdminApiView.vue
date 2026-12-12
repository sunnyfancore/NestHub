<script setup lang="ts">
import { Code2, Copy, Download, ExternalLink, KeyRound, Puzzle } from 'lucide-vue-next'
import { UiBadge, UiButton } from '@/components/ui'
import { toast } from '@/composables/useFeedback'
import { copyText } from '@/lib/utils'
import { computed } from 'vue'
import { useAuthStore } from '@/stores/auth'

const authStore = useAuthStore()
const chromeStoreUrl = 'https://chromewebstore.google.com/detail/nesthub/anlhoeladccnfaehoinbofpjiakgiiff'
const siteAddress = window.location.origin

async function copyAddress(value: string) {
  if (await copyText(value)) toast.success('已复制到剪贴板。')
  else toast.error('复制失败，请手动复制页面中的内容。')
}

const apiExamples = computed(() => {
  const tenantId = authStore.tenant?.id || '<tenant-id>'
  return [
    {
      title: '获取门户数据',
      method: 'GET',
      url: '/api/portal',
    },
    {
      title: '获取分类列表',
      method: 'GET',
      url: '/api/admin/categories',
    },
    {
      title: '获取链接列表',
      method: 'GET',
      url: '/api/admin/links',
    },
    {
      title: '查询指定租户的链接（仅超级管理员）',
      method: 'GET',
      url: `/api/admin/links?targetTenantId=${tenantId}`,
    },
  ]
})

async function copyToken() {
  if (!authStore.token) {
    toast.warning('当前没有可用的登录令牌。')
    return
  }

  if (await copyText(authStore.token)) toast.success('当前令牌已复制，请妥善保管。')
  else toast.error('无法复制，请允许浏览器访问剪贴板后重试。')
}
</script>

<template>
  <div class="mx-auto w-full min-w-0 max-w-5xl wrap-anywhere space-y-5 text-sm leading-relaxed text-[var(--ui-text)]">
    <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">浏览器扩展与 API</h1>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-5 p-4 sm:p-6">
      <header class="flex items-start gap-3">
        <span class="rounded-xl bg-[var(--ui-accent-soft)] p-2.5 text-[var(--ui-accent)]"><Puzzle class="size-5" /></span>
        <div>
          <h2 class="text-base font-semibold">NestHub 快捷收藏</h2>
          <p class="mt-1 text-[var(--ui-text-muted)]">在 Chrome、Edge 或 Brave 中自动带入网页标题和地址，按分类保存到导航。</p>
        </div>
      </header>
      <div class="grid gap-4 md:grid-cols-2">
        <section class="space-y-3 rounded-xl border border-[var(--ui-border)] p-4">
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-semibold">商店安装</h3>
            <UiBadge variant="success">自动更新</UiBadge>
          </div>
          <p class="text-[var(--ui-text-muted)]">打开 Chrome 商店详情页，点击「添加至 Chrome」，再将扩展固定到工具栏。</p>
          <a :href="chromeStoreUrl" target="_blank" rel="noopener noreferrer"
            class="inline-flex h-10 w-full items-center justify-center sm:h-9 sm:w-auto gap-2 rounded-lg bg-[var(--ui-accent)] px-3.5 font-medium text-[var(--ui-accent-fg)] hover:bg-[var(--ui-accent-hover)]">
            前往 Chrome 商店 <ExternalLink class="size-4" />
          </a>
          <p class="text-xs text-[var(--ui-text-muted)]">扩展审核期间或商店暂不可用时，可手动安装。</p>
        </section>
        <section class="space-y-3 rounded-xl border border-[var(--ui-border)] p-4">
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-semibold">手动安装</h3>
            <UiBadge>本站发布包</UiBadge>
          </div>
          <p class="text-[var(--ui-text-muted)]">将压缩包解压到固定目录，复制下方对应地址，在浏览器地址栏打开扩展管理页。</p>
          <a href="/downloads/nesthub-extension.zip" download="nesthub-extension.zip"
            class="inline-flex h-10 w-full items-center justify-center sm:h-9 sm:w-auto gap-2 rounded-lg border border-[var(--ui-border-strong)] px-3.5 font-medium hover:bg-[var(--ui-hover)]">
            <Download class="size-4" />下载扩展 ZIP
          </a>
          <div class="space-y-1.5">
            <div v-for="url in ['chrome://extensions', 'edge://extensions']" :key="url" class="flex items-center gap-2 rounded-lg bg-[var(--ui-subtle)] py-1 pr-1 pl-3">
              <code class="min-w-0 flex-1 text-xs break-all">{{ url }}</code>
              <UiButton size="icon" class="shrink-0 max-md:size-10" variant="ghost" :aria-label="'复制 ' + url" title="复制地址" @click="copyAddress(url)"><Copy class="size-4" /></UiButton>
            </div>
          </div>
          <p class="text-xs leading-relaxed text-[var(--ui-text-muted)]">开启「开发者模式」，点击「加载已解压的扩展程序」，选择包含 manifest.json 的目录。安装后请保留该目录。</p>
        </section>
      </div>
      <section class="space-y-3">
        <h3 class="font-semibold">连接你的 NestHub</h3>
        <p class="text-[var(--ui-text-muted)]">从 v1.5.0 起，扩展可自动同步网站登录状态。授权后，登录本站即可连接，退出登录时会同步断开。</p>
        <div class="flex flex-col gap-2 rounded-xl sm:flex-row sm:flex-wrap sm:items-center bg-[var(--ui-subtle)] p-3">
          <code class="min-w-0 flex-auto break-all">{{ siteAddress }}</code>
          <UiButton class="max-md:min-h-10" size="sm" variant="primary" @click="copyAddress(siteAddress)"><Copy class="size-4" />复制站点地址</UiButton>
        </div>
        <ol class="list-decimal space-y-2 pl-5 text-[var(--ui-text-muted)] marker:text-[var(--ui-accent)]">
          <li>打开工具栏中的「NestHub 快捷收藏」，确认站点地址，点击「使用网站登录状态连接」并允许访问本站。如提示登录，请在打开的网页中登录。</li>
          <li>打开要收藏的网页，确认标题和地址，选择分类并点击「添加到 NestHub」。可在「添加描述和标签」中补充信息。</li>
          <li>如需贴边按钮，在「插件设置」中勾选「在网页上显示贴边收藏按钮」并授权。拖动到网页左侧或右侧后，位置会自动保存。</li>
        </ol>
        <details class="space-y-2 text-[var(--ui-text-muted)]">
          <summary class="max-sm:min-h-10 max-sm:py-2 cursor-pointer font-medium text-[var(--ui-text)]">无法自动同步？改用 API 令牌手动连接</summary>
          <p>在扩展中填写站点地址，展开「改用 API 令牌手动连接」，粘贴令牌并点击「验证并连接」。手动连接不会随网站退出而断开，令牌过期后需重新复制。</p>
          <UiButton class="max-md:min-h-10" size="sm" @click="copyToken"><KeyRound class="size-4" />复制 API 令牌</UiButton>
        </details>
        <details class="space-y-2 border-t border-[var(--ui-border)] pt-3 text-[var(--ui-text-muted)] [overflow-wrap:anywhere]">
          <summary class="max-sm:min-h-10 max-sm:py-2 cursor-pointer font-medium text-[var(--ui-text)]">快捷键与常见问题</summary>
          <p>快捷键未生效？在 <code>chrome://extensions/shortcuts</code> 或 <code>edge://extensions/shortcuts</code> 中绑定 <kbd>Alt+Shift+B</kbd>，有冲突时换一个组合。</p>
          <p>没有分类时请先在本站创建分类，再在扩展中刷新。</p>
          <p>看不到浮窗时，请确认已授权并刷新网页。浏览器内部页和扩展商店禁止注入浮窗。</p>
          <p>手动更新时，关闭扩展收藏窗口，将新版解压覆盖到原目录，点击扩展管理页的「重新加载」，再刷新已打开的网页。</p>
        </details>
      </section>
    </section>
    <section class="rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs space-y-4 p-4 sm:p-6">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <h2 class="flex items-center gap-2 text-base font-semibold"><Code2 class="size-5 text-[var(--ui-accent)]" />API 调用说明</h2>
        <UiButton class="max-md:min-h-10" variant="primary" size="sm" @click="copyToken"><Copy class="size-4" />复制当前 JWT</UiButton>
      </header>
      <p class="text-[var(--ui-text-muted)]">API 使用 Bearer JWT 鉴权。在请求头中添加 <code>Authorization: Bearer &lt;JWT&gt;</code>，将占位符替换为当前令牌。</p>
      <p class="text-[var(--ui-text-muted)]">超级管理员查询其他租户时，请将示例中的 <code>targetTenantId</code> 查询参数替换为目标租户 ID。</p>
      <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
        <article v-for="item in apiExamples" :key="item.title" class="flex min-w-0 items-center gap-3 rounded-xl border border-[var(--ui-border)] p-3">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <UiBadge :variant="item.method === 'GET' ? 'accent' : 'default'">{{ item.method }}</UiBadge>
              <h3 class="font-medium">{{ item.title }}</h3>
            </div>
            <code class="mt-2 block text-xs break-all text-[var(--ui-text-muted)]">{{ item.url }}</code>
          </div>
          <UiButton size="icon" class="shrink-0 max-md:size-10" variant="ghost" :aria-label="'复制' + item.title" title="复制" @click="copyAddress(item.url)"><Copy class="size-4" /></UiButton>
        </article>
      </div>
    </section>
  </div>
</template>
