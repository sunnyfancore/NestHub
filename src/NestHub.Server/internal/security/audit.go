package security

import (
	"context"
	"log/slog"
	"os"
)

type clientKey struct{}

var logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

// WithClientIP carries the verified peer through request and audit logging.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientKey{}, ip)
}

// ClientIP returns the resolved address or an empty string outside HTTP.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientKey{}).(string)
	return ip
}

// Audit accepts event metadata only. Never pass request bodies, URLs or errors.
func Audit(ctx context.Context, event string, attrs ...slog.Attr) {
	logger.LogAttrs(ctx, slog.LevelInfo, event, append(attrs, slog.String("client_ip", ClientIP(ctx)))...)
}
