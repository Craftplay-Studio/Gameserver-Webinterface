// Package slave is the agent that runs on every game server machine.
package slave

import (
	"cmp"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/cmdline"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

type Config struct {
	Listen  string `json:"listen"`
	Home    string `json:"home"`  // home directory of the slave user
	State   string `json:"state"` // key, certificate, launch files, logs
	Runner  string `json:"runner"`
	Sandbox bool   `json:"sandbox"` // only meaningful for "systemd-user"
}

type Agent struct {
	cfg     Config
	token   string
	runner  Runner
	Version string

	mu         sync.Mutex
	jobs       map[int64]*job     // running or failed tasks
	answers    map[int64][]string // remote console, newest last
	playerLogs map[int64]*playerLog
	usage      map[int64]*usage
	cpus       map[int64]serverCPU
	cpuLoad    atomic.Int32 // of the machine, in percent
	steam      sync.Mutex   // one SteamCMD at a time
	wine       sync.Mutex   // one download of Wine or other programs

	tracks       map[int64]*trackSession // guarded by mu
	records      map[int64]recordCache   // guarded by mu
	recordMu     sync.Mutex              // one look into a database at a time
	controllerMu sync.Mutex              // one change of plugins and their settings at a time
	webMu        sync.Mutex
	webPort      int // 0 = not started
	sftp         sftpServer
}

func NewAgent(cfg Config, token string, r Runner, version string) (*Agent, error) {
	a := &Agent{cfg: cfg, token: token, runner: r, Version: version, jobs: map[int64]*job{}, answers: map[int64][]string{}, playerLogs: map[int64]*playerLog{}, usage: map[int64]*usage{}, cpus: map[int64]serverCPU{},
		tracks: map[int64]*trackSession{}, records: map[int64]recordCache{},
		sftp: sftpServer{conns: map[*sftpConn]bool{}, fails: map[netip.Prefix][]time.Time{}, pending: make(chan struct{}, sftpPending)}}
	for _, d := range []string{a.serverRoot(), filepath.Join(cfg.Home, "backups"), filepath.Join(cfg.State, "run"),
		filepath.Join(cfg.State, "logs"), filepath.Join(cfg.State, "installed"), filepath.Join(cfg.State, "desired"), filepath.Join(cfg.State, "usage")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
	}
	a.recoverRestores()
	a.dropArrivals()
	left, _ := filepath.Glob(filepath.Join(cfg.State, "steam-*.txt")) // may hold a password
	keys, _ := filepath.Glob(filepath.Join(cfg.State, "db-*.key"))
	for _, f := range append(left, keys...) {
		_ = os.Remove(f)
	}
	return a, nil
}

func (a *Agent) serverRoot() string { return filepath.Join(a.cfg.Home, "server") }
func (a *Agent) serverDir(id int64) string {
	return filepath.Join(a.serverRoot(), strconv.FormatInt(id, 10))
}
func (a *Agent) logDir(id int64) string {
	return filepath.Join(a.cfg.State, "logs", strconv.FormatInt(id, 10))
}
func (a *Agent) launchFile(id int64) string {
	return filepath.Join(a.cfg.State, "run", strconv.FormatInt(id, 10)+".json")
}
func (a *Agent) marker(id int64) string {
	return filepath.Join(a.cfg.State, "installed", strconv.FormatInt(id, 10))
}

func (a *Agent) desired(id int64) string {
	return filepath.Join(a.cfg.State, "desired", strconv.FormatInt(id, 10))
}

func (a *Agent) desiredMemory(id int64) int {
	b, _ := os.ReadFile(a.desired(id))
	mem, _ := strconv.Atoi(string(b))
	return mem
}

// Resume starts the servers that were running before the machine or the slave
// was restarted.
func (a *Agent) Resume() {
	entries, _ := os.ReadDir(filepath.Join(a.cfg.State, "desired"))
	for _, e := range entries {
		id, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil || a.runner.State(id) == proto.StateRunning {
			continue
		}
		if err := a.runner.Start(id, a.launchFile(id), a.desiredMemory(id)); err != nil {
			log.Printf("Server %d konnte nicht wieder gestartet werden: %v", id, err)
		}
	}
}

func (a *Agent) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/info", a.info)
	m.HandleFunc("POST /v1/update", a.update)
	m.HandleFunc("PUT /v1/sftp", a.setSFTP)
	m.HandleFunc("GET /v1/servers", a.list)
	m.HandleFunc("POST /v1/servers/{id}/install", a.withID(a.install))
	m.HandleFunc("POST /v1/servers/{id}/start", a.withID(a.start))
	m.HandleFunc("PUT /v1/servers/{id}/launch", a.withID(a.setLaunch))
	m.HandleFunc("POST /v1/servers/{id}/stop", a.withID(a.stop))
	m.HandleFunc("DELETE /v1/servers/{id}", a.withID(a.delete))
	m.HandleFunc("GET /v1/servers/{id}/log", a.withID(a.log))
	m.HandleFunc("GET /v1/servers/{id}/screen", a.withID(a.screen))
	m.HandleFunc("POST /v1/servers/{id}/screen", a.withID(a.screen))
	m.HandleFunc("POST /v1/servers/{id}/command", a.withID(a.command))
	m.HandleFunc("POST /v1/servers/{id}/ask", a.withID(a.ask))
	m.HandleFunc("GET /v1/servers/{id}/players", a.withID(a.players))
	m.HandleFunc("GET /v1/servers/{id}/backups", a.withID(a.backups))
	m.HandleFunc("POST /v1/servers/{id}/backups", a.withID(a.backup))
	m.HandleFunc("GET /v1/servers/{id}/backups/{name}", a.withID(a.download))
	m.HandleFunc("DELETE /v1/servers/{id}/backups/{name}", a.withID(a.deleteBackup))
	m.HandleFunc("POST /v1/servers/{id}/backups/{name}/restore", a.withID(a.restoreBackup))
	m.HandleFunc("GET /v1/servers/{id}/files", a.withID(a.files))
	m.HandleFunc("GET /v1/servers/{id}/file", a.withID(a.readFile))
	m.HandleFunc("PUT /v1/servers/{id}/file", a.withID(a.writeFile))
	m.HandleFunc("POST /v1/servers/{id}/settings", a.withID(a.saveSettings))
	m.HandleFunc("GET /v1/servers/{id}/dir", a.withID(a.listDir))
	m.HandleFunc("POST /v1/servers/{id}/dir", a.withID(a.fileAction))
	m.HandleFunc("GET /v1/servers/{id}/content", a.withID(a.getContent))
	m.HandleFunc("PUT /v1/servers/{id}/content", a.withID(a.putContent))
	m.HandleFunc("GET /v1/servers/{id}/usage", a.withID(a.getUsage))
	m.HandleFunc("GET /v1/servers/{id}/move", a.withID(a.moveInfo))
	m.HandleFunc("POST /v1/servers/{id}/move", a.withID(a.finishMove))
	m.HandleFunc("DELETE /v1/servers/{id}/move", a.withID(a.cancelMove))
	m.HandleFunc("GET /v1/servers/{id}/move/content", a.withID(a.sendServer))
	m.HandleFunc("PUT /v1/servers/{id}/move/content", a.withID(a.receiveServer))
	m.HandleFunc("PUT /v1/servers/{id}/backups/{name}/content", a.withID(a.receiveBackup))
	m.HandleFunc("POST /v1/offsite/test", a.testOffsite)
	m.HandleFunc("POST /v1/servers/{id}/offsite", a.withID(a.offsiteBackups))
	m.HandleFunc("POST /v1/servers/{id}/offsite/{name}", a.withID(a.fetchBackup))
	m.HandleFunc("GET /v1/servers/{id}/mods", a.withID(a.mods))
	m.HandleFunc("GET /v1/servers/{id}/mods/found", a.withID(a.modsFound))
	m.HandleFunc("POST /v1/servers/{id}/mods", a.withID(a.installMods))
	m.HandleFunc("DELETE /v1/servers/{id}/mods", a.withID(a.removeMods))
	m.HandleFunc("GET /v1/servers/{id}/modpack", a.withID(a.modpack))
	m.HandleFunc("POST /v1/servers/{id}/trackmania", a.withID(a.trackmania))
	m.HandleFunc("GET /v1/servers/{id}/extras", a.withID(a.getExtras))
	m.HandleFunc("PUT /v1/servers/{id}/extras", a.withID(a.putExtras))
	m.HandleFunc("POST /v1/servers/{id}/controller", a.withID(a.setController))
	m.HandleFunc("GET /v1/servers/{id}/controller/config", a.withID(a.getControllerConfig))
	m.HandleFunc("POST /v1/servers/{id}/controller/config", a.withID(a.saveControllerConfig))
	m.HandleFunc("PUT /v1/servers/{id}/controller/plugin", a.withID(a.addPlugin))
	m.HandleFunc("DELETE /v1/servers/{id}/controller/plugin", a.withID(a.removePlugin))
	m.HandleFunc("GET /v1/servers/{id}/records", a.withID(a.getRecords))
	m.HandleFunc("POST /v1/servers/{id}/cup/{what}", a.withID(a.trackCup))
	m.HandleFunc("POST /v1/servers/{id}/modpack", a.withID(a.installModpack))
	m.HandleFunc("POST /v1/ports/check", a.ports)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) != 1 {
			fail(w, http.StatusUnauthorized, "Key ungültig")
			return
		}
		limit := int64(4 << 20)
		if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/content") { // uploads take longer
			limit = proto.MaxInstaller // the master sets a lower limit
			if strings.HasSuffix(r.URL.Path, "/move/content") || strings.Contains(r.URL.Path, "/backups/") {
				limit = math.MaxInt64 // a server moves here
			}
			_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		m.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(proto.Error{Error: msg})
}

