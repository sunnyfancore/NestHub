package security

import (
	"encoding/base32"
	"testing"
	"time"
)

func TestRFC6238(t *testing.T) {
	secret := base32.StdEncoding.EncodeToString([]byte("12345678901234567890"))
	for timestamp, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		at := time.Unix(timestamp, 0)
		if TOTP(secret, at) != want {
			t.Fatal(timestamp)
		}
		for d := -2; d <= 2; d++ {
			if VerifyTOTP(secret, want, at.Add(time.Duration(d)*30*time.Second)) != (d >= -1 && d <= 1) {
				t.Fatal(timestamp, d)
			}
		}
	}
	if VerifyTOTP("", "", time.Now()) {
		t.Fatal("invalid secret")
	}
}
