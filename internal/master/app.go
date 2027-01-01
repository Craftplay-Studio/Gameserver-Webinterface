package master

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The Android app uses the same handlers as the browser for everything that
// changes something, see session.app. It logs in with a key of its own instead
// of a cookie, so other websites cannot use it.

// appAPI grows when an older app cannot work with this master any more.
const appAPI = 1

const (
	appPath      = "/api/v1/"
	appUserTTL   = 30 * 24 * time.Hour // without use
	appAdminTTL  = 7 * 24 * time.Hour
	maxAppName   = 60
	maxAppDevice = 20 // per account, the oldest goes first
)

// device is a phone that stays signed in.
type device struct {
	ID      int64
	Hash    []byte
	UserID  int64
	Name    string
	Created int64
	Used    int64
}

func (d device) Seen() string { return time.Unix(d.Used, 0).Format("02.01.2006 15:04") }

func appTTL(role string) time.Duration {
	if role == RoleAdmin {
		return appAdminTTL
	}
	return appUserTTL
}

func (s *Store) devices(user int64) ([]device, error) {
	u, err := s.UserByID(user)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query("SELECT id,token,user_id,name,created,used FROM devices WHERE user_id=? AND used>? ORDER BY used DESC, id DESC",
		user, time.Now().Add(-appTTL(u.Role)).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []device
	for rows.Next() {
		var d device
		if err := rows.Scan(&d.ID, &d.Hash, &d.UserID, &d.Name, &d.Created, &d.Used); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) addDevice(d device) error {
	_, err := s.db.Exec("INSERT INTO devices(token,user_id,name,created,used) VALUES(?,?,?,?,?)", d.Hash, d.UserID, d.Name, d.Created, d.Used)
	if err == nil {
		_, err = s.db.Exec("DELETE FROM devices WHERE used<? OR user_id=? AND id NOT IN (SELECT id FROM devices WHERE user_id=? ORDER BY used DESC, id DESC LIMIT ?)",
			time.Now().Add(-appUserTTL).Unix(), d.UserID, d.UserID, maxAppDevice)
	}
	return err
}

// deleteDevice ends one device of a user, or all with id 0.
func (s *Store) deleteDevice(user, id int64) error {
	res, err := s.db.Exec("DELETE FROM devices WHERE user_id=? AND (?=0 OR id=?)", user, id, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Dieses Gerät ist schon abgemeldet.")
	}
	return nil
}

// appSession finds the device that sent a request.
func (w *Web) appSession(r *http.Request) *session {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || key == "" {
		return nil
	}
	d := device{Hash: tokenHash(key)}
	if w.store.db.QueryRow("SELECT id,user_id,name,created,used FROM devices WHERE token=?", d.Hash).
		Scan(&d.ID, &d.UserID, &d.Name, &d.Created, &d.Used) != nil {
		return nil
	}
	u, err := w.store.UserByID(d.UserID)
	now := time.Now()
	if err != nil || now.Sub(time.Unix(d.Used, 0)) > appTTL(u.Role) || u.Role == RoleAdmin && u.TOTP == nil {
		return nil
	}
	if now.Unix()-d.Used > 60 {
		d.Used = now.Unix()
		_, _ = w.store.db.Exec("UPDATE devices SET used=? WHERE id=?", d.Used, d.ID)
	}
	return &session{user: u, area: u.Role, hash: d.Hash, app: &d}
}

func answer(rw http.ResponseWriter, status int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(status)
	if err := json.NewEncoder(rw).Encode(v); err != nil {
		log.Print(err)
	}
}

// appResult is the answer to everything that changes something.
type appResult struct {
	OK    string `json:"ok,omitempty"`
	Error string `json:"error,omitempty"`
	// Code tells the app what to do: "login" or "password".
	Code string `json:"code,omitempty"`
}

func answerResult(rw http.ResponseWriter, ok, err string) {
	status := http.StatusOK
	if err != "" {
		ok, status = "", http.StatusUnprocessableEntity
	}
	answer(rw, status, appResult{OK: ok, Error: err})
}

type handler func(http.ResponseWriter, *http.Request, *session)

// appAuth is auth for the app. admin is for administrators only.
func (w *Web) appAuth(admin bool, h handler) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		s := w.appSession(r)
		if s == nil {
			answer(rw, http.StatusUnauthorized, appResult{Error: "Bitte melde dich neu an.", Code: "login"})
			return
		}
		if admin && s.area != areaAdmin {
			answer(rw, http.StatusForbidden, appResult{Error: "Dafür fehlt das Recht."})
			return
		}
		if s.user.MustChange && !strings.HasPrefix(r.URL.Path, appPath+"account") && r.URL.Path != appPath+"logout" {
			answer(rw, http.StatusForbidden, appResult{Error: "Bitte vergib zuerst ein eigenes Passwort.", Code: "password"})
			return
		}
		h(rw, r, s)
		if r.Method == http.MethodPost {
			w.sftp.poke()
		}
	}
}

