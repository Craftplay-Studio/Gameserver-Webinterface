package slave

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func giantsServer(t *testing.T) (*Agent, func(string, string), func(string) string) {
	t.Helper()
	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	dir := a.serverDir(1)
	write := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return a, write, func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return string(b)
	}
}

func TestBackupLeavesUploadedGame(t *testing.T) {
	a, write, read := giantsServer(t)
	save := ".wine/drive_c/users/x/Documents/save.xml"
	write("ls-spiel/data/game.gar", strings.Repeat("g", 1000))
	write(save, "one")
	file, err := a.createBackup(1, "", 0, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	if n := dirSize(a.serverDir(1), skipBackup); n != 3 {
		t.Errorf("%d bytes in the backup", n)
	}
	write(save, "two")
	if err := a.restore(1, file, func(int) {}); err != nil {
		t.Fatal(err)
	}
	if read(save) != "one" || len(read("ls-spiel/data/game.gar")) != 1000 {
		t.Error("restored", read(save), "and", len(read("ls-spiel/data/game.gar")), "bytes of the game")
	}
}

func TestFetchFile(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/get", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="..\\../FS 25.img"`)
		_, _ = io.WriteString(w, "image")
	})
	mux.HandleFunc("/cut.img", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "half")
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html><body>Login") })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	a, write, read := giantsServer(t)
	write("ls-installer/x", "")

	refused := httptest.NewRecorder()
	a.fetchFile(refused, 1, proto.FileAction{Path: "ls-installer", To: srv.URL + "/get"})
	if refused.Code != http.StatusBadRequest {
		t.Error("an address without https was accepted")
	}
	load := func(p string) error {
		return a.loadInto(t.Context(), 1, srv.URL+p, "ls-installer", func(string, int64, int64) {})
	}
	if err := load("/get"); err == nil && os.Getenv("HTTPS_PROXY") == "" {
		t.Error("loaded from the own network")
	}
	old := bigDownloads
	defer func() { bigDownloads = old }()
	bigDownloads = srv.Client()
	if err := load("/get"); err != nil || read("ls-installer/FS 25.img") != "image" {
		t.Error("not loaded:", err)
	}
	if err := load("/cut.img"); err == nil {
		t.Error("half a file was accepted")
	}
	if err := load("/page"); err == nil || !strings.Contains(err.Error(), "Webseite") {
		t.Error("a login page was accepted:", err)
	}
	if left, _ := filepath.Glob(a.serverDir(1) + "/ls-installer/*"); len(left) != 2 {
		t.Error("left over:", left)
	}
}

func TestScreenRefusesLinks(t *testing.T) {
	d := t.TempDir()
	for name, make := range map[string]func(string) error{
		"link": func(p string) error { return os.Symlink("/run/systemd/notify", p) },
		"file": func(p string) error { return os.WriteFile(p, nil, 0o600) },
	} {
		p := filepath.Join(d, name)
		if err := make(p); err != nil {
			t.Fatal(err)
		}
		if _, err := screenClient(p); err == nil {
			t.Error("opened a", name)
		}
	}
}
