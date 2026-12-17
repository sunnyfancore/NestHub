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
  wallpaperMode?: 'none' | 'custom' | 'bing' | string
  wallpaperUrl?: string | null
  wallpaperBlur?: number
  wallpaperOverlay?: number
  intranetProbeUrl?: string | null
  intranetAutoSwitch?: boolean
  allowSubmissions?: boolean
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
  isPrivate?: boolean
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
  monitorEnabled?: boolean
  lastLatencyMs?: number | null
}

export interface PortalCategory {
  id: string
  parentId?: string | null
  name: string
  description?: string | null
  icon?: string | null
  sortOrder: number
  isPrivate?: boolean
  links: PortalLink[]
  children: PortalCategory[]
}

export interface PortalResponse {
  site: PortalSite
  tenant: PortalTenant
  isAuthenticated: boolean
  canEdit: boolean
  hasPrivateCategories?: boolean
  hasPrivacyPin?: boolean
  privacyUnlocked?: boolean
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
  isPrivate?: boolean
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
  monitorEnabled?: boolean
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
  wallpaperMode?: string
  wallpaperUrl?: string | null
  wallpaperBlur?: number
  wallpaperOverlay?: number
  intranetProbeUrl?: string | null
  intranetAutoSwitch?: boolean
  allowSubmissions?: boolean
}

