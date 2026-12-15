package security

import (
	"net/http"
	"time"
)

// SafeHTTPClient 仅连接验证后的公网地址，禁止跨站重定向携带凭据。
func SafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{DialContext: SafeDialContext(nil), DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