func (w *Web) appRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+appPath+"hello", w.appHello)
	m.HandleFunc("POST "+appPath+"login", w.appLogin)
	m.HandleFunc("POST "+appPath+"forgot", w.appForgot)
	on := func(pattern string, h handler) {
		method, path, _ := strings.Cut(pattern, " ")
		m.HandleFunc(method+" "+appPath+path, w.appAuth(false, h))
	}
	on("GET home", w.appHome)
	on("GET server/{id}", w.appServer)
	on("GET server/{id}/log", w.appLog)
	on("GET server/{id}/players", w.appPlayers)
	on("GET server/{id}/usage", w.serverUsage)
	on("POST server/{id}/{action}", w.serverAction)
	on("POST bulk", w.bulk)
	on("GET account", w.appAccount)
	on("GET account/app", w.appTOTP)
	on("POST account/password", w.changePassword)
	on("POST account/email", w.changeEmail)
	on("POST account/app", w.changeTOTP)
	on("POST account/app-off", w.removeTOTP)
	on("POST account/sftp", w.changeSFTP)
	on("POST account/device", w.dropDevice)
	on("POST logout", w.appLogout)
}

type appBrand struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Logo  string `json:"logo,omitempty"` // "" = the symbol of the app
}

func (w *Web) appBrand() appBrand {
	b := w.brand()
	out := appBrand{Name: b.Name, Color: b.Color}
	if b.Logo != 0 {
		out.Logo = b.Symbol()
	}
	return out
}

// appHello lets the app check an address. Anybody can ask, so it does not tell
// the version.
func (w *Web) appHello(rw http.ResponseWriter, _ *http.Request) {
	answer(rw, http.StatusOK, map[string]any{"app": "gameserver-webinterface", "api": appAPI, "brand": w.appBrand()})
}

func (w *Web) appLogin(rw http.ResponseWriter, r *http.Request) {
	u, msg, err := w.checkLogin(r, "")
	if err != nil {
		fatal(rw, err)
		return
	}
	if msg != "" {
		answerResult(rw, "", msg)
		return
	}
	if u.Role == RoleAdmin && u.TOTP == nil {
		answerResult(rw, "", "Administratoren brauchen einen Authentifikator. Melde dich dafür einmal im Browser an und richte ihn dort ein.")
		return
	}
	name := strings.TrimSpace(r.PostFormValue("device"))
	if n := []rune(name); len(n) > maxAppName {
		name = string(n[:maxAppName])
	}
	if name == "" {
		name = "Android"
	}
	key, hash := newToken()
	now := time.Now().Unix()
	if err := w.store.addDevice(device{Hash: hash, UserID: u.ID, Name: name, Created: now, Used: now}); err != nil {
		fatal(rw, err)
		return
	}
	w.store.Audit(u.Name, "mit der App angemeldet ("+name+") von "+clientIP(r))
	answer(rw, http.StatusOK, map[string]any{"key": key, "name": u.Name, "role": u.Role})
}

