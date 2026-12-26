package master

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

const stateUnknown = "unknown" // slave not reachable

// statuses asks all slaves at once.
func (w *Web) statuses(slaves []Slave) (map[int64]proto.ServerStatus, map[int64]bool) {
	st, up := map[int64]proto.ServerStatus{}, map[int64]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, sl := range slaves {
		wg.Go(func() {
			var list []proto.ServerStatus
			err := slaveCall(sl, 4*time.Second, "GET", "/v1/servers", nil, &list)
			mu.Lock()
			defer mu.Unlock()
			up[sl.ID] = err == nil
			for _, s := range list {
				st[s.ID] = s
			}
		})
	}
	wg.Wait()
	return st, up
}

type serverRow struct {
	Server
	Game   games.Template
	Slave  Slave
	Owner  string
	Status proto.ServerStatus
	Perm   Perm
}

func (r serverRow) Address() string  { return r.Slave.Host + ":" + strconv.Itoa(r.Ports["PORT"]) }
func (r serverRow) Running() bool    { return r.Status.State == proto.StateRunning }
func (r serverRow) Installing() bool { return r.Status.State == proto.StateInstalling }

// rows returns the servers a session may see, with their live status.
func (w *Web) rows(s *session, only int64) ([]serverRow, []Slave, map[int64]bool, error) {
	servers, err := w.store.Servers()
	if err != nil {
		return nil, nil, nil, err
	}
	slaves, err := w.store.Slaves()
	if err != nil {
		return nil, nil, nil, err
	}
	users, err := w.store.Users()
	if err != nil {
		return nil, nil, nil, err
	}
	bySlave := map[int64]Slave{}
	for _, sl := range slaves {
		bySlave[sl.ID] = sl
	}
	names := map[int64]string{}
	for _, u := range users {
		names[u.ID] = u.Name
	}
	var out []serverRow
	var need []Slave
	seen := map[int64]bool{}
	for _, v := range servers {
		if only != 0 && v.ID != only {
			continue
		}
		perm := Perm{true, true, true}
		if s.area != areaAdmin {
			p, ok := w.store.Perm(s.user.ID, v.ID)
			if !ok {
				continue
			}
			perm = p
		}
		t, _ := games.ByID(v.Game)
		out = append(out, serverRow{Server: v, Game: t, Slave: bySlave[v.SlaveID], Owner: names[v.OwnerID], Perm: perm})
		if !seen[v.SlaveID] {
			seen[v.SlaveID] = true
			need = append(need, bySlave[v.SlaveID])
		}
	}
	st, up := w.statuses(need)
	for i := range out {
		if !up[out[i].SlaveID] {
			out[i].Status = proto.ServerStatus{State: stateUnknown}
		} else if x, ok := st[out[i].ID]; ok {
			out[i].Status = x
		} else {
			out[i].Status = proto.ServerStatus{State: proto.StateMissing}
		}
	}
	return out, slaves, up, nil
}

func anyInstalling(rows []serverRow) bool {
	for _, r := range rows {
		if r.Installing() {
			return true
		}
	}
	return false
}

func (w *Web) myServers(rw http.ResponseWriter, _ *http.Request, s *session) {
	rows, _, _, err := w.rows(s, 0)
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, s, "myservers", page{Title: "Meine Server", Active: "servers", D: rows, Refresh: anyInstalling(rows)})
}

type slaveRow struct {
	Slave
	Up      bool
	Servers int
	UsedMB  int
	Info    proto.Info
}

func (w *Web) slaveRows(info bool) ([]slaveRow, error) {
	slaves, err := w.store.Slaves()
	if err != nil {
		return nil, err
	}
	servers, err := w.store.Servers()
	if err != nil {
		return nil, err
	}
	out := make([]slaveRow, len(slaves))
	var wg sync.WaitGroup
	for i, sl := range slaves {
		out[i].Slave = sl
		for _, v := range servers {
			if v.SlaveID == sl.ID {
				out[i].Servers++
				out[i].UsedMB += v.RAMMB
			}
		}
		if info {
			wg.Go(func() {
				out[i].Up = slaveCall(sl, 4*time.Second, "GET", "/v1/info", nil, &out[i].Info) == nil
			})
		}
	}
	wg.Wait()
	return out, nil
}

func (w *Web) dashboard(rw http.ResponseWriter, _ *http.Request, s *session) {
	rows, _, _, err := w.rows(s, 0)
	if err != nil {
		fatal(rw, err)
		return
	}
	slaves, err := w.slaveRows(true)
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, s, "dashboard", page{Title: "Übersicht", Active: "dashboard", Refresh: anyInstalling(rows),
		D: map[string]any{"Slaves": slaves, "Servers": rows}})
}

