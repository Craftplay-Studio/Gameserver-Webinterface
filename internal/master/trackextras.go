package master

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// The tabs "Controller", "Extras" and "Rekorde" of the two Trackmania servers.

const (
	trackButtons = 12 // of one server
	foreverLogin = "masterserver_account>login"
)

type trackControllerInfo struct{ ID, Name, Text string }

var trackControllers = map[string][]trackControllerInfo{
	proto.SourceForever: {
		{"trakman", "Trakman", "Neu und mit modernen Anzeigen im Spiel: Rekorde, Live-Platzierung, Sektorzeiten, Jukebox und Abstimmungen."},
		{"xaseco", "XAseco", "Der Klassiker von früher mit den bekannten Chat-Befehlen. Dafür gibt es die meisten Plugins, eigene kannst du hochladen."},
	},
	proto.SourceTrackmania: {
		{"pyplanet", "PyPlanet", "Rekorde, Live-Platzierung, Sektorzeiten, Jukebox, Karma und Abstimmungen direkt im Spiel."},
	},
}

type trackExtrasView struct {
	proto.TrackExtrasState
	Pictures, Songs, Archives []string
	Links                     string // songs that are not on this server
	Rows                      []trackButtonRow
	Preview                   []trackSpotView
	Choices                   []trackControllerInfo
	Name                      string // of the controller
	Forever                   bool
	Address                   string // of the web server
	Mods                      []proto.TrackPair
	Login                     string
	NoLogin                   bool // Dedimania needs the account
}

type trackButtonRow struct {
	proto.TrackButton
	N int
}

type trackSpotView struct {
	X, Y, W, H float64
	Text       string
	Color      string
}

func (d trackExtrasView) Lines(v []string) string { return strings.Join(v, "\n") }

func (d trackExtrasView) Pairs(v []proto.TrackPair) string {
	var b strings.Builder
	for _, p := range v {
		b.WriteString(p.Key + " = " + strings.ReplaceAll(p.Value, "\n", " | ") + "\n")
	}
	return b.String()
}

func (d trackExtrasView) Plays(song string) bool { return slices.Contains(d.Music, song) }

func (d trackExtrasView) Places() []option {
	names := map[string]string{"right-top": "Rechts oben", "right-middle": "Rechts in der Mitte", "right-bottom": "Rechts unten", "left-top": "Links oben",
		"left-middle": "Links in der Mitte", "left-bottom": "Links unten", "top": "Oben nebeneinander", "bottom": "Unten nebeneinander"}
	var out []option
	for _, p := range proto.TrackPlaces {
		out = append(out, option{Value: p, Label: names[p]})
	}
	return out
}

func (d trackExtrasView) PlaceNow() string { return cmp.Or(d.Place, "right-middle") }

// Extern tells an address from a file on the server.
func (trackExtrasView) Extern(s string) bool { return strings.Contains(s, "://") }

func (w *Web) loadTrackExtras(v serverRow) (st proto.TrackExtrasState, err error) {
	err = slaveCall(v.Slave, 15*time.Second, "GET", apiPath(v)+"/extras", nil, &st)
	return st, err
}

