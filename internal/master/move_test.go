package master

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMove(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	id, _ := store.CreateUser("lena", "l@example.de", "correct-horse-1", RoleUser, false)
	web, err := NewWeb(store, "https://panel.example.de")
	if err != nil {
		t.Fatal(err)
	}
	homes := map[int64]string{}
	for i, name := range []string{"Alt", "Neu"} {
		host, port, key, home := startSlave(t)
		p, _ := strconv.Atoi(port)
		if err := store.SaveSlave(Slave{Name: name, Host: host, Port: p, Key: key, MaxMB: 8192}); err != nil {
			t.Fatal(err)
		}
		homes[int64(i+1)] = home
	}
	sid, err := store.CreateServer(Server{SlaveID: 1, OwnerID: id, Name: "Welt", Game: "valheim", RAMMB: 4096,
		Command: "./valheim_server.x86_64 -port {PORT}", Ports: map[string]int{"PORT": 42556, "QUERYPORT": 42557}})
	if err != nil {
		t.Fatal(err)
	}
	row := func() serverRow {
		t.Helper()
		rows, _, _, err := web.rows(&session{area: areaAdmin}, sid)
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		return rows[0]
	}
	settle := func() serverRow {
		t.Helper()
		for range 200 {
			if v := row(); !v.Working() && !web.moves.active(sid) {
				return v
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("still working:", row().Status)
		return serverRow{}
	}
	call := func(method, path string, in any) {
		t.Helper()
		v := row()
		if err := slaveCall(v.Slave, 30*time.Second, method, apiPath(v)+path, in, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := web.install(row(), false, false, ""); err != nil {
		t.Fatal(err)
	}
	settle()
	call("POST", "/backups", nil)
	settle()
	call("POST", "/start", web.startRequest(row()))
	move := func(kv ...string) error {
		form := "slave=2&port_PORT=42566&backups=1"
		if len(kv) > 0 {
			form = kv[0]
		}
		r := httptest.NewRequest("POST", "/", strings.NewReader(form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return web.startMove(r, row(), "test")
	}
	dir := func(slave int64) string { return filepath.Join(homes[slave], "server", "1001") }
	backups := func(slave int64) int {
		m, _ := filepath.Glob(filepath.Join(homes[slave], "backups", "1001", "*.tar.gz"))
		return len(m)
	}

	if err := move("slave=1&port_PORT=42566"); err == nil {
		t.Fatal("moved to the same slave")
	}
	if err := move("slave=2&port_PORT=80"); err == nil {
		t.Fatal("port 80 accepted")
	}

	// Something is in the way: the server stays and runs again.
	_ = os.MkdirAll(dir(2), 0o750)
	if err := move(); err != nil {
		t.Fatal(err)
	}
	v := settle()
	if !v.Running() || v.SlaveID != 1 || !strings.Contains(v.Status.Message, "bleibt auf Alt") || v.Ports["PORT"] != 42556 {
		t.Fatal(v.SlaveID, v.Status, v.Ports)
	}
	if _, err := os.Stat(dir(2)); err != nil {
		t.Fatal("deleted a folder that was there before")
	}
	_ = os.Remove(dir(2))

	if err := os.WriteFile(filepath.Join(dir(1), "welt.db"), []byte("bäume"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := move(); err != nil {
		t.Fatal(err)
	}
	if err := move(); err == nil {
		t.Fatal("two moves at once")
	}
	v = settle()
	if !v.Running() || v.SlaveID != 2 || v.Status.Message != "" || v.Ports["PORT"] != 42566 || v.Ports["QUERYPORT"] != 42567 {
		t.Fatal(v.SlaveID, v.Status, v.Ports)
	}
	if b, _ := os.ReadFile(filepath.Join(dir(2), "welt.db")); string(b) != "bäume" {
		t.Fatalf("%q", b)
	}
	if _, err := os.Stat(dir(1)); err == nil || backups(1) != 0 || backups(2) != 1 {
		t.Fatal("old copy left", err, backups(1), backups(2))
	}
	for range 50 {
		if b := strings.Join(web.logLines(v, "server"), "\n"); strings.Contains(b, "-port 42566") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("wrong port in the new start command")
}

func stage6(t *testing.T, admin, user *browser, home string) {
	t.Helper()
	const base = "/admin/server/1001"
	code, _, body := user.get("/server/1001/usage?hours=24")
	if code != 200 || !strings.Contains(body, `"samples":[]`) {
		t.Fatal(code, body)
	}
	if code, _, _ := user.post("/server/1001/move", "slave", "1"); code != http.StatusForbidden {
		t.Fatal("user may move", code)
	}
	admin.post(base + "/stop")
	upload(t, admin, base+"/upload?dir=saves", "Karte.tar.gz", "kaputt")
	_, _, body = admin.get(base + "?tab=manager&dir=saves")
	want(t, body, "Entpacken")
	_, _, body = admin.post(base+"/fm", "do", "unpack", "dir", "saves", "path", "saves/Karte.tar.gz", "folder", "1")
	want(t, body, "Das Archiv wird entpackt.")
	waitFor(t, admin, base, "kein gültiges tar.gz-Archiv")
}
