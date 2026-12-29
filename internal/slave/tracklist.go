package slave

import (
	"cmp"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// While the game does not run, its playlist is changed as a file.

// trackHead is what a map tells about itself at its beginning.
type trackHead struct {
	Type  string `xml:"type,attr"`
	Title string `xml:"title,attr"`
	Desc  struct {
		Envir string `xml:"envir,attr"`
	} `xml:"desc"`
	Ident struct {
		UID    string `xml:"uid,attr"`
		Name   string `xml:"name,attr"`
		Author string `xml:"author,attr"`
	} `xml:"ident"`
	Times struct {
		Gold int `xml:"gold,attr"`
	} `xml:"times"`
}

var trackHeader = regexp.MustCompile(`(?s)<header .*?</header>`)

func readTrackHead(root *os.Root, name string) (h trackHead, err error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return h, errors.New("die Datei fehlt")
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 256<<10))
	m := trackHeader.Find(b)
	if !strings.HasPrefix(string(b), "GBX") || m == nil {
		return h, errors.New("das ist keine Map")
	}
	d := xml.NewDecoder(strings.NewReader(strings.ToValidUTF8(string(m), "?")))
	d.Strict = false
	if err := d.Decode(&h); err != nil || h.Ident.UID == "" {
		return h, errors.New("das ist keine Map")
	}
	return h, nil
}

// trackRules is what a server can play.
type trackRules struct {
	forever bool
	united  bool // all environments, not only the stadium
}

func (a *Agent) trackRules(id int64, source string) trackRules {
	r := trackRules{forever: source == proto.SourceForever}
	if s, err := readText(a.serverDir(id), "GameData/Config/gsw.txt"); r.forever && err == nil {
		mask, _ := settings.Get(settings.Elem, s, "system_config>packmask")
		r.united = mask == "united"
	}
	return r
}

// maxForeverTrack is a limit of the old game for maps that are played online.
const maxForeverTrack = 256 << 10

// check says why a map does not fit to the server.
func (r trackRules) check(root *os.Root, name string) error {
	h, err := readTrackHead(root, name)
	if err != nil {
		return err
	}
	game := ""
	switch {
	case h.Type == "challenge":
		game = "Trackmania Nations Forever oder United Forever"
	case h.Type != "map":
		return errors.New("das ist keine Map")
	case strings.Contains(h.Title, "@"): // the names of the titles of ManiaPlanet
		game = "ManiaPlanet (Trackmania²)"
	default:
		game = "das neue Trackmania (2020)"
	}
	if !r.forever {
		// Maps of the stadium in ManiaPlanet are left to the game.
		if h.Type == "challenge" || strings.Contains(h.Title, "@") && h.Desc.Envir != "Stadium" {
			return errors.New("ist eine Map für " + game)
		}
		return nil
	}
	if h.Type != "challenge" {
		return errors.New("ist eine Map für " + game + ", nicht für Nations Forever oder United Forever")
	}
	if e := h.Desc.Envir; e != "" && e != "Stadium" && !r.united {
		return fmt.Errorf("ist eine Map für United Forever (Umgebung %s), dieser Server ist auf Nations Forever eingestellt", e)
	}
	if st, err := root.Stat(name); err == nil && st.Size() >= maxForeverTrack {
		return fmt.Errorf("passt zum Spiel, ist aber mit %d KB zu groß. Online nimmt es nur Maps unter 256 KB", (st.Size()+1023)/1024)
	}
	return nil
}

// unfit lists the uploaded maps that the server cannot play.
func (r trackRules) unfit(root *os.Root, files []string) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		if strings.HasPrefix(f, proto.TrackFolder+"/") {
			if err := r.check(root, filepath.FromSlash(f)); err != nil {
				out[f] = err.Error()
			}
		}
	}
	return out
}

func (h trackHead) entry(file string, forever bool) proto.TrackMap {
	m := proto.TrackMap{File: file, Name: cmp.Or(trackName(h.Ident.Name), path.Base(file)), Author: trackName(h.Ident.Author), Gold: h.Times.Gold}
	if len(h.Ident.Author) == 22 && !forever { // the number of an account
		m.Author = ""
	}
	return m
}

var (
	listEntry   = regexp.MustCompile(`(?s)[ \t]*<(?:map|challenge)>.*?</(?:map|challenge)>[ \t]*\r?\n?`)
	listFile    = regexp.MustCompile(`(?s)<file>(.*?)</file>`)
	listIdent   = regexp.MustCompile(`(?s)<ident>\s*(.*?)\s*</ident>`)
	listSetting = regexp.MustCompile(`(<!--\s*Default\s*:\s*)?<setting name="(S_\w+)" type="(\w+)" value="([^"]*)"\s*/>(\s*-->)?`)
	listEnd     = regexp.MustCompile(`</playlist>`)
)

