package slave

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestOpenMPKeepsItsSettings(t *testing.T) {
	version := "1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		tw := tar.NewWriter(z)
		for _, n := range []string{"omp-server", "config.json", "bans.json"} {
			_ = tw.WriteHeader(&tar.Header{Name: "Server/" + n, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg})
			_, _ = io.WriteString(tw, version)
		}
		tw.Close()
		z.Close()
		_, _ = w.Write(b.Bytes())
	}))
	defer srv.Close()
	old := ompReleases
	allowPrivate, ompReleases = true, srv.URL+"/"
	defer func() { allowPrivate, ompReleases = false, old }()
	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.doInstall(1, proto.InstallRequest{Source: proto.SourceOpenMP}, &job{}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(a.serverDir(1), "config.json"), []byte("mine"), 0o640)
	version = "2"
	if err := a.doInstall(1, proto.InstallRequest{Source: proto.SourceOpenMP, Update: true}, &job{}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"omp-server": "2", "config.json": "mine", "bans.json": "1"} {
		if b, _ := os.ReadFile(filepath.Join(a.serverDir(1), name)); string(b) != want {
			t.Errorf("%s is %q, want %q", name, b, want)
		}
	}
	if left, _ := filepath.Glob(a.serverDir(1) + "/*.behalten"); len(left) > 0 {
		t.Error("left over:", left)
	}
}
