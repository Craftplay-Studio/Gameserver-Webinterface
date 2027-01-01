package master

import (
	"bytes"
	"crypto/tls"
	"embed"
	"encoding/base64"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"rsc.io/qr"
)

//go:embed templates static
var assets embed.FS

const (
	areaUser   = "user"
	areaAdmin  = "admin"
	areaEnroll = "enroll" // admin who still has to set up the second factor
	sessionTTL = 12 * time.Hour
)

type Web struct {
	store     *Store
	publicURL string
	pages     map[string]*template.Template
	limit     limiter
	create    sync.Mutex // one server creation at a time
	trackMu   sync.Mutex // one change of the extras of Trackmania at a time

	mu    sync.Mutex
	flash map[string][2]string // session token hash -> {ok, error}

	monitor monitorState
	warned  warnedRestarts
	moves   moveState
	live    liveCache

	// send, workshop and post are replaced in tests.
	post        func(url string, body []byte) error
	send        func(c MailConfig, to, subject, text string) error
	workshop    func(ids []uint64) (map[uint64]workshopItem, error)
	collections func(ids []uint64) (map[uint64][]uint64, error)
	browse      func(app int, query, sort string, page int) ([]uint64, error)
	packs       packAPI
	art         *artStore
	updates     updates
	sftp        sftpSync
}

type page struct {
	Title   string
	Area    string // "user" or "admin", decides colour and navigation
	Active  string
	User    *User
	Actor   *User
	OK      string
	Err     string
	Refresh bool
	Wide    bool // a page for visitors with the full width
	Brand   brand
	Status  bool // the public page is on
	D       any
}

type session struct {
	user  User
	area  string
	hash  []byte
	actor *User   // set while an administrator views this user's area
	app   *device // set when the request comes from the app, which gets JSON
}

// who names the person for the audit log.
func (s *session) who() string {
	if s.actor != nil {
		return s.actor.Name + " als " + s.user.Name
	}
	return s.user.Name
}

func NewWeb(s *Store, publicURL string) (*Web, error) {
	w := &Web{store: s, publicURL: strings.TrimRight(publicURL, "/"), pages: map[string]*template.Template{}, art: newArtStore(filepath.Join(s.dir, "bilder")),
		flash: map[string][2]string{}, send: sendMail, workshop: workshopDetails, collections: workshopCollections, browse: workshopBrowse, post: postJSON,
		packs: packAPI{"https://api.modrinth.com", "https://api.curseforge.com", "https://api.feed-the-beast.com/v1/modpacks/public", "https://api.technicpack.net",
			func() string { return s.secret("curseforge") }}}
	w.sftp.wake, w.sftp.sent = make(chan struct{}, 1), map[int64]sftpSent{}
	w.updates.token = func() string { return s.secret("github") }
	funcs := template.FuncMap{
		"gb": func(mb int) string { return strconv.FormatFloat(float64(mb)/1024, 'f', -1, 64) },
		"gb1": func(mb int) string {
			return strings.Replace(strconv.FormatFloat(float64(mb)/1024, 'f', 1, 64), ".", ",", 1)
		},
		// settings are the pages below "Einstellungen".
		"settings": func(active string) bool {
			return slices.Contains([]string{"look", "status", "slaves", "email", "steam", "extras", "updates"}, active)
		},
		"cover":     func(t games.Template) string { return w.art.cover(t) },
		"art":       func(t games.Template, kind string) string { return w.art.url(t, kind) },
		"playerkey": playerKey,
		"class":     stateClass, "state": stateText,
		"add": func(a, b int) int { return a + b },
		"pct": func(a, b int) int {
			if b <= 0 {
				return 0
			}
			return min(100, a*100/b)
		},
		"lap": lap, "hours": hours,
		"size": func(n int64) string {
			v, unit := float64(n)/(1<<30), " GB"
			switch {
			case n < 1<<10:
				return strconv.FormatInt(n, 10) + " Byte"
			case n < 1<<20:
				v, unit = float64(n)/(1<<10), " KB"
			case n < 1<<30:
				v, unit = float64(n)/(1<<20), " MB"
			}
			return strings.Replace(strconv.FormatFloat(v, 'f', 1, 64), ".", ",", 1) + unit
		},
		"date": func(t time.Time) string { return t.Format("02.01.2006 15:04") },
		"unix": func(n int64) string {
			if n == 0 {
				return "noch nie"
			}
			return time.Unix(n, 0).Format("02.01.2006 15:04")
		},
		"prefix": func(area string) string {
			if area == areaAdmin {
				return "/admin"
			}
			return ""
		},
	}
	names, err := fs.Glob(assets, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		short := strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")
		if short == "layout" {
			continue
		}
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(assets, "templates/layout.html", n)
		if err != nil {
			return nil, err
		}
		w.pages[short] = t
	}
	return w, nil
}

