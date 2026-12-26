package master

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

var errMoving = errors.New("Der Server zieht gerade um, bitte warten.")

// moveState knows the move that runs and how the last ones failed. There is
// one move at a time.
type moveState struct {
	mu     sync.Mutex
	server int64 // 0 = none
	step   string
	pct    int
	failed map[int64]string
}

func (m *moveState) begin(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.server != 0 {
		return errors.New("Es zieht schon ein Server um, bitte warten.")
	}
	m.server, m.step, m.pct = id, "Umzug wird vorbereitet", 0
	delete(m.failed, id)
	return nil
}

func (m *moveState) say(step string, pct int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.step, m.pct = step, pct
}

func (m *moveState) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.server = 0
}

// note keeps a message for the page of a server, "" removes it.
func (m *moveState) note(id int64, msg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failed == nil {
		m.failed = map[int64]string{}
	}
	m.failed[id] = msg
}

func (m *moveState) active(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.server == id
}

// show puts a move into the status that the slave reports.
func (m *moveState) show(s *proto.ServerStatus, id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.server == id {
		s.State, s.Message, s.Progress = proto.StateBusy, m.step, m.pct
	} else if msg := m.failed[id]; msg != "" && s.Message == "" {
		s.Message, s.Failed = msg, true
	}
}

// startMove checks everything that can be checked and moves in the background.
func (w *Web) startMove(r *http.Request, v serverRow, who string) error {
	id, _ := strconv.ParseInt(r.PostFormValue("slave"), 10, 64)
	switch {
	case v.Status.State == stateUnknown:
		return fmt.Errorf("Slave %s ist nicht erreichbar.", v.Slave.Name)
	case v.Working():
		return errors.New("Für diesen Server läuft gerade eine Aufgabe, bitte warten.")
	case v.ClusterID != 0:
		return errors.New("Der Server gehört zu einem Cluster, und der liegt auf diesem Slave. Nimm ihn zuerst aus dem Cluster.")
	case v.Status.State == proto.StateMissing:
		return errors.New("Der Server ist noch nicht installiert.")
	}
	to, err := w.moveTarget(id, v)
	if err != nil {
		return err
	}
	ports, err := w.movePorts(r.PostFormValue, v, to)
	if err != nil {
		return err
	}
	if err := w.moves.begin(v.ID); err != nil {
		return err
	}
	get := func(k string) string { return strconv.Itoa(ports[k[len("port_"):]]) }
	withBackups := r.PostFormValue("backups") != ""
	go func() {
		err := w.move(v, to, get, withBackups)
		if err != nil {
			w.moves.note(v.ID, err.Error())
		}
		w.moves.end()
		result := fmt.Sprintf("Server %d ist auf %s umgezogen", v.ID, to.Name)
		if err != nil {
			result = fmt.Sprintf("Umzug von Server %d auf %s: %v", v.ID, to.Name, err)
			log.Print(result)
			w.notify("⚠️ " + result)
		} else {
			w.notify("🚚 " + result + ". Neue Adresse: " + to.Host + ":" + strconv.Itoa(ports["PORT"]))
		}
		w.store.Audit(who, result)
	}()
	return nil
}

func (w *Web) moveTarget(id int64, v serverRow) (Slave, error) {
	to, err := w.store.Slave(id)
	if err != nil || id == v.SlaveID {
		return to, errors.New("Bitte einen anderen Slave wählen.")
	}
	used, err := w.store.UsedRAM(id)
	if err == nil && used+v.RAMMB > to.MaxMB {
		err = fmt.Errorf("Auf %s sind nur noch %d GB frei, der Server braucht %d GB.", to.Name, max(0, to.MaxMB-used)/1024, v.RAMMB/1024)
	}
	return to, err
}

func (w *Web) movePorts(get func(string) string, v serverRow, to Slave) (map[string]int, error) {
	servers, err := w.store.Servers()
	if err != nil {
		return nil, err
	}
	return choosePorts(get, v.Game, to, portsTaken(servers, to.ID))
}

// meter counts what passes through and reports the share of total.
type meter struct {
	io.Reader
	n, total int64
	report   func(int)
	err      error
}

func (m *meter) Read(p []byte) (int, error) {
	n, err := m.Reader.Read(p)
	m.n += int64(n)
	if m.total > 0 {
		m.report(int(min(m.n*100/m.total, 100)))
	}
	if err != nil && err != io.EOF {
		m.err = err
	}
	return n, err
}

// idleLimit is long, because the new slave checks a large backup at the end.
const idleLimit = time.Hour

// transfer reads from one slave and writes to another. Nothing is stored here.
func transfer(from Slave, get string, to Slave, put string, report func(int)) error {
	ctx, cancel := context.WithCancel(context.Background()) // may take hours
	defer cancel()
	in, err := open(ctx, from, "GET", get, nil, nil)
	if err != nil {
		return err
	}
	defer in.Body.Close()
	// A side that hangs must not block all moves for ever.
	idle := time.AfterFunc(idleLimit, cancel)
	defer idle.Stop()
	body := &meter{Reader: in.Body, total: in.ContentLength, report: report}
	out, err := open(ctx, to, "PUT", put, rawBody{alive{body, idle}}, nil)
	if body.err != nil {
		return fmt.Errorf("Slave %s hat die Übertragung abgebrochen", from.Name)
	}
	if err != nil {
		return err
	}
	return out.Body.Close()
}

