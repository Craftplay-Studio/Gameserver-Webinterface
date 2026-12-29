package slave

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// What the buttons in the game do without a link or a text of the owner.

const votePause = time.Minute // between two votes that players start with a button

func (s *trackSession) act(login string, b proto.TrackButton) error {
	switch b.Action {
	case "skip", "restart":
		return s.vote(login, b.Action)
	case "records", "players":
		r, err := s.a.cachedRecords(s.id, 0)
		if err != nil {
			return s.window(login, b.Label, err.Error()+".")
		}
		if b.Action == "players" {
			return s.window(login, b.Label, playerText(r))
		}
		return s.window(login, b.Label, recordText(r))
	case "maps":
		t, err := s.nextMaps()
		if err != nil {
			return s.harmless(err)
		}
		return s.window(login, b.Label, t)
	case "online":
		return s.window(login, b.Label, s.onlineText())
	case "commands":
		return s.window(login, b.Label, s.commandText())
	}
	return nil
}

// raceTime writes milliseconds like the game does.
func raceTime(ms int, forever bool) string {
	digits := fmt.Sprintf("%03d", ms%1000)
	if forever { // it measures hundredths
		digits = digits[:2]
	}
	return fmt.Sprintf("%d:%02d.%s", ms/60000, ms/1000%60, digits)
}

func recordText(r proto.TrackRecords) string {
	name := ""
	for _, m := range r.Maps {
		if m.ID == r.Map {
			name = m.Name
		}
	}
	out := "$o" + cmp.Or(name, "{map}") + "$z\n"
	if len(r.Records) == 0 {
		return out + "Auf dieser Map gibt es noch keinen Rekord."
	}
	for _, x := range r.Records[:min(len(r.Records), 15)] {
		out += fmt.Sprintf("\n$ff0%d.$z  %s  %s$z", x.Rank, raceTime(x.Time, false), x.Name)
	}
	return out
}

func playerText(r proto.TrackRecords) string {
	all := slices.Clone(r.Players)
	slices.SortStableFunc(all, func(x, y proto.TrackVisitor) int {
		return cmp.Or(y.Firsts-x.Firsts, y.Records-x.Records, y.Wins-x.Wins, y.Played-x.Played)
	})
	out := ""
	for i, p := range all[:min(len(all), 15)] {
		out += fmt.Sprintf("$ff0%d.$z  %s$z  $aaaErste Plätze: %d, Rekorde: %d, Spielzeit: %d Std.\n", i+1, p.Name, p.Firsts, p.Records, p.Played/3600)
	}
	return cmp.Or(strings.TrimSpace(out), "Bis jetzt war noch niemand hier.")
}

func (s *trackSession) nextMaps() (string, error) {
	r, err := s.t.do("GetMapList", 5000, 0)
	if err != nil {
		return "", err
	}
	now, err := s.t.do("GetCurrentMapInfo")
	if err != nil {
		return "", err
	}
	next, _ := s.t.do("GetNextMapInfo")
	return mapText(r, text(asMap(now)["UId"]), text(asMap(next)["UId"])), nil
}

// mapText lists the maps from the next one on.
func mapText(list any, now, next string) string {
	all, _ := list.([]any)
	place := func(uid string) int {
		return slices.IndexFunc(all, func(m any) bool { return uid != "" && text(asMap(m)["UId"]) == uid })
	}
	at := place(next)
	if at < 0 {
		at = place(now) + 1
	}
	out := ""
	for i := range min(len(all), 15) {
		m := asMap(all[(at+i)%len(all)])
		out += fmt.Sprintf("$ff0%d.$z  %s$z", i+1, text(m["Name"]))
		// The new game has only a number of 22 characters for some authors.
		if by := cmp.Or(text(m["AuthorNickname"]), text(m["Author"])); by != "" && len(by) != 22 {
			out += "  $aaavon " + by
		}
		out += "\n"
	}
	return cmp.Or(strings.TrimSpace(out), "Der Server hat keine Maps.")
}