func (a *Agent) withID(h func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			fail(w, http.StatusBadRequest, "ungültige Server-ID")
			return
		}
		h(w, r, id)
	}
}

func (a *Agent) info(w http.ResponseWriter, _ *http.Request) {
	i := proto.Info{Sandbox: a.cfg.Runner != "systemd-user" || a.cfg.Sandbox, Version: a.Version, ServerRoot: a.serverRoot(), OS: osName()}
	i.Hostname, _ = os.Hostname()
	a.load(&i)
	i.SelfUpdate, i.Update = a.place().Possible(), a.place().State()
	_, err := os.Stat(a.steamcmdPath())
	i.SteamCMD = err == nil
	reply(w, i)
}

func osName() string { return cmp.Or(osRelease("PRETTY_NAME"), "Linux") }

func osRelease(key string) string {
	b, _ := os.ReadFile("/etc/os-release")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, key+"="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

func (a *Agent) status(id int64) proto.ServerStatus {
	s := proto.ServerStatus{ID: id, State: proto.StateMissing}
	a.mu.Lock()
	var last *job
	if j := a.jobs[id]; j != nil {
		copied := *j
		last = &copied
	}
	a.mu.Unlock()
	if last != nil && last.active {
		s.State, s.Progress, s.Message = last.state, last.progress, last.message
		return s
	}
	if last != nil {
		s.Failed = last.failed
	}
	if _, err := os.Stat(a.marker(id)); err == nil {
		s.State = a.runner.State(id)
		switch s.State {
		case proto.StateRunning:
			var used time.Duration
			used, s.MemMB = a.runner.Usage(id)
			s.CPU, s.Cores = a.cpuPercent(id, used, time.Now()), runtime.NumCPU()
			port, kind, password := a.query(id)
			switch {
			case port <= 0:
			case kind == "minecraft":
				s.Players, s.Slots, _ = pingMinecraft(port, 500*time.Millisecond)
			case kind == "bedrock":
				s.Players, s.Slots = a.bedrockPlayers(id)
			case kind == "fivem":
				s.Players, s.Slots, _ = pingFiveM(port, 500*time.Millisecond)
			case kind == "trackmania":
				s.Players, s.Slots, _ = a.trackPlayers(id, port, password)
			case kind == "quake":
				s.Players, s.Slots, _ = quakePlayers(port, 300*time.Millisecond)
			case kind == "gamespy":
				s.Players, s.Slots, _, _ = gamespyPlayers(port, 300*time.Millisecond)
			default:
				s.Players, s.Slots, _ = queryPlayers(port, 300*time.Millisecond)
			}
		case proto.StateError:
			s.Message = proto.MsgCrashed
		}
	}
	if last != nil { // the last task failed
		s.Message = last.message
		if last.state == proto.StateInstalling && s.State != proto.StateRunning {
			s.State = proto.StateError
		}
	}
	return s
}

func (a *Agent) list(w http.ResponseWriter, _ *http.Request) {
	seen := map[int64]bool{}
	a.mu.Lock()
	for id := range a.jobs {
		seen[id] = true
	}
	a.mu.Unlock()
	entries, _ := os.ReadDir(filepath.Join(a.cfg.State, "installed"))
	for _, e := range entries {
		if id, err := strconv.ParseInt(e.Name(), 10, 64); err == nil {
			seen[id] = true
		}
	}
	out := make([]proto.ServerStatus, 0, len(seen))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for id := range seen {
		wg.Go(func() { // a server query may take a moment
			s := a.status(id)
			mu.Lock()
			out = append(out, s)
			mu.Unlock()
		})
	}
	wg.Wait()
	reply(w, out)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return false
	}
	return true
}

