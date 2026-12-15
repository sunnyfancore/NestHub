package models

import "time"

const PublicTenantID = "00000000-0000-0000-0000-000000000001"

type Tenant struct {
	ID           string
	Name         string
	Email        string
	DisplayName  string
	PasswordHash string
	TokenVersion int
	LastLoginAt  *time.Time
	IsActive     bool
	IsSuperAdmin bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type Folder struct {
	IsPrivate   bool `json:"isPrivate"`
	ID          string
	TenantID    string
	ParentID    *string
	Name        string
	Description *string
	Icon        *string
	SortOrder   int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Bookmark struct {
	MonitorEnabled bool `json:"monitorEnabled"`
	LastLatencyMs  *int `json:"lastLatencyMs"`
	ID             string
	TenantID       string
	FolderID       *string
	Title          string
	Url            string
	StandbyUrl     *string
	Description    *string
	Tags           *string
	IconUrl        *string
	FontIcon       *string
	IsPinned       bool
	SortOrder      int
	ClickCount     int
	LastVisitedAt  *time.Time
	CheckStatus    int
	LastCheckedAt  *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type SiteSetting struct {
	SiteOptions
	ID                  string
	TenantID            string
	Title               string
	Subtitle            *string
	Description         *string
	LogoText            *string
	LogoUrl             *string
	SearchPlaceholder   *string
	FooterText          *string
	ThemeName           *string
	MobileThemeName     *string
	CustomSearchEngines *string
	DefaultSearchEngine *string
	LogoMode            *string
	ShowBottomDock      *bool
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

type ShareLink struct {
	ID           string
	TenantID     string
	CategoryID   string
	ShareCode    string
	AccessToken  *string
	PasswordHash *string
	Password     *string
	Note         *string
	ExpireAt     *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type SmtpSetting struct {
	ID        string
	Host      string
	Port      int
	UseSsl    bool
	Username  string
	Password  *string
	FromEmail *string
	FromName  *string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type TransitionSetting struct {
	ID                 string
	TenantID           string
	IsEnabled          bool
	VisitorStaySeconds int
	AdminStaySeconds   int
	AdScript1          *string
	AdScript2          *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type PasswordResetToken struct {
	ID        string
	UserID    string
	Token     string
	ExpiresAt time.Time
	IsUsed    bool
	CreatedAt time.Time
}

type TenantContext struct {
	SessionID    string `json:"-"`
	IsAPIKey     bool
	APIKeyScopes string
	UserID       string
	TenantID     string
	DisplayName  string
	Email        string
	TenantName   string
	IsSuperAdmin bool
	TokenVersion int
}

func (tc *TenantContext) WithTenant(tenantID string) *TenantContext {
	if tc == nil {
		return nil
	}
	cp := *tc
	cp.TenantID = tenantID
	return &cp
}

// SiteOptions 保存门户和 v2 备份共用的可选设置。空指针表示旧客户端未指定遮罩。
type SiteOptions struct {
	WallpaperMode      string `json:"wallpaperMode"`
	WallpaperURL       string `json:"wallpaperUrl"`
	WallpaperBlur      int    `json:"wallpaperBlur"`
	WallpaperOverlay   *int   `json:"wallpaperOverlay"`
	IntranetProbeURL   string `json:"intranetProbeUrl"`
	IntranetAutoSwitch bool   `json:"intranetAutoSwitch"`
	AllowSubmissions   bool   `json:"allowSubmissions"`
}
