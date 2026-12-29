package slave

import (
	"archive/zip"
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
)

func TestDropOuterLinks(t *testing.T) {
	base := t.TempDir()
	dir, other := filepath.Join(base, "1001"), filepath.Join(base, "1002")
	for _, d := range []string{dir + "/game/deep", dir + "/.wine/dosdevices", other} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(dir+"/game/file", nil, 0o600)
	keep := map[string]string{"in": "game", "abs": dir + "/game/file", "later": "game/later.log", "folder": "new/later.log", ".wine/dosdevices/z:": "/", "@5": "game/deep"}
	drop := map[string]string{"out": other, "game/up": "../../1002", "root": "/", "new": other + "/new", "none": "/nowhere/file", "wine": ".wine/dosdevices/z:/etc",
		"tricky": "@5/../../../x"}
	for _, m := range []map[string]string{keep, drop} {
		for link, to := range m {
			if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := dropOuterLinks(dir); err != nil {
		t.Fatal(err)
	}
	for link := range keep {
		if _, err := os.Lstat(filepath.Join(dir, link)); err != nil {
			t.Error("removed", link)
		}
	}
	for link := range drop {
		if _, err := os.Lstat(filepath.Join(dir, link)); err == nil {
			t.Error("kept", link)
		}
	}
}

func TestInnerAddresses(t *testing.T) {
	for ip, want := range map[string]bool{"1.1.1.1": true, "2606:4700::1": true, "10.0.0.1": false, "127.0.0.1": false, "169.254.169.254": false, "100.64.0.1": false,
		"::1": false, "fd00::1": false, "::ffff:192.168.0.1": false, "64:ff9b::a00:1": false, "2002:a00:1::": false, "0.0.0.0": false} {
		if got := isPublic(netip.MustParseAddr(ip)); got != want {
			t.Error(ip, got)
		}
	}
}

// A new key must not be written through a link that somebody laid.
func TestIdentityFollowsNoLinks(t *testing.T) {
	state, other := t.TempDir(), filepath.Join(t.TempDir(), "other")
	_ = os.WriteFile(other, []byte("alt"), 0o600)
	for _, n := range []string{"cert.pem", "key.pem"} {
		_ = os.Symlink(other, filepath.Join(state, n))
	}
	k, _, err := Identity(state, false)
	if err != nil || k == (key.Key{}) {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(other); string(b) != "alt" {
		t.Error("wrote through a link")
	}
}

// An archive can announce less than it contains.
func TestUnpackZipLies(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("a.txt")
	_, _ = w.Write(bytes.Repeat([]byte("x"), 5000))
	_ = z.Close()
	raw := bytes.Replace(b.Bytes(), []byte{0x88, 0x13, 0, 0}, []byte{10, 0, 0, 0}, -1) // 5000 -> 10
	home := t.TempDir()
	a := &Agent{cfg: Config{Home: home}}
	if err := os.MkdirAll(a.serverDir(1), 0o750); err != nil {
		t.Fatal(err)
	}
	root, _ := os.OpenRoot(a.serverDir(1))
	defer root.Close()
	f := filepath.Join(home, "a.zip")
	_ = os.WriteFile(f, raw, 0o600)
	in, _ := os.Open(f)
	defer in.Close()
	_ = a.unpackZip(1, root, in, int64(len(raw)), ".", func(int) {})
	if st, err := os.Stat(a.serverDir(1) + "/a.txt"); err == nil && st.Size() > 10 {
		t.Error("wrote", st.Size())
	}
}
