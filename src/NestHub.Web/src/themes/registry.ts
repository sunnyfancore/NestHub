/**
 * 主题注册表：主题名称、导航布局、配色模式、首屏背景色与按需加载的皮肤样式的唯一来源。
 * 首屏背景色需与 index.html 中的启动脚本 BG 映射保持一致。
 */
export type ThemeName =
  | 'default2' | 'ocean' | 'neon' | 'paper' | 'sakura' | 'lime'
  | 'blackgold' | 'liquid' | 'directory' | 'workspace' | 'launchpad' | 'sunset'

export type NavLayout = 'classic' | 'topbar' | 'dock' | 'workspace'

export type SurfaceName = 'portal' | 'share' | 'admin' | 'auth'

export interface ThemeDef {
  name: ThemeName
  title: string
  nav: NavLayout
  scheme: 'both' | 'dark-only'
  /** 与 --nh-bg 一致的画布底色，供启动脚本在样式加载前绘制背景。 */
  bg: { light: string; dark: string }
  decor: 'particles' | 'starfall' | 'none'
  loadSkin: () => Promise<unknown>
}

export const THEME_ALIASES: Record<string, ThemeName> = {
  coral: 'default2', nord: 'ocean', glass: 'liquid', midnight: 'blackgold',
}

const DEFAULT_THEME: ThemeName = 'default2'

export const themes: readonly ThemeDef[] = Object.freeze([
  { name: 'default2', title: '经典 · 简洁导航', nav: 'classic', scheme: 'both', bg: { light: '#f4f6fa', dark: '#0f141e' }, decor: 'particles', loadSkin: () => import('./skins/default2.css') },
  { name: 'ocean', title: '海洋 · 蔚蓝顶栏', nav: 'topbar', scheme: 'both', bg: { light: '#eef5fa', dark: '#0d1b27' }, decor: 'particles', loadSkin: () => import('./skins/ocean.css') },
  { name: 'neon', title: '霓虹 · 未来暗夜', nav: 'dock', scheme: 'dark-only', bg: { light: '#0e0d18', dark: '#0e0d18' }, decor: 'particles', loadSkin: () => import('./skins/neon.css') },
  { name: 'paper', title: '纸笺 · 温润书卷', nav: 'topbar', scheme: 'both', bg: { light: '#f4efe6', dark: '#1d1a16' }, decor: 'particles', loadSkin: () => import('./skins/paper.css') },
  { name: 'sakura', title: '樱糖 · 二次元粉色', nav: 'classic', scheme: 'both', bg: { light: '#fff4f8', dark: '#211823' }, decor: 'starfall', loadSkin: () => import('./skins/sakura.css') },
  { name: 'lime', title: '青柠 · 清新效率台', nav: 'workspace', scheme: 'both', bg: { light: '#f4f5ef', dark: '#161b15' }, decor: 'particles', loadSkin: () => import('./skins/lime.css') },
  { name: 'blackgold', title: '曜金 · 黑金桌面', nav: 'dock', scheme: 'dark-only', bg: { light: '#121212', dark: '#121212' }, decor: 'particles', loadSkin: () => import('./skins/blackgold.css') },
  { name: 'liquid', title: '流光 · 液态玻璃', nav: 'topbar', scheme: 'both', bg: { light: '#eaf2f8', dark: '#0f1a26' }, decor: 'particles', loadSkin: () => import('./skins/liquid.css') },
  { name: 'directory', title: '网址簿 · 极简目录', nav: 'workspace', scheme: 'both', bg: { light: '#f5f8fa', dark: '#121a21' }, decor: 'particles', loadSkin: () => import('./skins/directory.css') },
  { name: 'workspace', title: '效率台 · 无框工作台', nav: 'workspace', scheme: 'both', bg: { light: '#f2f4f8', dark: '#12151f' }, decor: 'particles', loadSkin: () => import('./skins/workspace.css') },
  { name: 'launchpad', title: '起始页 · 沉浸桌面', nav: 'dock', scheme: 'both', bg: { light: '#f7f8f4', dark: '#121813' }, decor: 'particles', loadSkin: () => import('./skins/launchpad.css') },
  { name: 'sunset', title: '晚霞 · 暮光桌面', nav: 'dock', scheme: 'both', bg: { light: '#fdf6f0', dark: '#191215' }, decor: 'particles', loadSkin: () => import('./skins/sunset.css') },
] satisfies ThemeDef[])

export const themeOptions: ReadonlyArray<{ name: ThemeName; title: string }> = Object.freeze(
  themes.map(theme => Object.freeze({ name: theme.name, title: theme.title })),
)

const themeMap = new Map<ThemeName, ThemeDef>(themes.map(theme => [theme.name, theme]))

export function isThemeName(value: unknown): value is ThemeName {
  return typeof value === 'string' && themeMap.has(value as ThemeName)
}

/** 将任意输入（含历史别名、空值、未知值）解析为有效主题名，未知值回退到 default2。 */
export function resolveTheme(value?: string | null): ThemeName {
  const raw = (value || '').trim()
  const name = THEME_ALIASES[raw] || raw
  return isThemeName(name) ? name : DEFAULT_THEME
}

export function getThemeDef(name?: string | null): ThemeDef {
  return themeMap.get(resolveTheme(name))!
}

const navLoaders: Record<NavLayout, () => Promise<unknown>> = {
  classic: () => import('@/styles/portal/nav-classic.css'),
  topbar: () => import('@/styles/portal/nav-topbar.css'),
  dock: () => import('@/styles/portal/nav-dock.css'),
  workspace: () => import('@/styles/portal/nav-workspace.css'),
}

const navPromises = new Map<NavLayout, Promise<void>>()

function loadNavLayout(nav: NavLayout): Promise<void> {
  const cached = navPromises.get(nav)
  if (cached) return cached
  const pending = navLoaders[nav]().then(
    () => undefined,
    (error: unknown) => {
      navPromises.delete(nav)
      console.warn(`[NestHub] 布局样式加载失败：${nav}`, error)
    },
  )
  navPromises.set(nav, pending)
  return pending
}

const skinPromises = new Map<ThemeName, Promise<void>>()

/**
 * 按需加载主题皮肤与对应导航布局样式；同一主题的加载中或已完成的 Promise 会被复用。
 * 加载失败时移除缓存以便下次重试，皮肤缺失不会阻断页面渲染。
 */
export function loadThemeSkin(name?: string | null): Promise<void> {
  const theme = getThemeDef(name)
  const navReady = loadNavLayout(theme.nav)
  const cached = skinPromises.get(theme.name)
  if (cached) return Promise.all([navReady, cached]).then(() => undefined)
  const pending = theme.loadSkin().then(
    () => undefined,
    (error: unknown) => {
      skinPromises.delete(theme.name)
      console.warn(`[NestHub] 主题皮肤加载失败：${theme.name}`, error)
    },
  )
  skinPromises.set(theme.name, pending)
  return Promise.all([navReady, pending]).then(() => undefined)
}
