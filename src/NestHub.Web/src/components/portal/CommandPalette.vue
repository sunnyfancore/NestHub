<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import ConfiguredIcon from '@/components/icons/ConfiguredIcon.vue'
import UiIcon, { type UiIconName } from '@/components/icons/UiIcon.vue'
import PortalSiteIcon from '@/components/portal/PortalSiteIcon.vue'
import { buildSearchKey, domainOf, rankIndexedLinks, scoreFields, type IndexedLink, type WeightedKey } from '@/lib/pinyin'
import type { PortalLink } from '@/types/models'

/** 命令面板中可执行的门户命令。 */
export interface PaletteCommand {
  id: string
  label: string
  /** 右侧辅助说明，例如当前状态或快捷键。 */
  hint?: string
  icon?: UiIconName
  /** 额外检索词（同义词、英文名等）。 */
  keywords?: string
  /** 空查询时是否作为「快捷操作」展示。 */
  quick?: boolean
  run: () => void
}

/** 面板检索的书签条目，categoryPath 为「一级 / 二级」形式的分类路径。 */
export interface PaletteLinkEntry {
  link: PortalLink
  categoryId: string
  categoryPath: string
}

const props = defineProps<{
  modelValue: boolean
  /** 由门户预构建的书签检索索引（与主搜索框共用）。 */
  index: IndexedLink<PaletteLinkEntry>[]
  commands: PaletteCommand[]
  searchEngineLabel: string
  /** 返回链接当前生效通道，仅对含备链的链接展示徽标。 */
  channelOf?: (link: PortalLink) => 'primary' | 'standby'
  /** 空查询时 Alt+数字 快捷键对应的书签 ID 顺序。 */
  hotkeyIds?: string[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  open: [link: PortalLink, standby: boolean]
  copy: [link: PortalLink]
  search: [keyword: string]
}>()

type Item =
  | { kind: 'link'; id: string; entry: PaletteLinkEntry }
  | { kind: 'command'; id: string; command: PaletteCommand }
  | { kind: 'tag'; id: string; tag: string; count: number }
  | { kind: 'category'; id: string; name: string; count: number }

type Group = { title: string; items: Item[] }

const MAX_RESULTS = 40
const dialogRef = ref<HTMLDialogElement | null>(null)
const inputRef = ref<HTMLInputElement | null>(null)
const listRef = ref<HTMLElement | null>(null)
const query = ref('')
const activeIndex = ref(0)

const commandIndex = computed(() =>
  props.commands.map((command) => ({
    command,
    fields: [
      { key: buildSearchKey(command.label), weight: 1 },
      { key: buildSearchKey(command.keywords), weight: 0.7 },
    ] as WeightedKey[],
  })),
)

const allTags = computed(() => {
  const counts = new Map<string, number>()
  for (const item of props.index) {
    for (const tag of item.tags) counts.set(tag, (counts.get(tag) || 0) + 1)
  }
  return [...counts.entries()].map(([tag, count]) => ({ tag, count, key: buildSearchKey(tag) }))
})

const allCategories = computed(() => {
  const counts = new Map<string, number>()
  for (const { value } of props.index) counts.set(value.categoryPath, (counts.get(value.categoryPath) || 0) + 1)
  return [...counts.entries()].map(([name, count]) => ({ name, count, key: buildSearchKey(name) }))
})

type IndexEntry = IndexedLink<PaletteLinkEntry>

function toItem(entry: IndexEntry): Item {
  return { kind: 'link', id: 'link-' + entry.value.link.id, entry: entry.value }
}

function rankLinks(text: string, pool: IndexEntry[] = props.index) {
  return rankIndexedLinks(text, pool, MAX_RESULTS).map(toItem)
}

const mode = computed<'default' | 'command' | 'tag' | 'category'>(() => {
  const first = query.value.trimStart()[0]
  if (first === '>') return 'command'
  if (first === '#') return 'tag'
  if (first === '@') return 'category'
  return 'default'
})

/** 去除前缀符号后的检索词。 */
const keyword = computed(() => {
  const trimmed = query.value.trimStart()
  return (mode.value === 'default' ? trimmed : trimmed.slice(1)).trim()
})

/**
 * 解析 `#标签 关键词` / `@分类 关键词`：输入以某个已知标签/分类名加空格开头时进入该范围检索，
 * 否则展示候选。分类路径本身含空格（如「一级 / 二级」），因此按最长已知名称前缀匹配。
 */
const scoped = computed(() => {
  if (mode.value !== 'tag' && mode.value !== 'category') return null
  const body = query.value.trimStart().slice(1)
  const names = mode.value === 'tag' ? allTags.value.map((item) => item.tag) : allCategories.value.map((item) => item.name)
  let scope = ''
  for (const name of names) {
    if (name.length > scope.length && body.startsWith(name + ' ')) scope = name
  }
  return scope ? { scope, rest: body.slice(scope.length + 1).trim() } : null
})

function linksIn(pool: IndexEntry[], rest: string) {
  if (rest) return rankLinks(rest, pool)
  return [...pool]
    .sort((left, right) => right.heat - left.heat || Number(right.pinned) - Number(left.pinned))
    .slice(0, MAX_RESULTS)
    .map(toItem)
}

const groups = computed<Group[]>(() => {
  const text = keyword.value
  if (mode.value === 'command') {
    const commands = text
      ? commandIndex.value
        .map((item) => ({ item, score: scoreFields(text, item.fields) }))
        .filter(({ score }) => score > 0)
        .sort((left, right) => right.score - left.score)
        .map(({ item }) => item.command)
      : props.commands
    return [{ title: '门户命令', items: commands.map((command) => ({ kind: 'command', id: 'cmd-' + command.id, command })) }]
  }

  if (mode.value === 'tag' || mode.value === 'category') {
    const isTag = mode.value === 'tag'
    const scope = scoped.value
    if (scope) {
      const pool = props.index.filter((item) =>
        isTag ? item.tags.includes(scope.scope) : item.value.categoryPath === scope.scope,
      )
      return [{ title: `${isTag ? '#' : '@'}${scope.scope}`, items: linksIn(pool, scope.rest) }]
    }
    const source = isTag ? allTags.value.map((item) => ({ name: item.tag, count: item.count, key: item.key }))
      : allCategories.value
    const matched = text
      ? source
        .map((item) => ({ item, score: scoreFields(text, [{ key: item.key, weight: 1 }]) }))
        .filter(({ score }) => score > 0)
        .sort((left, right) => right.score - left.score || right.item.count - left.item.count)
        .map(({ item }) => item)
      : [...source].sort((left, right) => right.count - left.count)
    const items: Item[] = matched.slice(0, MAX_RESULTS).map((item) => isTag
      ? { kind: 'tag', id: 'tag-' + item.name, tag: item.name, count: item.count }
      : { kind: 'category', id: 'cat-' + item.name, name: item.name, count: item.count })
    return [{ title: isTag ? '按标签筛选' : '按分类筛选', items }]
  }

  if (!text) {
    const recent = props.index
      .filter((item) => item.heat > 0)
      .sort((left, right) => right.heat - left.heat)
    const fallback = recent.length ? recent : props.index.filter((item) => item.pinned)
    const links = fallback.slice(0, 8).map(toItem)
    const quick: Item[] = props.commands.filter((command) => command.quick)
      .map((command) => ({ kind: 'command', id: 'cmd-' + command.id, command }))
    return [
      { title: recent.length ? '最近常用' : '置顶书签', items: links },
      { title: '快捷操作', items: quick },
    ].filter((group) => group.items.length)
  }

  return [{ title: '书签', items: rankLinks(text) }]
})

const flatItems = computed(() => groups.value.flatMap((group) => group.items))
const activeItem = computed(() => flatItems.value[activeIndex.value])
const showHotkeys = computed(() => mode.value === 'default' && !keyword.value)

watch(query, () => {
  activeIndex.value = 0
  scrollActiveIntoView()
})

function itemIndex(item: Item) {
  return flatItems.value.indexOf(item)
}

function hotkeyLabel(link: PortalLink) {
  const position = props.hotkeyIds?.indexOf(link.id) ?? -1
  return position >= 0 && position < 9 ? `Alt ${position + 1}` : ''
}

function scrollActiveIntoView() {
  void nextTick(() => {
    listRef.value?.querySelector<HTMLElement>('.nh-palette__item.is-active')?.scrollIntoView({ block: 'nearest' })
  })
}

function move(delta: number) {
  const total = flatItems.value.length
  if (!total) return
  activeIndex.value = (activeIndex.value + delta + total) % total
  scrollActiveIntoView()
}

function close() {
  emit('update:modelValue', false)
}

function execute(item: Item | undefined, options: { standby?: boolean; copy?: boolean } = {}) {
  if (!item) {
    if (keyword.value && mode.value === 'default') {
      emit('search', keyword.value)
      close()
    }
    return
  }
  if (item.kind === 'link') {
    if (options.copy) emit('copy', item.entry.link)
    else emit('open', item.entry.link, Boolean(options.standby))
    close()
  } else if (item.kind === 'command') {
    close()
    item.command.run()
  } else if (item.kind === 'tag') {
    query.value = `#${item.tag} `
    inputRef.value?.focus()
  } else {
    query.value = `@${item.name} `
    inputRef.value?.focus()
  }
}

function handleKeydown(event: KeyboardEvent) {
  if (event.isComposing || event.keyCode === 229) return
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    close()
  } else if (event.key === 'ArrowDown') {
    event.preventDefault()
    move(1)
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    move(-1)
  } else if (event.key === 'Home' && event.ctrlKey) {
    event.preventDefault()
    activeIndex.value = 0
    scrollActiveIntoView()
  } else if (event.key === 'End' && event.ctrlKey) {
    event.preventDefault()
    activeIndex.value = Math.max(0, flatItems.value.length - 1)
    scrollActiveIntoView()
  } else if (event.key === 'Enter') {
    event.preventDefault()
    execute(activeItem.value, { standby: event.shiftKey, copy: event.ctrlKey || event.metaKey })
  } else if (event.key === 'Tab') {
    event.preventDefault()
    const text = mode.value === 'default' ? keyword.value : ''
    if (text) {
      emit('search', text)
      close()
    }
  }
}

