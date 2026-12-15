<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getPortalWidgets, updatePortalWidgets } from '@/api/portal'
import type { WidgetTodoItem } from '@/types/models'

const props = defineProps<{
  synced: boolean
  tenantId?: string
}>()

const OPEN_KEY = 'nesthub.desktop-widgets.open'
const LOCAL_KEY = 'nesthub.desktop-widgets.local'

function readOpen(): boolean {
  try {
    return localStorage.getItem(OPEN_KEY) === '1'
  } catch {
    return false
  }
}

function writeOpen(val: boolean) {
  try {
    localStorage.setItem(OPEN_KEY, val ? '1' : '0')
  } catch {
    // ignore storage errors
  }
}

const expanded = ref(readOpen())
const activeTab = ref<'note' | 'todo'>('todo')
const noteContent = ref('')
const todos = ref<WidgetTodoItem[]>([])
const newTodoText = ref('')
const loading = ref(false)
const loaded = ref(false)
const syncState = ref<'idle' | 'saving' | 'saved' | 'load-error' | 'save-error'>('idle')

interface PendingSave {
  ctxVersion: number
  noteContent: string
  todos: WidgetTodoItem[]
}

let saveTimer: ReturnType<typeof setTimeout> | null = null
let contextVersion = 0
let loadSeq = 0
let saveInFlight = false
let pendingSave: PendingSave | null = null
let disposed = false

const remainingCount = computed(() => todos.value.filter((item) => !item.done).length)
const doneCount = computed(() => todos.value.length - remainingCount.value)
const notePreview = computed(() => {
  const first = noteContent.value.trim().split('\n')[0] || ''
  return first.length > 22 ? first.slice(0, 22) + '…' : first
})

function readLocal(): { noteContent: string; todos: WidgetTodoItem[] } {
  try {
    const raw = localStorage.getItem(LOCAL_KEY)
    if (!raw) return { noteContent: '', todos: [] }
    const parsed = JSON.parse(raw)
    return {
      noteContent: typeof parsed?.noteContent === 'string' ? parsed.noteContent : '',
      todos: Array.isArray(parsed?.todos)
        ? parsed.todos
            .filter((t: any) => t && typeof t.id === 'string' && typeof t.text === 'string')
            .map((t: any) => ({ id: t.id, text: t.text, done: Boolean(t.done) }))
        : [],
    }
  } catch {
    return { noteContent: '', todos: [] }
  }
}

function writeLocal(note: string, list: WidgetTodoItem[]) {
  try {
    localStorage.setItem(LOCAL_KEY, JSON.stringify({ noteContent: note, todos: list }))
  } catch {
    // ignore
  }
}

async function loadWidgets() {
  const seq = ++loadSeq
  const ctx = contextVersion
  if (!props.synced) {
    loading.value = false
    const local = readLocal()
    noteContent.value = local.noteContent
    todos.value = local.todos
    loaded.value = true
    syncState.value = 'idle'
    return
  }
  loading.value = true
  loaded.value = false
  try {
    const data = await getPortalWidgets()
    if (disposed || seq !== loadSeq || ctx !== contextVersion) return
    noteContent.value = data.noteContent ?? ''
    todos.value = Array.isArray(data.todos) ? data.todos : []
    loaded.value = true
    syncState.value = 'saved'
  } catch {
    if (disposed || seq !== loadSeq || ctx !== contextVersion) return
    loaded.value = false
    syncState.value = 'load-error'
  } finally {
    if (!disposed && seq === loadSeq && ctx === contextVersion) loading.value = false
  }
}

/**
 * Serialized save queue: guarantees only one PUT /api/portal/widgets runs at a time,
 * coalescing any edits made while a request is in flight so an older snapshot can never
 * overwrite a newer one in the database.
 */
async function drainSaveQueue() {
  if (saveInFlight) return
  while (pendingSave && !disposed) {
    const entry = pendingSave
    pendingSave = null
    if (entry.ctxVersion !== contextVersion || !props.synced || !loaded.value) continue
    saveInFlight = true
    syncState.value = 'saving'
    try {
      await updatePortalWidgets({ noteContent: entry.noteContent, todos: entry.todos })
      if (!disposed && entry.ctxVersion === contextVersion && !pendingSave && !saveTimer) {
        syncState.value = 'saved'
      }
    } catch {
      if (!disposed && entry.ctxVersion === contextVersion) {
        syncState.value = 'save-error'
      }
    } finally {
      saveInFlight = false
    }
  }
}

