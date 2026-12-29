package master

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// --- who is online ---

type banRow struct {
	Player proto.Player
	At     int64
	By     string
}

type playersView struct {
	List    []proto.Player
	More    int // players the server does not name
	Crowd   games.Crowd
	Bans    []banRow
	Restart *plannedRestart
}

// Since says how long the player has been there.
func (playersView) Since(p proto.Player) string {
	switch m := p.Seconds / 60; {
	case p.Seconds == 0:
		return "–"
	case m < 60:
		return fmt.Sprintf("%d Min.", m)
	default:
		return fmt.Sprintf("%d Std. %d Min.", m/60, m%60)
	}
}

func (v playersView) Online() int { return len(v.List) + v.More }

// Times says whether the server tells how long somebody has been there.
func (v playersView) Times() bool {
	return slices.ContainsFunc(v.List, func(p proto.Player) bool { return p.Seconds > 0 })
}

// playerKey names a player in a form.
func playerKey(p proto.Player) string { return cmp.Or(p.Steam, p.ID, p.Name) }

func (w *Web) playerList(v serverRow) (list []proto.Player, more int, err error) {
	c := v.Game.Crowd()
	var quiet proto.PlayerList
	if c.List == "" || c.Quiet {
		if err := slaveCall(v.Slave, 6*time.Second, "GET", apiPath(v)+"/players", nil, &quiet); err != nil {
			return nil, 0, err
		}
		if c.List == "" || quiet.Online == len(quiet.Players) {
			return quiet.Players, max(0, quiet.Online-len(quiet.Players)), nil
		}
	}
	var answer proto.Log
	if err := slaveCall(v.Slave, 15*time.Second, "POST", apiPath(v)+"/ask", proto.Console{Line: c.List, RCON: w.rcon(v)}, &answer); err != nil {
		return nil, 0, err
	}
	list = c.Parse(answer.Lines)
	return list, max(0, quiet.Online-len(list)), nil
}

func (w *Web) playersPage(v serverRow) (d playersView, err error) {
	d.Crowd = v.Game.Crowd()
	d.Restart = w.store.plannedRestart(v.ID)
	if d.Bans, err = w.store.bans(v.ID); err != nil {
		return d, err
	}
	if v.Running() {
		d.List, d.More, err = w.playerList(v)
	}
	return d, err
}

// consoleLines sends commands one after the other.
func (w *Web) consoleLines(v serverRow, lines []string) error {
	rcon := w.rcon(v)
	for _, l := range lines {
		if err := slaveCall(v.Slave, 15*time.Second, "POST", apiPath(v)+"/command", proto.Console{Line: l, RCON: rcon}, nil); err != nil {
			return err
		}
	}
	return nil
}

// changePlayer kicks or bans somebody who is online, or takes back a ban.
func (w *Web) changePlayer(r *http.Request, v serverRow, by string) (string, error) {
	c := v.Game.Crowd()
	do, key := r.PostFormValue("do"), r.PostFormValue("player")
	command := map[string]string{"kick": c.Kick, "ban": c.Ban, "unban": c.Unban}[do]
	if command == "" {
		return "", errors.New("Das kann dieses Spiel nicht.")
	}
	if !v.Running() {
		return "", errors.New("Das geht nur, solange der Server läuft.")
	}
	// The player comes from the lists, not from the form.
	var p proto.Player
	found := false
	if do == "unban" {
		bans, err := w.store.bans(v.ID)
		if err != nil {
			return "", err
		}
		for _, b := range bans {
			if playerKey(b.Player) == key {
				p, found = b.Player, true
			}
		}
	} else {
		list, _, err := w.playerList(v)
		if err != nil {
			return "", err
		}
		for _, x := range list {
			if playerKey(x) == key {
				p, found = x, true
			}
		}
	}
	if !found {
		return "", errors.New("Dieser Spieler ist nicht mehr da.")
	}
	var err error
	if c.Track {
		_, err = w.track(v, proto.TrackAction{Action: command, Login: p.ID})
	} else {
		var lines []string
		if lines, err = c.Commands(command, p); err == nil {
			err = w.consoleLines(v, lines)
		}
	}
	if err != nil {
		return "", err
	}
	w.store.Audit(by, fmt.Sprintf("Server %d: %s %s", v.ID, map[string]string{"kick": "gekickt:", "ban": "gebannt:", "unban": "entsperrt:"}[do], strings.TrimSpace(p.Name+" "+playerKey(p))))
	switch do {
	case "ban":
		if c.Unban == "" {
			return p.Name + " ist gebannt.", nil
		}
		return p.Name + " ist gebannt.", w.store.addBan(v.ID, p, by)
	case "unban":
		return p.Name + " darf wieder mitspielen.", w.store.deleteBan(v.ID, key)
	}
	time.Sleep(500 * time.Millisecond) // the next page should not show the player any more
	return p.Name + " wurde vom Server entfernt.", nil
}

