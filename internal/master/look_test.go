package master

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestLook(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	defer store.Close()
	web, _ := NewWeb(store, "https://x")
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	guest, a := newBrowser(t, ts), adminBrowser(t, store, ts)
	send := func(name, color string, logo []byte) string {
		var form bytes.Buffer
		m := multipart.NewWriter(&form)
		_ = m.WriteField("name", name)
		_ = m.WriteField("color", color)
		if logo != nil {
			f, _ := m.CreateFormFile("logo", "x")
			_, _ = f.Write(logo)
		}
		_ = m.Close()
		_, _, body := a.read(a.c.Post(ts.URL+"/admin/look", m.FormDataContentType(), &form))
		return body
	}
	for _, bad := range []struct {
		name, color string
		logo        []byte
		want        string
	}{
		{"A", "red", nil, "Farbe bitte so"},
		{"A", "#000000", nil, "kaum zu sehen"},
		{"A", "#4fb3ff;}", nil, "Farbe bitte so"},
		{strings.Repeat("a", 41), "", nil, "40 Zeichen"},
		{"A", "", []byte("<svg xmlns='http://www.w3.org/2000/svg'><script/></svg>"), "PNG, JPG oder WebP"},
		{"A", "", append(jpg(9, 9), make([]byte, maxLogo)...), "zu groß"},
		{"A", "", append(jpg(9, 9), make([]byte, 3*maxLogo)...), "zu groß"},
	} {
		want(t, send(bad.name, bad.color, bad.logo), bad.want)
	}
	want(t, send(`<b>Craft & Play</b>`, "4FB3FF", jpg(9, 9)), "Gespeichert")
	_, _, login := guest.get("/login")
	want(t, login, "&lt;b&gt;Craft &amp; Play&lt;/b&gt;")
	if _, _, b := guest.get("/brand/logo"); b != string(jpg(9, 9)) {
		t.Error("own logo")
	}
	_, _, css := guest.get("/brand/style.css")
	want(t, css, "--accent:#4fb3ff;--on:#0d1416")
	want(t, web.subject("Testmail"), "Craft & Play</b>: Testmail")
	a.post("/admin/look", "remove", "1")
	_, _, svg := guest.get("/brand/logo")
	want(t, svg, `stroke="#4fb3ff"`)
	if web.brand().Name != "<b>Craft & Play</b>" {
		t.Error("the name stays when the logo goes")
	}
}

// crowdSlave has one running and one stopped server, and remembers the calls.
func crowdSlave(t *testing.T, store *Store, game string) (calls func() string) {
	t.Helper()
	var mu sync.Mutex
	var log []string
	half := 50
	st := []proto.ServerStatus{{ID: 1001, State: proto.StateRunning, Players: 1, Slots: 10, MemMB: 512, CPU: &half, Cores: 4}, {ID: 1002, State: proto.StateStopped}}
	sl := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var out any = struct{}{}
		switch {
		case r.URL.Path == "/v1/servers":
			out = st
		case r.URL.Path == "/v1/info":
			out = proto.Info{CPUs: 4, CPU: 95, MemTotalMB: 8192, MemUsedMB: 2048, DiskUsedGB: 100, DiskFreeGB: 300}
		case strings.HasSuffix(r.URL.Path, "/ask"):
			out = proto.Log{Lines: []string{"0. Rex <3, 76561198000000001"}}
		case strings.HasSuffix(r.URL.Path, "/command"):
			var c proto.Console
			_ = json.NewDecoder(r.Body).Decode(&c)
			log = append(log, c.Line)
		case r.Method == "POST":
			log = append(log, r.URL.Path)
		}
		_ = json.NewEncoder(rw).Encode(out)
	}))
	t.Cleanup(sl.Close)
	u, _ := url.Parse(sl.URL)
	port, _ := strconv.Atoi(u.Port())
	k := key.Key{Fingerprint: sha256.Sum256(sl.Certificate().Raw)}
	if err := store.SaveSlave(Slave{Name: "s", Host: "127.0.0.1", Port: port, Key: k.String(), MaxMB: 9000}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if _, err := store.CreateServer(Server{SlaveID: 1, OwnerID: 1, Name: "Server " + strconv.Itoa(i+1), Game: game, RAMMB: 1024, Ports: map[string]int{"PORT": 7777 + i}}); err != nil {
			t.Fatal(err)
		}
	}
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		s := strings.Join(log, "\n")
		log = nil
		return s
	}
}

