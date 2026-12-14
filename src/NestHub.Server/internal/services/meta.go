package services

import (
	"context"
	"html"
	"regexp"
	"strings"
)

type Metadata struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Icons       []string `json:"icons"`
	blocked     bool
}

var titleTag = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
var metaTag = regexp.MustCompile(`(?i)<meta\b[^>]*>`)

func (m *Metadata) parse(body string) {
	if title := titleTag.FindStringSubmatch(body); title != nil {
		m.Title = strings.TrimSpace(html.UnescapeString(title[1]))
	}
	for _, tag := range metaTag.FindAllString(body, -1) {
		attrs := map[string]string{}
		for _, a := range reTagAttr.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(a[1])] = strings.TrimSpace(html.UnescapeString(a[2] + a[3] + a[4]))
		}
		if strings.EqualFold(attrs["name"], "description") && attrs["content"] != "" {
			m.Description = attrs["content"]
			return
		}
		if strings.EqualFold(attrs["property"], "og:description") || strings.EqualFold(attrs["name"], "og:description") {
			m.Description = attrs["content"]
		}
	}
}

// FetchMeta shares the icon discovery transport, redirect checks and HTML limit.
func (s *SiteIconService) FetchMeta(ctx context.Context, raw string) (*Metadata, error) {
	u, ok := IsWebIconURL(raw)
	if !ok {
		return nil, BadRequest("请输入有效的公网网址。")
	}
	c, cancel := context.WithTimeout(ctx, iconRequestTimeout)
	defer cancel()
	m := &Metadata{Icons: []string{}}
	select {
	case s.discoverSlots <- struct{}{}:
		defer func() { <-s.discoverSlots }()
	case <-c.Done():
		return m, nil
	}
	m.Icons = s.fetchAndParseIcons(c, u, m)
	if m.blocked {
		return nil, BadRequest("禁止访问非公网地址。")
	}
	return m, nil
}
