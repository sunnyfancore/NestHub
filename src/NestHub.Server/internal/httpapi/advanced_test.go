package httpapi_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"nesthub/internal/services"
	"strings"
	"testing"
)

type payload = map[string]any

func TestAdvancedSettings(t *testing.T) {
	_, store, c, h, _ := setupTestServer(t)
	jwt := testSession(t, h, c)
	call := func(method, path string, body any, status int) string {
		return string(expectJSON(t, h, method, path, jwt, body, status))
	}
	const widgets = "/api/portal/widgets"
	if !strings.Contains(call("GET", widgets, nil, 200), `"todos":[]`) {
		t.Fatal("defaults")
	}
	v := payload{"noteContent": "便签", "todos": []payload{{"id": "1", "text": "读书", "done": true}}}
	saved := call("PUT", widgets, v, 200)
	if saved != call("GET", widgets, nil, 200) || !strings.Contains(saved, "读书") {
		t.Fatal("widget persistence")
	}
	for _, invalid := range []payload{{"noteContent": strings.Repeat("字", 16001)}, {"todos": make([]services.Todo, 101)}, {"todos": []payload{{"text": strings.Repeat("字", 201)}}}} {
		call("PUT", widgets, invalid, 400)
	}
	call("PUT", widgets, payload{"todos": []payload{}, "noteContent": ""}, 200)
	const path = "/api/site/search-engines"
	engine := payload{"id": "abc-1", "name": "自定义", "urlTemplate": "https://example.org/?q={q}"}
	call("PUT", path, payload{"engines": []payload{engine}}, 200)
	if !strings.Contains(call("PUT", "/api/site", payload{"title": "测试"}, 200), "abc-1") {
		t.Fatal("nil erased engines")
	}
	for _, url := range []string{"ftp://example.org/{q}", "https://example.org/", "https://user@example.org/{q}", "https://example.org/{q}" + strings.Repeat("x", 512)} {
		engine["urlTemplate"] = url
		call("PUT", path, payload{"engines": []payload{engine}}, 400)
	}
	call("PUT", path, payload{"engines": []payload{}}, 200)
	if !strings.Contains(call("GET", "/api/site", nil, 200), `"customSearchEngines":[]`) {
		t.Fatal("clear")
	}
	var id string
	if err := store.DB.QueryRow("SELECT id FROM tenants WHERE email=?", c.SuperAdmin.Email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	b := payload{"categories": []any{}, "links": []payload{{"title": "恢复", "url": "https://example.org"}}}
	archive := payload{"tenants": payload{"a": b, id: payload{"categories": []any{}, "links": []any{}}}}
	const restore = "/api/admin/restore"
	if !strings.Contains(call("POST", restore+"/preview", archive, 200), `"selectedTenantId":"`+id+`"`) {
		t.Fatal("selection")
	}
	if !strings.Contains(call("POST", restore+"/preview?sourceTenantId=a", archive, 200), `"linksCount":1`) {
		t.Fatal("selection")
	}
	call("POST", restore, payload{"mode": "replace", "sourceTenantId": "absent", "backup": archive}, 400)
	if !strings.Contains(call("POST", restore, payload{"mode": "replace", "sourceTenantId": "a", "backup": archive}, 200), `"linksCreated":1`) {
		t.Fatal("restore")
	}
	if !strings.Contains(call("GET", "/api/admin/links/broken-icons", nil, 200), "missing") {
		t.Fatal("missing icon")
	}
	call("POST", "/api/admin/links/refresh-icons", payload{"linkIds": []string{"unknown"}}, 200)
}
func TestPasskeyCeremonies(t *testing.T) {
	_, _, cfg, h, _ := setupTestServer(t)
	jwt := testSession(t, h, cfg)
	cfg.App.PublicBaseUrl = "https://example.org"
	const path = "/api/auth/passkeys"
	enc := base64.RawURLEncoding.EncodeToString
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	client := func(route, kind, token string, body any) []byte {
		var opt struct{ Challenge string }
		if json.Unmarshal(expectJSON(t, h, "POST", path+route+"/options", token, body, 200), &opt) != nil || opt.Challenge == "" {
			t.Fatal("options")
		}
		b, _ := json.Marshal(payload{"type": "webauthn." + kind, "origin": cfg.App.PublicBaseUrl, "challenge": opt.Challenge})
		return b
	}
	hash := sha256.Sum256([]byte("example.org"))
	auth := append(hash[:], 65, 0, 0, 0, 0)
	auth = append(auth, make([]byte, 16)...)
	auth = append(auth, 0, 3, 1, 2, 3, 0xa5, 1, 2, 3, 0x26, 0x20, 1, 0x21, 0x58, 32)
	auth = append(auth, pub[1:33]...)
	auth = append(auth, 0x22, 0x58, 32)
	auth = append(auth, pub[33:]...)
	att := append([]byte("\xa3\x63fmt\x64none\x67attStmt\xa0\x68authData\x58"), byte(len(auth)))
	att = append(att, auth...)
	in := payload{"id": "AQID", "rawId": "AQID", "response": payload{"clientDataJSON": enc(client("/register", "create", jwt, nil)), "attestationObject": enc(att)}}
	var p services.Passkey
	if json.Unmarshal(expectJSON(t, h, "POST", path+"/register/verify", jwt, in, 200), &p) != nil || p.ID == "" {
		t.Fatal("registration")
	}
	login := func(count uint32, tamper bool, status int) {
		var body any
		if count == 2 {
			body = payload{"email": cfg.SuperAdmin.Email}
		}
		data := client("/login", "get", "", body)
		a := append(hash[:], 1, 0, 0, 0, 0)
		binary.BigEndian.PutUint32(a[33:], count)
		ch := sha256.Sum256(data)
		digest := sha256.Sum256(append(a, ch[:]...))
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		if tamper {
			sig[3] ^= 1
		}
		in["response"] = payload{"clientDataJSON": enc(data), "authenticatorData": enc(a), "signature": enc(sig)}
		res := expectJSON(t, h, "POST", path+"/login/verify", "", in, status)
		if status == 200 && !strings.Contains(string(res), `"token":`) {
			t.Fatal("no token")
		}
	}
	login(2, false, 200)
	expectJSON(t, h, "POST", path+"/login/verify", "", in, 401)
	login(3, true, 401)
	login(1, false, 401)
	expectJSON(t, h, "GET", path, jwt, nil, 200)
	expectJSON(t, h, "PATCH", path+"/"+p.ID, jwt, payload{"name": " "}, 400)
	if !strings.Contains(string(expectJSON(t, h, "PATCH", path+"/"+p.ID, jwt, payload{"name": "设备一"}, 200)), "设备一") {
		t.Fatal("rename")
	}
	expectJSON(t, h, "DELETE", path+"/"+p.ID, jwt, nil, 204)
}
