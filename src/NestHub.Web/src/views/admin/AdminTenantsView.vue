<script setup lang="ts">
import { Ban, Building2, CheckCircle2, KeyRound, Link2, Pencil, Plus, RefreshCw, Search } from 'lucide-vue-next'
import { UiAlert, UiBadge, UiButton, UiDialog, UiEmpty, UiInput, UiSpinner } from '@/components/ui'
import { confirmDialog, toast } from '@/composables/useFeedback'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { createTenant, getTenants, resetTenantPassword, toggleTenantActive, updateTenant } from '@/api/super'
import type { AdminTenant } from '@/types/models'

const loading = ref(false)
const tenants = ref<AdminTenant[]>([])
const loadError = ref('')
let loadSequence = 0
const keyword = ref('')
const statuses = ['全部', '启用中', '已停用'] as const
const status = ref<typeof statuses[number]>('全部')
const toggling = ref('')
const filteredTenants = computed(() => {
  const query = keyword.value.trim().toLocaleLowerCase()
  return tenants.value.filter(tenant => {
    if (status.value !== '全部' && tenant.isActive !== (status.value === '启用中')) return false
    return !query || `${tenant.name} ${tenant.email || ''} ${tenant.displayName || ''}`.toLocaleLowerCase().includes(query)
  })
})
const activeCount = computed(() => tenants.value.filter(tenant => tenant.isActive).length)
const linkCount = computed(() => tenants.value.reduce((count, tenant) => count + tenant.linkCount, 0))

const metrics = computed(() => [
  { label: '租户总数', value: tenants.value.length, icon: Building2 },
  { label: '启用中', value: activeCount.value, icon: CheckCircle2 },
  { label: '收藏链接', value: linkCount.value, icon: Link2 },
])

// ── Create tenant dialog ──
const createDialogVisible = ref(false)
const creating = ref(false)
const createForm = ref({ name: '', email: '', displayName: '', password: '' })

// ── Edit tenant dialog ──
const editDialogVisible = ref(false)
const editing = ref(false)
const editTarget = ref<AdminTenant | null>(null)
const editForm = ref({ name: '', displayName: '' })

// ── Reset password dialog ──
const resetDialogVisible = ref(false)
const resetting = ref(false)
const resetTarget = ref<AdminTenant | null>(null)
const newPassword = ref('')

async function load() {
  const sequence = ++loadSequence
  loading.value = true
  loadError.value = ''
  try {
    const result = await getTenants()
    if (sequence === loadSequence) tenants.value = result
  } catch (error: any) {
    if (sequence === loadSequence) loadError.value = error?.response?.data?.message || '租户读取失败，请重新加载。'
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

function openCreate() {
  createForm.value = { name: '', email: '', displayName: '', password: '' }
  createDialogVisible.value = true
}

async function submitCreate() {
  if (creating.value) return
  const { name, email, password } = createForm.value
  if (!name.trim() || !email.trim() || !password) {
    toast.warning('请填写所有必填项。')
    return
  }
  if (!password.trim() || password.length < 6 || password.length > 100) {
    toast.warning('密码需为 6 到 100 个字符，不能全为空格。')
    return
  }
  creating.value = true
  try {
    await createTenant({
      name: name.trim(),
      email: email.trim(),
      displayName: createForm.value.displayName.trim() || undefined,
      password,
    })
    toast.success('租户已创建。')
    createDialogVisible.value = false
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '创建租户失败。')
  } finally {
    creating.value = false
  }
}

function openEdit(tenant: AdminTenant) {
  editTarget.value = tenant
  editForm.value = { name: tenant.name, displayName: tenant.displayName || '' }
  editDialogVisible.value = true
}

async function submitEdit() {
  if (editing.value || !editTarget.value) return
  if (!editForm.value.name.trim()) {
    toast.warning('租户名称不能为空。')
    return
  }
  editing.value = true
  try {
    await updateTenant(editTarget.value.id, {
      name: editForm.value.name.trim(),
      displayName: editForm.value.displayName.trim() || undefined,
    })
    toast.success('租户已更新。')
    editDialogVisible.value = false
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '更新租户失败。')
  } finally {
    editing.value = false
  }
}

