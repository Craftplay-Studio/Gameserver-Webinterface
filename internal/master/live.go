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
	mu   sync.Mutex
	at   time.Time
	st   map[int64]proto.ServerStatus
	up   map[int64]bool
	size int // slaves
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
	gb := func(mb int) string {
		return strings.Replace(strings.TrimSuffix(strconv.FormatFloat(float64(mb)/1024, 'f', 1, 64), ".0"), ".", ",", 1)
	}
	if r.Status.MemMB > 0 {
		return "RAM " + strings.Replace(strconv.FormatFloat(float64(r.Status.MemMB)/1024, 'f', 1, 64), ".", ",", 1) + " von " + gb(r.RAMMB) + " GB"
	}
	return gb(r.RAMMB) + " GB RAM"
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
}

func liveOf(v serverRow) liveServer {
	x := liveServer{ID: v.ID, Kind: v.Kind(), Text: stateText(v.Status), Class: stateClass(v.Status), Left: v.Left(), Right: v.Right(),
		Percent: v.Percent(), Count: v.PlayersText()}
	if v.Running() {
		x.Players = v.Status.Players
		if v.Status.Slots > 0 {
			x.Full = min(100, v.Status.Players*100/v.Status.Slots)
		}
	}
	return x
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
	}{headline(rows), make([]liveServer, 0, len(rows))}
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
	answer := func(msg string, err error) {
		if r.Header.Get("Accept") != "application/json" {
			w.redirect(rw, r, s, base, msg, err)
			return
		}
		text := ""
		if err != nil {
			text = err.Error()
		}
		rw.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(rw).Encode(map[string]string{"error": text})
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
	w.live.mu.Lock()
	w.live.st = nil // the page asks right away
	w.live.mu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	if len(failed) > 0 {
		answer("", errors.New(strings.Join(failed, "\n")))
		return
	}
	answer("Erledigt.", nil)
}
