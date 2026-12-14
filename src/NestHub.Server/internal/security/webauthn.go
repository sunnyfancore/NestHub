package security

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"sync"
	"time"
)

var web64 = base64.RawURLEncoding.Strict()

type challenge struct {
	kind, origin, tenant string
	expires              time.Time
}
type Challenges struct {
	mu      sync.Mutex
	pending map[string]challenge
}

// Issue binds a random challenge to a ceremony and optionally a tenant.
func (c *Challenges) Issue(kind, origin, tenant string) string {
	var b [32]byte
	rand.Read(b[:])
	id := web64.EncodeToString(b[:])
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil {
		c.pending = map[string]challenge{}
	}
	now := time.Now()
	for k, v := range c.pending {
		if !now.Before(v.expires) {
			delete(c.pending, k)
		}
	}
	if len(c.pending) >= 10000 {
		return ""
	}
	c.pending[id] = challenge{kind, origin, tenant, now.Add(5 * time.Minute)}
	return id
}

type Credential struct {
	Name, ID, RawID string
	Response        struct{ ClientDataJSON, AttestationObject, AuthenticatorData, Signature, UserHandle string }
}

// Consume removes the challenge even on an invalid ceremony. The returned tenant
// is empty only for discoverable login.
func (c *Challenges) Consume(in Credential, kind, origin string) ([]byte, string, bool) {
	raw, err := web64.DecodeString(in.Response.ClientDataJSON)
	var cd struct {
		Type, Challenge, Origin string
		CrossOrigin             bool
	}
	if err != nil || json.Unmarshal(raw, &cd) != nil {
		return nil, "", false
	}
	c.mu.Lock()
	v, ok := c.pending[cd.Challenge]
	delete(c.pending, cd.Challenge)
	c.mu.Unlock()
	id, e := web64.DecodeString(in.ID)
	return raw, v.tenant, ok && time.Now().Before(v.expires) && v.kind == kind && cd.Type == kind && cd.Origin == origin && origin == v.origin && !cd.CrossOrigin && in.ID == in.RawID && len(id) > 0 && len(in.ID) <= 512 && e == nil && web64.EncodeToString(id) == in.ID
}
func validAuth(data []byte, rp string, create bool) bool {
	hash := sha256.Sum256([]byte(rp))
	return len(data) >= 37 && bytes.Equal(data[:32], hash[:]) && data[32]&1 != 0 && (data[32]&0x40 != 0) == create && (data[32]&0x10 == 0 || data[32]&8 != 0)
}
func extensionsOK(d *decoder, flags byte) bool {
	return (flags&128 == 0 || d.object() != nil) && len(d.data) == 0
}

// Accept only the advertised algorithm and key type pairs.
func publicKey(m cborMap) any {
	switch {
	case m[1] == 2 && m[3] == -7 && m[-1] == 1:
		x, _ := m[-2].([]byte)
		y, _ := m[-3].([]byte)
		if len(x) == 32 && len(y) == 32 {
			key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
			if err == nil {
				return key
			}
		}
	case m[1] == 3 && m[3] == -257:
		n, _ := m[-1].([]byte)
		e, _ := m[-2].([]byte)
		if len(n) >= 256 && len(n) <= 512 && len(e) <= 4 {
			mod := new(big.Int).SetBytes(n)
			exp := new(big.Int).SetBytes(e).Int64()
			if mod.BitLen() >= 2048 && mod.Bit(0) == 1 && exp >= 3 && exp <= 2147483647 && exp%2 == 1 {
				return &rsa.PublicKey{N: mod, E: int(exp)}
			}
		}
	}
	return nil
}

// Registration validates fmt=none attestation and returns a PKIX PEM public key.
func (in Credential) Registration(rp string) (string, uint32, bool) {
	b, err := web64.DecodeString(in.Response.AttestationObject)
	d := decoder{b}
	m := d.object()
	att, _ := m["attStmt"].(cborMap)
	a, _ := m["authData"].([]byte)
	if err != nil || len(d.data) != 0 || m["fmt"] != "none" || att == nil || len(att) != 0 || !validAuth(a, rp, true) || len(a) < 55 {
		return "", 0, false
	}
	d.data = a[55:]
	id := d.take(int(binary.BigEndian.Uint16(a[53:55])))
	if len(id) == 0 || web64.EncodeToString(id) != in.ID {
		return "", 0, false
	}
	key := publicKey(d.object())
	if key == nil || !extensionsOK(&d, a[32]) {
		return "", 0, false
	}
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		return "", 0, false
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), binary.BigEndian.Uint32(a[33:]), true
}

// Assertion checks the signed authenticator bytes and monotonic nonzero counter.
func (in Credential) Assertion(rp, key string, client []byte, old uint32) (uint32, bool) {
	a, err := web64.DecodeString(in.Response.AuthenticatorData)
	if err != nil || !validAuth(a, rp, false) || !extensionsOK(&decoder{a[37:]}, a[32]) {
		return 0, false
	}
	count := binary.BigEndian.Uint32(a[33:])
	if (count != 0 || old != 0) && count <= old {
		return 0, false
	}
	sig, err := web64.DecodeString(in.Response.Signature)
	block, _ := pem.Decode([]byte(key))
	if block == nil || err != nil {
		return 0, false
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return 0, false
	}
	ch := sha256.Sum256(client)
	digest := sha256.Sum256(append(a, ch[:]...))
	switch p := pub.(type) {
	case *ecdsa.PublicKey:
		return count, ecdsa.VerifyASN1(p, digest[:], sig)
	case *rsa.PublicKey:
		return count, rsa.VerifyPKCS1v15(p, crypto.SHA256, digest[:], sig) == nil
	}
	return 0, false
}
