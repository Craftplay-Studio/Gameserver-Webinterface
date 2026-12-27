package games

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/cmdline"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

var placeholder = regexp.MustCompile(`\{([A-Z0-9]+)\}`)

func TestTemplatesAreComplete(t *testing.T) {
	ids := map[string]bool{}
	for _, g := range Templates {
		if ids[g.ID] {
			t.Error(g.ID, "exists twice")
		}
		ids[g.ID] = true
		if g.Name == "" || g.Short == "" || g.DefaultRAM < 1024 || len(g.Ports) == 0 || g.Ports[0].Var != "PORT" {
			t.Error(g.ID, "is incomplete")
		}
		if (g.AppID == 0) == (g.Source == "") {
			t.Error(g.ID, "needs an app ID or a source")
		}
		known := map[string]bool{"ID": true, "NAME": true, "DIR": true, "WDIR": true, "MODS": true, "SECRET": true, "SLOTS": true, "HEAP": true}
		for _, p := range g.Ports {
			known[p.Var] = true
			if p.Def < 1024 || p.Def > 65535 {
				t.Error(g.ID, p.Var, "is not a usable port")
			}
		}
		text := g.Command + strings.Join(g.Env, " ")
		for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
			if !known[m[1]] {
				t.Error(g.ID, "has the unknown placeholder", m[0])
			}
		}
		if _, err := cmdline.Split(g.Command); err != nil {
			t.Error(g.ID, err)
		}
		if g.Query != "" && !known[g.Query] {
			t.Error(g.ID, "queries an unknown port")
		}
		uses := map[string]bool{}
		for _, m := range placeholder.FindAllStringSubmatch(g.Command, -1) {
			uses[m[1]] = true
		}
		for _, p := range g.PortSettings {
			uses[p.Var] = true
			if !known[p.Var] {
				t.Error(g.ID, "sets an unknown port", p.Var)
			}
		}
		for _, p := range g.Ports {
			if !uses[p.Var] {
				t.Log(g.ID, "never uses", p.Var)
			}
		}
	}
}

// Ports, slots and fields must fit the configuration files that come along.
func TestSettingsFitTheSamples(t *testing.T) {
	for _, g := range Templates {
		files := map[string]string{}
		for _, f := range g.Init {
			if f.CopyFrom == "" {
				files[f.Path] = f.Content
			}
		}
		check := func(file, format, key, value string) {
			content, ok := files[file]
			if !ok {
				return
			}
			section := ""
			if s, k, ok := strings.Cut(key, "|"); ok {
				section, key = s, k
			}
			old, found := settings.GetIn(format, content, section, key)
			if !found && len(content) > 200 {
				t.Errorf("%s: %s is not in %s", g.ID, key, file)
			}
			out, err := settings.Set(format, content, section, key, value)
			if err != nil {
				t.Errorf("%s: %s: %v", g.ID, key, err)
				return
			}
			if got, _ := settings.GetIn(format, out, section, key); got != value {
				t.Errorf("%s: %s is %q after writing %q (was %q)", g.ID, key, got, value, old)
			}
			files[file] = out
		}
		for i, p := range g.PortSettings {
			check(p.File, p.Format, p.Key, "3012"+string(rune('0'+i)))
		}
		if s := g.SlotSetting; s != nil {
			check(s.File, s.Format, s.Key, "17")
		}
		for _, f := range g.Forms {
			if content, ok := files[f.File]; ok && len(content) > 200 {
				n := len(settings.List(f.Format, content))
				t.Log(g.ID, f.File, n, "values")
				if n < 3 {
					t.Errorf("%s: only %d values found in %s", g.ID, n, f.File)
				}
			}
		}
		seen := map[string]bool{}
		for _, f := range g.Fields {
			k := f.File + "|" + f.Section + "|" + f.Key
			if seen[k] {
				t.Errorf("%s: the field %s exists twice", g.ID, f.Key)
			}
			seen[k] = true
			if f.File != "" {
				if content, ok := files[f.File]; ok {
					value := "1"
					if len(f.Options) > 0 {
						value, _, _ = strings.Cut(f.Options[0], "|")
					}
					if _, err := settings.Set(f.Format, content, f.Section, f.Key, value); err != nil {
						t.Errorf("%s: %s: %v", g.ID, f.Key, err)
					}
				}
			}
		}
	}
}

func TestCatalogCoverage(t *testing.T) {
	have := map[int]bool{}
	for _, g := range Templates {
		have[g.AppID] = true
	}
	n := 0
	for _, e := range Catalog() {
		if !have[e.AppID] {
			n++
			t.Log("no template:", e.Name, e.AppID)
		}
	}
	if n > 4 {
		t.Error(n, "games have no template")
	}
}
