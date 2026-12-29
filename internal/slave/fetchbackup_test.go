package slave

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func tgz(t *testing.T, files ...string) string {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for i := 0; i < len(files); i += 2 {
		if err := tw.WriteHeader(&tar.Header{Name: files[i], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(files[i+1]))}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(files[i+1]))
	}
	tw.Close()
	gz.Close()
	return b.String()
}

func idle(t *testing.T, a *Agent, id int64) *job {
	t.Helper()
	for range 500 {
		a.mu.Lock()
		j := a.jobs[id]
		if j == nil || !j.active {
			a.mu.Unlock()
			return j
		}
		a.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still working")
	return nil
}

func TestUploadedBackup(t *testing.T) {
	a := testAgent(t)
	dir := a.serverDir(7)
	_ = os.MkdirAll(filepath.Join(dir, "saves"), 0o750)
	_ = os.WriteFile(filepath.Join(dir, "saves", "welt"), []byte("neu"), 0o600)
	const name = "7_2026-01-02_030405_upload.tar.gz"
	put := func(name, data string) (int, string) {
		w := ask(a, "PUT", "/v1/servers/7/backups/"+name+"/content?new=1", data)
		return w.Code, w.Body.String()
	}
	good := tgz(t, "./saves/welt", "alt")
	for _, c := range [][3]string{
		{name, "kein Archiv", "kein vollständiges tar.gz"},
		{name, good[:len(good)-9], "kein vollständiges tar.gz"},
		{name, tgz(t), "leer"},
		{name, tgz(t, "7/saves/welt", "alt"), "passt nicht zu diesem Server"},
		{"8_2026-01-02_030405_upload.tar.gz", good, "unbekanntes Backup"},
		{"7_2026-01-02_030405_x.tar.gz", good, "unbekanntes Backup"},
	} {
		if code, out := put(c[0], c[1]); code != http.StatusBadRequest || !strings.Contains(out, c[2]) {
			t.Errorf("%s: %d %s", c[2], code, out)
		}
	}
	if l, _ := os.ReadDir(a.backupDir(7)); len(l) != 0 {
		t.Fatal("left over", l)
	}
	if code, out := put(name, good); code != http.StatusNoContent {
		t.Fatal(code, out)
	}
	if code, out := put(name, good); code != http.StatusBadRequest || !strings.Contains(out, "gibt es hier schon") {
		t.Fatal(code, out)
	}
	l := a.listBackups(7)
	if len(l) != 1 || !time.Unix(l[0].Time, 0).Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local)) {
		t.Fatal(l)
	}
	if w := ask(a, "POST", "/v1/servers/7/backups/"+name+"/restore", ""); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	if j := idle(t, a, 7); j != nil {
		t.Fatal(j.message)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "saves", "welt")); string(b) != "alt" {
		t.Fatalf("%q", b)
	}
	if err := extractMax(strings.NewReader(""), t.TempDir(), false, 0); err != nil {
		t.Fatal(err)
	}
	gz, _ := gzip.NewReader(strings.NewReader(good))
	if err := extractMax(gz, t.TempDir(), false, 2); err == nil {
		t.Fatal("more than the space that is left")
	}
}

func TestFetchBackup(t *testing.T) {
	a := testAgent(t)
	o, _ := offsiteServer(t)
	_, _, o.HostKey, _ = dialOffsite(o)
	body, _ := json.Marshal(o)
	list := func() (out []proto.Backup) {
		w := ask(a, "POST", "/v1/servers/7/offsite", string(body))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal(w.Code, w.Body)
		}
		return out
	}
	if len(list()) != 0 {
		t.Fatal("nothing was copied yet")
	}
	there := filepath.Join(o.Dir, "7")
	_ = os.MkdirAll(there, 0o750)
	good := tgz(t, "welt", strings.Repeat("daten", 1<<18))
	for n, data := range map[string]string{"7_2026-01-01_040000_auto.tar.gz": good, "7_2026-01-02_040000.tar.gz": good,
		"7_2026-01-03_040000.tar.gz": good[:len(good)/2], "8_2026-01-01_040000.tar.gz": good, "notiz.txt": "x"} {
		if err := os.WriteFile(filepath.Join(there, n), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if l := list(); len(l) != 3 || l[0].Name != "7_2026-01-03_040000.tar.gz" || l[0].Size != int64(len(good)/2) {
		t.Fatal(l)
	}
	fetch := func(name string) (int, string) {
		w := ask(a, "POST", "/v1/servers/7/offsite/"+name, string(body))
		if j := idle(t, a, 7); j != nil {
			return w.Code, j.message
		}
		return w.Code, w.Body.String()
	}
	for name, kept := range map[string]string{"7_2026-01-01_040000_auto.tar.gz": "7_2026-01-01_040000_upload.tar.gz",
		"7_2026-01-02_040000.tar.gz": "7_2026-01-02_040000.tar.gz"} {
		if code, out := fetch(name); code != http.StatusAccepted {
			t.Fatal(code, out)
		}
		if b, _ := os.ReadFile(filepath.Join(a.backupDir(7), kept)); string(b) != good {
			t.Fatal(kept, len(b))
		}
		if code, _ := fetch(name); code != http.StatusConflict {
			t.Fatal("fetched twice", code)
		}
	}
	if _, out := fetch("7_2026-01-03_040000.tar.gz"); !strings.Contains(out, "beschädigt") {
		t.Fatal(out)
	}
	if code, _ := fetch("8_2026-01-01_040000.tar.gz"); code != http.StatusNotFound {
		t.Fatal("backup of another server", code)
	}
	if l, _ := os.ReadDir(a.backupDir(7)); len(l) != 2 {
		t.Fatal(l)
	}
}