func (w *Web) appForgot(rw http.ResponseWriter, r *http.Request) {
	if w.limit.try("forgot|"+source(clientIP(r)), 5) {
		name := strings.TrimSpace(r.PostFormValue("name"))
		go func() { // one of them finds nobody
			w.sendReset(name, areaUser)
			w.sendReset(name, areaAdmin)
		}()
	}
	answerResult(rw, "Wenn es das Konto gibt, ist eine E-Mail mit einem Link unterwegs. Er gilt 30 Minuten.", "")
}

func (w *Web) appLogout(rw http.ResponseWriter, _ *http.Request, s *session) {
	_ = w.store.deleteDevice(s.user.ID, s.app.ID)
	answerResult(rw, "Abgemeldet.", "")
}

// --- servers ---

type appServer struct {
	liveServer
	Name    string `json:"name"`
	Game    string `json:"game"`
	Address string `json:"address"`
	Owner   string `json:"owner,omitempty"` // for administrators
	Slave   string `json:"slave,omitempty"`
	Color   string `json:"color"`
	Card    string `json:"card,omitempty"`
	Hero    string `json:"hero,omitempty"`
	Cover   string `json:"cover,omitempty"`
	May     bool   `json:"may"` // start and stop
	Working bool   `json:"working"`
	Message string `json:"message,omitempty"`
}

func (w *Web) appServerOf(v serverRow, admin bool) appServer {
	x := appServer{liveServer: liveOf(v), Name: v.Name, Game: v.Game.Name, Address: v.Address(), Color: v.Game.Color,
		Card: w.art.url(v.Game, artCard), Hero: w.art.url(v.Game, artHero), Cover: w.art.cover(v.Game),
		May: v.Perm.Start, Working: v.Working(), Message: v.Note(admin)}
	if admin {
		x.Owner, x.Slave = v.Owner, v.Slave.Name
	}
	return x
}

// Note is what the page of a server says about its last task.
func (r serverRow) Note(admin bool) string {
	if r.Status.Message == "" || admin || r.Working() || r.Crashed() {
		return r.Status.Message
	}
	return "Die letzte Aufgabe ist fehlgeschlagen, bitte den Administrator informieren."
}

func (w *Web) appRows(s *session, only int64) ([]serverRow, error) {
	rows, _, _, err := w.rowsWith(s, only, func([]Slave) (map[int64]proto.ServerStatus, map[int64]bool, error) {
		return w.liveStatuses(3 * time.Second)
	})
	return rows, err
}

type appSlave struct {
	slaveLoad
	Name string       `json:"name"`
	Host string       `json:"host"`
	Load []appLoadBar `json:"load"`
}

type appLoadBar struct {
	loadBar
	Label string `json:"label"`
}

func (w *Web) appHome(rw http.ResponseWriter, _ *http.Request, s *session) {
	rows, err := w.appRows(s, 0)
	if err != nil {
		fatal(rw, err)
		return
	}
	admin := s.area == areaAdmin
	out := struct {
		API      int         `json:"api"`
		Version  string      `json:"version"`
		Name     string      `json:"name"`
		Role     string      `json:"role"`
		Brand    appBrand    `json:"brand"`
		Headline string      `json:"headline"`
		Servers  []appServer `json:"servers"`
		Slaves   []appSlave  `json:"slaves,omitempty"`
	}{API: appAPI, Version: w.updates.version, Name: s.user.Name, Role: s.user.Role, Brand: w.appBrand(), Headline: headline(rows), Servers: []appServer{}}
	for _, v := range rows {
		out.Servers = append(out.Servers, w.appServerOf(v, admin))
	}
	if admin {
		slaves, err := w.loadedSlaves(rows)
		if err != nil {
			fatal(rw, err)
			return
		}
		for _, sl := range slaves {
			x := appSlave{slaveLoad: sl.Load(), Name: sl.Name, Host: sl.Host}
			for _, b := range x.Bars {
				x.Load = append(x.Load, appLoadBar{b, b.Label})
			}
			x.Bars = nil
			out.Slaves = append(out.Slaves, x)
		}
	}
	answer(rw, http.StatusOK, out)
}

