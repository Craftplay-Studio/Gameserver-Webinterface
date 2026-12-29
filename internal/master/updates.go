package master

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

const (
	checkEvery  = 6 * time.Hour
	slaveUpdate = 3 * time.Minute // how long a slave may be away for an update
	updateBegin = 5 * time.Second // until a slave surely reports its update
	updateFresh = 5 * time.Minute // how long the result is news
)

// updates knows the installed and the newest version.
type updates struct {
	version string
	place   release.Place
	token   func() string

	mu      sync.Mutex
	latest  *release.Release
	err     string
	checked time.Time
	asked   map[int64]time.Time // when slaves were last known to be updating
}

func (u *updates) check(token string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := release.Latest(ctx, token)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.checked, u.err = time.Now(), ""
	if err != nil {
		u.err = err.Error()
		if errors.Is(err, release.ErrNone) {
			u.latest = nil
		}
		return err
	}
	u.latest = r
	return nil
}

func (u *updates) watch() {
	for {
		_ = u.check(u.token())
		time.Sleep(checkEvery)
	}
}

// newest is the newest version, "" if it is unknown.
func (u *updates) newest() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.latest == nil {
		return ""
	}
	return u.latest.Version
}

func (u *updates) masterOld() bool { return release.Newer(u.newest(), u.version) }

func (u *updates) running() bool {
	s := u.place.State()
	return s != nil && s.Running
}

// slaveBusy reports whether a slave is updating. While it restarts it cannot
// be reached.
func (u *updates) slaveBusy(id int64, up bool, s *proto.Update) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	at := u.asked[id]
	switch {
	case !up:
		return time.Since(at) < slaveUpdate
	case s != nil && s.Running:
		u.note(id)
		return true
	case time.Since(at) < updateBegin:
		return true
	}
	delete(u.asked, id)
	return false
}

func (u *updates) note(id int64) {
	if u.asked == nil {
		u.asked = map[int64]time.Time{}
	}
	u.asked[id] = time.Now()
}

// justDone reports whether an update to the version that runs now ended a
// moment ago.
func justDone(s *proto.Update, version string) bool {
	return s != nil && !s.Running && s.Error == "" && s.Version == version && time.Since(time.Unix(s.Time, 0)).Abs() < updateFresh
}

func (w *Web) updatesPage(rw http.ResponseWriter, _ *http.Request, s *session) {
	u := &w.updates
	state := u.place.State()
	if state != nil && state.Version != "" && !release.Newer(state.Version, u.version) {
		state.Error = "" // installed by hand since then
	}
	u.mu.Lock()
	d := map[string]any{"Version": u.version, "Latest": u.latest, "Err": u.err, "Checked": u.checked, "State": state,
		"Busy": state != nil && state.Running, "Done": justDone(state, u.version), "Possible": u.place.Possible(), "Token": u.token() != "",
		"New": u.latest != nil && release.Newer(u.latest.Version, u.version)}
	u.mu.Unlock()
	w.render(rw, s, "updates", page{Title: "Updates", Active: "updates", D: d})
}

