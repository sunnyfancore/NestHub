package services

import (
	"errors"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

type StatusError struct {
	Code    int
	Message string
}

func (e *StatusError) Error() string {
	return e.Message
}

func BadRequest(msg string) error {
	return &StatusError{Code: 400, Message: msg}
}

func Unauthorized(msg string) error {
	return &StatusError{Code: 401, Message: msg}
}

func Forbidden(msg string) error {
	return &StatusError{Code: 403, Message: msg}
}

func NotFound(msg string) error {
	return &StatusError{Code: 404, Message: msg}
}

func Conflict(msg string) error {
	return &StatusError{Code: 409, Message: msg}
}

func BadGateway(msg string) error {
	return &StatusError{Code: 502, Message: msg}
}

func ServiceUnavailable(msg string) error {
	return &StatusError{Code: 503, Message: msg}
}

func AsStatusError(err error) (*StatusError, bool) {
	var se *StatusError
	if errors.As(err, &se) {
		return se, true
	}
	return nil, false
}

func TrimToNil(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

func TrimString(s string) string {
	return strings.TrimSpace(s)
}

func IsValidUUID(s string) bool {
	_, err := uuid.Parse(strings.TrimSpace(s))
	return err == nil
}

func NormalizeUUID(s string) (string, bool) {
	parsed, err := uuid.Parse(strings.TrimSpace(s))
	if err != nil {
		return "", false
	}
	return parsed.String(), true
}

func IsValidEmail(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(s)
	return err == nil && strings.EqualFold(addr.Address, s) && strings.Contains(s, "@")
}

func NormalizeHTTPURL(raw *string, fieldName string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || !u.IsAbs() {
		return nil, BadRequest(fieldName + "仅支持 http 或 https 协议。")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, BadRequest(fieldName + "仅支持 http 或 https 协议。")
	}
	if strings.TrimSpace(u.Host) == "" {
		return nil, BadRequest(fieldName + "仅支持 http 或 https 协议。")
	}
	return &trimmed, nil
}

func IsSafeShareURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !u.IsAbs() {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	return strings.TrimSpace(u.Host) != ""
}

func RuneLen(s string) int {
	return utf8.RuneCountInString(s)
}

func FirstRuneUpper(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "N"
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return "N"
	}
	return strings.ToUpper(string(r))
}