// appRow is access with the state of the last seconds, which the app asks for
// all the time.
func (w *Web) appRow(rw http.ResponseWriter, r *http.Request, s *session) (serverRow, bool) {
	if id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); id > 0 {
		rows, err := w.appRows(s, id)
		if err != nil {
			fatal(rw, err)
			return serverRow{}, false
		}
		if len(rows) == 1 {
			return rows[0], true
		}
	}
	answer(rw, http.StatusNotFound, appResult{Error: "Diesen Server gibt es nicht oder du hast keinen Zugriff mehr."})
	return serverRow{}, false
}

func (w *Web) appServer(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.appRow(rw, r, s)
	if !ok {
		return
	}
	type page struct {
		Value string `json:"value"`
		Label string `json:"label"`
	}
	admin := s.area == areaAdmin
	out := struct {
		appServer
		RAMMB   int      `json:"ram"`
		Slots   int      `json:"slots,omitempty"`
		Cores   int      `json:"cores,omitempty"`
		Console bool     `json:"console"` // may see the output
		Command bool     `json:"command"` // can send commands
		Install bool     `json:"install"` // may see the install log
		Pages   []page   `json:"pages"`
		Plans   []string `json:"plans,omitempty"`
	}{appServer: w.appServerOf(v, admin), RAMMB: v.RAMMB, Slots: v.Slots, Cores: v.Status.Cores,
		Console: v.Perm.Console, Command: v.Perm.Console && v.Running() && v.Game.Console, Install: admin}
	for _, t := range tabs(v, admin) {
		for _, p := range t.Subs {
			out.Pages = append(out.Pages, page{p.Value, p.Label})
		}
	}
	if len(scheduleActions(v)) > 0 {
		plans, err := w.schedules(v)
		if err != nil {
			fatal(rw, err)
			return
		}
		for _, p := range plans {
			out.Plans = append(out.Plans, p.Name+": "+p.DaysText+", "+p.Time)
		}
	}
	answer(rw, http.StatusOK, out)
}

// logKind chooses between the output of the game and that of the installation.
// The install log shows paths and Steam output, so it is for admins only.
func logKind(v serverRow, admin bool, want string) string {
	if admin && (v.Working() || v.Status.State == proto.StateError && !v.Crashed() || want == "install") {
		return "install"
	}
	return "server"
}