func accepted(w http.ResponseWriter, err error) {
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// install installs or updates a server. A plain installation requires a stopped
// server, an update stops and restarts it.
func (a *Agent) install(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.InstallRequest
	if !decode(w, r, &req) {
		return
	}
	if req.AppID <= 0 && req.Source == "" {
		fail(w, http.StatusBadRequest, "ungültige App-ID")
		return
	}
	if !req.Update && a.runner.State(id) == proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft, bitte zuerst stoppen")
		return
	}
	if req.Source != "" && req.Update && loadMinecraft(a.serverDir(id)).Pack != nil {
		fail(w, http.StatusConflict, "Auf diesem Server ist ein Modpack installiert. Es wird unter „Modpacks“ aktualisiert")
		return
	}
	accepted(w, a.startJob(id, proto.StateInstalling, "Wartet auf den Start", req.Update, func(j *job) error {
		return a.doInstall(id, req, j)
	}))
}

func (a *Agent) doInstall(id int64, req proto.InstallRequest, j *job) error {
	dir := a.serverDir(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(a.logDir(id), 0o700); err != nil {
		return err
	}
	if req.Update && req.Backup {
		file, err := a.createBackup(id, beforeUpdate, keptUpdates, func(p int) { a.report(j, "Backup vor dem Update", p) })
		if err != nil {
			return err
		}
		a.copyLater(j, id, file, proto.BackupRequest{Offsite: req.Offsite})
	}
	if req.Source != "" {
		install := a.installMinecraft
		if _, ok := platforms[req.Source]; ok {
			install = a.installPlatform
		}
		if err := install(id, req, j); err != nil {
			return err
		}
		if err := writeInitFiles(dir, req.Init); err != nil {
			return err
		}
		return os.WriteFile(a.marker(id), []byte(req.Source), 0o600)
	}
	if req.Wine {
		if err := a.ensureWine(wineProton, func(msg string, p int) { a.report(j, msg, p) }); err != nil {
			return err
		}
	}
	var commands []string
	if req.AppMod != "" {
		if !appMod.MatchString(req.AppMod) {
			return errors.New("ungültiger Mod-Name")
		}
		commands = append(commands, "app_set_config "+strconv.Itoa(req.AppID)+" mod "+req.AppMod)
	}
	command := "app_update " + strconv.Itoa(req.AppID)
	if !req.Update {
		command += " validate" // updates keep changed files
	}
	commands = append(commands, command)
	if req.AppID == 90 { // Valve's Half-Life depot is known to need several runs
		commands = append(commands, command, command)
	}
	err := a.steamRun(dir, req.Steam, req.Windows || req.Wine, commands, fmt.Sprintf("Success! App '%d'", req.AppID),
		filepath.Join(a.logDir(id), "install.log"), func(msg string, p int) { a.report(j, msg, p) })
	if err != nil {
		return err
	}
	if err := a.copySteamClient(dir); err != nil {
		return err
	}
	if err := writeInitFiles(dir, req.Init); err != nil {
		return err
	}
	return os.WriteFile(a.marker(id), []byte(strconv.Itoa(req.AppID)), 0o600)
}

// prepare writes the port settings and builds the launch description.
func (a *Agent) prepare(id int64, req proto.StartRequest) (Launch, error) {
	if err := writeInitFiles(a.serverDir(id), req.Init); err != nil {
		return Launch{}, err
	}
	if err := a.applyPending(id); err != nil {
		return Launch{}, err
	}
	if err := applySettings(a.serverDir(id), req.Set); err != nil {
		return Launch{}, err
	}
	if err := a.joinCluster(id, req.Cluster); err != nil {
		return Launch{}, err
	}
	if err := a.listMods(id, nil); err != nil {
		log.Printf("Server %d: Mods: %v", id, err)
	}
	l, err := a.launch(id, req)
	if err == nil && req.QueryKind == "trackmania" {
		// The server may have moved to another slave.
		if x, ok := a.loadExtras(id); ok && req.Host != "" && x.Host != req.Host {
			x.Host = req.Host
			if err := a.saveExtras(id, x); err != nil {
				log.Printf("Server %d: Extras: %v", id, err)
			}
		}
		if l.Sides, err = a.controllerSides(id, req); err != nil {
			// The game itself does not need it.
			log.Printf("Server %d: Controller: %v", id, err)
			l.Sides, err = nil, nil
		}
	}
	return l, err
}

// requestFile keeps the last start request. It is not visible to game servers.
func (a *Agent) requestFile(id int64) string {
	return filepath.Join(a.cfg.State, "run", strconv.FormatInt(id, 10)+".request")
}

func (a *Agent) saveRequest(id int64, req proto.StartRequest) error {
	b, _ := json.Marshal(req)
	return os.WriteFile(a.requestFile(id), b, 0o600)
}

func (a *Agent) saveLaunch(id int64, req proto.StartRequest, l Launch) error {
	b, _ := json.Marshal(l)
	return errors.Join(os.MkdirAll(a.logDir(id), 0o700), os.WriteFile(a.launchFile(id), b, 0o600), a.saveRequest(id, req))
}

// relaunch rebuilds the launch file after a task, so that changed settings and
// mods take effect. If that fails, the previous one stays.
func (a *Agent) relaunch(id int64) {
	var req proto.StartRequest
	b, err := os.ReadFile(a.requestFile(id))
	if err == nil {
		err = json.Unmarshal(b, &req)
	}
	if err != nil {
		return
	}
	l, err := a.prepare(id, req)
	if err == nil {
		err = a.saveLaunch(id, req, l)
	}
	if err != nil {
		log.Printf("Server %d: %v", id, err)
	}
}

// setLaunch updates the start request without starting anything.
func (a *Agent) setLaunch(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.StartRequest
	if !decode(w, r, &req) {
		return
	}
	if err := a.saveRequest(id, req); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// query is where the last start request says the server answers.
func (a *Agent) query(id int64) (port int, kind, password string) {
	var req proto.StartRequest
	b, _ := os.ReadFile(a.requestFile(id))
	_ = json.Unmarshal(b, &req)
	return req.QueryPort, req.QueryKind, req.QueryPassword
}

func (a *Agent) launch(id int64, req proto.StartRequest) (Launch, error) {
	dir := a.serverDir(id)
	l := Launch{Stop: req.Stop, Dir: dir, Log: filepath.Join(a.logDir(id), "server.log"), Stdin: filepath.Join(a.logDir(id), "stdin")}
	vars := map[string]string{}
	for k, v := range req.Vars {
		vars[k] = v
	}
	vars["DIR"] = dir
	vars["WDIR"] = windowsPath(dir)
	vars["MODS"] = a.modParameter(id)
	args, err := cmdline.Split(req.Command)
	if err != nil {
		return l, err
	}
	for _, s := range args {
		v, err := cmdline.Expand(s, vars)
		if err != nil {
			return l, err
		}
		l.Argv = append(l.Argv, v)
	}
	l.Argv = a.clusterArgs(id, req.Cluster, a.modArgs(id, minecraftArgs(dir, l.Argv)))
	if req.Dir != "" {
		if !filepath.IsLocal(req.Dir) {
			return l, errors.New("ungültiges Arbeitsverzeichnis")
		}
		l.Dir = filepath.Join(dir, req.Dir)
	}
	if !filepath.IsAbs(l.Argv[0]) {
		l.Argv[0] = filepath.Join(l.Dir, l.Argv[0])
	}
	l.Env = []string{"HOME=" + dir, "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8"}
	for _, e := range req.Env {
		v, err := cmdline.Expand(e, vars)
		if err != nil {
			return l, err
		}
		l.Env = append(l.Env, v)
	}
	if req.Screen {
		return a.screenLaunch(id, l), nil
	}
	if req.Wine {
		return a.wineLaunch(id, l)
	}
	return l, nil
}

func (a *Agent) start(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.StartRequest
	if !decode(w, r, &req) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	if _, err := os.Stat(a.marker(id)); err != nil {
		fail(w, http.StatusConflict, "Der Server ist noch nicht fertig installiert")
		return
	}
	if a.runner.State(id) == proto.StateRunning {
		reply(w, a.status(id))
		return
	}
	l, err := a.prepare(id, req)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	program := l.Argv[0]
	if l.Wine {
		if _, err := os.Stat(program); err != nil {
			fail(w, http.StatusConflict, "Die Windows-Umgebung (Wine) fehlt auf diesem Slave. Ein Update des Servers lädt sie nach")
			return
		}
		program = l.Argv[1]
	}
	if st, err := os.Stat(program); err != nil || st.IsDir() {
		fail(w, http.StatusBadRequest, "Programm aus dem Startbefehl nicht gefunden: "+program)
		return
	}
	err = a.saveLaunch(id, req, l)
	if err == nil {
		err = a.runner.Start(id, a.launchFile(id), req.MemoryMB)
		a.mu.Lock()
		delete(a.answers, id) // a new run, a new console
		a.mu.Unlock()
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(a.desired(id), []byte(strconv.Itoa(req.MemoryMB)), 0o600); err != nil {
		log.Printf("Server %d: %v", id, err)
	}
	reply(w, a.status(id))
}

func (a *Agent) stop(w http.ResponseWriter, _ *http.Request, id int64) {
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	_ = os.Remove(a.desired(id))
	if err := a.runner.Stop(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, a.status(id))
}

func (a *Agent) delete(w http.ResponseWriter, _ *http.Request, id int64) {
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	if a.runner.State(id) == proto.StateRunning {
		if err := a.runner.Stop(id); err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	// Backups under ~/backups/<id> are kept on purpose.
	err := errors.Join(os.RemoveAll(a.serverDir(id)), os.RemoveAll(a.logDir(id)))
	_ = os.Remove(a.launchFile(id))
	_ = os.Remove(a.desired(id))
	_ = os.Remove(a.marker(id))
	_ = os.Remove(a.modsFile(id))
	_ = a.joinCluster(id, "")
	_ = os.Remove(a.requestFile(id))
	_ = os.Remove(a.pendingFile(id))
	_ = os.Remove(a.usageFile(id))
	a.mu.Lock()
	delete(a.jobs, id)
	delete(a.playerLogs, id)
	delete(a.usage, id)
	delete(a.records, id)
	a.mu.Unlock()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) log(w http.ResponseWriter, r *http.Request, id int64) {
	name := "server.log"
	if r.URL.Query().Get("kind") == "install" {
		name = "install.log"
	}
	lines := tail(filepath.Join(a.logDir(id), name), 200)
	if file := r.URL.Query().Get("file"); name == "server.log" && filepath.IsLocal(file) {
		if len(lines) < 5 { // the server prints little, show its own log
			lines = append(lines, tailInside(a.serverDir(id), file, 200)...)
		}
	}
	if name == "server.log" {
		lines = append(lines, a.remembered(id)...)
	}
	reply(w, proto.Log{Lines: lines})
}

func (a *Agent) ports(w http.ResponseWriter, r *http.Request) {
	var req proto.PortCheckRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Ports) > 64 {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	res := proto.PortCheckResponse{Busy: []proto.Port{}}
	for _, p := range req.Ports {
		addr := ":" + strconv.Itoa(p.Number)
		var err error
		if p.Proto == "tcp" {
			var l net.Listener
			if l, err = net.Listen("tcp", addr); err == nil {
				l.Close()
			}
		} else {
			var c net.PacketConn
			if c, err = net.ListenPacket("udp", addr); err == nil {
				c.Close()
			}
		}
		if err != nil {
			res.Busy = append(res.Busy, p)
		}
	}
	reply(w, res)
}