func (w *Web) trackExtrasPage(v serverRow) (d trackExtrasView, err error) {
	d.Forever = v.Game.Source == proto.SourceForever
	d.Choices = trackControllers[v.Game.Source]
	if d.TrackExtrasState, err = w.loadTrackExtras(v); err != nil {
		return d, err
	}
	for _, f := range d.Files {
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".ogg", ".mux":
			d.Songs = append(d.Songs, f.Name)
		case ".zip":
			d.Archives = append(d.Archives, f.Name)
		case ".png", ".jpg", ".jpeg", ".dds":
			d.Pictures = append(d.Pictures, f.Name)
		}
	}
	for _, m := range d.Music {
		if d.Extern(m) {
			d.Links += m + "\n"
		}
	}
	for i := range min(max(len(d.Buttons)+4, 6), trackButtons) {
		r := trackButtonRow{N: i}
		if i < len(d.Buttons) {
			r.TrackButton = d.Buttons[i]
		}
		d.Rows = append(d.Rows, r)
	}
	all := slices.Clone(d.Buttons)
	if d.Near {
		all = append(all, d.Others...)
	}
	for i, b := range all {
		x, y := proto.TrackSpot(d.Place, i, len(all))
		d.Preview = append(d.Preview, trackSpotView{X: x + 64, Y: 48 - y, W: proto.TrackButtonWidth, H: proto.TrackButtonHeight, Text: plainTrack(b.Label), Color: cmp.Or(b.Color, "#22282e")})
	}
	for _, c := range d.Choices {
		if c.ID == d.Controller {
			d.Name = c.Name
		}
	}
	for _, e := range proto.TrackEnvs {
		m := proto.TrackPair{Key: e}
		for _, x := range d.TrackExtras.Mods {
			if x.Key == e {
				m.Value = x.Value
			}
		}
		d.Mods = append(d.Mods, m)
	}
	if d.WebPort != 0 {
		d.Address = "http://" + net.JoinHostPort(strings.Trim(v.Slave.Host, "[]"), strconv.Itoa(d.WebPort)) + "/" + strconv.FormatInt(v.ID, 10) + "/"
	}
	if d.Forever {
		d.Login = iniValue(v, settings.Elem, v.Game.Files[0], foreverLogin)
	}
	d.NoLogin = d.Forever && d.Controller != "" && d.Login == ""
	return d, nil
}

var trackCodes = regexp.MustCompile(`(?i)\$(?:[0-9a-f]{3}|[lhp]\[[^\]]*\]|[a-z<>]|\$)`)

// plainTrack removes the codes for colors.
func plainTrack(s string) string {
	return trackCodes.ReplaceAllStringFunc(s, func(m string) string {
		if m == "$$" {
			return "$"
		}
		return ""
	})
}

// lines splits a text field, without empty lines.
func lines(s string) (out []string) {
	for l := range strings.Lines(s) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// pairs reads "left = right" in every line. A question may contain the sign itself.
func pairs(s string, last bool) ([]proto.TrackPair, error) {
	var out []proto.TrackPair
	for _, l := range lines(s) {
		i := strings.Index(l, "=")
		if last {
			i = strings.LastIndex(l, "=")
		}
		if i < 0 {
			return nil, fmt.Errorf("In der Zeile „%s“ fehlt das Gleichheitszeichen.", l)
		}
		p := proto.TrackPair{Key: strings.TrimSpace(l[:i]), Value: strings.TrimSpace(l[i+1:])}
		if !last {
			p.Key = strings.TrimLeft(p.Key, "/!")
			parts := strings.Split(p.Value, "|")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			p.Value = strings.Join(parts, "\n")
		}
		out = append(out, p)
	}
	return out, nil
}

func count(s, what string) (int, error) {
	if s = strings.TrimSpace(s); s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s muss eine Zahl sein.", what)
	}
	return n, nil
}

