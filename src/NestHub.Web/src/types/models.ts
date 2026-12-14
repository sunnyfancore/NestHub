export interface ProfileUser {
  id: string
  email: string
  displayName: string
}

export interface ProfileTenant {
  id: string
  name: string
}

export interface AuthResponse {
  token: string
  expiresAtUtc: string
  user: ProfileUser
  tenant: ProfileTenant | null
  isSuperAdmin?: boolean
}

export interface ProfileResponse {
  user: ProfileUser
  tenant: ProfileTenant | null
}

export interface CustomSearchEngine {
  id: string
  name: string
  urlTemplate: string
  icon?: string
}

export interface PortalSite {
  title: string
  subtitle: string
  description: string
  logoText: string
  logoUrl?: string | null
  searchPlaceholder: string
  footerText: string
  themeName: string
  mobileThemeName: string
  defaultSearchEngine?: string | null
  logoMode?: string
  showBottomDock?: boolean
  customSearchEngines?: CustomSearchEngine[]
}

export interface PortalTenant {
  id: string
  name: string
}

export interface PortalCategoryOption {
  id: string
  parentId?: string | null
  name: string
  level: number
}

export interface PortalEditorData {
  categoryOptions: PortalCategoryOption[]
}

export interface PortalLink {
  id: string
  categoryId: string
  categoryName: string
  title: string
  url: string
  standbyUrl?: string | null
  description?: string | null
  tags?: string | null
  iconUrl?: string | null
  fontIcon?: string | null
  isPinned: boolean
  sortOrder: number
  clickCount: number
  checkStatus: number
  lastCheckedAt?: string | null
  lastVisitedAt?: string | null
}

export interface PortalCategory {
  id: string
  parentId?: string | null
  name: string
  description?: string | null
  icon?: string | null
  sortOrder: number
  links: PortalLink[]
  children: PortalCategory[]
}

export interface PortalResponse {
  site: PortalSite
  tenant: PortalTenant
  isAuthenticated: boolean
  canEdit: boolean
  featuredLinks: PortalLink[]
  categories: PortalCategory[]
  editor?: PortalEditorData | null
}

export interface PortalSearchResult {
  id: string
  title: string
  url: string
  standbyUrl?: string | null
  description?: string | null
  iconUrl?: string | null
  categoryName: string
}

export interface SavePortalCategoryRequest {
  name: string
  description?: string
  icon?: string
  parentId?: string | null
  sortOrder: number
}

export interface SavePortalLinkRequest {
  categoryId: string
  title: string
  url: string
  standbyUrl?: string
  description?: string
  tags?: string
  iconUrl?: string
  fontIcon?: string
  isPinned: boolean
  sortOrder: number
}

export interface SaveSiteSettingsRequest {
  title: string
  subtitle?: string
  description?: string
  logoText?: string
  logoUrl?: string | null
  searchPlaceholder?: string
  footerText?: string
  themeName?: string
  mobileThemeName?: string
  logoMode?: string
  showBottomDock?: boolean
}

export interface AdminCategoryItem {
  id: string
  name: string
  parentId?: string | null
  parentName?: string | null
  description?: string | null
  icon?: string | null
  sortOrder: number
  linkCount: number
  updatedAt: string
}

export interface AdminLinkItem {
  id: string
  categoryId: string
  categoryName: string
  title: string
  url: string
  standbyUrl?: string | null
  description?: string | null
  tags?: string | null
  iconUrl?: string | null
  fontIcon?: string | null
  isPinned: boolean
  sortOrder: number
  clickCount: number
  updatedAt: string
  /** 健康状态：0 未检 / 1 正常 / 2 跳转 / 3 失效 / 4 内网或超时 */
  checkStatus?: number
  lastCheckedAt?: string | null
}

export interface LinkMetaResult {
  title: string
  description: string
  icons: string[]
}

export interface LinkHealthCheckResult {
  checked: number
  ok: number
  redirect: number
  broken: number
  intranet: number
}

