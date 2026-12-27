package slave

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

func testAgent(t *testing.T) *Agent {
	a, err := NewAgent(Config{Home: t.TempDir(), State: t.TempDir()}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestInstallMinecraft(t *testing.T) {
	s1 := func(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	s2 := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := ts.URL
		b, ok := map[string]string{
			"/versions":                     `{"latest":{"release":"2.0"},"versions":[{"id":"2.0","url":"` + u + `/v2"},{"id":"1.0","url":"` + u + `/v1"}]}`,
			"/v2":                           `{"javaVersion":{"component":"java-new"},"downloads":{"server":{"url":"` + u + `/jar2","size":4,"sha1":"` + s1("jar2") + `"}}}`,
			"/v1":                           `{"downloads":{"server":{"url":"` + u + `/jar1","size":4,"sha1":"` + s1("other") + `"}}}`,
			"/jar2":                         "jar2",
			"/jar1":                         "jar1",
			"/java":                         `{"linux":{"java-new":[{"manifest":{"url":"` + u + `/man"},"version":{"name":"25"}}],"jre-legacy":[{"manifest":{"url":"` + u + `/man"},"version":{"name":"8"}}]}}`,
			"/man":                          `{"files":{"bin":{"type":"directory"},"bin/java":{"type":"file","executable":true,"downloads":{"raw":{"url":"` + u + `/bin","size":3,"sha1":"` + s1("bin") + `"}}},"j":{"type":"link","target":"bin/java"}}}`,
			"/bin":                          "bin",
			"/paper":                        `{"versions":{"3":["3.0-rc"],"2":["2.0"]}}`,
			"/paper.jar":                    "paper-jar",
			"/paper/versions/3.0-rc/builds": `[{"id":1,"channel":"ALPHA","downloads":{"server:default":{"url":"x"}}}]`,
			"/paper/versions/2.0/builds":    `[{"id":7,"channel":"STABLE","downloads":{"server:default":{"url":"` + u + `/paper.jar","size":9,"checksums":{"sha256":"` + s2("paper-jar") + `"}}}}]`,
		}[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, b)
	}))
	defer ts.Close()
	allowPrivate = true
	defer func() { allowPrivate = false }()
	a1, a2, a3 := mojangVersions, mojangJava, paperAPI
	defer func() { mojangVersions, mojangJava, paperAPI = a1, a2, a3 }()
	mojangVersions, mojangJava, paperAPI = ts.URL+"/versions", ts.URL+"/java", ts.URL+"/paper"

	a := testAgent(t)
	dir := a.serverDir(5)
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.MkdirAll(a.logDir(5), 0o755)); err != nil {
		t.Fatal(err)
	}
	if err := a.installMinecraft(5, proto.InstallRequest{Source: proto.SourceMinecraft}, &job{}); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(dir, p)); return string(b) }
	if read("server.jar") != "jar2" || read("java/j") != "bin" || read("java/.version") != "java-new 25" {
		t.Fatal("files are wrong", read("server.jar"), read("java/j"), read("java/.version"))
	}
	if st, err := os.Stat(filepath.Join(dir, "java/bin/java")); err != nil || st.Mode()&0o100 == 0 {
		t.Fatal("java is not executable", err)
	}
	// A wrong hash must not replace the working file.
	err := a.installMinecraft(5, proto.InstallRequest{Source: proto.SourceMinecraft, Version: "1.0"}, &job{})
	if err == nil || !strings.Contains(err.Error(), "Prüfsumme") || read("server.jar") != "jar2" {
		t.Fatal("bad download accepted", err)
	}
	if err := a.installMinecraft(5, proto.InstallRequest{Source: proto.SourcePaper}, &job{}); err != nil || read("server.jar") != "paper-jar" {
		t.Fatal("paper", err)
	}
	if err := a.installMinecraft(5, proto.InstallRequest{Source: proto.SourceMinecraft, Version: "../x"}, &job{}); err == nil {
		t.Fatal("bad version accepted")
	}
}

func TestPingMinecraft(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Read(make([]byte, 200))
		js := `{"players":{"max":20,"online":3}}`
		_, _ = c.Write(packet(append(binary.AppendUvarint([]byte{0}, uint64(len(js))), js...)))
	}()
	p, s, err := pingMinecraft(l.Addr().(*net.TCPAddr).Port, 2*time.Second)
	if err != nil || p != 3 || s != 20 {
		t.Fatal(p, s, err)
	}
}

func TestPendingSettings(t *testing.T) {
	a := testAgent(t)
	dir := a.serverDir(5)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a.ini")
	_ = os.WriteFile(file, []byte("[S]\nX=1\nY=1\n"), 0o600)
	set := []proto.Setting{{Path: "a.ini", Format: settings.Ini, Section: "S", Key: "X", Value: "5"},
		{Path: "a.ini", Format: settings.JSON, Key: "gone", Value: "5"}}
	// One refused value: nothing is written.
	if err := applySettings(dir, set); err == nil {
		t.Fatal("no error")
	}
	if b, _ := os.ReadFile(file); string(b) != "[S]\nX=1\nY=1\n" {
		t.Fatalf("%q", b)
	}
	// At the start, the others still apply.
	if err := a.setPending(5, set); err != nil {
		t.Fatal(err)
	}
	if err := a.applyPending(5); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "[S]\nX=5\nY=1\n" || a.pending(5) != nil {
		t.Fatalf("%q %v", b, a.pending(5))
	}
}
