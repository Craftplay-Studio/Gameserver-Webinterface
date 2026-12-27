package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestLatest(t *testing.T) {
	body, published, file := "archive", true, "gsw-1.2.3-linux-amd64.tar.gz"
	sum := sha256.Sum256([]byte(body))
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token went to another host")
		}
		fmt.Fprint(w, body)
	}))
	defer store.Close()
	storage := strings.Replace(store.URL, "127.0.0.1", "localhost", 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer good":
			http.NotFound(w, r)
		case strings.HasSuffix(r.URL.Path, "/assets/7"):
			http.Redirect(w, r, storage+"/file", http.StatusFound)
		case r.URL.Path == "/repos/"+repo:
			fmt.Fprint(w, `{}`)
		case !published:
			http.NotFound(w, r)
		default:
			fmt.Fprintf(w, `{"tag_name":"v1.2.3","body":"Neu\r\nhier","published_at":"2026-01-02T03:04:05Z","assets":[{"name":"x.deb"},{"name":%q,"url":"%s/repos/%s/releases/assets/7","size":7,"digest":"sha256:%s"}]}`,
				file, API, repo, hex.EncodeToString(sum[:]))
		}
	}))
	defer api.Close()
	defer func(old string) { API = old }(API)
	API = api.URL
	ctx := context.Background()

	r, err := Latest(ctx, "good")
	if err != nil || r.Version != "1.2.3" || r.Notes != "Neu\nhier" {
		t.Fatal(r, err)
	}
	dst := filepath.Join(t.TempDir(), "a")
	if err := r.Download(ctx, "good", dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != body {
		t.Errorf("got %q", b)
	}
	body = "ARCHIVE"
	if r.Download(ctx, "good", dst) == nil {
		t.Error("accepted a changed file")
	}
	if _, err := Latest(ctx, ""); err == nil || !strings.Contains(err.Error(), "privat") {
		t.Error(err)
	}
	if _, err := Latest(ctx, "bad"); err == nil || !strings.Contains(err.Error(), "gilt nicht") {
		t.Error(err)
	}
	file = "gsw.tar.gz"
	if _, err := Latest(ctx, "good"); err == nil || !strings.Contains(err.Error(), "fehlt die Datei") {
		t.Error(err)
	}
	published = false
	if _, err := Latest(ctx, "good"); !errors.Is(err, ErrNone) {
		t.Error(err)
	}
}

func TestRequest(t *testing.T) {
	p := NewPlace("gsw-slave", t.TempDir())
	if p.System || p.Possible() || p.Start("x") == nil || p.State() != nil {
		t.Error("only a real installation can update itself")
	}
	_ = os.WriteFile(p.request(), []byte(`{"token":"abc"}`), 0o600)
	if s := p.State(); s == nil || !s.Running {
		t.Error("a request counts as running")
	}
	if token, err := p.Take(); err != nil || token != "abc" {
		t.Error(token, err)
	}
	if err := p.Report(proto.Update{Version: "1.2.3", Error: "kaputt"}); err != nil {
		t.Fatal(err)
	}
	if s := p.State(); s == nil || s.Running || s.Error != "kaputt" || s.Time == 0 {
		t.Error(s)
	}
	// A link must not make root read another file.
	secret := filepath.Join(t.TempDir(), "secret")
	_ = os.WriteFile(secret, []byte(`{"token":"geheim"}`), 0o600)
	_ = os.Symlink(secret, p.request())
	if token, err := p.Take(); err == nil {
		t.Error("followed a link:", token)
	}
	if _, err := os.Lstat(p.request()); err == nil {
		t.Error("the request must be gone, or the updater starts again and again")
	}
}
