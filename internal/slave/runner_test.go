package slave

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTailRefusesSymlinks(t *testing.T) {
	d := t.TempDir()
	secret := filepath.Join(d, "secret")
	link := filepath.Join(d, "server.log")
	if err := os.WriteFile(secret, []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	if lines := tail(link, 10); lines != nil {
		t.Fatal("followed a symlink:", lines)
	}
}
