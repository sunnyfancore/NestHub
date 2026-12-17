package services

import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/base64"
	"fmt"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/db"
	"nesthub/internal/models"
)

type SmtpConfigDTO struct {
	Host        string  `json:"host"`
	Port        int     `json:"port"`
	UseSsl      bool    `json:"useSsl"`
	Username    string  `json:"username"`
	HasPassword bool    `json:"hasPassword"`
	FromEmail   *string `json:"fromEmail"`
	FromName    *string `json:"fromName"`
}

type UpdateSmtpRequest struct {
	Host      *string `json:"host"`
	Port      int     `json:"port"`
	UseSsl    bool    `json:"useSsl"`
	Username  *string `json:"username"`
	Password  *string `json:"password"`
	FromEmail *string `json:"fromEmail"`
	FromName  *string `json:"fromName"`
}

type EmailService struct {
	store *db.Store
}

func NewEmailService(store *db.Store) *EmailService {
	return &EmailService{store: store}
}

func (s *EmailService) getRawSetting(ctx context.Context) (*models.SmtpSetting, error) {
	var cfg models.SmtpSetting
	var useSslRaw, createdRaw, updatedRaw any
	var password, fromEmail, fromName sql.NullString
	err := s.store.Read().QueryRowContext(ctx,
		`SELECT id, host, port, use_ssl, username, password, from_email, from_name, created_at, updated_at FROM smtp_settings LIMIT 1`,
	).Scan(&cfg.ID, &cfg.Host, &cfg.Port, &useSslRaw, &cfg.Username, &password, &fromEmail, &fromName, &createdRaw, &updatedRaw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg.UseSsl = db.ScanBool(useSslRaw)
	cfg.Password = db.NullStringPtr(password)
	cfg.FromEmail = db.NullStringPtr(fromEmail)
	cfg.FromName = db.NullStringPtr(fromName)
	return &cfg, nil
}

func (s *EmailService) IsConfigured(ctx context.Context) (bool, error) {
	cfg, err := s.getRawSetting(ctx)
	if err != nil {
		return false, err
	}
	return cfg != nil && strings.TrimSpace(cfg.Host) != "", nil
}

func (s *EmailService) GetSmtpConfig(ctx context.Context) (*SmtpConfigDTO, error) {
	cfg, err := s.getRawSetting(ctx)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		empty := ""
		defName := "NestHub"
		return &SmtpConfigDTO{
			Host:        "",
			Port:        465,
			UseSsl:      true,
			Username:    "",
			HasPassword: false,
			FromEmail:   &empty,
			FromName:    &defName,
		}, nil
	}
	hasPwd := cfg.Password != nil && strings.TrimSpace(*cfg.Password) != ""
	return &SmtpConfigDTO{
		Host:        cfg.Host,
		Port:        cfg.Port,
		UseSsl:      cfg.UseSsl,
		Username:    cfg.Username,
		HasPassword: hasPwd,
		FromEmail:   cfg.FromEmail,
		FromName:    cfg.FromName,
	}, nil
}

