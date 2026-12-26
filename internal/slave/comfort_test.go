package slave

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func ask(a *Agent, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}

func TestUsage(t *testing.T) {
	var u usage
	start := time.Unix(1_800_000_000, 0)
	u.add(start, 0, 100)
	u.add(start.Add(time.Minute), 90*time.Second, 200)  // one and a half cores
	u.add(start.Add(2*time.Minute), 6*time.Second, 300) // restarted
	if len(u.samples) != 2 || u.samples[0].CPU != 150 || u.samples[1].CPU != 10 {
		t.Fatal(u.samples)
	}
	u.at = time.Time{} // stopped
	u.add(start.Add(time.Hour), time.Hour, 1)
	if len(u.samples) != 2 {
		t.Fatal("sample without a known start", u.samples)
	}
	u.add(start.Add(usageKept+90*time.Second), 2*time.Hour, 1)
	if len(u.samples) != 2 || u.samples[0].Mem != 300 {
		t.Fatal("old samples stay", u.samples)
	}

	var week []proto.Sample
	for i := range 7 * 24 * 60 {
		week = append(week, proto.Sample{Time: start.Unix() + int64(i)*60, CPU: i % 2 * 100, Mem: 1000})
	}
	end := start.Add(usageKept)
	s := summary(week, start, end)
	if len(s.Samples) > usagePts+1 || s.MaxCPU != 100 || s.Samples[5].CPU != 50 || s.Samples[5].Mem != 1000 {
		t.Fatal(len(s.Samples), s.MaxCPU, s.Samples[5])
	}
	if s = summary(week, end.Add(-time.Hour), end); len(s.Samples) != 60 || s.Step != 60 {
		t.Fatal(len(s.Samples), s.Step)
	}
}

func TestUnpack(t *testing.T) {
	a := testAgent(t)
	dir := a.serverDir(1)
	outside := t.TempDir()
	_ = os.MkdirAll(dir, 0o750)
	_ = os.Symlink(outside, filepath.Join(dir, "link"))
	put := func(name, content string) { _ = os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600) }
	unpack := func(name, to string) (int, proto.ServerStatus) {
		b, _ := json.Marshal(proto.FileAction{Action: "unpack", Path: name, To: to})
		code := ask(a, "POST", "/v1/servers/1/dir", string(b)).Code
		for a.busy(1) {
			time.Sleep(5 * time.Millisecond)
		}
		return code, a.status(1)
	}
	has := func(name, content string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != content {
			t.Fatalf("%s: %q %v", name, b, err)
		}
	}
	put("a.ZIP", zipOf("welt/level.dat", "neu", "leer/", "", `win\pfad.txt`, "x", "gr\x81n.txt", "u"))
	_ = os.MkdirAll(filepath.Join(dir, "welt"), 0o750)
	put("welt/level.dat", "alt")
	if code, st := unpack("a.ZIP", ""); code != http.StatusAccepted || st.Failed {
		t.Fatal(code, st)
	}
	has("welt/level.dat", "neu")
	has("win/pfad.txt", "x")
	has("grün.txt", "u")
	if code, st := unpack("a.ZIP", "a"); code != http.StatusAccepted || st.Failed {
		t.Fatal(code, st)
	}
	has("a/welt/level.dat", "neu")

	// Nothing may leave the folder, and a refused archive writes nothing.
	for name, kv := range map[string][]string{"up.zip": {"gut.txt", "x", "../../weg.txt", "x"}, "link.zip": {"link/weg.txt", "x"}} {
		put(name, zipOf(kv...))
		if _, st := unpack(name, ""); !st.Failed || !strings.Contains(st.Message, name) {
			t.Fatal(name, st)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "gut.txt")); err == nil {
		t.Fatal("unpacked a refused archive")
	}
	if e, _ := os.ReadDir(outside); len(e) != 0 {
		t.Fatal("left the folder")
	}
	put("text.zip", "kein Archiv")
	if _, st := unpack("text.zip", ""); !st.Failed {
		t.Fatal(st)
	}
	if code, _ := unpack("grün.txt", ""); code != http.StatusBadRequest {
		t.Fatal(code)
	}

	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "./bin/start.sh", Typeflag: tar.TypeReg, Mode: 0o4755, Size: 2})
	_, _ = tw.Write([]byte("#!"))
	_ = tw.WriteHeader(&tar.Header{Name: "raus", Typeflag: tar.TypeSymlink, Linkname: "/etc"})
	_ = tw.Close()
	_ = gz.Close()
	put("b.tar.gz", b.String())
	if _, st := unpack("b.tar.gz", ""); st.Failed {
		t.Fatal(st)
	}
	has("bin/start.sh", "#!")
	if st, _ := os.Stat(filepath.Join(dir, "bin/start.sh")); st.Mode() != 0o750 {
		t.Fatal(st.Mode())
	}
	if _, err := os.Lstat(filepath.Join(dir, "raus")); err == nil {
		t.Fatal("link unpacked")
	}
}

func TestMoveIsCheckedAtTheEnd(t *testing.T) {
	a, b := testAgent(t), testAgent(t)
	dir := a.serverDir(7)
	_ = os.MkdirAll(dir, 0o750)
	_ = os.WriteFile(filepath.Join(dir, "world"), []byte(strings.Repeat("w", 5000)), 0o640)
	_ = os.WriteFile(a.marker(7), []byte("90"), 0o600)
	_ = os.WriteFile(a.modsFile(7), []byte("[]"), 0o600)
	info := ask(a, "GET", "/v1/servers/7/move", "").Body.String()
	data := ask(a, "GET", "/v1/servers/7/move/content", "").Body.String()

	// Half an archive leaves nothing behind.
	if w := ask(b, "PUT", "/v1/servers/7/move/content?size=5000", data[:len(data)/2]); w.Code != http.StatusBadRequest {
		t.Fatal(w.Code)
	}
	if _, err := os.Stat(b.arrival(7)); err == nil {
		t.Fatal("leftover")
	}
	if w := ask(b, "PUT", "/v1/servers/7/move/content?size=5000", data); w.Code != http.StatusNoContent {
		t.Fatal(w.Body)
	}
	if w := ask(b, "POST", "/v1/servers/7/move", strings.Replace(info, "5000", "5001", 1)); w.Code == http.StatusNoContent {
		t.Fatal("wrong size accepted")
	}
	if b.status(7).State != proto.StateMissing {
		t.Fatal("counts as installed")
	}
	if w := ask(b, "POST", "/v1/servers/7/move", info); w.Code != http.StatusNoContent {
		t.Fatal(w.Body)
	}
	if b.status(7).State != proto.StateStopped {
		t.Fatal(b.status(7))
	}
	// An existing server is never replaced.
	if w := ask(b, "PUT", "/v1/servers/7/move/content?size=5000", data); w.Code != http.StatusConflict {
		t.Fatal(w.Code)
	}
}
