package slave

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func singleTar(name, content string) []byte {
	var b bytes.Buffer
	t := tar.NewWriter(&b)
	_ = t.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg})
	_, _ = t.Write([]byte(content))
	_ = t.Close()
	return b.Bytes()
}

func gzipped(b []byte) []byte {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}

func TestExtractMakeself(t *testing.T) {
	dir := t.TempDir()
	script := strings.Repeat("exit 1\n", 375) + string(gzipped(singleTar("bin/bf2", "x")))
	if err := extractMakeself(bytes.NewReader(gzipped(singleTar("installer.sh", script))), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "bin/bf2")); string(b) != "x" {
		t.Errorf("%q", b)
	}
}

func TestExtractDeb(t *testing.T) {
	cmd := exec.Command("xz", "-c")
	cmd.Stdin = bytes.NewReader(singleTar("./lib/a.so", "y"))
	data, err := cmd.Output()
	if err != nil {
		t.Skip("xz fehlt")
	}
	part := func(name, content string) string {
		s := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n%s", name, 0, 0, 0, "100644", len(content), content)
		return s + strings.Repeat("\n", len(content)%2)
	}
	dir := t.TempDir()
	if err := extractDeb(strings.NewReader("!<arch>\n"+part("debian-binary", "2.0")+part("data.tar.xz", string(data))), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "lib/a.so")); string(b) != "y" {
		t.Errorf("%q", b)
	}
}

func TestParseGameSpy(t *testing.T) {
	p, m, names, ok := parseGameSpy(`\gamename\bfield1942\maxplayers\32\numplayers\2\playername_0\Anna\ping_0\20\playername_1\Ben\final\`)
	if p != 2 || m != 32 || !ok || len(names) != 2 || names[1].Name != "Ben" {
		t.Error(p, m, names, ok)
	}
	if p, m, _, ok := parseGameSpy("\x00\x01\x02\x03\x04splitnum\x00\x80\x00numplayers\x005\x00maxplayers\x0064\x00"); p != 5 || m != 64 || !ok {
		t.Error(p, m, ok)
	}
	if _, _, _, ok := parseGameSpy(""); ok {
		t.Error("leere Antwort")
	}
}

func TestRconBF2(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(c, "### Battlefield 2 default RCON/admin ready.\n### Digest seed: abc\n\n")
			in := bufio.NewReader(c)
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					break
				}
				switch line {
				case "\x02login bc70815cc44d4dff8550fda1de73ac3a\n":
					fmt.Fprint(c, "Authentication successful, rcon ready.\n\x04")
				case "\x02exec sv.maxPlayers\n":
					fmt.Fprint(c, "32\n\x04")
				default:
					fmt.Fprint(c, "Authentication failed.\n\x04")
				}
			}
			c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	if s, err := rconCommand(proto.RCON{Port: port, Password: "geheim", Kind: "bf2"}, "sv.maxPlayers"); s != "32" || err != nil {
		t.Error(s, err)
	}
	if _, err := rconCommand(proto.RCON{Port: port, Password: "falsch", Kind: "bf2"}, "x"); err == nil {
		t.Error("falsches Passwort angenommen")
	}
}

// Every file that a template names must be one that the slave may write.
func TestTemplateFiles(t *testing.T) {
	for _, g := range games.Templates {
		for _, f := range g.Init {
			if _, err := cleanPath(strings.ReplaceAll(f.Path, "{ID}", "1")); err != nil {
				t.Error(g.ID, f.Path, err)
			}
		}
		for _, f := range g.Files {
			if _, err := cleanPath(strings.ReplaceAll(f, "{ID}", "1")); err != nil {
				t.Error(g.ID, f, err)
			}
		}
	}
}

func TestUnpaint(t *testing.T) {
	gap := strings.Repeat(" ", 200)
	if s := unpaint("created\n" + gap + "Karte" + gap + "\n>" + gap + "\n>"); s != "created\nKarte" {
		t.Errorf("%q", s)
	}
	if s := unpaint("a\n\n>  b"); s != "a\n\n>  b" {
		t.Errorf("%q", s)
	}
}
