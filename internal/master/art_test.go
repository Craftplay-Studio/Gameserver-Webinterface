package master

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
)

func jpg(w, h int) []byte {
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return b.Bytes()
}

func TestArt(t *testing.T) {
	var calls atomic.Int32
	broken := false
	steam := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch {
		case r.URL.Path == "/store/":
			var q struct {
				IDs []struct{ AppID int } `json:"ids"`
			}
			_ = json.Unmarshal([]byte(r.URL.Query().Get("input_json")), &q)
			if q.IDs[0].AppID != 346110 {
				_, _ = rw.Write([]byte(`{"response":{"store_items":[{}]}}`))
				return
			}
			_, _ = rw.Write([]byte(`{"response":{"store_items":[{"assets":{"asset_url_format":"steam/apps/346110/${FILENAME}?t=5","main_capsule":"ab/c.jpg","header":"h.jpg","library_hero":"hero.jpg"}}]}}`))
		case broken:
			_, _ = rw.Write([]byte("<html>"))
		case r.URL.Path == "/a/steam/apps/346110/ab/c.jpg" && r.URL.RawQuery == "t=5":
			_, _ = rw.Write(jpg(616, 353))
		default:
			http.NotFound(rw, r)
		}
	}))
	defer steam.Close()
	a := newArtStore(t.TempDir())
	a.store, a.assets = steam.URL+"/store/", steam.URL+"/a/"
	ark, _ := games.ByID("ark")
	for range 2 {
		if _, err := a.file(ark, artCard); err != nil {
			t.Fatal(err)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Error("the picture must be loaded once, calls:", n)
	}
	for range 2 {
		if _, err := a.file(ark, artHero); err == nil {
			t.Error("a missing picture must be an error")
		}
	}
	if n := calls.Load(); n != 4 {
		t.Error("a failure must pause the next try, calls:", n)
	}
	broken = true
	cs, _ := games.ByID("cs2")
	if _, err := a.file(cs, artCard); err == nil {
		t.Error("a game without pictures must be an error")
	}
	mc, _ := games.ByID("custom")
	if a.url(mc, artCard) != "" || a.url(ark, artCard) != "/art/ark/card" {
		t.Error("addresses", a.url(mc, artCard), a.url(ark, artCard))
	}
	if err := a.save(a.own("custom"), jpg(10, 10)); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.url(mc, artCard), "/art/custom/card?v=") {
		t.Error("own picture", a.url(mc, artCard))
	}
	if p, err := a.file(mc, artHero); err != nil || p != a.own("custom") {
		t.Error(p, err)
	}
	if checkImage([]byte("<svg/>")) == nil {
		t.Error("only JPG and PNG are allowed")
	}
	if _, err := os.Stat(a.own("ark")); err == nil {
		t.Error("no own picture for ark")
	}
}

// adminBrowser is logged in as a new administrator.
func adminBrowser(t *testing.T, store *Store, ts *httptest.Server) *browser {
	t.Helper()
	if _, err := store.CreateUser("chef", "chef@example.de", "correct-horse-1", RoleAdmin, false); err != nil {
		t.Fatal(err)
	}
	a := newBrowser(t, ts)
	_, _, b := a.post("/admin/login", "name", "chef", "password", "correct-horse-1")
	a.post("/admin/2fa", "code", totpCode(regexp.MustCompile(`value="([A-Z2-7]{32})"`).FindStringSubmatch(b)[1], time.Now().Unix()/30))
	return a
}

func TestOwnPicture(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	web, err := NewWeb(store, "https://x")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	if code, _, _ := newBrowser(t, ts).get("/art/vintage/card"); code != http.StatusNotFound {
		t.Error("pictures are only for people who are logged in", code)
	}
	a := adminBrowser(t, store, ts)
	send := func(data []byte) string {
		var form bytes.Buffer
		m := multipart.NewWriter(&form)
		f, _ := m.CreateFormFile("picture", "x.jpg")
		_, _ = f.Write(data)
		_ = m.Close()
		_, _, body := a.read(a.c.Post(ts.URL+"/admin/games/vintage", m.FormDataContentType(), &form))
		return body
	}
	if !strings.Contains(send([]byte("<script>")), "JPG oder PNG wählen") {
		t.Error("a text must be refused")
	}
	if b := send(jpg(40, 20)); !strings.Contains(b, "Das Bild ist gespeichert") || !strings.Contains(b, "/art/vintage/card?v=") {
		t.Error("the picture must be saved and shown")
	}
	if code, _, body := a.get("/art/vintage/hero"); code != http.StatusOK || body != string(jpg(40, 20)) {
		t.Error("own picture", code)
	}
	if _, _, b := a.post("/admin/games/vintage", "remove", "1"); !strings.Contains(b, "ist entfernt") || strings.Contains(b, "/art/vintage/card?v=") {
		t.Error("the picture must be gone")
	}
}