// trackPlaylist is the file with the maps, the mode and its rules.
type trackPlaylist struct {
	dir, file, text string
	source          string
	rules           trackRules
	root            *os.Root // the folder of all maps
}

func (p *trackPlaylist) forever() bool { return p.source == proto.SourceForever }

func (a *Agent) openPlaylist(id int64, source string) (*trackPlaylist, error) {
	p := &trackPlaylist{dir: a.serverDir(id), file: proto.TrackMaps(source) + "/" + trackList, source: source, rules: a.trackRules(id, source)}
	p.text, _ = readConfig(p.dir, p.file)
	server, err := os.OpenRoot(p.dir)
	if err != nil {
		return nil, err
	}
	defer server.Close()
	p.root, err = server.OpenRoot(proto.TrackMaps(source))
	return p, err
}

func (p *trackPlaylist) ready() error {
	if !listEnd.MatchString(p.text) {
		return errors.New("Die Liste der Maps gibt es erst nach dem ersten Start des Servers")
	}
	return nil
}

func entryFile(entry string) string {
	if m := listFile.FindStringSubmatch(entry); m != nil {
		return slash(html.UnescapeString(strings.TrimSpace(m[1])))
	}
	return ""
}

func (p *trackPlaylist) state() proto.TrackState {
	var s proto.TrackState
	uids := map[string]bool{}
	for _, e := range listEntry.FindAllString(p.text, 5000) {
		f := entryFile(e)
		if f == "" {
			continue
		}
		h, _ := readTrackHead(p.root, f)
		if m := listIdent.FindStringSubmatch(e); m != nil {
			uids[m[1]] = true
		}
		s.Maps = append(s.Maps, h.entry(f, p.forever()))
	}
	s.Others = otherTracks(p.root, s.Maps, uids)
	if p.forever() {
		s.Modes = foreverModes
		s.Mode, _ = settings.Get(settings.Elem, p.text, "gameinfos>game_mode")
		for _, v := range foreverValues {
			if !strings.Contains(cmp.Or(v.modes, s.Mode), s.Mode) {
				continue
			}
			if x, ok := settings.Get(settings.Elem, p.text, "gameinfos>"+v.element); ok {
				if n, err := strconv.Atoi(x); err == nil && v.seconds {
					x = strconv.Itoa(n / 1000)
				}
				s.Values = append(s.Values, proto.TrackValue{Key: v.key, Label: v.label, Value: x})
			}
		}
	} else {
		s.Modes = slices.Clone(trackModes)
		name, _ := settings.Get(settings.Elem, p.text, "gameinfos>script_name")
		s.Mode = slash(name)
		if m := scriptMode.FindStringSubmatch(s.Mode); m != nil {
			s.Mode = m[1]
		}
		if s.Mode != "" && !slices.ContainsFunc(s.Modes, func(m proto.TrackMode) bool { return m.ID == s.Mode }) {
			s.Modes = append(s.Modes, proto.TrackMode{ID: s.Mode, Name: s.Mode})
		}
		for _, m := range listSetting.FindAllStringSubmatch(p.text, -1) {
			if label := trackLabels[m[2]]; label != "" {
				v := proto.TrackValue{Key: m[2], Label: label, Value: html.UnescapeString(m[4]), Bool: m[3] == "boolean"}
				if v.Bool {
					v.Value = strconv.FormatBool(m[4] == "1" || m[4] == "true")
				}
				s.Values = append(s.Values, v)
			}
		}
		sortTrackValues(s.Values)
	}
	s.Next = s.Mode
	return s
}

func (p *trackPlaylist) change(req proto.TrackAction) (skipped []string, err error) {
	switch req.Action {
	case "":
		return nil, nil
	case "add":
		skipped, err = p.add(req.Files)
	case "remove":
		err = p.remove(req.Files)
	case "mode":
		key, value := "gameinfos>game_mode", req.Mode
		known := foreverModes
		if !p.forever() {
			key, value, known = "gameinfos>script_name", fmt.Sprintf(scriptFormat, req.Mode), trackModes
		}
		if !slices.ContainsFunc(known, func(m proto.TrackMode) bool { return m.ID == req.Mode }) {
			return nil, errors.New("Diesen Modus gibt es nicht")
		}
		p.text, err = settings.Set(settings.Elem, p.text, "", key, value)
	case "values":
		err = p.values(req.Values)
	default:
		return nil, errors.New("Das geht nur, solange der Server läuft")
	}
	if err != nil {
		return skipped, err
	}
	return skipped, saveConfig(p.dir, p.file, p.text)
}

