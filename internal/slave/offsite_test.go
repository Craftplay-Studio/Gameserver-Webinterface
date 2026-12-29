package slave

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// offsiteServer serves the local file system to one password.
func offsiteServer(t *testing.T) (proto.Offsite, *int) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	tries := new(int)
	cfg := &ssh.ServerConfig{PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		*tries++
		if string(pw) != "geheim" {
			return nil, io.EOF
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for n := range chans {
					ch, requests, err := n.Accept()
					if err != nil {
						return
					}
					go func() {
						for r := range requests {
							_ = r.Reply(r.Type == "subsystem", nil)
						}
					}()
					if s, err := sftp.NewServer(ch); err == nil {
						_ = s.Serve()
					}
					ch.Close()
				}
			}()
		}
	}()
	return proto.Offsite{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, User: "u", Password: "geheim", Dir: t.TempDir()}, tries
}

func TestOffsite(t *testing.T) {
	o, tries := offsiteServer(t)
	_, _, seen, err := dialOffsite(o)
	if err == nil || seen == "" || *tries != 0 {
		t.Fatal("password sent to an unknown server", seen, *tries)
	}
	bad := o
	bad.HostKey = "SHA256:anders"
	if _, _, _, err := dialOffsite(bad); err != errHostKey || *tries != 0 {
		t.Fatal("wrong host key accepted", err)
	}
	o.HostKey = seen

	src := t.TempDir()
	for _, n := range []string{"7_2026-01-01_040000_auto.tar.gz", "7_2026-01-02_040000.tar.gz",
		"7_2026-01-03_040000_auto.tar.gz", "7_2026-01-04_040000_auto.tar.gz"} {
		if err := os.WriteFile(filepath.Join(src, n), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := copyOffsite(o, 7, filepath.Join(src, n), 2, func(int) {}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(o.Dir, "7"))
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{"7_2026-01-02_040000.tar.gz", "7_2026-01-03_040000_auto.tar.gz", "7_2026-01-04_040000_auto.tar.gz"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatal(got)
	}
}
