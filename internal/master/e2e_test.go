package master

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/slave"
)

// fakeSteamCMD "downloads" a Valheim server that prints its arguments and runs
// until it is interrupted.
const fakeSteamCMD = `#!/bin/sh
dir="$2"
echo " Update state (0x61) downloading, progress: 42.00 (1 / 2)"
mkdir -p "$dir"
cat > "$dir/valheim_server.x86_64" <<'GAME'
#!/bin/sh
echo "HOME=$HOME"
echo "ARGS=$*"
trap 'echo saved; exit 0' INT TERM
while true; do sleep 0.1; done
GAME
chmod +x "$dir/valheim_server.x86_64"
printf '\033[0mSuccess! App '"'"'896660'"'"' fully installed.\n'
`

type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newBrowser(t *testing.T, ts *httptest.Server) *browser {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Transport: ts.Client().Transport}
	return &browser{t, ts.URL, c}
}

func (b *browser) read(resp *http.Response, err error) (int, string, string) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Request.URL.Path, string(body)
}

func (b *browser) get(path string) (int, string, string) {
	b.t.Helper()
	return b.read(b.c.Get(b.base + path))
}

func (b *browser) post(path string, kv ...string) (int, string, string) {
	b.t.Helper()
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return b.read(b.c.PostForm(b.base+path, v))
}

func want(t *testing.T, body, sub string) {
	t.Helper()
	if !strings.Contains(body, sub) {
		t.Fatalf("missing %q in:\n%s", sub, body)
	}
}

func startSlave(t *testing.T) (host, port, key, home string) {
	home, state := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "steamcmd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "steamcmd", "steamcmd.sh"), []byte(fakeSteamCMD), 0o755); err != nil {
		t.Fatal(err)
	}
	k, cert, err := slave.Identity(state, false)
	if err != nil {
		t.Fatal(err)
	}
	runner := slave.NewProcess()
	agent, err := slave.NewAgent(slave.Config{Home: home, State: state}, k.Token(), runner, "test")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(agent.Handler())
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	ts.StartTLS()
	t.Cleanup(func() {
		_ = runner.Stop(1001)
		ts.Close()
	})
	host, port, _ = net.SplitHostPort(ts.Listener.Addr().String())
	return host, port, k.String(), home
}

