package slave

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// fakeWine prints its arguments like a program and saves when it is stopped.
const fakeWine = `#!/bin/sh
echo "wineserver: using server-side synchronization."
echo "ARGS $*"
trap 'echo SAVED; exit 0' INT
while read line; do echo "GOT $line"; done
`

func TestWine(t *testing.T) {
	var archive bytes.Buffer
	x, err := xz.NewWriter(&archive)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(x)
	for name, body := range map[string]string{"wine": fakeWine, "wineserver": "#!/bin/sh\necho \"$WINEPREFIX $*\" > \"$HOME/killed\"\n"} {
		_ = tw.WriteHeader(&tar.Header{Name: wineProton.folder() + "/bin/" + name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	tw.Close()
	x.Close()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_, _ = w.Write(archive.Bytes())
	}))
	defer srv.Close()
	oldURL, old := wineReleases, wineProton
	defer func() { wineReleases, wineProton = oldURL, old }()
	wineReleases = srv.URL + "/"

	home := t.TempDir()
	runner := NewProcess()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", runner, "test")
	if err != nil {
		t.Fatal(err)
	}
	quiet := func(string, int) {}
	if err := a.ensureWine(wineProton, quiet); err == nil || !strings.Contains(err.Error(), "Prüfsumme") {
		t.Fatal("a changed download was accepted:", err)
	}
	sum := sha256.Sum256(archive.Bytes())
	wineProton.sha256 = hex.EncodeToString(sum[:])
	for range 2 {
		if err := a.ensureWine(wineProton, quiet); err != nil {
			t.Fatal(err)
		}
	}
	if hits != 2 {
		t.Error("Wine was loaded", hits, "times")
	}
	if left, _ := os.ReadDir(filepath.Dir(a.wineDir(wineProton))); len(left) != 1 {
		t.Error("temporary files are left:", left)
	}

	dir := a.serverDir(7)
	for _, d := range []string{dir, a.logDir(7)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l, err := a.launch(7, proto.StartRequest{Wine: true, Vars: map[string]string{"NAME": "Mein Server"},
		Command: `./Server.exe "Map?SessionName={NAME}" "-Name={NAME}" -name "{NAME}" -dir "{WDIR}\save"`})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{a.wineBinary(wineProton), dir + "/Server.exe", "Map?SessionName=Mein Server", "-Name=Mein_Server", "-name", "Mein Server",
		"-dir", "Z:" + strings.ReplaceAll(dir, "/", `\`) + `\save`}
	if !slices.Equal(l.Argv, want) {
		t.Errorf("got  %q\nwant %q", l.Argv, want)
	}
	if b, _ := os.ReadFile(dir + "/.wine/user.reg"); string(b) != wineRegistry {
		t.Errorf("registry: %q", b)
	}
	b, _ := json.Marshal(l)
	if err := os.WriteFile(a.launchFile(7), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runner.Start(7, a.launchFile(7), 0); err != nil {
		t.Fatal(err)
	}
	waitLog := func(text string) string {
		var out string
		for range 50 {
			out = strings.Join(tail(l.Log, 50), "\n")
			if strings.Contains(out, text) {
				return out
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("%q is missing in %q", text, out)
		return ""
	}
	waitLog("ARGS")
	if err := writeStdin(l.Stdin, "hallo"); err != nil {
		t.Fatal(err)
	}
	waitLog("GOT hallo")
	if err := runner.Stop(7); err != nil {
		t.Fatal(err)
	}
	if out := waitLog("SAVED"); strings.Contains(out, "wineserver:") {
		t.Error("noise in the log:", out)
	}
	if b, _ := os.ReadFile(dir + "/killed"); !strings.Contains(string(b), "/.wine -k") {
		t.Errorf("the helpers were not stopped: %q", b)
	}
}

func TestWineBackup(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"game.exe", ".wine/system.reg", ".wine/user.reg", ".wine/drive_c/windows/a.dll", ".wine/drive_c/users/u/save", ".winery/x"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("1234567890"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if n := dirSize(dir, skipBackup); n != 30 {
		t.Error("size", n)
	}
	var out bytes.Buffer
	if err := pack(&out, dir, 30, skipBackup, func(int) {}); err != nil {
		t.Fatal(err)
	}
	back := t.TempDir()
	if err := untar(&out, back); err != nil {
		t.Fatal(err)
	}
	for f, there := range map[string]bool{"game.exe": true, ".wine/system.reg": false, ".wine/drive_c/windows": false, ".wine/drive_c/users/u/save": true, ".winery/x": true} {
		if _, err := os.Stat(filepath.Join(back, f)); (err == nil) != there {
			t.Error(f, "in the backup:", err == nil)
		}
	}
}
