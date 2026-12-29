package safefile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFollowsNoLinks(t *testing.T) {
	dir := t.TempDir()
	other, file := filepath.Join(dir, "other"), filepath.Join(dir, "file")
	_ = os.WriteFile(other, []byte("alt"), 0o600)
	for _, link := range []string{file, file + ".neu"} {
		_ = os.Remove(file)
		if err := os.Symlink(other, link); err != nil {
			t.Fatal(err)
		}
		if err := Write(file, []byte("neu"), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(other); string(b) != "alt" {
			t.Fatal("wrote through the link", link)
		}
		if b, _ := os.ReadFile(file); string(b) != "neu" {
			t.Fatal(string(b))
		}
	}
}
