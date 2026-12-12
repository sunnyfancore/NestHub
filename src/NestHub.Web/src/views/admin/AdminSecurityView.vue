<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { Lock, Mail, Save, Send } from 'lucide-vue-next'
import { getSmtpConfig, testSmtp, updateSmtpConfig } from '@/api/security'
import { UiAlert, UiBadge, UiButton, UiInput, UiSpinner, UiSwitch } from '@/components/ui'
import { toast } from '@/composables/useFeedback'

const loading = ref(true)
const ready = ref(false)
const saving = ref(false)
const sending = ref(false)
const testEmail = ref('')

const form = ref({
  host: '',
  port: 465,
  useSsl: true,
  username: '',
  password: '',
  fromEmail: '',
  fromName: 'NestHub',
})

const hasExistingPassword = ref(false)
const savedForm = ref({ ...form.value })
const hasChanges = computed(() => ready.value && (Object.keys(savedForm.value) as (keyof typeof form.value)[])
  .some(key => form.value[key] !== savedForm.value[key]))

/** 数字输入框返回字符串，这里转换回端口数字。 */
const portModel = computed({
  get: () => String(form.value.port ?? ''),
  set: (value: string) => { form.value.port = value === '' ? NaN : Number(value) },
})

async function load() {
  loading.value = true
  ready.value = false
  try {
    const config = await getSmtpConfig()
    form.value.host = config.host || ''
    form.value.port = config.port || 465
    form.value.useSsl = config.useSsl ?? true
    form.value.username = config.username || ''
    form.value.password = ''
    form.value.fromEmail = config.fromEmail || ''
    form.value.fromName = config.fromName || 'NestHub'
    hasExistingPassword.value = config.hasPassword
    savedForm.value = { ...form.value }
    ready.value = true
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '获取 SMTP 配置失败。')
  } finally {
    loading.value = false
  }
}

async function handleSave() {
  if (!ready.value || saving.value) return
  if (!form.value.host.trim()) {
    toast.warning('请填写 SMTP 服务器地址。')
    return
  }
  const port = form.value.port
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    toast.warning('端口需为 1 - 65535 之间的整数。')
    return
  }
  saving.value = true
  try {
    // 只记录本次提交的配置，保留请求期间继续编辑的内容。
    const { password, ...config } = form.value
    await updateSmtpConfig({ ...config, password: password.trim() ? password : undefined })
    savedForm.value = { ...config, password: '' }
    if (password.trim()) hasExistingPassword.value = true
    if (form.value.password === password) form.value.password = ''
    toast.success('SMTP 配置已保存。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '保存 SMTP 配置失败。')
  } finally {
    saving.value = false
  }
}

async function handleTest() {
  if (!ready.value || saving.value || sending.value) return
  if (!testEmail.value.trim()) {
    toast.warning('请输入测试邮箱地址。')
    return
  }
  sending.value = true
  try {
    await testSmtp(testEmail.value.trim())
    toast.success('测试邮件已发送，请查收。')
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '发送测试邮件失败。')
  } finally {
    sending.value = false
  }
}

onMounted(load)

const cardClass = 'relative rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-surface)] shadow-[0_1px_2px_rgba(17,32,30,0.04)]'
const labelClass = 'text-[13px] font-medium text-[var(--ui-text)]'
const hintClass = 'text-xs leading-relaxed text-[var(--ui-text-subtle)]'
</script>

