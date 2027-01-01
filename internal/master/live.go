package master

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// liveCache answers many open pages with one question to the slaves.
type liveCache struct {
	mu     sync.Mutex
	loadMu sync.Mutex
	at     time.Time
	st     map[int64]proto.ServerStatus
	up     map[int64]bool
	size   int // slaves

	loads  map[int64]proto.Info // only filled for administrators
	loadAt time.Time
}

func (c *liveCache) forget() {
	c.mu.Lock()
	c.st = nil
	c.mu.Unlock()
}

// slaveLoads asks all slaves how busy they are.
func (w *Web) slaveLoads(slaves []Slave) map[int64]proto.Info {
	c := &w.live
	c.loadMu.Lock()
	defer c.loadMu.Unlock()
	if time.Since(c.loadAt) < 3*time.Second {
		return c.loads
	}
	out := map[int64]proto.Info{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, sl := range slaves {
		wg.Go(func() {
			var i proto.Info
			if slaveCall(sl, 4*time.Second, "GET", "/v1/info", nil, &i) == nil {
				mu.Lock()
				out[sl.ID] = i
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	c.loads, c.loadAt = out, time.Now()
	return out
}

type loadBar struct {
	Key     string `json:"key"`
	Label   string `json:"-"`
	Text    string `json:"text"`
	Percent int    `json:"percent"`
	Hot     bool   `json:"hot"`
}

type slaveLoad struct {
	ID   int64     `json:"id"`
	Up   bool      `json:"up"`
	Bars []loadBar `json:"bars"`
}

// comma writes GB with one digit behind the comma.
func comma(mb int) string {
	return strings.Replace(strconv.FormatFloat(float64(mb)/1024, 'f', 1, 64), ".", ",", 1)
}

func share(a, b int) int {
	if b <= 0 {
		return 0
	}
	return min(100, a*100/b)
}

// Load describes a slave for the administrator.
func (r slaveRow) Load() slaveLoad {
	i, unknown := r.Info, "–"
	if r.Up {
		unknown = "erst nach dem Update des Slaves"
	}
	cpu, mem, disk := loadBar{"cpu", "Prozessor", unknown, 0, false}, loadBar{"mem", "Arbeitsspeicher", unknown, 0, false}, loadBar{"disk", "Festplatte", unknown, 0, false}
	if r.Up && i.MemUsedMB > 0 { // older slaves do not measure
		cpu.Percent, cpu.Text = min(100, i.CPU), fmt.Sprintf("%d %% von %d Kernen", i.CPU, i.CPUs)
		mem.Percent, mem.Text = share(i.MemUsedMB, i.MemTotalMB), comma(i.MemUsedMB)+" von "+comma(i.MemTotalMB)+" GB belegt"
		disk.Percent, disk.Text = share(i.DiskUsedGB, i.DiskUsedGB+i.DiskFreeGB), fmt.Sprintf("%d GB belegt, %d GB frei", i.DiskUsedGB, i.DiskFreeGB)
	}
	for _, b := range []*loadBar{&cpu, &mem, &disk} {
		b.Hot = b.Percent >= 90
	}
	given := loadBar{"given", "RAM zugewiesen", fmt.Sprintf("laufend %d GB, gesamt %d GB", r.RunningMB/1024, r.UsedMB/1024), share(r.RunningMB, r.MaxMB), r.RunningMB > r.MaxMB}
	return slaveLoad{r.ID, r.Up, []loadBar{cpu, mem, disk, given}}
}

// ramNote warns when the running servers of a slave may together use more
// memory than there is for them.
func (w *Web) ramNote(id int64) string {
	rows, err := w.slaveRows(false)
	if err != nil {
		return ""
	}
	st, _, err := w.liveStatuses(0)
	if err != nil {
		return ""
	}
	servers, _ := w.store.Servers()
	for _, r := range rows {
		if r.ID != id {
			continue
		}
		if r.count(servers, st); r.RunningMB > r.MaxMB {
			return fmt.Sprintf("Achtung: Die laufenden Server auf %s dürfen zusammen %d GB Arbeitsspeicher nutzen, vorgesehen sind %d GB. Wird er knapp, kann das System Server beenden.", r.Name, r.RunningMB/1024, r.MaxMB/1024)
		}
	}
	return ""
}

func (r *slaveRow) count(servers []Server, st map[int64]proto.ServerStatus) {
	r.RunningMB = 0
	for _, v := range servers {
		if v.SlaveID == r.ID && st[v.ID].State == proto.StateRunning {
			r.RunningMB += v.RAMMB
		}
	}
}

// CPUText and MemText are for the page of a server.
func (r serverRow) CPUText() string {
	if r.Status.CPU == nil {
		return "–"
	}
	return strconv.Itoa(*r.Status.CPU) + " %"
}

func (r serverRow) MemText() string {
	if r.Status.MemMB == 0 {
		return "– von " + strings.TrimSuffix(comma(r.RAMMB), ",0") + " GB"
	}
	return comma(r.Status.MemMB) + " von " + strings.TrimSuffix(comma(r.RAMMB), ",0") + " GB"
}

func (w *Web) liveStatuses(maxAge time.Duration) (map[int64]proto.ServerStatus, map[int64]bool, error) {
	c := &w.live
	c.mu.Lock()
	defer c.mu.Unlock()
	slaves, err := w.store.Slaves()
	if err != nil {
		return nil, nil, err
	}
	if c.st == nil || time.Since(c.at) > maxAge || c.size != len(slaves) {
		c.st, c.up = w.statuses(slaves)
		c.at, c.size = time.Now(), len(slaves)
	}
	return c.st, c.up, nil
}

// StateText and StateClass are the label of a server's state. The script of the
// overview shows the same.
func (r serverRow) StateText() string { return stateText(r.Status) }

func stateText(s proto.ServerStatus) string {
	switch s.State {
	case proto.StateRunning:
		return "Läuft"
	case proto.StateStopped:
		return "Gestoppt"
	case proto.StateInstalling:
		return fmt.Sprintf("Installation %d %%", s.Progress)
	case proto.StateBusy:
		return fmt.Sprintf("Beschäftigt %d %%", s.Progress)
	case proto.StateError:
		return "Fehler"
	case proto.StateMissing:
		return "Nicht installiert"
	}
	return "Slave nicht erreichbar"
}

func stateClass(s proto.ServerStatus) string {
	switch s.State {
	case proto.StateRunning:
		return "ok"
	case proto.StateStopped:
		return ""
	case proto.StateError, proto.StateMissing:
		return "bad"
	}
	return "w"
}

// Kind sorts the states for the filter and the buttons of a card.
func (r serverRow) Kind() string {
	switch r.Status.State {
	case proto.StateRunning, proto.StateStopped, proto.StateError:
		return r.Status.State
	case proto.StateMissing:
		return "missing"
	case stateUnknown:
		return "away"
	}
	return "busy"
}

// Left and Right are the two texts of a card, Percent is its bar.
func (r serverRow) Left() string {
	if r.Running() {
		return r.PlayersText() + " Spieler"
	}
	return r.Address()
}

func (r serverRow) Right() string {
	if r.Status.MemMB == 0 {
		return strings.TrimSuffix(comma(r.RAMMB), ",0") + " GB RAM"
	}
	cpu := ""
	if r.Status.CPU != nil {
		cpu = "CPU " + r.CPUText() + " · "
	}
	return cpu + r.MemText()
}

func (r serverRow) Percent() int {
	if r.Status.Progress > 0 {
		return r.Status.Progress
	}
	return min(100, r.Status.MemMB*100/max(1, r.RAMMB))
}

type liveServer struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Class   string `json:"class"`
	Left    string `json:"left"`
	Right   string `json:"right"`
	Percent int    `json:"percent"`
	Players int    `json:"players"`
	Full    int    `json:"full"` // percent of the slots
	Count   string `json:"count"`
	CPU     string `json:"cpu"`
	Mem     string `json:"mem"`
}

func liveOf(v serverRow) liveServer {
	x := liveServer{ID: v.ID, Kind: v.Kind(), Text: stateText(v.Status), Class: stateClass(v.Status), Left: v.Left(), Right: v.Right(),
		Percent: v.Percent(), Count: v.PlayersText(), CPU: v.CPUText(), Mem: v.MemText()}
	if v.Running() {
		x.Players = v.Status.Players
		if v.Status.Slots > 0 {
			x.Full = min(100, v.Status.Players*100/v.Status.Slots)
		}
	}
	return x
}

// loadedSlaves are all slaves with what they are doing. rows are all servers.
func (w *Web) loadedSlaves(rows []serverRow) ([]slaveRow, error) {
	slaves, err := w.slaveRows(false)
	if err != nil {
		return nil, err
	}
	list := make([]Slave, len(slaves))
	for i := range slaves {
		list[i] = slaves[i].Slave
	}
	loads := w.slaveLoads(list)
	for i := range slaves {
		sl := &slaves[i]
		sl.Info, sl.Up = loads[sl.ID]
		for _, v := range rows {
			if v.SlaveID == sl.ID && v.Running() {
				sl.RunningMB += v.RAMMB
			}
		}
	}
	return slaves, nil
}

// liveState is polled by the overview and by the page of a server (?id=).
func (w *Web) liveState(rw http.ResponseWriter, r *http.Request, s *session) {
	only, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	rows, _, _, err := w.rowsWith(s, only, func([]Slave) (map[int64]proto.ServerStatus, map[int64]bool, error) {
		return w.liveStatuses(3 * time.Second)
	})
	if err != nil {
		http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	out := struct {
		Headline string       `json:"headline"`
		Servers  []liveServer `json:"servers"`
		Slaves   []slaveLoad  `json:"slaves,omitempty"`
	}{Headline: headline(rows), Servers: make([]liveServer, 0, len(rows))}
	if s.area == areaAdmin && only == 0 {
		slaves, err := w.loadedSlaves(rows)
		if err != nil {
			http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
			return
		}
		for _, sl := range slaves {
			out.Slaves = append(out.Slaves, sl.Load())
		}
	}
	for _, v := range rows {
		out.Servers = append(out.Servers, liveOf(v))
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(out)
}

// power starts, stops or restarts a server.
func (w *Web) power(v serverRow, action string) error {
	if action == "stop" || action == "restart" {
		if err := slaveCall(v.Slave, 2*time.Minute, "POST", apiPath(v)+"/stop", nil, nil); err != nil || action == "stop" {
			return err
		}
	}
	w.moves.note(v.ID, "")
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/start", w.startRequest(v), nil)
}

// bulk does the same with several servers, from the overview. What takes longer
// goes on in the background, the page shows the state anyway.
func (w *Web) bulk(rw http.ResponseWriter, r *http.Request, s *session) {
	base := "/"
	if s.area == areaAdmin {
		base = "/admin"
	}
	note := ""
	answer := func(msg string, err error) {
		if s.app != nil {
			text := ""
			if err != nil {
				text = err.Error()
			}
			answerResult(rw, strings.TrimSpace(msg+" "+note), text)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			w.redirect(rw, r, s, base, strings.TrimSpace(msg+" "+note), err)
			return
		}
		text := ""
		if err != nil {
			text = err.Error()
		}
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(map[string]string{"error": text, "note": note})
	}
	action := r.PostFormValue("do")
	if !slices.Contains([]string{"start", "stop", "restart"}, action) {
		answer("", errors.New("Unbekannte Aktion."))
		return
	}
	rows, _, _, err := w.rows(s, 0)
	if err != nil {
		answer("", errors.New("Interner Fehler"))
		return
	}
	var mu sync.Mutex
	var failed []string
	touched := map[int64]bool{} // slaves
	fail := func(v serverRow, err error) {
		mu.Lock()
		defer mu.Unlock()
		failed = append(failed, v.Name+": "+err.Error())
	}
	var wg sync.WaitGroup
	for _, v := range rows {
		if !slices.Contains(r.PostForm["id"], strconv.FormatInt(v.ID, 10)) {
			continue
		}
		switch {
		case !v.Perm.Start:
			fail(v, errors.New("Dafür fehlt das Recht."))
			continue
		case w.moves.active(v.ID):
			fail(v, errMoving)
			continue
		case v.Working() || v.Kind() == "missing" || v.Kind() == "away":
			fail(v, errors.New(v.StateText()))
			continue
		case action == "start" && v.Running() || action != "start" && !v.Running():
			continue // it is already, or was never on
		}
		touched[v.SlaveID] = true
		who := s.who()
		wg.Go(func() {
			if err := w.power(v, action); err != nil {
				fail(v, err)
				return
			}
			w.store.Audit(who, fmt.Sprintf("Server %d: %s", v.ID, action))
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
	}
	w.live.forget() // the page asks right away
	if action != "stop" {
		var notes []string
		for id := range touched {
			if n := w.ramNote(id); n != "" {
				notes = append(notes, n)
			}
		}
		slices.Sort(notes)
		note = strings.Join(notes, "\n")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(failed) > 0 {
		answer("", errors.New(strings.Join(failed, "\n")))
		return
	}
	answer("Erledigt.", nil)
}
