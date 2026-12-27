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
	if !v.Running() {
		return d, nil
	}
	if d.TrackState, err = w.track(v, proto.TrackAction{}); err != nil {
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

func (w *Web) trackChange(r *http.Request, v serverRow) (string, error) {
	if !v.Running() {
		return "", errors.New("Der Server läuft nicht.")
	}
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
		msg = "Die Map ist in der Liste."
		if x := r.PostFormValue("exchange"); x != "" {
			// The address of a map ends with its number.
			n, err := strconv.Atoi(path.Base(strings.TrimRight(strings.TrimSpace(x), "/")))
			if err != nil || n <= 0 {
				return "", errors.New("Bitte die Nummer oder den Link einer Map von Trackmania Exchange angeben.")
			}
			a.Exchange = n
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
	case "values":
		msg = "Die Regeln sind gespeichert."
		if v.Game.Source == proto.SourceForever {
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
	_, err := w.track(v, a)
	if err == nil && a.Action == "mode" && r.PostFormValue("now") != "" {
		msg = "Der Modus wird gewechselt, das dauert bis zu einer Minute."
		_, err = w.track(v, proto.TrackAction{Action: "next"})
	}
	return msg, err
}
