package master

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/cmdline"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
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

func (w *Web) install(v serverRow, update, backup bool, guard string) error {
	login, err := w.steamLogin(v, guard)
	if err != nil {
		return err
	}
	req := proto.InstallRequest{AppID: v.Game.AppID, Update: update, Backup: backup, Steam: login, MemoryMB: v.RAMMB}
	if backup {
		req.Offsite = w.offsite()
	}
	clean := strings.NewReplacer(`"`, "", `\`, "", "\n", "")
	for _, f := range v.Game.Init {
		f.Content = strings.NewReplacer("{NAME}", clean.Replace(v.Name), "{SECRET}", newSecret()).Replace(f.Content)
		f.Path = expandID(v, f.Path)
		req.Init = append(req.Init, f)
	}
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

type fieldView struct {
	Name    string // form field name
	Label   string
	Value   string
	Number  bool
	Options []option
	Missing bool // the file does not exist yet
}

type option struct {
	Value, Label string
	Selected     bool
}

type modView struct {
	proto.Mod
	Outdated bool
}

type serverData struct {
	serverRow
	Tab     string
	Tabs    []option // value = tab, label
	Log     []string
	LogKind string
	Users   []accessRow

	Fields   []fieldView
	Files    []string
	Path     string
	Content  string
	NewFile  bool
	Backups  []proto.Backup
	Mods     []modView
	Accounts []SteamAccount

	Dir       string
	Parent    string
	Entries   []entryView
	Schedules []scheduleView
	Actions   []option // schedule actions this person may plan
	Zone      string
}

func tabs(v serverRow, admin bool) []option {
	all := []struct {
		tab, label string
		show       bool
	}{
		{"", "Konsole", true},
		{"settings", "Einstellungen", v.Perm.Settings && len(v.Game.Fields) > 0},
		{"start", "Startbefehl", v.Perm.StartCmd},
		{"files", "Config-Editor", v.Perm.Files},
		{"mods", "Mods", v.Perm.Mods && v.Game.Mods != ""},
		{"manager", "Dateien", v.Perm.Manager},
		{"backups", "Backups", v.Perm.Backups},
		{"schedule", "Zeitplan", v.Perm.Backups || v.Perm.Start || v.Perm.Update},
		{"update", "Update", v.Perm.Update},
		{"admin", "Verwaltung", admin},
	}
	var out []option
	for _, t := range all {
		if t.show {
			out = append(out, option{Value: t.tab, Label: t.label})
		}
	}
	return out
}

func (w *Web) serverPage(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	admin := s.area == areaAdmin
	d := serverData{serverRow: v, Tabs: tabs(v, admin), LogKind: "server"}
	q := r.URL.Query()
	if t := q.Get("tab"); slices.ContainsFunc(d.Tabs, func(o option) bool { return o.Value == t }) {
		d.Tab = t
	}
	online := v.Status.State != stateUnknown
	p := page{Title: v.Name, Active: "servers"}
	var err error
	switch d.Tab {
	case "":
		// The install log shows paths and Steam output, so it is for admins only.
		if admin && (v.Working() || v.Status.State == proto.StateError || q.Get("log") == "install") {
			d.LogKind = "install"
		}
		if v.Perm.Console && online {
			d.Log = w.logLines(v, d.LogKind)
		}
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
			if e != nil && e.Error() == "Die Datei gibt es noch nicht" {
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
		ids := make([]uint64, len(mods))
		for i, m := range mods {
			ids[i] = m.ID
		}
		var current map[uint64]workshopItem
		if len(ids) > 0 {
			current, _ = w.workshop(ids)
		}
		for _, m := range mods {
			d.Mods = append(d.Mods, modView{m, current[m.ID].Updated > m.Updated && m.Updated > 0})
		}
	case "backups":
		if online {
			err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/backups", nil, &d.Backups)
		}
	case "manager":
		err = w.listFiles(v, q.Get("dir"), &d)
	case "schedule":
		d.Schedules, err = w.schedules(v)
		d.Actions = scheduleActions(v.Perm)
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
	}
	if err != nil {
		p.Err = err.Error()
	}
	// Pages with text fields must not reload while somebody types.
	p.Refresh = v.Working() && (d.Tab == "" || d.Tab == "backups")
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

// fields reads the current values of the settings form.
func (w *Web) fields(v serverRow) ([]fieldView, error) {
	files := map[string]*string{} // nil: not there
	read := func(path string) (*string, error) {
		if c, ok := files[path]; ok {
			return c, nil
		}
		var f proto.File
		err := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/file?path="+url.QueryEscape(path), nil, &f)
		switch {
		case err == nil:
			files[path] = &f.Content
		case err.Error() == "Die Datei gibt es noch nicht":
			files[path] = nil
		default:
			return nil, err
		}
		return files[path], nil
	}
	var out []fieldView
	for i, def := range v.Game.Fields {
		f := fieldView{Name: "f" + strconv.Itoa(i), Label: def.Label, Number: def.Number}
		if def.Format == "arg" {
			f.Value, _ = cmdline.Arg(v.Command, def.Key)
			if f.Value == "{NAME}" {
				f.Value = v.Name
			}
		} else {
			content, err := read(expandID(v, def.File))
			if err != nil {
				return nil, err
			}
			switch {
			case content != nil:
				f.Value, _ = settings.Get(def.Format, *content, def.Key)
			case def.Format != settings.Cfg: // a new cfg file is fine
				f.Missing = true
			}
		}
		if len(def.Options) > 0 {
			known := false
			for _, o := range def.Options {
				value, label, _ := strings.Cut(o, "|")
				sel := strings.EqualFold(value, f.Value)
				known = known || sel
				f.Options = append(f.Options, option{value, label, sel})
			}
			if !known {
				f.Options = slices.Insert(f.Options, 0, option{f.Value, "unverändert " + f.Value, true})
			}
		}
		out = append(out, f)
	}
	return out, nil
}

// saveSettings writes only the values that were changed.
func (w *Web) saveSettings(r *http.Request, v serverRow) error {
	current, err := w.fields(v)
	if err != nil {
		return err
	}
	command := v.Command
	files := map[string]string{}
	var order []string
	for i, def := range v.Game.Fields {
		c := current[i]
		if _, sent := r.PostForm[c.Name]; !sent || c.Missing {
			continue
		}
		value := r.PostFormValue(c.Name)
		if value == c.Value {
			continue
		}
		if def.Number && value != "" {
			if _, err := strconv.ParseFloat(value, 64); err != nil {
				return fmt.Errorf("%s: bitte eine Zahl angeben.", def.Label)
			}
		}
		if def.Format == "arg" {
			if command, err = cmdline.SetArg(command, def.Key, value); err != nil {
				return fmt.Errorf("%s: %w", def.Label, err)
			}
			continue
		}
		path := expandID(v, def.File)
		content, ok := files[path]
		if !ok {
			var f proto.File
			err := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/file?path="+url.QueryEscape(path), nil, &f)
			if err != nil && err.Error() != "Die Datei gibt es noch nicht" {
				return err
			}
			content, order = f.Content, append(order, path)
		}
		if content, err = settings.Set(def.Format, content, def.Section, def.Key, value); err != nil {
			return fmt.Errorf("%s: %w", def.Label, err)
		}
		files[path] = content
	}
	for _, path := range order {
		if err := slaveCall(v.Slave, 10*time.Second, "PUT", apiPath(v)+"/file", proto.File{Path: path, Content: files[path]}, nil); err != nil {
			return err
		}
	}
	if command != v.Command {
		return w.store.SetCommand(v.ID, command)
	}
	return nil
}

func (w *Web) modsRequest(v serverRow, ids []uint64, guard string) (proto.ModsRequest, error) {
	req := proto.ModsRequest{Kind: v.Game.Mods, GameApp: v.Game.WorkshopApp, Ini: v.Game.ModsIni}
	var err error
	if req.Steam, err = w.steamLogin(v, guard); err != nil {
		return req, err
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
	case "console":
		return p.Console
	case "settings":
		return p.Settings
	case "file":
		return p.Files
	case "mods", "mods-update", "mods-remove":
		return p.Mods
	case "backup", "restore", "backup-delete":
		return p.Backups
	case "fm":
		return p.Manager
	case "schedule", "schedule-delete":
		return p.Backups || p.Start || p.Update // checked again per action
	case "update":
		return p.Update
	case "reinstall", "delete", "access", "account", "slots":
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
	guard := ""
	if admin {
		guard = r.PostFormValue("guard")
	}
	name := r.PostFormValue("name")
	switch action {
	case "mods", "mods-update", "backup", "restore", "update":
		// These stop and restart the server; the slave should start it with
		// the current settings. An older slave just keeps the previous ones.
		_ = slaveCall(v.Slave, 10*time.Second, "PUT", path+"/launch", w.startRequest(v), nil)
	}
	var err error
	msg := ""
	switch action {
	case "start":
		err = slaveCall(v.Slave, 30*time.Second, "POST", path+"/start", w.startRequest(v), nil)
		msg = "Der Server wurde gestartet."
	case "stop":
		err = slaveCall(v.Slave, 2*time.Minute, "POST", path+"/stop", nil, nil)
		msg = "Der Server wurde gestoppt."
	case "restart":
		if err = slaveCall(v.Slave, 2*time.Minute, "POST", path+"/stop", nil, nil); err == nil {
			err = slaveCall(v.Slave, 30*time.Second, "POST", path+"/start", w.startRequest(v), nil)
		}
		msg = "Der Server wurde neu gestartet."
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
			ids, err = parseModIDs(r.PostFormValue("ids"))
		} else {
			var mods []proto.Mod
			err = slaveCall(v.Slave, 10*time.Second, "GET", path+"/mods", nil, &mods)
			for _, m := range mods {
				ids = append(ids, m.ID)
			}
			if err == nil && len(ids) == 0 {
				err = errors.New("Es sind keine Mods installiert.")
			}
		}
		var req proto.ModsRequest
		if err == nil {
			req, err = w.modsRequest(v, ids, guard)
		}
		if err == nil {
			err = slaveCall(v.Slave, 30*time.Second, "POST", path+"/mods", req, nil)
		}
		if err == nil {
			back = base // the console shows the progress
		}
		msg = "Die Mods werden geladen. Der Server ist solange gestoppt."
	case "mods-remove":
		back += "?tab=mods"
		id, perr := strconv.ParseUint(r.PostFormValue("mod"), 10, 64)
		if err = perr; err == nil {
			err = slaveCall(v.Slave, time.Minute, "DELETE", path+"/mods",
				proto.ModsRequest{Kind: v.Game.Mods, GameApp: v.Game.WorkshopApp, Ini: v.Game.ModsIni, Mods: []proto.Mod{{ID: id}}}, nil)
		}
		msg = "Die Mod wurde entfernt. Das wirkt ab dem nächsten Start."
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
	case "backup-delete":
		back += "?tab=backups"
		err = slaveCall(v.Slave, 30*time.Second, "DELETE", path+"/backups/"+url.PathEscape(name), nil, nil)
		msg = "Das Backup wurde gelöscht."
	case "update":
		err = w.install(v, true, r.PostFormValue("backup") != "", guard)
		if err != nil {
			back += "?tab=update"
		}
		msg = "Das Update läuft."
	case "reinstall":
		err = w.install(v, false, false, guard)
		msg = "Die Installation läuft."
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
	case "schedule":
		back += "?tab=schedule"
		err = w.addSchedule(r, v)
		msg = "Der Zeitplan ist gespeichert."
	case "schedule-delete":
		back += "?tab=schedule"
		err = w.deleteSchedule(r, v)
		msg = "Der Eintrag wurde entfernt."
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
