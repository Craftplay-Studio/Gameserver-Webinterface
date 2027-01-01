package master

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
)

// Pictures of the games. They belong to their publishers, so they are not part
// of this program: the master loads them from Steam or from the maker when they
// are first shown, and keeps them. An administrator can put an own picture in place.

const (
	artCard = "card" // wide picture with the logo of the game
	artHero = "hero" // very wide picture without a logo

	maxArt      = 6 << 20
	maxOwnArt   = 1900 << 10 // below the limit for a form
	artPause    = time.Hour  // after a failure
	steamAssets = "https://shared.akamai.steamstatic.com/store_item_assets/"
	steamStore  = "https://api.steampowered.com/IStoreBrowseService/GetItems/v1/"
)

type artStore struct {
	dir           string
	store, assets string // addresses, replaced in tests

	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	failed map[string]time.Time
	slots  chan struct{} // downloads at a time
}

func newArtStore(dir string) *artStore {
	return &artStore{dir: dir, store: steamStore, assets: steamAssets, locks: map[string]*sync.Mutex{},
		failed: map[string]time.Time{}, slots: make(chan struct{}, 4)}
}

func (a *artStore) own(game string) string { return filepath.Join(a.dir, "eigen-"+game) }

// url is the address of the picture, or "" if the game has none. The version
// changes with an own picture, because browsers keep the old one for a day.
func (a *artStore) url(t games.Template, kind string) string {
	if t.ID == "" {
		return ""
	}
	if st, err := os.Stat(a.own(t.ID)); err == nil {
		return fmt.Sprintf("/art/%s/%s?v=%d", t.ID, kind, st.ModTime().Unix())
	}
	if site, _ := t.SitePictures(); site == "" && t.StoreApp() == 0 {
		return ""
	}
	return "/art/" + t.ID + "/" + kind
}

// cover says how the picture is shown, see games.Template.PictureKind.
func (a *artStore) cover(t games.Template) string {
	if fileExists(a.own(t.ID)) {
		return ""
	}
	return t.PictureKind()
}

func (a *artStore) file(t games.Template, kind string) (string, error) {
	if own := a.own(t.ID); fileExists(own) {
		return own, nil
	}
	app := t.StoreApp()
	site, hero := t.SitePictures()
	if kind == artHero {
		site = hero
	}
	if app == 0 && site == "" {
		return "", os.ErrNotExist
	}
	name := strconv.Itoa(app) + "-" + kind
	if site != "" {
		name = t.ID + "-" + kind
	}
	path := filepath.Join(a.dir, name)
	a.mu.Lock()
	l := a.locks[name]
	if l == nil {
		l = new(sync.Mutex)
		a.locks[name] = l
	}
	a.mu.Unlock()
	l.Lock()
	defer l.Unlock()
	if fileExists(path) {
		return path, nil
	}
	a.mu.Lock()
	wait := time.Since(a.failed[name]) < artPause
	a.mu.Unlock()
	if wait {
		return "", os.ErrNotExist
	}
	a.slots <- struct{}{}
	defer func() { <-a.slots }()
	var b []byte
	var err error
	if site != "" {
		if b, err = fetchArt(site); err == nil {
			err = checkImage(b)
		}
	} else {
		b, err = a.load(app, kind)
	}
	if err == nil {
		err = a.save(path, b)
	}
	if err != nil {
		log.Printf("Bild für %s: %v", t.Name, err)
		a.mu.Lock()
		a.failed[name] = time.Now()
		a.mu.Unlock()
		return "", err
	}
	return path, nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func (a *artStore) save(path string, b []byte) error {
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return err
	}
	tmp := path + ".neu"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// load asks Steam for the names of the pictures, which change with every new
// one, and loads the first that fits.
func (a *artStore) load(app int, kind string) ([]byte, error) {
	q, _ := json.Marshal(map[string]any{
		"ids":          []map[string]int{{"appid": app}},
		"context":      map[string]string{"country_code": "US", "language": "english"},
		"data_request": map[string]bool{"include_assets": true}})
	b, err := fetchArt(a.store + "?input_json=" + url.QueryEscape(string(q)))
	if err != nil {
		return nil, err
	}
	var res struct {
		Response struct {
			Items []struct {
				Assets struct {
					Format  string `json:"asset_url_format"`
					Capsule string `json:"main_capsule"`
					Header  string `json:"header"`
					Hero    string `json:"library_hero"`
				} `json:"assets"`
			} `json:"store_items"`
		} `json:"response"`
	}
	if err := json.Unmarshal(b, &res); err != nil || len(res.Response.Items) == 0 {
		return nil, errors.New("Steam nennt kein Bild")
	}
	as := res.Response.Items[0].Assets
	names := []string{as.Capsule, as.Header}
	if kind == artHero {
		names = []string{as.Hero, as.Capsule, as.Header}
	}
	for _, n := range names {
		if n == "" {
			continue
		}
		if b, err = fetchArt(a.assets + os.Expand(as.Format, func(string) string { return n })); err != nil {
			return nil, err
		}
		return b, checkImage(b)
	}
	return nil, errors.New("Steam hat kein Bild")
}

func fetchArt(address string) ([]byte, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gsw-master (self-hosted game server panel)")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("Antwort " + resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArt+1))
	if err == nil && len(b) > maxArt {
		err = errors.New("zu groß")
	}
	return b, err
}

func checkImage(b []byte) error {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return errors.New("Bitte ein Bild als JPG oder PNG wählen.")
	}
	if c.Width < 1 || c.Height < 1 || c.Width > 8000 || c.Height > 8000 {
		return errors.New("Das Bild darf höchstens 8000 Pixel breit und hoch sein.")
	}
	return nil
}

