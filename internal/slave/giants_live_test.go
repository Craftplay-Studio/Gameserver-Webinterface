package slave

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// TestFarmingLive goes through the first three starts with an installer. The
// program GSW_LIVE_LS installs must ask for the key in a window with a text
// field that has the focus after a click at 300,292, and end after a click at 270,340.
func TestFarmingLive(t *testing.T) {
	image := os.Getenv("GSW_LIVE_LS")
	if image == "" {
		t.Skip("needs an installer and the internet")
	}
	g, _ := games.ByID("ls25")
	home := t.TempDir()
	runner := NewProcess()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", runner, "test")
	if err != nil {
		t.Fatal(err)
	}
	const id = 5
	defer func() { _ = runner.Stop(id) }()
	if err := a.doInstall(id, proto.InstallRequest{Source: g.Source}, &job{}); err != nil {
		t.Fatal(err)
	}
	req := proto.StartRequest{Command: strings.ReplaceAll(g.Command, "{SECRET}", "geheim12345"), Screen: true,
		Vars: map[string]string{"PORT": "42823", "WEBPORT": "42923", "TLSPORT": "43023", "SLOTS": "12"}}
	logText := func() string { return strings.Join(tail(filepath.Join(a.logDir(id), "server.log"), 60), "\n") }
	start := func(until string) {
		t.Helper()
		l, err := a.prepare(id, req)
		if err == nil {
			err = a.saveLaunch(id, req, l)
		}
		if err == nil {
			err = runner.Start(id, a.launchFile(id), 0)
		}
		if err != nil {
			t.Fatal(err)
		}
		for range 600 {
			if strings.Contains(logText(), until) {
				t.Log(logText())
				return
			}
			if runner.State(id) != proto.StateRunning {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !strings.Contains(logText(), until) {
			t.Fatalf("no %q in\n%s", until, logText())
		}
	}
	ended := func() {
		t.Helper()
		for range 100 {
			if s := runner.State(id); s != proto.StateRunning {
				if s == proto.StateError {
					t.Error("ended with an error\n" + logText())
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("still running\n" + logText())
	}
	screen := func(in *proto.ScreenInput) []byte {
		t.Helper()
		r := httptest.NewRequest("GET", "/", nil)
		if in != nil {
			b, _ := json.Marshal(in)
			r = httptest.NewRequest("POST", "/", bytes.NewReader(b))
		}
		w := httptest.NewRecorder()
		a.screen(w, r, id)
		if w.Code >= 300 {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.Bytes()
	}

	start("Das Spiel fehlt noch")
	ended()
	b, err := os.ReadFile(image)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.serverDir(id), giantsSetup, "Mein Spiel.img"), b, 0o640); err != nil {
		t.Fatal(err)
	}

	start("Produktschlüssel ein")
	time.Sleep(5 * time.Second)
	save := func(name string, b []byte) {
		if dir := os.Getenv("GSW_LIVE_OUT"); dir != "" {
			_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
		}
	}
	save("vorher.png", screen(nil))
	screen(&proto.ScreenInput{X: 300, Y: 292, Button: 1})
	const key = "AbC-1@(z)_Z9"
	screen(&proto.ScreenInput{Text: "x"})
	screen(&proto.ScreenInput{Key: "Backspace"})
	screen(&proto.ScreenInput{Text: key})
	time.Sleep(time.Second)
	save("nachher.png", screen(nil))
	screen(&proto.ScreenInput{X: 270, Y: 340, Button: 1})
	ended()
	if b, _ := os.ReadFile(filepath.Join(a.serverDir(id), giantsGame, "key.txt")); string(b) != key {
		t.Errorf("typed %q", b)
	}

	start("dedicatedServer")
	var page string
	for range 50 {
		resp, err := http.Get("http://127.0.0.1:42923/")
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			page = string(b)
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, want := range []string{`port="42923"`, `port="43023"`, "<passphrase>geheim12345</passphrase>"} {
		if !strings.Contains(page, want) {
			t.Errorf("%s missing in %q", want, page)
		}
	}
	t.Log(logText())
	began := time.Now()
	if err := runner.Stop(id); err != nil {
		t.Error(err)
	}
	t.Log("stopped after", time.Since(began), "disk", strconv.FormatInt(dirSize(a.serverDir(id), skipBackup)>>20, 10), "MB in backups")
}