func (w *Web) appLog(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.appRow(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Console {
		answer(rw, http.StatusForbidden, appResult{Error: "Für die Konsole fehlt das Recht."})
		return
	}
	kind := logKind(v, s.area == areaAdmin, r.URL.Query().Get("kind"))
	lines := []string{}
	if v.Status.State != stateUnknown {
		lines = append(lines, w.logLines(v, kind)...)
	}
	answer(rw, http.StatusOK, map[string]any{"kind": kind, "lines": lines})
}

func (w *Web) appPlayers(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.appRow(rw, r, s)
	if !ok {
		return
	}
	type player struct {
		Key  string `json:"key"`
		Name string `json:"name"`
		Info string `json:"info,omitempty"`
	}
	d, err := w.playersPage(v)
	out := struct {
		Running bool     `json:"running"`
		Players []player `json:"players"`
		More    int      `json:"more"` // the game does not name them
		Kick    bool     `json:"kick"`
		Ban     bool     `json:"ban"`
		Unban   bool     `json:"unban"`
		Banned  []player `json:"banned"`
		Plan    bool     `json:"plan"` // may announce a restart
		Restart string   `json:"restart,omitempty"`
		By      string   `json:"by,omitempty"`
		Note    string   `json:"note,omitempty"`
		Error   string   `json:"error,omitempty"`
	}{Running: v.Running(), More: d.More, Players: []player{}, Banned: []player{},
		Kick: v.Perm.Console && d.Crowd.Kick != "", Ban: v.Perm.Console && d.Crowd.Ban != "", Unban: v.Perm.Console && d.Crowd.Unban != "",
		Plan: v.Perm.Start && (d.Crowd.Say != "" || d.Restart != nil)}
	if err != nil {
		out.Error = err.Error()
	}
	times := d.Times()
	for _, p := range d.List {
		x := player{Key: playerKey(p), Name: p.Name}
		if x.Name == "" {
			x.Name = "Verbindet sich gerade"
		}
		if times {
			x.Info = "seit " + d.Since(p)
		}
		out.Players = append(out.Players, x)
	}
	for _, b := range d.Bans {
		out.Banned = append(out.Banned, player{playerKey(b.Player), b.Player.Name, "am " + time.Unix(b.At, 0).Format("02.01.2006") + " von " + b.By})
	}
	if d.Restart != nil {
		out.Restart, out.By = d.Restart.Clock(), d.Restart.By
	}
	switch {
	case d.Crowd.Kick == "":
		out.Note = "Dieses Spiel kann von hier aus niemanden kicken oder bannen."
	case d.Crowd.Ban == "":
		out.Note = "Bannen geht bei diesem Spiel nicht von hier aus."
	}
	answer(rw, http.StatusOK, out)
}

// --- own account ---

func (w *Web) appAccount(rw http.ResponseWriter, _ *http.Request, s *session) {
	type dev struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Seen string `json:"seen"`
		This bool   `json:"this"`
	}
	type place struct {
		Host        string   `json:"host"`
		Port        int      `json:"port"`
		Fingerprint string   `json:"fingerprint,omitempty"`
		Servers     []string `json:"servers"`
	}
	sftp, err := w.sftpData(s.user)
	if err != nil {
		fatal(rw, err)
		return
	}
	list, err := w.store.devices(s.user.ID)
	if err != nil {
		fatal(rw, err)
		return
	}
	out := struct {
		Name    string  `json:"name"`
		Email   string  `json:"email"`
		Role    string  `json:"role"`
		Must    bool    `json:"must"` // has to set a new password first
		TOTP    bool    `json:"totp"`
		SFTP    bool    `json:"sftp"`
		Places  []place `json:"places"`
		Devices []dev   `json:"devices"`
	}{s.user.Name, s.user.Email, s.user.Role, s.user.MustChange, s.user.TOTP != nil, sftp.On, []place{}, []dev{}}
	for _, p := range sftp.Places {
		out.Places = append(out.Places, place{p.Host, p.Port, p.Fingerprint, p.Servers})
	}
	for _, d := range list {
		out.Devices = append(out.Devices, dev{d.ID, d.Name, d.Seen(), d.ID == s.app.ID})
	}
	answer(rw, http.StatusOK, out)
}

// appTOTP starts the setup of a new authenticator.
func (w *Web) appTOTP(rw http.ResponseWriter, _ *http.Request, s *session) {
	if s.user.MustChange {
		answerResult(rw, "", "Bitte vergib zuerst ein eigenes Passwort.")
		return
	}
	d, err := w.enrollData(s.user)
	if err != nil {
		fatal(rw, err)
		return
	}
	answer(rw, http.StatusOK, map[string]string{"secret": d.Secret, "uri": d.URI})
}

// dropDevice signs out one device of the own account, in the app and in the
// browser.
func (w *Web) dropDevice(rw http.ResponseWriter, r *http.Request, s *session) {
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil || id <= 0 {
		err = errors.New("Dieses Gerät gibt es nicht.")
	} else {
		err = w.store.deleteDevice(s.user.ID, id)
	}
	if err == nil {
		w.store.Audit(s.who(), "ein Gerät mit der App abgemeldet")
	}
	w.redirect(rw, r, s, ownPath(s)+"#geraete", "Das Gerät ist abgemeldet.", err)
}

// dropDevices signs out the devices of another account.
func (w *Web) dropDevices(rw http.ResponseWriter, r *http.Request, s *session) {
	u, ok := w.account(rw, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64) // 0 = all
	err := w.store.deleteDevice(u.ID, id)
	if err == nil {
		w.store.Audit(s.who(), "Geräte von „"+u.Name+"“ abgemeldet")
	}
	w.redirect(rw, r, s, "/admin/accounts/"+r.PathValue("id"), "Abgemeldet.", err)
}