function syncOpen() {
  const dialog = dialogRef.value
  if (!dialog) return
  if (props.modelValue && !dialog.open) {
    query.value = ''
    activeIndex.value = 0
    dialog.showModal()
    void nextTick(() => inputRef.value?.focus())
  } else if (!props.modelValue && dialog.open) {
    dialog.close()
  }
}

/** 外部可预置查询（例如从命令入口直接进入 `>` 模式）。 */
function setQuery(value: string) {
  query.value = value
  void nextTick(() => inputRef.value?.focus())
}

defineExpose({ setQuery })

watch(() => props.modelValue, syncOpen, { flush: 'post' })
onMounted(syncOpen)
onBeforeUnmount(() => dialogRef.value?.close())

const placeholder = computed(() => {
  if (mode.value === 'command') return '输入命令名称…'
  if (mode.value === 'tag') return '输入标签名称…'
  if (mode.value === 'category') return '输入分类名称…'
  return '搜索书签（支持拼音首字母），> 命令  # 标签  @ 分类'
})
</script>

<template>
  <Teleport to="body">
    <dialog
      ref="dialogRef"
      class="nh-palette"
      aria-label="命令面板"
      @cancel.prevent="close"
      @close="modelValue && close()"
      @keydown.esc.stop
      @click.self="close"
    >
      <div class="nh-palette__panel">
        <div class="nh-palette__search">
          <UiIcon name="search" :size="17" class="nh-palette__search-icon" />
          <input
            ref="inputRef"
            v-model="query"
            class="nh-palette__input"
            type="text"
            role="combobox"
            aria-autocomplete="list"
            aria-controls="nh-palette-listbox"
            :aria-expanded="flatItems.length > 0"
            :aria-activedescendant="activeItem ? 'nh-palette-' + activeIndex : undefined"
            aria-label="搜索书签或输入命令"
            autocomplete="off"
            spellcheck="false"
            :placeholder="placeholder"
            @keydown="handleKeydown"
          />
          <kbd class="nh-palette__kbd" aria-hidden="true">Esc</kbd>
        </div>

        <div id="nh-palette-listbox" ref="listRef" class="nh-palette__list" role="listbox" aria-label="搜索结果">
          <template v-for="group in groups" :key="group.title">
            <div v-if="group.items.length" class="nh-palette__group" role="presentation">{{ group.title }}</div>
            <div
              v-for="item in group.items"
              :id="'nh-palette-' + itemIndex(item)"
              :key="item.id"
              class="nh-palette__item"
              :class="{ 'is-active': itemIndex(item) === activeIndex }"
              role="option"
              :aria-selected="itemIndex(item) === activeIndex"
              @mousemove="activeIndex = itemIndex(item)"
              @mousedown.prevent
              @click="execute(item, { standby: $event.shiftKey, copy: $event.ctrlKey || $event.metaKey })"
            >
              <template v-if="item.kind === 'link'">
                <span class="nh-palette__icon">
                  <ConfiguredIcon v-if="item.entry.link.fontIcon" :icon="item.entry.link.fontIcon" fallback="link" />
                  <PortalSiteIcon v-else :url="item.entry.link.url" :icon-url="item.entry.link.iconUrl" :title="item.entry.link.title" />
                </span>
                <span class="nh-palette__copy">
                  <strong>{{ item.entry.link.title }}</strong>
                  <small>{{ domainOf(item.entry.link.url) }} · {{ item.entry.categoryPath }}</small>
                </span>
                <span
                  v-if="item.entry.link.standbyUrl && channelOf"
                  class="nh-palette__badge"
                  :class="{ 'is-standby': channelOf(item.entry.link) === 'standby' }"
                  :title="channelOf(item.entry.link) === 'standby' ? '当前使用备用地址' : '当前使用主地址'"
                >{{ channelOf(item.entry.link) === 'standby' ? '备' : '主' }}</span>
                <kbd v-if="showHotkeys && hotkeyLabel(item.entry.link)" class="nh-palette__kbd">{{ hotkeyLabel(item.entry.link) }}</kbd>
              </template>
              <template v-else-if="item.kind === 'command'">
                <span class="nh-palette__icon nh-palette__icon--command">
                  <UiIcon :name="item.command.icon || 'angle-right'" :size="15" />
                </span>
                <span class="nh-palette__copy"><strong>{{ item.command.label }}</strong></span>
                <span v-if="item.command.hint" class="nh-palette__hint">{{ item.command.hint }}</span>
              </template>
              <template v-else>
                <span class="nh-palette__icon nh-palette__icon--command" aria-hidden="true">{{ item.kind === 'tag' ? '#' : '@' }}</span>
                <span class="nh-palette__copy"><strong>{{ item.kind === 'tag' ? item.tag : item.name }}</strong></span>
                <span class="nh-palette__hint">{{ item.count }} 个书签</span>
              </template>
            </div>
          </template>

          <div v-if="!flatItems.length" class="nh-palette__empty" role="presentation">
            <template v-if="keyword && mode === 'default'">
              未找到匹配书签，按 <kbd>Enter</kbd> 或 <kbd>Tab</kbd> 使用 {{ searchEngineLabel }} 搜索「{{ keyword }}」
            </template>
            <template v-else>没有匹配的结果</template>
          </div>
        </div>

        <footer class="nh-palette__footer" aria-hidden="true">
          <span><kbd>↑</kbd><kbd>↓</kbd> 选择</span>
          <span><kbd>Enter</kbd> 打开</span>
          <span class="nh-palette__footer-optional"><kbd>Shift</kbd>+<kbd>Enter</kbd> 备用链</span>
          <span class="nh-palette__footer-optional"><kbd>Ctrl</kbd>+<kbd>Enter</kbd> 复制</span>
          <span><kbd>Tab</kbd> {{ searchEngineLabel }}</span>
        </footer>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