async function handleToggleActive(tenant: AdminTenant) {
  if (tenant.isSuperAdmin) {
    toast.warning('不能禁用超级管理员。')
    return
  }
  const action = tenant.isActive ? '停用' : '启用'
  if (toggling.value) return
  const confirmed = await confirmDialog({
    title: `${action}租户`, message: `确认${action}租户「${tenant.name}」吗？`,
    confirmText: action, variant: tenant.isActive ? 'danger' : 'default',
  })
  if (!confirmed) return
  toggling.value = tenant.id
  try {
    await toggleTenantActive(tenant.id)
    toast.success(`租户已${action}。`)
    await load()
  } catch (error: any) {
    toast.error(error?.response?.data?.message || `${action}租户失败。`)
  } finally {
    toggling.value = ''
  }
}

function openResetPassword(tenant: AdminTenant) {
  resetTarget.value = tenant
  newPassword.value = ''
  resetDialogVisible.value = true
}

async function submitResetPassword() {
  if (resetting.value || !resetTarget.value?.email) return
  if (!newPassword.value.trim() || newPassword.value.length < 6 || newPassword.value.length > 100) {
    toast.warning('新密码需为 6 到 100 个字符，不能全为空格。')
    return
  }
  resetting.value = true
  try {
    await resetTenantPassword(resetTarget.value.id, newPassword.value)
    toast.success('密码已重置。')
    resetDialogVisible.value = false
  } catch (error: any) {
    toast.error(error?.response?.data?.message || '重置密码失败。')
  } finally {
    resetting.value = false
  }
}

function formatDate(dateStr: string) {
  return new Date(dateStr).toLocaleString()
}

onMounted(load)
onBeforeUnmount(() => { ++loadSequence })
</script>

