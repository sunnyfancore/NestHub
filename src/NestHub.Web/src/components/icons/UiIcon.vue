<script lang="ts">
const folder = 'M3 20a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1h6l3 3h9a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1Z'
const circle = 'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0Z'
const paths = {
  times: 'M6 6l12 12M6 18 18 6',
  bars: 'M3 5h18M3 12h18M3 19h18',
  folder,
  'folder-open': 'M2 19V5a1 1 0 0 1 1-1h6l3 3h8v2M2 20l3-9h17l-3 9Z',
  'folder-add': folder + 'M9 13h6M12 10v6',
  'angle-right': 'M9 5l7 7-7 7',
  'angle-down': 'M5 9l7 7 7-7',
  'angle-double-left': 'M12 6l-6 6 6 6M19 6l-6 6 6 6',
  'angle-double-right': 'M5 6l6 6-6 6M12 6l6 6-6 6',
  'caret-down': 'M5 9h14l-7 7Z',
  'caret-up': 'M5 15h14l-7-7Z',
  search: 'M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0ZM15 15l6 6',
  link: 'M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2M14 11a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l2-2',
  'ellipsis-h': 'M4 12h.01M12 12h.01M20 12h.01',
  sun: 'M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0ZM12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5 19 19M5 19l1.5-1.5M17.5 6.5 19 5',
  moon: 'M21 14A9 9 0 0 1 10 3a9 9 0 1 0 11 11Z',
  user: 'M16 7a4 4 0 1 1-8 0 4 4 0 1 1 8 0ZM4 21v-1a6 6 0 0 1 6-6h4a6 6 0 0 1 6 6v1',
  globe: circle + 'M2 12h20M12 2c-5 5-5 15 0 20 5-5 5-15 0-20Z',
  refresh: 'M3 10a9 9 0 0 1 15-5l3 3m0-5v5h-5M21 14a9 9 0 0 1-15 5l-3-3m0 5v-5h5',
  setting: 'M10 2h4l.6 2.6 2.6 1.5 2.5-.8 2 3.4-2 1.9v2.8l2 1.9-2 3.4-2.5-.8-2.6 1.5L14 22h-4l-.6-2.6-2.6-1.5-2.5.8-2-3.4 2-1.9v-2.8l-2-1.9 2-3.4 2.5.8 2.6-1.5ZM15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z',
  logout: 'M10 3H4v18h6M9 12h12m-5-5 5 5-5 5',
  login: 'M14 3h6v18h-6M3 12h12m-5-5 5 5-5 5',
  top: 'M4 3h16M12 21V7m-6 6 6-6 6 6',
  collection: 'M3 3h7v7H3ZM14 3h7v7h-7ZM3 14h7v7H3ZM14 14h7v7h-7Z',
  plus: 'M12 4v16M4 12h16',
  edit: 'M4 16 17 3l4 4L8 20l-5 1ZM14 6l4 4',
  'check-circle': circle + 'M7.5 12l3 3 6-6',
  'times-circle': circle + 'M9 9l6 6M9 15l6-6',
  qrcode: 'M3 3h6v6H3ZM15 3h6v6h-6ZM3 15h6v6H3ZM14 14h3v3h4v4M14 19v2h2M21 13v.5',
  copy: 'M8 8h13v13H8ZM15 5V3H3v12h2',
  external: 'M10 4H4v16h16v-6M14 3h7v7M21 3 10 14',
  lock: 'M7 11V7a5 5 0 0 1 10 0v4M5 11h14v10H5Z',
  unlock: 'M7 11V7a5 5 0 0 1 9.9-1M5 11h14v10H5Z',
  activity: 'M22 12h-4l-3 9L9 3l-3 9H2',
}

export type UiIconName = keyof typeof paths
</script>

<script setup lang="ts">
withDefaults(defineProps<{ name: UiIconName; size?: number | string }>(), { size: '1em' })
</script>

<template>
  <svg class="ui-icon" aria-hidden="true" :width="size" :height="size" viewBox="0 0 24 24"
    :fill="name.startsWith('caret-') ? 'currentColor' : 'none'" stroke="currentColor"
    :stroke-width="name === 'ellipsis-h' ? 4 : 2" stroke-linecap="round" stroke-linejoin="round">
    <path :d="paths[name]" />
  </svg>
</template>

<style scoped>
.ui-icon { flex: none; vertical-align: -0.125em; }
</style>
