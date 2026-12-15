package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"nesthub/internal/db"
	"nesthub/internal/security"
	"net/http"
	"strings"
	"time"
)

type NotificationInput struct {
	Enabled, OnDeadLink, OnBackupFail, OnNewLogin, ClearWebhookURL bool
	WebhookType, WebhookURL, TelegramChatID, NotifyEmail           string
}

var notificationClient = security.SafeHTTPClient(10 * time.Second)

func loadNotifications(ctx context.Context, store *db.Store) (NotificationInput, error) {
	n := NotificationInput{WebhookType: "generic", OnDeadLink: true, OnBackupFail: true}
	e := store.Read().QueryRowContext(ctx, `SELECT enabled,webhook_type,COALESCE(webhook_url,''),COALESCE(telegram_chat_id,''),COALESCE(notify_email,''),on_dead_link,on_backup_fail,on_new_login FROM notification_settings WHERE id='global'`).Scan(&n.Enabled, &n.WebhookType, &n.WebhookURL, &n.TelegramChatID, &n.NotifyEmail, &n.OnDeadLink, &n.OnBackupFail, &n.OnNewLogin)
	if e == sql.ErrNoRows {
		e = nil
	}
	return n, e
}

// Notifications 隐藏路径和查询参数，防止泄漏机器人令牌。
func (s *AdminService) Notifications(ctx context.Context, in *NotificationInput) (any, error) {
	n, e := loadNotifications(ctx, s.store)
	if e != nil {
		return nil, e
	}
	if in != nil {
		if in.ClearWebhookURL {
			in.WebhookURL = ""
		} else if in.WebhookURL == "" {
			in.WebhookURL = n.WebhookURL
		}
		n = *in
		switch n.WebhookType {
		case "":
			n.WebhookType = "generic"
		case "generic", "bark", "feishu", "wecom", "wechat", "telegram":
		default:
			return nil, BadRequest("通知类型无效。")
		}
		if _, e = security.ValidatePublicHTTPURL(n.WebhookURL); n.WebhookURL != "" && (e != nil || !validWebURL(n.WebhookURL, 500)) {
			return nil, BadRequest("请输入公网通知地址。")
		}
		if RuneLen(n.TelegramChatID) > 120 || RuneLen(n.NotifyEmail) > 255 || n.NotifyEmail != "" && !IsValidEmail(n.NotifyEmail) {
			return nil, BadRequest("通知参数无效。")
		}
		_, e = s.store.DB.ExecContext(ctx, `REPLACE INTO notification_settings(id,enabled,webhook_type,webhook_url,telegram_chat_id,notify_email,on_dead_link,on_backup_fail,on_new_login,updated_at) VALUES('global',?,?,?,?,?,?,?,?,?)`, n.Enabled, n.WebhookType, n.WebhookURL, n.TelegramChatID, n.NotifyEmail, n.OnDeadLink, n.OnBackupFail, n.OnNewLogin, s.store.TimeArg(time.Now()))
		if e != nil {
			return nil, e
		}
	}
	masked := ""
	if u, e := security.ValidatePublicHTTPURL(n.WebhookURL); e == nil {
		masked = u.Scheme + "://" + u.Host + "/***"
	}
	return map[string]any{"enabled": n.Enabled, "webhookType": n.WebhookType, "hasWebhookUrl": n.WebhookURL != "", "webhookUrlMasked": masked, "telegramChatId": n.TelegramChatID, "notifyEmail": n.NotifyEmail, "onDeadLink": n.OnDeadLink, "onBackupFail": n.OnBackupFail, "onNewLogin": n.OnNewLogin}, nil
}

// webhook 仅发送固定告警文本，不含租户、链接、登录信息或异常详情。
func (n NotificationInput) webhook(ctx context.Context, msg string) bool {
	u, e := security.ValidatePublicHTTPURL(n.WebhookURL)
	if e != nil {
		return false
	}
	payload := map[string]any{"title": "NestHub", "message": msg}
	switch n.WebhookType {
	case "bark":
		payload = map[string]any{"title": "NestHub", "body": msg}
	case "feishu":
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": msg}}
	case "wecom", "wechat":
		payload = map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": msg}}
	case "telegram":
		if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/sendMessage") {
			u = u.JoinPath("sendMessage")
		}
		payload = map[string]any{"chat_id": n.TelegramChatID, "text": msg}
	}
	b, _ := json.Marshal(payload)
	req, e := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(b))
	if e != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, e := notificationClient.Do(req)
	if e != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode/100 == 2
}

// deliver 尝试所有已配置渠道，单个渠道失败也继续发送。
func (n NotificationInput) deliver(ctx context.Context, store *db.Store, msg string) bool {
	sent, ok := false, true
	if n.WebhookURL != "" {
		sent = true
		ok = n.webhook(ctx, msg)
	}
	if n.NotifyEmail != "" {
		mail := NewEmailService(store)
		cfg, e := mail.getRawSetting(ctx)
		if e != nil {
			return false
		}
		if cfg != nil && cfg.Host != "" {
			sent = true
			ok = mail.send(ctx, cfg, n.NotifyEmail, "NestHub", msg, false) == nil && ok
		}
	}
	return sent && ok
}

// TestNotification 使用已保存配置测试，即使定时通知尚未启用。
func (s *AdminService) TestNotification(ctx context.Context) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	n, e := loadNotifications(ctx, s.store)
	if e != nil {
		return nil, e
	}
	ok := n.deliver(ctx, s.store, "NestHub 测试通知")
	msg := "通知发送失败，请检查配置。"
	if ok {
		msg = "测试通知已发送。"
	}
	return map[string]any{"ok": ok, "message": msg}, nil
}

// notifyAsync 在独立超时上下文中检查开关。登录事件的 device 依次为租户、会话、IP 和 User-Agent。
func notifyAsync(store *db.Store, event string, device ...string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		n, e := loadNotifications(ctx, store)
		if e != nil || !n.Enabled {
			return
		}
		var msg string
		switch {
		case event == "dead" && n.OnDeadLink:
			msg = "NestHub 巡检发现失效链接。"
		case event == "backup" && n.OnBackupFail:
			msg = "NestHub 自动备份失败。"
		case event == "login" && n.OnNewLogin && len(device) == 4:
			var count int
			if store.Read().QueryRowContext(ctx, "SELECT COUNT(*) FROM user_sessions WHERE tenant_id=? AND id<>? AND ip=? AND user_agent=?", device[0], device[1], device[2], device[3]).Scan(&count) != nil || count != 0 {
				return
			}
			msg = "NestHub 检测到新 IP 或设备登录。"
		default:
			return
		}
		n.deliver(ctx, store, msg)
	}()
}
