<script setup lang="ts">
import { ref } from 'vue'
import { Bookmark, Check, Download, FileJson } from 'lucide-vue-next'
import { exportBackup, exportBookmarkHtml } from '@/api/admin'
import { UiAlert, UiButton } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const loadingJson = ref(false)
const loadingHtml = ref(false)

async function handleExportJson() {
  loadingJson.value = true
  try {
    const payload = await exportBackup()
    const blob = new Blob([JSON.stringify(payload, null, 2)], {
      type: 'application/json;charset=utf-8',
    })
    downloadBlob(blob, `nesthub-backup-${dateStr()}.json`)
    toast.success('JSON 备份已导出。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '导出失败。')
  } finally {
    loadingJson.value = false
  }
}

async function handleExportHtml() {
  loadingHtml.value = true
  try {
    const blob = await exportBookmarkHtml()
    downloadBlob(blob, `bookmarks_${dateStr()}.html`)
    toast.success('书签文件已导出，可直接导入 Chrome 书签管理器。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '导出失败。')
  } finally {
    loadingHtml.value = false
  }
}

function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

function dateStr() {
  return new Date().toISOString().slice(0, 10)
}

const exports = [
  {
    key: 'html',
    title: '导出书签 (HTML)',
    description: '导出为 Netscape HTML 书签格式，可直接导入 Chrome / Edge / Firefox 等浏览器。',
    features: ['保留分类层级结构', '兼容主流浏览器书签管理器'],
    file: 'bookmarks_YYYY-MM-DD.html',
    action: '导出书签 HTML',
    icon: Bookmark,
  },
  {
    key: 'json',
    title: '导出导航数据 (JSON)',
    description: '导出当前租户的站点设置、分类和链接，用于备份归档或数据迁移。',
    features: ['包含 Logo 设置、底部 Dock 显示选项和默认搜索引擎', '保留桌面与移动主题、分类图标和链接字体图标'],
    file: 'nesthub-backup-YYYY-MM-DD.json',
    action: '导出 JSON 备份',
    icon: FileJson,
  },
] as const

function runExport(key: 'html' | 'json') {
  return key === 'html' ? handleExportHtml() : handleExportJson()
}

function isLoading(key: 'html' | 'json') {
  return key === 'html' ? loadingHtml.value : loadingJson.value
}
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-4xl grid-cols-1 gap-4 sm:gap-5">
    <header>
      <h1 class="text-xl font-semibold tracking-[-0.01em] text-[var(--ui-text)]">数据备份</h1>
      <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">将导航数据导出到本地，用于浏览器书签同步、备份归档或迁移。</p>
    </header>

    <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
      <section
        v-for="item in exports"
        :key="item.key"
        class="flex min-w-0 flex-col rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] p-4 shadow-[0_1px_2px_rgba(17,32,30,0.04)] transition-[border-color,box-shadow] duration-200 hover:border-[var(--ui-border-strong)] hover:shadow-[0_10px_28px_-18px_rgba(17,32,30,0.3)] sm:p-6"
        :aria-labelledby="`backup-${item.key}-title`"
      >
        <span
          :class="[
            'grid size-10 place-items-center rounded-xl',
            item.key === 'html' ? 'bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]' : 'bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]',
          ]"
        >
          <component :is="item.icon" class="size-5" :stroke-width="1.85" aria-hidden="true" />
        </span>
        <h2 :id="`backup-${item.key}-title`" class="mt-4 text-[15px] font-semibold text-[var(--ui-text)]">{{ item.title }}</h2>
        <p class="mt-1.5 text-[13px] leading-relaxed text-[var(--ui-text-muted)]">{{ item.description }}</p>
        <ul class="my-4 grid gap-1.5">
          <li v-for="feature in item.features" :key="feature" class="flex items-center gap-2 text-xs text-[var(--ui-text-muted)]">
            <Check class="size-3.5 shrink-0 text-[var(--ui-success)]" aria-hidden="true" />{{ feature }}
          </li>
        </ul>
        <div class="mt-auto flex flex-col gap-3 border-t border-[var(--ui-border)] pt-4 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between">
          <code class="min-w-0 self-start break-all sm:self-auto rounded-md bg-[var(--ui-subtle)] px-2 py-1 font-mono text-[11px] text-[var(--ui-text-subtle)]">{{ item.file }}</code>
          <UiButton
            :variant="item.key === 'html' ? 'primary' : 'outline'"
            size="sm"
            class="max-md:min-h-10"
            :loading="isLoading(item.key)"
            @click="runExport(item.key)"
          >
            <Download v-if="!isLoading(item.key)" class="size-3.5" aria-hidden="true" />{{ item.action }}
          </UiButton>
        </div>
      </section>
    </div>

    <UiAlert
      variant="info"
      description="HTML 书签可导入 Chrome 书签管理器。JSON 备份保存 Logo 和图标的地址，不包含独立的图片文件。请妥善保管备份。"
    />
  </div>
</template>
