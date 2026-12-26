package master

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/cmdline"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

const (
	noFile      = "Die Datei gibt es noch nicht" // answer of the slave
	maxFound    = 400                            // values listed from files without a description
	firstFields = "Wichtigste Einstellungen"
	gameName    = "Servername im Spiel"
	nameField   = "servername" // form field for {NAME} in the start command
)

type fieldView struct {
	Name    string // form field name
	Label   string
	Hint    string
	Value   string
	Empty   string // placeholder, the default of the game
	Number  bool
	Options []option
	Missing bool // the file does not exist yet

	def games.Field
}

// Key is shown to the search field, so that the names in the files work too.
func (f fieldView) Key() string { return f.def.Key }

type option struct {
	Value, Label string
	Selected     bool
}

type fieldGroup struct {
	Name   string
	Fields []fieldView
}

// managed are values the interface sets itself: ports, slots, remote console.
var managed = regexp.MustCompile(`Port$|PORT$|(^|[_.\-])port$|(?i)(query|server|game|bind|rcon|http|udp|tcp|steam|web|listen)_?port$|(^|[_.\-])ip$|bind_?(ip|address)$|rcon_?enabled$|max[_\-]?(players|clients)$`)

func splitKey(key string) (section, name string) {
	if s, n, ok := strings.Cut(key, "|"); ok {
		return s, n
	}
	return "", key
}

// removable formats can go back to the default of the game.
func removable(f games.Field) bool {
	switch f.Format {
	case games.Arg, games.Prefix, settings.Cfg, settings.Ini, settings.SQM:
		return true
	}
	return false
}

func inCommand(format string) bool {
	return format == games.Arg || format == games.Prefix || format == games.Flag || format == games.Map
}

func commandValue(command string, f games.Field) (string, bool) {
	switch f.Format {
	case games.Arg:
		return cmdline.Arg(command, f.Key)
	case games.Prefix:
		return cmdline.Prefix(command, f.Key)
	case games.Map:
		return cmdline.Map(command)
	}
	if cmdline.HasFlag(command, f.Key) {
		return "1", true
	}
	return "", false
}

func setCommandValue(command string, f games.Field, value string) (string, error) {
	switch f.Format {
	case games.Arg:
		if value == "" {
			return cmdline.RemoveArg(command, f.Key), nil
		}
		return cmdline.SetArg(command, f.Key, value)
	case games.Prefix:
		return cmdline.SetPrefix(command, f.Key, value)
	case games.Map:
		return cmdline.SetMap(command, value)
	}
	return cmdline.SetFlag(command, f.Key, value != ""), nil
}

// options builds the choices of a field. set says whether the file has it.
func options(def games.Field, value string, set bool) []option {
	var out []option
	known := false
	standard := ""
	empty := false
	for _, o := range def.Options {
		v, label, _ := strings.Cut(o, "|")
		sel := strings.EqualFold(v, value) && (set || v == "")
		known, empty = known || sel, empty || v == ""
		if strings.EqualFold(v, def.Def) && def.Def != "" {
			standard = " (" + label + ")"
		}
		out = append(out, option{v, label, sel})
	}
	if !empty && (!set || removable(def)) {
		out = slices.Insert(out, 0, option{"", "Standard" + standard, !set})
		known = known || !set
	}
	if !known {
		out = slices.Insert(out, 0, option{value, "unverändert " + value, true})
	}
	return out
}