func (w *Web) Handler() http.Handler {
	m := http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	m.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	for _, area := range []string{areaUser, areaAdmin} {
		p := ""
		if area == areaAdmin {
			p = "/admin"
		}
		m.HandleFunc("GET "+p+"/login", w.loginForm(area))
		m.HandleFunc("POST "+p+"/login", w.login(area))
		m.HandleFunc("GET "+p+"/forgot", w.forgotForm(area))
		m.HandleFunc("POST "+p+"/forgot", w.forgot(area))
		m.HandleFunc("GET "+p+"/password", w.auth(area, w.passwordForm))
		m.HandleFunc("POST "+p+"/password", w.auth(area, w.changePassword))
		m.HandleFunc("POST "+p+"/password/email", w.auth(area, w.changeEmail))
		m.HandleFunc("POST "+p+"/password/app", w.auth(area, w.changeTOTP))
		m.HandleFunc("POST "+p+"/password/app-off", w.auth(area, w.removeTOTP))
		m.HandleFunc("POST "+p+"/password/sftp", w.auth(area, w.changeSFTP))
		m.HandleFunc("POST "+p+"/password/device", w.auth(area, w.dropDevice))
		m.HandleFunc("POST "+p+"/logout", w.auth(area, w.logout))
		m.HandleFunc("GET "+p+"/live", w.auth(area, w.liveState))
		m.HandleFunc("POST "+p+"/bulk", w.auth(area, w.bulk))
		m.HandleFunc("GET "+p+"/server/{id}", w.auth(area, w.serverPage))
		m.HandleFunc("POST "+p+"/server/{id}/{action}", w.auth(area, w.serverAction))
		m.HandleFunc("GET "+p+"/server/{id}/log", w.auth(area, w.serverLog))
		m.HandleFunc("GET "+p+"/server/{id}/screen", w.auth(area, w.serverScreen))
		m.HandleFunc("POST "+p+"/server/{id}/screen", w.auth(area, w.screenInput))
		m.HandleFunc("GET "+p+"/server/{id}/usage", w.auth(area, w.serverUsage))
		m.HandleFunc("GET "+p+"/server/{id}/download", w.auth(area, w.downloadFile))
		m.HandleFunc("POST "+p+"/server/{id}/upload", w.auth(area, w.uploadFile))
		m.HandleFunc("GET "+p+"/server/{id}/backup/{name}", w.auth(area, w.downloadBackup))
		m.HandleFunc("POST "+p+"/server/{id}/backup/upload", w.auth(area, w.uploadBackup))
	}
	w.appRoutes(m)
	m.HandleFunc("GET /art/{game}/{kind}", w.artFile)
	m.HandleFunc("GET /brand/logo", w.brandLogo)
	m.HandleFunc("GET /brand/style.css", w.brandSheet)
	m.HandleFunc("GET /status", w.statusPage)
	m.HandleFunc("GET /status/live", w.statusLive)
	m.HandleFunc("GET /reset", w.resetForm)
	m.HandleFunc("POST /reset", w.reset)
	m.HandleFunc("GET /{$}", w.auth(areaUser, w.myServers))

	m.HandleFunc("GET /admin/2fa", w.enrollForm)
	m.HandleFunc("POST /admin/2fa", w.enroll)
	admin := func(pattern string, h func(http.ResponseWriter, *http.Request, *session)) {
		m.HandleFunc(pattern, w.auth(areaAdmin, h))
	}
	admin("GET /admin/{$}", w.dashboard)
	admin("GET /admin", w.dashboard)
	admin("GET /admin/servers", w.serverList)
	admin("GET /admin/servers/new", w.wizard)
	admin("POST /admin/servers", w.createServer)
	admin("GET /admin/games", w.games)
	admin("GET /admin/games/{game}", w.gamePicture)
	admin("POST /admin/games/{game}", w.saveGamePicture)
	admin("GET /admin/slaves", w.slaves)
	admin("GET /admin/slaves/{id}", w.slaveForm)
	admin("POST /admin/slaves", w.saveSlave)
	admin("POST /admin/slaves/{id}/delete", w.deleteSlave)
	admin("POST /admin/slaves/{id}/update", w.updateSlave)
	admin("GET /admin/updates", w.updatesPage)
	admin("GET /admin/updates/state", w.updateState)
	admin("POST /admin/updates", w.updateMaster)
	admin("POST /admin/updates/check", w.checkUpdate)
	admin("POST /admin/updates/token", w.saveUpdateToken)
	admin("GET /admin/accounts", w.accounts)
	admin("POST /admin/accounts", w.createAccount)
	admin("GET /admin/accounts/{id}", w.accountForm)
	admin("POST /admin/accounts/{id}", w.updateAccount)
	admin("POST /admin/accounts/{id}/delete", w.deleteAccount)
	admin("POST /admin/accounts/{id}/sftp-off", w.sftpOff)
	admin("POST /admin/accounts/{id}/devices-off", w.dropDevices)
	admin("POST /admin/accounts/{id}/view", w.viewAccount)
	admin("GET /admin/settings", func(rw http.ResponseWriter, r *http.Request, _ *session) {
		http.Redirect(rw, r, "/admin/look", http.StatusSeeOther)
	})
	admin("GET /admin/look", w.lookPage)
	admin("POST /admin/look", w.saveLook)
	admin("GET /admin/status", w.statusForm)
	admin("POST /admin/status", w.saveStatus)
	admin("GET /admin/email", w.emailForm)
	admin("POST /admin/email", w.saveEmail)
	admin("GET /admin/log", w.auditLog)
	admin("GET /admin/extras", w.extrasPage)
	admin("POST /admin/extras/discord", w.saveDiscord)
	admin("POST /admin/extras/offsite", w.saveOffsite)
	admin("POST /admin/extras/curseforge", w.saveCurseForge)
	admin("GET /admin/steam", w.steamPage)
	admin("POST /admin/steam", w.saveSteam)
	admin("POST /admin/steam/{id}/delete", w.deleteSteam)

	cop := http.NewCrossOriginProtection()
	h := cop.Handler(m)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		hd := rw.Header()
		hd.Set("Content-Security-Policy", csp(""))
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Strict-Transport-Security", "max-age=31536000")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			hd.Set("Cache-Control", "no-store")
		}
		limit := int64(2 << 20)
		if strings.HasSuffix(r.URL.Path, "/upload") && strings.Contains(r.URL.Path, "/server/") {
			limit = proto.MaxInstaller // the handler checks the session and sets a lower limit
		}
		r.Body = http.MaxBytesReader(rw, r.Body, limit)
		h.ServeHTTP(rw, r)
	})
}

