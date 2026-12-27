package service

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.20.0", "0.19.0", true}, {"0.9.0", "0.20.0", false}, {"0.20.0", "0.20.0", false}, {"0.20.0", "", true}, {"", "0.20.0", false}, {"1.0.0", "0.99.9", true}, {"dev", "0.1.0", false}} {
		if got := release.Newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestExtract(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "gsw-1.0.0-linux-amd64.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	w := tar.NewWriter(z)
	for name, body := range map[string]string{"gsw-1.0.0/gsw-master": "M", "gsw-1.0.0/gsw-slave": "S"} {
		_ = w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))})
		_, _ = w.Write([]byte(body))
	}
	w.Close()
	z.Close()
	f.Close()
	dst := filepath.Join(dir, "neu")
	if err := extract(archive, "gsw-slave", dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "S" {
		t.Errorf("got %q", b)
	}
	if st, _ := os.Stat(dst); st.Mode().Perm() != 0o755 {
		t.Error(st.Mode())
	}
	if extract(archive, "gsw-other", dst) == nil || extract(filepath.Join(dir, "gsw-master"), "gsw-master", dst) == nil {
		t.Error("accepted a wrong file")
	}
	b, _ := os.ReadFile(archive)
	_ = os.WriteFile(archive, b[:len(b)-12], 0o600)
	if extract(archive, "gsw-slave", dst) == nil {
		t.Error("accepted half an archive")
	}
}