<template>
  <div class="mx-auto grid w-full min-w-0 max-w-4xl grid-cols-1 gap-4 sm:gap-5">
    <header>
      <h1 class="text-xl font-semibold tracking-[-0.01em] text-[var(--ui-text)]">安全设置</h1>
      <p class="mt-1 text-[13px] text-[var(--ui-text-subtle)]">配置 SMTP 邮件服务后，用户可以通过邮箱找回密码。</p>
    </header>

    <UiAlert v-if="!loading && !ready" variant="danger" title="SMTP 配置读取失败，请重新加载后再保存。">
      <template #action><UiButton size="sm" @click="load">重试</UiButton></template>
    </UiAlert>

    <!-- SMTP settings -->
    <form :class="cardClass" :inert="!ready" aria-labelledby="smtp-title" @submit.prevent="handleSave">
      <UiSpinner v-if="loading" overlay label="正在读取配置…" />
      <div class="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <div class="flex items-start gap-3">
          <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-accent-soft)] text-[var(--ui-accent)]"><Mail class="size-4" aria-hidden="true" /></span>
          <div>
            <h2 id="smtp-title" class="text-[15px] font-semibold text-[var(--ui-text)]">邮件服务 (SMTP)</h2>
            <p :class="hintClass">用于发送找回密码等系统邮件。</p>
          </div>
        </div>
        <UiBadge v-if="hasExistingPassword" variant="success" dot>已配置密码</UiBadge>
      </div>

      <div class="grid grid-cols-1 gap-4 p-4 sm:grid-cols-2 sm:gap-5 sm:p-6">
        <div class="grid content-start gap-1.5 sm:col-span-2">
          <label for="smtp-host" :class="labelClass">SMTP 服务器</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-host" v-model="form.host" placeholder="例如 smtp.qq.com" autocomplete="off" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-port" :class="labelClass">端口</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-port" v-model="portModel" type="number" :min="1" :max="65535" placeholder="465" />
          <p :class="hintClass">SSL 常用 465，STARTTLS 常用 587。</p>
        </div>
        <div class="grid content-start gap-1.5">
          <span :class="labelClass">加密连接</span>
          <div class="flex items-center sm:h-9">
            <UiSwitch class="max-sm:min-h-10" v-model="form.useSsl" active-text="使用 SSL" inactive-text="不使用 SSL" />
          </div>
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-username" :class="labelClass">用户名</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-username" v-model="form.username" placeholder="SMTP 登录用户名" autocomplete="off" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-password" :class="labelClass">{{ hasExistingPassword ? '密码（留空则不修改）' : '密码' }}</label>
          <UiInput
            id="smtp-password"
            class="max-sm:h-11 max-sm:text-base max-sm:[&_button]:size-10 max-sm:[&_button]:mr-0"
            v-model="form.password"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="hasExistingPassword ? '留空则保持原密码不变' : '请输入密码'"
          >
            <template #prefix><Lock class="size-3.5" aria-hidden="true" /></template>
          </UiInput>
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-from-email" :class="labelClass">发件人邮箱</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-from-email" v-model="form.fromEmail" placeholder="留空则使用用户名作为发件人" />
        </div>
        <div class="grid content-start gap-1.5">
          <label for="smtp-from-name" :class="labelClass">发件人名称</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="smtp-from-name" v-model="form.fromName" placeholder="NestHub" />
        </div>
      </div>

      <div class="flex justify-end border-t border-[var(--ui-border)] bg-[var(--ui-subtle)] px-4 py-3 sm:px-6 rounded-b-2xl">
        <UiButton class="max-sm:min-h-10 max-sm:w-full" type="submit" variant="primary" :loading="saving" :disabled="!ready">
          <Save v-if="!saving" class="size-4" aria-hidden="true" />保存配置
        </UiButton>
      </div>
    </form>

    <!-- Test email -->
    <section :class="cardClass" aria-labelledby="smtp-test-title">
      <div class="flex items-start gap-3 border-b border-[var(--ui-border)] px-4 py-4 sm:px-6">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-[var(--ui-subtle)] text-[var(--ui-text-muted)]"><Send class="size-4" aria-hidden="true" /></span>
        <div>
          <h2 id="smtp-test-title" class="text-[15px] font-semibold text-[var(--ui-text)]">发送测试邮件</h2>
          <p v-if="hasChanges" role="status" class="text-xs text-[var(--ui-warning)]">有未保存的更改。测试邮件将使用上次保存的配置。</p>
          <p v-else :class="hintClass">保存配置后，输入邮箱地址以测试邮件发送是否正常。</p>
        </div>
      </div>
      <div class="flex flex-col gap-3 p-4 sm:flex-row sm:p-6">
        <UiInput
          v-model="testEmail"
          :disabled="!ready"
          type="email"
          placeholder="请输入邮箱地址"
          aria-label="测试邮箱地址"
          class="min-w-0 max-sm:h-11 max-sm:text-base sm:flex-1"
          @enter="handleTest"
        >
          <template #prefix><Mail class="size-3.5" aria-hidden="true" /></template>
        </UiInput>
        <UiButton variant="outline" :loading="sending" :disabled="!ready || saving" class="shrink-0 max-sm:min-h-10" @click="handleTest">
          <Send v-if="!sending" class="size-4" aria-hidden="true" />发送测试邮件
        </UiButton>
      </div>
    </section>
  </div>
</template>
