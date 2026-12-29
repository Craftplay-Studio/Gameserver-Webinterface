package slave

import (
	"bytes"
	"context"
	"crypto/md5"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"archive/tar"

	"github.com/ulikunitz/xz"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestCallOfDutyFromLinuxGSM(t *testing.T) {
	var b bytes.Buffer
	x, _ := xz.NewWriter(&b)
	tw := tar.NewWriter(x)
	_ = tw.WriteHeader(&tar.Header{Name: "cod4x18_dedrun", Mode: 0o755, Size: 2, Typeflag: tar.TypeReg})
	_, _ = io.WriteString(tw, "ok")
	tw.Close()
	x.Close()
	sum := fmt.Sprintf("%x", md5.Sum(b.Bytes()))
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/script" {
			fmt.Fprintf(w, "	elif [ \"${shortname}\" == \"cod2\" ]; then\n		remote_fileurl=\"%s/CallOfDuty2/cod2-1.3-x.tar.xz\"\n		md5=\"%032d\"\n", srv.URL, 0)
			fmt.Fprintf(w, "	elif [ \"${shortname}\" == \"cod4\" ]; then\n		remote_fileurl=\"%s/CallOfDuty4/cod4x-21.2-linux-i386-linuxgsm-20261102.tar.xz\"\n		local_filedir=\"${tmpdir}\"\n		force=\"noforce\"\n		md5=\"%s\"\n", srv.URL, sum)
			return
		}
		_, _ = w.Write(b.Bytes())
	}))
	defer srv.Close()
	script, files, p := linuxGSMScript, linuxGSMFiles, platforms[proto.SourceCoD4]
	allowPrivate, linuxGSMScript, linuxGSMFiles = true, srv.URL+"/script", srv.URL+"/"
	platforms[proto.SourceCoD4] = platform{find: p.find, kind: p.kind}
	defer func() {
		allowPrivate, linuxGSMScript, linuxGSMFiles = false, script, files
		platforms[proto.SourceCoD4] = p
	}()
	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{os.Getenv("PATH"), home} { // with the program xz and without
		t.Setenv("PATH", path)
		if err := a.doInstall(1, proto.InstallRequest{Source: proto.SourceCoD4}, &job{}); err != nil {
			t.Fatal(err)
		}
		if s, _ := os.ReadFile(filepath.Join(a.serverDir(1), "cod4x18_dedrun")); string(s) != "ok" {
			t.Error(string(s))
		}
		_ = os.Remove(filepath.Join(a.serverDir(1), "cod4x18_dedrun"))
	}
	sum = fmt.Sprintf("%032d", 1)
	if err := a.doInstall(1, proto.InstallRequest{Source: proto.SourceCoD4, Update: true}, &job{}); err == nil {
		t.Error("wrong hash")
	}
	if v, _, err := p.find(context.Background(), ""); err != nil || v != "21.2" {
		t.Error(v, err)
	}
}

func TestQuakePlayers(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		b := make([]byte, 100)
		for {
			_, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = c.WriteTo([]byte("\xff\xff\xff\xffstatusResponse\n\\g_gametype\\war\\sv_maxclients\\12\n5 40 \"Anna\"\n0 999 \"Ben 2\"\n"), from)
		}
	}()
	if p, m, ok := quakePlayers(c.LocalAddr().(*net.UDPAddr).Port, time.Second); p != 2 || m != 12 || !ok {
		t.Error(p, m, ok)
	}
	if p, _, ok := parseQuake("\xff\xff\xff\xffstatusResponse\n\\sv_maxclients\\8\n"); p != 0 || !ok {
		t.Error(p, ok)
	}
}