func TestWholeFlow(t *testing.T) {
	host, port, slaveKey, home := startSlave(t)

	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.CreateUser("chef", "chef@example.de", "correct-horse-1", RoleAdmin, false); err != nil {
		t.Fatal(err)
	}
	web, err := NewWeb(store, "https://panel.example.de:8443")
	if err != nil {
		t.Fatal(err)
	}
	mails := make(chan string, 5)
	web.send = func(_ MailConfig, to, _, text string) error { mails <- to + "\n" + text; return nil }
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()

	admin := newBrowser(t, ts)
	if _, p, _ := admin.get("/admin"); p != "/admin/login" {
		t.Fatal("admin area open without login:", p)
	}
	// First login forces the second factor.
	_, p, body := admin.post("/admin/login", "name", "chef", "password", "correct-horse-1")
	if p != "/admin/2fa" {
		t.Fatal("expected enrolment, got", p)
	}
	if _, p, _ := admin.get("/admin/slaves"); p != "/admin/2fa" {
		t.Fatal("admin pages reachable without second factor:", p)
	}
	secret := regexp.MustCompile(`value="([A-Z2-7]{32})"`).FindStringSubmatch(body)[1]
	_, p, _ = admin.post("/admin/2fa", "code", totpCode(secret, time.Now().Unix()/30))
	if p != "/admin" {
		t.Fatal("enrolment failed:", p)
	}

	// Wrong key is rejected, the right one stored.
	wrong := slaveKey[:len(slaveKey)-2] + "AA"
	if wrong == slaveKey {
		wrong = slaveKey[:len(slaveKey)-2] + "BB"
	}
	form := []string{"name", "Wien-1", "host", host, "port", port, "max", "16"}
	_, _, body = admin.post("/admin/slaves", append(form, "key", wrong)...)
	want(t, body, "msg err")
	_, p, body = admin.post("/admin/slaves", append(form, "key", slaveKey)...)
	want(t, body, "Der Slave ist gespeichert.")
	_, _, body = admin.get("/admin/slaves")
	want(t, body, "Verbunden")
	slaves, _ := store.Slaves()
	sid := strconv.FormatInt(slaves[0].ID, 10)

	// A user, who must change the start password.
	_, _, body = admin.post("/admin/accounts", "name", "lena", "email", "lena@example.de", "role", "user", "password", "start-password-1")
	want(t, body, "Der Account ist angelegt.")
	lena, _ := store.UserByName("lena")
	lid := strconv.FormatInt(lena.ID, 10)

	// Wizard.
	q := url.Values{"game": {"valheim"}, "step": {"3"}, "slave": {sid}, "ram": {"32"}, "name": {`Mid"gard; rm -rf`}, "owner": {lid}}
	_, _, body = admin.get("/admin/servers/new?" + q.Encode())
	want(t, body, "sind nur noch 16 GB frei")
	q.Set("ram", "4")
	_, _, body = admin.get("/admin/servers/new?" + q.Encode())
	want(t, body, `name="port_PORT"`)
	create := []string{"game", "valheim", "slave", sid, "ram", "4", "name", `Mid"gard; rm -rf`, "owner", lid, "port_PORT", "42456"}
	_, p, body = admin.post("/admin/servers", create...)
	if p != "/admin/server/1001" {
		t.Fatalf("server not created: %s\n%s", p, body)
	}
	waitFor(t, admin, "/admin/server/1001", "Gestoppt")
	_, _, body = admin.get("/admin/server/1001?log=install")
	want(t, body, "Success!")

	// The same ports cannot be assigned twice.
	_, _, body = admin.post("/admin/servers", create...)
	want(t, body, "schon an einen anderen Server vergeben")

	_, _, body = admin.post("/admin/server/1001/start")
	want(t, body, "Der Server wurde gestartet.")
	waitFor(t, admin, "/admin/server/1001", "ARGS=")
	_, _, body = admin.get("/admin/server/1001")
	want(t, body, "HOME="+filepath.Join(home, "server", "1001"))
	// The name stays one argument, nothing is run by a shell.
	want(t, body, "-name Mid&#34;gard; rm -rf -port 42456")

	// The user sees the server, but may not edit the command or reach /admin.
	user := newBrowser(t, ts)
	_, p, _ = user.post("/login", "name", "lena", "password", "start-password-1")
	if p != "/password" {
		t.Fatal("start password not forced to change:", p)
	}
	_, _, body = user.post("/password", "old", "start-password-1", "new", "my-own-password", "repeat", "my-own-password")
	want(t, body, "Das Passwort ist geändert.")
	_, _, body = user.get("/")
	want(t, body, "gard")
	_, _, body = user.get("/server/1001")
	want(t, body, "ARGS=")
	if strings.Contains(body, "<textarea") || strings.Contains(body, "Server löschen") {
		t.Fatal("user sees admin controls")
	}
	if code, _, _ := user.post("/server/1001/command", "command", "/bin/sh"); code != http.StatusForbidden {
		t.Fatal("user may change the start command:", code)
	}
	if code, _, _ := user.post("/server/1001/delete", "confirm", "1001"); code != http.StatusForbidden {
		t.Fatal("user may delete:", code)
	}
	if _, p, _ = user.get("/admin/accounts"); p != "/admin/login" {
		t.Fatal("user reaches admin area:", p)
	}
	// A user account cannot sign in as admin, nor an admin as user.
	_, _, body = newBrowser(t, ts).post("/admin/login", "name", "lena", "password", "my-own-password")
	want(t, body, "Anmeldung fehlgeschlagen.")
	_, _, body = newBrowser(t, ts).post("/login", "name", "chef", "password", "correct-horse-1")
	want(t, body, "Anmeldung fehlgeschlagen.")

	_, _, body = user.post("/server/1001/stop")
	want(t, body, "Der Server wurde gestoppt.")
	want(t, body, "saved")

	// Removing the assignment hides the server.
	admin.post("/admin/server/1001/access")
	if code, _, _ := user.get("/server/1001"); code != http.StatusNotFound {
		t.Fatal("unassigned server visible:", code)
	}

	// Password reset by mail, the link works once.
	anon := newBrowser(t, ts)
	_, _, body = anon.post("/forgot", "name", "lena@example.de")
	want(t, body, "Wenn es dazu einen Account gibt")
	var mail string
	select {
	case mail = <-mails:
	case <-time.After(5 * time.Second):
		t.Fatal("no mail sent")
	}
	token := regexp.MustCompile(`https://panel\.example\.de:8443/reset\?token=([\w-]+)`).FindStringSubmatch(mail)[1]
	_, p, _ = anon.post("/reset", "token", token, "new", "reset-password-1", "repeat", "reset-password-1")
	if p != "/login" {
		t.Fatal("reset failed:", p)
	}
	_, _, body = anon.post("/reset", "token", token, "new", "reset-password-2", "repeat", "reset-password-2")
	want(t, body, "abgelaufen oder wurde schon benutzt")
	if _, p, _ = user.get("/"); p != "/login" {
		t.Fatal("old session survived the reset:", p)
	}

	// Deleting the server removes its folder but keeps backups.
	backup := filepath.Join(home, "backups", "1001")
	_ = os.MkdirAll(backup, 0o755)
	_, p, _ = admin.post("/admin/server/1001/delete", "confirm", "1001")
	if p != "/admin/servers" {
		t.Fatal("delete failed:", p)
	}
	if _, err := os.Stat(filepath.Join(home, "server", "1001")); !os.IsNotExist(err) {
		t.Fatal("server folder still there")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatal("backups removed")
	}
	// IDs are never reused.
	_, p, _ = admin.post("/admin/servers", create...)
	if p != "/admin/server/1002" {
		t.Fatal("expected ID 1002, got", p)
	}
	waitFor(t, admin, p, "Gestoppt")

	// The last admin cannot be demoted.
	_, _, body = admin.post("/admin/accounts/1", "name", "chef", "email", "chef@example.de", "role", "user")
	want(t, body, "Der letzte Administrator")

	// Every page renders.
	for _, path := range []string{"/admin", "/admin/servers", "/admin/games", "/admin/games?q=rust", "/admin/slaves", "/admin/slaves/new",
		"/admin/slaves/" + sid, "/admin/accounts", "/admin/accounts/" + lid, "/admin/email", "/admin/log", "/admin/password",
		"/admin/servers/new", "/admin/servers/new?game=rust"} {
		code, _, body := admin.get(path)
		if code != 200 || !strings.Contains(body, "</html>") {
			t.Fatal(path, code)
		}
	}
	_, _, body = admin.post("/admin/email", "host", "mail.example.de", "port", "587", "mode", "starttls", "user", "panel",
		"password", "mail-secret", "from", "panel@example.de")
	want(t, body, "Gespeichert.")
	if strings.Contains(body, "mail-secret") {
		t.Fatal("mail password sent back to the browser")
	}

	// Cross-site form posts are refused.
	req, _ := http.NewRequest("POST", ts.URL+"/admin/accounts", strings.NewReader("name=evil"))
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := admin.c.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatal("cross-site post accepted", resp.StatusCode, err)
	}
}

func waitFor(t *testing.T, b *browser, path, sub string) {
	t.Helper()
	var body string
	for range 100 {
		if _, _, body = b.get(path); strings.Contains(body, sub) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %q:\n%s", sub, body)
}
