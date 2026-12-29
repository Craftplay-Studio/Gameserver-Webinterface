package slave

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func hashOf(pw string) string {
	s := sha256.Sum256([]byte(pw))
	return hex.EncodeToString(s[:])
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func dialSSH(port int, user, pw string) (*ssh.Client, error) {
	return ssh.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port), &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(pw)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
}

func sftpAgent(t *testing.T) (*Agent, proto.SFTP) {
	a := testAgent(t)
	for _, id := range []int64{1001, 1002, 1003} {
		if err := os.MkdirAll(a.serverDir(id), 0o750); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(a.serverDir(id), "server.cfg"), []byte("id="+strconv.FormatInt(id, 10)), 0o640)
	}
	c := proto.SFTP{Port: freePort(t), Users: []proto.SFTPUser{
		{Name: "lena", Hash: hashOf("lena-pw"), Servers: []proto.SFTPServer{{ID: 1001, Name: "Val/guero"}, {ID: 1002, Name: "The Island"}}},
		{Name: "max", Hash: hashOf("max-pw"), Servers: []proto.SFTPServer{{ID: 1003, Name: "Max"}}},
	}}
	if err := a.applySFTP(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.applySFTP(proto.SFTP{}) })
	return a, c
}

func names(t *testing.T, c *sftp.Client, dir string) string {
	t.Helper()
	l, err := c.ReadDir(dir)
	if err != nil {
		t.Fatal(dir, err)
	}
	var out []string
	for _, i := range l {
		out = append(out, i.Name())
	}
	return strings.Join(out, "|")
}