func cookieName(area string) string {
	if area == areaUser {
		return "__Host-gsw-user"
	}
	return "__Host-gsw-admin"
}

func (w *Web) session(r *http.Request, area string) *session {
	c, err := r.Cookie(cookieName(area))
	if err != nil {
		return nil
	}
	h := tokenHash(c.Value)
	var uid, exp, actorID int64
	var got string
	if w.store.db.QueryRow("SELECT user_id,area,expires,actor FROM sessions WHERE token=?", h).Scan(&uid, &got, &exp, &actorID) != nil {
		return nil
	}
	if exp < time.Now().Unix() || (got != area && !(area == areaAdmin && got == areaEnroll)) {
		return nil
	}
	u, err := w.store.UserByID(uid)
	if err != nil {
		return nil
	}
	s := &session{user: u, area: got, hash: h}
	if actorID != 0 {
		a, err := w.store.UserByID(actorID)
		if err != nil || a.Role != RoleAdmin || got != areaUser {
			return nil
		}
		s.actor = &a
	}
	return s
}

func (w *Web) startSession(rw http.ResponseWriter, u User, area string) error {
	return w.newSession(rw, u, area, 0)
}

func (w *Web) newSession(rw http.ResponseWriter, u User, area string, actor int64) error {
	tok, hash := newToken()
	_, _ = w.store.db.Exec("DELETE FROM sessions WHERE expires<?", time.Now().Unix())
	if _, err := w.store.db.Exec("INSERT INTO sessions(token,user_id,area,expires,actor) VALUES(?,?,?,?,?)",
		hash, u.ID, area, time.Now().Add(sessionTTL).Unix(), actor); err != nil {
		return err
	}
	http.SetCookie(rw, &http.Cookie{Name: cookieName(area), Value: tok, Path: "/", Secure: true, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	return nil
}

func (w *Web) auth(area string, h func(http.ResponseWriter, *http.Request, *session)) http.HandlerFunc {
	login := "/login"
	if area == areaAdmin {
		login = "/admin/login"
	}
	return func(rw http.ResponseWriter, r *http.Request) {
		s := w.session(r, area)
		if s == nil || (area == areaAdmin && s.user.Role != RoleAdmin) || (area == areaUser && s.user.Role != RoleUser) {
			http.Redirect(rw, r, login, http.StatusSeeOther)
			return
		}
		if s.area == areaEnroll {
			http.Redirect(rw, r, "/admin/2fa", http.StatusSeeOther)
			return
		}
		// "Mein Konto" belongs to the user, an administrator changes it under
		// "Benutzerverwaltung".
		if s.actor != nil && strings.HasPrefix(r.URL.Path, "/password") {
			http.Redirect(rw, r, "/", http.StatusSeeOther)
			return
		}
		if s.actor == nil && s.user.MustChange && !strings.HasSuffix(r.URL.Path, "/password") && !strings.HasSuffix(r.URL.Path, "/logout") {
			http.Redirect(rw, r, strings.TrimSuffix(login, "/login")+"/password", http.StatusSeeOther)
			return
		}
		h(rw, r, s)
		if r.Method == http.MethodPost {
			w.sftp.poke() // rights, owners or names may have changed
		}
	}
}

func (w *Web) render(rw http.ResponseWriter, s *session, name string, p page) {
	if s != nil && s.app != nil {
		answerResult(rw, p.OK, p.Err)
		return
	}
	if s != nil {
		p.User, p.Actor = &s.user, s.actor
		if p.Area == "" {
			p.Area = s.area
		}
		w.mu.Lock()
		if f, ok := w.flash[string(s.hash)]; ok {
			if p.OK == "" {
				p.OK = f[0]
			}
			if p.Err == "" {
				p.Err = f[1]
			}
			delete(w.flash, string(s.hash))
		}
		w.mu.Unlock()
	}
	p.Brand, p.Status = w.brand(), w.statusConfig().On
	var b bytes.Buffer
	if err := w.pages[name].Execute(&b, p); err != nil {
		log.Printf("Vorlage %s: %v", name, err)
		http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = rw.Write(b.Bytes())
}

// redirect shows msg (or err) on the next page.
func (w *Web) redirect(rw http.ResponseWriter, r *http.Request, s *session, to, msg string, err error) {
	if s.app != nil {
		w.live.forget()
		text := ""
		if err != nil {
			text = err.Error()
		}
		answerResult(rw, msg, text)
		return
	}
	f := [2]string{msg, ""}
	if err != nil {
		f = [2]string{"", err.Error()}
	}
	w.mu.Lock()
	w.flash[string(s.hash)] = f
	w.mu.Unlock()
	http.Redirect(rw, r, to, http.StatusSeeOther)
}

func fatal(rw http.ResponseWriter, err error) {
	log.Print(err)
	http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func qrDataURL(text string) template.URL {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG()))
}

// certLoader reloads the certificate when the file changes (renewal).
func certLoader(certFile, keyFile string) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var mu sync.Mutex
	var cur *tls.Certificate
	var stamp time.Time
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		st, err := os.Stat(certFile)
		if err == nil && (cur == nil || !st.ModTime().Equal(stamp)) {
			c, lerr := tls.LoadX509KeyPair(certFile, keyFile)
			if lerr == nil {
				cur, stamp = &c, st.ModTime()
			}
			err = lerr
		}
		if cur != nil {
			return cur, nil // keep serving the old one during a renewal
		}
		return nil, err
	}
}

// csp is the content security policy, with one more source for images if needed.
func csp(images string) string {
	return "default-src 'self'; img-src 'self' data:" + images + "; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
}