func TestOverviewAndStatusPage(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	defer store.Close()
	web, _ := NewWeb(store, "https://x")
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	guest, a := newBrowser(t, ts), adminBrowser(t, store, ts)
	calls := crowdSlave(t, store, "ark")
	lena, _ := store.CreateUser("lena", "lena@example.de", "correct-horse-1", RoleUser, false)
	_ = store.SetPerm(lena, 1001, &Perm{})
	u := newBrowser(t, ts)
	u.post("/login", "name", "lena", "password", "correct-horse-1")

	_, _, b := a.get("/admin/live")
	want(t, b, `"kind":"running"`)
	want(t, b, `"id":1002`)
	if _, _, b = u.get("/live"); strings.Contains(b, "1002") || !strings.Contains(b, "1001") {
		t.Error("only own servers", b)
	}
	if _, p, _ := guest.get("/live"); p != "/login" {
		t.Error(p)
	}
	// Without the permission nothing happens, neither on foreign servers.
	_, _, b = u.post("/bulk", "do", "stop", "id", "1001")
	want(t, b, "Dafür fehlt das Recht")
	u.post("/bulk", "do", "start", "id", "1002")
	if c := calls(); c != "" {
		t.Error(c)
	}
	_, _, b = a.read(a.c.PostForm(ts.URL+"/admin/bulk", url.Values{"do": {"stop"}, "id": {"1001", "1002"}}))
	want(t, b, "Erledigt")
	if c := calls(); c != "/v1/servers/1001/stop" {
		t.Error("only the running one is stopped:", c)
	}

	// The public page.
	for _, p := range []string{"/status", "/status/live", "/art/ark/card"} {
		if code, _, _ := guest.get(p); code != http.StatusNotFound {
			t.Error(p, code)
		}
	}
	a.post("/admin/status", "on", "1", "title", "Craft <1>", "show", "1001", "address1001", "play.example.de")
	_, _, b = guest.get("/status")
	want(t, b, "Craft &lt;1&gt;")
	want(t, b, "play.example.de")
	want(t, b, "1 / 10 Spieler")
	want(t, b, "1 Spieler ist gerade online")
	_, _, live := guest.get("/status/live")
	for _, secret := range []string{"Server 2", "1002", "127.0.0.1", "chef"} {
		if strings.Contains(b+live, secret) {
			t.Error("visitors must not see", secret)
		}
	}
	if !web.publicGame("ark") || web.publicGame("rust") {
		t.Error("pictures of the shown games only")
	}
	_, _, b = guest.get("/login")
	want(t, b, `href="/status"`)
}

func TestPlayersPage(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	defer store.Close()
	web, _ := NewWeb(store, "https://x")
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	a := adminBrowser(t, store, ts)
	calls := crowdSlave(t, store, "ark")
	const page = "/admin/server/1001"
	_, _, b := a.get(page + "?tab=players")
	want(t, b, "1 Spieler online")
	want(t, b, "Rex &lt;3")
	want(t, b, "Bannen")
	_, _, b = a.post(page+"/player", "do", "ban", "player", "76561198000000001")
	want(t, b, "ist gebannt")
	want(t, b, "Entsperren")
	_, _, b = a.post(page+"/player", "do", "kick", "player", "1; quit")
	want(t, b, "nicht mehr da")
	_, _, b = a.post(page+"/player", "do", "unban", "player", "76561198000000001")
	want(t, b, "darf wieder mitspielen")
	_, _, b = a.post(page+"/plan", "minutes", "5")
	want(t, b, "Absagen")
	a.post(page+"/plan", "cancel", "1")
	if c := calls(); c != "BanPlayer 76561198000000001\nUnbanPlayer 76561198000000001\nServerChat Der Server startet in 5 Minuten neu.\nServerChat Der Neustart wurde abgesagt." {
		t.Error(c)
	}
	// Every tab opens.
	v, _ := store.Servers()
	if len(v) != 2 {
		t.Fatal(v)
	}
	for _, tab := range []string{"", "usage", "players", "settings", "start", "files", "mods", "manager", "backups", "schedule", "update", "admin"} {
		if code, _, b := a.get(page + "?tab=" + tab); code != http.StatusOK || !strings.Contains(b, `class="tabs"`) {
			t.Error(tab, code)
		}
	}
}

func TestLoad(t *testing.T) {
	store, _ := OpenStore(t.TempDir())
	defer store.Close()
	web, _ := NewWeb(store, "https://x")
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	a := adminBrowser(t, store, ts)
	crowdSlave(t, store, "ark")
	lena, _ := store.CreateUser("lena", "lena@example.de", "correct-horse-1", RoleUser, false)
	_ = store.SetPerm(lena, 1001, &Perm{Start: true})
	u := newBrowser(t, ts)
	u.post("/login", "name", "lena", "password", "correct-horse-1")

	_, _, b := a.get("/admin/live")
	for _, s := range []string{`"95 % von 4 Kernen","percent":95,"hot":true`, "2,0 von 8,0 GB belegt", "100 GB belegt, 300 GB frei", "laufend 1 GB, gesamt 2 GB"} {
		want(t, b, s)
	}
	for _, p := range []string{"/admin", "/admin/slaves"} {
		_, _, b = a.get(p)
		want(t, b, "2,0 von 8,0 GB belegt")
	}
	// Users see their server, not the machine.
	_, _, b = u.get("/live")
	want(t, b, "CPU 50 % · 0,5 von 1 GB")
	if strings.Contains(b, "slaves") {
		t.Error(b)
	}
	_, _, b = u.get("/server/1001")
	want(t, b, "höchstens 1 GB")

	// More may be assigned than there is. Only the start warns.
	id, err := store.CreateServer(Server{SlaveID: 1, OwnerID: 1, Name: "Big", Game: "ark", RAMMB: 9000, Ports: map[string]int{"PORT": 7800}})
	if err != nil || id == 0 {
		t.Fatal(err)
	}
	if _, _, b = a.post("/admin/server/1001/start"); strings.Contains(b, "Achtung") {
		t.Error("nothing else runs")
	}
	if _, err = store.db.Exec("UPDATE servers SET ram=9500 WHERE id=1001"); err != nil {
		t.Fatal(err)
	}
	_, _, b = a.post("/admin/server/1001/start")
	want(t, b, "Der Server wurde gestartet. Achtung")
	want(t, b, "zusammen 9 GB")
	old := slaveRow{Up: true, Info: proto.Info{Version: "0.25.1", MemTotalMB: 8192}}
	if l := old.Load().Bars[0]; l.Text != "erst nach dem Update des Slaves" {
		t.Error(l)
	}
}