func (p *trackPlaylist) add(files []string) (skipped []string, err error) {
	uids := map[string]bool{}
	for _, e := range listEntry.FindAllString(p.text, -1) {
		if m := listIdent.FindStringSubmatch(e); m != nil {
			uids[m[1]] = true
		}
	}
	element := "map"
	if p.forever() {
		element = "challenge"
	}
	var b strings.Builder
	for _, f := range files {
		if f, err = cleanTrack(f); err != nil {
			return nil, err
		}
		h, _ := readTrackHead(p.root, f)
		err := p.rules.check(p.root, f)
		if err == nil && uids[h.Ident.UID] {
			err = errKnownTrack
		}
		if err != nil {
			skipped = append(skipped, path.Base(f)+": "+err.Error())
			continue
		}
		uids[h.Ident.UID] = true
		name := f
		if p.forever() {
			name = strings.ReplaceAll(f, "/", `\`)
		}
		fmt.Fprintf(&b, "\t<%[1]s>\n\t\t<file>%[2]s</file>\n\t\t<ident>%[3]s</ident>\n\t</%[1]s>\n", element, html.EscapeString(name), html.EscapeString(h.Ident.UID))
	}
	at := listEnd.FindStringIndex(p.text)[0]
	p.text = p.text[:at] + b.String() + p.text[at:]
	return skipped, nil
}

func (p *trackPlaylist) remove(files []string) error {
	left := 0
	text := listEntry.ReplaceAllStringFunc(p.text, func(e string) string {
		if slices.ContainsFunc(files, func(f string) bool { return strings.EqualFold(slash(f), entryFile(e)) }) {
			return ""
		}
		left++
		return e
	})
	if left == 0 {
		return errors.New("Mindestens eine Map muss bleiben")
	}
	p.text = text
	return nil
}

func (p *trackPlaylist) values(values map[string]string) error {
	if p.forever() {
		for _, v := range foreverValues {
			s, sent := values[v.key]
			if !sent {
				continue
			}
			n, err := v.parse(s)
			if err != nil {
				return err
			}
			if p.text, err = settings.Set(settings.Elem, p.text, "", "gameinfos>"+v.element, strconv.Itoa(n)); err != nil {
				return fmt.Errorf("%s: %w", v.label, err)
			}
		}
		return nil
	}
	var bad error
	p.text = listSetting.ReplaceAllStringFunc(p.text, func(e string) string {
		m := listSetting.FindStringSubmatch(e)
		s, sent := values[m[2]]
		if s = strings.TrimSpace(s); !sent {
			return e
		}
		var err error
		switch m[3] {
		case "boolean":
			s = map[bool]string{true: "1", false: "0"}[s == "true"]
		case "integer":
			_, err = strconv.Atoi(s)
		case "real":
			_, err = strconv.ParseFloat(s, 64)
		}
		if err != nil || len(s) > 500 {
			bad = fmt.Errorf("%s: „%s“ passt hier nicht, bitte eine Zahl angeben", cmp.Or(trackLabels[m[2]], m[2]), s)
			return e
		}
		if s == html.UnescapeString(m[4]) {
			return e
		}
		return fmt.Sprintf(`<setting name="%s" type="%s" value="%s"/>`, m[2], m[3], attr(s))
	})
	return bad
}

var errKnownTrack = errors.New("ist schon in der Liste")

// otherTracks lists the maps on the disk that are not in the list of the
// server. A copy of a map from the list is left out, the game refuses it.
func otherTracks(root *os.Root, have []proto.TrackMap, uids map[string]bool) []string {
	known := map[string]bool{}
	for _, m := range have {
		known[strings.ToLower(m.File)] = true
	}
	var out []string
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(path.Ext(p), trackSuffix) && !known[strings.ToLower(p)] {
			if h, err := readTrackHead(root, filepath.FromSlash(p)); err != nil || !uids[h.Ident.UID] {
				out = append(out, p)
			}
		}
		if len(out) >= 20000 {
			return fs.SkipAll
		}
		return nil
	})
	// The uploaded ones come first.
	strange := func(p string) int {
		if strings.HasPrefix(p, proto.TrackFolder+"/") {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b string) int { return strange(a) - strange(b) })
	return out[:min(len(out), 1000)]
}
