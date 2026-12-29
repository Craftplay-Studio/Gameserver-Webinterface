package slave

import (
	"cmp"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Extras of the Trackmania servers. The slave stays connected to each server
// and shows texts, buttons and pictures itself. It is one more client of the
// remote control, so a controller can run beside it.

const (
	extrasFile = "gsw-extras.json"
	// Answers of our own pages. Controllers use smaller numbers.
	trackClose  = 71900000
	trackWindow = 71900001
	quizTime    = time.Minute
)

// trackSession is the connection to one running server.
type trackSession struct {
	a    *Agent
	id   int64
	t    *trackServer
	jobs chan string // "reload", "cup" or "nocup"

	mu      sync.Mutex // for the fields below, the rest belongs to one goroutine
	players map[string]string
	server  string
	mapName string
	cupText string
	problem string

	x         proto.TrackExtras
	base      string // address of the web server for this game server
	lastText  time.Time
	nextText  int
	lastQuiz  time.Time
	nextQuiz  int
	question  *proto.TrackPair
	points    map[string]int
	song      int
	cupWaits  bool
	cupAlive  map[string]bool
	cupOut    []string
	onPodium  bool
	musicSent string
	lastVote  time.Time
}

func (a *Agent) trackSession(id int64) *trackSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.tracks[id]
}

// --- the file ---

func (a *Agent) loadExtras(id int64) (x proto.TrackExtras, ok bool) {
	s, err := readConfig(a.serverDir(id), extrasFile)
	if err != nil || json.Unmarshal([]byte(s), &x) != nil {
		return proto.TrackExtras{}, false
	}
	return x, true
}

func (a *Agent) saveExtras(id int64, x proto.TrackExtras) error {
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	b, _ := json.MarshalIndent(x, "", "  ")
	tmp := extrasFile + ".neu"
	_ = root.Remove(tmp)
	if err := root.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, extrasFile)
}

