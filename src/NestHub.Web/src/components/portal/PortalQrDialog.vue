<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { qrCodeSvg } from '@/lib/qrcode'
import UiIcon from '@/components/icons/UiIcon.vue'

const props = defineProps<{ modelValue: boolean; url: string; title: string }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const src = computed(() => {
  const svg = props.modelValue && props.url ? qrCodeSvg(props.url) : ''
  return svg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}` : ''
})

const dialog = ref<HTMLDialogElement>()
function syncOpen() {
  const el = dialog.value
  if (!el || el.open === props.modelValue) return
  if (props.modelValue) el.showModal()
  else el.close()
}
function close() { emit('update:modelValue', false) }
watch(() => props.modelValue, syncOpen, { flush: 'post' })
onMounted(syncOpen)
onBeforeUnmount(() => dialog.value?.close())
</script>

<template>
  <Teleport to="body">
    <dialog ref="dialog" class="portal-modal" aria-label="链接二维码" @cancel.prevent="close"
      @keydown.esc.stop @click.self="close">
      <div class="portal-modal__panel">
        <header class="portal-modal__header">
          <strong>链接二维码</strong>
          <button class="portal-modal__close" type="button" aria-label="关闭" autofocus @click="close">
            <UiIcon name="times" :size="20" />
          </button>
        </header>
        <img v-if="modelValue && src" :src="src" :alt="title + '二维码'" width="320" height="320" />
        <p v-else-if="modelValue" role="alert">链接过长，无法生成二维码，请直接复制链接。</p>
        <p>{{ title }}</p>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
.portal-modal {
  margin: auto;
  padding: 0;
  width: min(360px, 92vw);
  max-height: 90dvh;
  border: none;
  border-radius: var(--nh-radius-xl, 18px);
  box-shadow: var(--nh-shadow-3);
  color: var(--nh-text, #182333);
  background: var(--nh-surface-raised, #fff);
}
.portal-modal::backdrop { background: var(--nh-overlay, rgb(8 15 30 / 48%)); }
.portal-modal__panel { padding: 20px; text-align: center; }
.portal-modal__header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 16px; }
.portal-modal__close { width: 36px; height: 36px; border: none; color: inherit; background: transparent; cursor: pointer; }
img { max-width: 100%; height: auto; }
p { overflow-wrap: anywhere; margin: 12px 0 0; }
</style>