func (s *Store) bans(server int64) ([]banRow, error) {
	rows, err := s.db.Query("SELECT player,steam,name,at,by FROM bans WHERE server_id=? ORDER BY at DESC", server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []banRow
	for rows.Next() {
		var b banRow
		if err := rows.Scan(&b.Player.ID, &b.Player.Steam, &b.Player.Name, &b.At, &b.By); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) addBan(server int64, p proto.Player, by string) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO bans(server_id,key,player,steam,name,at,by) VALUES(?,?,?,?,?,?,?)",
		server, playerKey(p), p.ID, p.Steam, p.Name, time.Now().Unix(), by)
	return err
}

func (s *Store) deleteBan(server int64, key string) error {
	_, err := s.db.Exec("DELETE FROM bans WHERE server_id=? AND key=?", server, key)
	return err
}

// --- messages to everybody ---

// say shows a text in the game.
func (w *Web) say(v serverRow, text string) error {
	c := v.Game.Crowd()
	switch {
	case c.Say == "":
		return errors.New("Dieses Spiel kann keine Nachrichten anzeigen.")
	case c.Track:
		_, err := w.track(v, proto.TrackAction{Action: c.Say, Text: text})
		return err
	}
	return w.consoleLines(v, []string{c.Message(text)})
}

// --- restart with announcement ---

// warnings are the minutes before a restart at which the players are told.
var warnings = []int{15, 5, 1}

type plannedRestart struct {
	At time.Time
	By string
}

func (p plannedRestart) Clock() string { return p.At.Format("15:04") }

func (s *Store) plannedRestart(server int64) *plannedRestart {
	var at int64
	var p plannedRestart
	if s.db.QueryRow("SELECT at,by FROM restarts WHERE server_id=?", server).Scan(&at, &p.By) != nil {
		return nil
	}
	p.At = time.Unix(at, 0)
	return &p
}

func (w *Web) planRestart(r *http.Request, v serverRow, by string) (string, error) {
	if r.PostFormValue("cancel") != "" {
		if w.store.plannedRestart(v.ID) == nil {
			return "", errors.New("Es ist kein Neustart geplant.")
		}
		if _, err := w.store.db.Exec("DELETE FROM restarts WHERE server_id=?", v.ID); err != nil {
			return "", err
		}
		if v.Running() {
			_ = w.say(v, "Der Neustart wurde abgesagt.")
		}
		return "Der Neustart ist abgesagt.", nil
	}
	if v.Game.Crowd().Say == "" {
		return "", errors.New("Dieses Spiel kann keine Nachrichten anzeigen.")
	}
	if !v.Running() {
		return "", errors.New("Der Server läuft nicht.")
	}
	minutes := 0
	for _, m := range warnings {
		if r.PostFormValue("minutes") == fmt.Sprint(m) {
			minutes = m
		}
	}
	if minutes == 0 {
		return "", errors.New("Bitte wählen, wann der Server neu startet.")
	}
	at := time.Now().Add(time.Duration(minutes) * time.Minute)
	if err := w.say(v, restartText(minutes)); err != nil {
		return "", err
	}
	w.warned.set(restartKey(v.ID), at, minutes)
	if _, err := w.store.db.Exec("INSERT OR REPLACE INTO restarts(server_id,at,by) VALUES(?,?,?)", v.ID, at.Unix(), by); err != nil {
		return "", err
	}
	return "Der Server startet um " + at.Format("15:04") + " Uhr neu. Die Spieler sehen das im Spiel.", nil
}

func restartText(minutes int) string {
	if minutes == 1 {
		return "Der Server startet in 1 Minute neu."
	}
	return fmt.Sprintf("Der Server startet in %d Minuten neu.", minutes)
}