export interface AdminCategoryItem {
  id: string
  name: string
  parentId?: string | null
  parentName?: string | null
  description?: string | null
  icon?: string | null
  sortOrder: number
  isPrivate?: boolean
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
  monitorEnabled?: boolean
  lastLatencyMs?: number | null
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

export type RestoreShareStrategy = 'revoke' | 'rebind'

export interface RestorePreview {
  categoriesCount: number
  linksCount: number
  hasSite: boolean
  hasWidgets?: boolean
  widgetsTodoCount?: number
  affectedSharesCount?: number
  excludedNotes?: string[]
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
  widgetsRestored?: boolean
  sharesRevoked?: number
  sharesRebound?: number
}

export interface ServerBackupFileItem {
  fileName: string
  sizeBytes: number
  modifiedAt: string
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

export interface PasskeyDiagnostics {
  publicBaseUrl: string
  effectiveOrigin: string
  effectiveRpId: string
  httpsReady: boolean
  usingPublicBaseUrl: boolean
  hint: string
}

export interface ActiveSessionItem {
  id: string
  userAgent: string
  ip: string
  createdAt: string
  lastSeenAt: string
  expiresAt?: string | null
  current: boolean
}

export interface DashboardTopLink {
  id: string
  title: string
  url: string
  iconUrl?: string | null
  fontIcon?: string | null
  categoryName: string
  clickCount: number
}

export interface DashboardSummary {
  categoryCount: number
  linkCount: number
  brokenLinkCount?: number
  intranetLinkCount?: number
  brokenIconCount?: number
  autoIconCount?: number
  pendingSubmissionCount?: number
  trashCount?: number
  topLinks?: DashboardTopLink[]
  security?: {
    twoFactorEnabled: boolean
    passkeyCount: number
    activeSessionCount: number
  }
  backup?: {
    enabled: boolean
    lastRunAt?: string | null
    lastStatus?: string | null
    lastError?: string | null
  } | null
  ops?: {
    dbOpenConns: number
    dbWaitCount: number
    dbWaitDurationMs: number
    cacheHits: number
    cacheMisses: number
    iconCacheFiles: number
    iconCacheBytes: number
  } | null
}

// ── v2.0 Upgrades: Trash, Privacy, AI, Notifications, Submissions, Live Monitor ──

export interface TrashCategoryItem {
  id: string
  name: string
  parentId?: string | null
  icon?: string | null
  deletedAt: string
  expiresAt: string
  linkCount: number
}

export interface TrashLinkItem {
  id: string
  categoryId?: string | null
  categoryName: string
  title: string
  url: string
  iconUrl?: string | null
  deletedAt: string
  expiresAt: string
}

export interface TrashResponse {
  retentionDays: number
  categories: TrashCategoryItem[]
  links: TrashLinkItem[]
}

export interface BingWallpaper {
  url: string
  title: string
  copyright: string
}

export interface AiConfig {
  enabled: boolean
  baseUrl: string
  model: string
  hasApiKey: boolean
  customPrompt?: string
  inherited?: boolean
}

export interface SaveAiConfigRequest {
  enabled: boolean
  baseUrl: string
  apiKey?: string
  clearApiKey?: boolean
  model: string
  customPrompt?: string
}

export interface AiSuggestion {
  title?: string
  description: string
  tags: string
  suggestedCategoryId?: string
  suggestedCategoryName?: string
}

export interface AiOrganizeOptions {
  cleanTitle: boolean
  fillDescription: boolean
  fillTags: boolean
  recategorize: boolean
  allowNewCategories: boolean
  onlyMissingMeta: boolean
  fetchMeta?: boolean
}

export interface AiExtraCategory {
  name: string
  parentId?: string
}

export interface AiOrganizeSuggestion {
  id: string
  url: string
  currentTitle: string
  currentDescription: string
  currentTags: string
  currentCategoryId: string
  currentCategoryName: string
  title: string
  description: string
  tags: string
  categoryId: string
  categoryName: string
  newCategoryParentId?: string
  isNewCategory: boolean
  reason: string
  changed: boolean
}

export interface AiOrganizePreviewResult {
  items: AiOrganizeSuggestion[]
  skippedPrivate: number
}

export interface AiOrganizeChangeInput {
  id: string
  title: string
  description: string
  tags: string
  categoryId?: string
  newCategoryName?: string
  newCategoryParentId?: string
}

export interface AiOrganizeApplyResult {
  updated: number
  categoriesCreated: number
  skipped: number
  snapshotFile?: string
}

export type AiCategoryActionType = 'create' | 'rename' | 'reparent' | 'merge' | 'reorder' | 'delete_empty'

export interface AiCategoryPlanOptions {
  mergeDuplicates: boolean
  buildHierarchy: boolean
  optimizeNamesAndIcons: boolean
  reorderByUsage: boolean
  cleanEmpty: boolean
  maxRootCategories: number
  customPrompt?: string
}

export interface AiCategoryAction {
  action: AiCategoryActionType
  tempId?: string
  categoryId?: string
  categoryName?: string
  name?: string
  icon?: string
  description?: string
  targetParentId?: string
  targetParentName?: string
  targetCategoryId?: string
  targetCategoryName?: string
  sortOrder?: number
  reason?: string
}

export interface AiCategoryPlanResult {
  summary: string
  actions: AiCategoryAction[]
  skippedPrivate: number
}

export interface AiCategoryApplyResult {
  created: number
  renamed: number
  reparented: number
  merged: number
  reordered: number
  deleted: number
  skipped: number
  snapshotFile?: string
}

export interface AiTagMergeGroup {
  target: string
  sources: string[]
  affectedLinks: number
  reason: string
}

export interface AiTagPlanResult {
  totalTags: number
  groups: AiTagMergeGroup[]
}

export interface AiTagApplyResult {
  updated: number
}

export type AiDiscoverRegion = 'cn_only' | 'global' | 'overseas'
export type AiDiscoverCategoryMode = 'auto_create' | 'existing_only'

export interface AiDiscoverPlanInput {
  region: AiDiscoverRegion
  topics: string[]
  count: number
  categoryMode: AiDiscoverCategoryMode
  verifyReachable: boolean
  customPrompt?: string
}

export interface AiDiscoverItem {
  title: string
  url: string
  description: string
  tags: string
  categoryId?: string
  categoryName: string
  categoryIcon?: string
  newCategoryParentId?: string
  isNewCategory: boolean
  reachStatus: 'ok' | 'unreachable' | 'unchecked'
  reason?: string
}

export interface AiDiscoverPlanResult {
  summary: string
  items: AiDiscoverItem[]
  filteredBlocked: number
  skippedExisting: number
}

export interface AiDiscoverApplyItem {
  title: string
  url: string
  description: string
  tags: string
  categoryId?: string
  newCategoryName?: string
  newCategoryIcon?: string
  newCategoryParentId?: string
}

export interface AiDiscoverApplyResult {
  created: number
  categoriesCreated: number
  skippedDuplicates: number
}

export type NotificationWebhookType = 'generic' | 'bark' | 'feishu' | 'wecom' | 'telegram'

export interface NotificationConfig {
  enabled: boolean
  webhookType: NotificationWebhookType
  hasWebhookUrl: boolean
  webhookUrlMasked: string
  telegramChatId: string
  notifyEmail: string
  onDeadLink: boolean
  onBackupFail: boolean
  onNewLogin: boolean
}

export interface SaveNotificationConfigRequest {
  enabled: boolean
  webhookType: NotificationWebhookType
  webhookUrl?: string
  clearWebhookUrl?: boolean
  telegramChatId?: string
  notifyEmail?: string
  onDeadLink: boolean
  onBackupFail: boolean
  onNewLogin: boolean
}

export interface LinkSubmissionItem {
  id: string
  title: string
  url: string
  description?: string | null
  suggestedCategory?: string | null
  submitterName?: string | null
  status: 'pending' | 'approved' | 'rejected'
  reviewedAt?: string | null
  createdAt: string
}

export interface LinkProbeResult {
  id: string
  checkStatus: number
  latencyMs: number | null
  checkedAt: string
}
