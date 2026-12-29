package slave

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Trackmania (2020) and Trackmania Forever. Maps, modes and players are
// changed through the remote control of the game, see gbx.go.

var (
	trackmaniaFile = "https://nadeo-download.cdn.ubi.com/trackmania/TrackmaniaServer_Latest.zip"
	// The last version, only offered without encryption. So its checksum is fixed.
	foreverFile = download{URL: "http://files2.trackmaniaforever.com/TrackmaniaServer_2011-02-21.zip",
		sha2: "dd021f49c3d58d45ee09f333015bdb35b19243a38fa65f202ca8a88fb6550c0b"}
	trackExchange   = "https://trackmania.exchange/mapgbx/"
	foreverExchange = "https://tmnf.exchange/trackgbx/"
)

const (
	trackList   = "MatchSettings/gsw.txt" // below the folder of all maps
	maxTrack    = 50 << 20
	trackSuffix = ".gbx"
)

func findTrackmania(_ context.Context, version string) (string, download, error) {
	if version != "" {
		return "", download{}, errors.New("Von Trackmania gibt es nur die neueste Version. Bitte das Feld leer lassen")
	}
	return "neueste", download{URL: trackmaniaFile, unchecked: true}, nil
}

func findForever(_ context.Context, version string) (string, download, error) {
	const last = "2011-02-21"
	if version != "" && version != last {
		return "", download{}, errors.New("Von Trackmania Forever gibt es nur die letzte Version, " + last)
	}
	return last, foreverFile, nil
}

func addTrackmaniaStart(_ context.Context, _ *Agent, root *os.Root, _ func(string, ...any)) error {
	return writeTrackStart(root, proto.SourceTrackmania, "UserData/Config")
}

func addForeverStart(_ context.Context, _ *Agent, root *os.Root, _ func(string, ...any)) error {
	return writeTrackStart(root, proto.SourceForever, "GameData/Config")
}

func writeTrackStart(root *os.Root, source, config string) error {
	if err := root.MkdirAll(proto.TrackMaps(source)+"/"+proto.TrackFolder, 0o750); err != nil {
		return err
	}
	b, err := scripts.ReadFile("scripts/trackmania.sh")
	if err != nil {
		return err
	}
	_ = root.Remove("gsw-start.sh") // it may be a link
	return root.WriteFile("gsw-start.sh", []byte(strings.Replace(string(b), "CONFIGFOLDER", config, 1)), 0o750)
}

// trackServer is a connection to one server.
type trackServer struct {
	*gbx
	forever bool
}

func dialTrack(port int, password string, forever bool) (*trackServer, error) {
	g, err := dialGBX(port)
	if err != nil {
		return nil, err
	}
	if _, err = g.call("Authenticate", "SuperAdmin", password); err == nil && !forever {
		_, err = g.call("SetApiVersion", "2013-04-16")
	}
	if err != nil {
		g.Close()
		return nil, err
	}
	return &trackServer{g, forever}, nil
}

