package services

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type TransitionSettingDTO struct {
	IsEnabled          bool    `json:"isEnabled"`
	VisitorStaySeconds int     `json:"visitorStaySeconds"`
	AdminStaySeconds   int     `json:"adminStaySeconds"`
	AdScript1          *string `json:"adScript1"`
	AdScript2          *string `json:"adScript2"`
}

type SaveTransitionSettingRequest struct {
	IsEnabled          bool    `json:"isEnabled"`
	VisitorStaySeconds int     `json:"visitorStaySeconds"`
	AdminStaySeconds   int     `json:"adminStaySeconds"`
	AdScript1          *string `json:"adScript1"`
	AdScript2          *string `json:"adScript2"`
}

type TransitionService struct {
	store *db.Store
}

func NewTransitionService(store *db.Store) *TransitionService {
	return &TransitionService{store: store}
}

func (s *TransitionService) Get(ctx context.Context, tc *models.TenantContext) (*TransitionSettingDTO, error) {
	var isEnabledRaw any
	var visitor, admin int
	var ad1, ad2 sql.NullString
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT is_enabled, visitor_stay_seconds, admin_stay_seconds, ad_script_1, ad_script_2
		 FROM transition_settings WHERE tenant_id = ? LIMIT 1`,
		tc.TenantID,
	).Scan(&isEnabledRaw, &visitor, &admin, &ad1, &ad2)
	if err == sql.ErrNoRows {
		return &TransitionSettingDTO{
			IsEnabled:          false,
			VisitorStaySeconds: 5,
			AdminStaySeconds:   1,
			AdScript1:          nil,
			AdScript2:          nil,
		}, nil
	}
	if err != nil {
		return nil, err
	}
	return &TransitionSettingDTO{
		IsEnabled:          db.ScanBool(isEnabledRaw),
		VisitorStaySeconds: visitor,
		AdminStaySeconds:   admin,
		AdScript1:          db.NullStringPtr(ad1),
		AdScript2:          db.NullStringPtr(ad2),
	}, nil
}

func (s *TransitionService) Update(ctx context.Context, req SaveTransitionSettingRequest, tc *models.TenantContext) (*TransitionSettingDTO, error) {
	if req.VisitorStaySeconds < 0 || req.VisitorStaySeconds > 86400 {
		return nil, BadRequest("访客停留时长需在 0 到 86400 秒之间。")
	}
	if req.AdminStaySeconds < 0 || req.AdminStaySeconds > 86400 {
		return nil, BadRequest("管理员停留时长需在 0 到 86400 秒之间。")
	}
	if req.AdScript1 != nil && RuneLen(*req.AdScript1) > 2000 {
		return nil, BadRequest("广告脚本 1 不能超过 2000 个字符。")
	}
	if req.AdScript2 != nil && RuneLen(*req.AdScript2) > 2000 {
		return nil, BadRequest("广告脚本 2 不能超过 2000 个字符。")
	}

	ad1 := TrimToNil(req.AdScript1)
	ad2 := TrimToNil(req.AdScript2)
	now := time.Now().UTC()

	var existingID string
	err := s.store.DB.QueryRowContext(ctx,
		`SELECT id FROM transition_settings WHERE tenant_id = ? LIMIT 1`,
		tc.TenantID,
	).Scan(&existingID)
	if err == sql.ErrNoRows {
		_, err = s.store.DB.ExecContext(ctx,
			`INSERT INTO transition_settings (id, tenant_id, is_enabled, visitor_stay_seconds, admin_stay_seconds, ad_script_1, ad_script_2, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), tc.TenantID, boolToInt(req.IsEnabled), req.VisitorStaySeconds, req.AdminStaySeconds, ad1, ad2, s.store.TimeArg(now), s.store.TimeArg(now),
		)
	} else if err == nil {
		_, err = s.store.DB.ExecContext(ctx,
			`UPDATE transition_settings SET is_enabled = ?, visitor_stay_seconds = ?, admin_stay_seconds = ?, ad_script_1 = ?, ad_script_2 = ?, updated_at = ? WHERE id = ?`,
			boolToInt(req.IsEnabled), req.VisitorStaySeconds, req.AdminStaySeconds, ad1, ad2, s.store.TimeArg(now), existingID,
		)
	}
	if err != nil {
		return nil, err
	}

	return &TransitionSettingDTO{
		IsEnabled:          req.IsEnabled,
		VisitorStaySeconds: req.VisitorStaySeconds,
		AdminStaySeconds:   req.AdminStaySeconds,
		AdScript1:          ad1,
		AdScript2:          ad2,
	}, nil
}
