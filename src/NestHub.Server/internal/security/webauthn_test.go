package security

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"
)

func TestChallengeScope(t *testing.T) {
	var c Challenges
	const origin = "https://example.org"
	for _, mode := range []string{"valid", "expired", "cross", "origin", "kind"} {
		id := c.Issue("webauthn.get", origin, "account")
		if mode == "expired" {
			v := c.pending[id]
			v.expires = time.Now().Add(-time.Second)
			c.pending[id] = v
		}
		doc := map[string]any{"type": "webauthn.get", "challenge": id, "origin": origin, "crossOrigin": mode == "cross"}
		if mode == "origin" {
			doc["origin"] = "https://other.example.org"
		}
		if mode == "kind" {
			doc["type"] = "webauthn.create"
		}
		data, _ := json.Marshal(doc)
		in := Credential{ID: "AQID", RawID: "AQID"}
		in.Response.ClientDataJSON = web64.EncodeToString(data)
		_, owner, ok := c.Consume(in, "webauthn.get", origin)
		if owner != "account" || ok != (mode == "valid") {
			t.Fatal(mode)
		}
		if _, _, again := c.Consume(in, "webauthn.get", origin); again {
			t.Fatal("replay")
		}
	}
}
func TestInvalidCBOR(t *testing.T) {
	for _, raw := range []string{"", "\xbf", "\xa2\x01\x01\x01\x02", "\xa1\x41a\x00", "\x5a\xff\xff\xff\xff", "\x61\xff", "\x82\x01", "\x1a\x00", "\x1c", "\xa1\x01"} {
		d := decoder{[]byte(raw)}
		if _, ok := d.read(0); ok {
			t.Fatal("invalid CBOR accepted")
		}
	}
}
func TestRSAWebAuthn(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("example.org"))
	data := append(h[:], 65, 0, 0, 0, 0)
	data = append(data, make([]byte, 16)...)
	data = append(data, 0, 1, 1, 0xa4, 1, 3, 3, 0x39, 1, 0, 0x20, 0x59, 1, 0)
	data = append(data, k.N.Bytes()...)
	data = append(data, 0x21, 0x43, 1, 0, 1)
	obj := append([]byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x59"), byte(len(data)>>8), byte(len(data)))
	in := Credential{ID: "AQ"}
	in.Response.AttestationObject = web64.EncodeToString(append(obj, data...))
	key, count, ok := in.Registration("example.org")
	if !ok || count != 0 {
		t.Fatal("registration")
	}
	if _, _, ok = in.Registration("other.org"); ok {
		t.Fatal("rpId")
	}
	auth := append(h[:], 1, 0, 0, 0, 0)
	client := []byte("client")
	hash := sha256.Sum256(client)
	digest := sha256.Sum256(append(auth, hash[:]...))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	in.Response.AuthenticatorData = web64.EncodeToString(auth)
	in.Response.Signature = web64.EncodeToString(sig)
	if _, ok = in.Assertion("example.org", key, client, 0); !ok {
		t.Fatal("counterless assertion")
	}
	if _, ok = in.Assertion("example.org", key, client, 1); ok {
		t.Fatal("rollback")
	}
	if _, ok = in.Assertion("example.org", key, nil, 0); ok {
		t.Fatal("tamper")
	}
}
