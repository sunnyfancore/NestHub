/**
 * 主题启动辅助：在门户数据返回前，根据本地快照、预览参数和视口宽度确定首屏主题，
 * 并负责暗色偏好与界面区域（surface）在 <html> 上的标记。
 */
import { getThemeDef, isThemeName, resolveTheme, type SurfaceName, type ThemeName } from './registry'

export const THEME_SNAPSHOT_KEY = 'nesthub.theme'
export const DARK_MODE_KEY = 'nesthub.dark'

/** 与门户“手机主题”判定保持一致的断点（视口宽度小于该值时使用手机主题）。 */
const MOBILE_THEME_MAX_WIDTH = 768

export interface ThemeSnapshot { pc: ThemeName; mobile: ThemeName; v: 1 }

function readStorage(key: string): string | null {
  try { return window.localStorage.getItem(key) } catch { return null }
}

function writeStorage(key: string, value: string) {
  try { window.localStorage.setItem(key, value) } catch { /* 隐私模式或配额不足时忽略 */ }
}

export function readThemeSnapshot(): ThemeSnapshot | null {
  const raw = readStorage(THEME_SNAPSHOT_KEY)
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as Partial<ThemeSnapshot> | null
    if (!parsed || parsed.v !== 1 || !isThemeName(parsed.pc)) return null
    return { pc: parsed.pc, mobile: isThemeName(parsed.mobile) ? parsed.mobile : parsed.pc, v: 1 }
  } catch {
    return null
  }
}

/** 保存站点主题快照；手机主题为空时沿用 PC 主题。 */
export function writeThemeSnapshot(pc?: string | null, mobile?: string | null): void {
  const pcTheme = resolveTheme(pc)
  const snapshot: ThemeSnapshot = { pc: pcTheme, mobile: mobile ? resolveTheme(mobile) : pcTheme, v: 1 }
  writeStorage(THEME_SNAPSHOT_KEY, JSON.stringify(snapshot))
}

export function readDarkPreference(): boolean {
  return readStorage(DARK_MODE_KEY) === 'true'
}

export function writeDarkPreference(dark: boolean): void {
  writeStorage(DARK_MODE_KEY, String(dark))
}

/**
 * 计算首屏主题：预览参数优先，其次是本地快照（按视口区分 PC/手机），最后回退到默认主题。
 * @param queryPreview 路由中的 ?preview= 参数
 * @param viewportWidth 视口宽度，默认读取 window.innerWidth
 */
export function resolveInitialTheme(queryPreview?: string | null, viewportWidth?: number): ThemeName {
  if (queryPreview) return resolveTheme(queryPreview)
  const snapshot = readThemeSnapshot()
  if (!snapshot) return resolveTheme(null)
  const width = viewportWidth ?? (typeof window === 'undefined' ? Number.POSITIVE_INFINITY : window.innerWidth)
  return width < MOBILE_THEME_MAX_WIDTH ? snapshot.mobile : snapshot.pc
}

/**
 * 标记当前界面区域。后台始终使用浅色；离开后台时按暗色偏好或“仅暗色”主题恢复 html.dark。
 */
export function applySurface(surface: SurfaceName): void {
  const root = document.documentElement
  root.dataset.surface = surface
  if (surface === 'admin') {
    root.classList.remove('dark')
    return
  }
  const portalTheme = root.dataset.portalTheme
  const darkOnly = Boolean(portalTheme) && getThemeDef(portalTheme).scheme === 'dark-only'
  root.classList.toggle('dark', readDarkPreference() || darkOnly)
}