func (w *Web) serverList(rw http.ResponseWriter, r *http.Request, s *session) {
	rows, _, _, err := w.rows(s, 0)
	if err != nil {
		fatal(rw, err)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	total := len(rows)
	if q != "" {
		var f []serverRow
		for _, v := range rows {
			if strings.Contains(strings.ToLower(fmt.Sprint(v.ID, " ", v.Name, " ", v.Game.Name, " ", v.Owner, " ", v.Slave.Name)), strings.ToLower(q)) {
				f = append(f, v)
			}
		}
		rows = f
	}
	w.render(rw, s, "servers", page{Title: "Gameserver", Active: "servers", Refresh: anyInstalling(rows),
		D: map[string]any{"Servers": rows, "Total": total, "Q": q}})
}

// --- one server ---

type serverData struct {
	serverRow
	Log     []string
	LogKind string
	Users   []accessRow
}

type accessRow struct {
	User     User
	Assigned bool
	Perm     Perm
}

// access loads one server if the session may see it.
func (w *Web) access(rw http.ResponseWriter, r *http.Request, s *session) (serverRow, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id > 0 {
		rows, _, _, err := w.rows(s, id)
		if err != nil {
			fatal(rw, err)
			return serverRow{}, false
		}
		if len(rows) == 1 {
			return rows[0], true
		}
	}
	http.NotFound(rw, r)
	return serverRow{}, false
}

func (w *Web) serverPage(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	d := serverData{serverRow: v, LogKind: "server"}
	if v.Installing() || (v.Status.State == proto.StateError && s.area == areaAdmin) || r.URL.Query().Get("log") == "install" {
		d.LogKind = "install"
	}
	// The install log shows paths and Steam output, so it is for admins only.
	if s.area != areaAdmin {
		d.LogKind = "server"
	}
	if v.Perm.Console && v.Status.State != stateUnknown {
		var l proto.Log
		if err := slaveCall(v.Slave, 4*time.Second, "GET", fmt.Sprintf("/v1/servers/%d/log?kind=%s", v.ID, d.LogKind), nil, &l); err == nil {
			d.Log = l.Lines
		}
	}
	if s.area == areaAdmin {
		users, err := w.store.users("WHERE role=?", RoleUser)
		if err != nil {
			fatal(rw, err)
			return
		}
		for _, u := range users {
			p, assigned := w.store.Perm(u.ID, v.ID)
			d.Users = append(d.Users, accessRow{u, assigned, p})
		}
	}
	w.render(rw, s, "server", page{Title: v.Name, Active: "servers", D: d,
		Refresh: v.Installing() || r.URL.Query().Has("live")})
}

func (w *Web) startRequest(v serverRow) proto.StartRequest {
	vars := map[string]string{"ID": strconv.FormatInt(v.ID, 10), "NAME": v.Name}
	for k, p := range v.Ports {
		vars[k] = strconv.Itoa(p)
	}
	return proto.StartRequest{Command: v.Command, Vars: vars, Env: v.Game.Env, MemoryMB: v.RAMMB}
}

func (w *Web) serverAction(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	action := r.PathValue("action")
	admin := s.area == areaAdmin
	allowed := map[string]bool{"start": v.Perm.Start, "stop": v.Perm.Start, "restart": v.Perm.Start,
		"command": v.Perm.StartCmd, "reinstall": admin, "delete": admin, "access": admin}[action]
	if !allowed {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	base := fmt.Sprintf("/server/%d", v.ID)
	if admin {
		base = "/admin" + base
	}
	path := fmt.Sprintf("/v1/servers/%d", v.ID)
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
	case "command":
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
	case "reinstall":
		err = slaveCall(v.Slave, 30*time.Second, "POST", path+"/install", proto.InstallRequest{AppID: v.Game.AppID}, nil)
		msg = "Die Installation läuft."
	case "delete":
		if r.PostFormValue("confirm") != strconv.FormatInt(v.ID, 10) {
			err = errors.New("Zum Löschen bitte die Server-ID eintippen.")
			break
		}
		if err = slaveCall(v.Slave, 2*time.Minute, "DELETE", path, nil, nil); err == nil {
			err = w.store.DeleteServer(v.ID)
		}
		if err == nil {
			w.store.Audit(s.user.Name, fmt.Sprintf("Server %d „%s“ gelöscht", v.ID, v.Name))
			w.redirect(rw, r, s, "/admin/servers", "Der Server wurde gelöscht. Backups bleiben erhalten.", nil)
			return
		}
	case "access":
		err = w.saveAccess(r, v.ID)
		msg = "Zugriff gespeichert."
	}
	if err == nil {
		w.store.Audit(s.user.Name, fmt.Sprintf("Server %d: %s", v.ID, action))
	}
	w.redirect(rw, r, s, base, msg, err)
}

func (w *Web) saveAccess(r *http.Request, serverID int64) error {
	users, err := w.store.users("WHERE role=?", RoleUser)
	if err != nil {
		return err
	}
	for _, u := range users {
		id := strconv.FormatInt(u.ID, 10)
		var p *Perm
		if r.PostFormValue("see-"+id) != "" {
			p = &Perm{r.PostFormValue("start-"+id) != "", r.PostFormValue("console-"+id) != "", r.PostFormValue("startcmd-"+id) != ""}
		}
		if err := w.store.SetPerm(u.ID, serverID, p); err != nil {
			return err
		}
	}
	return nil
}

// --- wizard ---

func newCommand(t games.Template) string {
	if !t.NeedsSecret {
		return t.Command
	}
	secret, _ := newToken()
	secret = strings.NewReplacer("-", "x", "_", "y").Replace(secret[:14])
	return strings.ReplaceAll(t.Command, "{SECRET}", secret)
}

// portsTaken returns the ports already assigned on a slave.
func portsTaken(servers []Server, slaveID int64) map[string]bool {
	taken := map[string]bool{}
	for _, v := range servers {
		if t, ok := games.ByID(v.Game); ok && v.SlaveID == slaveID {
			for _, d := range t.Ports {
				taken[d.Proto+"/"+strconv.Itoa(v.Ports[d.Var])] = true
			}
		}
	}
	return taken
}

func suggestPorts(t games.Template, taken map[string]bool) map[string]int {
	for off := 0; off < 1000; off += 10 {
		out := map[string]int{}
		free := true
		for _, d := range t.Ports {
			out[d.Var] = d.Def + off
			free = free && !taken[d.Proto+"/"+strconv.Itoa(d.Def+off)]
		}
		if free {
			return out
		}
	}
	return map[string]int{}
}

type wizardData struct {
	Step   int
	Game   games.Template
	Games  []games.Template
	Slaves []slaveRow
	Slave  slaveRow
	Users  []User
	Name   string
	Owner  int64
	RAMGB  int
	Ports  map[string]int
}

// wizardValues reads and checks the choices made so far (step 2 onwards).
func (w *Web) wizardValues(get func(string) string, d *wizardData) error {
	t, ok := games.ByID(get("game"))
	if !ok {
		return errors.New("Bitte zuerst ein Spiel wählen.")
	}
	d.Game = t
	d.Name = strings.TrimSpace(get("name"))
	if d.Name == "" || len([]rune(d.Name)) > 60 || strings.ContainsFunc(d.Name, unicode.IsControl) {
		return errors.New("Der Servername braucht 1 bis 60 Zeichen.")
	}
	slaveID, _ := strconv.ParseInt(get("slave"), 10, 64)
	d.Slave = slaveRow{}
	for _, sl := range d.Slaves {
		if sl.ID == slaveID {
			d.Slave = sl
		}
	}
	if d.Slave.ID == 0 {
		return errors.New("Bitte einen Slave wählen.")
	}
	d.Owner, _ = strconv.ParseInt(get("owner"), 10, 64)
	if _, err := w.store.UserByID(d.Owner); err != nil {
		return errors.New("Bitte einen Besitzer wählen.")
	}
	d.RAMGB, _ = strconv.Atoi(get("ram"))
	if d.RAMGB < 1 || d.RAMGB > 1024 {
		return errors.New("Bitte den Arbeitsspeicher in ganzen GB angeben.")
	}
	if free := d.Slave.MaxMB - d.Slave.UsedMB; d.RAMGB*1024 > free {
		return fmt.Errorf("Auf %s sind nur noch %d GB frei.", d.Slave.Name, max(0, free)/1024)
	}
	return nil
}

func (w *Web) wizardPorts(get func(string) string, d *wizardData) error {
	servers, err := w.store.Servers()
	if err != nil {
		return err
	}
	taken := portsTaken(servers, d.Slave.ID)
	d.Ports = map[string]int{}
	var check []proto.Port
	for _, def := range d.Game.Ports {
		n, _ := strconv.Atoi(get("port_" + def.Var))
		if d.Game.ID == "valheim" && def.Var == "QUERYPORT" {
			n = d.Ports["PORT"] + 1
		}
		d.Ports[def.Var] = n
		key := def.Proto + "/" + strconv.Itoa(n)
		switch {
		case n < 1024 || n > 65535:
			return fmt.Errorf("%s: bitte eine Zahl von 1024 bis 65535.", def.Label)
		case taken[key]:
			return fmt.Errorf("Port %d ist auf %s schon an einen anderen Server vergeben.", n, d.Slave.Name)
		}
		taken[key] = true
		check = append(check, proto.Port{Number: n, Proto: def.Proto})
	}
	var res proto.PortCheckResponse
	if err := slaveCall(d.Slave.Slave, 10*time.Second, "POST", "/v1/ports/check", proto.PortCheckRequest{Ports: check}, &res); err != nil {
		return err
	}
	if len(res.Busy) > 0 {
		return fmt.Errorf("Port %d ist auf %s schon belegt.", res.Busy[0].Number, d.Slave.Name)
	}
	return nil
}

func (w *Web) wizardBase() (wizardData, error) {
	d := wizardData{Step: 1, Games: games.Templates}
	var err error
	if d.Slaves, err = w.slaveRows(false); err != nil {
		return d, err
	}
	d.Users, err = w.store.Users()
	return d, err
}

// wizard: step 1 game, step 2 slave and name, step 3 ports, step 4 summary.
func (w *Web) wizard(rw http.ResponseWriter, r *http.Request, s *session) {
	d, err := w.wizardBase()
	if err != nil {
		fatal(rw, err)
		return
	}
	q := r.URL.Query()
	step, _ := strconv.Atoi(q.Get("step"))
	msg := ""
	if t, ok := games.ByID(q.Get("game")); ok {
		d.Game, d.Step = t, 2
		d.RAMGB = t.DefaultRAM / 1024
		d.Owner = s.user.ID
		if step >= 3 {
			if err := w.wizardValues(q.Get, &d); err != nil {
				msg = err.Error()
			} else {
				d.Step = 3
				servers, err := w.store.Servers()
				if err != nil {
					fatal(rw, err)
					return
				}
				d.Ports = suggestPorts(t, portsTaken(servers, d.Slave.ID))
				if step >= 4 {
					if err := w.wizardPorts(q.Get, &d); err != nil {
						msg = err.Error()
					} else {
						d.Step = 4
					}
				}
			}
		}
	}
	w.render(rw, s, "wizard", page{Title: "Server erstellen", Active: "servers", Err: msg, D: d})
}

func (w *Web) createServer(rw http.ResponseWriter, r *http.Request, s *session) {
	d, err := w.wizardBase()
	if err != nil {
		fatal(rw, err)
		return
	}
	back := "/admin/servers/new?" + url.Values{"game": {r.PostFormValue("game")}}.Encode()
	w.create.Lock() // two admins must not get the same ports or RAM
	defer w.create.Unlock()
	if err = w.wizardValues(r.PostFormValue, &d); err == nil {
		err = w.wizardPorts(r.PostFormValue, &d)
	}
	if err != nil {
		w.redirect(rw, r, s, back, "", err)
		return
	}
	id, err := w.store.CreateServer(Server{SlaveID: d.Slave.ID, OwnerID: d.Owner, Name: d.Name, Game: d.Game.ID,
		RAMMB: d.RAMGB * 1024, Command: newCommand(d.Game), Ports: d.Ports})
	if err != nil {
		fatal(rw, err)
		return
	}
	err = slaveCall(d.Slave.Slave, 30*time.Second, "POST", fmt.Sprintf("/v1/servers/%d/install", id),
		proto.InstallRequest{AppID: d.Game.AppID}, nil)
	if err != nil {
		_ = w.store.DeleteServer(id)
		w.redirect(rw, r, s, back, "", err)
		return
	}
	w.store.Audit(s.user.Name, fmt.Sprintf("Server %d „%s“ (%s) erstellt", id, d.Name, d.Game.Name))
	w.redirect(rw, r, s, fmt.Sprintf("/admin/server/%d", id), "Der Server wird installiert.", nil)
}

// --- games ---

type gameRow struct {
	games.Entry
	Template string // template ID, empty if there is none
	Servers  int
}

func (w *Web) games(rw http.ResponseWriter, r *http.Request, s *session) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	filter := r.URL.Query().Get("f")
	servers, err := w.store.Servers()
	if err != nil {
		fatal(rw, err)
		return
	}
	var rows []gameRow
	add := func(g gameRow) {
		if q != "" && !strings.Contains(strings.ToLower(g.Name), q) && strconv.Itoa(g.AppID) != q {
			return
		}
		if (filter == "template" && g.Template == "") || (filter == "account" && !g.Account) {
			return
		}
		rows = append(rows, g)
	}
	have := map[int]bool{}
	for _, t := range games.Templates {
		n := 0
		for _, v := range servers {
			if v.Game == t.ID {
				n++
			}
		}
		have[t.AppID] = true
		add(gameRow{games.Entry{Name: t.Name, AppID: t.AppID}, t.ID, n})
	}
	for _, e := range games.Catalog() {
		if !have[e.AppID] {
			add(gameRow{Entry: e})
		}
	}
	w.render(rw, s, "games", page{Title: "Alle Spiele", Active: "games",
		D: map[string]any{"Games": rows, "Q": r.URL.Query().Get("q"), "F": filter}})
}