func (s *EmailService) SaveSmtpConfig(ctx context.Context, req UpdateSmtpRequest) error {
	existing, err := s.getRawSetting(ctx)
	if err != nil {
		return err
	}
	host := ""
	if req.Host != nil {
		host = strings.TrimSpace(*req.Host)
	}
	username := ""
	if req.Username != nil {
		username = strings.TrimSpace(*req.Username)
	}
	port := req.Port
	if port <= 0 {
		port = 465
	}
	fromEmail := TrimToNil(req.FromEmail)
	fromName := TrimToNil(req.FromName)
	now := time.Now().UTC()

	if existing == nil {
		var pwd *string
		if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
			v := *req.Password
			pwd = &v
		}
		_, err = s.store.DB.ExecContext(ctx,
			`INSERT INTO smtp_settings (id, host, port, use_ssl, username, password, from_email, from_name, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), host, port, boolToInt(req.UseSsl), username, pwd, fromEmail, fromName, s.store.TimeArg(now), s.store.TimeArg(now),
		)
		return err
	}

	pwd := existing.Password
	if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
		v := *req.Password
		pwd = &v
	}
	_, err = s.store.DB.ExecContext(ctx,
		`UPDATE smtp_settings SET host = ?, port = ?, use_ssl = ?, username = ?, password = ?, from_email = ?, from_name = ?, updated_at = ? WHERE id = ?`,
		host, port, boolToInt(req.UseSsl), username, pwd, fromEmail, fromName, s.store.TimeArg(now), existing.ID,
	)
	return err
}

func (s *EmailService) SendPasswordResetEmail(ctx context.Context, toEmail, resetToken, resetURL string) error {
	cfg, err := s.getRawSetting(ctx)
	if err != nil {
		return err
	}
	if cfg == nil || strings.TrimSpace(cfg.Host) == "" {
		return BadRequest("邮件服务未配置。")
	}

	link := fmt.Sprintf("%s?token=%s", strings.TrimRight(resetURL, "/"), url.QueryEscape(resetToken))
	htmlBody := fmt.Sprintf(`<div style="max-width:560px;margin:0 auto;padding:24px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#1e293b;">
  <h2 style="margin:0 0 16px;">NestHub 重置密码</h2>
  <p style="line-height:1.6;">您好，我们收到了您的密码重置请求。请点击下方按钮重置密码（链接有效期 30 分钟）：</p>
  <p style="margin:24px 0;"><a href="%s" style="display:inline-block;padding:12px 24px;background:#4f46e5;color:#fff;text-decoration:none;border-radius:8px;font-weight:600;">重置密码</a></p>
  <p style="font-size:13px;color:#64748b;word-break:break-all;">如果按钮无法点击，请复制链接到浏览器打开：%s</p>
  <p style="font-size:12px;color:#94a3b8;margin-top:24px;">如果这不是您的操作，请忽略此邮件。</p>
</div>`, link, link)

	return s.send(ctx, cfg, toEmail, "NestHub - 重置密码", htmlBody, true)
}

func (s *EmailService) SendTestEmail(ctx context.Context, toEmail string) error {
	toEmail = strings.TrimSpace(toEmail)
	if !IsValidEmail(toEmail) {
		return BadRequest("请输入有效的收件邮箱地址。")
	}
	cfg, err := s.getRawSetting(ctx)
	if err != nil {
		return err
	}
	if cfg == nil || strings.TrimSpace(cfg.Host) == "" {
		return BadRequest("邮件服务未配置，请先在安全设置中配置 SMTP。")
	}
	return s.send(ctx, cfg, toEmail, "NestHub - 邮件测试", "这是一封来自 NestHub 的测试邮件，如果您看到此邮件，说明邮件服务配置正确。", false)
}

func (s *EmailService) send(ctx context.Context, cfg *models.SmtpSetting, toEmail, subject, body string, isHTML bool) error {
	fromName := "NestHub"
	if cfg.FromName != nil && strings.TrimSpace(*cfg.FromName) != "" {
		fromName = strings.TrimSpace(*cfg.FromName)
	}
	fromAddr := strings.TrimSpace(cfg.Username)
	if cfg.FromEmail != nil && strings.TrimSpace(*cfg.FromEmail) != "" {
		fromAddr = strings.TrimSpace(*cfg.FromEmail)
	}
	if fromAddr == "" {
		return BadRequest("邮件发送失败：发件人邮箱地址未配置。")
	}

	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", cfg.Port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}

	if deadline, ok := ctx.Deadline(); ok {
		dialer.Deadline = deadline
	}
	var client *smtp.Client
	var err error
	if cfg.UseSsl && cfg.Port == 465 {
		tlsConn, dialErr := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12})
		if dialErr != nil {
			return BadRequest("邮件发送失败：" + dialErr.Error())
		}
		if deadline, ok := ctx.Deadline(); ok {
			_ = tlsConn.SetDeadline(deadline)
		}
		client, err = smtp.NewClient(tlsConn, cfg.Host)
	} else {
		rawConn, dialErr := dialer.DialContext(ctx, "tcp", addr)
		if dialErr != nil {
			return BadRequest("邮件发送失败：" + dialErr.Error())
		}
		if deadline, ok := ctx.Deadline(); ok {
			_ = rawConn.SetDeadline(deadline)
		}
		client, err = smtp.NewClient(rawConn, cfg.Host)
		if err == nil && cfg.UseSsl {
			if ok, _ := client.Extension("STARTTLS"); ok {
				if tlsErr := client.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); tlsErr != nil {
					_ = client.Close()
					return BadRequest("邮件发送失败：" + tlsErr.Error())
				}
			}
		}
	}
	if err != nil {
		return BadRequest("邮件发送失败：" + err.Error())
	}
	defer client.Close()

	if strings.TrimSpace(cfg.Username) != "" {
		pwd := ""
		if cfg.Password != nil {
			pwd = *cfg.Password
		}
		auth := smtp.PlainAuth("", cfg.Username, pwd, cfg.Host)
		if err := client.Auth(auth); err != nil {
			return BadRequest("邮件发送失败：" + err.Error())
		}
	}

	if err := client.Mail(fromAddr); err != nil {
		return BadRequest("邮件发送失败：" + err.Error())
	}
	if err := client.Rcpt(toEmail); err != nil {
		return BadRequest("邮件发送失败：" + err.Error())
	}

	w, err := client.Data()
	if err != nil {
		return BadRequest("邮件发送失败：" + err.Error())
	}

	contentType := "text/plain; charset=UTF-8"
	if isHTML {
		contentType = "text/html; charset=UTF-8"
	}
	encodedSubject := "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(subject)) + "?="
	encodedFromName := "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(fromName)) + "?="
	msg := fmt.Sprintf("From: %s <%s>\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\n\r\n%s\r\n",
		encodedFromName, fromAddr, toEmail, encodedSubject, contentType, base64.StdEncoding.EncodeToString([]byte(body)),
	)
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return BadRequest("邮件发送失败：" + err.Error())
	}
	if err := w.Close(); err != nil {
		return BadRequest("邮件发送失败：" + err.Error())
	}
	_ = client.Quit()
	return nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