// updateState tells the page when to load again.
func (w *Web) updateState(rw http.ResponseWriter, _ *http.Request, _ *session) {
	out := map[string]any{"busy": true}
	if !w.updates.running() {
		rows, err := w.slaveRows(true)
		if err != nil {
			fatal(rw, err)
			return
		}
		v := w.slaveVersions(rows)
		out["busy"], out["online"] = v["Busy"], v["Online"]
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(out)
}

func (w *Web) checkUpdate(rw http.ResponseWriter, r *http.Request, s *session) {
	err := w.updates.check(w.updates.token())
	msg := "Du hast die neueste Version."
	if w.updates.masterOld() {
		msg = "Es gibt eine neue Version: " + w.updates.newest()
	}
	w.redirect(rw, r, s, "/admin/updates", msg, err)
}

func (w *Web) saveUpdateToken(rw http.ResponseWriter, r *http.Request, s *session) {
	msg := "Gespeichert. Der Master sieht jetzt alle 6 Stunden nach neuen Versionen."
	err := func() error {
		token := strings.TrimSpace(r.PostFormValue("token"))
		if r.PostFormValue("off") != "" {
			token, msg = "", "Der Zugriffsschlüssel ist gelöscht."
		} else if token == "" || len(token) > 400 || strings.ContainsAny(token, " \r\n") {
			return errors.New("Bitte den Zugriffsschlüssel von GitHub einfügen.")
		} else if err := w.updates.check(token); errors.Is(err, release.ErrNone) {
			msg = "Gespeichert. Der Zugang funktioniert, auf GitHub gibt es aber noch kein Release."
		} else if err != nil {
			return errors.New("Nicht gespeichert: " + err.Error())
		}
		return w.store.SetSetting("github", w.store.Seal(token))
	}()
	if err == nil {
		w.store.Audit(s.who(), "Zugang zu GitHub geändert")
	}
	w.redirect(rw, r, s, "/admin/updates", msg, err)
}

func (w *Web) updateMaster(rw http.ResponseWriter, r *http.Request, s *session) {
	err := func() error {
		if !w.updates.masterOld() {
			return errors.New("Du hast schon die neueste Version.")
		}
		w.moves.mu.Lock()
		moving := w.moves.server != 0
		w.moves.mu.Unlock()
		if moving {
			return errors.New("Es zieht gerade ein Server um. Bitte warte, bis er fertig ist.")
		}
		return w.updates.place.Start(w.updates.token())
	}()
	if err == nil {
		w.store.Audit(s.who(), "Update des Masters auf Version "+w.updates.newest()+" gestartet")
	}
	w.redirect(rw, r, s, "/admin/updates", "", err)
}

type versionRow struct {
	slaveRow
	New       string // newer version for this slave
	Failed    string
	Busy      bool
	Done      bool
	CanUpdate bool
	Manual    bool
}

func (w *Web) slaveVersions(rows []slaveRow) map[string]any {
	u := &w.updates
	latest, old, busy := u.newest(), u.masterOld(), false
	out := make([]versionRow, len(rows))
	online := "" // the page loads again when this changes
	for i, r := range rows {
		v := versionRow{slaveRow: r, Busy: u.slaveBusy(r.ID, r.Up, r.Info.Update), Done: r.Up && justDone(r.Info.Update, r.Info.Version)}
		online += fmt.Sprintf("%d %t %t %s,", r.ID, r.Up, v.Busy, r.Info.Version)
		busy = busy || v.Busy
		if r.Up && release.Newer(latest, r.Info.Version) {
			v.New = latest
			v.Manual = !r.Info.SelfUpdate
			v.CanUpdate = r.Info.SelfUpdate && !old && !v.Busy
			if r.Info.Update != nil {
				v.Failed = r.Info.Update.Error
			}
		}
		out[i] = v
	}
	return map[string]any{"Rows": out, "New": latest, "MasterOld": old, "Busy": busy, "Online": online}
}

func (w *Web) updateSlave(rw http.ResponseWriter, r *http.Request, s *session) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sl, err := w.store.Slave(id)
	if err != nil {
		http.NotFound(rw, r)
		return
	}
	u := &w.updates
	switch {
	case u.newest() == "":
		err = errors.New("Auf GitHub ist noch keine neue Version bekannt.")
	case u.masterOld():
		err = errors.New("Bitte zuerst den Master aktualisieren.")
	default:
		err = slaveCall(sl, 15*time.Second, "POST", "/v1/update", proto.UpdateRequest{Token: u.token()}, nil)
	}
	if err == nil {
		u.mu.Lock()
		u.note(id)
		u.mu.Unlock()
		w.store.Audit(s.who(), "Update von Slave "+sl.Name+" auf Version "+u.newest()+" gestartet")
	}
	w.redirect(rw, r, s, "/admin/slaves", "", err)
}