// alive puts off a timer while data flows.
type alive struct {
	io.Reader
	timer *time.Timer
}

func (a alive) Read(p []byte) (int, error) {
	n, err := a.Reader.Read(p)
	a.timer.Reset(idleLimit)
	return n, err
}

// move copies a server, switches over and deletes the old copy. Until the
// switch, every failure leaves the server where it was.
func (w *Web) move(v serverRow, to Slave, ports func(string) string, withBackups bool) (err error) {
	from, path := v.Slave, apiPath(v)
	var backups []proto.Backup
	if withBackups { // the server still runs meanwhile
		if err := slaveCall(from, time.Minute, "GET", path+"/backups", nil, &backups); err != nil {
			return err
		}
		for i, b := range backups {
			step := fmt.Sprintf("Backup %d von %d wird kopiert", i+1, len(backups))
			w.moves.say(step, 0)
			p := path + "/backups/" + url.PathEscape(b.Name)
			if err := transfer(from, p, to, p+"/content", func(pct int) { w.moves.say(step, pct) }); err != nil {
				return fmt.Errorf("Die Backups ließen sich nicht kopieren: %w", err)
			}
		}
	}

	running, arrived := v.Running(), false
	defer func() {
		if err == nil {
			return
		}
		if arrived { // the folder did not exist before
			_ = slaveCall(to, 5*time.Minute, "DELETE", path, nil, nil)
		}
		_ = slaveCall(to, 5*time.Minute, "DELETE", path+"/move", nil, nil)
		err = fmt.Errorf("Der Umzug ist fehlgeschlagen, der Server bleibt auf %s: %w", from.Name, err)
		if running {
			if serr := slaveCall(from, 30*time.Second, "POST", path+"/start", w.startRequest(v), nil); serr != nil {
				err = fmt.Errorf("%w. Er ließ sich dort nicht wieder starten: %v", err, serr)
			}
		}
	}()
	if running {
		w.moves.say("Der Server wird gestoppt", 0)
		if err := slaveCall(from, 2*time.Minute, "POST", path+"/stop", nil, nil); err != nil {
			return err
		}
	}
	var info proto.Move
	if err := slaveCall(from, 5*time.Minute, "GET", path+"/move", nil, &info); err != nil {
		return err
	}
	info.Wine = v.Game.Wine
	step := "Serverdateien werden kopiert"
	w.moves.say(step, 0)
	stop := w.followMove(from, v.ID, step)
	err = transfer(from, path+"/move/content", to, path+"/move/content?size="+strconv.FormatInt(info.Size, 10), func(int) {})
	stop()
	if err != nil {
		return err
	}
	arrived = true
	w.moves.say("Der Server wird auf "+to.Name+" eingerichtet", 100)
	if err := slaveCall(to, 30*time.Minute, "POST", path+"/move", info, nil); err != nil {
		return err
	}

	// Another server may have taken the place in the meantime.
	w.create.Lock()
	newPorts, err := w.movePorts(ports, v, to)
	if err == nil {
		_, err = w.moveTarget(to.ID, v)
	}
	if err == nil {
		err = w.store.MoveServer(v.ID, to.ID, newPorts)
	}
	w.create.Unlock()
	if err != nil {
		return err
	}

	// The server lives on the new slave now; what fails here is only reported.
	v.Slave, v.SlaveID, v.Ports = to, to.ID, newPorts
	w.moves.say("Der alte Stand wird entfernt", 100)
	var late []error
	if e := slaveCall(from, 10*time.Minute, "DELETE", path, nil, nil); e != nil {
		late = append(late, fmt.Errorf("der alte Ordner auf %s ließ sich nicht löschen: %w", from.Name, e))
	}
	for _, b := range backups {
		if e := slaveCall(from, time.Minute, "DELETE", path+"/backups/"+url.PathEscape(b.Name), nil, nil); e != nil {
			late = append(late, fmt.Errorf("das alte Backup %s ließ sich nicht löschen: %w", b.Name, e))
		}
	}
	if running {
		w.moves.say("Der Server wird gestartet", 100)
		if e := slaveCall(to, time.Minute, "POST", path+"/start", w.startRequest(v), nil); e != nil {
			late = append(late, fmt.Errorf("der Start auf %s ist fehlgeschlagen: %w", to.Name, e))
		}
	}
	if len(late) > 0 {
		w.moves.note(v.ID, "Der Server ist umgezogen, aber "+errors.Join(late...).Error())
	}
	return nil
}

// followMove shows the progress that the old slave reports.
func (w *Web) followMove(from Slave, id int64, step string) (stop func()) {
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			var list []proto.ServerStatus
			if slaveCall(from, 3*time.Second, "GET", "/v1/servers", nil, &list) != nil {
				continue
			}
			for _, s := range list {
				if s.ID == id && s.State == proto.StateBusy {
					w.moves.say(step, s.Progress)
				}
			}
		}
	}()
	return func() { close(done); <-ended }
}

// serverUsage feeds the charts.
func (w *Web) serverUsage(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	resp, err := open(r.Context(), v.Slave, "GET", fmt.Sprintf("%s/usage?hours=%d", apiPath(v), hours), nil, nil)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	rw.Header().Set("Content-Type", "application/json")
	_, _ = io.Copy(rw, io.LimitReader(resp.Body, 1<<20))
}
