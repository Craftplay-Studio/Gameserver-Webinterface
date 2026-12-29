package master

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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
	// While a server moves, two slaves know it.
	home := map[int64]int64{}
	servers, _ := w.store.Servers()
	for _, v := range servers {
		home[v.ID] = v.SlaveID
	}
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
				if home[s.ID] == sl.ID {
					st[s.ID] = s
				}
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

// HasSlots says whether the number of slots of this game can be set.
func (r serverRow) HasSlots() bool { return r.Game.HasSlots() }

// PlayersText is "3 / 16", with what the running server answers.
func (r serverRow) PlayersText() string {
	switch {
	case r.Status.Slots > 0:
		return fmt.Sprintf("%d / %d", r.Status.Players, r.Status.Slots)
	case r.Slots > 0:
		return fmt.Sprintf("– / %d", r.Slots)
	}
	return "–"
}

// Crashed is true when the server itself ended with an error. Its own log tells
// more than the install log, and it is meant for the customer too.
func (r serverRow) Crashed() bool {
	return r.Status.State == proto.StateError && r.Status.Message == proto.MsgCrashed
}

func (r serverRow) Working() bool {
	return r.Status.State == proto.StateInstalling || r.Status.State == proto.StateBusy
}

// rows returns the servers a session may see, with their live status.
func (w *Web) rows(s *session, only int64) ([]serverRow, []Slave, map[int64]bool, error) {
	return w.rowsWith(s, only, func(need []Slave) (map[int64]proto.ServerStatus, map[int64]bool, error) {
		st, up := w.statuses(need)
		return st, up, nil
	})
}

func (w *Web) rowsWith(s *session, only int64, ask func([]Slave) (map[int64]proto.ServerStatus, map[int64]bool, error)) ([]serverRow, []Slave, map[int64]bool, error) {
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
		perm := Perm{true, true, true, true, true, true, true, true, true}
		if s.area != areaAdmin {
			p, ok := w.store.Perm(s.user.ID, v.ID)
			if !ok {
				continue
			}
			perm = p
		}
		t := gameOf(v)
		out = append(out, serverRow{Server: v, Game: t, Slave: bySlave[v.SlaveID], Owner: names[v.OwnerID], Perm: perm})
		if !seen[v.SlaveID] {
			seen[v.SlaveID] = true
			need = append(need, bySlave[v.SlaveID])
		}
	}
	st, up, err := ask(need)
	if err != nil {
		return nil, nil, nil, err
	}
	for i := range out {
		if !up[out[i].SlaveID] {
			out[i].Status = proto.ServerStatus{State: stateUnknown}
		} else if x, ok := st[out[i].ID]; ok {
			out[i].Status = x
		} else {
			out[i].Status = proto.ServerStatus{State: proto.StateMissing}
		}
		w.moves.show(&out[i].Status, out[i].ID)
	}
	return out, slaves, up, nil
}

