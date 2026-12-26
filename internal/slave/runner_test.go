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

func TestTailInsideStaysInside(t *testing.T) {
	d, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.log"), []byte("key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "game.log"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(d, "Logs")); err != nil {
		t.Fatal(err)
	}
	if lines := tailInside(d, "game.log", 5); len(lines) != 1 || lines[0] != "hello" {
		t.Fatal(lines)
	}
	if lines := tailInside(d, "Logs/secret.log", 5); lines != nil {
		t.Fatal("left the folder:", lines)
	}
}
