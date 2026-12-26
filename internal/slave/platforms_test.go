package slave

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestPlatforms(t *testing.T) {
	pack := func(version string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for n, c := range map[string]string{"bedrock_server": version, "server.properties": "server-name=Dedicated Server\nallow-list=true\nmax-players=10\n",
			"allowlist.json": "[]", "definitions/x.json": version} {
			w, _ := z.Create(n)
			_, _ = io.WriteString(w, c)
		}
		z.Close()
		return b.Bytes()
	}
	var fx bytes.Buffer
	x, _ := xz.NewWriter(&fx)
	tw := tar.NewWriter(x)
	_ = tw.WriteHeader(&tar.Header{Name: "alpine/FXServer", Mode: 0o755, Size: 2, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("fx"))
	tw.Close()
	x.Close()
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	w, _ := z.Create("cfx-server-data-master/resources/[system]/chat/a.lua")
	_, _ = io.WriteString(w, "chat")
	z.Close()

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/links", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"result":{"links":[{"downloadType":"serverBedrockLinux","downloadUrl":"`+srv.URL+`/bedrock-server-2.zip"}]}}`)
	})
	mux.HandleFunc("/bedrock-server-1.zip", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pack("1")) })
	mux.HandleFunc("/bedrock-server-2.zip", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pack("2")) })
	mux.HandleFunc("/fivem", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"recommended":"7","latest":"9","recommended_download":"`+srv.URL+`/fx","latest_download":"`+srv.URL+`/none"}`)
	})
	mux.HandleFunc("/fx", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(fx.Bytes()) })
	mux.HandleFunc("/data", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(data.Bytes()) })
	allowPrivate = true
	old := []string{bedrockLinks, bedrockFile, fivemList, fivemData}
	defer func() {
		allowPrivate = false
		bedrockLinks, bedrockFile, fivemList, fivemData = old[0], old[1], old[2], old[3]
	}()
	bedrockLinks, bedrockFile, fivemList, fivemData = srv.URL+"/links", srv.URL+"/bedrock-server-%s.zip", srv.URL+"/fivem", srv.URL+"/data"

	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	read := func(id int64, name string) string {
		b, err := os.ReadFile(filepath.Join(a.serverDir(id), name))
		if err != nil {
			t.Error(err)
		}
		return string(b)
	}
	req := proto.InstallRequest{Source: proto.SourceBedrock, Version: "1", Init: []proto.InitFile{{Path: "server.properties", Content: "server-name=Mein Server\nallow-list=false\n"}}}
	if err := a.doInstall(1, req, &job{}); err != nil {
		t.Fatal(err)
	}
	if p := read(1, "server.properties"); p != "server-name=Mein Server\nallow-list=false\nmax-players=10\n" {
		t.Errorf("properties %q", p)
	}
	if st, err := os.Stat(filepath.Join(a.serverDir(1), "bedrock_server")); err != nil || st.Mode()&0o100 == 0 {
		t.Error("the program cannot be started", err)
	}
	if err := os.WriteFile(filepath.Join(a.serverDir(1), "allowlist.json"), []byte("[1]"), 0o600); err != nil {
		t.Fatal(err)
	}
	req.Version, req.Update = "", true
	if err := a.doInstall(1, req, &job{}); err != nil {
		t.Fatal(err)
	}
	if read(1, "bedrock_server") != "2" || read(1, "definitions/x.json") != "2" || read(1, "allowlist.json") != "[1]" ||
		!strings.Contains(read(1, "server.properties"), "Mein Server") {
		t.Error("the update went wrong")
	}

	req = proto.InstallRequest{Source: proto.SourceFiveM, Init: []proto.InitFile{{Path: "server.cfg", Content: "x"}}}
	if err := a.doInstall(2, req, &job{}); err != nil {
		t.Fatal(err)
	}
	if read(2, "alpine/FXServer") != "fx" || read(2, "resources/[system]/chat/a.lua") != "chat" || read(2, "server.cfg") != "x" {
		t.Error("FiveM is incomplete")
	}
	if left, _ := filepath.Glob(a.serverDir(2) + "/.*"); len(left) > 0 {
		t.Error("left over:", left)
	}
	req.Version = "8"
	if err := a.doInstall(2, req, &job{}); err == nil || !strings.Contains(err.Error(), "7") {
		t.Error("unknown version:", err)
	}
}

func TestStopCommand(t *testing.T) {
	dir := t.TempDir()
	l := Launch{Argv: []string{"/bin/sh", "-c", `trap "" INT; while read x; do echo "got $x"; [ "$x" = stop ] && exit 0; done`},
		Dir: dir, Log: dir + "/log", Stdin: dir + "/in", Stop: "stop"}
	term, err := startTerminal(l)
	if err != nil {
		t.Fatal(err)
	}
	term.askToEnd(l)
	done := make(chan error, 1)
	go func() { done <- term.wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		_ = term.cmd.Process.Kill()
		t.Fatal("the server did not stop")
	}
}

func TestPlatformPlayers(t *testing.T) {
	log := filepath.Join(t.TempDir(), "log")
	var p playerLog
	for _, step := range []struct {
		text    string
		players int
	}{
		{"[x INFO] Starting Server\n[x INFO] Player connected: A, B, xuid: 12, pfid: 1\n[x INFO] Player connected: C, xuid: 13", 1},
		{"[x INFO] Starting Server\n[x INFO] Player connected: A, B, xuid: 12, pfid: 1\n[x INFO] Player connected: C, xuid: 13\n", 2},
		{"[x INFO] Starting Server\n[x INFO] Player connected: A, B, xuid: 12, pfid: 1\n[x INFO] Player connected: C, xuid: 13\n[x INFO] Player disconnected: A, B, xuid: 12\n", 1},
		{"[x INFO] Starting Server\n", 0},
	} {
		if err := os.WriteFile(log, []byte(step.text), 0o600); err != nil {
			t.Fatal(err)
		}
		if n := p.follow(log); n != step.players {
			t.Errorf("%d players instead of %d after %q", n, step.players, step.text)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"clients":4,"sv_maxclients":"48"}`)
	})}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()
	if p, s, err := pingFiveM(l.Addr().(*net.TCPAddr).Port, time.Second); p != 4 || s != 48 || err != nil {
		t.Error(p, s, err)
	}
}
