package master

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func upload(t *testing.T, b *browser, path, name, content string) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	m := multipart.NewWriter(&buf)
	f, err := m.CreateFormFile("files", name)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte(content))
	m.Close()
	req, _ := http.NewRequest("POST", b.base+path, &buf)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("Origin", b.base)
	code, _, out := b.read(b.c.Do(req))
	return code, out
}

func stage3(t *testing.T, admin, user *browser, web *Web, home string) {
	t.Helper()
	const base = "/admin/server/1001"
	dir := filepath.Join(home, "server", "1001")

	// --- file manager ---
	if code, _, _ := user.get("/server/1001/download?path=saves/admin.txt"); code != http.StatusForbidden {
		t.Fatal("user may download", code)
	}
	if code, _ := upload(t, user, "/server/1001/upload", "x.sh", "x"); code != http.StatusForbidden {
		t.Fatal("user may upload", code)
	}
	_, out := upload(t, admin, base+"/upload?dir=saves", "neu.bin", "inhalt")
	want(t, out, "1 Datei(en) hochgeladen.")
	if b, _ := os.ReadFile(filepath.Join(dir, "saves", "neu.bin")); string(b) != "inhalt" {
		t.Fatalf("upload %q", b)
	}
	// "link" points to /tmp and must not be followed.
	_, out = upload(t, admin, base+"/upload?dir=link", "gsw-escape.txt", "x")
	want(t, out, "msg err")
	_, out = upload(t, admin, base+"/upload?dir=../..", "gsw-escape2.txt", "x")
	if _, err := os.Stat(filepath.Join(home, "gsw-escape2.txt")); err == nil {
		t.Fatal("upload left the folder")
	}
	_, _, body := admin.get(base + "?tab=manager&dir=saves")
	want(t, body, "neu.bin")
	code, _, data := admin.get(base + "/download?path=saves/neu.bin")
	if code != 200 || data != "inhalt" {
		t.Fatal("download", code, data)
	}
	for _, p := range []string{"../../.bashrc", "link/hostname", "/etc/passwd"} {
		if code, _, _ := admin.get(base + "/download?path=" + p); code == 200 {
			t.Fatal("read outside:", p)
		}
	}
	admin.post(base+"/fm", "do", "mkdir", "dir", "saves", "name", "ordner")
	admin.post(base+"/fm", "do", "rename", "dir", "saves", "path", "saves/neu.bin", "name", "alt.bin")
	_, _, body = admin.get(base + "?tab=manager&dir=saves")
	want(t, body, "ordner")
	want(t, body, "alt.bin")
	_, _, body = admin.post(base+"/fm", "do", "delete", "dir", "saves", "path", "saves/alt.bin")
	want(t, body, "Häkchen")
	admin.post(base+"/fm", "do", "delete", "dir", "saves", "path", "saves/alt.bin", "sure", "1")
	if _, err := os.Stat(filepath.Join(dir, "saves", "alt.bin")); err == nil {
		t.Fatal("not deleted")
	}
	_, _, body = admin.post(base+"/fm", "do", "delete", "path", ".", "sure", "1")
	want(t, body, "msg err")

	// --- schedules ---
	_, _, body = user.get("/server/1001")
	if strings.Contains(body, "tab=manager") {
		t.Fatal("user sees the file manager")
	}
	if code, _, _ := user.post("/server/1001/fm", "do", "mkdir", "name", "x"); code != http.StatusForbidden {
		t.Fatal("user may change files", code)
	}
	_, _, body = user.post("/server/1001/schedule", "action", "update", "time", "04:00", "day0", "1")
	want(t, body, "Dafür fehlt das Recht.")
	kv := []string{"action", "backup", "time", "00:00", "keep", "1"}
	for i := range 7 {
		kv = append(kv, "day"+strconv.Itoa(i), "1")
	}
	_, _, body = admin.post(base+"/schedule", kv...)
	want(t, body, "Der Zeitplan ist gespeichert.")
	autos := func() []string {
		m, _ := filepath.Glob(filepath.Join(home, "backups", "1001", "*_auto.tar.gz"))
		return m
	}
	// Run it on two following days: only one automatic backup stays.
	midnight := func(days int) time.Time {
		y, m, d := time.Now().AddDate(0, 0, days).Date()
		return time.Date(y, m, d, 0, 1, 0, 0, time.Local)
	}
	web.runSchedules(midnight(1))
	waitFor(t, admin, base+"?tab=schedule", "gestartet")
	waitFor(t, admin, base, "Läuft")
	first := autos()
	if len(first) != 1 {
		t.Fatal("automatic backup:", first)
	}
	web.runSchedules(midnight(1)) // once per day
	time.Sleep(1100 * time.Millisecond)
	web.runSchedules(midnight(2))
	for range 100 {
		if a := autos(); len(a) == 1 && a[0] != first[0] {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if a := autos(); len(a) != 1 || a[0] == first[0] {
		t.Fatal("retention:", first, a)
	}
	waitFor(t, admin, base, "Läuft")

	// --- backups from outside ---
	kept := filepath.Base(autos()[0])
	_, _, data = admin.get(base + "/backup/" + kept)
	if code, _ := upload(t, user, "/server/1001/backup/upload", kept, data); code != http.StatusForbidden {
		t.Fatal("user may upload programs", code)
	}
	_, out = upload(t, admin, base+"/backup/upload", kept, data)
	want(t, out, "Das Backup ist hochgeladen und geprüft.")
	want(t, out, strings.Replace(kept, "_auto", "_upload", 1))
	_, out = upload(t, admin, base+"/backup/upload", kept, data) // one second later
	want(t, out, "Das Backup ist hochgeladen und geprüft.")
	_, out = upload(t, admin, base+"/backup/upload", "x.tar.gz", "x")
	want(t, out, "kein vollständiges tar.gz-Archiv")
	if strings.Contains(out, "Zweiter Speicherort") {
		t.Error("there is no second place")
	}
	_ = web.store.SetSetting("offsite", web.store.Seal(`{"host":"127.0.0.1","port":1,"user":"u","password":"geheim"}`))
	_, _, out = admin.get(base + "?tab=backups")
	want(t, out, "Backups dort anzeigen")
	_, _, out = admin.get(base + "?tab=backups&offsite=1")
	want(t, out, "zweiter Speicherort: dial tcp")
	_ = web.store.SetSetting("offsite", web.store.Seal(""))

	// --- Discord ---
	var mu sync.Mutex
	var sent []string
	web.post = func(_ string, body []byte) error {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, string(body))
		return nil
	}
	_, _, body = admin.post("/admin/extras/discord", "url", "https://evil.example/api/webhooks/1")
	want(t, body, "msg err")
	_, _, body = admin.post("/admin/extras/discord", "url", "https://discord.com/api/webhooks/1/abc")
	want(t, body, "Testmeldung ist unterwegs")
	if strings.Contains(body, "webhooks/1/abc") {
		t.Fatal("webhook shown again")
	}
	if code, _, _ := user.get("/admin/extras"); code == 200 {
		_, p, _ := user.get("/admin/extras")
		if p == "/admin/extras" {
			t.Fatal("user reaches extras")
		}
	}
	_, _, body = admin.get("/admin/extras")
	want(t, body, "zweiten Ort")
}
