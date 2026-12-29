package master

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

var scheduleNames = map[string]string{"backup": "Backup", "restart": "Neustart", "update": "Update (mit Backup)", "mods": "Mods aktualisieren"}

var weekdays = []string{"Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"}

type scheduleView struct {
	ID       int64
	Server   int64
	Action   string
	Minute   int // of the day
	Days     int // bit 0 = Monday
	Keep     int
	LastDay  string
	Result   string
	Warn     bool // the players are told before
	Name     string
	Time     string
	DaysText string
}

func scheduleActions(v serverRow) []option {
	var out []option
	for _, a := range []struct {
		id string
		ok bool
	}{{"backup", v.Perm.Backups}, {"restart", v.Perm.Start}, {"update", v.Perm.Update},
		{"mods", v.Perm.Mods && v.Game.Mods != "" && v.Game.ModsBySlave()}} {
		if a.ok {
			out = append(out, option{Value: a.id, Label: scheduleNames[a.id]})
		}
	}
	return out
}

func may(action string, v serverRow) bool {
	for _, a := range scheduleActions(v) {
		if a.Value == action {
			return true
		}
	}
	return false
}

func (s *Store) schedules(where string, args ...any) ([]scheduleView, error) {
	rows, err := s.db.Query("SELECT id,server_id,action,minute,days,keep,last_day,last_result,warn FROM schedules "+where+" ORDER BY minute,id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scheduleView
	for rows.Next() {
		var v scheduleView
		if err := rows.Scan(&v.ID, &v.Server, &v.Action, &v.Minute, &v.Days, &v.Keep, &v.LastDay, &v.Result, &v.Warn); err != nil {
			return nil, err
		}
		v.Name, v.Time = scheduleNames[v.Action], fmt.Sprintf("%02d:%02d", v.Minute/60, v.Minute%60)
		var days []string
		for i, d := range weekdays {
			if v.Days&(1<<i) != 0 {
				days = append(days, d)
			}
		}
		v.DaysText = strings.Join(days, " ")
		if v.Days == 127 {
			v.DaysText = "täglich"
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (w *Web) schedules(v serverRow) ([]scheduleView, error) {
	return w.store.schedules("WHERE server_id=?", v.ID)
}

func (w *Web) addSchedule(r *http.Request, v serverRow) error {
	action := r.PostFormValue("action")
	if !may(action, v) {
		return errors.New("Dafür fehlt das Recht.")
	}
	at, err := time.Parse("15:04", r.PostFormValue("time"))
	if err != nil {
		return errors.New("Bitte eine Uhrzeit angeben.")
	}
	days := 0
	for i := range weekdays {
		if r.PostFormValue("day"+strconv.Itoa(i)) != "" {
			days |= 1 << i
		}
	}
	if days == 0 {
		return errors.New("Bitte mindestens einen Wochentag wählen.")
	}
	keep := 0
	if action == "backup" {
		if keep, err = strconv.Atoi(r.PostFormValue("keep")); err != nil || keep < 1 || keep > 100 {
			return errors.New("Bitte 1 bis 100 Backups zum Behalten angeben.")
		}
	}
	if have, err := w.schedules(v); err != nil || len(have) >= 20 {
		return errors.Join(errors.New("Mehr als 20 Einträge sind nicht möglich."), err)
	}
	// An entry for an earlier time starts tomorrow, not right away.
	now := time.Now()
	last := ""
	if minute := at.Hour()*60 + at.Minute(); minute <= now.Hour()*60+now.Minute() {
		last = now.Format(time.DateOnly)
	}
	warn := r.PostFormValue("warn") != "" && v.Game.Crowd().Say != ""
	_, err = w.store.db.Exec("INSERT INTO schedules(server_id,action,minute,days,keep,last_day,warn) VALUES(?,?,?,?,?,?,?)",
		v.ID, action, at.Hour()*60+at.Minute(), days, keep, last, warn)
	return err
}

func (w *Web) deleteSchedule(r *http.Request, v serverRow) error {
	id, _ := strconv.ParseInt(r.PostFormValue("entry"), 10, 64)
	list, err := w.schedules(v)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.ID == id && may(s.Action, v) {
			_, err := w.store.db.Exec("DELETE FROM schedules WHERE id=?", id)
			return err
		}
	}
	return errors.New("Diesen Eintrag kannst du nicht entfernen.")
}

// backup asks the slave for a backup, with the second location if one is set.
func (w *Web) backup(v serverRow, auto bool, keep int) error {
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/backups",
		proto.BackupRequest{Auto: auto, Keep: keep, Offsite: w.offsite()}, nil)
}

func (w *Web) runScheduled(s scheduleView) error {
	rows, _, _, err := w.rows(&session{area: areaAdmin}, s.Server)
	if err != nil || len(rows) != 1 {
		return errors.Join(errors.New("Server nicht gefunden"), err)
	}
	v := rows[0]
	switch {
	case v.Status.State == stateUnknown:
		return fmt.Errorf("Slave %s ist nicht erreichbar", v.Slave.Name)
	case v.Working():
		return errors.New("es lief gerade eine andere Aufgabe")
	}
	// Tasks restart the server with the current settings.
	_ = slaveCall(v.Slave, 10*time.Second, "PUT", apiPath(v)+"/launch", w.startRequest(v), nil)
	switch s.Action {
	case "backup":
		return w.backup(v, true, s.Keep)
	case "update":
		return w.install(v, true, true, "")
	case "mods":
		ids, err := w.modsToUpdate(v, false)
		if err != nil || len(ids) == 0 {
			return err // nothing new, so the server keeps running
		}
		return w.loadMods(v, ids, "")
	case "restart":
		if !v.Running() {
			return nil // a stopped server stays stopped
		}
		if err := slaveCall(v.Slave, 2*time.Minute, "POST", apiPath(v)+"/stop", nil, nil); err != nil {
			return err
		}
		return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/start", w.startRequest(v), nil)
	}
	return errors.New("unbekannte Aktion")
}

// runSchedules starts what is due at now. An entry that was missed, because the
// master was down, is not made up after an hour.
func (w *Web) runSchedules(now time.Time) {
	all, err := w.store.schedules("")
	if err != nil {
		log.Print(err)
		return
	}
	today, minute := now.Format(time.DateOnly), now.Hour()*60+now.Minute()
	for _, s := range all {
		if s.Days&(1<<((int(now.Weekday())+6)%7)) == 0 || s.LastDay == today || minute < s.Minute || minute > s.Minute+60 {
			continue
		}
		if _, err := w.store.db.Exec("UPDATE schedules SET last_day=?,last_result='läuft' WHERE id=?", today, s.ID); err != nil {
			log.Print(err)
			continue
		}
		go func() {
			result := "gestartet " + time.Now().Format("02.01. 15:04")
			if err := w.runScheduled(s); err != nil {
				result = "fehlgeschlagen: " + err.Error()
				w.notify(fmt.Sprintf("⚠️ Zeitplan „%s“ für Server %d ist fehlgeschlagen: %v", s.Name, s.Server, err))
			}
			_, _ = w.store.db.Exec("UPDATE schedules SET last_result=? WHERE id=?", result, s.ID)
			w.store.Audit("Zeitplan", fmt.Sprintf("Server %d: %s %s", s.Server, s.Name, result))
		}()
	}
}

// background runs the schedules and watches the servers.
func (w *Web) background() {
	tick := time.NewTicker(20 * time.Second)
	for n := 0; ; n++ {
		now := <-tick.C
		w.runSchedules(now)
		w.warnSchedules(now)
		w.runRestarts(now)
		if n%3 == 0 {
			w.watch()
		}
	}
}