// fields reads the current values of the settings form.
func (w *Web) fields(v serverRow) ([]fieldGroup, error) {
	files := map[string]*string{} // nil: not there
	read := func(file string) (*string, error) {
		file = expandID(v, file)
		if c, ok := files[file]; ok {
			return c, nil
		}
		var f proto.File
		err := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/file?path="+url.QueryEscape(file), nil, &f)
		switch {
		case err == nil:
			files[file] = &f.Content
		case err.Error() == noFile:
			files[file] = nil
		default:
			return nil, err
		}
		return files[file], nil
	}
	var out []fieldGroup
	add := func(group string, f fieldView) {
		if group == "" {
			group = firstFields
		}
		i := slices.IndexFunc(out, func(g fieldGroup) bool { return g.Name == group })
		if i < 0 {
			i = len(out)
			out = append(out, fieldGroup{Name: group})
		}
		out[i].Fields = append(out[i].Fields, f)
	}
	known := map[string]bool{} // file, section and key; without a section for all sections
	id := func(file, section, key string) string {
		return file + "\x00" + strings.ToLower(section) + "\x00" + strings.ToLower(key)
	}
	for _, p := range append(slices.Clone(v.Game.PortSettings), slotSetting(v.Game)...) {
		section, key := splitKey(p.Key)
		known[id(p.File, section, key)] = true
	}
	named := false // there is a field for the name in the game
	for i, def := range v.Game.Fields {
		f := fieldView{Name: "f" + strconv.Itoa(i), Label: def.Label, Number: def.Number, Empty: def.Def, def: def}
		set := false
		if inCommand(def.Format) {
			f.Value, set = commandValue(v.Command, def)
			if f.Value == "{NAME}" {
				f.Value = v.GameName
			}
		} else {
			known[id(def.File, def.Section, def.Key)] = true
			content, err := read(def.File)
			if err != nil {
				return nil, err
			}
			if content != nil {
				f.Value, set = settings.GetIn(def.Format, *content, def.Section, def.Key)
				if !set && !removable(def) {
					continue // this version of the game does not have it
				}
				if !set && def.Format == settings.Ini && !def.Create && def.Group != "" {
					continue
				}
			} else if !(removable(def) && (def.Create || def.Format == settings.Cfg)) {
				f.Missing = true
			}
		}
		if strings.HasPrefix(def.Label, gameName) {
			named = true
			if !set && strings.Contains(v.Command, "{NAME}") {
				f.Empty = v.GameName
			}
		}
		if len(def.Options) > 0 {
			f.Options = options(def, f.Value, set)
		}
		add(def.Group, f)
	}
	if !named && strings.Contains(v.Command, "{NAME}") {
		named = true
		add("", fieldView{Name: nameField, Label: gameName, Value: v.GameName, def: games.Field{Key: "{NAME}", Label: gameName}})
	}
	left := maxFound
	for n, form := range v.Game.Forms {
		content, err := read(form.File)
		if err != nil {
			return nil, err
		}
		if content == nil {
			continue
		}
		for _, item := range settings.List(form.Format, *content) {
			wanted := len(form.Sections) == 0 || slices.ContainsFunc(form.Sections, func(s string) bool { return strings.EqualFold(s, item.Section) })
			if !wanted || managed.MatchString(item.Key) || known[id(form.File, item.Section, item.Key)] || known[id(form.File, "", item.Key)] {
				continue
			}
			if left--; left < 0 {
				return out, nil
			}
			def := games.Field{Key: item.Key, Label: item.Key, Format: form.Format, File: form.File, Section: item.Section}
			f := fieldView{Name: fmt.Sprintf("g%d|%s|%s", n, item.Section, item.Key), Label: item.Key, Hint: item.Hint, Value: item.Value, def: def}
			if strings.EqualFold(item.Value, "true") || strings.EqualFold(item.Value, "false") {
				yes, no := "true", "false"
				if item.Value[0] == 'T' || item.Value[0] == 'F' {
					yes, no = "True", "False"
				}
				f.Options = []option{{yes, "Ja", strings.EqualFold(item.Value, yes)}, {no, "Nein", strings.EqualFold(item.Value, no)}}
			}
			if !named && namesServer(v.Game, form, item) {
				named = true
				f.Label = gameName
				add("", f)
				continue
			}
			group := "Weitere: " + path.Base(expandID(v, form.File))
			if item.Section != "" {
				group += " [" + item.Section + "]"
			}
			add(group, f)
		}
	}
	if i := slices.IndexFunc(out, func(g fieldGroup) bool { return g.Name == firstFields }); i > 0 {
		out[0], out[i] = out[i], out[0]
	}
	return out, nil
}

// serverName is what most games call it.
var serverName = regexp.MustCompile(`(?i)^(server_?name|(sv_)?hostname)$`)

// namesServer finds the value that got the name of the server when the file was
// made for the first time.
func namesServer(t games.Template, form games.Form, item settings.Item) bool {
	if serverName.MatchString(item.Key) {
		return true
	}
	for _, f := range t.Init {
		if f.Path != form.File || !strings.Contains(f.Content, "{NAME}") {
			continue
		}
		for _, first := range settings.List(form.Format, f.Content) {
			if first.Key == item.Key && first.Section == item.Section && strings.Contains(first.Value, "{NAME}") {
				return true
			}
		}
	}
	return false
}

func slotSetting(t games.Template) []games.PortSetting {
	if t.SlotSetting == nil {
		return nil
	}
	return []games.PortSetting{*t.SlotSetting}
}

// saveSettings writes only the values that were changed.
func (w *Web) saveSettings(r *http.Request, v serverRow) error {
	groups, err := w.fields(v)
	if err != nil {
		return err
	}
	command := v.Command
	var set []proto.Setting
	for _, g := range groups {
		for _, f := range g.Fields {
			if _, sent := r.PostForm[f.Name]; !sent || f.Missing {
				continue
			}
			def, value := f.def, strings.TrimSpace(r.PostFormValue(f.Name))
			if value == strings.TrimSpace(f.Value) {
				continue
			}
			if def.Number && value != "" {
				if _, err := strconv.ParseFloat(value, 64); err != nil {
					return fmt.Errorf("%s: bitte eine Zahl angeben.", def.Label)
				}
			}
			if f.Name == nameField {
				if value == "" || len([]rune(value)) > 100 || strings.ContainsAny(value, "\r\n\x00\";?") {
					return fmt.Errorf("%s: bitte 1 bis 100 Zeichen ohne Anführungszeichen, Strichpunkt und Fragezeichen.", def.Label)
				}
				if err := w.store.SetNames(v.ID, v.Name, value); err != nil {
					return err
				}
				continue
			}
			if inCommand(def.Format) {
				if command, err = setCommandValue(command, def, value); err != nil {
					return fmt.Errorf("%s: %w", def.Label, err)
				}
				continue
			}
			s := proto.Setting{Path: expandID(v, def.File), Format: def.Format, Section: def.Section, Key: def.Key, Value: value,
				Create: def.Create || def.Format == settings.Cfg}
			if value == "" && (def.Number || len(f.Options) > 0) {
				if !removable(def) {
					return fmt.Errorf("%s: das Feld darf nicht leer sein.", def.Label)
				}
				s.Remove = true
			}
			set = append(set, s)
		}
	}
	if len(set) > 0 {
		if err := slaveCall(v.Slave, 15*time.Second, "POST", apiPath(v)+"/settings", set, nil); err != nil {
			return err
		}
	}
	if command != v.Command {
		return w.store.SetCommand(v.ID, command)
	}
	return nil
}