func restartKey(server int64) string { return fmt.Sprintf("restart %d", server) }

// warnedRestarts remembers the last announcement of each restart.
type warnedRestarts struct {
	mu sync.Mutex
	m  map[string]warnedAt
}

type warnedAt struct {
	at      int64
	minutes int
}

func (x *warnedRestarts) set(key string, at time.Time, minutes int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.m == nil {
		x.m = map[string]warnedAt{}
	}
	x.m[key] = warnedAt{at.Unix(), minutes}
}

// due returns which announcement is to be made now, 0 for none.
func (x *warnedRestarts) due(key string, at, now time.Time) int {
	left := at.Sub(now)
	for _, m := range []int{1, 5, 15} { // the shortest one that has begun
		limit := time.Duration(m) * time.Minute
		if left > limit || left <= 0 {
			continue
		}
		x.mu.Lock()
		last := x.m[key]
		x.mu.Unlock()
		if last.at == at.Unix() && last.minutes <= m {
			return 0
		}
		x.set(key, at, m)
		// After a pause of the master the time no longer fits exactly.
		return max(1, int((left+30*time.Second)/time.Minute))
	}
	return 0
}

// announce tells the players of a server about a restart.
func (w *Web) announce(server int64, minutes int) {
	rows, _, _, err := w.rows(&session{area: areaAdmin}, server)
	if err != nil || len(rows) != 1 || !rows[0].Running() || rows[0].Game.Crowd().Say == "" {
		return
	}
	if err := w.say(rows[0], restartText(minutes)); err != nil {
		log.Printf("Server %d: Ankündigung: %v", server, err)
	}
}

// runRestarts announces and does the planned restarts.
func (w *Web) runRestarts(now time.Time) {
	rows, err := w.store.db.Query("SELECT server_id,at,by FROM restarts")
	if err != nil {
		log.Print(err)
		return
	}
	type plan struct {
		server, at int64
		by         string
	}
	var plans []plan
	for rows.Next() {
		var p plan
		if rows.Scan(&p.server, &p.at, &p.by) == nil {
			plans = append(plans, p)
		}
	}
	rows.Close()
	for _, p := range plans {
		at := time.Unix(p.at, 0)
		if now.Before(at) {
			if m := w.warned.due(restartKey(p.server), at, now); m > 0 {
				go w.announce(p.server, m)
			}
			continue
		}
		if _, err := w.store.db.Exec("DELETE FROM restarts WHERE server_id=?", p.server); err != nil {
			log.Print(err)
			continue
		}
		if now.Sub(at) > time.Hour {
			continue // the master was down
		}
		go func() {
			result := "neu gestartet"
			if err := w.runScheduled(scheduleView{Server: p.server, Action: "restart"}); err != nil {
				result = "Neustart fehlgeschlagen: " + err.Error()
				w.notify(fmt.Sprintf("⚠️ Angekündigter Neustart von Server %d ist fehlgeschlagen: %v", p.server, err))
			}
			w.store.Audit(p.by, fmt.Sprintf("Server %d: angekündigt, %s", p.server, result))
		}()
	}
}

// warnSchedules announces the scheduled tasks that stop a server.
func (w *Web) warnSchedules(now time.Time) {
	all, err := w.store.schedules("WHERE warn=1")
	if err != nil {
		log.Print(err)
		return
	}
	for _, s := range all {
		at, ok := s.next(now)
		if !ok {
			continue
		}
		if m := w.warned.due(fmt.Sprintf("schedule %d", s.ID), at, now); m > 0 {
			go w.announce(s.Server, m)
		}
	}
}

// next is the time of the next run, if it is within an hour.
func (s scheduleView) next(now time.Time) (time.Time, bool) {
	for day := range 2 {
		d := now.AddDate(0, 0, day)
		at := time.Date(d.Year(), d.Month(), d.Day(), s.Minute/60, s.Minute%60, 0, 0, now.Location())
		if s.Days&(1<<((int(d.Weekday())+6)%7)) != 0 && at.After(now) && at.Sub(now) < time.Hour && s.LastDay != d.Format(time.DateOnly) {
			return at, true
		}
	}
	return time.Time{}, false
}