var (
	trackSchemes = []string{"http", "https", "ts3server", "teamspeak", "mumble", "discord", "tmtp", "maniaplanet", "trackmania"}
	trackColor   = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	trackWord    = regexp.MustCompile(`^[\p{L}\p{N}_-]{1,30}$`)
	trackLogin   = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,60}$`)
	trackHost    = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)
)

func trackLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && len(s) <= 500 && slices.Contains(trackSchemes, strings.ToLower(u.Scheme)) && !strings.ContainsAny(s, "\r\n\"<> ")
}

// trackMedia accepts a file of the web folder or an address.
func trackMedia(s string, kinds ...string) bool {
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return trackLink(s)
	}
	return !strings.ContainsAny(s, `/\`) && !strings.HasPrefix(s, ".") && slices.Contains(kinds, strings.ToLower(path.Ext(s)))
}

func checkExtras(x *proto.TrackExtras) error {
	long := func(s string, n int) bool { return len([]rune(s)) > n }
	for _, s := range []string{x.Welcome, x.Join, x.Leave} {
		if long(s, 500) {
			return errors.New("Ein Text ist zu lang, erlaubt sind 500 Zeichen")
		}
	}
	if long(x.Window, 2000) {
		return errors.New("Der Text für das Fenster ist zu lang, erlaubt sind 2000 Zeichen")
	}
	if len(x.Messages) > 100 || len(x.Commands) > 100 || len(x.Quiz) > 500 || len(x.Music) > 200 || len(x.Mods) > 20 || len(x.Admins) > 50 {
		return errors.New("Das sind zu viele Einträge")
	}
	for _, s := range x.Messages {
		if long(s, 500) {
			return errors.New("Eine Nachricht ist zu lang, erlaubt sind 500 Zeichen")
		}
	}
	for _, c := range x.Commands {
		if !trackWord.MatchString(c.Key) || c.Value == "" || long(c.Value, 1000) {
			return fmt.Errorf("Der Befehl „%s“ ist ungültig. Erlaubt sind Buchstaben und Zahlen, dahinter der Text", c.Key)
		}
	}
	for _, q := range x.Quiz {
		if q.Key == "" || q.Value == "" || long(q.Key, 300) || long(q.Value, 100) {
			return errors.New("Zu jeder Quizfrage gehören eine Frage und eine Antwort")
		}
	}
	if len(x.Buttons) > 12 {
		return errors.New("Es sind höchstens 12 Buttons möglich")
	}
	for _, b := range x.Buttons {
		switch {
		case b.Label == "" && b.Icon == "" || long(b.Label, 60):
			return errors.New("Jeder Button braucht einen Text mit höchstens 60 Zeichen")
		case !trackMedia(b.Icon, ".png", ".jpg", ".jpeg", ".dds"):
			return fmt.Errorf("Das Symbol von „%s“ muss ein Bild sein (PNG, JPG oder DDS)", b.Label)
		case b.Action != "" && !slices.Contains(proto.TrackActions, b.Action):
			return fmt.Errorf("Die Aktion von „%s“ gibt es nicht", b.Label)
		case b.Color != "" && !trackColor.MatchString(b.Color):
			return fmt.Errorf("Die Farbe von „%s“ ist ungültig", b.Label)
		case b.Link != "" && !trackLink(b.Link):
			return fmt.Errorf("Der Link von „%s“ ist ungültig. Er beginnt zum Beispiel mit https://", b.Label)
		case long(b.Window, 2000):
			return fmt.Errorf("Der Fenstertext von „%s“ ist zu lang", b.Label)
		}
	}
	if x.Place != "" && !slices.Contains(proto.TrackPlaces, x.Place) {
		return errors.New("Diesen Platz für die Buttons gibt es nicht")
	}
	if !trackMedia(x.Banner, ".png", ".jpg", ".jpeg", ".dds") {
		return errors.New("Das Banner muss ein Bild sein (PNG, JPG oder DDS)")
	}
	if x.BannerLink != "" && !trackLink(x.BannerLink) {
		return errors.New("Der Link des Banners ist ungültig. Er beginnt zum Beispiel mit https://")
	}
	for _, m := range x.Music {
		if m == "" || !trackMedia(m, ".ogg", ".mux") {
			return fmt.Errorf("„%s“ ist keine Musik für Trackmania. Möglich sind OGG und MUX", m)
		}
	}
	for _, m := range x.Mods {
		if !slices.Contains(proto.TrackEnvs, m.Key) || m.Value == "" || !trackMedia(m.Value, ".zip") {
			return errors.New("Eine Strecken-Mod muss eine ZIP-Datei sein")
		}
	}
	for _, l := range x.Admins {
		if !trackLogin.MatchString(l) {
			return fmt.Errorf("„%s“ ist kein gültiger Login", l)
		}
	}
	if x.Dedimania != "" && !regexp.MustCompile(`^[!-~]{1,100}$`).MatchString(x.Dedimania) {
		return errors.New("Der Code für Dedimania ist ungültig")
	}
	if x.Host != "" && !trackHost.MatchString(x.Host) {
		return errors.New("Die Adresse des Slaves ist ungültig")
	}
	x.Others = slices.DeleteFunc(x.Others, func(b proto.TrackButton) bool { return !trackLink(b.Link) })
	x.Others = x.Others[:min(len(x.Others), 10)]
	x.Every = min(max(x.Every, 0), 1440)
	x.QuizEvery = min(max(x.QuizEvery, 0), 1440)
	x.Lottery = min(max(x.Lottery, 0), 10000)
	return nil
}

// --- the agent's side ---

// WatchTracks keeps a connection to every running Trackmania server.
func (a *Agent) WatchTracks() {
	for ; ; time.Sleep(4 * time.Second) {
		entries, _ := os.ReadDir(filepath.Join(a.cfg.State, "desired"))
		for _, e := range entries {
			id, err := strconv.ParseInt(e.Name(), 10, 64)
			if err != nil || a.trackSession(id) != nil {
				continue
			}
			port, kind, password := a.query(id)
			if kind != "trackmania" || a.busy(id) {
				continue
			}
			if _, ok := a.loadExtras(id); !ok || a.runner.State(id) != proto.StateRunning {
				continue
			}
			t, err := dialTrack(a.trackPort(id, port), password, a.isForever(id))
			if err != nil {
				continue // still starting
			}
			s := &trackSession{a: a, id: id, t: t, jobs: make(chan string, 8), players: map[string]string{}, points: map[string]int{}, lastText: time.Now(), lastQuiz: time.Now()}
			t.keep = true
			a.mu.Lock()
			a.tracks[id] = s
			a.mu.Unlock()
			go func() {
				err := s.run()
				t.Close()
				a.mu.Lock()
				delete(a.tracks, id)
				a.mu.Unlock()
				if err != nil && a.runner.State(id) == proto.StateRunning {
					log.Printf("Server %d: Trackmania: %v", id, err)
				}
			}()
		}
	}
}

func (a *Agent) isForever(id int64) bool {
	b, _ := os.ReadFile(a.marker(id))
	return string(b) == proto.SourceForever
}

func (a *Agent) getExtras(w http.ResponseWriter, _ *http.Request, id int64) {
	st := proto.TrackExtrasState{}
	st.TrackExtras, _ = a.loadExtras(id)
	entries, _ := fs.ReadDir(os.DirFS(a.serverDir(id)), proto.TrackWeb)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && webTypes[strings.ToLower(path.Ext(e.Name()))] != "" {
			st.Files = append(st.Files, proto.Entry{Name: e.Name(), Size: info.Size(), Time: info.ModTime().Unix()})
		}
	}
	a.webMu.Lock()
	st.WebPort = a.webPort
	a.webMu.Unlock()
	if s := a.trackSession(id); s != nil {
		s.mu.Lock()
		st.Online, st.Cup, st.Problem = true, s.cupText, s.problem
		s.mu.Unlock()
	}
	a.controllerState(id, &st)
	reply(w, st)
}

func (a *Agent) putExtras(w http.ResponseWriter, r *http.Request, id int64) {
	var x proto.TrackExtras
	if !decode(w, r, &x) {
		return
	}
	if err := checkExtras(&x); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	if _, err := a.startWeb(); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if err := a.saveExtras(id, x); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	if s := a.trackSession(id); s != nil {
		s.ask("reload")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) trackCup(w http.ResponseWriter, r *http.Request, id int64) {
	s := a.trackSession(id)
	switch {
	case s == nil:
		fail(w, http.StatusConflict, "Der Server läuft nicht oder startet gerade noch")
		return
	case !a.isForever(id):
		fail(w, http.StatusConflict, "Trackmania (2020) hat dafür den Modus Knockout")
		return
	}
	s.ask(map[bool]string{true: "cup", false: "nocup"}[r.PathValue("what") == "start"])
	w.WriteHeader(http.StatusNoContent)
}

func (s *trackSession) ask(job string) {
	select {
	case s.jobs <- job:
	default:
	}
}

// --- the session ---

func (s *trackSession) run() error {
	if _, err := s.t.call("EnableCallbacks", true); err != nil {
		return err
	}
	if !s.t.forever {
		// Without this the new game does not say when a map is over.
		_, _ = s.t.call("TriggerModeScriptEventArray", "XmlRpc.EnableCallbacks", []any{"true"})
	}
	if err := s.look(); err != nil {
		return err
	}
	if err := s.reload(); err != nil {
		return err
	}
	for {
		select {
		case job := <-s.jobs:
			if err := s.do(job); err != nil {
				return err
			}
		default:
		}
		if err := s.tick(time.Now()); err != nil {
			return err
		}
		e, err := s.t.next(time.Second)
		if err != nil {
			return err
		}
		if e != nil {
			if err := s.event(*e); err != nil {
				return err
			}
		}
	}
}

func (s *trackSession) do(job string) error {
	switch job {
	case "reload":
		return s.reload()
	case "cup":
		s.cupWaits, s.cupAlive = true, nil
		s.setCup("Beginnt mit der nächsten Map")
		return s.chat("$ff0K.-o.-Cup: $gEr beginnt mit der nächsten Map. Nach jeder Map scheidet der Langsamste aus.")
	case "nocup":
		if s.cupWaits || s.cupAlive != nil {
			return errors.Join(s.endCup(), s.chat("$ff0K.-o.-Cup: $gEr wurde beendet."))
		}
	}
	return nil
}

// harmless hides errors of the game, only a lost connection ends the session.
func (s *trackSession) harmless(err error) error {
	var game gbxError
	if errors.As(err, &game) {
		s.mu.Lock()
		s.problem = err.Error()
		s.mu.Unlock()
		return nil
	}
	return err
}

func (s *trackSession) call(method string, args ...any) error {
	_, err := s.t.call(method, args...)
	return s.harmless(err)
}

// look reads what is going on.
func (s *trackSession) look() error {
	name, err := s.t.call("GetServerName")
	if s.harmless(err) != nil {
		return err
	}
	args := []any{250, 0}
	if s.t.forever {
		args = append(args, 1)
	}
	list, err := s.t.call("GetPlayerList", args...)
	if s.harmless(err) != nil {
		return err
	}
	now, _ := s.t.do("GetCurrentMapInfo") // none while a map loads
	players := map[string]string{}
	all, _ := list.([]any)
	for _, x := range all {
		p := asMap(x)
		if id, _ := p["PlayerId"].(int); id == 0 && !s.t.forever {
			continue
		}
		players[text(p["Login"])] = text(p["NickName"])
	}
	s.mu.Lock()
	s.server, s.players, s.mapName = text(name), players, text(asMap(now)["Name"])
	s.mu.Unlock()
	return nil
}

func (s *trackSession) reload() error {
	x, ok := s.a.loadExtras(s.id)
	if ok {
		if err := checkExtras(&x); err != nil { // somebody edited the file
			s.mu.Lock()
			s.problem = err.Error()
			s.mu.Unlock()
			return nil
		}
	}
	s.mu.Lock()
	s.problem = ""
	s.mu.Unlock()
	port, err := s.a.startWeb()
	if err != nil {
		return err
	}
	old := s.x
	s.x = x
	s.base = "http://" + net.JoinHostPort(strings.Trim(cmp.Or(x.Host, "127.0.0.1"), "[]"), strconv.Itoa(port)) + "/" + strconv.FormatInt(s.id, 10)
	if err := s.media(old); err != nil {
		return err
	}
	return s.show("")
}

func (s *trackSession) address(name string) string {
	if name == "" || strings.Contains(name, "://") {
		return name
	}
	return s.base + "/f/" + url.PathEscape(name)
}

// media sets music and mods. The game uses them from the next map on.
func (s *trackSession) media(old proto.TrackExtras) error {
	if len(s.x.Music) > 0 {
		if err := s.nextSong(); err != nil {
			return err
		}
	} else if len(old.Music) > 0 {
		s.musicSent = ""
		if err := s.call("SetForcedMusic", false, ""); err != nil {
			return err
		}
	}
	if len(s.x.Mods) > 0 || len(old.Mods) > 0 {
		mods := []any{}
		for _, m := range s.x.Mods {
			mods = append(mods, map[string]any{"Env": m.Key, "Url": s.address(m.Value)})
		}
		return s.call("SetForcedMods", len(mods) > 0, mods)
	}
	return nil
}

func (s *trackSession) nextSong() error {
	n := len(s.x.Music)
	if n == 0 {
		return nil
	}
	if s.x.Shuffle && n > 1 {
		s.song += 1 + rand.IntN(n-1) // never the same twice
	} else {
		s.song++
	}
	s.musicSent = s.address(s.x.Music[s.song%n])
	return s.call("SetForcedMusic", s.x.OverMusic, s.musicSent)
}

// fill puts names into a text.
func (s *trackSession) fill(t, login string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	nick := cmp.Or(s.players[login], login)
	return strings.NewReplacer("{spieler}", nick+"$z$s", "{server}", s.server+"$z$s", "{map}", s.mapName+"$z$s", "{anzahl}", strconv.Itoa(len(s.players)), "\r", "").Replace(t)
}

func (s *trackSession) chat(t string) error {
	return s.call("ChatSendServerMessage", s.fill(t, ""))
}

func (s *trackSession) whisper(t, login string) error {
	for line := range strings.Lines(s.fill(t, login)) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if err := s.call("ChatSendServerMessageToLogin", line, login); err != nil {
			return err
		}
	}
	return nil
}

func (s *trackSession) tick(now time.Time) error {
	s.mu.Lock()
	empty := len(s.players) == 0
	s.mu.Unlock()
	if len(s.x.Messages) > 0 && s.x.Every > 0 && now.Sub(s.lastText) >= time.Duration(s.x.Every)*time.Minute {
		s.lastText = now
		if !empty {
			m := s.x.Messages[s.nextText%len(s.x.Messages)]
			s.nextText++
			if err := s.chat(m); err != nil {
				return err
			}
		}
	}
	if s.question != nil && now.Sub(s.lastQuiz) >= quizTime {
		answer := s.question.Value
		s.question = nil
		return s.chat("$ff0Quiz: $gNiemand wusste es. Die Antwort ist $fff" + answer + "$g.")
	}
	if len(s.x.Quiz) > 0 && s.x.QuizEvery > 0 && s.question == nil && now.Sub(s.lastQuiz) >= time.Duration(s.x.QuizEvery)*time.Minute {
		s.lastQuiz = now
		if !empty {
			q := s.x.Quiz[s.nextQuiz%len(s.x.Quiz)]
			s.nextQuiz++
			s.question = &q
			return s.chat("$ff0Quiz: $g" + q.Key + " $aaa(Antwort in den Chat schreiben)")
		}
	}
	return nil
}

func (s *trackSession) event(e gbxEvent) error {
	arg := func(i int) string {
		if i < len(e.args) {
			return text(e.args[i])
		}
		return ""
	}
	switch e.name {
	case "PlayerConnect":
		return s.joined(arg(0))
	case "PlayerDisconnect":
		login := arg(0)
		s.mu.Lock()
		_, known := s.players[login]
		s.mu.Unlock()
		var err error
		if known && s.x.Leave != "" {
			err = s.call("ChatSendServerMessage", s.fill(s.x.Leave, login))
		}
		s.mu.Lock()
		delete(s.players, login)
		s.mu.Unlock()
		return err
	case "PlayerChat":
		if uid, _ := e.args[0].(int); uid != 0 && len(e.args) > 2 {
			return s.said(arg(1), arg(2))
		}
	case "PlayerManialinkPageAnswer":
		if len(e.args) < 3 {
			return nil
		}
		n, ok := e.args[2].(int)
		if !ok {
			n, _ = strconv.Atoi(arg(2))
		}
		return s.clicked(arg(1), n)
	case "ModeScriptCallbackArray":
		if strings.EqualFold(arg(0), "Maniaplanet.Podium_Start") {
			return s.podium()
		}
	case "EndRace":
		if s.t.forever && len(e.args) > 0 {
			if err := s.cupRound(e.args[0]); err != nil {
				return err
			}
			if err := s.podium(); err != nil {
				return err
			}
			if err := s.draw(); err != nil {
				return err
			}
			return s.nextSong()
		}
	case "EndMap":
		if !s.t.forever {
			return s.nextSong()
		}
	case "BeginRace", "BeginMap":
		s.onPodium = false
		if err := s.look(); err != nil {
			return err
		}
		if err := s.cupBegins(); err != nil {
			return err
		}
		return s.show("") // a controller may have cleared the screen
	}
	return nil
}

func (s *trackSession) joined(login string) error {
	args := []any{login}
	if s.t.forever {
		args = append(args, 1)
	}
	r, err := s.t.call("GetPlayerInfo", args...)
	if s.harmless(err) != nil {
		return err
	}
	s.mu.Lock()
	s.players[login] = cmp.Or(text(asMap(r)["NickName"]), login)
	s.mu.Unlock()
	if s.x.Join != "" {
		if err := s.call("ChatSendServerMessage", s.fill(s.x.Join, login)); err != nil {
			return err
		}
	}
	if s.x.Welcome != "" {
		if err := s.whisper(s.x.Welcome, login); err != nil {
			return err
		}
	}
	if s.cupAlive != nil && !s.cupAlive[login] {
		s.cupOut = append(s.cupOut, login)
		if err := s.call("ForceSpectator", login, 1); err != nil {
			return err
		}
	}
	if err := s.show(login); err != nil {
		return err
	}
	if s.x.Window != "" {
		return s.window(login, "", s.x.Window)
	}
	return nil
}

func (s *trackSession) said(login, message string) error {
	message = strings.TrimSpace(trackName(message))
	if s.question != nil && strings.EqualFold(message, strings.TrimSpace(s.question.Value)) {
		s.question = nil
		s.points[login]++
		points := "1 Punkt"
		if n := s.points[login]; n > 1 {
			points = strconv.Itoa(n) + " Punkte"
		}
		return s.call("ChatSendServerMessage", s.fill("$ff0Quiz: $g{spieler}$g hat die richtige Antwort und jetzt "+points+".", login))
	}
	if message == "" || message[0] != '/' && message[0] != '!' {
		return nil
	}
	word, _, _ := strings.Cut(message[1:], " ")
	for _, c := range s.x.Commands {
		if strings.EqualFold(c.Key, word) {
			return s.whisper(c.Value, login)
		}
	}
	return nil
}

func (s *trackSession) clicked(login string, n int) error {
	if n == trackClose {
		return s.page(login, `<manialink id="gswwindow"></manialink>`)
	}
	i := n - trackWindow
	if i < 0 || i >= len(s.x.Buttons) {
		return nil
	}
	if b := s.x.Buttons[i]; b.Action != "" {
		return s.act(login, b)
	}
	if s.x.Buttons[i].Window != "" {
		return s.window(login, s.x.Buttons[i].Label, s.x.Buttons[i].Window)
	}
	return nil
}

// draw gives coppers to a random player. The server account pays them.
func (s *trackSession) draw() error {
	if s.x.Lottery == 0 {
		return nil
	}
	s.mu.Lock()
	var all []string
	for l := range s.players {
		all = append(all, l)
	}
	s.mu.Unlock()
	if len(all) < 2 {
		return nil
	}
	have, err := s.t.call("GetServerCoppers")
	if s.harmless(err) != nil {
		return err
	}
	if n, _ := have.(int); n < s.x.Lottery+s.x.Lottery/20+2 { // the game takes a fee
		return nil
	}
	winner := all[rand.IntN(len(all))]
	if _, err := s.t.call("Pay", winner, s.x.Lottery, "Lotterie"); err != nil {
		return s.harmless(err)
	}
	return s.call("ChatSendServerMessage", s.fill(fmt.Sprintf("$ff0Lotterie: $g{spieler}$g gewinnt $fff%d Coppers$g.", s.x.Lottery), winner))
}

// --- knockout cup for the old game ---

func (s *trackSession) setCup(t string) {
	s.mu.Lock()
	s.cupText = t
	s.mu.Unlock()
}

func (s *trackSession) cupBegins() error {
	if !s.cupWaits {
		return nil
	}
	r, err := s.t.call("GetPlayerList", 250, 0, 1)
	if err != nil {
		return s.harmless(err)
	}
	alive := map[string]bool{}
	all, _ := r.([]any)
	for _, x := range all {
		p := asMap(x)
		if n, _ := p["SpectatorStatus"].(int); n == 0 {
			alive[text(p["Login"])] = true
		}
	}
	s.cupWaits = false
	if len(alive) < 2 {
		return errors.Join(s.endCup(), s.chat("$ff0K.-o.-Cup: $gDafür müssen mindestens zwei Spieler fahren."))
	}
	s.cupAlive, s.cupOut = alive, nil
	s.setCup(fmt.Sprintf("Läuft, noch %d Spieler", len(alive)))
	return s.chat(fmt.Sprintf("$ff0K.-o.-Cup: $gEs geht los, %d Spieler sind dabei.", len(alive)))
}

func (s *trackSession) cupRound(ranking any) error {
	if s.cupAlive == nil {
		return nil
	}
	s.mu.Lock()
	for l := range s.cupAlive {
		if _, here := s.players[l]; !here {
			delete(s.cupAlive, l)
		}
	}
	s.mu.Unlock()
	out := cupLosers(s.cupAlive, ranking)
	for _, l := range out {
		delete(s.cupAlive, l)
		s.cupOut = append(s.cupOut, l)
		if err := s.call("ChatSendServerMessage", s.fill("$ff0K.-o.-Cup: $g{spieler}$g ist ausgeschieden.", l)); err != nil {
			return err
		}
		if len(s.cupAlive) > 1 {
			if err := s.call("ForceSpectator", l, 1); err != nil {
				return err
			}
		}
	}
	if len(s.cupAlive) > 1 {
		s.setCup(fmt.Sprintf("Läuft, noch %d Spieler", len(s.cupAlive)))
		return s.chat(fmt.Sprintf("$ff0K.-o.-Cup: $gNoch %d Spieler sind dabei.", len(s.cupAlive)))
	}
	for l := range s.cupAlive {
		if err := s.call("ChatSendServerMessage", s.fill("$ff0K.-o.-Cup: $g{spieler}$g gewinnt!", l)); err != nil {
			return err
		}
	}
	return s.endCup()
}

// cupLosers are those without a time, or else the slowest. If nobody finished,
// everybody stays.
func cupLosers(alive map[string]bool, ranking any) []string {
	times := map[string]int{}
	list, _ := ranking.([]any)
	for _, x := range list {
		p := asMap(x)
		if t, _ := p["BestTime"].(int); t > 0 && alive[text(p["Login"])] {
			times[text(p["Login"])] = t
		}
	}
	if len(times) == 0 {
		return nil
	}
	var out []string
	slowest := ""
	for l := range alive {
		if times[l] == 0 {
			out = append(out, l)
		} else if slowest == "" || times[l] > times[slowest] {
			slowest = l
		}
	}
	if len(out) == 0 && len(alive) > 1 {
		out = []string{slowest}
	}
	slices.Sort(out)
	return out
}

func (s *trackSession) endCup() error {
	out := s.cupOut
	s.cupWaits, s.cupAlive, s.cupOut = false, nil, nil
	s.setCup("")
	for _, l := range out {
		if err := s.call("ForceSpectator", l, 0); err != nil { // may choose again
			return err
		}
	}
	return nil
}

// --- pages ---

func (s *trackSession) page(login, content string) error {
	content = `<?xml version="1.0" encoding="utf-8"?><manialinks>` + content + `</manialinks>`
	if login == "" {
		return s.call("SendDisplayManialinkPage", content, 0, false)
	}
	return s.call("SendDisplayManialinkPageToLogin", login, content, 0, false)
}

// show sends the buttons and the banner to one player or to all.
func (s *trackSession) show(login string) error {
	return s.page(login, s.buttons()+s.banner())
}

func (s *trackSession) podium() error {
	s.onPodium = true
	if s.x.Banner == "" || s.x.BannerAlways {
		return nil
	}
	return s.page("", s.banner())
}

func attr(v string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(v))
	return b.String()
}

// quad and label write an element. Coordinates are those of the old game, 128
// by 96 units with the middle at 0. The new one has 320 by 180.
func (s *trackSession) place(x, y, z, w, h float64) string {
	if s.t.forever {
		return fmt.Sprintf(`posn="%.2f %.2f %.0f" sizen="%.2f %.2f"`, x, y, z, w, h)
	}
	return fmt.Sprintf(`pos="%.2f %.2f" z-index="%.0f" size="%.2f %.2f"`, x*2.5, y*1.875, z, w*2.5, h*1.875)
}

func (s *trackSession) open(id string) string {
	if s.t.forever {
		return `<manialink id="` + id + `">`
	}
	return `<manialink id="` + id + `" version="3" name="` + id + `">`
}

// linkTo is what happens on a click.
func (s *trackSession) linkTo(link string, n int) string {
	u, err := url.Parse(link)
	if err != nil || link == "" {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "tmtp", "maniaplanet", "trackmania":
	default:
		if n < 0 {
			return ""
		}
		link = s.base + "/go/" + strconv.Itoa(n)
	}
	return ` url="` + attr(link) + `"`
}

func background(color string) string {
	if color == "" {
		return "000A"
	}
	return string([]byte{color[1], color[3], color[5]}) + "C"
}

func (s *trackSession) buttons() string {
	var b strings.Builder
	b.WriteString(s.open("gswbuttons"))
	type one struct {
		proto.TrackButton
		n int
	}
	var all []one
	for i, x := range s.x.Buttons {
		all = append(all, one{x, i})
	}
	if s.x.Near {
		for _, x := range s.x.Others {
			all = append(all, one{x, -1})
		}
	}
	const w, h = proto.TrackButtonWidth, proto.TrackButtonHeight
	for i, x := range all {
		px, py := proto.TrackSpot(s.x.Place, i, len(all))
		action := s.linkTo(x.Link, x.n)
		if (x.Window != "" || x.Action != "") && x.n >= 0 {
			action = fmt.Sprintf(` action="%d"`, trackWindow+x.n)
		}
		fmt.Fprintf(&b, `<quad %s bgcolor="%s"%s/>`, s.place(px, py, 10, w, h), background(x.Color), action)
		tx, tw := px+w/2.0, w-1.0
		if x.Icon != "" {
			fmt.Fprintf(&b, `<quad %s image="%s"/>`, s.place(px+0.4, py-0.4, 11, 2.8, 2.8), attr(s.address(x.Icon)))
			tx, tw = px+(w+3.2)/2, w-4.2
		}
		fmt.Fprintf(&b, `<label %s halign="center" valign="center" textsize="1" text="%s"/>`, s.place(tx, py-h/2, 12, tw, h), attr(s.fill(x.Label, "")))
	}
	b.WriteString(`</manialink>`)
	return b.String()
}

func (s *trackSession) banner() string {
	if s.x.Banner == "" || !s.x.BannerAlways && !s.onPodium {
		return s.open("gswbanner") + `</manialink>`
	}
	w, h, y := 40.0, 10.0, 46.0
	if s.x.BannerAlways { // smaller, to leave the view free
		w, h, y = 24, 6, 47.5
	}
	return s.open("gswbanner") + `<quad ` + s.place(-w/2, y, 9, w, h) + ` image="` + attr(s.address(s.x.Banner)) + `"` + s.linkTo(s.x.BannerLink, -1) + `/></manialink>`
}

func (s *trackSession) window(login, title, content string) error {
	content = strings.ReplaceAll(content, "\r", "")
	var lines []string
	for _, l := range strings.Split(content, "\n") {
		lines = append(lines, wrapText(s.fill(l, login), 70)...)
	}
	lines = lines[:min(len(lines), 24)]
	const w = 70.0
	h := float64(len(lines))*2.6 + 11
	x, y := -w/2, h/2
	var b strings.Builder
	b.WriteString(s.open("gswwindow"))
	fmt.Fprintf(&b, `<quad %s bgcolor="012E"/><quad %s bgcolor="0A7F"/>`, s.place(x, y, 20, w, h), s.place(x, y, 21, w, 4))
	fmt.Fprintf(&b, `<label %s valign="center" textsize="2" text="%s"/>`, s.place(x+1.5, y-2, 22, w-12, 4), attr(s.fill(cmp.Or(title, "{server}"), login)))
	for i, l := range lines {
		if l != "" {
			fmt.Fprintf(&b, `<label %s textsize="2" text="%s"/>`, s.place(x+2, y-5.5-float64(i)*2.6, 22, w-4, 2.6), attr(l))
		}
	}
	fmt.Fprintf(&b, `<quad %s bgcolor="333C" action="%d"/>`, s.place(-7, y-h+4.4, 22, 14, 3.4), trackClose)
	fmt.Fprintf(&b, `<label %s halign="center" valign="center" textsize="2" text="Schließen"/></manialink>`, s.place(0, y-h+2.7, 23, 14, 3.4))
	return s.page(login, b.String())
}

// wrapText breaks a long line at spaces.
func wrapText(s string, n int) []string {
	var out []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && len([]rune(trackName(line+" "+w))) > n {
			out = append(out, line)
			line = ""
		}
		line = strings.TrimSpace(line + " " + w)
	}
	return append(out, line)
}