.nh-palette {
  width: min(640px, calc(100vw - 24px));
  max-width: none;
  max-height: min(560px, calc(100dvh - 24px));
  margin: max(12px, 12vh) auto auto;
  padding: 0;
  overflow: hidden;
  border: 1px solid var(--nh-border, rgb(15 23 42 / 12%));
  border-radius: var(--nh-radius-xl, 18px);
  background: var(--nh-surface-raised, #fff);
  color: var(--nh-text, #182333);
  box-shadow: var(--nh-shadow-3, 0 24px 60px rgb(0 0 0 / 24%));
}

.nh-palette::backdrop {
  background: var(--nh-overlay, rgb(8 15 30 / 48%));
  backdrop-filter: blur(3px);
}

.nh-palette[open] {
  animation: nh-palette-in var(--nh-dur-base, 180ms) var(--nh-ease-out, ease-out);
}

@keyframes nh-palette-in {
  from { opacity: 0; transform: translateY(-8px) scale(0.985); }
}

@media (prefers-reduced-motion: reduce) {
  .nh-palette[open] { animation: none; }
}

.nh-palette__panel {
  display: flex;
  flex-direction: column;
  max-height: inherit;
}

.nh-palette__search {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 12px 14px;
  border-bottom: 1px solid var(--nh-border, rgb(15 23 42 / 12%));
}

.nh-palette__search-icon {
  flex-shrink: 0;
  color: var(--nh-accent-ink, currentColor);
}

.nh-palette__input {
  flex: 1;
  min-width: 0;
  height: 36px;
  border: 0;
  outline: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 15.5px;
}

.nh-palette__input::placeholder {
  color: var(--nh-text-muted, #6b7280);
  opacity: 1;
}

.nh-palette__list {
  flex: 1;
  min-height: 0;
  padding: 6px;
  overflow-y: auto;
  overscroll-behavior: contain;
}

.nh-palette__group {
  padding: 10px 10px 4px;
  color: var(--nh-text-muted, #6b7280);
  font-size: 11.5px;
  font-weight: 600;
  letter-spacing: 0.04em;
}

.nh-palette__item {
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 44px;
  padding: 6px 10px;
  border-radius: var(--nh-radius-md, 10px);
  cursor: pointer;
}

.nh-palette__item.is-active {
  background: var(--nh-accent-soft, rgb(59 130 246 / 12%));
  box-shadow: inset 2px 0 0 var(--nh-accent, #3b82f6);
}

.nh-palette__icon {
  display: inline-grid;
  flex-shrink: 0;
  place-items: center;
  width: 30px;
  height: 30px;
  overflow: hidden;
  border-radius: var(--nh-radius-sm, 8px);
  background: var(--nh-surface-sunken, rgb(15 23 42 / 5%));
  font-size: 15px;
}

.nh-palette__icon :deep(img) {
  width: 20px;
  height: 20px;
  object-fit: contain;
}

.nh-palette__icon--command {
  color: var(--nh-accent-ink, currentColor);
  font-weight: 700;
}

.nh-palette__copy {
  display: grid;
  flex: 1;
  min-width: 0;
  gap: 1px;
}

.nh-palette__copy strong,
.nh-palette__copy small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nh-palette__copy strong {
  font-size: 14px;
  font-weight: 600;
}

.nh-palette__item.is-active .nh-palette__copy strong {
  color: var(--nh-accent-ink, inherit);
}

.nh-palette__copy small {
  color: var(--nh-text-muted, #6b7280);
  font-size: 12px;
}

.nh-palette__hint {
  flex-shrink: 0;
  max-width: 40%;
  overflow: hidden;
  color: var(--nh-text-muted, #6b7280);
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nh-palette__badge {
  flex-shrink: 0;
  min-width: 20px;
  padding: 0 5px;
  border: 1px solid color-mix(in srgb, var(--nh-accent-ink, #2563eb) 35%, transparent);
  border-radius: var(--nh-radius-pill, 999px);
  color: var(--nh-accent-ink, #2563eb);
  font-size: 11px;
  font-weight: 700;
  line-height: 18px;
  text-align: center;
}

.nh-palette__badge.is-standby {
  border-color: color-mix(in srgb, var(--nh-warning, #d97706) 45%, transparent);
  color: var(--nh-warning, #b45309);
}

kbd,
.nh-palette__kbd {
  display: inline-block;
  min-width: 18px;
  padding: 0 5px;
  border: 1px solid var(--nh-border, rgb(15 23 42 / 12%));
  border-bottom-width: 2px;
  border-radius: 5px;
  background: var(--nh-surface, transparent);
  color: var(--nh-text-secondary, inherit);
  font: 600 11px/17px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  text-align: center;
  white-space: nowrap;
}

.nh-palette__kbd {
  flex-shrink: 0;
}

.nh-palette__empty {
  padding: 28px 16px;
  color: var(--nh-text-muted, #6b7280);
  font-size: 13px;
  line-height: 1.9;
  text-align: center;
}

.nh-palette__footer {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  padding: 9px 14px;
  border-top: 1px solid var(--nh-border, rgb(15 23 42 / 12%));
  background: var(--nh-surface-sunken, transparent);
  color: var(--nh-text-muted, #6b7280);
  font-size: 11.5px;
}

.nh-palette__footer span {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

@media (max-width: 599px) {
  .nh-palette {
    margin-top: max(8px, env(safe-area-inset-top, 0px));
    max-height: min(560px, calc(100dvh - 16px));
  }

  .nh-palette__footer-optional,
  .nh-palette__search .nh-palette__kbd {
    display: none;
  }

  .nh-palette__input {
    font-size: 16px;
  }
}
</style>
