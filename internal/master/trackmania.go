package master

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The tab "Maps und Modi" of the two Trackmania servers.

type trackHit struct {
	ID           int
	Name, Author string
	Length       int // milliseconds
	Awards       int
	Link         string
}

type trackView struct {
	proto.TrackState
	CurrentMap proto.TrackMap
	NextMode   string // its name, if it is not the current one
	ModeName   string
	Exchange   string // address of the site
	Query      string
	Hits       []trackHit
	Failed     string
	Closed     string // why nothing can be changed now
}

// trackSite is Trackmania Exchange, one site for each game.
type trackSite struct {
	address, search, link string
}

var trackSites = map[string]trackSite{
	proto.SourceTrackmania: {"https://trackmania.exchange", "/api/maps?fields=MapId,Name,Uploader.Name,Length,AwardCount&count=20&order1=12", "/mapshow/"},
	proto.SourceForever:    {"https://tmnf.exchange", "/api/tracks?fields=TrackId,TrackName,Uploader.Name,AuthorTime,Awards&count=20&order1=6", "/trackshow/"},
}

// lap writes a time like the game, 1:02.345.
func lap(ms int) string {
	if ms <= 0 {
		return "–"
	}
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

func searchTracks(source, query string) ([]trackHit, error) {
	site := trackSites[source]
	address := site.address + site.search
	if query != "" {
		address += "&name=" + url.QueryEscape(query)
	}
	var res struct {
		Results []struct {
			MapID, TrackID     int
			Name, TrackName    string
			Uploader           struct{ Name string }
			Length, AuthorTime int
			AwardCount, Awards int
		}
	}
	if err := (packAPI{}).get("Trackmania Exchange", address, &res); err != nil {
		return nil, err
	}
	var out []trackHit
	for _, r := range res.Results {
		id := cmp.Or(r.MapID, r.TrackID)
		out = append(out, trackHit{ID: id, Name: cmp.Or(r.Name, r.TrackName), Author: r.Uploader.Name, Length: cmp.Or(r.Length, r.AuthorTime),
			Awards: cmp.Or(r.AwardCount, r.Awards), Link: site.address + site.link + strconv.Itoa(id)})
	}
	return out, nil
}

func (w *Web) track(v serverRow, a proto.TrackAction) (s proto.TrackState, err error) {
	a.RCON = proto.RCON{Port: rconPort(v), Password: w.rconPassword(v)}
	a.Source = v.Game.Source
	err = slaveCall(v.Slave, 90*time.Second, "POST", apiPath(v)+"/trackmania", a, &s)
	return s, err
}

func (w *Web) trackPage(v serverRow, q url.Values) (d trackView, err error) {
	d.Exchange, d.Query = trackSites[v.Game.Source].address, strings.TrimSpace(q.Get("q"))
	if len(d.Query) > 80 {
		d.Query = ""
	}
	if d.TrackState, err = w.track(v, proto.TrackAction{}); err != nil {
		if !v.Running() {
			d.Closed, err = err.Error(), nil // not installed or not started yet
		}
		return d, err
	}
	for _, m := range d.Maps {
		if strings.EqualFold(m.File, d.Current) {
			d.CurrentMap = m
		}
	}
	for _, m := range d.Modes {
		if m.ID == d.Mode {
			d.ModeName = m.Name
		}
		if m.ID == d.Next && d.Next != d.Mode {
			d.NextMode = m.Name
		}
	}
	if q.Has("q") {
		if d.Hits, err = searchTracks(v.Game.Source, d.Query); err != nil {
			d.Failed, err = err.Error(), nil
		}
	}
	return d, err
}

// Folder is the first part of a file name, to tell the maps of the game from own ones.
func (trackView) Folder(file string) string {
	if d := path.Dir(file); d != "." {
		return d
	}
	return ""
}

// addedTracks says what became of new maps.
func addedTracks(n int, skipped []string) (string, error) {
	left := ""
	if len(skipped) > 0 {
		left = strings.Join(skipped[:min(len(skipped), 8)], "; ")
		if more := len(skipped) - 8; more > 0 {
			left += fmt.Sprintf("; und %d weitere", more)
		}
	}
	n -= len(skipped)
	switch {
	case n <= 0:
		return "", errors.New("Nichts hinzugefügt. " + left + ".")
	case left != "":
		return fmt.Sprintf("%d Map(s) hinzugefügt. Nicht hinzugefügt: %s.", n, left), nil
	case n == 1:
		return "Die Map ist in der Liste.", nil
	}
	return fmt.Sprintf("%d Maps sind in der Liste.", n), nil
}

func (w *Web) trackChange(r *http.Request, v serverRow) (string, error) {
	a := proto.TrackAction{Action: r.PostFormValue("do"), Files: r.PostForm["map"], Login: r.PostFormValue("login"), Mode: r.PostFormValue("mode")}
	msg := ""
	switch a.Action {
	case "next", "play":
		msg = "Die Map wird gewechselt, das dauert bis zu einer Minute."
	case "restart":
		msg = "Die Map beginnt neu."
	case "kick":
		msg = "Der Spieler wurde vom Server entfernt."
	case "add":
		msg = "Die Auswahl ist in der Liste."
		if x := r.PostFormValue("exchange"); x != "" {
			// The address of a map ends with its number.
			n, err := strconv.Atoi(path.Base(strings.TrimRight(strings.TrimSpace(x), "/")))
			if err != nil || n <= 0 {
				return "", errors.New("Bitte die Nummer oder den Link einer Map von Trackmania Exchange angeben.")
			}
			a.Exchange = n
		} else if r.PostFormValue("all") != "" {
			s, err := w.track(v, proto.TrackAction{})
			if err != nil {
				return "", err
			}
			a.Files = nil
			for _, f := range s.Others {
				if strings.HasPrefix(f, proto.TrackFolder+"/") && s.Unfit[f] == "" {
					a.Files = append(a.Files, f)
				}
			}
			if len(a.Files) == 0 {
				return "Alle hochgeladenen Maps, die zu diesem Spiel passen, sind schon in der Liste.", nil
			}
		} else if len(a.Files) == 0 {
			return "", errors.New("Bitte mindestens eine Map ankreuzen.")
		}
	case "remove":
		msg = "Die Auswahl ist aus der Liste entfernt. Die Dateien bleiben auf dem Server."
		if len(a.Files) == 0 {
			return "", errors.New("Bitte mindestens eine Map ankreuzen.")
		}
	case "mode":
		msg = "Der Modus gilt ab der nächsten Map."
		if !v.Running() {
			msg = "Der Modus gilt ab dem nächsten Start."
		}
	case "values":
		msg = "Die Regeln sind gespeichert."
		if !v.Running() {
			msg += " Sie gelten ab dem nächsten Start."
		} else if v.Game.Source == proto.SourceForever {
			msg += " Sie gelten ab der nächsten Map."
		}
		a.Values = map[string]string{}
		for k := range r.PostForm {
			if name, ok := strings.CutPrefix(k, "v-"); ok {
				a.Values[name] = r.PostFormValue(k)
			}
		}
	default:
		return "", errors.New("Diese Aktion gibt es nicht.")
	}
	s, err := w.track(v, a)
	if err == nil && a.Action == "add" {
		return addedTracks(max(1, len(a.Files)), s.Skipped)
	}
	if err == nil && v.Running() && a.Action == "mode" && r.PostFormValue("now") != "" {
		msg = "Der Modus wird gewechselt, das dauert bis zu einer Minute."
		_, err = w.track(v, proto.TrackAction{Action: "next"})
	}
	return msg, err
}