<template>
  <div class="min-w-0 space-y-5 text-[var(--ui-text)]">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-xl font-semibold tracking-tight sm:text-2xl">租户管理</h1>
      <div class="flex flex-col gap-2 sm:flex-row max-md:[&>button]:min-h-10">
        <UiButton variant="primary" @click="openCreate"><Plus class="size-4" />创建租户</UiButton>
        <UiButton :loading="loading" @click="load"><RefreshCw v-if="!loading" class="size-4" />刷新</UiButton>
      </div>
    </header>
    <UiAlert class="wrap-anywhere" v-if="loadError" variant="warning" :title="loadError">
      <template #action><UiButton class="max-md:min-h-10" size="sm" :loading="loading" @click="load">重新加载</UiButton></template>
    </UiAlert>
    <div class="grid grid-cols-3 gap-2 sm:gap-4">
      <article v-for="metric in metrics" :key="metric.label" class="min-w-0 rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs p-3 sm:p-5">
        <div class="flex flex-wrap-reverse items-center justify-between gap-1 text-xs text-[var(--ui-text-muted)] sm:text-sm">
          {{ metric.label }}
          <component :is="metric.icon" class="size-4 text-[var(--ui-accent)] sm:size-5" />
        </div>
        <p class="mt-2 text-xl font-semibold tracking-tight break-all tabular-nums sm:text-3xl">{{ metric.value }}</p>
      </article>
    </div>
    <section class="overflow-hidden rounded-2xl border border-[var(--ui-border)] bg-[var(--ui-bg)] shadow-2xs">
      <div class="flex flex-wrap items-center gap-2 border-b border-[var(--ui-border)] p-4 justify-between">
        <UiInput v-model="keyword" clearable aria-label="搜索租户" placeholder="搜索名称或邮箱" class="min-w-0 max-md:h-11 max-md:text-base max-md:[&_button]:size-10 max-md:[&_button]:mr-0 sm:max-w-xs">
          <template #prefix><Search class="size-4" /></template>
        </UiInput>
        <div role="group" aria-label="租户状态" class="grid w-full grid-cols-3 rounded-xl sm:flex sm:w-auto bg-[var(--ui-subtle)] p-1">
          <UiButton v-for="option in statuses" :key="option" size="sm" variant="ghost" class="max-md:min-h-10" :aria-pressed="status === option"
            :class="status === option ? 'bg-[var(--ui-bg)] text-[var(--ui-accent)] shadow-xs' : ''" @click="status = option">{{ option }}</UiButton>
        </div>
      </div>
      <div class="relative min-h-24">
        <UiSpinner v-if="loading" overlay label="正在加载租户" />
        <div v-if="filteredTenants.length" class="hidden max-h-[65vh] overflow-x-auto md:block">
          <table class="w-full text-left text-sm whitespace-nowrap tabular-nums">
            <thead class="sticky top-0 z-10 bg-[var(--ui-subtle)]/70 text-xs text-[var(--ui-text-muted)] backdrop-blur-md [&_th]:px-4 [&_th]:py-3 [&_th]:font-medium">
              <tr>
                <th scope="col">租户名称</th>
                <th scope="col">邮箱</th>
                <th scope="col">状态</th>
                <th scope="col">角色</th>
                <th scope="col">链接数</th>
                <th scope="col">创建时间</th>
                <th scope="col">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-[var(--ui-border)] [&_td]:px-4 [&_td]:py-3">
              <tr v-for="row in filteredTenants" :key="row.id" class="transition-colors hover:bg-[var(--ui-hover)]">
                <td class="max-w-48">
                  <p class="truncate font-medium" :title="row.name">{{ row.name }}</p>
                  <p v-if="row.displayName" class="truncate text-xs text-[var(--ui-text-muted)]" :title="row.displayName">{{ row.displayName }}</p>
                </td>
                <td class="max-w-60 truncate" :title="row.email || ''">{{ row.email || '未设置邮箱' }}</td>
                <td><UiBadge dot :variant="row.isActive ? 'success' : 'danger'">{{ row.isActive ? '启用' : '停用' }}</UiBadge></td>
                <td><UiBadge v-if="row.isSuperAdmin" variant="warning">超级管理员</UiBadge><span v-else class="text-xs text-[var(--ui-text-muted)]">普通租户</span></td>
                <td>{{ row.linkCount }}</td>
                <td class="text-xs text-[var(--ui-text-muted)]">{{ formatDate(row.createdAt) }}</td>
                <td>
                  <div class="flex">
                    <UiButton size="icon" variant="ghost" aria-label="编辑" title="编辑" @click="openEdit(row)"><Pencil class="size-4" /></UiButton>
                    <UiButton v-if="!row.isSuperAdmin" size="icon" variant="ghost" :class="row.isActive ? 'hover:text-[var(--ui-danger)]' : 'text-[var(--ui-success)]'"
                      :title="row.isActive ? '停用租户' : '启用租户'" :aria-label="row.isActive ? '停用租户' : '启用租户'"
                      :loading="toggling === row.id" :disabled="!!toggling" @click="handleToggleActive(row)">
                      <component :is="row.isActive ? Ban : CheckCircle2" v-if="toggling !== row.id" class="size-4" />
                    </UiButton>
                    <UiButton size="icon" variant="ghost" aria-label="重置密码" title="重置密码" v-if="row.email" @click="openResetPassword(row)"><KeyRound class="size-4" /></UiButton>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-if="filteredTenants.length" class="grid grid-cols-1 gap-3 p-3 md:hidden">
          <article v-for="row in filteredTenants" :key="row.id" class="min-w-0 space-y-3 rounded-xl border border-[var(--ui-border)] p-3 text-sm tabular-nums">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="min-w-0 break-all font-semibold">{{ row.name }}</h2>
              <UiBadge dot :variant="row.isActive ? 'success' : 'danger'">{{ row.isActive ? '启用' : '停用' }}</UiBadge>
              <UiBadge v-if="row.isSuperAdmin" variant="warning">超级管理员</UiBadge>
            </div>
            <div class="space-y-1 break-all text-[var(--ui-text-muted)]">
              <p v-if="row.displayName">{{ row.displayName }}</p>
              <p>{{ row.email || '未设置邮箱' }}</p>
              <p class="text-xs">{{ row.linkCount }} 条链接 · 创建于 {{ formatDate(row.createdAt) }}</p>
            </div>
            <div class="grid grid-cols-2 gap-2 border-t border-[var(--ui-border)] pt-3 sm:flex [&>button]:min-h-10 max-sm:[&>button:last-child:nth-child(odd)]:col-span-2">
              <UiButton size="sm" @click="openEdit(row)"><Pencil class="size-4" />编辑</UiButton>
              <UiButton v-if="!row.isSuperAdmin" size="sm" :variant="row.isActive ? 'danger-outline' : 'outline'"
                :title="row.isActive ? '停用租户' : '启用租户'" :aria-label="row.isActive ? '停用租户' : '启用租户'"
                :loading="toggling === row.id" :disabled="!!toggling" @click="handleToggleActive(row)">
                <component :is="row.isActive ? Ban : CheckCircle2" v-if="toggling !== row.id" class="size-4" />{{ row.isActive ? '停用' : '启用' }}
              </UiButton>
              <UiButton size="sm" v-if="row.email" @click="openResetPassword(row)"><KeyRound class="size-4" />重置密码</UiButton>
            </div>
          </article>
        </div>
        <UiEmpty v-if="!loading && !loadError && !filteredTenants.length" title="暂无符合条件的租户" />
      </div>
    </section>

    <UiDialog class="wrap-anywhere max-sm:[&_button]:min-h-10 max-sm:[&_button]:min-w-10" v-model:open="createDialogVisible" title="创建租户" max-width="460px" :prevent-close="creating" :close-on-backdrop="false">
      <form id="tenant-create" class="space-y-4 text-sm" @submit.prevent="submitCreate">
        <div class="space-y-2">
          <label for="create-name" class="block font-medium">租户名称</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="create-name" v-model="createForm.name" :disabled="creating" placeholder="请输入租户名称" />
        </div>
        <div class="space-y-2">
          <label for="create-email" class="block font-medium">邮箱</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="create-email" v-model="createForm.email" :disabled="creating" type="email" placeholder="请输入登录邮箱" />
        </div>
        <div class="space-y-2">
          <label for="create-displayName" class="block font-medium">显示名称（可选）</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="create-displayName" v-model="createForm.displayName" :disabled="creating" placeholder="默认与租户名称相同" />
        </div>
        <div class="space-y-2">
          <label for="create-password" class="block font-medium">密码</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="create-password" v-model="createForm.password" :disabled="creating" type="password" show-password autocomplete="new-password" :maxlength="100" placeholder="6 到 100 个字符" />
        </div>
      </form>
      <template #footer>
        <UiButton class="max-sm:w-full" :disabled="creating" @click="createDialogVisible = false">取消</UiButton>
        <UiButton class="max-sm:w-full" variant="primary" type="submit" form="tenant-create" :loading="creating">确认创建</UiButton>
      </template>
    </UiDialog>

    <UiDialog class="wrap-anywhere max-sm:[&_button]:min-h-10 max-sm:[&_button]:min-w-10" v-model:open="editDialogVisible" title="编辑租户" max-width="460px" :prevent-close="editing" :close-on-backdrop="false"
      :description="[editTarget?.name, editTarget?.email].filter(Boolean).join(' · ')">
      <form id="tenant-edit" class="space-y-4 text-sm" @submit.prevent="submitEdit">
        <div class="space-y-2">
          <label for="edit-name" class="block font-medium">租户名称</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="edit-name" v-model="editForm.name" :disabled="editing" placeholder="请输入租户名称" />
        </div>
        <div class="space-y-2">
          <label for="edit-displayName" class="block font-medium">显示名称（可选）</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="edit-displayName" v-model="editForm.displayName" :disabled="editing" placeholder="用于前端显示" />
        </div>
      </form>
      <template #footer>
        <UiButton class="max-sm:w-full" :disabled="editing" @click="editDialogVisible = false">取消</UiButton>
        <UiButton class="max-sm:w-full" variant="primary" type="submit" form="tenant-edit" :loading="editing">保存</UiButton>
      </template>
    </UiDialog>

    <UiDialog class="wrap-anywhere max-sm:[&_button]:min-h-10 max-sm:[&_button]:min-w-10" v-model:open="resetDialogVisible" title="重置密码" max-width="460px" :prevent-close="resetting" :close-on-backdrop="false"
      :description="[resetTarget?.name, resetTarget?.email].filter(Boolean).join(' · ')">
      <form id="tenant-reset" class="space-y-4 text-sm" @submit.prevent="submitResetPassword">
        <div class="space-y-2">
          <label for="reset-newPassword" class="block font-medium">新密码</label>
          <UiInput class="max-sm:h-11 max-sm:text-base" id="reset-newPassword" v-model="newPassword" :disabled="resetting" type="password" show-password autocomplete="new-password" :maxlength="100" placeholder="6 到 100 个字符" />
        </div>
      </form>
      <template #footer>
        <UiButton class="max-sm:w-full" :disabled="resetting" @click="resetDialogVisible = false">取消</UiButton>
        <UiButton class="max-sm:w-full" variant="primary" type="submit" form="tenant-reset" :loading="resetting">确认重置</UiButton>
      </template>
    </UiDialog>
  </div>
</template>
