// Package slave is the agent that runs on every game server machine.
package slave

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

type Config struct {
	Listen  string `json:"listen"`
	Home    string `json:"home"`  // home directory of the slave user
	State   string `json:"state"` // key, certificate, launch files, logs
	Runner  string `json:"runner"`
	Sandbox bool   `json:"sandbox"` // only meaningful for "systemd-user"
}

type job struct {
	state    string
	progress int
	message  string
}

type Agent struct {
	cfg     Config
	token   string
	runner  Runner
	Version string

	mu    sync.Mutex
	jobs  map[int64]*job // running or failed installations
	steam sync.Mutex     // one SteamCMD at a time
}

func NewAgent(cfg Config, token string, r Runner, version string) (*Agent, error) {
	a := &Agent{cfg: cfg, token: token, runner: r, Version: version, jobs: map[int64]*job{}}
	for _, d := range []string{a.serverRoot(), filepath.Join(cfg.Home, "backups"), filepath.Join(cfg.State, "run"),
		filepath.Join(cfg.State, "logs"), filepath.Join(cfg.State, "installed"), filepath.Join(cfg.State, "desired")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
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

// Resume starts the servers that were running before the machine or the slave
// was restarted.
func (a *Agent) Resume() {
	entries, _ := os.ReadDir(filepath.Join(a.cfg.State, "desired"))
	for _, e := range entries {
		id, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil || a.runner.State(id) == proto.StateRunning {
			continue
		}
		b, _ := os.ReadFile(a.desired(id))
		mem, _ := strconv.Atoi(string(b))
		if err := a.runner.Start(id, a.launchFile(id), mem); err != nil {
			log.Printf("Server %d konnte nicht wieder gestartet werden: %v", id, err)
		}
	}
}

func (a *Agent) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/info", a.info)
	m.HandleFunc("GET /v1/servers", a.list)
	m.HandleFunc("POST /v1/servers/{id}/install", a.withID(a.install))
	m.HandleFunc("POST /v1/servers/{id}/start", a.withID(a.start))
	m.HandleFunc("POST /v1/servers/{id}/stop", a.withID(a.stop))
	m.HandleFunc("DELETE /v1/servers/{id}", a.withID(a.delete))
	m.HandleFunc("GET /v1/servers/{id}/log", a.withID(a.log))
	m.HandleFunc("POST /v1/ports/check", a.ports)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(a.token)) != 1 {
			fail(w, http.StatusUnauthorized, "Key ungültig")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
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
	i := proto.Info{Sandbox: a.cfg.Runner != "systemd-user" || a.cfg.Sandbox, Version: a.Version, CPUs: runtime.NumCPU(), ServerRoot: a.serverRoot(), OS: osName()}
	i.Hostname, _ = os.Hostname()
	i.MemTotalMB = memTotalMB()
	var st syscall.Statfs_t
	if syscall.Statfs(a.serverRoot(), &st) == nil {
		i.DiskFreeGB = int(st.Bavail * uint64(st.Bsize) >> 30)
	}
	_, err := os.Stat(a.steamcmdPath())
	i.SteamCMD = err == nil
	reply(w, i)
}

func osName() string {
	b, _ := os.ReadFile("/etc/os-release")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return "Linux"
}

func memTotalMB() int {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fs := strings.Fields(sc.Text()); len(fs) > 1 && fs[0] == "MemTotal:" {
			kb, _ := strconv.Atoi(fs[1])
			return kb / 1024
		}
	}
	return 0
}

func (a *Agent) status(id int64) proto.ServerStatus {
	s := proto.ServerStatus{ID: id, State: proto.StateMissing}
	a.mu.Lock()
	if j := a.jobs[id]; j != nil {
		s.State, s.Progress, s.Message = j.state, j.progress, j.message
		a.mu.Unlock()
		return s
	}
	a.mu.Unlock()
	if _, err := os.Stat(a.marker(id)); err != nil {
		return s
	}
	s.State = a.runner.State(id)
	switch s.State {
	case proto.StateRunning:
		s.MemMB = a.runner.MemoryMB(id)
	case proto.StateError:
		s.Message = "Der Server hat sich mit einem Fehler beendet, siehe Protokoll"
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
	out := []proto.ServerStatus{}
	for id := range seen {
		out = append(out, a.status(id))
	}
	reply(w, out)
}

func (a *Agent) busy(id int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[id]
	return j != nil && j.state == proto.StateInstalling
}

func (a *Agent) install(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.InstallRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AppID <= 0 {
		fail(w, http.StatusBadRequest, "ungültige App-ID")
		return
	}
	if a.runner.State(id) == proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft, bitte zuerst stoppen")
		return
	}
	a.mu.Lock()
	if j := a.jobs[id]; j != nil && j.state == proto.StateInstalling {
		a.mu.Unlock()
		fail(w, http.StatusConflict, "Die Installation läuft bereits")
		return
	}
	j := &job{state: proto.StateInstalling, message: "Wartet auf SteamCMD"}
	a.jobs[id] = j
	a.mu.Unlock()
	go a.doInstall(id, req.AppID, j)
	w.WriteHeader(http.StatusAccepted)
}