func (w *Web) trackExtrasChange(r *http.Request, v serverRow) (string, error) {
	f := func(k string) string { return strings.TrimSpace(strings.ReplaceAll(r.PostFormValue(k), "\r\n", "\n")) }
	part := f("part")
	switch part {
	case "controller", "remove":
		name := ""
		msg := "Der Controller wird entfernt. Die Rekorde bleiben gespeichert."
		if part == "controller" {
			i := slices.IndexFunc(trackControllers[v.Game.Source], func(c trackControllerInfo) bool { return c.ID == f("name") })
			if i < 0 {
				return "", errors.New("Diesen Controller gibt es nicht.")
			}
			name = f("name")
			msg = trackControllers[v.Game.Source][i].Name + " wird installiert. Ein laufender Server startet danach neu."
			if err := w.saveTrackExtras(v, nil); err != nil {
				return "", err
			}
			// The controller needs the password of the remote control at the start.
			_ = slaveCall(v.Slave, 10*time.Second, "PUT", apiPath(v)+"/launch", w.startRequest(v), nil)
		}
		return msg, slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/controller", proto.TrackController{Name: name}, nil)
	case "config":
		save := proto.ControllerSave{File: r.PostFormValue("cfg"), Values: map[string]string{}}
		ids, values := r.PostForm["id"], r.PostForm["val"]
		if len(ids) != len(values) || len(ids) == 0 {
			return "", errors.New("Die Angaben sind unvollständig, bitte die Seite neu laden.")
		}
		for i, id := range ids {
			save.Values[id] = values[i]
		}
		msg := "Gespeichert. Der Controller übernimmt es beim nächsten Start des Servers."
		if strings.HasPrefix(save.File, "app:") {
			msg = "Gespeichert. Bei laufendem Server übernimmt PyPlanet es in ein paar Sekunden, sonst beim nächsten Start."
		}
		return msg, slaveCall(v.Slave, 20*time.Second, "POST", apiPath(v)+"/controller/config", save, nil)
	case "plugin-delete":
		return "Das Plugin ist gelöscht. Ein laufender Server benutzt es noch bis zum nächsten Start.",
			slaveCall(v.Slave, 30*time.Second, "DELETE", apiPath(v)+"/controller/plugin?name="+url.QueryEscape(f("name")), nil, nil)
	case "cup-start", "cup-stop":
		msg := "Der Cup beginnt mit der nächsten Map."
		if part == "cup-stop" {
			msg = "Der Cup ist beendet."
		}
		return msg, slaveCall(v.Slave, 10*time.Second, "POST", apiPath(v)+"/cup/"+strings.TrimPrefix(part, "cup-"), nil, nil)
	case "file-delete":
		name := f("file")
		if name == "" || strings.ContainsAny(name, `/\`) {
			return "", errors.New("Die Datei gibt es nicht.")
		}
		return "Die Datei ist gelöscht.", slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/dir", proto.FileAction{Action: "delete", Path: proto.TrackWeb + "/" + name}, nil)
	}
	msg := "Gespeichert."
	err := w.saveTrackExtras(v, func(x *proto.TrackExtras) (err error) {
		switch part {
		case "texts":
			x.Welcome, x.Window, x.Join, x.Leave, x.Messages = f("welcome"), f("window"), f("join"), f("leave"), lines(f("messages"))
			if x.Every, err = count(f("every"), "Der Abstand"); err != nil {
				return err
			}
			if x.Commands, err = pairs(f("commands"), false); err != nil {
				return err
			}
			if len(x.Messages) > 0 && x.Every == 0 {
				x.Every = 5
			}
		case "buttons":
			x.Place, x.Near, x.Buttons = f("place"), f("near") != "", nil
			for i := range trackButtons {
				k := func(s string) string { return f(s + strconv.Itoa(i)) }
				b := proto.TrackButton{Label: k("label"), Icon: k("icon"), Link: k("link"), Window: k("window"), Action: k("action")}
				if b.Label == "" && b.Icon == "" {
					if b.Link != "" || b.Window != "" || b.Action != "" {
						return errors.New("Jeder Button braucht einen Text oder ein Symbol.")
					}
					continue
				}
				if k("colored") != "" {
					b.Color = k("color")
				}
				if b.Link != "" && !strings.Contains(b.Link, ":") {
					b.Link = "https://" + b.Link
				}
				x.Buttons = append(x.Buttons, b)
			}
		case "banner":
			x.Banner, x.BannerLink, x.BannerAlways = f("banner"), f("bannerlink"), f("always") != ""
		case "media":
			x.Music = append(slices.Clone(r.PostForm["song"]), lines(f("links"))...)
			x.Shuffle, x.OverMusic = f("shuffle") != "", f("over") != ""
			x.Mods = nil
			for _, e := range proto.TrackEnvs {
				if m := f("mod-" + e); m != "" && v.Game.Source == proto.SourceForever {
					x.Mods = append(x.Mods, proto.TrackPair{Key: e, Value: m})
				}
			}
			msg += " Musik und Mods wechseln mit der nächsten Map."
		case "games":
			if x.Quiz, err = pairs(f("quiz"), true); err != nil {
				return err
			}
			if x.QuizEvery, err = count(f("quizevery"), "Der Abstand"); err != nil {
				return err
			}
			if len(x.Quiz) > 0 && x.QuizEvery == 0 {
				x.QuizEvery = 10
			}
			x.Lottery, err = count(f("lottery"), "Die Zahl der Coppers")
			return err
		case "switches":
			x.Switches = map[string]bool{}
			for _, id := range r.PostForm["known"] {
				x.Switches[id] = slices.Contains(r.PostForm["on"], id)
			}
			x.Admins = strings.FieldsFunc(f("admins"), func(c rune) bool { return c == ',' || c == '\n' || c == ' ' || c == ';' })
			x.Dedimania = f("dedimania")
			msg += " Der Controller übernimmt es beim nächsten Start des Servers."
		case "page":
			x.Page = f("page") != ""
		default:
			return errors.New("Diese Aktion gibt es nicht.")
		}
		return nil
	})
	return msg, err
}

// saveTrackExtras changes the extras and adds what only the master knows.
func (w *Web) saveTrackExtras(v serverRow, change func(*proto.TrackExtras) error) error {
	w.trackMu.Lock() // two people at once
	defer w.trackMu.Unlock()
	st, err := w.loadTrackExtras(v)
	if err != nil {
		return err
	}
	x := st.TrackExtras
	if change != nil {
		if err := change(&x); err != nil {
			return err
		}
	}
	x.Host = v.Slave.Host
	if x.Others, err = w.otherTracks(v); err != nil {
		return err
	}
	return slaveCall(v.Slave, 15*time.Second, "PUT", apiPath(v)+"/extras", x, nil)
}

// otherTracks are the other servers of the same owner and game.
func (w *Web) otherTracks(v serverRow) ([]proto.TrackButton, error) {
	servers, err := w.store.Servers()
	if err != nil {
		return nil, err
	}
	slaves, err := w.store.Slaves()
	if err != nil {
		return nil, err
	}
	var rows []serverRow
	for _, o := range servers {
		if o.ID == v.ID || o.OwnerID != v.OwnerID || o.Game != v.Server.Game || len(rows) == 10 {
			continue
		}
		if i := slices.IndexFunc(slaves, func(s Slave) bool { return s.ID == o.SlaveID }); i >= 0 {
			rows = append(rows, serverRow{Server: o, Game: v.Game, Slave: slaves[i]})
		}
	}
	links := make([]string, len(rows))
	var wg sync.WaitGroup
	for i, o := range rows {
		if v.Game.Source != proto.SourceForever {
			links[i] = "trackmania://#join=" + strings.Replace(o.Address(), ":", "::", 1)
			continue
		}
		wg.Go(func() {
			// The old game joins by the login of the server.
			if login := iniValue(o, settings.Elem, o.Game.Files[0], foreverLogin); login != "" {
				links[i] = "tmtp://#join=" + url.QueryEscape(login)
			}
		})
	}
	wg.Wait()
	var out []proto.TrackButton
	for i, o := range rows {
		if links[i] != "" {
			label := []rune(cmp.Or(o.GameName, o.Name))
			out = append(out, proto.TrackButton{Label: string(label[:min(len(label), 60)]), Link: links[i], Color: "#1f6f4a"})
		}
	}
	return out, nil
}

// --- records ---

type trackRecordsView struct {
	proto.TrackRecords
	Name, Failed string
}

func (d trackRecordsView) Current() (m proto.TrackRecordMap) {
	for _, x := range d.Maps {
		if x.ID == d.Map {
			return x
		}
	}
	return m
}

func (w *Web) trackRecordsPage(v serverRow, q url.Values) (d trackRecordsView) {
	id, _ := strconv.ParseInt(q.Get("map"), 10, 64)
	if err := slaveCall(v.Slave, 20*time.Second, "GET", fmt.Sprintf("%s/records?map=%d", apiPath(v), id), nil, &d.TrackRecords); err != nil {
		d.Failed = err.Error()
	}
	return d
}

// hours writes how long somebody played.
func hours(seconds int) string {
	if seconds < 3600 {
		return fmt.Sprintf("%d Min.", seconds/60)
	}
	return fmt.Sprintf("%d Std. %d Min.", seconds/3600, seconds/60%60)
}
