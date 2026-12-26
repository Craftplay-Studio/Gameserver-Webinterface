package master

import (
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var secretField = regexp.MustCompile(`value="([A-Z2-7]{32})"`)

// Users and administrators change password, e-mail address and authenticator
// on their own page.
func TestOwnAccount(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for _, u := range [][2]string{{"lena", RoleUser}, {"tom", RoleUser}, {"chef", RoleAdmin}} {
		if _, err := store.CreateUser(u[0], u[0]+"@example.de", "correct-horse-1", u[1], false); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetMailConfig(MailConfig{Host: "mail.example.de", From: "a@example.de"}); err != nil {
		t.Fatal(err)
	}
	web, err := NewWeb(store, "https://panel.example.de")
	if err != nil {
		t.Fatal(err)
	}
	mails := make(chan string, 9)
	web.send = func(_ MailConfig, to, subject, _ string) error { mails <- to + " " + subject; return nil }
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	code := func(secret string, off int64) string { return totpCode(secret, time.Now().Unix()/30+off) }

	user, other := newBrowser(t, ts), newBrowser(t, ts)
	for _, b := range []*browser{user, other} {
		if _, p, _ := b.post("/login", "name", "lena", "password", "correct-horse-1"); p != "/" {
			t.Fatal("login without authenticator:", p)
		}
	}
	_, _, body := user.get("/password")
	want(t, body, "Authentifikator einrichten")

	// E-mail address.
	_, _, body = user.post("/password/email", "email", "neu@example.de", "old", "falsch")
	want(t, body, "Das bisherige Passwort ist falsch.")
	_, _, body = user.post("/password/email", "email", "tom@", "old", "correct-horse-1")
	want(t, body, "msg err")
	_, _, body = user.post("/password/email", "email", "neu@example.de", "old", "correct-horse-1")
	want(t, body, "Die E-Mail-Adresse ist geändert.")
	if m := <-mails; !strings.HasPrefix(m, "lena@example.de ") {
		t.Fatal("notice went to", m)
	}
	if u, _ := store.UserByName("lena"); u.Email != "neu@example.de" || u.Role != RoleUser {
		t.Fatal(u)
	}

	// Authenticator: needs password and code, then ends other sessions.
	_, _, body = user.get("/password?app")
	secret := secretField.FindStringSubmatch(body)[1]
	_, _, body = user.post("/password/app", "code", code(secret, 0), "old", "falsch")
	want(t, body, "Das bisherige Passwort ist falsch.")
	_, _, body = user.post("/password/app", "code", "000", "old", "correct-horse-1")
	want(t, body, "Der Code passt nicht.")
	_, _, body = user.post("/password/app", "code", code(secret, -1), "old", "correct-horse-1")
	want(t, body, "Der Authentifikator ist eingerichtet.")
	if _, p, _ := other.get("/"); p != "/login" {
		t.Fatal("other session is still open:", p)
	}
	_, _, body = other.post("/login", "name", "lena", "password", "correct-horse-1")
	want(t, body, "braucht auch den Code")
	_, _, body = other.post("/login", "name", "lena", "password", "correct-horse-1", "code", code(secret, -1))
	want(t, body, "Anmeldung fehlgeschlagen.") // used before
	if _, p, _ := other.post("/login", "name", "lena", "password", "correct-horse-1", "code", code(secret, 0)); p != "/" {
		t.Fatal("login with code:", p)
	}
	_, _, body = user.post("/password/app-off", "old", "correct-horse-1")
	want(t, body, "Der Authentifikator ist abgeschaltet.")

	// Administrators can replace theirs, but not switch it off.
	admin := newBrowser(t, ts)
	_, _, body = admin.post("/admin/login", "name", "chef", "password", "correct-horse-1")
	first := secretField.FindStringSubmatch(body)[1]
	admin.post("/admin/2fa", "code", code(first, -1))
	_, _, body = admin.post("/admin/password/app-off", "old", "correct-horse-1")
	want(t, body, "brauchen immer einen Authentifikator")
	_, _, body = admin.get("/admin/password?app")
	second := secretField.FindStringSubmatch(body)[1]
	if second == first {
		t.Fatal("the new authenticator has the old secret")
	}
	_, _, body = admin.post("/admin/password/app", "code", code(second, -1), "old", "correct-horse-1")
	want(t, body, "Der Authentifikator ist eingerichtet.")
	next := newBrowser(t, ts)
	_, _, body = next.post("/admin/login", "name", "chef", "password", "correct-horse-1", "code", code(first, 1))
	want(t, body, "Anmeldung fehlgeschlagen.")
	if _, p, _ := next.post("/admin/login", "name", "chef", "password", "correct-horse-1", "code", code(second, 0)); p != "/admin" {
		t.Fatal("login with the new authenticator:", p)
	}

	// Looking through a user's eyes does not open their account page.
	lena, _ := store.UserByName("lena")
	_, _, _ = admin.post("/admin/accounts/" + strconv.FormatInt(lena.ID, 10) + "/view")
	for _, path := range []string{"/password/email", "/password/app", "/password/app-off"} {
		if _, p, _ := admin.post(path, "email", "x@example.de", "old", "correct-horse-1"); p != "/" {
			t.Fatal(path, "reachable while viewing:", p)
		}
	}
	_, p, body := admin.get("/admin/settings")
	want(t, body, "E-Mail-Server")
	if p != "/admin/slaves" {
		t.Fatal(p)
	}
}
