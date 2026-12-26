package slave

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplitAndExpand(t *testing.T) {
	got, err := SplitCommand(`./srv -name "{NAME}" -empty "" 'a b' x;y`)
	want := []string{"./srv", "-name", "{NAME}", "-empty", "", "a b", "x;y"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if _, err := SplitCommand(`a "b`); err == nil {
		t.Fatal("open quote accepted")
	}
	if _, err := Expand("{NOPE}", nil); err == nil {
		t.Fatal("unknown placeholder accepted")
	}
}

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