// do calls a method that the two games name differently: Map in the new one is
// Challenge in the old one.
func (t *trackServer) do(method string, args ...any) (any, error) {
	if t.forever {
		method = strings.Replace(method, "Map", "Challenge", 1)
	}
	return t.call(method, args...)
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
func text(v any) string          { s, _ := v.(string); return s }

// slash is the spelling of file names that both games understand.
func slash(v any) string {
	return strings.TrimPrefix(strings.ReplaceAll(text(v), `\`, "/"), "\ufeff")
}

var trackColors = regexp.MustCompile(`(?i)\$(?:\$|[0-9a-f][0-9a-z]{0,2}|[lhp](?:\[[^\]]*\])?|[a-z<>])`)

// trackName removes the colors from a name.
func trackName(s string) string {
	s = trackColors.ReplaceAllStringFunc(s, func(m string) string {
		if m == "$$" {
			return "$"
		}
		return ""
	})
	return strings.TrimSpace(s)
}

var foreverModes = []proto.TrackMode{{ID: "0", Name: "Runden"}, {ID: "1", Name: "Zeitfahren"}, {ID: "2", Name: "Team"}, {ID: "3", Name: "Laps (Rundkurs)"}, {ID: "4", Name: "Stunts"}, {ID: "5", Name: "Cup"}}

var trackModes = []proto.TrackMode{{ID: "TimeAttack", Name: "Zeitfahren"}, {ID: "Rounds", Name: "Runden"}, {ID: "Cup", Name: "Cup"}, {ID: "Teams", Name: "Team"}, {ID: "Laps", Name: "Laps (Rundkurs)"}, {ID: "Knockout", Name: "Knockout"}}

const scriptFormat = "Trackmania/TM_%s_Online.Script.txt"

var scriptMode = regexp.MustCompile(`^Trackmania/TM_(\w+)_Online(?:\.Script\.txt)?$`)

// foreverValue is one rule of the old game. Its element in the match settings
// is changed as well, because the game saves only the rules in use.
type foreverValue struct {
	key, element, label string
	modes               string // the modes it is for, "" for all
	seconds             bool
}

func (v foreverValue) parse(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 || n > 1000000 {
		return 0, fmt.Errorf("%s: bitte eine Zahl ab 0 angeben", v.label)
	}
	if v.seconds {
		n *= 1000
	}
	return n, nil
}

var foreverValues = []foreverValue{
	{"TimeAttackLimit", "timeattack_limit", "Zeitlimit pro Map in Sekunden", "1", true},
	{"RoundsPointsLimit", "rounds_pointslimit", "Punkte bis zum Sieg", "0", false},
	{"RoundsForcedLaps", "rounds_forcedlaps", "Laps pro Runde (0 = wie die Map)", "0", false},
	{"TeamPointsLimit", "team_pointslimit", "Punkte bis zum Sieg", "2", false},
	{"TeamMaxPoints", "team_maxpoints", "Höchste Punktzahl pro Runde", "2", false},
	{"LapsNbLaps", "laps_nblaps", "Anzahl der Laps", "3", false},
	{"LapsTimeLimit", "laps_timelimit", "Zeitlimit in Sekunden (0 = keins)", "3", true},
	{"CupPointsLimit", "cup_pointslimit", "Punkte bis zum Finale", "5", false},
	{"CupRoundsPerChallenge", "cup_roundsperchallenge", "Runden pro Map", "5", false},
	{"CupNbWinners", "cup_nbwinners", "Anzahl der Sieger", "5", false},
	{"CupWarmUpDuration", "cup_warmupduration", "Aufwärmrunden", "5", false},
	{"AllWarmUpDuration", "allwarmupduration", "Aufwärmrunden", "01234", false},
	{"ChatTime", "chat_time", "Pause zwischen zwei Maps in Sekunden", "", true},
}

// trackLabels are the rules of the new game in German. Others keep the
// description of the game.
var trackLabels = map[string]string{
	"S_TimeLimit": "Zeitlimit in Sekunden", "S_ChatTime": "Pause zwischen zwei Maps in Sekunden", "S_ForceLapsNb": "Laps vorgeben (-1 = wie die Map)",
	"S_InfiniteLaps": "Endlos viele Laps", "S_EnableJoinLeaveNotifications": "Melden, wer kommt und geht", "S_WarmUpNb": "Anzahl der Aufwärmrunden",
	"S_WarmUpDuration": "Dauer einer Aufwärmrunde in Sekunden", "S_WarmUpTimeout": "Wartezeit nach dem Ersten im Aufwärmen in Sekunden",
	"S_PointsLimit": "Punkte bis zum Sieg", "S_FinishTimeout": "Wartezeit nach dem Ersten in Sekunden (-1 = automatisch)", "S_RoundsPerMap": "Runden pro Map",
	"S_MapsPerMatch": "Maps pro Match", "S_PointsRepartition": "Punkte je Platz, mit Komma getrennt", "S_NbOfWinners": "Anzahl der Sieger",
	"S_MaxPointsPerRound": "Höchste Punktzahl pro Runde", "S_PointsGap": "Nötiger Punktevorsprung", "S_UseTieBreak": "Entscheidungsrunde bei Gleichstand",
	"S_UseAlternateRules": "Andere Punkteregeln", "S_UseCustomPointsRepartition": "Eigene Punkte je Platz benutzen", "S_CumulatePoints": "Punkte über mehrere Maps sammeln",
	"S_DisableGiveUp": "Aufgeben verbieten", "S_EliminatedPlayersNbRanks": "Ab wie vielen Spielern mehr als einer ausscheidet", "S_RoundsWithoutElimination": "Runden ohne Ausscheiden",
}

func plainValue(v any) string {
	switch v := v.(type) {
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// typed gives a new value the type of the old one.
func typed(value string, old any) (any, error) {
	var v any
	var err error
	switch old.(type) {
	case int:
		v, err = strconv.Atoi(value)
	case float64:
		v, err = strconv.ParseFloat(value, 64)
	case bool:
		v, err = strconv.ParseBool(value)
	default:
		return value, nil
	}
	if err != nil {
		return nil, fmt.Errorf("„%s“ passt hier nicht, bitte eine Zahl angeben", value)
	}
	return v, nil
}

// maps also returns the numbers that the game gives to maps.
func (t *trackServer) maps() ([]proto.TrackMap, map[string]bool, error) {
	var out []proto.TrackMap
	uids := map[string]bool{}
	for len(out) < 5000 {
		r, err := t.do("GetMapList", 200, len(out))
		if err != nil {
			var game gbxError
			if len(out) > 0 && errors.As(err, &game) { // behind the end of the list
				break
			}
			return nil, nil, err
		}
		list, _ := r.([]any)
		for _, x := range list {
			m := asMap(x)
			uids[text(m["UId"])] = true
			gold, _ := m["GoldTime"].(int)
			author := text(m["Author"])
			if len(author) == 22 && !t.forever { // the number of an account
				author = ""
			}
			out = append(out, proto.TrackMap{File: slash(m["FileName"]), Name: trackName(text(m["Name"])), Gold: gold,
				Author: trackName(cmp.Or(text(m["AuthorNickname"]), author))})
		}
		if len(list) < 200 {
			break
		}
	}
	return out, uids, nil
}

func (t *trackServer) players() ([]proto.TrackPlayer, error) {
	args := []any{250, 0}
	if t.forever {
		args = append(args, 1)
	}
	r, err := t.call("GetPlayerList", args...)
	if err != nil {
		return nil, err
	}
	var out []proto.TrackPlayer
	list, _ := r.([]any)
	for _, x := range list {
		p := asMap(x)
		if id, _ := p["PlayerId"].(int); id == 0 && !t.forever {
			continue // the server itself
		}
		out = append(out, proto.TrackPlayer{Login: text(p["Login"]), Name: trackName(text(p["NickName"]))})
	}
	return out, nil
}

func (t *trackServer) state(folder *os.Root) (proto.TrackState, error) {
	var s proto.TrackState
	have, uids, err := t.maps()
	if err != nil {
		return s, err
	}
	s.Maps, s.Others = have, otherTracks(folder, have, uids)
	if s.Players, err = t.players(); err != nil {
		return s, err
	}
	if r, err := t.do("GetCurrentMapInfo"); err == nil { // none while a map loads
		s.Current = slash(asMap(r)["FileName"])
	}
	if t.forever {
		s.Modes = foreverModes
		now, err := t.call("GetCurrentGameInfo", 1)
		if err != nil {
			return s, err
		}
		next, err := t.call("GetNextGameInfo", 1)
		if err != nil {
			return s, err
		}
		s.Mode, s.Next = plainValue(asMap(now)["GameMode"]), plainValue(asMap(next)["GameMode"])
		for _, v := range foreverValues {
			if !strings.Contains(cmp.Or(v.modes, s.Next), s.Next) {
				continue
			}
			value := asMap(next)[v.key]
			if n, ok := value.(int); ok && v.seconds {
				value = n / 1000
			}
			s.Values = append(s.Values, proto.TrackValue{Key: v.key, Label: v.label, Value: plainValue(value)})
		}
		return s, nil
	}
	s.Modes = slices.Clone(trackModes)
	r, err := t.call("GetScriptName")
	if err != nil {
		return s, err
	}
	mode := func(v any) string {
		name := slash(v)
		if m := scriptMode.FindStringSubmatch(name); m != nil {
			name = m[1]
		}
		if name != "" && !slices.ContainsFunc(s.Modes, func(m proto.TrackMode) bool { return m.ID == name }) {
			s.Modes = append(s.Modes, proto.TrackMode{ID: name, Name: name})
		}
		return name
	}
	s.Mode, s.Next = mode(asMap(r)["CurrentValue"]), mode(asMap(r)["NextValue"])
	info, err := t.call("GetModeScriptInfo")
	if err != nil {
		return s, err
	}
	now, err := t.call("GetModeScriptSettings")
	if err != nil {
		return s, err
	}
	params, _ := asMap(info)["ParamDescs"].([]any)
	for _, x := range params {
		p := asMap(x)
		key, desc := text(p["Name"]), text(p["Desc"])
		value, ok := asMap(now)[key]
		if !ok || desc == "<hidden>" {
			continue
		}
		_, isBool := value.(bool)
		desc = strings.TrimFunc(desc, func(r rune) bool { return r < 32 || r >= 0x80 && r < 0xa0 })
		s.Values = append(s.Values, proto.TrackValue{Key: key, Label: cmp.Or(trackLabels[key], desc, key), Value: plainValue(value), Bool: isBool})
	}
	sortTrackValues(s.Values)
	return s, nil
}

// sortTrackValues puts the most important rules first.
func sortTrackValues(values []proto.TrackValue) {
	slices.SortStableFunc(values, func(a, b proto.TrackValue) int {
		first := func(v proto.TrackValue) int {
			if i := slices.Index([]string{"S_TimeLimit", "S_PointsLimit", "S_RoundsPerMap"}, v.Key); i >= 0 {
				return i
			}
			return 9
		}
		return first(a) - first(b)
	})
}

// cleanTrack accepts only names of maps inside the folder of all maps.
func cleanTrack(name string) (string, error) {
	p := path.Clean(slash(name))
	if !filepath.IsLocal(p) || !strings.EqualFold(path.Ext(p), trackSuffix) {
		return "", errors.New("Das ist keine Map. Maps enden auf .Map.Gbx oder .Challenge.Gbx")
	}
	return p, nil
}

// trackProblems translates why the game refuses a map.
var trackProblems = []struct{ says, means string }{
	{"already added", errKnownTrack.Error()},
	{"lightmap", "ist veraltet, das Spiel nimmt sie erst, wenn sie im Map-Editor neu berechnet und gespeichert ist"},
	{"unknown", "ist keine Map für dieses Spiel oder beschädigt"},
	{"corrupted", "ist beschädigt oder keine Map"},
	{"size exceeds", "ist zu groß für das Spiel"},
	{"not found", "wird vom Spiel nicht gefunden"},
}

func trackProblem(err error) string {
	for _, p := range trackProblems {
		if strings.Contains(strings.ToLower(err.Error()), p.says) {
			return p.means
		}
	}
	return err.Error()
}

// change also returns the maps that the game refused, with the reason.
func (t *trackServer) change(a *Agent, id int64, req proto.TrackAction) (skipped []string, err error) {
	if req.Action != "add" {
		return nil, t.apply(a, id, req)
	}
	end := time.Now().Add(time.Minute)
	for i, f := range req.Files {
		if time.Now().After(end) {
			skipped = append(skipped, fmt.Sprintf("%d weitere Maps: das dauert zu lange, bitte noch einmal hinzufügen", len(req.Files)-i))
			break
		}
		if f, err = cleanTrack(f); err != nil {
			return nil, err
		}
		if _, err := t.do("AddMap", f); err != nil {
			var game gbxError
			if !errors.As(err, &game) {
				return nil, err
			}
			skipped = append(skipped, path.Base(f)+": "+trackProblem(err))
		}
	}
	return skipped, t.save(a, id)
}

func (t *trackServer) apply(a *Agent, id int64, req proto.TrackAction) error {
	var err error
	switch req.Action {
	case "next":
		_, err = t.do("NextMap")
		return err
	case "restart":
		_, err = t.do("RestartMap")
		return err
	case "kick":
		_, err = t.call("Kick", req.Login, "")
		return err
	case "ban": // also after a restart of the server
		_, err = t.call("BanAndBlackList", req.Login, "", true)
		return err
	case "unban":
		_, _ = t.call("UnBan", req.Login) // fails if only the lasting list knows the player
		if _, err = t.call("UnBlackList", req.Login); err == nil {
			_, err = t.call("SaveBlackList", "") // or the ban comes back with the next start
		}
		return err
	case "say":
		_, err = t.call("ChatSendServerMessage", req.Text)
		return err
	case "play": // this map now
		for _, f := range req.Files[:min(1, len(req.Files))] {
			if f, err = cleanTrack(f); err != nil {
				return err
			}
			if _, err = t.do("ChooseNextMap", f); err != nil {
				return err
			}
			_, err = t.do("NextMap")
		}
		return err
	case "remove":
		have, _, err := t.maps()
		if err != nil {
			return err
		}
		if len(req.Files) >= len(have) {
			return errors.New("Mindestens eine Map muss bleiben")
		}
		for _, f := range req.Files {
			if f, err = cleanTrack(f); err != nil {
				return err
			}
			if _, err := t.do("RemoveMap", f); err != nil {
				return fmt.Errorf("%s: %w", path.Base(f), err)
			}
		}
	case "mode":
		if t.forever {
			_, err = t.setForever(func(m map[string]any) error {
				v, err := typed(req.Mode, 0)
				if n, _ := v.(int); err != nil || n < 0 || n >= len(foreverModes) {
					return errors.New("Diesen Modus gibt es nicht")
				}
				m["GameMode"] = v
				return nil
			})
		} else {
			if !slices.ContainsFunc(trackModes, func(m proto.TrackMode) bool { return m.ID == req.Mode }) {
				return errors.New("Diesen Modus gibt es nicht")
			}
			_, err = t.call("SetScriptName", fmt.Sprintf(scriptFormat, req.Mode))
		}
	case "values":
		err = t.setValues(req.Values)
	default:
		return errors.New("Diese Aktion gibt es nicht")
	}
	if err != nil {
		return err
	}
	return t.save(a, id)
}

func (t *trackServer) setForever(edit func(map[string]any) error) (map[string]any, error) {
	r, err := t.call("GetNextGameInfo", 1)
	if err != nil {
		return nil, err
	}
	m := asMap(r)
	if err := edit(m); err != nil {
		return nil, err
	}
	_, err = t.call("SetGameInfos", m)
	return m, err
}

func (t *trackServer) setValues(values map[string]string) error {
	if t.forever {
		_, err := t.setForever(func(m map[string]any) error {
			for _, v := range foreverValues {
				s, sent := values[v.key]
				if !sent {
					continue
				}
				n, err := v.parse(s)
				if err != nil {
					return err
				}
				m[v.key] = n
			}
			return nil
		})
		return err
	}
	r, err := t.call("GetModeScriptSettings")
	if err != nil {
		return err
	}
	changed := map[string]any{}
	for k, old := range asMap(r) {
		s, sent := values[k]
		if s = strings.TrimSpace(s); !sent || s == plainValue(old) {
			continue
		}
		if len(s) > 500 {
			return errors.New("Der Wert ist zu lang")
		}
		if changed[k], err = typed(s, old); err != nil {
			return fmt.Errorf("%s: %w", cmp.Or(trackLabels[k], k), err)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	_, err = t.call("SetModeScriptSettings", changed)
	return err
}

// save writes the playlist for the next start. The game saves the mode in use,
// so a new mode is put into the file.
func (t *trackServer) save(a *Agent, id int64) error {
	if _, err := t.call("SaveMatchSettings", trackList); err != nil {
		return err
	}
	source := proto.SourceTrackmania
	if t.forever {
		source = proto.SourceForever
	}
	file := proto.TrackMaps(source) + "/" + trackList
	content, err := readConfig(a.serverDir(id), file)
	if err != nil {
		return err
	}
	var set []proto.Setting
	put := func(element, value string) {
		key := "gameinfos>" + element
		if _, ok := settings.Get(settings.Elem, content, key); ok {
			set = append(set, proto.Setting{Path: file, Format: settings.Elem, Key: key, Value: value})
		}
	}
	if t.forever {
		r, err := t.call("GetNextGameInfo", 1)
		if err != nil {
			return err
		}
		m := asMap(r)
		put("game_mode", plainValue(m["GameMode"]))
		for _, v := range foreverValues {
			put(v.element, plainValue(m[v.key]))
		}
	} else {
		r, err := t.call("GetScriptName")
		if err != nil {
			return err
		}
		put("script_name", slash(asMap(r)["NextValue"]))
	}
	return applySettings(a.serverDir(id), set)
}

// loadTrack loads a map from Trackmania Exchange and returns its name for the game.
func (a *Agent) loadTrack(ctx context.Context, id int64, source string, number int) (string, error) {
	address := trackExchange
	if source == proto.SourceForever {
		address = foreverExchange
	}
	resp, err := get(ctx, address+strconv.Itoa(number))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	name, err := downloadName(resp)
	if err != nil {
		return "", err
	}
	if name, err = cleanTrack(name); err != nil {
		return "", err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTrack+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxTrack || !strings.HasPrefix(string(data), "GBX") {
		return "", errors.New("Trackmania Exchange hat keine Map geliefert")
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return "", err
	}
	defer root.Close()
	folder := proto.TrackMaps(source) + "/" + proto.TrackFolder
	if err := root.MkdirAll(folder, 0o750); err != nil {
		return "", err
	}
	name = strconv.Itoa(number) + " " + name // two maps may have the same name
	tmp := folder + "/" + name + ".neu"
	_ = root.Remove(tmp)
	if err := root.WriteFile(tmp, data, 0o640); err != nil {
		return "", err
	}
	return proto.TrackFolder + "/" + name, root.Rename(tmp, folder+"/"+name)
}

func (a *Agent) trackmania(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.TrackAction
	if !decode(w, r, &req) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, "Der Server ist gerade beschäftigt")
		return
	}
	if req.Exchange > 0 && req.Action == "add" {
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		name, err := a.loadTrack(ctx, id, req.Source, req.Exchange)
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		req.Files = []string{name}
	}
	list, err := a.openPlaylist(id, req.Source)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	defer list.root.Close()
	if a.runner.State(id) != proto.StateRunning {
		if err := list.ready(); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		skipped, err := list.change(req)
		if err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		s := list.state()
		s.Skipped, s.Unfit = skipped, list.rules.unfit(list.root, s.Others)
		reply(w, s)
		return
	}
	t, err := dialTrack(a.trackPort(id, req.Port), req.Password, req.Source == proto.SourceForever)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	defer t.Close()
	var skipped, refused []string
	if req.Action == "add" { // the game gives reasons that say little
		req.Files = slices.DeleteFunc(req.Files, func(f string) bool {
			if f, err = cleanTrack(f); err == nil {
				err = list.rules.check(list.root, f)
			}
			if err != nil {
				refused = append(refused, path.Base(f)+": "+err.Error())
			}
			return err != nil
		})
	}
	if req.Action != "" && (req.Action != "add" || len(req.Files) > 0) {
		if skipped, err = t.change(a, id, req); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
	}
	skipped = append(refused, skipped...)
	s, err := t.state(list.root)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	s.Skipped, s.Unfit = skipped, list.rules.unfit(list.root, s.Others)
	reply(w, s)
}

var trackListens = regexp.MustCompile(`Listening for xml-rpc commands on port (\d+)`)

// trackPort is the port the game really uses. It takes the next one if its own
// is not free.
func (a *Agent) trackPort(id int64, port int) int {
	f, err := os.OpenFile(filepath.Join(a.logDir(id), "server.log"), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return port
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64<<10)) // it is one of the first lines
	if m := trackListens.FindSubmatch(b); m != nil {
		if n, _ := strconv.Atoi(string(m[1])); n >= port && n < port+10 {
			return n
		}
	}
	return port
}

func (a *Agent) trackPlayers(id int64, port int, password string) (players, slots int, err error) {
	// The methods used here have the same names in both games.
	t, err := dialTrack(a.trackPort(id, port), password, true)
	if err != nil {
		return 0, 0, err
	}
	defer t.Close()
	list, err := t.call("GetPlayerList", 250, 0)
	if err != nil {
		return 0, 0, err
	}
	all, _ := list.([]any)
	for _, x := range all {
		// The new game lists the server itself with a flag for servers.
		if flags, _ := asMap(x)["Flags"].(int); flags/100000%10 == 1 {
			continue
		}
		players++
	}
	r, err := t.call("GetMaxPlayers")
	slots, _ = asMap(r)["CurrentValue"].(int)
	return players, slots, err
}
