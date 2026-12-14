package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"time"
)

// RandomBase32 generates unpadded secrets and recovery codes using the OS CSPRNG.
func RandomBase32(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

// TOTP returns the six-digit RFC 6238 SHA-1 code, or empty for invalid secrets.
func TOTP(secret string, at time.Time) string {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil || len(key) == 0 {
		return ""
	}
	mac := hmac.New(sha1.New, key)
	mac.Write(binary.BigEndian.AppendUint64(nil, uint64(at.Unix()/30)))
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 15
	n := binary.BigEndian.Uint32(digest[offset:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1000000)
}

// VerifyTOTP allows one adjacent time step in either direction.
func VerifyTOTP(secret, code string, at time.Time) bool {
	if len(code) != 6 {
		return false
	}
	for i := -1; i <= 1; i++ {
		if hmac.Equal([]byte(TOTP(secret, at.Add(time.Duration(i)*30*time.Second))), []byte(code)) {
			return true
		}
	}
	return false
}