func TestSFTP(t *testing.T) {
	a, cfg := sftpAgent(t)
	conn, err := dialSSH(cfg.Port, "Lena", "lena-pw")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c, err := sftp.NewClient(conn)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(t, c, "/"); got != "Val_guero (1001)|The Island (1002)" {
		t.Error(got)
	}
	const dir = "/Val_guero (1001)/"

	// Normal work: folders, a file over several packets, time, rights, rename.
	data := bytes.Repeat([]byte("0123456789abcdef"), 40000)
	if err := c.MkdirAll(dir + "mods/a"); err != nil {
		t.Fatal(err)
	}
	f, err := c.Create(dir + "mods/a/x.pak")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ReadFrom(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if b, _ := os.ReadFile(filepath.Join(a.serverDir(1001), "mods/a/x.pak")); !bytes.Equal(b, data) {
		t.Error("the upload differs")
	}
	when := time.Unix(1700000000, 0)
	if err := c.Chtimes(dir+"mods/a/x.pak", when, when); err != nil {
		t.Error(err)
	}
	if err := c.Chmod(dir+"mods/a/x.pak", 0o4111); err != nil {
		t.Error(err)
	}
	if st, _ := os.Stat(filepath.Join(a.serverDir(1001), "mods/a/x.pak")); st.Mode() != 0o711 || !st.ModTime().Equal(when) {
		t.Error("no setuid, and it must stay readable", st.Mode(), st.ModTime())
	}
	f, err = c.OpenFile(dir+"mods/a/x.pak", os.O_WRONLY) // resume
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteAt([]byte("XY"), 100)
	f.Close()
	f, _ = c.Open("/anderer Name (1001)/mods/a/x.pak") // renamed meanwhile
	b, err := io.ReadAll(f)
	f.Close()
	if err != nil || len(b) != len(data) || string(b[100:102]) != "XY" {
		t.Error("reading back", err, len(b))
	}
	if err := c.Rename(dir+"mods/a/x.pak", dir+"server.cfg"); err == nil {
		t.Error("a plain rename must not replace a file")
	}
	if err := c.PosixRename(dir+"mods/a/x.pak", dir+"mods/y.pak"); err != nil {
		t.Error(err)
	}
	if c.RemoveDirectory(dir+"mods") == nil {
		t.Error("removed a folder that is not empty")
	}
	if err := c.RemoveDirectory(dir + "mods/a"); err != nil {
		t.Error(err)
	}
	if err := c.Remove(dir + "mods/y.pak"); err != nil {
		t.Error(err)
	}

	// Nothing else can be reached.
	outside := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(outside, []byte("geheim"), 0o600)
	_ = os.Symlink(outside, filepath.Join(a.serverDir(1001), "link"))
	_ = os.Symlink("/", filepath.Join(a.serverDir(1001), "slash"))
	_ = os.Symlink(a.serverDir(1003), filepath.Join(a.serverDir(1001), "max"))
	for _, p := range []string{"/Max (1003)/server.cfg", "/x (1003)", "/1003/server.cfg", dir + "../../1003/server.cfg", dir + "../Max (1003)/server.cfg",
		dir + "link", dir + "slash/etc/passwd", dir + "max/server.cfg", "/etc/passwd", "../../etc/passwd", "/(1003)/server.cfg"} {
		if f, err := c.Open(p); err == nil {
			if b, _ := io.ReadAll(f); len(b) > 0 {
				t.Errorf("read %s: %q", p, b)
			}
		}
		if f, err := c.Create(p); err == nil {
			f.Close()
			t.Error("wrote", p)
		}
		if p != dir+"link" && c.Remove(p) == nil {
			t.Error("removed", p)
		}
	}
	if b, _ := os.ReadFile(outside); string(b) != "geheim" {
		t.Error("the file outside changed")
	}
	if c.Symlink("/etc", dir+"neu") == nil || c.Link(dir+"server.cfg", dir+"hart") == nil {
		t.Error("links must not be possible")
	}
	if c.Rename(dir+"server.cfg", "/The Island (1002)/b.cfg") == nil || c.Mkdir("/neu") == nil || c.Remove("/The Island (1002)") == nil ||
		c.RemoveDirectory("/The Island (1002)") == nil || c.Rename("/The Island (1002)", "/weg (1002)") == nil || c.Chmod("/The Island (1002)", 0) == nil {
		t.Error("changed the top level")
	}
	s, err := conn.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if s.Run("id") == nil || s.Shell() == nil {
		t.Error("there must be no commands")
	}
	s.Close()
	if x, err := conn.Dial("tcp", "127.0.0.1:"+strconv.Itoa(cfg.Port)); err == nil {
		x.Close()
		t.Error("there must be no forwarding")
	}

	// No changes while a backup runs, also not in open files.
	f, err = c.Create(dir + "offen")
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.jobs[1001] = &job{active: true}
	a.mu.Unlock()
	if _, err := f.Write([]byte("x")); err == nil {
		t.Error("wrote during a backup")
	}
	if c.Mkdir(dir+"b") == nil {
		t.Error("created a folder during a backup")
	}
	a.mu.Lock()
	delete(a.jobs, 1001)
	a.mu.Unlock()
	f.Close()

	// A new server appears at once, a lost one ends the connection.
	cfg.Users = slices.Clone(cfg.Users)
	cfg.Users[0].Servers = append([]proto.SFTPServer{{ID: 1003, Name: "Neu"}}, cfg.Users[0].Servers...)
	if err := a.applySFTP(cfg); err != nil {
		t.Fatal(err)
	}
	if got := names(t, c, "/"); !strings.Contains(got, "Neu (1003)") {
		t.Error(got)
	}
	cfg.Users = slices.Clone(cfg.Users)
	cfg.Users[0].Servers = []proto.SFTPServer{{ID: 1001, Name: "Valguero"}}
	if err := a.applySFTP(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReadDir("/"); err == nil {
		t.Error("the connection must end")
	}
}

func TestSFTPLogin(t *testing.T) {
	a, cfg := sftpAgent(t)
	if c, err := dialSSH(cfg.Port, "max", "max-pw"); err != nil {
		t.Fatal(err)
	} else {
		c.Close()
	}
	other := cfg
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	other.Port, other.Users = l.Addr().(*net.TCPAddr).Port, cfg.Users[:1]
	if a.applySFTP(other) == nil {
		t.Error("the port is in use")
	}
	if _, err := dialSSH(cfg.Port, "max", "max-pw"); err == nil {
		t.Error("access must end even if the new port does not work")
	}
	if _, err := dialSSH(cfg.Port, "", strings.Repeat("0", 64)); err == nil {
		t.Error("logged in without a name")
	}
	for range sftpTries {
		if _, err := dialSSH(cfg.Port, "lena", "falsch"); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	if _, err := dialSSH(cfg.Port, "lena", "lena-pw"); err == nil {
		t.Error("the address must be blocked now")
	}

	// It comes back after a restart with the same key.
	k, _ := a.sftpKey()
	_ = a.applySFTP(proto.SFTP{Port: 0, Users: cfg.Users})
	if _, err := dialSSH(cfg.Port, "lena", "lena-pw"); err == nil {
		t.Error("it must be off")
	}
	_ = a.applySFTP(cfg)
	b, err := NewAgent(a.cfg, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	a.sftp.listener.Close()
	b.ResumeSFTP()
	defer func() { _ = b.applySFTP(proto.SFTP{}) }()
	c, err := dialSSH(cfg.Port, "lena", "lena-pw")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if k2, _ := b.sftpKey(); string(k.PublicKey().Marshal()) != string(k2.PublicKey().Marshal()) {
		t.Error("the key must stay")
	}
}
