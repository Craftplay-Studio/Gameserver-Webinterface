package master

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func apiPath(v serverRow) string { return "/v1/servers/" + strconv.FormatInt(v.ID, 10) }

func expandID(v serverRow, file string) string {
	return strings.ReplaceAll(file, "{ID}", strconv.FormatInt(v.ID, 10))
}

// steamLogin returns the account of a server with its password, for the slave
// only. It never reaches a page.
func (w *Web) steamLogin(v serverRow, guard string) (*proto.SteamLogin, error) {
	if v.Account == 0 {
		return nil, nil
	}
	a, err := w.store.SteamAccount(v.Account)
	if err != nil {
		return nil, errors.New("Der Steam-Zugang dieses Servers fehlt.")
	}
	return &proto.SteamLogin{User: a.User, Password: a.Password, Guard: strings.TrimSpace(guard)}, nil
}

// initFiles are the first configuration files of a server.
func initFiles(v serverRow) []proto.InitFile {
	clean := strings.NewReplacer(`"`, "", `\`, "", "\n", "")
	var out []proto.InitFile
	for _, f := range v.Game.Init {
		f.Content = strings.NewReplacer("{NAME}", clean.Replace(v.GameName), "{SECRET}", newSecret()).Replace(f.Content)
		f.Path = expandID(v, f.Path)
		out = append(out, f)
	}
	return out
}

var versionName = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,40}$`)

func parseVersion(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s != "" && !versionName.MatchString(s) {
		return "", errors.New("Diese Version ist ungültig. Beispiel: 1.21.4")
	}
	return s, nil
}

func (w *Web) install(v serverRow, update, backup bool, guard string) error {
	login, err := w.steamLogin(v, guard)
	if err != nil {
		return err
	}
	req := proto.InstallRequest{AppID: v.Game.AppID, Update: update, Backup: backup, Steam: login, MemoryMB: v.RAMMB,
		AppMod: v.Game.AppMod, Windows: v.Game.Windows, Wine: v.Game.Wine, Source: v.Game.Source, Version: v.Version}
	if backup {
		req.Offsite = w.offsite()
	}
	req.Init = initFiles(v)
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/install", req, nil)
}

func parseSlots(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 1000 {
		return 0, errors.New("Die Slots müssen eine Zahl von 1 bis 1000 sein.")
	}
	return n, nil
}

// --- the page ---

type foundView struct {
	proto.FoundMod
	Gone bool // Steam does not have it any more
}

type modView struct {
	proto.Mod
	Unknown  bool // taken over from uploaded files
	Outdated bool
}

type serverData struct {
	serverRow
	Tab     string
	Tabs    []tab
	Subs    []option // the second row
	Players playersView
	Log     []string
	LogKind string
	Users   []accessRow

	Fields   []fieldGroup
	Files    []string
	Path     string
	Content  string
	NewFile  bool
	Backups  []proto.Backup
	Offsite  offsiteView
	Mods     []modView
	Found    []foundView // uploaded with the server, not managed yet
	ModsOld  bool        // updates are available
	Search   modSearch
	Accounts []SteamAccount

	Pack    packView
	Track   trackView
	Extras  trackExtrasView
	Records trackRecordsView
	Setup   controllerView

	Dir       string
	Parent    string
	Entries   []entryView
	Schedules []scheduleView
	Actions   []option // schedule actions this person may plan
	Zone      string
	Clusters  []clusterView // which the server can join
	Targets   []slaveRow    // where the server can move
}

// tab is one entry of the first row, with the pages below it in the second.
type tab struct {
	Label string
	Subs  []option // value = ?tab=, label
	On    bool
}

func (t tab) Value() string { return t.Subs[0].Value }

func tabs(v serverRow, admin bool) []tab {
	track := v.Game.RCON == "trackmania"
	mods := "Mods"
	if track {
		mods = "Maps"
	}
	type sub struct {
		tab, label string
		show       bool
	}
	all := []struct {
		label string
		subs  []sub
	}{
		{"Übersicht", []sub{
			{"", "Konsole", true},
			{"screen", "Bildschirm", v.Perm.Console && v.Game.Screen},
			{"usage", "Auslastung", true}}},
		{"Spieler", []sub{{"players", "Spieler", v.HasPlayers()}}},
		{"Einstellungen", []sub{
			{"settings", "Servereinstellungen", v.Perm.Settings && (len(v.Game.Fields)+len(v.Game.Forms) > 0 || strings.Contains(v.Command, "{NAME}"))},
			{"start", "Startbefehl", v.Perm.StartCmd},
			{"files", "Config-Editor", v.Perm.Files}}},
		{mods, []sub{
			{"mods", "Mods", v.Perm.Mods && v.Game.Mods != ""},
			{"maps", "Maps und Modi", v.Perm.Mods && track},
			{"controller", "Controller", v.Perm.Mods && track},
			{"extras", "Extras", v.Perm.Mods && track},
			{"records", "Rekorde", v.Perm.Mods && track},
			{"modpacks", "Modpacks", v.Perm.Mods && v.Game.Minecraft()}}},
		{"Dateien", []sub{{"manager", "Dateien", v.Perm.Manager}}},
		{"Wartung", []sub{
			{"backups", "Backups", v.Perm.Backups},
			{"schedule", "Zeitplan", v.Perm.Backups || v.Perm.Start || v.Perm.Update},
			{"update", "Update", v.Perm.Update}}},
		{"Verwaltung", []sub{{"admin", "Verwaltung", admin}}},
	}
	var out []tab
	for _, g := range all {
		t := tab{Label: g.label}
		for _, x := range g.subs {
			if x.show {
				t.Subs = append(t.Subs, option{Value: x.tab, Label: x.label})
			}
		}
		if len(t.Subs) == 1 {
			t.Label = t.Subs[0].Label
		}
		if len(t.Subs) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// HasPlayers says whether something can be told about the players.
func (r serverRow) HasPlayers() bool {
	c := r.Game.Crowd()
	return c.List != "" || c.Say != "" || r.Game.Query != "" || r.Game.QueryKind != ""
}

func (w *Web) serverPage(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	admin := s.area == areaAdmin
	d := serverData{serverRow: v, Tabs: tabs(v, admin), LogKind: "server"}
	q := r.URL.Query()
	for i, g := range d.Tabs {
		if slices.ContainsFunc(g.Subs, func(o option) bool { return o.Value == q.Get("tab") }) {
			d.Tab = q.Get("tab")
			d.Tabs[i].On = true
			if len(g.Subs) > 1 {
				d.Subs = g.Subs
			}
		}
	}
	if d.Tab == "" {
		d.Tabs[0].On, d.Subs = true, d.Tabs[0].Subs
	}
	online := v.Status.State != stateUnknown
	p := page{Title: v.Name, Active: "servers"}
	var err error
	switch d.Tab {
	case "":
		// The install log shows paths and Steam output, so it is for admins only.
		if admin && (v.Working() || v.Status.State == proto.StateError && !v.Crashed() || q.Get("log") == "install") {
			d.LogKind = "install"
		}
		if v.Perm.Console && online {
			d.Log = w.logLines(v, d.LogKind)
		}
		if len(scheduleActions(v)) > 0 {
			d.Schedules, err = w.schedules(v)
		}
	case "players":
		d.Players, err = w.playersPage(v)
	case "settings":
		d.Fields, err = w.fields(v)
	case "files":
		if online {
			err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/files", nil, &d.Files)
		}
		for _, f := range v.Game.Files {
			if f = expandID(v, f); !slices.Contains(d.Files, f) {
				d.Files = append(d.Files, f)
			}
		}
		if d.Path = q.Get("path"); d.Path != "" && err == nil {
			var f proto.File
			e := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/file?path="+url.QueryEscape(d.Path), nil, &f)
			if e != nil && e.Error() == noFile {
				d.NewFile = true
			} else {
				d.Content, err = f.Content, e
				if err != nil {
					d.Path = ""
				}
			}
		}
	case "mods":
		var mods []proto.Mod
		if online {
			err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/mods", nil, &mods)
		}
		var found []proto.FoundMod
		if online && err == nil {
			found, _ = foundMods(v) // a slave before 0.14.0 cannot do this
		}
		ids := make([]uint64, len(mods))
		for i, m := range mods {
			ids[i] = m.ID
		}
		all := slices.Clone(ids)
		for _, m := range found {
			all = append(all, m.ID)
		}
		var current map[uint64]workshopItem
		var steam error
		if len(all) > 0 {
			current, steam = w.workshop(all)
		}
		for _, m := range found {
			item, ok := current[m.ID]
			if ok {
				m.Title = item.Title
			}
			d.Found = append(d.Found, foundView{m, steam == nil && !ok})
		}
		for _, m := range mods {
			if m.Title == "" { // Steam did not answer when it was installed
				m.Title = current[m.ID].Title
			}
			old := v.Game.ModsBySlave() && current[m.ID].Updated > m.Updated && m.Updated > 0
			unknown := v.Game.ModsBySlave() && m.Updated == 0
			d.Mods = append(d.Mods, modView{m, unknown, old})
			d.ModsOld = d.ModsOld || old || unknown && current[m.ID].Updated > 0
		}
		d.Search = w.searchMods(v, q, ids)
		rw.Header().Set("Content-Security-Policy", csp(" https://"+workshopImages))
	case "maps":
		d.Track, err = w.trackPage(v, q)
	case "extras", "controller":
		if online {
			if d.Extras, err = w.trackExtrasPage(v); err == nil && d.Tab == "controller" {
				d.Setup, err = w.controllerPage(v, d.Extras, q.Get("cfg"))
			}
		}
	case "records":
		if online {
			d.Records = w.trackRecordsPage(v, q)
		}
	case "modpacks":
		d.Pack, err = w.modpackPage(v, q)
	case "backups":
		if online {
			err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/backups", nil, &d.Backups)
			d.Offsite.On = w.offsite() != nil
			if err == nil && d.Offsite.On && q.Has("offsite") {
				d.Offsite.Open = true
				if d.Offsite.List, err = w.offsiteList(v, d.Backups); err != nil && s.area != areaAdmin {
					err = errors.New("Der zweite Speicherort ist gerade nicht erreichbar. Bitte den Administrator informieren.")
				}
			}
		}
	case "manager":
		err = w.listFiles(v, q.Get("dir"), &d)
	case "schedule":
		d.Schedules, err = w.schedules(v)
		d.Actions = scheduleActions(v)
		d.Zone, _ = time.Now().Zone()
	case "admin":
		var users []User
		users, err = w.store.users("WHERE role=?", RoleUser)
		for _, u := range users {
			perm, assigned := w.store.Perm(u.ID, v.ID)
			d.Users = append(d.Users, accessRow{u, assigned, perm})
		}
		if err == nil {
			d.Accounts, err = w.store.SteamAccounts()
			for i := range d.Accounts {
				d.Accounts[i].User, d.Accounts[i].Password = "", ""
			}
		}
		if err == nil {
			if v.Game.Cluster {
				if d.Clusters, err = w.clusters(v); err != nil {
					break
				}
			}
			d.Targets, err = w.slaveRows(false)
			d.Targets = slices.DeleteFunc(d.Targets, func(sl slaveRow) bool { return sl.ID == v.SlaveID })
		}
	}
	if err != nil {
		p.Err = err.Error()
	}
	// Pages with text fields must not reload while somebody types.
	p.Refresh = v.Working() && !d.Offsite.Open && (d.Tab == "" || d.Tab == "backups" || d.Tab == "manager" || d.Tab == "controller")
	p.D = d
	w.render(rw, s, "server", p)
}

func (w *Web) logLines(v serverRow, kind string) []string {
	var l proto.Log
	path := fmt.Sprintf("%s/log?kind=%s&file=%s", apiPath(v), kind, url.QueryEscape(v.Game.LogFile))
	if err := slaveCall(v.Slave, 4*time.Second, "GET", path, nil, &l); err != nil {
		return nil
	}
	return l.Lines
}

// serverLog is polled by the live console.
func (w *Web) serverLog(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Console {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(rw, strings.Join(w.logLines(v, "server"), "\n"))
}

// serverScreen sends a picture of the server's screen.
func (w *Web) serverScreen(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Console || !v.Game.Screen {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	resp, err := open(r.Context(), v.Slave, "GET", apiPath(v)+"/screen", nil, nil)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	defer resp.Body.Close()
	rw.Header().Set("Content-Type", "image/png")
	_, _ = io.Copy(rw, io.LimitReader(resp.Body, 8<<20))
}

// screenInput passes clicks and keys on. What is typed can be a product key or
// a password, so it is not logged.
func (w *Web) screenInput(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Console || !v.Game.Screen {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	var in proto.ScreenInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(rw, "Ungültige Eingabe.", http.StatusBadRequest)
		return
	}
	if err := slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/screen", in, nil); err != nil {
		http.Error(rw, err.Error(), http.StatusConflict)
		return
	}
	rw.WriteHeader(http.StatusNoContent)
}

func (w *Web) modsRequest(v serverRow, ids []uint64, guard string) (proto.ModsRequest, error) {
	req := proto.ModsRequest{Kind: v.Game.Mods, GameApp: v.Game.WorkshopApp, Path: v.Game.ModsPath}
	if req.Kind == "" {
		return req, errors.New("Für dieses Spiel gibt es hier keine Mods.")
	}
	var err error
	if v.Game.ModsBySlave() {
		if req.Steam, err = w.steamLogin(v, guard); err != nil {
			return req, err
		}
	}
	// Title and date are decoration; the download works without them.
	items, _ := w.workshop(ids)
	for _, id := range ids {
		item := items[id]
		if item.AppID != 0 && item.AppID != v.Game.WorkshopApp {
			return req, fmt.Errorf("„%s“ ist eine Mod für ein anderes Spiel.", item.Title)
		}
		req.Mods = append(req.Mods, proto.Mod{ID: id, Title: item.Title, Updated: item.Updated})
	}
	return req, nil
}

// allowed reports whether the permissions cover an action.
func allowed(action string, p Perm, admin bool) bool {
	switch action {
	case "start", "stop", "restart":
		return p.Start
	case "command":
		return p.StartCmd
	case "console", "player":
		return p.Console
	case "plan":
		return p.Start
	case "settings":
		return p.Settings
	case "file":
		return p.Files
	case "mods", "mods-import", "mods-update", "mods-remove", "mods-order", "modpack", "modpack-remove", "track", "extras":
		return p.Mods
	case "backup", "restore", "backup-delete", "backup-fetch":
		return p.Backups
	case "fm":
		return p.Manager
	case "schedule", "schedule-delete":
		return p.Backups || p.Start || p.Update // checked again per action
	case "update":
		return p.Update
	case "reinstall", "delete", "access", "account", "slots", "rename", "cluster", "cluster-new", "cluster-delete", "move":
		return admin
	}
	return false
}

func (w *Web) serverAction(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	action := r.PathValue("action")
	admin := s.area == areaAdmin
	if !allowed(action, v.Perm, admin) {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(rw, "Die Eingabe ist zu groß.", http.StatusRequestEntityTooLarge)
		return
	}
	base := fmt.Sprintf("/server/%d", v.ID)
	if admin {
		base = "/admin" + base
	}
	back := base
	path := apiPath(v)
	if w.moves.active(v.ID) {
		w.redirect(rw, r, s, back, "", errMoving)
		return
	}
	guard := ""
	if admin {
		guard = r.PostFormValue("guard")
	}
	name := r.PostFormValue("name")
	switch action {
	case "mods", "mods-import", "mods-update", "mods-remove", "mods-order", "modpack", "modpack-remove", "backup", "restore", "update":
		// These stop and restart the server; the slave should start it with
		// the current settings. An older slave just keeps the previous ones.
		_ = slaveCall(v.Slave, 10*time.Second, "PUT", path+"/launch", w.startRequest(v), nil)
	}
	var err error
	msg := ""
	switch action {
	case "start", "stop", "restart":
		err = w.power(v, action)
		msg = map[string]string{"start": "Der Server wurde gestartet.", "stop": "Der Server wurde gestoppt.", "restart": "Der Server wurde neu gestartet."}[action]
		if err == nil && action != "stop" {
			msg = strings.TrimSpace(msg + " " + w.ramNote(v.SlaveID))
		}
	case "console":
		err = slaveCall(v.Slave, 15*time.Second, "POST", path+"/command",
			proto.Console{Line: strings.TrimSpace(r.PostFormValue("line")), RCON: w.rcon(v)}, nil)
		msg = "Befehl gesendet."
		if err == nil {
			time.Sleep(300 * time.Millisecond) // the answer should be on the next page
		}
	case "command":
		back += "?tab=start"
		cmd := strings.TrimSpace(r.PostFormValue("command"))
		if r.PostFormValue("reset") != "" {
			cmd = newCommand(v.Game)
		}
		if cmd == "" || len(cmd) > 4000 {
			err = errors.New("Der Startbefehl ist leer oder zu lang.")
		} else {
			err = w.store.SetCommand(v.ID, cmd)
		}
		msg = "Gespeichert. Der Befehl gilt ab dem nächsten Start."
	case "settings":
		back += "?tab=settings"
		err = w.saveSettings(r, v)
		msg = "Gespeichert. Die Einstellungen gelten ab dem nächsten Start."
	case "file":
		file := r.PostFormValue("path")
		back += "?tab=files&path=" + url.QueryEscape(file)
		content := strings.ReplaceAll(r.PostFormValue("content"), "\r\n", "\n")
		if len(content) > proto.MaxFileSize {
			err = errors.New("Die Datei ist zu groß.")
		} else {
			err = slaveCall(v.Slave, 10*time.Second, "PUT", path+"/file", proto.File{Path: file, Content: content}, nil)
		}
		msg = "Gespeichert. Die vorige Fassung liegt als .bak daneben."
	case "mods", "mods-update":
		back += "?tab=mods"
		var ids []uint64
		if action == "mods" {
			if ids, err = parseModIDs(r.PostFormValue("ids")); err == nil {
				ids, err = w.expandMods(ids)
			}
		} else {
			ids, err = w.modsToUpdate(v, r.PostFormValue("all") != "")
			if err == nil && len(ids) == 0 {
				err = errors.New("Alle Mods sind aktuell.")
			}
		}
		if err == nil {
			err = w.loadMods(v, ids, guard)
		}
		if err == nil {
			back = base // the console shows the progress
		}
		msg = "Die Mods werden geladen. Der Server ist solange gestoppt."
		if !v.Game.ModsBySlave() {
			msg = "Die Mods sind eingetragen. Der Server lädt sie beim nächsten Start selbst."
			if v.Running() {
				msg = "Die Mods sind eingetragen. Der Server startet neu und lädt sie selbst."
			}
		}
	case "mods-import":
		back += "?tab=mods"
		if err = w.importMods(v, r.PostForm["mod"], guard); err == nil {
			back = base // the console shows the progress
		}
		msg = "Die Mods werden übernommen. Der Server ist solange gestoppt."
	case "mods-remove", "mods-order":
		back += "?tab=mods"
		err = w.changeMods(r, v, action == "mods-remove")
		msg = "Die Mod wird entfernt."
		if action == "mods-order" {
			msg = "Die Reihenfolge ist gespeichert."
		}
		if v.Running() {
			msg += " Der Server startet dafür neu."
		}
	case "modpack", "modpack-remove":
		if !v.Game.Minecraft() {
			err = errors.New("Modpacks gibt es nur für Minecraft.")
			break
		}
		if action == "modpack" {
			err = w.installModpack(r, v)
			msg = "Das Modpack wird installiert. Der Server ist solange gestoppt."
		} else {
			err = w.removeModpack(r, v)
			msg = "Das Modpack wird entfernt."
		}
		if err != nil {
			back += "?tab=modpacks"
		}
	case "player":
		back += "?tab=players"
		msg, err = w.changePlayer(r, v, s.who())
	case "plan":
		back += "?tab=players"
		msg, err = w.planRestart(r, v, s.who())
	case "track":
		back += "?tab=maps"
		if v.Game.RCON != "trackmania" {
			err = errors.New("Das gibt es nur für Trackmania.")
			break
		}
		msg, err = w.trackChange(r, v)
	case "extras":
		back += "?tab=extras"
		if v.Game.RCON != "trackmania" {
			err = errors.New("Das gibt es nur für Trackmania.")
			break
		}
		if part := r.PostFormValue("part"); slices.Contains(controllerParts, part) {
			back = strings.Replace(back, "tab=extras", "tab=controller", 1)
			if part == "config" {
				back += "&cfg=" + url.QueryEscape(r.PostFormValue("cfg")) + "#einstellungen"
			}
		}
		msg, err = w.trackExtrasChange(r, v)
	case "backup":
		back += "?tab=backups"
		err = w.backup(v, false, 0)
		msg = "Das Backup wird erstellt."
	case "restore":
		back += "?tab=backups"
		if r.PostFormValue("sure") == "" {
			err = errors.New("Bitte das Häkchen setzen, der aktuelle Stand wird ersetzt.")
		} else {
			err = slaveCall(v.Slave, 30*time.Second, "POST", path+"/backups/"+url.PathEscape(name)+"/restore", nil, nil)
		}
		msg = "Das Backup wird wiederhergestellt."
	case "backup-fetch":
		back += "?tab=backups"
		err = w.fetchOffsite(v, name)
		msg = "Das Backup wird zurückgeholt. Danach steht es hier in der Liste."
	case "backup-delete":
		back += "?tab=backups"
		err = slaveCall(v.Slave, 30*time.Second, "DELETE", path+"/backups/"+url.PathEscape(name), nil, nil)
		msg = "Das Backup wurde gelöscht."
	case "update":
		if v.Game.Source != "" {
			if v.Version, err = parseVersion(r.PostFormValue("version")); err == nil {
				err = w.store.SetVersion(v.ID, v.Version)
			}
			if err != nil {
				back += "?tab=update"
				break
			}
		}
		err = w.install(v, true, r.PostFormValue("backup") != "", guard)
		if err != nil {
			back += "?tab=update"
		}
		msg = "Das Update läuft."
	case "reinstall":
		err = w.install(v, false, false, guard)
		msg = "Die Installation läuft."
	case "cluster", "cluster-new", "cluster-delete":
		back += "?tab=admin"
		msg, err = w.changeCluster(r, v, action)
	case "rename":
		back += "?tab=admin"
		var n string
		if n, err = panelName(name); err == nil {
			err = w.store.SetNames(v.ID, n, v.GameName)
		}
		msg = "Gespeichert."
	case "slots":
		back += "?tab=admin"
		var n int
		if n, err = parseSlots(r.PostFormValue("slots")); err == nil {
			err = w.store.SetSlots(v.ID, n)
		}
		msg = "Gespeichert. Die Slots gelten ab dem nächsten Start."
	case "account":
		back += "?tab=admin"
		id, _ := strconv.ParseInt(r.PostFormValue("account"), 10, 64)
		if id != 0 {
			_, err = w.store.SteamAccount(id)
		}
		if err == nil {
			err = w.store.SetAccount(v.ID, id)
		}
		msg = "Gespeichert."
	case "delete":
		back += "?tab=admin"
		if r.PostFormValue("confirm") != strconv.FormatInt(v.ID, 10) {
			err = errors.New("Zum Löschen bitte die Server-ID eintippen.")
			break
		}
		if err = slaveCall(v.Slave, 2*time.Minute, "DELETE", path, nil, nil); err == nil {
			err = w.store.DeleteServer(v.ID)
		}
		if err == nil {
			w.store.Audit(s.who(), fmt.Sprintf("Server %d „%s“ gelöscht", v.ID, v.Name))
			w.redirect(rw, r, s, "/admin/servers", "Der Server wurde gelöscht. Backups bleiben erhalten.", nil)
			return
		}
	case "fm":
		dir := r.PostFormValue("dir")
		back += "?tab=manager&dir=" + url.QueryEscape(dir)
		err = w.fileAction(r, v, dir)
		msg = "Erledigt."
		if r.PostFormValue("do") == "unpack" {
			msg = "Das Archiv wird entpackt."
		}
	case "schedule":
		back += "?tab=schedule"
		err = w.addSchedule(r, v)
		msg = "Der Zeitplan ist gespeichert."
	case "schedule-delete":
		back += "?tab=schedule"
		err = w.deleteSchedule(r, v)
		msg = "Der Eintrag wurde entfernt."
	case "move":
		if err = w.startMove(r, v, s.who()); err != nil {
			back += "?tab=admin"
		}
		msg = "Der Umzug läuft. Du kannst die Seite verlassen."
	case "access":
		back += "?tab=admin"
		err = w.saveAccess(r, v.ID)
		msg = "Zugriff gespeichert."
	}
	if err == nil {
		w.store.Audit(s.who(), fmt.Sprintf("Server %d: %s", v.ID, action))
	}
	w.redirect(rw, r, s, back, msg, err)
}

func (w *Web) downloadBackup(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Backups {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	name := r.PathValue("name")
	ctx, cancel := context.WithCancel(r.Context()) // no time limit for large files
	defer cancel()
	header := http.Header{}
	if h := r.Header.Get("Range"); h != "" {
		header.Set("Range", h)
	}
	resp, err := open(ctx, v.Slave, "GET", apiPath(v)+"/backups/"+url.PathEscape(name), nil, header)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusNotFound)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if x := resp.Header.Get(h); x != "" {
			rw.Header().Set(h, x)
		}
	}
	rw.Header().Set("Content-Type", "application/gzip")
	rw.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`"`)
	rw.WriteHeader(resp.StatusCode)
	w.store.Audit(s.who(), fmt.Sprintf("Server %d: Backup %s heruntergeladen", v.ID, name))
	_, _ = io.Copy(rw, resp.Body)
}

// --- Steam accounts ---

type steamRow struct {
	SteamAccount
	Servers int
}

func (w *Web) steamPage(rw http.ResponseWriter, _ *http.Request, s *session) {
	accounts, err := w.store.SteamAccounts()
	if err != nil {
		fatal(rw, err)
		return
	}
	servers, err := w.store.Servers()
	if err != nil {
		fatal(rw, err)
		return
	}
	var need []string
	for _, t := range games.Templates {
		if t.Account {
			need = append(need, t.Name)
		}
	}
	var rows []steamRow
	for _, a := range accounts {
		a.Password = "" // never sent back
		row := steamRow{SteamAccount: a}
		for _, v := range servers {
			if v.Account == a.ID {
				row.Servers++
			}
		}
		rows = append(rows, row)
	}
	w.render(rw, s, "steam", page{Title: "Steam-Zugänge", Active: "steam",
		D: map[string]any{"Accounts": rows, "Need": strings.Join(need, ", ")}})
}

func (w *Web) saveSteam(rw http.ResponseWriter, r *http.Request, s *session) {
	id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	a := SteamAccount{ID: id, Label: strings.TrimSpace(r.PostFormValue("label")),
		User: strings.TrimSpace(r.PostFormValue("user")), Password: r.PostFormValue("password")}
	err := func() error {
		if id != 0 {
			old, err := w.store.SteamAccount(id)
			if err != nil {
				return err
			}
			if a.Password == "" {
				a.Password = old.Password
			}
		}
		if a.Label == "" || len(a.Label) > 60 || a.User == "" || a.Password == "" {
			return errors.New("Bezeichnung, Benutzername und Passwort werden gebraucht.")
		}
		if strings.ContainsAny(a.User, " \"") || strings.ContainsAny(a.Password, "\"\r\n") {
			return errors.New("Benutzername ohne Leerzeichen, Passwort ohne Anführungszeichen (SteamCMD kann das nicht).")
		}
		return w.store.SaveSteamAccount(a)
	}()
	if err == nil {
		w.store.Audit(s.who(), "Steam-Zugang „"+a.Label+"“ gespeichert")
	}
	w.redirect(rw, r, s, "/admin/steam", "Gespeichert.", err)
}

func (w *Web) deleteSteam(rw http.ResponseWriter, r *http.Request, s *session) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := w.store.DeleteSteamAccount(id)
	if err == nil {
		w.store.Audit(s.who(), "Steam-Zugang gelöscht")
	}
	w.redirect(rw, r, s, "/admin/steam", "Gelöscht.", err)
}
