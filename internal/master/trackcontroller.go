package master

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The tab "Controller": what the controller and each of its plugins can do.

// controllerParts of the form come back to this tab.
var controllerParts = []string{"controller", "remove", "switches", "config", "plugin-delete"}

type controllerView struct {
	proto.ControllerConfig
	Label    string // of the chosen file
	Groups   []controllerGroup
	Sections []controllerSection
	Accept   string // file types of plugins
	Own      []proto.TrackSwitch
}

type controllerGroup struct {
	Name  string
	Files []proto.ControllerFile
}

type controllerSection struct {
	Name  string
	Open  bool
	Items []proto.ControllerItem
}

func (w *Web) controllerPage(v serverRow, x trackExtrasView, file string) (d controllerView, err error) {
	if x.Controller == "" {
		return d, nil
	}
	err = slaveCall(v.Slave, 15*time.Second, "GET", apiPath(v)+"/controller/config?file="+url.QueryEscape(file), nil, &d.ControllerConfig)
	if err != nil {
		return d, err
	}
	for _, f := range d.Files {
		if n := len(d.Groups); n == 0 || d.Groups[n-1].Name != f.Group {
			d.Groups = append(d.Groups, controllerGroup{Name: f.Group})
		}
		g := &d.Groups[len(d.Groups)-1]
		g.Files = append(g.Files, f)
		if f.Path == d.File {
			d.Label = f.Label
		}
	}
	d.Sections = sections(d.Items)
	for _, p := range x.Plugins {
		if p.Own {
			d.Own = append(d.Own, p)
		}
	}
	d.Accept = map[string]string{"xaseco": ".php,.zip,.xml", "trakman": ".zip,.js,.ts", "pyplanet": ".zip"}[x.Controller]
	return d, nil
}

// sections groups the values and opens only as much as fits on a screen.
func sections(items []proto.ControllerItem) (out []controllerSection) {
	at := map[string]int{}
	for _, it := range items {
		i, ok := at[it.Section]
		if !ok {
			i = len(out)
			at[it.Section] = i
			out = append(out, controllerSection{Name: it.Section})
		}
		out[i].Items = append(out[i].Items, it)
	}
	shown := 0
	for i := range out {
		if shown += len(out[i].Items); i > 0 && shown > 40 {
			break
		}
		out[i].Open = true
	}
	return out
}

// IsTrue is for a yes or no, that files write in different ways.
func (controllerView) IsTrue(s string) bool { return strings.EqualFold(s, "true") }

func (w *Web) sendPlugin(ctx context.Context, v serverRow, name string, data io.Reader) (string, error) {
	resp, err := open(ctx, v.Slave, "PUT", apiPath(v)+"/controller/plugin?name="+url.QueryEscape(name), rawBody{data}, nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var res proto.ControllerUpload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&res); err != nil {
		return "", errors.New("Der Slave hat nicht geantwortet.")
	}
	return res.Message, nil
}

// --- buttons ---

// trackIdea is a suggestion for a button. A click fills an empty row.
type trackIdea struct {
	proto.TrackButton
	Text string
	Fill bool // the owner still has to complete the link
}

// Actions of a button, with their names in the form.
func (d trackExtrasView) Actions() []option {
	names := map[string]string{"records": "Rekorde dieser Map zeigen", "players": "Beste Spieler zeigen", "maps": "Nächste Maps zeigen", "online": "Spieler auf dem Server zeigen",
		"commands": "Chat-Befehle zeigen", "skip": "Abstimmung: Map überspringen", "restart": "Abstimmung: Map neu starten"}
	var out []option
	for _, a := range proto.TrackActions {
		out = append(out, option{Value: a, Label: names[a]})
	}
	return out
}

// Ideas follow what other servers show, with controllers like XAseco, Trakman,
// PyPlanet and EvoSC.
func (d trackExtrasView) Ideas() []trackIdea {
	b := func(label, color string) proto.TrackButton { return proto.TrackButton{Label: label, Color: color} }
	act := func(label, color, action, text string) trackIdea {
		x := b(label, color)
		x.Action = action
		return trackIdea{TrackButton: x, Text: text}
	}
	link := func(label, color, to, text string, fill bool) trackIdea {
		x := b(label, color)
		x.Link = to
		return trackIdea{TrackButton: x, Text: text, Fill: fill}
	}
	window := func(label, color, content, text string) trackIdea {
		x := b(label, color)
		x.Window = content
		return trackIdea{TrackButton: x, Text: text}
	}
	out := []trackIdea{
		act("Rekorde", "#8a6d1b", "records", "Die besten Zeiten der aktuellen Map, braucht einen Controller"),
		act("Bestenliste", "#8a6d1b", "players", "Wer die meisten ersten Plätze hat, braucht einen Controller"),
		act("Nächste Maps", "#1f5f8b", "maps", "Die kommenden Maps mit ihrem Autor"),
		act("Wer ist da?", "#1f5f8b", "online", "Alle Spieler auf dem Server"),
		act("Befehle", "#1f5f8b", "commands", "Deine Chat-Befehle und die des Controllers"),
		act("Map überspringen", "#8b3a1f", "skip", "Startet eine Abstimmung unter den Spielern"),
		act("Map neu starten", "#8b3a1f", "restart", "Startet eine Abstimmung unter den Spielern"),
		window("Regeln", "#5a2d82", "$oRegeln$z\n1. Fahr fair und blockiere niemanden.\n2. Kein Spam und keine Beleidigungen im Chat.\n3. Cheats führen zum Ausschluss.", "Ein Fenster mit euren Regeln"),
		link("Discord", "#5865f2", "https://discord.gg/DEIN-CODE", "Einladung zu eurem Discord", true),
		link("TeamSpeak", "#2a5b8c", "ts3server://ADRESSE", "Öffnet TeamSpeak über den Browser", true),
		link("Webseite", "#22282e", "https://DEINE-SEITE.at", "Eure Homepage oder euer Forum", true),
		link("Spenden", "#1f6f4a", "https://paypal.me/DEIN-NAME", "Damit der Server weiterläuft", true),
		window("Team sucht dich", "#5a2d82", "Wir suchen Fahrer für unser Team.\nMelde dich im Discord oder sprich einen Admin im Chat an.", "Ein Fenster mit eurem Aufruf"),
	}
	if d.Page && d.Address != "" {
		out = append(out, link("Rekorde im Web", "#8a6d1b", d.Address, "Die öffentliche Seite dieses Servers", false))
	}
	if d.Forever && d.Login != "" {
		out = append(out, link("Favorit", "#8a6d1b", "tmtp://#addfavourite="+url.QueryEscape(d.Login), "Merkt den Server im Spiel vor", false))
	}
	return out
}