func anyInstalling(rows []serverRow) bool {
	for _, r := range rows {
		if r.Working() {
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
	w.render(rw, s, "myservers", page{Title: "Meine Server", Active: "servers", D: map[string]any{"Servers": rows, "Games": gameNames(rows), "Headline": headline(rows)}})
}

type slaveRow struct {
	Slave
	Up        bool
	Servers   int
	UsedMB    int // assigned to all servers
	RunningMB int // assigned to the running ones
	Info      proto.Info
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
	if info {
		if st, _, err := w.liveStatuses(4 * time.Second); err == nil {
			for i := range out {
				out[i].count(servers, st)
			}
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
	w.render(rw, s, "dashboard", page{Title: "Übersicht", Active: "dashboard",
		D: map[string]any{"Games": gameNames(rows), "Slaves": slaves, "Servers": rows, "Headline": headline(rows)}})
}

// gameNames are the games of these servers, for the filter.
func gameNames(rows []serverRow) []string {
	var out []string
	for _, v := range rows {
		out = append(out, v.Game.Name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// headline says in one line what is going on.
func headline(rows []serverRow) string {
	running, players := 0, 0
	for _, v := range rows {
		if v.Running() {
			running++
			players += v.Status.Players
		}
	}
	server := " Servern"
	if len(rows) == 1 {
		server = " Server"
	}
	switch {
	case len(rows) == 0:
		return "Noch kein Gameserver"
	case running == 0:
		return "Gerade läuft kein Server"
	case players > 0:
		of := " Servern"
		if running == 1 {
			of = " Server"
		}
		return fmt.Sprintf("%d Spieler auf %d%s", players, running, of)
	case running == 1:
		return fmt.Sprintf("1 von %d%s läuft", len(rows), server)
	}
	return fmt.Sprintf("%d von %d%s laufen", running, len(rows), server)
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

// gameOf returns the game of a server. Servers without a template get their
// name and account need from the catalog.
func gameOf(v Server) games.Template {
	t, _ := games.ByID(v.Game)
	if t.Custom() {
		t.AppID, t.Name = v.AppID, "App "+strconv.Itoa(v.AppID)
		for _, e := range games.Catalog() {
			if e.AppID == v.AppID {
				t.Name, t.Account = e.Name, e.Account
				break
			}
		}
	}
	return t
}

// --- one server ---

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

func (w *Web) saveAccess(r *http.Request, serverID int64) error {
	users, err := w.store.users("WHERE role=?", RoleUser)
	if err != nil {
		return err
	}
	for _, u := range users {
		id := strconv.FormatInt(u.ID, 10)
		var p *Perm
		if r.PostFormValue("see-"+id) != "" {
			has := func(k string) bool { return r.PostFormValue(k+"-"+id) != "" }
			p = &Perm{has("start"), has("console"), has("startcmd"), has("settings"), has("files"), has("mods"), has("backups"), has("update"), has("manager")}
		}
		if err := w.store.SetPerm(u.ID, serverID, p); err != nil {
			return err
		}
	}
	return nil
}

// --- wizard ---

func newSecret() string {
	secret, _ := newToken()
	return strings.NewReplacer("-", "x", "_", "y").Replace(secret[:14])
}

func newCommand(t games.Template) string {
	return strings.ReplaceAll(t.Command, "{SECRET}", newSecret())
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

	Slots    int
	Version  string
	AppID    int
	Account  int64
	Accounts []SteamAccount // without passwords
}

// Packages is the command for the chosen slave, before that for the first one.
func (d wizardData) Packages() string {
	system := d.Slave.Info.OS
	if system == "" && len(d.Slaves) > 0 {
		system = d.Slaves[0].Info.OS
	}
	return d.Game.PackagesFor(system)
}

// chosenGame resolves the game picked in the wizard.
func chosenGame(get func(string) string) (games.Template, int, bool) {
	t, ok := games.ByID(get("game"))
	if !ok {
		return t, 0, false
	}
	if !t.Custom() {
		return t, 0, true
	}
	app, _ := strconv.Atoi(get("appid"))
	if app < 0 || app > 100_000_000 {
		app = 0
	}
	if app > 0 {
		t = gameOf(Server{Game: t.ID, AppID: app})
	}
	return t, app, true
}

// wizardValues reads and checks the choices made so far (step 2 onwards).
func (w *Web) wizardValues(get func(string) string, d *wizardData) error {
	t, app, ok := chosenGame(get)
	if !ok {
		return errors.New("Bitte zuerst ein Spiel wählen.")
	}
	d.Game, d.AppID = t, app
	if t.Custom() && app == 0 {
		return errors.New("Bitte die Steam-App-ID angeben.")
	}
	d.Slots = 0
	if t.HasSlots() {
		n, err := parseSlots(get("slots"))
		if err != nil {
			return err
		}
		d.Slots = n
	}
	if t.Source != "" {
		var err error
		if d.Version, err = parseVersion(get("version")); err != nil {
			return err
		}
	}
	d.Account, _ = strconv.ParseInt(get("account"), 10, 64)
	if d.Account != 0 {
		if _, err := w.store.SteamAccount(d.Account); err != nil {
			return errors.New("Diesen Steam-Zugang gibt es nicht.")
		}
	} else if t.Account {
		return errors.New("Dieses Spiel braucht einen Steam-Zugang. Er wird unter „Einstellungen“ angelegt.")
	}
	var err error
	if d.Name, err = panelName(get("name")); err != nil {
		return err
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
	// All servers together may get more, they rarely run at the same time.
	if d.RAMGB*1024 > d.Slave.MaxMB {
		return fmt.Errorf("Auf %s darf ein Server höchstens %d GB bekommen.", d.Slave.Name, d.Slave.MaxMB/1024)
	}
	return nil
}

func (w *Web) wizardPorts(get func(string) string, d *wizardData) error {
	servers, err := w.store.Servers()
	if err != nil {
		return err
	}
	d.Ports, err = choosePorts(get, d.Game, d.Slave.Slave, portsTaken(servers, d.Slave.ID))
	return err
}

// choosePorts reads the ports from a form and checks that they are free on a
// slave.
func choosePorts(get func(string) string, game games.Template, sl Slave, taken map[string]bool) (map[string]int, error) {
	ports := map[string]int{}
	var check []proto.Port
	for _, def := range game.Ports {
		n, _ := strconv.Atoi(get("port_" + def.Var))
		if game.ID == "valheim" && def.Var == "QUERYPORT" {
			n = ports["PORT"] + 1
		}
		ports[def.Var] = n
		key := def.Proto + "/" + strconv.Itoa(n)
		switch {
		case n < 1024 || n > 65535:
			return ports, fmt.Errorf("%s: bitte eine Zahl von 1024 bis 65535.", def.Label)
		case taken[key]:
			return ports, fmt.Errorf("Port %d ist auf %s schon an einen anderen Server vergeben.", n, sl.Name)
		}
		taken[key] = true
		check = append(check, proto.Port{Number: n, Proto: def.Proto})
	}
	var res proto.PortCheckResponse
	if err := slaveCall(sl, 10*time.Second, "POST", "/v1/ports/check", proto.PortCheckRequest{Ports: check}, &res); err != nil {
		return ports, err
	}
	if len(res.Busy) > 0 {
		return ports, fmt.Errorf("Port %d ist auf %s schon belegt.", res.Busy[0].Number, sl.Name)
	}
	return ports, nil
}

func (w *Web) wizardBase() (wizardData, error) {
	d := wizardData{Step: 1, Games: games.Templates}
	var err error
	if d.Slaves, err = w.slaveRows(true); err != nil {
		return d, err
	}
	if d.Users, err = w.store.Users(); err != nil {
		return d, err
	}
	d.Accounts, err = w.store.SteamAccounts()
	for i := range d.Accounts {
		d.Accounts[i].User, d.Accounts[i].Password = "", ""
	}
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
	if t, app, ok := chosenGame(q.Get); ok {
		d.Game, d.AppID, d.Step = t, app, 2
		d.RAMGB = t.DefaultRAM / 1024
		d.Slots = t.DefaultSlots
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
	if err == nil && (d.Game.EULA != "" || d.Game.Confirm != "") && r.PostFormValue("eula") == "" {
		err = errors.New("Bitte die Lizenzbedingungen des Herstellers bestätigen.")
		if d.Game.Confirm != "" {
			err = errors.New("Bitte den Satz über der Schaltfläche bestätigen.")
		}
	}
	if err != nil {
		w.redirect(rw, r, s, back, "", err)
		return
	}
	id, err := w.store.CreateServer(Server{SlaveID: d.Slave.ID, OwnerID: d.Owner, Name: d.Name, Game: d.Game.ID,
		RAMMB: d.RAMGB * 1024, Command: newCommand(d.Game), Ports: d.Ports, AppID: d.AppID, Account: d.Account, Slots: d.Slots, Version: d.Version,
		GameName: strings.ReplaceAll(d.Game.Name, ":", "")})
	if err != nil {
		fatal(rw, err)
		return
	}
	v, err := w.store.Server(id)
	if err != nil {
		fatal(rw, err)
		return
	}
	err = w.install(serverRow{Server: v, Game: d.Game, Slave: d.Slave.Slave}, false, false, "")
	if err != nil {
		_ = w.store.DeleteServer(id)
		w.redirect(rw, r, s, back, "", err)
		return
	}
	w.store.Audit(s.who(), fmt.Sprintf("Server %d „%s“ (%s) erstellt", id, d.Name, d.Game.Name))
	w.redirect(rw, r, s, fmt.Sprintf("/admin/server/%d", id), "Der Server wird installiert.", nil)
}

// --- games ---

type gameRow struct {
	games.Entry
	Template string // template ID, empty if there is none
	Servers  int
	Game     games.Template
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
		add(gameRow{games.Entry{Name: t.Name, AppID: t.AppID, Account: t.Account}, t.ID, n, t})
	}
	for _, e := range games.Catalog() {
		if !have[e.AppID] {
			add(gameRow{Entry: e})
		}
	}
	w.render(rw, s, "games", page{Title: "Alle Spiele", Active: "games",
		D: map[string]any{"Games": rows, "Q": r.URL.Query().Get("q"), "F": filter}})
}

// panelName checks the name that a server has in this interface.
func panelName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > 60 || strings.ContainsFunc(s, unicode.IsControl) {
		return s, errors.New("Der Name braucht 1 bis 60 Zeichen.")
	}
	return s, nil
}