func (w *Web) artFile(rw http.ResponseWriter, r *http.Request) {
	if w.session(r, areaUser) == nil && w.session(r, areaAdmin) == nil && w.appSession(r) == nil && !(r.PathValue("kind") == artCard && w.publicGame(r.PathValue("game"))) {
		http.NotFound(rw, r)
		return
	}
	t, ok := games.Pictured(r.PathValue("game"))
	kind := r.PathValue("kind")
	if !ok || (kind != artCard && kind != artHero) {
		http.NotFound(rw, r)
		return
	}
	path, err := w.art.file(t, kind)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	rw.Header().Set("Content-Type", http.DetectContentType(b))
	rw.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = rw.Write(b)
}

func (w *Web) gamePicture(rw http.ResponseWriter, r *http.Request, s *session) {
	t, ok := games.ByID(r.PathValue("game"))
	if !ok {
		http.NotFound(rw, r)
		return
	}
	w.render(rw, s, "picture", page{Title: "Bild für " + t.Name, Active: "games",
		D: map[string]any{"Game": t, "Own": fileExists(w.art.own(t.ID))}})
}

func (w *Web) saveGamePicture(rw http.ResponseWriter, r *http.Request, s *session) {
	t, ok := games.ByID(r.PathValue("game"))
	if !ok {
		http.NotFound(rw, r)
		return
	}
	back, msg := "/admin/games/"+t.ID, "Das Bild ist gespeichert."
	err := func() error {
		f, h, err := r.FormFile("picture")
		if err != nil {
			if r.FormValue("remove") != "" {
				msg = "Das eigene Bild ist entfernt."
				return os.Remove(w.art.own(t.ID))
			}
			return errors.New("Bitte ein Bild wählen, das höchstens 1,8 MB groß ist.")
		}
		defer f.Close()
		if h.Size > maxOwnArt {
			return errors.New("Das Bild ist zu groß, erlaubt sind 1,8 MB.")
		}
		b, err := io.ReadAll(f)
		if err == nil {
			err = checkImage(b)
		}
		if err != nil {
			return err
		}
		return w.art.save(w.art.own(t.ID), b)
	}()
	if err == nil {
		w.store.Audit(s.who(), "Bild geändert: "+t.Name)
	}
	w.redirect(rw, r, s, back, msg, err)
}