func (a *Agent) doInstall(id int64, appID int, j *job) {
	set := func(msg string, pct int) {
		a.mu.Lock()
		j.message, j.progress = msg, pct
		a.mu.Unlock()
	}
	err := func() error {
		a.steam.Lock()
		defer a.steam.Unlock()
		set("SteamCMD wird vorbereitet", 0)
		if err := a.ensureSteamCMD(); err != nil {
			return err
		}
		dir := a.serverDir(id)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		if err := os.MkdirAll(a.logDir(id), 0o700); err != nil {
			return err
		}
		logPath := filepath.Join(a.logDir(id), "install.log")
		progress := func(p int) { set("Wird heruntergeladen", p) }
		set("Wird heruntergeladen", 0)
		err := a.runSteamCMD(dir, appID, logPath, progress)
		if err != nil { // a fresh SteamCMD often fails its first run
			err = a.runSteamCMD(dir, appID, logPath, progress)
		}
		if err != nil {
			return err
		}
		if err := a.copySteamClient(dir); err != nil {
			return err
		}
		return os.WriteFile(a.marker(id), []byte(strconv.Itoa(appID)), 0o600)
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		log.Printf("Installation von Server %d: %v", id, err)
		j.state, j.message = proto.StateError, err.Error()
		return
	}
	delete(a.jobs, id)
}

func (a *Agent) launch(id int64, req proto.StartRequest) (Launch, error) {
	dir := a.serverDir(id)
	l := Launch{Dir: dir, Log: filepath.Join(a.logDir(id), "server.log")}
	vars := map[string]string{}
	for k, v := range req.Vars {
		vars[k] = v
	}
	vars["DIR"] = dir
	args, err := SplitCommand(req.Command)
	if err != nil {
		return l, err
	}
	for _, s := range args {
		v, err := Expand(s, vars)
		if err != nil {
			return l, err
		}
		l.Argv = append(l.Argv, v)
	}
	if !filepath.IsAbs(l.Argv[0]) {
		l.Argv[0] = filepath.Join(dir, l.Argv[0])
	}
	l.Env = []string{"HOME=" + dir, "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8"}
	for _, e := range req.Env {
		v, err := Expand(e, vars)
		if err != nil {
			return l, err
		}
		l.Env = append(l.Env, v)
	}
	return l, nil
}

func (a *Agent) start(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.StartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	if _, err := os.Stat(a.marker(id)); err != nil || a.busy(id) {
		fail(w, http.StatusConflict, "Der Server ist noch nicht fertig installiert")
		return
	}
	if a.runner.State(id) == proto.StateRunning {
		reply(w, a.status(id))
		return
	}
	l, err := a.launch(id, req)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if st, err := os.Stat(l.Argv[0]); err != nil || st.IsDir() {
		fail(w, http.StatusBadRequest, "Programm aus dem Startbefehl nicht gefunden: "+l.Argv[0])
		return
	}
	b, _ := json.Marshal(l)
	err = errors.Join(os.MkdirAll(a.logDir(id), 0o700), os.WriteFile(a.launchFile(id), b, 0o600))
	if err == nil {
		err = a.runner.Start(id, a.launchFile(id), req.MemoryMB)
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
	_ = os.Remove(a.desired(id))
	if err := a.runner.Stop(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, a.status(id))
}

func (a *Agent) delete(w http.ResponseWriter, _ *http.Request, id int64) {
	if a.busy(id) {
		fail(w, http.StatusConflict, "Während der Installation kann nicht gelöscht werden")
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
	a.mu.Lock()
	delete(a.jobs, id)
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
