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

// fakeSteamCMD "downloads" game servers that print their arguments, echo console
// input and run until interrupted. It follows the script like SteamCMD does.
const fakeSteamCMD = `#!/bin/sh
script="$2"
dir=$(sed -n 's/^force_install_dir "\(.*\)"$/\1/p' "$script")
grep '^login' "$script"
echo "$(stat -c %a "$script") $(grep '^login' "$script")" >> "$HOME/logins"
echo " Update state (0x61) downloading, progress: 42.00 (1 / 2)"
item=$(sed -n 's/^workshop_download_item [0-9]* \([0-9]*\).*/\1/p' "$script")
if [ -n "$item" ]; then
  app=$(sed -n 's/^workshop_download_item \([0-9]*\).*/\1/p' "$script")
  d="$dir/steamapps/workshop/content/$app/$item"
  mkdir -p "$d/Addons" "$d/Keys"
  echo pbo > "$d/Addons/Big.pbo"
  echo key > "$d/Keys/Mod.bikey"
  printf '\033[0mSuccess. Downloaded item %s to "%s"\n' "$item" "$d"
  exit 0
fi
app=$(sed -n 's/^app_update \([0-9]*\).*/\1/p' "$script")
mkdir -p "$dir"
for bin in valheim_server.x86_64 DayZServer; do
cat > "$dir/$bin" <<'GAME'
#!/bin/sh
echo "HOME=$HOME"
echo "ARGS=$*"
trap 'echo saved; exit 0' INT TERM
while true; do
  if read -r line; then echo "CMD=$line"; else sleep 0.1; fi
done
GAME
chmod +x "$dir/$bin"
done
[ -f "$dir/serverDZ.cfg" ] || printf 'hostname = "DayZ";\nmaxPlayers = 60;\n' > "$dir/serverDZ.cfg"
printf '\033[0mSuccess! App '"'"'%s'"'"' fully installed.\n' "$app"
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
		_ = runner.Stop(1002)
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
	want(t, body, "Der Benutzer ist angelegt.")
	lena, _ := store.UserByName("lena")
	lid := strconv.FormatInt(lena.ID, 10)

	// Wizard.
	q := url.Values{"game": {"valheim"}, "step": {"3"}, "slave": {sid}, "ram": {"32"}, "name": {`Mid"gard; rm -rf`}, "owner": {lid}}
	_, _, body = admin.get("/admin/servers/new?" + q.Encode())
	want(t, body, "darf ein Server höchstens 16 GB bekommen")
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
	// The game does not get the name from the interface.
	want(t, body, "-name Valheim 1001 -port 42456")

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

	appFlow(t, ts, store, admin, user, lid)
	stage2(t, admin, user, web, home, sid, lid)
	stage3(t, admin, user, web, home)
	stage4(t, admin, home, sid)
	stage5(t, admin, user, web, sid, lid)
	stage6(t, admin, user, home)

	// An administrator can look through a user's eyes and stays admin.
	_, p, body = admin.post("/admin/accounts/" + lid + "/view")
	if p != "/" {
		t.Fatal("view as user:", p)
	}
	want(t, body, "Zurück zum Admin")
	_, _, body = admin.get("/server/1001")
	if strings.Contains(body, "Server löschen") || strings.Contains(body, "tab=files") || strings.Contains(body, "Mein Konto") {
		t.Fatal("view as user shows more than the user sees")
	}
	if _, p, _ = admin.get("/password"); p != "/" {
		t.Fatal("password page reachable while viewing:", p)
	}
	if code, _, _ := admin.get("/admin/accounts"); code != 200 {
		t.Fatal("admin session lost", code)
	}
	if _, p, _ = admin.post("/logout"); p != "/admin/accounts" {
		t.Fatal("back to admin:", p)
	}
	if _, p, _ = admin.get("/"); p != "/login" {
		t.Fatal("view still open:", p)
	}
	if code, _, _ := user.post("/admin/accounts/" + lid + "/view"); code == 200 {
		if _, p, _ = user.get("/admin"); p != "/admin/login" {
			t.Fatal("user reached the admin area")
		}
	}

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
	if p != "/admin/server/1005" {
		t.Fatal("expected ID 1005, got", p)
	}
	waitFor(t, admin, p, "Gestoppt")

	// The last admin cannot be demoted.
	_, _, body = admin.post("/admin/accounts/1", "name", "chef", "email", "chef@example.de", "role", "user")
	want(t, body, "Der letzte Administrator")

	// Every page renders.
	for _, path := range []string{"/admin", "/admin/servers", "/admin/games", "/admin/games?q=rust", "/admin/slaves", "/admin/slaves/new",
		"/admin/slaves/" + sid, "/admin/accounts", "/admin/accounts/" + lid, "/admin/email", "/admin/log", "/admin/password",
		"/admin/servers/new", "/admin/servers/new?game=rust", "/admin/steam",
		"/admin/servers/new?game=custom&appid=222860", "/admin/server/1003", "/admin/server/1003?tab=admin", "/admin/extras", "/admin/updates"} {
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

func stage2(t *testing.T, admin, user *browser, web *Web, home, sid, lid string) {
	t.Helper()
	const base = "/admin/server/1001"
	dir := filepath.Join(home, "server", "1001")

	// The owner may change settings and mods, not files, backups or updates.
	_, _, body := user.get("/server/1001")
	want(t, body, "tab=settings")
	if strings.Contains(body, "tab=files") || strings.Contains(body, "tab=backups") {
		t.Fatal("user sees tabs without permission")
	}
	for _, action := range []string{"file", "backup", "restore", "update", "account", "reinstall"} {
		if code, _, _ := user.post("/server/1001/"+action, "path", "a.cfg"); code != http.StatusForbidden {
			t.Fatal("user may", action, code)
		}
	}
	if code, _, _ := user.get("/server/1001/backup/x"); code != http.StatusForbidden {
		t.Fatal("user may download backups", code)
	}

	user.post("/server/1001/start")

	// Console input reaches the running server.
	_, _, body = user.post("/server/1001/console", "line", "say hallo")
	want(t, body, "Befehl gesendet.")
	waitFor(t, user, "/server/1001", "CMD=say hallo")
	_, _, body = user.get("/server/1001/log")
	want(t, body, "CMD=say hallo")

	// Settings edit single arguments of the start command.
	_, _, body = user.get("/server/1001?tab=settings")
	want(t, body, "Server-Passwort")
	_, _, body = user.post("/server/1001/settings", "f1", "+quit")
	want(t, body, "msg err")
	_, _, body = user.post("/server/1001/settings", "f1", "neues-passwort", "f3", "0")
	want(t, body, "Gespeichert.")
	// The name in the game is a setting, the one in the interface is not.
	_, _, body = user.get("/server/1001?tab=settings")
	want(t, body, `value="Valheim 1001"`)
	_, _, body = user.post("/server/1001/settings", "f0", `Mid gard; rm -rf`)
	want(t, body, "Gespeichert.")
	if code, _, _ := user.post("/server/1001/rename", "name", "x"); code != http.StatusForbidden {
		t.Fatal("user may rename the server", code)
	}
	_, _, body = admin.post(base+"/rename", "name", " Neuer Panelname ")
	want(t, body, "<h1>Neuer Panelname</h1>")
	if v, _ := web.store.Server(1001); v.Name != "Neuer Panelname" || !strings.Contains(v.Command, `Mid gard; rm -rf`) || strings.Contains(v.Command, "Panel") {
		t.Fatal(v)
	}
	_, _, body = admin.get(base + "?tab=start")
	want(t, body, `-password neues-passwort`)
	want(t, body, `-public 0`)

	// Config editor: only configuration files inside the server folder.
	_, _, body = admin.post(base+"/file", "path", "saves/admin.txt", "content", "a\r\nb")
	want(t, body, "Gespeichert.")
	if b, _ := os.ReadFile(filepath.Join(dir, "saves", "admin.txt")); string(b) != "a\nb" {
		t.Fatalf("file content %q", b)
	}
	for _, bad := range []string{"../../x.cfg", "/etc/passwd.cfg", "valheim_server.x86_64", "link/x.cfg"} {
		_ = os.Symlink("/tmp", filepath.Join(dir, "link"))
		_, _, body = admin.post(base+"/file", "path", bad, "content", "x")
		want(t, body, "msg err")
	}
	_, _, body = admin.get(base + "?tab=files&path=saves/admin.txt")
	want(t, body, "a\nb</textarea>")

	// A backup restarts the server, which must use the current settings.
	_, _, body = user.get("/server/1001")
	if strings.Contains(body, "-password neues-passwort") {
		t.Fatal("settings applied without a restart")
	}

	// Backup, change, restore. The server runs again afterwards.
	_, _, body = admin.post(base + "/backup")
	want(t, body, "Das Backup wird erstellt.")
	name := regexp.MustCompile(`1001_[\d_-]+\.tar\.gz`)
	waitFor(t, admin, base+"?tab=backups", ".tar.gz")
	waitFor(t, admin, base, "Läuft")
	_, _, body = admin.get(base + "?tab=backups")
	backup := name.FindString(body)
	if err := os.WriteFile(filepath.Join(dir, "saves", "admin.txt"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, data := admin.get(base + "/backup/" + backup)
	if code != 200 || len(data) < 100 || data[:2] != "\x1f\x8b" {
		t.Fatal("download", code, len(data))
	}
	_, _, body = admin.post(base+"/restore", "name", backup)
	want(t, body, "Häkchen")
	_, _, body = admin.post(base+"/restore", "name", "../../x.tar.gz", "sure", "1")
	want(t, body, "msg err")
	_, _, body = admin.post(base+"/restore", "name", backup, "sure", "1")
	want(t, body, "Das Backup wird wiederhergestellt.")
	waitFor(t, admin, base, "Läuft")
	if b, _ := os.ReadFile(filepath.Join(dir, "saves", "admin.txt")); string(b) != "a\nb" {
		t.Fatalf("not restored: %q", b)
	}
	if l, err := os.Readlink(filepath.Join(dir, "link")); err != nil || l != "/tmp" {
		t.Fatal("symlink not restored", l, err)
	}

	waitFor(t, admin, base, "-password neues-passwort")

	// Update with a backup first.
	_, _, body = admin.post(base+"/update", "backup", "1")
	want(t, body, "Das Update läuft.")
	waitFor(t, admin, base+"?tab=backups", "_update.tar.gz")
	waitFor(t, admin, base, "Läuft")

	// A game that needs a Steam account, with Workshop mods.
	web.workshop = func(ids []uint64) (map[uint64]workshopItem, error) {
		return map[uint64]workshopItem{1559212036: {Title: "CF", AppID: 221100, Updated: 100}, 5: {Title: "Falsch", AppID: 4000, Updated: 1}}, nil
	}
	web.collections = func([]uint64) (map[uint64][]uint64, error) {
		return map[uint64][]uint64{77: {1559212036}}, nil
	}
	web.browse = func(app int, query, sort string, page int) ([]uint64, error) {
		if app != 221100 || page != 1 || (query == "cf") != (sort == "textsearch") {
			t.Errorf("search for %d %q %s %d", app, query, sort, page)
		}
		return []uint64{5, 1559212036}, nil
	}
	create := []string{"slots", "20", "game", "dayz", "slave", sid, "ram", "4", "name", "Chernarus", "owner", lid, "port_PORT", "42302", "port_QUERYPORT", "42316"}
	_, _, body = admin.post("/admin/servers", create...)
	want(t, body, "braucht einen Steam-Zugang")
	_, _, body = admin.post("/admin/steam", "label", "Serverkonto", "user", "craft_server", "password", "streng geheim!")
	want(t, body, "Gespeichert.")
	if strings.Contains(body, "streng geheim") {
		t.Fatal("Steam password sent to the browser")
	}
	_, p, body := admin.post("/admin/servers", append(create, "account", "1")...)
	if p != "/admin/server/1002" {
		t.Fatalf("DayZ not created: %s\n%s", p, body)
	}
	waitFor(t, admin, p, "Gestoppt")
	logins, _ := os.ReadFile(filepath.Join(home, "logins"))
	want(t, string(logins), `600 login craft_server "streng geheim!"`)
	_, _, body = admin.get(p + "?log=install")
	want(t, body, "Success!")
	if strings.Contains(body, "streng geheim") || strings.Contains(body, "craft_server") {
		t.Fatal("Steam login in the install log")
	}
	_, _, body = admin.post(p+"/mods", "ids", "5")
	want(t, body, "Mod für ein anderes Spiel")
	_, _, body = admin.post(p+"/mods", "ids", "https://steamcommunity.com/sharedfiles/filedetails/?id=77")
	want(t, body, "Die Mods werden geladen.")
	waitFor(t, admin, p+"?tab=mods&q=cf", "Installiert</span>")
	dz := filepath.Join(home, "server", "1002")
	for _, f := range []string{"@1559212036/addons/big.pbo", "keys/mod.bikey"} {
		if _, err := os.Stat(filepath.Join(dz, f)); err != nil {
			t.Fatal(err)
		}
	}
	_, _, body = admin.post(p + "/start")
	want(t, body, "Der Server wurde gestartet.")
	waitFor(t, admin, p, "-mod=@1559212036")
	if c, _ := os.ReadFile(filepath.Join(dz, "serverDZ.cfg")); !strings.Contains(string(c), "maxPlayers = 20;") {
		t.Fatalf("slots not written: %s", c)
	}
	_, _, body = admin.get("/admin/servers")
	want(t, body, "– / 20")
	if code, _, _ := user.post("/server/1002/slots", "slots", "999"); code != http.StatusForbidden {
		t.Fatal("user may change the slots", code)
	}
	if c, _ := os.ReadFile(filepath.Join(dz, "serverDZ.cfg")); !strings.Contains(string(c), "steamQueryPort = 42316;") {
		t.Fatalf("query port not written: %s", c)
	}
	_, _, body = admin.post(p + "/stop")
	_, _, body = admin.post(p+"/mods-remove", "mod", "1559212036")
	want(t, body, "Die Mod wird entfernt.")
	_, _, body = admin.post("/admin/steam/1/delete")
	want(t, body, "noch von Servern benutzt")

	// Any other Steam server by app ID.
	_, p, body = admin.post("/admin/servers", "game", "custom", "appid", "222860", "slave", sid, "ram", "1", "name", "L4D2",
		"owner", lid, "port_PORT", "42015", "slots", "8")
	if p != "/admin/server/1003" {
		t.Fatalf("custom server not created: %s\n%s", p, body)
	}
	waitFor(t, admin, p, "Gestoppt")
	_, _, body = admin.post(p + "/start")
	want(t, body, "der Startbefehl ist leer")
}
