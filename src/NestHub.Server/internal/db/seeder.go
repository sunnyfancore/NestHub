package db

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"nesthub/internal/config"
	"nesthub/internal/models"
	"nesthub/internal/security"
)

// Seed ensures the public tenant (+ default public navigation data) and SuperAdmin account exist.
func (s *Store) Seed(ctx context.Context, superAdmin config.SuperAdminConfig) error {
	now := time.Now().UTC()

	var publicExists int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE id = ?`, models.PublicTenantID).Scan(&publicExists); err != nil {
		return fmt.Errorf("check public tenant: %w", err)
	}
	if publicExists == 0 {
		if _, err := s.DB.ExecContext(ctx,
			`INSERT INTO tenants (id, name, is_active, is_super_admin, token_version, created_at, updated_at) VALUES (?, ?, 1, 0, 0, ?, ?)`,
			models.PublicTenantID, "公共导航", s.TimeArg(now), s.TimeArg(now),
		); err != nil {
			return fmt.Errorf("insert public tenant: %w", err)
		}

		if _, err := s.DB.ExecContext(ctx,
			`INSERT INTO site_settings (id, tenant_id, title, subtitle, logo_text, search_placeholder, footer_text, theme_name, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), models.PublicTenantID,
			"NestHub 公共导航",
			"为团队与设备准备的一站式导航门户",
			"N",
			"搜索链接、标题或分类名称...",
			"由 NestHub 管理维护",
			"default2",
			s.TimeArg(now), s.TimeArg(now),
		); err != nil {
			return fmt.Errorf("insert public site_settings: %w", err)
		}

		if err := s.seedPublicData(ctx, now); err != nil {
			return err
		}
	}

	var adminExists int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE is_super_admin = 1`).Scan(&adminExists); err != nil {
		return fmt.Errorf("check super admin: %w", err)
	}
	if adminExists > 0 {
		return nil
	}

	hash, err := security.HashPassword(superAdmin.Password)
	if err != nil {
		return fmt.Errorf("hash super admin password: %w", err)
	}
	displayName := strings.TrimSpace(superAdmin.DisplayName)
	if displayName == "" {
		displayName = "超级管理员"
	}
	email := strings.ToLower(strings.TrimSpace(superAdmin.Email))

	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO tenants (id, name, email, display_name, password_hash, token_version, is_active, is_super_admin, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, 1, 1, ?, ?)`,
		uuid.NewString(), displayName, email, displayName, hash, s.TimeArg(now), s.TimeArg(now),
	); err != nil {
		return fmt.Errorf("insert super admin: %w", err)
	}

	return nil
}

func (s *Store) seedPublicData(ctx context.Context, now time.Time) error {
	tid := models.PublicTenantID

	type seedFolder struct {
		id        string
		parentID  *string
		name      string
		desc      string
		icon      string
		sortOrder int
	}
	type seedLink struct {
		folderID  string
		title     string
		url       string
		sortOrder int
	}

	var folders []seedFolder
	var links []seedLink

	addFolder := func(parentID *string, name, desc, icon string, sortOrder int) string {
		id := uuid.NewString()
		folders = append(folders, seedFolder{id, parentID, name, desc, icon, sortOrder})
		return id
	}
	addLink := func(folderID, title, u string, sortOrder int) {
		links = append(links, seedLink{folderID, title, u, sortOrder})
	}

	catFav := addFolder(nil, "常用推荐", "最常访问的网站和服务", "star", 900)
	addLink(catFav, "百度", "https://www.baidu.com", 900)
	addLink(catFav, "哔哩哔哩", "https://www.bilibili.com", 890)
	addLink(catFav, "知乎", "https://www.zhihu.com", 880)
	addLink(catFav, "微博", "https://weibo.com", 870)
	addLink(catFav, "淘宝", "https://www.taobao.com", 860)
	addLink(catFav, "京东", "https://www.jd.com", 850)
	addLink(catFav, "GitHub", "https://github.com", 840)
	addLink(catFav, "高德地图", "https://www.amap.com", 830)

	catDev := addFolder(nil, "开发工具", "开发者常用工具和资源", "code", 800)

	catCodeHost := addFolder(&catDev, "代码托管", "代码托管和协作平台", "github-alt", 900)
	addLink(catCodeHost, "Gitee", "https://gitee.com", 900)
	addLink(catCodeHost, "GitHub", "https://github.com", 880)
	addLink(catCodeHost, "GitLab", "https://gitlab.com", 870)

	catAI := addFolder(&catDev, "AI 助手", "AI 编程和对话助手", "robot", 880)
	addLink(catAI, "DeepSeek", "https://chat.deepseek.com", 900)
	addLink(catAI, "通义千问", "https://tongyi.aliyun.com", 890)
	addLink(catAI, "Kimi", "https://kimi.moonshot.cn", 860)
	addLink(catAI, "智谱清言", "https://chatglm.cn", 850)

	catDocs := addFolder(&catDev, "文档参考", "编程文档和技术问答", "book", 870)
	addLink(catDocs, "掘金", "https://juejin.cn", 890)
	addLink(catDocs, "博客园", "https://www.cnblogs.com", 880)
	addLink(catDocs, "MDN Web Docs", "https://developer.mozilla.org", 850)

	catProd := addFolder(nil, "效率工具", "办公和团队协作工具", "check-square", 700)
	addLink(catProd, "飞书", "https://www.feishu.cn", 900)
	addLink(catProd, "钉钉", "https://www.dingtalk.com", 890)
	addLink(catProd, "语雀", "https://www.yuque.com", 880)
	addLink(catProd, "Notion", "https://www.notion.so", 840)

	catCloud := addFolder(nil, "云服务", "云计算和部署平台", "cloud", 650)
	addLink(catCloud, "阿里云", "https://www.aliyun.com", 900)
	addLink(catCloud, "腾讯云", "https://cloud.tencent.com", 890)
	addLink(catCloud, "Vercel", "https://vercel.com", 840)

	catLearning := addFolder(nil, "学习教育", "在线课程和技术学习平台", "graduation-cap", 600)
	addLink(catLearning, "极客时间", "https://time.geekbang.org", 900)
	addLink(catLearning, "LeetCode 力扣", "https://leetcode.cn", 880)
	addLink(catLearning, "菜鸟教程", "https://www.runoob.com", 870)

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	nowArg := s.TimeArg(now)
	for _, f := range folders {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO folders (id, tenant_id, parent_id, name, description, icon, sort_order, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			f.id, tid, f.parentID, f.name, f.desc, f.icon, f.sortOrder, nowArg, nowArg,
		); err != nil {
			return fmt.Errorf("seed folder %s: %w", f.name, err)
		}
	}
	for _, l := range links {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO bookmarks (id, tenant_id, folder_id, title, url, is_pinned, sort_order, click_count, check_status, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, 0, ?, 0, 0, ?, ?)`,
			uuid.NewString(), tid, l.folderID, l.title, l.url, l.sortOrder, nowArg, nowArg,
		); err != nil {
			return fmt.Errorf("seed bookmark %s: %w", l.title, err)
		}
	}

	return tx.Commit()
}
