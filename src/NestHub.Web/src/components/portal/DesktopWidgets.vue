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
const syncState = ref<'idle' | 'saving' | 'saved' | 'error'>('idle')

let saveTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0
let saveSeq = 0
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
  if (!props.synced) {
    const local = readLocal()
    noteContent.value = local.noteContent
    todos.value = local.todos
    syncState.value = 'idle'
    return
  }
  loading.value = true
  try {
    const data = await getPortalWidgets()
    if (disposed || seq !== loadSeq) return
    noteContent.value = data.noteContent ?? ''
    todos.value = Array.isArray(data.todos) ? data.todos : []
    syncState.value = 'saved'
  } catch {
    if (disposed || seq !== loadSeq) return
    syncState.value = 'error'
  } finally {
    if (!disposed && seq === loadSeq) loading.value = false
  }
}

function scheduleSave() {
  if (saveTimer) clearTimeout(saveTimer)
  const snapshotNote = noteContent.value
  const snapshotTodos = todos.value.map((item) => ({ ...item }))

  if (!props.synced) {
    writeLocal(snapshotNote, snapshotTodos)
    syncState.value = 'saved'
    return
  }

  syncState.value = 'saving'
  saveTimer = setTimeout(async () => {
    saveTimer = null
    const seq = ++saveSeq
    try {
      await updatePortalWidgets({ noteContent: snapshotNote, todos: snapshotTodos })
      if (!disposed && seq === saveSeq) syncState.value = 'saved'
    } catch {
      if (!disposed && seq === saveSeq) syncState.value = 'error'
    }
  }, 700)
}

function toggleExpanded() {
  expanded.value = !expanded.value
  writeOpen(expanded.value)
}

function addTodo() {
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
  item.done = !item.done
  scheduleSave()
}

function removeTodo(id: string) {
  todos.value = todos.value.filter((item) => item.id !== id)
  scheduleSave()
}

function clearCompleted() {
  if (!doneCount.value) return
  todos.value = todos.value.filter((item) => !item.done)
  scheduleSave()
}

watch(
  () => [props.synced, props.tenantId],
  () => {
    if (saveTimer) {
      clearTimeout(saveTimer)
      saveTimer = null
    }
    void loadWidgets()
  },
)

onMounted(() => {
  void loadWidgets()
})

onBeforeUnmount(() => {
  disposed = true
  if (saveTimer) clearTimeout(saveTimer)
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
            <template v-else-if="syncState === 'error'">同步失败</template>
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
                placeholder="输入待办事项，按回车添加…"
                aria-label="新增待办事项"
              />
              <button type="submit" class="dw-todo-add" :disabled="!newTodoText.trim()">添加</button>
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
  border: 1px solid var(--portal-border, rgba(255, 255, 255, 0.22));
  background: var(--portal-card-bg, rgba(255, 255, 255, 0.14));
  color: var(--portal-text, inherit);
  font-size: 12.5px;
  line-height: 1.2;
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  cursor: pointer;
  transition: transform 0.16s ease, background-color 0.16s ease, border-color 0.16s ease;
}

.dw-pill:hover {
  transform: translateY(-1px);
  border-color: var(--portal-accent, rgba(255, 255, 255, 0.45));
}

.dw-pill__dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--portal-accent, #38bdf8);
}

.dw-pill__label {
  font-weight: 500;
}

.dw-pill__badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--portal-accent-soft, rgba(56, 189, 248, 0.2));
  color: var(--portal-accent, inherit);
  font-size: 11px;
  font-weight: 600;
}

.dw-pill__preview {
  max-width: 180px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  opacity: 0.72;
  font-size: 11.5px;
}

.dw-pill__chevron {
  opacity: 0.7;
  font-size: 11px;
}

.dw-panel {
  width: 100%;
  margin-top: 10px;
  border-radius: 18px;
  border: 1px solid var(--portal-border, rgba(255, 255, 255, 0.18));
  background: var(--portal-card-bg, rgba(18, 22, 34, 0.62));
  color: var(--portal-text, inherit);
  backdrop-filter: blur(18px);
  -webkit-backdrop-filter: blur(18px);
  box-shadow: 0 18px 40px -24px rgba(0, 0, 0, 0.45);
  overflow: hidden;
  text-align: left;
}

.dw-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 14px;
  border-bottom: 1px solid var(--portal-border, rgba(255, 255, 255, 0.12));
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
  color: inherit;
  font-size: 12px;
  opacity: 0.72;
  cursor: pointer;
}

.dw-tab.is-active {
  opacity: 1;
  font-weight: 600;
  background: var(--portal-accent-soft, rgba(56, 189, 248, 0.2));
  border-color: var(--portal-accent, rgba(56, 189, 248, 0.45));
}

.dw-status {
  margin-left: auto;
  font-size: 11.5px;
  opacity: 0.68;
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
  opacity: 0.85;
}

.dw-counter {
  font-weight: 400;
  font-size: 11px;
  opacity: 0.65;
  font-variant-numeric: tabular-nums;
}

.dw-clear-btn {
  border: none;
  background: transparent;
  color: var(--portal-accent, inherit);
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
  border: 1px solid var(--portal-border, rgba(255, 255, 255, 0.18));
  background: rgba(127, 127, 127, 0.08);
  color: inherit;
  font-size: 12.5px;
  outline: none;
}

.dw-todo-input:focus {
  border-color: var(--portal-accent, #38bdf8);
}

.dw-todo-add {
  height: 32px;
  padding: 0 11px;
  border-radius: 10px;
  border: 1px solid var(--portal-accent, rgba(56, 189, 248, 0.5));
  background: var(--portal-accent-soft, rgba(56, 189, 248, 0.2));
  color: inherit;
  font-size: 12px;
  font-weight: 500;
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
  background: rgba(127, 127, 127, 0.07);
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
  accent-color: var(--portal-accent, #38bdf8);
  flex-shrink: 0;
}

.dw-todo-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.dw-todo-item.is-done .dw-todo-text {
  text-decoration: line-through;
  opacity: 0.52;
}

.dw-todo-del {
  border: none;
  background: transparent;
  color: inherit;
  opacity: 0.48;
  font-size: 15px;
  line-height: 1;
  padding: 0 4px;
  cursor: pointer;
}

.dw-todo-del:hover {
  opacity: 1;
}

.dw-empty {
  margin: 6px 0 0;
  font-size: 12px;
  opacity: 0.6;
}

.dw-note-area {
  width: 100%;
  min-height: 128px;
  padding: 9px 10px;
  border-radius: 10px;
  border: 1px solid var(--portal-border, rgba(255, 255, 255, 0.18));
  background: rgba(127, 127, 127, 0.08);
  color: inherit;
  font-size: 12.5px;
  line-height: 1.55;
  resize: vertical;
  outline: none;
  font-family: inherit;
}

.dw-note-area:focus {
  border-color: var(--portal-accent, #38bdf8);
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
