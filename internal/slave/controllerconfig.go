package slave

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// The settings of a controller and of each of its plugins. XAseco and Trakman
// have files for them. PyPlanet keeps them in its database, there a small app
// of ours writes them into a file and applies the changes.

const (
	pyplanetState   = controllerDir + "/pyplanet/einstellungen.json"
	pyplanetChanges = controllerDir + "/pyplanet/aenderungen.json"
	appPrefix       = "app:"
	groupGeneral    = "Allgemein"
	groupPlugins    = "Plugins"
	groupView       = "Anzeigen im Spiel"
)

var formFormats = map[string]string{".xml": settings.FormXML, ".php": settings.FormPHP, ".js": settings.FormJS, ".json": settings.FormJS}

// managed are values that the web interface writes at every start.
var managed = map[string]*regexp.Regexp{
	"xaseco/config.xml":        regexp.MustCompile(`^(aseco > masteradmins > |tmserver > (login|password|port|ip)$)`),
	"xaseco/localdatabase.xml": regexp.MustCompile(`^mysql_`),
	"xaseco/dedimania.xml":     regexp.MustCompile(`^masterserver_account`),
}

var xasecoFiles = map[string]string{
	"config.xml": "XAseco: Farben, Meldungen und Grundeinstellungen", "includes/rasp.settings.php": "RASP: Funktionen, Karma und Jukebox", "rasp.xml": "RASP: Meldungen",
	"includes/votes.config.php": "Abstimmungen im Chat", "includes/jfreu.config.php": "Jfreu, Verwaltung und Rangbeschränkung", "localdatabase.xml": "Lokale Rekorde",
	"dedimania.xml": "Dedimania", "autotime.xml": "Zeitlimit passend zur Länge der Map", "musicserver.xml": "Musikserver", "matchsave.xml": "Matchsave",
	"adminops.xml": "Rechte von Admins und Operatoren", "access.xml": "Zugriff nach Land",
}

// Files that nobody sets up, mostly numbers and addresses of pictures.
var hiddenFiles = regexp.MustCompile(`^xaseco/(plugins|bannedips|html|text)\.|/(FlagIcons|Icons|ComponentIds|UtilIds)\.js$|/test_widgets/`)

func (a *Agent) controllerFiles(id int64, c *controller) []proto.ControllerFile {
	base := controllerDir + "/" + c.name
	var out []proto.ControllerFile
	add := func(p, label, group string) {
		if len(out) < 500 && !hiddenFiles.MatchString(c.name+"/"+p) {
			out = append(out, proto.ControllerFile{Path: p, Label: label, Group: group})
		}
	}
	names := map[string]string{}
	for _, s := range a.pluginsOf(id, c) {
		names[s.ID] = strings.TrimPrefix(s.Label, ownLabel)
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return nil
	}
	defer root.Close()
	files := root.FS()
	switch c.name {
	case "xaseco":
		for _, glob := range []string{"*.xml", "includes/*settings*.php", "includes/*config*.php"} {
			found, _ := fs.Glob(files, base+"/"+glob)
			for _, f := range found {
				p := strings.TrimPrefix(f, base+"/")
				label, group := xasecoFiles[p], groupGeneral
				if label == "" {
					label, group = path.Base(p), groupPlugins
				}
				add(p, label, group)
			}
		}
	case "trakman":
		for p, label := range map[string]string{"Config.js": "Trakman: Grundeinstellungen", "Messages.js": "Trakman: Meldungen", "PrefixesAndPalette.js": "Farben und Vorsätze", "Titles.js": "Titel der Spieler"} {
			add("built/config/"+p, label, groupGeneral)
		}
		_ = fs.WalkDir(files, base+"/built/plugins", func(f string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			p := strings.TrimPrefix(f, base+"/")
			name, inside, _ := strings.Cut(strings.TrimPrefix(p, "built/plugins/"), "/")
			low := strings.ToLower(inside)
			if !strings.HasSuffix(low, "config.js") && !(strings.HasPrefix(low, "config/") && strings.HasSuffix(low, ".js")) {
				return nil
			}
			label, group := names[name], groupPlugins
			if label == "" {
				label = strings.ReplaceAll(name, "_", " ")
			}
			if part := configSuffix.ReplaceAllString(path.Base(p), ""); part != "" {
				label += ": " + part
			}
			if name == "ui" || strings.HasPrefix(low, "ui/") {
				group = groupView
				label = strings.TrimPrefix(label, "ui: ")
			}
			add(p, label, group)
			return nil
		})
	case "pyplanet":
		apps := map[string]bool{}
		for _, s := range a.pyplanetSettings(id) {
			if !apps[s.App] {
				apps[s.App] = true
				label := names[s.App]
				if label == "" {
					label = strings.ReplaceAll(s.App, "_", " ")
				}
				if s.App == "" {
					label = "PyPlanet"
				}
				add(appPrefix+s.App, label, map[bool]string{true: groupGeneral, false: groupPlugins}[s.App == ""])
			}
		}
		found, _ := fs.Glob(files, base+"/settings/*.json")
		for _, f := range found {
			add(strings.TrimPrefix(f, base+"/"), path.Base(f), groupPlugins)
		}
	}
	order := []string{groupGeneral, groupPlugins, groupView}
	slices.SortStableFunc(out, func(x, y proto.ControllerFile) int {
		if d := slices.Index(order, x.Group) - slices.Index(order, y.Group); d != 0 {
			return d
		}
		return strings.Compare(strings.ToLower(x.Label), strings.ToLower(y.Label))
	})
	return out
}

