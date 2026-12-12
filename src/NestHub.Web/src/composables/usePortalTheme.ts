import { computed, onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { useRoute } from 'vue-router'
import { readDarkPreference, resolveInitialTheme, writeDarkPreference, writeThemeSnapshot } from '@/themes/boot'
import { getThemeDef, isThemeName, loadThemeSkin, resolveTheme, type ThemeName } from '@/themes/registry'
import type { PortalResponse, PortalSite } from '@/types/models'

/** 传入门户引用可自动同步站点主题和当前租户的扩展事件。 */
export function usePortalTheme(portal?: Ref<PortalResponse | null>) {
  const route = useRoute()
  const root = document.documentElement
  const preview = computed(() => typeof route.query.preview === 'string' ? route.query.preview : null)
  const viewportWidth = ref(window.innerWidth)
  const activeTheme = ref<ThemeName>(resolveInitialTheme(preview.value, viewportWidth.value))
  const themeDef = computed(() => getThemeDef(activeTheme.value))
  const navigationLayout = computed(() => themeDef.value.nav)
  const isDarkLocked = computed(() => themeDef.value.scheme === 'dark-only')
  const preference = ref(readDarkPreference())
  const isDark = computed(() => isDarkLocked.value || preference.value)
  let site: PortalSite | undefined
  let disposed = false
  let revision = 0
  let frame = 0

  function suppressTransitions() {
    root.dataset.themeSwitching = ''
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(() => {
      frame = requestAnimationFrame(() => { delete root.dataset.themeSwitching })
    })
  }

  function syncThemeColorMeta() {
    const meta = document.querySelector('meta[name="theme-color"]')
    if (!meta) return
    const bg = isDark.value ? themeDef.value.bg.dark : themeDef.value.bg.light
    meta.setAttribute('content', bg)
  }

  /** 仅显式设置可切换主题时才写入用户偏好。 */
  function applyDarkMode(dark?: boolean) {
    if (disposed) return
    if (dark !== undefined && !isDarkLocked.value) {
      preference.value = dark
      writeDarkPreference(dark)
    }
    root.classList.toggle('dark', isDark.value)
    syncThemeColorMeta()
  }

  function toggleDarkMode() {
    if (isDarkLocked.value || disposed) return
    const change = () => {
      if (disposed || isDarkLocked.value) return
      suppressTransitions()
      applyDarkMode(!isDark.value)
    }
    if (document.startViewTransition && !window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      document.startViewTransition(change)
    } else change()
  }

  /** 先加载皮肤，较慢的旧请求不得覆盖新主题。 */
  async function switchThemeSmoothly(themeName: string) {
    const id = ++revision
    const theme = resolveTheme(themeName)
    await loadThemeSkin(theme)
    if (id !== revision || disposed) return
    suppressTransitions()
    activeTheme.value = theme
    root.dataset.portalTheme = theme
    root.dataset.portalNav = navigationLayout.value
    applyDarkMode()
  }

  function updateTheme() {
    const theme = preview.value || (viewportWidth.value < 768 && site?.mobileThemeName) ||
      site?.themeName || resolveInitialTheme(null, viewportWidth.value)
    return switchThemeSmoothly(theme)
  }

  /** 预览只影响展示，快照始终使用站点实际配置。 */
  function syncThemeFromPortal(value: PortalSite) {
    site = value
    writeThemeSnapshot(value.themeName, value.mobileThemeName)
    return updateTheme()
  }

  function resize() { viewportWidth.value = window.innerWidth }
  function handleExtensionTheme(event: Event) {
    const { themeName, tenantId } = (event as CustomEvent).detail ?? {}
    const data = portal?.value
    if (!data || data.tenant.id !== tenantId || !isThemeName(themeName)) return
    data.site.themeName = data.site.mobileThemeName = themeName
    localStorage.removeItem('nesthub-portal-cache')
    void syncThemeFromPortal(data.site)
  }

  watch([preview, () => viewportWidth.value < 768], updateTheme)
  watch(() => portal?.value?.site, value => {
    site = value
    if (value) void syncThemeFromPortal(value)
    else void updateTheme()
  }, { immediate: true })
  onMounted(() => {
    window.addEventListener('resize', resize)
    if (portal) window.addEventListener('nesthub-theme-updated', handleExtensionTheme)
  })
  onBeforeUnmount(() => {
    disposed = true
    window.removeEventListener('resize', resize)
    window.removeEventListener('nesthub-theme-updated', handleExtensionTheme)
    cancelAnimationFrame(frame)
    delete root.dataset.themeSwitching
    if (!root.dataset.surface || root.dataset.surface === 'portal') {
      delete root.dataset.portalTheme
      delete root.dataset.portalNav
      root.classList.toggle('dark', preference.value)
    }
  })

  return { activeTheme, themeDef, navigationLayout, viewportWidth, isDark, isDarkLocked,
    toggleDarkMode, applyDarkMode, syncThemeFromPortal, switchThemeSmoothly }
}
