package master

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// phone talks to the master like the Android app.
type phone struct {
	t   *testing.T
	ts  *httptest.Server
	key string
}

func (p *phone) do(method, path string, kv ...string) (int, map[string]any) {
	p.t.Helper()
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	req, _ := http.NewRequest(method, p.ts.URL+"/api/v1/"+path, strings.NewReader(v.Encode()))
	if method == "POST" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if p.key != "" {
		req.Header.Set("Authorization", "Bearer "+p.key)
	}
	resp, err := p.ts.Client().Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			p.t.Fatal(path, err)
		}
	}
	return resp.StatusCode, out
}

func (p *phone) ok(want string, method, path string, kv ...string) map[string]any {
	p.t.Helper()
	code, out := p.do(method, path, kv...)
	if msg, _ := out["ok"].(string); code != 200 || !strings.Contains(msg, want) {
		p.t.Fatalf("%s: %d %v", path, code, out)
	}
	return out
}

func (p *phone) fails(status int, want string, method, path string, kv ...string) {
	p.t.Helper()
	code, out := p.do(method, path, kv...)
	if msg, _ := out["error"].(string); code != status || !strings.Contains(msg, want) {
		p.t.Fatalf("%s: %d %v", path, code, out)
	}
}

func (p *phone) login(kv ...string) *phone {
	p.t.Helper()
	q := &phone{t: p.t, ts: p.ts}
	q.key, _ = q.ok("", "POST", "login", kv...)["key"].(string)
	if q.key == "" {
		p.t.Fatal("no key")
	}
	return q
}