func (s *trackSession) onlineText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for login, n := range s.players {
		names = append(names, cmp.Or(n, login))
	}
	slices.SortFunc(names, func(x, y string) int {
		return strings.Compare(strings.ToLower(trackName(x)), strings.ToLower(trackName(y)))
	})
	out := fmt.Sprintf("Auf dem Server: %d\n", len(names))
	for _, n := range names[:min(len(names), 20)] {
		out += "\n" + n + "$z"
	}
	return out
}

// Chat commands of the controllers that every player may use.
var controllerCommands = map[string]string{
	"trakman":  "$ff0/help$z  alle Befehle\n$ff0/list$z  Maps ansehen und wünschen\n$ff0/recs$z  Rekorde dieser Map\n$ff0/stats$z  deine Werte\n$ff0/++$z und $ff0/--$z  Map bewerten",
	"xaseco":   "$ff0/help$z  alle Befehle\n$ff0/list$z  Maps ansehen\n$ff0/jukebox 5$z  Map Nummer 5 aus der Liste wünschen\n$ff0/recs$z  Rekorde dieser Map\n$ff0/pb$z  deine Bestzeit\n$ff0/rank$z  dein Rang\n$ff0/++$z und $ff0/--$z  Map bewerten",
	"pyplanet": "$ff0/help$z  alle Befehle\n$ff0/list$z  Maps ansehen und wünschen\n$ff0/records$z  Rekorde dieser Map\n$ff0/rank$z  dein Rang\n$ff0++$z und $ff0--$z  Map bewerten",
}

func (s *trackSession) commandText() string {
	out := ""
	for _, c := range s.x.Commands[:min(len(s.x.Commands), 12)] {
		first, _, _ := strings.Cut(trackName(c.Value), "\n")
		if r := []rune(first); len(r) > 50 {
			first = string(r[:50]) + " …"
		}
		out += "$ff0/" + c.Key + "$z  $aaa" + first + "\n"
	}
	if c := s.a.controllerOf(s.id); c != nil {
		if out != "" {
			out += "\n"
		}
		out += controllerCommands[c.name]
	}
	return cmp.Or(strings.TrimSpace(out), "Auf diesem Server gibt es keine Chat-Befehle.")
}

// noVote says why the game did not start a vote.
func (s *trackSession) noVote(what string) string {
	r, err := s.t.call("GetCallVoteTimeOut")
	if v, ok := asMap(r)["CurrentValue"].(int); err != nil || !ok || v != 0 {
		return "Gerade ist keine Abstimmung möglich."
	}
	if c := s.a.controllerOf(s.id); c != nil && c.name == "pyplanet" { // it switches the votes of the game off
		return "Hier wird im Chat abgestimmt: Schreibe $ff0/" + what + "$f80 zum Starten, danach stimmen alle mit $ff0/y$f80 oder $ff0/n$f80 ab."
	}
	return "Abstimmungen sind auf diesem Server ausgeschaltet."
}

// vote asks all players. The game shows its own window for this.
func (s *trackSession) vote(login, what string) error {
	if wait := votePause - time.Since(s.lastVote); wait > 0 {
		return s.whisper(fmt.Sprintf("$f80Die nächste Abstimmung ist in %d Sekunden möglich.", int(wait.Seconds())+1), login)
	}
	method, wish := "NextMap", "die Map überspringen"
	if what == "restart" {
		method, wish = "RestartMap", "die Map neu starten"
	}
	if s.t.forever {
		method = strings.Replace(method, "Map", "Challenge", 1)
	}
	request := `<?xml version="1.0" encoding="utf-8"?><methodCall><methodName>` + method + `</methodName><params></params></methodCall>`
	// More than half of those who drive, within 30 seconds.
	if _, err := s.t.call("CallVoteEx", request, 0.5, 30000, 0); err != nil {
		var game gbxError
		if errors.As(err, &game) {
			return s.whisper("$f80"+s.noVote(what), login)
		}
		return err
	}
	s.lastVote = time.Now()
	return s.call("ChatSendServerMessage", s.fill("$ff0Abstimmung: $g{spieler}$g möchte "+wish+".", login))
}
