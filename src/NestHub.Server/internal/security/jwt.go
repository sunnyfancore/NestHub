package security

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"nesthub/internal/config"
	"nesthub/internal/models"
)

const (
	ClaimNameIdentifier = "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/nameidentifier"
	ClaimName           = "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name"
	ClaimEmail          = "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress"
	ClaimIsSuperAdmin   = "is_super_admin"
	ClaimTenantID       = "tenant_id"
	ClaimTenantName     = "tenant_name"
	ClaimTokenVersion   = "tv"
)

type JWTService struct {
	issuer      string
	audience    string
	secretKey   []byte
	expireHours int
}

type ParsedToken struct {
	SessionID    string `json:"-"`
	UserID       string
	TenantID     string
	DisplayName  string
	Email        string
	TenantName   string
	IsSuperAdmin bool
	TokenVersion int
}

func NewJWTService(cfg config.JwtConfig) *JWTService {
	hours := cfg.ExpireHours
	if hours <= 0 {
		hours = 720
	}
	return &JWTService{
		issuer:      cfg.Issuer,
		audience:    cfg.Audience,
		secretKey:   []byte(cfg.SecretKey),
		expireHours: hours,
	}
}

// CreateToken generates an HS256 JWT with the exact claim names emitted by .NET JwtTokenService.
func (s *JWTService) CreateToken(tenant *models.Tenant, session ...string) (string, time.Time, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(s.expireHours) * time.Hour)

	displayName := strings.TrimSpace(tenant.DisplayName)
	if displayName == "" {
		displayName = tenant.Name
	}

	claims := jwt.MapClaims{
		"sub":               tenant.ID,
		ClaimNameIdentifier: tenant.ID,
		ClaimName:           displayName,
		ClaimEmail:          tenant.Email,
		ClaimIsSuperAdmin:   strconv.FormatBool(tenant.IsSuperAdmin),
		ClaimTenantID:       tenant.ID,
		ClaimTenantName:     tenant.Name,
		ClaimTokenVersion:   strconv.Itoa(tenant.TokenVersion),
		"iss":               s.issuer,
		"aud":               s.audience,
		"iat":               now.Unix(),
		"nbf":               now.Unix(),
		"exp":               expiresAt.Unix(),
	}

	if len(session) > 0 {
		claims["sid"] = session[0]
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.secretKey)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expiresAt, nil
}

// ParseToken validates HS256 signature, issuer, audience, and lifetime (with 2m clock skew).
func (s *JWTService) ParseToken(raw string) (*ParsedToken, error) {
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(s.issuer),
		jwt.WithAudience(s.audience),
		jwt.WithLeeway(2*time.Minute),
	)

	claims := jwt.MapClaims{}
	tok, err := parser.ParseWithClaims(raw, claims, func(t *jwt.Token) (any, error) {
		return s.secretKey, nil
	})
	if err != nil || !tok.Valid {
		return nil, errors.New("invalid token")
	}

	userID := claimString(claims, ClaimNameIdentifier)
	if userID == "" {
		userID = claimString(claims, "sub")
	}
	tenantID := claimString(claims, ClaimTenantID)
	if tenantID == "" {
		tenantID = userID
	}
	if userID == "" || tenantID == "" {
		return nil, errors.New("missing identity claims")
	}

	displayName := claimString(claims, ClaimName)
	if displayName == "" {
		displayName = claimString(claims, "unique_name")
	}
	email := claimString(claims, ClaimEmail)
	if email == "" {
		email = claimString(claims, "email")
	}
	tenantName := claimString(claims, ClaimTenantName)

	isSuperAdmin := strings.EqualFold(claimString(claims, ClaimIsSuperAdmin), "true")
	tokenVersion := 0
	if tvRaw := claimString(claims, ClaimTokenVersion); tvRaw != "" {
		if parsed, err := strconv.Atoi(tvRaw); err == nil {
			tokenVersion = parsed
		} else {
			return nil, errors.New("invalid token version claim")
		}
	}

	return &ParsedToken{SessionID: claimString(claims, "sid"),
		UserID:       userID,
		TenantID:     tenantID,
		DisplayName:  displayName,
		Email:        email,
		TenantName:   tenantName,
		IsSuperAdmin: isSuperAdmin,
		TokenVersion: tokenVersion,
	}, nil
}

func claimString(m jwt.MapClaims, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case bool:
		return strconv.FormatBool(t)
	default:
		return ""
	}
}
