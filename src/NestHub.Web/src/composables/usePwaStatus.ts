import { onBeforeUnmount, onMounted, ref } from 'vue'

export const SW_UPDATED_EVENT = 'nesthub-sw-updated'

/**
 * Tracks browser online/offline state and Service Worker updates so the portal
 * can show unobtrusive offline / refresh-to-update pills without interrupting edits.
 */
export function usePwaStatus() {
  const isOffline = ref(typeof navigator !== 'undefined' ? !navigator.onLine : false)
  const updateReady = ref(false)

  function handleOnline() {
    isOffline.value = false
  }
  function handleOffline() {
    isOffline.value = true
  }
  function handleSwUpdated() {
    updateReady.value = true
  }
  function reloadForUpdate() {
    window.location.reload()
  }

  onMounted(() => {
    window.addEventListener('online', handleOnline)
    window.addEventListener('offline', handleOffline)
    window.addEventListener(SW_UPDATED_EVENT, handleSwUpdated)
  })

  onBeforeUnmount(() => {
    window.removeEventListener('online', handleOnline)
    window.removeEventListener('offline', handleOffline)
    window.removeEventListener(SW_UPDATED_EVENT, handleSwUpdated)
  })

  return {
    isOffline,
    updateReady,
    reloadForUpdate,
  }
}