export type LinkBatchAction = 'move' | 'pin' | 'unpin' | 'delete' | 'addTag' | 'removeTag'

export interface LinkBatchRequest {
  ids: string[]
  action: LinkBatchAction
  categoryId?: string
  tag?: string
}

export interface DuplicateGroup {
  normalizedUrl: string
  links: AdminLinkItem[]
}

export type ApiKeyScope = 'read' | 'write'

export interface ApiKeyItem {
  id: string
  name: string
  keyPrefix: string
  scopes: ApiKeyScope | string
  expiresAt?: string | null
  lastUsedAt?: string | null
  createdAt: string
}

export interface CreatedApiKey extends ApiKeyItem {
  /** 完整密钥，仅在创建时返回一次 */
  plainKey: string
}

export interface AdminThemeOption {
  name: string
  title: string
  version: string
  description: string
  screenshotUrl: string
  installed: boolean
}

export interface BookmarkImportResult {
  total: number
  imported: number
  failed: number
}

// ── Super Admin ──

export interface AdminTenant {
  id: string
  name: string
  displayName: string | null
  email: string | null
  isActive: boolean
  isSuperAdmin: boolean
  createdAt: string
  linkCount: number
}

// ── Backup / Restore ──

export interface RestoreTenantOption {
  tenantId: string
  tenantName: string
  categoriesCount: number
  linksCount: number
}

export interface RestorePreview {
  categoriesCount: number
  linksCount: number
  hasSite: boolean
  existingCategories: number
  existingLinks: number
  duplicateLinks: number
  warnings: string[]
  isMultiTenant?: boolean
  selectedTenantId?: string
  availableTenants?: RestoreTenantOption[]
}

export type RestoreMode = 'merge' | 'replace'

export interface RestoreResult {
  categoriesCreated: number
  linksCreated: number
  linksSkipped: number
  siteUpdated: boolean
}

export interface BackupConfig {
  enabled: boolean
  intervalHours: number
  keepLocalCount: number
  webdavUrl: string
  webdavUsername: string
  hasWebdavPassword: boolean
  webdavPath: string
  lastRunAt: string | null
  lastStatus: string | null
  lastError: string | null
}

/** 保存自动备份配置；webdavPassword 留空表示保持原密码不变。 */
export interface SaveBackupConfigRequest {
  enabled: boolean
  intervalHours: number
  keepLocalCount: number
  webdavUrl: string
  webdavUsername: string
  webdavPassword?: string
  webdavPath: string
}

export interface BackupRunResult {
  fileName: string
  uploadedToWebdav: boolean
  message: string
}

// ── Two-factor / Audit ──

/** 登录需要第二步验证时服务端返回的响应（不含 token）。 */
export interface TotpRequiredResponse {
  requiresTotp: true
}

export interface TwoFactorStatus {
  enabled: boolean
  recoveryCodesRemaining: number
}

export interface TwoFactorSetup {
  secret: string
  otpauthUrl: string
}

export interface SecurityAuditLog {
  id: string
  tenantId: string | null
  actorEmail: string | null
  action: string
  detail: string | null
  ip: string | null
  createdAt: string
}

// ── Broken Icons Governance ──

export type BrokenIconReason = 'missing' | 'invalid' | 'unreachable'

export interface BrokenIconItem {
  id: string
  categoryId: string
  categoryName: string
  title: string
  url: string
  iconUrl?: string | null
  fontIcon?: string | null
  reason: BrokenIconReason
}

export interface RefreshIconsResult {
  checked: number
  updated: number
  failed: number
}

// ── Desktop Startpage Widgets ──

export interface WidgetTodoItem {
  id: string
  text: string
  done: boolean
}

export interface PortalWidgetsData {
  noteContent: string
  todos: WidgetTodoItem[]
  updatedAt?: string | null
}

// ── Passkey / WebAuthn ──

export interface PasskeyItem {
  id: string
  name: string
  createdAt: string
  lastUsedAt?: string | null
}