var configSuffix = regexp.MustCompile(`(?i)\.?(config)?\.js$`)

// configOf reads one of the files as a form.
func (a *Agent) configOf(id int64, c *controller, file string) ([]settings.FormItem, string, error) {
	s, err := readText(a.serverDir(id), controllerDir+"/"+c.name+"/"+file)
	if err != nil {
		return nil, "", err
	}
	items, err := settings.Form(formFormats[strings.ToLower(path.Ext(file))], s)
	hide := managed[c.name+"/"+file]
	if name, ok := strings.CutSuffix(strings.TrimPrefix(file, "built/plugins/"), "/Config.js"); ok && c.name == "trakman" {
		if slices.ContainsFunc(c.switches, func(s proto.TrackSwitch) bool { return s.ID == name }) {
			hide = regexp.MustCompile(`^isEnabled$`)
		}
	}
	if hide != nil {
		items = slices.DeleteFunc(items, func(it settings.FormItem) bool { return hide.MatchString(it.ID) })
	}
	return items, s, err
}

func (a *Agent) getControllerConfig(w http.ResponseWriter, r *http.Request, id int64) {
	c := a.controllerOf(id)
	if c == nil {
		fail(w, http.StatusConflict, "Es ist kein Controller installiert")
		return
	}
	res := proto.ControllerConfig{Files: a.controllerFiles(id, c), File: r.URL.Query().Get("file")}
	known := slices.ContainsFunc(res.Files, func(f proto.ControllerFile) bool { return f.Path == res.File })
	switch {
	case !known:
		res.File = ""
	case strings.HasPrefix(res.File, appPrefix):
		for _, s := range a.pyplanetSettings(id) {
			if appPrefix+s.App == res.File {
				res.Items = append(res.Items, s.item())
			}
		}
	default:
		items, _, err := a.configOf(id, c, res.File)
		if err != nil {
			res.Problem = err.Error()
		}
		for _, it := range items {
			res.Items = append(res.Items, proto.ControllerItem{ID: it.ID, Section: it.Section, Key: it.Key, Value: it.Value, Hint: it.Hint, Kind: it.Kind})
		}
		if p, err := cleanPath(controllerDir + "/" + c.name + "/" + res.File); err == nil {
			res.Edit = p
		}
	}
	reply(w, res)
}