// appFlow is a part of TestWholeFlow: lena may start the server 1001, chef is
// the administrator.
func appFlow(t *testing.T, ts *httptest.Server, store *Store, admin, user *browser, lid string) {
	anon := &phone{t: t, ts: ts}
	if _, out := anon.do("GET", "hello"); out["app"] != "gameserver-webinterface" || out["version"] != nil {
		t.Fatal(out)
	}
	anon.fails(401, "neu an", "GET", "home")
	anon.fails(401, "neu an", "POST", "server/1001/start")
	anon.fails(422, "Anmeldung fehlgeschlagen.", "POST", "login", "name", "lena", "password", "falsch")
	anon.fails(422, "Administratoren brauchen auch den Code", "POST", "login", "name", "chef", "password", "correct-horse-1")

	lena := anon.login("name", "lena", "password", "my-own-password", "device", "Pixel von Lena")
	_, home := lena.do("GET", "home")
	list := home["servers"].([]any)
	if v := list[0].(map[string]any); len(list) != 1 || home["role"] != "user" || home["slaves"] != nil || v["id"] != 1001.0 || v["may"] != true || v["owner"] != nil {
		t.Fatal(home)
	}
	lena.ok("Der Server wurde gestartet.", "POST", "server/1001/start")
	if _, v := lena.do("GET", "server/1001"); v["kind"] != "running" || v["console"] != true || v["install"] != false {
		t.Fatal(v)
	}
	var log map[string]any
	for range 50 {
		if _, log = lena.do("GET", "server/1001/log?kind=install"); len(log["lines"].([]any)) > 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if b, _ := json.Marshal(log); log["kind"] != "server" || !strings.Contains(string(b), "ARGS=") {
		t.Fatal(log)
	}
	if code, out := lena.do("GET", "server/1001/players"); code != 200 || out["running"] != true {
		t.Fatal(code, out)
	}
	if code, out := lena.do("GET", "server/1001/usage?hours=1"); code != 200 || out["step"] == nil {
		t.Fatal(code, out)
	}
	lena.ok("Erledigt.", "POST", "bulk", "do", "stop", "id", "1001")

	// The rights are the same as in the browser.
	for _, a := range []string{"command", "delete", "access", "update"} {
		if code, _ := lena.do("POST", "server/1001/"+a, "command", "/bin/sh", "confirm", "1001"); code != http.StatusForbidden {
			t.Fatal(a, code)
		}
	}
	lena.fails(404, "keinen Zugriff", "GET", "server/1002")
	// The key is no cookie for the pages, and a cookie no key for the app.
	if _, p, _ := admin.get("/api/v1/home"); p != "/api/v1/home" {
		t.Fatal(p)
	}
	if code, _, _ := admin.get("/api/v1/home"); code != 401 {
		t.Fatal("cookie works for the app:", code)
	}

	// Administrators need the code and see everything.
	chef, _ := store.UserByName("chef")
	secret, _ := store.Open(chef.TOTP)
	boss := anon.login("name", "chef", "password", "correct-horse-1", "code", totpCode(secret, time.Now().Unix()/30+1))
	_, home = boss.do("GET", "home")
	if sl := home["slaves"].([]any); home["role"] != "admin" || len(sl) != 1 || len(sl[0].(map[string]any)["load"].([]any)) != 4 {
		t.Fatal(home)
	}
	if _, log = boss.do("GET", "server/1001/log?kind=install"); log["kind"] != "install" {
		t.Fatal(log)
	}

	// Devices: list, sign out one, expiry.
	tablet := anon.login("name", "lena", "password", "my-own-password", "device", strings.Repeat("ü", 99))
	_, acc := lena.do("GET", "account")
	devs := acc["devices"].([]any)
	if len(devs) != 2 || len([]rune(devs[0].(map[string]any)["name"].(string))) != maxAppName {
		t.Fatal(devs)
	}
	lena.ok("Das Gerät ist abgemeldet.", "POST", "account/device", "id", "3")
	boss.fails(422, "schon abgemeldet", "POST", "account/device", "id", "1") // lena's
	tablet = anon.login("name", "lena", "password", "my-own-password")

	// A new password signs out the others, not this one.
	lena.fails(422, "Das bisherige Passwort ist falsch.", "POST", "account/password", "old", "x", "new", "my-own-password", "repeat", "my-own-password")
	lena.ok("Das Passwort ist geändert.", "POST", "account/password", "old", "my-own-password", "new", "my-own-password", "repeat", "my-own-password")
	tablet.fails(401, "", "GET", "home")
	if _, p, _ := user.get("/"); p != "/login" {
		t.Fatal("the browser is still signed in")
	}
	user.post("/login", "name", "lena", "password", "my-own-password")
	if code, _ := lena.do("GET", "home"); code != 200 {
		t.Fatal(code)
	}
	if _, err := store.db.Exec("UPDATE users SET must_change=1 WHERE name='lena'"); err != nil {
		t.Fatal(err)
	}
	lena.fails(403, "eigenes Passwort", "GET", "home")
	lena.fails(403, "eigenes Passwort", "POST", "server/1001/start")
	lena.fails(403, "eigenes Passwort", "POST", "account/email")
	if _, err := store.db.Exec("UPDATE users SET must_change=0 WHERE name='lena'"); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour).Unix()
	if _, err := store.db.Exec("UPDATE devices SET used=?", old); err != nil {
		t.Fatal(err)
	}
	boss.fails(401, "", "GET", "home") // 7 days
	if code, _ := lena.do("GET", "home"); code != 200 {
		t.Fatal("30 days for users", code)
	}

	// The administrator signs out a user's phone in the browser.
	_, _, body := admin.get("/admin/accounts/" + lid)
	want(t, body, "Pixel von Lena")
	_, _, body = admin.post("/admin/accounts/"+lid+"/devices-off", "id", "0")
	want(t, body, "Abgemeldet.")
	lena.fails(401, "", "GET", "home")

	lena = anon.login("name", "lena", "password", "my-own-password")
	lena.ok("Abgemeldet.", "POST", "logout")
	lena.fails(401, "", "GET", "home")
	if _, err := store.db.Exec("UPDATE users SET totp_step=0 WHERE name='chef'"); err != nil {
		t.Fatal(err)
	}
}