function retrySave() {
  if (!loaded.value || !props.synced) return
  if (saveTimer) {
    clearTimeout(saveTimer)
    saveTimer = null
  }
  pendingSave = {
    ctxVersion: contextVersion,
    noteContent: noteContent.value,
    todos: todos.value.map((item) => ({ ...item })),
  }
  void drainSaveQueue()
}

function scheduleSave() {
  if (!loaded.value) return
  if (saveTimer) {
    clearTimeout(saveTimer)
    saveTimer = null
  }
  const snapshotNote = noteContent.value
  const snapshotTodos = todos.value.map((item) => ({ ...item }))

  if (!props.synced) {
    writeLocal(snapshotNote, snapshotTodos)
    syncState.value = 'saved'
    return
  }

  const ctx = contextVersion
  syncState.value = 'saving'
  saveTimer = setTimeout(() => {
    saveTimer = null
    if (disposed || ctx !== contextVersion || !loaded.value) return
    pendingSave = { ctxVersion: ctx, noteContent: snapshotNote, todos: snapshotTodos }
    void drainSaveQueue()
  }, 700)
}

function toggleExpanded() {
  expanded.value = !expanded.value
  writeOpen(expanded.value)
}

function addTodo() {
  if (!loaded.value) return
  const text = newTodoText.value.trim()
  if (!text) return
  if (todos.value.length >= 100) return
  const id = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `t-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
  todos.value.unshift({ id, text: text.slice(0, 200), done: false })
  newTodoText.value = ''
  scheduleSave()
}

function toggleTodo(item: WidgetTodoItem) {
  if (!loaded.value) return
  item.done = !item.done
  scheduleSave()
}

function removeTodo(id: string) {
  if (!loaded.value) return
  todos.value = todos.value.filter((item) => item.id !== id)
  scheduleSave()
}

function clearCompleted() {
  if (!loaded.value || !doneCount.value) return
  todos.value = todos.value.filter((item) => !item.done)
  scheduleSave()
}

watch(
  () => [props.synced, props.tenantId],
  () => {
    contextVersion += 1
    loadSeq += 1
    if (saveTimer) {
      clearTimeout(saveTimer)
      saveTimer = null
    }
    pendingSave = null
    loading.value = false
    loaded.value = false
    noteContent.value = ''
    todos.value = []
    newTodoText.value = ''
    syncState.value = 'idle'
    void loadWidgets()
  },
)

onMounted(() => {
  void loadWidgets()
})

onBeforeUnmount(() => {
  disposed = true
  if (saveTimer) {
    clearTimeout(saveTimer)
    saveTimer = null
  }
  pendingSave = null
})
</script>

<template>
  <div class="dw-wrap" :class="{ 'is-expanded': expanded }">
    <button
      type="button"
      class="dw-pill"
      :aria-expanded="expanded"
      aria-controls="desktop-widgets-panel"
      @click="toggleExpanded"
    >
      <span class="dw-pill__dot" aria-hidden="true"></span>
      <span class="dw-pill__label">便签与待办</span>
      <span v-if="remainingCount > 0" class="dw-pill__badge">{{ remainingCount }} 项待办</span>
      <span v-else-if="notePreview" class="dw-pill__preview">{{ notePreview }}</span>
      <span class="dw-pill__chevron" aria-hidden="true">{{ expanded ? '▴' : '▾' }}</span>
    </button>

    <transition name="dw-fade">
      <section
        v-if="expanded"
        id="desktop-widgets-panel"
        class="dw-panel"
        aria-label="桌面便签与待办小组件"
      >
        <header class="dw-panel__head">
          <div class="dw-tabs" role="tablist">
            <button
              type="button"
              role="tab"
              class="dw-tab"
              :class="{ 'is-active': activeTab === 'todo' }"
              :aria-selected="activeTab === 'todo'"
              @click="activeTab = 'todo'"
            >
              待办 ({{ remainingCount }})
            </button>
            <button
              type="button"
              role="tab"
              class="dw-tab"
              :class="{ 'is-active': activeTab === 'note' }"
              :aria-selected="activeTab === 'note'"
              @click="activeTab = 'note'"
            >
              速记便签
            </button>
          </div>
          <span class="dw-status">
            <template v-if="loading">加载中…</template>
            <template v-else-if="syncState === 'saving'">保存中…</template>
            <template v-else-if="syncState === 'load-error'">
              <button type="button" class="dw-clear-btn" @click="loadWidgets">加载失败，点此重试</button>
            </template>
            <template v-else-if="syncState === 'save-error'">
              <button type="button" class="dw-clear-btn" @click="retrySave">保存失败，点此重试</button>
            </template>
            <template v-else-if="synced">多设备云同步</template>
            <template v-else>仅本地保存</template>
          </span>
        </header>

        <div class="dw-grid">
          <!-- Todo column -->
          <div class="dw-col" :class="{ 'is-mobile-hidden': activeTab !== 'todo' }">
            <div class="dw-col__title">
              <span>今日待办</span>
              <button
                v-if="doneCount > 0"
                type="button"
                class="dw-clear-btn"
                @click="clearCompleted"
              >
                清除已完成 ({{ doneCount }})
              </button>
            </div>
            <form class="dw-todo-form" @submit.prevent="addTodo">
              <input
                v-model="newTodoText"
                type="text"
                class="dw-todo-input"
                maxlength="200"
                :disabled="!loaded"
                placeholder="输入待办事项，按回车添加…"
                aria-label="新增待办事项"
              />
              <button type="submit" class="dw-todo-add" :disabled="!loaded || !newTodoText.trim()">添加</button>
            </form>
            <ul v-if="todos.length" class="dw-todo-list">
              <li v-for="item in todos" :key="item.id" class="dw-todo-item" :class="{ 'is-done': item.done }">
                <label class="dw-todo-check">
                  <input type="checkbox" :checked="item.done" @change="toggleTodo(item)" />
                  <span class="dw-todo-text">{{ item.text }}</span>
                </label>
                <button
                  type="button"
                  class="dw-todo-del"
                  aria-label="删除待办"
                  title="删除"
                  @click="removeTodo(item.id)"
                >×</button>
              </li>
            </ul>
            <p v-else class="dw-empty">暂无待办事项，轻松一下吧。</p>
          </div>

          <!-- Quick Note column -->
          <div class="dw-col" :class="{ 'is-mobile-hidden': activeTab !== 'note' }">
            <div class="dw-col__title">
              <span>速记便签</span>
              <span class="dw-counter">{{ noteContent.length }} / 16000</span>
            </div>
            <textarea
              v-model="noteContent"
              class="dw-note-area"
              rows="5"
              maxlength="16000"
              :disabled="!loaded"
              placeholder="随手记录灵感、命令片段、临时链接…"
              aria-label="速记便签"
              @input="scheduleSave"
            />
          </div>
        </div>
      </section>
    </transition>
  </div>
</template>

<style scoped>
.dw-wrap {
  width: 100%;
  max-width: 720px;
  margin: 14px auto 0;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.dw-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid var(--nh-glass-border, var(--nh-border));
  background: var(--nh-glass-bg, var(--nh-surface-raised));
  box-shadow: var(--nh-glass-highlight, none);
  color: var(--nh-text);
  font-size: 12.5px;
  line-height: 1.2;
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  cursor: pointer;
  transition: transform 0.16s ease, background-color 0.16s ease, border-color 0.16s ease;
}

.dw-pill:hover {
  transform: translateY(-1px);
  border-color: color-mix(in srgb, var(--nh-accent-ink, var(--nh-accent)) 45%, var(--nh-glass-border, var(--nh-border)));
}

.dw-pill__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--nh-accent);
}

.dw-pill__label {
  font-weight: 500;
}

.dw-pill__badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--nh-accent-soft, color-mix(in srgb, var(--nh-accent) 16%, transparent));
  color: var(--nh-accent-ink, var(--nh-accent));
  font-size: 11px;
  font-weight: 600;
}

.dw-pill__preview {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--nh-text-muted);
  font-size: 11.5px;
}

.dw-pill__chevron {
  color: var(--nh-text-muted);
  font-size: 11px;
}

.dw-panel {
  width: 100%;
  margin-top: 10px;
  border-radius: 18px;
  border: 1px solid var(--nh-glass-border, var(--nh-border));
  background: var(--nh-glass-bg, var(--nh-surface-raised));
  color: var(--nh-text);
  backdrop-filter: blur(20px);
  -webkit-backdrop-filter: blur(20px);
  box-shadow: var(--nh-glass-highlight, none), 0 18px 40px -24px rgba(0, 0, 0, 0.35);
  overflow: hidden;
  text-align: left;
}

.dw-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--nh-glass-border, var(--nh-border));
}

.dw-tabs {
  display: inline-flex;
  gap: 6px;
}

.dw-tab {
  display: none;
  padding: 4px 10px;
  border-radius: 999px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--nh-text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.dw-tab.is-active {
  color: var(--nh-accent-ink, var(--nh-accent));
  font-weight: 600;
  background: var(--nh-accent-soft, color-mix(in srgb, var(--nh-accent) 16%, transparent));
  border-color: color-mix(in srgb, var(--nh-accent) 45%, transparent);
}

.dw-status {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--nh-text-muted);
}

.dw-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
  padding: 12px 14px 14px;
}

.dw-col {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.dw-col__title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
  color: var(--nh-text-secondary);
}

.dw-counter {
  font-weight: 400;
  font-size: 11px;
  color: var(--nh-text-muted);
  font-variant-numeric: tabular-nums;
}

.dw-clear-btn {
  border: none;
  background: transparent;
  color: var(--nh-accent-ink, var(--nh-accent));
  font-size: 11.5px;
  cursor: pointer;
  padding: 0;
}

.dw-clear-btn:hover {
  text-decoration: underline;
}

.dw-todo-form {
  display: flex;
  gap: 6px;
}

.dw-todo-input {
  flex: 1;
  min-width: 0;
  height: 32px;
  padding: 0 10px;
  border-radius: 10px;
  border: 1px solid var(--nh-border);
  background: color-mix(in srgb, var(--nh-surface-raised) 70%, transparent);
  color: var(--nh-text);
  font-size: 12.5px;
  outline: none;
}

.dw-todo-input:focus {
  border-color: var(--nh-accent);
}

.dw-todo-add {
  height: 32px;
  padding: 0 11px;
  border-radius: 10px;
  border: 1px solid color-mix(in srgb, var(--nh-accent) 45%, transparent);
  background: var(--nh-accent-soft, color-mix(in srgb, var(--nh-accent) 16%, transparent));
  color: var(--nh-accent-ink, var(--nh-accent));
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.dw-todo-add:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.dw-todo-list {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: 146px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.dw-todo-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 9px;
  background: color-mix(in srgb, var(--nh-surface-raised) 55%, transparent);
  font-size: 12.5px;
}

.dw-todo-check {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex: 1;
  cursor: pointer;
}

.dw-todo-check input {
  accent-color: var(--nh-accent);
  flex-shrink: 0;
}

.dw-todo-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dw-todo-item.is-done .dw-todo-text {
  text-decoration: line-through;
  color: var(--nh-text-muted);
}

.dw-todo-del {
  border: none;
  background: transparent;
  color: var(--nh-text-muted);
  font-size: 15px;
  line-height: 1;
  padding: 0 4px;
  cursor: pointer;
}

.dw-todo-del:hover {
  color: var(--nh-text);
}

.dw-empty {
  margin: 6px 0 0;
  font-size: 12px;
  color: var(--nh-text-muted);
}

.dw-note-area {
  width: 100%;
  min-height: 128px;
  padding: 9px 10px;
  border-radius: 10px;
  border: 1px solid var(--nh-border);
  background: color-mix(in srgb, var(--nh-surface-raised) 70%, transparent);
  color: var(--nh-text);
  font-size: 12.5px;
  line-height: 1.55;
  resize: vertical;
  outline: none;
  font-family: inherit;
}

.dw-note-area:focus {
  border-color: var(--nh-accent);
}

.dw-fade-enter-active,
.dw-fade-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}

.dw-fade-enter-from,
.dw-fade-leave-to {
  opacity: 0;
  transform: translateY(-6px);
}

@media (max-width: 680px) {
  .dw-tab {
    display: inline-flex;
  }
  .dw-grid {
    grid-template-columns: 1fr;
  }
  .dw-col.is-mobile-hidden {
    display: none;
  }
}
</style>