func (a *Agent) saveControllerConfig(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.ControllerSave
	if !decode(w, r, &req) {
		return
	}
	c := a.controllerOf(id)
	if c == nil || !slices.ContainsFunc(a.controllerFiles(id, c), func(f proto.ControllerFile) bool { return f.Path == req.File }) {
		fail(w, http.StatusConflict, "Diese Einstellungen gibt es nicht mehr")
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	a.controllerMu.Lock()
	defer a.controllerMu.Unlock()
	err := func() error {
		if app, ok := strings.CutPrefix(req.File, appPrefix); ok {
			return a.changePyplanet(id, app, req.Values)
		}
		items, content, err := a.configOf(id, c, req.File)
		if err != nil {
			return err
		}
		for k := range req.Values {
			if !slices.ContainsFunc(items, func(it settings.FormItem) bool { return it.ID == k }) {
				return errors.New("die Datei hat sich inzwischen geändert, bitte die Seite neu laden")
			}
		}
		n, err := settings.SetForm(formFormats[strings.ToLower(path.Ext(req.File))], content, req.Values)
		if err != nil || n == content {
			return err
		}
		return a.putFile(id, controllerDir+"/"+c.name+"/"+req.File, n)
	}()
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- PyPlanet ---

type pyplanetSetting struct {
	App, Key, Name, Category, Description, Type, Default, Value string
	Choices                                                     []string
}

// pyplanetSettings are the last known ones, with the changes that wait.
func (a *Agent) pyplanetSettings(id int64) []pyplanetSetting {
	var all []pyplanetSetting
	s, err := readText(a.serverDir(id), pyplanetState)
	if err != nil || json.Unmarshal([]byte(s), &all) != nil {
		return nil
	}
	waiting := a.pyplanetWaiting(id)
	for i, s := range all {
		if v, ok := waiting[s.App][s.Key]; ok {
			if v == "" {
				v = s.Default
			}
			all[i].Value = v
		}
	}
	return all[:min(len(all), 2000)]
}

func (a *Agent) pyplanetWaiting(id int64) map[string]map[string]string {
	out := map[string]map[string]string{}
	if s, err := readText(a.serverDir(id), pyplanetChanges); err == nil {
		_ = json.Unmarshal([]byte(s), &out)
	}
	return out
}

func (s pyplanetSetting) item() proto.ControllerItem {
	it := proto.ControllerItem{ID: s.Key, Section: s.Category, Key: s.Name, Value: s.Value, Hint: plainTrackText(s.Description), Kind: settings.KindText, Choices: s.Choices}
	switch s.Type {
	case "boolean":
		it.Kind = settings.KindBool
	case "integer", "float":
		it.Kind = settings.KindNumber
	}
	if s.Default != "" && s.Default != s.Value {
		it.Hint = strings.TrimSpace(it.Hint + " (Vorgabe: " + s.Default + ")")
	}
	return it
}

// plainTrackText removes line breaks and codes for colors.
func plainTrackText(s string) string {
	return strings.Join(strings.Fields(trackName(s)), " ")
}

func (a *Agent) changePyplanet(id int64, app string, values map[string]string) error {
	waiting := a.pyplanetWaiting(id)
	if waiting[app] == nil {
		waiting[app] = map[string]string{}
	}
	known := a.pyplanetSettings(id)
	changed := false
	for k, v := range values {
		i := slices.IndexFunc(known, func(s pyplanetSetting) bool { return s.App == app && s.Key == k })
		if i < 0 {
			return errors.New("diese Einstellung gibt es nicht mehr, bitte die Seite neu laden")
		}
		s := known[i]
		if v == s.Value {
			continue
		}
		if err := s.check(v); err != nil {
			return err
		}
		waiting[app][k], changed = v, true
	}
	if !changed {
		return nil
	}
	b, _ := json.Marshal(waiting)
	return a.putFile(id, pyplanetChanges, string(b))
}

func (s pyplanetSetting) check(v string) error {
	if len(v) > 5000 || strings.ContainsRune(v, 0) {
		return fmt.Errorf("%s: das ist zu lang", s.Name)
	}
	if v == "" { // back to the default
		return nil
	}
	if len(s.Choices) > 0 && !slices.Contains(s.Choices, v) {
		return fmt.Errorf("%s: diese Auswahl gibt es nicht", s.Name)
	}
	ok := true
	switch s.Type {
	case "boolean":
		ok = v == "true" || v == "false"
	case "integer":
		ok = regexp.MustCompile(`^-?\d{1,15}$`).MatchString(v)
	case "float":
		ok = regexp.MustCompile(`^-?\d{1,15}(\.\d+)?$`).MatchString(v)
	case "list":
		var x []any
		ok = json.Unmarshal([]byte(v), &x) == nil
	case "dict":
		var x map[string]any
		ok = json.Unmarshal([]byte(v), &x) == nil
	}
	if !ok {
		return fmt.Errorf("%s: dieser Wert passt nicht", s.Name)
	}
	return nil
}
