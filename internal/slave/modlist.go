package slave

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

const (
	baroConfig  = "config_player.xml"
	arkSettings = "ShooterGame/Saved/Config/LinuxServer/GameUserSettings.ini"
	dstSetup    = "mods/dedicated_server_mods_setup.lua"
)

// listMods writes the installed mods into the files from which the game loads
// them. The entries of removed mods are taken out, anything added by hand
// stays.
func (a *Agent) listMods(id int64, removed []installedMod) error {
	mods := a.loadMods(id)
	all := append(slices.Clone(mods), removed...)
	if len(all) == 0 {
		return nil
	}
	dir, m := a.serverDir(id), all[0]
	ids, drop := modIDs(mods), modIDs(removed)
	names := func(list []installedMod) (out []string) {
		for _, m := range list {
			out = append(out, m.Names...)
		}
		return out
	}
	edit := func(file, missing string, change func(string) (string, error)) error {
		old, err := readConfig(dir, file)
		if errors.Is(err, os.ErrNotExist) {
			if missing == "" {
				return nil // the game writes it at its first start
			}
			old, err = "", nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", path.Base(file), err)
		}
		content := old
		if strings.TrimSpace(content) == "" {
			content = missing
		}
		content, err = change(content)
		if err != nil {
			return fmt.Errorf("%s: %w", path.Base(file), err)
		}
		if content == old {
			return nil
		}
		return saveConfig(dir, file, content)
	}
	lines := func(ours, dropped []string) func(string) (string, error) {
		return func(c string) (string, error) {
			out := withOwn(strings.Split(c, "\n"), ours, dropped)
			if len(out) == 0 {
				return "", nil
			}
			return strings.Join(out, "\n") + "\n", nil
		}
	}
	switch m.Kind {
	case proto.ModsArk:
		if len(drop) == 0 {
			return nil // they are in the start command
		}
		// The game may have written them into its settings.
		return edit(arkSettings, "", func(c string) (string, error) {
			for i, l := range strings.Split(c, "\n") {
				if v, ok := strings.CutPrefix(strings.TrimSpace(l), "ActiveMods="); ok {
					all := strings.Split(c, "\n")
					all[i] = "ActiveMods=" + strings.Join(withOwn(strings.Split(v, ","), nil, drop), ",")
					return strings.Join(all, "\n"), nil
				}
			}
			return c, nil
		})
	case proto.ModsZomboid:
		if m.Path == "" {
			return nil // installed by a version before 0.11.0, the lists are there
		}
		return edit(m.Path, "\n", func(c string) (string, error) {
			c = mergeList(strings.TrimLeft(c, "\n"), "WorkshopItems", ids, drop)
			return mergeList(c, "Mods", names(mods), names(removed)), nil
		})
	case proto.ModsConan:
		star := func(list []string) (out []string) {
			for _, n := range list {
				out = append(out, "*"+n)
			}
			return out
		}
		return edit(path.Join(m.Path, "modlist.txt"), "\n", lines(star(names(mods)), star(names(removed))))
	case proto.ModsIDs:
		return edit(m.Path, "\n", lines(ids, drop))
	case proto.ModsBaro:
		return edit(baroConfig, "", func(c string) (string, error) { return baroMods(c, ids, drop) })
	case proto.ModsKF2:
		return edit(m.Path, "", func(c string) (string, error) { return kf2Mods(c, ids, drop), nil })
	case proto.ModsUnturned:
		return edit(m.Path, "{}", func(c string) (string, error) { return unturnedMods(c, ids, drop) })
	case proto.ModsGmod:
		// Without the script players would not get the addons.
		script := ""
		for _, x := range ids {
			script += "resource.AddWorkshop(\"" + x + "\")\n"
		}
		return errors.Join(edit(m.Path, "\n", func(c string) (string, error) { return gmodMods(c, ids, drop), nil }),
			edit("garrysmod/lua/autorun/server/gsw_workshop.lua", "\n", func(string) (string, error) {
				return "-- Vom Webinterface geschrieben, Änderungen gehen verloren.\n" + script, nil
			}))
	case proto.ModsAvorion:
		return edit(m.Path, "modLocation = \"\"\nforceEnabling = false\nmods = {\n}\nallowed = {\n}\n",
			func(c string) (string, error) { return avorionMods(c, ids, drop) })
	case proto.ModsDST:
		err := edit(dstSetup, "\n", func(c string) (string, error) {
			call := func(list []string) (out []string) {
				for _, x := range list {
					out = append(out, `ServerModSetup("`+x+`")`)
				}
				return out
			}
			// Unlike withOwn, comments and empty lines stay.
			var out []string
			for _, l := range strings.Split(strings.TrimRight(c, "\n"), "\n") {
				if t := strings.TrimSpace(l); !slices.Contains(call(ids), t) && !slices.Contains(call(drop), t) {
					out = append(out, l)
				}
			}
			return strings.TrimLeft(strings.Join(append(out, call(ids)...), "\n")+"\n", "\n"), nil
		})
		return errors.Join(err, edit(m.Path, "return {\n}\n", func(c string) (string, error) { return dstMods(c, ids, drop) }))
	}
	return nil
}

// mergeList edits a line "key=a;b;c".
func mergeList(content, key string, add, drop []string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, key+"=") })
	var cur []string
	if at >= 0 {
		cur = strings.Split(strings.TrimPrefix(lines[at], key+"="), ";")
	}
	line := key + "=" + strings.Join(withOwn(cur, add, drop), ";")
	switch {
	case at >= 0:
		lines[at] = line
	case strings.TrimSpace(content) == "":
		lines = []string{line}
	default:
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

var (
	baroPackages = regexp.MustCompile(`(?is)<regularpackages\s*/>|<regularpackages\s*>(.*?)</regularpackages>`)
	baroPackage  = regexp.MustCompile(`(?is)\s*<package\b[^>]*?path="LocalMods/(\d+)/filelist\.xml"[^>]*?(?:/>|>\s*</package>)`)
)

func baroMods(c string, ids, drop []string) (string, error) {
	at := baroPackages.FindStringSubmatchIndex(c)
	if at == nil {
		return "", errors.New("der Abschnitt regularpackages fehlt")
	}
	inner := ""
	if at[2] >= 0 {
		inner = c[at[2]:at[3]]
	}
	inner = baroPackage.ReplaceAllStringFunc(inner, func(s string) string {
		if x := baroPackage.FindStringSubmatch(s)[1]; slices.Contains(ids, x) || slices.Contains(drop, x) {
			return ""
		}
		return s
	})
	inner = strings.TrimRight(inner, " \t\r\n")
	for _, x := range ids {
		inner += "\n      <package path=\"LocalMods/" + x + "/filelist.xml\" />"
	}
	return c[:at[0]] + "<regularpackages>" + inner + "\n    </regularpackages>" + c[at[1]:], nil
}

// kf2Mods lists the mods, one line each, in their own section of the ini.
func kf2Mods(c string, ids, drop []string) string {
	const section, key = "[OnlineSubsystemSteamworks.KFWorkshopSteamworks]", "ServerSubscribedWorkshopItems="
	const net, manager = "[IpDrv.TcpNetDriver]", "DownloadManagers=OnlineSubsystemSteamworks.SteamWorkshopDownload"
	eol := "\n"
	if strings.Contains(c, "\r\n") {
		eol = "\r\n"
	}
	var own, out []string
	for _, l := range strings.Split(strings.TrimRight(c, "\r\n"), "\n") {
		l = strings.TrimRight(l, "\r")
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key); ok {
			own = append(own, v)
		} else if strings.TrimSpace(l) != manager {
			out = append(out, l)
		}
	}
	put := func(head string, lines ...string) {
		at := slices.IndexFunc(out, func(l string) bool { return strings.EqualFold(strings.TrimSpace(l), head) })
		if at < 0 {
			out = append(append(out, "", head), lines...)
			return
		}
		out = slices.Insert(out, at+1, lines...)
	}
	list := withOwn(own, ids, drop)
	for i, x := range list {
		list[i] = key + x
	}
	if len(list) > 0 {
		put(section, list...)
	}
	put(net, manager) // has to be the first in its section
	return strings.Join(out, eol) + eol
}

func unturnedMods(c string, ids, drop []string) (string, error) {
	d := json.NewDecoder(strings.NewReader(c))
	d.UseNumber()
	conf := map[string]any{}
	if err := d.Decode(&conf); err != nil {
		return "", errors.New("die Datei ist kein gültiges JSON")
	}
	var own []string
	if list, ok := conf["File_IDs"].([]any); ok {
		for _, x := range list {
			own = append(own, fmt.Sprint(x))
		}
	}
	list := []json.Number{}
	for _, x := range withOwn(own, ids, drop) {
		if _, err := strconv.ParseUint(x, 10, 64); err == nil {
			list = append(list, json.Number(x))
		}
	}
	conf["File_IDs"] = list
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	err := e.Encode(conf)
	return b.String(), err
}

var gmodID = regexp.MustCompile(`"wsid"\s*"(\d+)"`)

func gmodMods(c string, ids, drop []string) string {
	var own []string
	for _, m := range gmodID.FindAllStringSubmatch(c, -1) {
		own = append(own, m[1])
	}
	var b strings.Builder
	b.WriteString("\"my_workshop_addons\"\n{\n")
	for i, x := range withOwn(own, ids, drop) {
		fmt.Fprintf(&b, "\t\"%d\"\n\t{\n\t\t\"wsid\" \"%s\"\n\t}\n", i+1, x)
	}
	return b.String() + "}\n"
}

var (
	avorionBlock = regexp.MustCompile(`(?m)^[ \t]*mods\s*=\s*\{`)
	avorionMod   = regexp.MustCompile(`(?m)^[ \t]*\{\s*workshopid\s*=\s*"(\d+)"\s*\}[ \t]*,?[ \t]*\r?\n?`)
)

func avorionMods(c string, ids, drop []string) (string, error) {
	c = avorionMod.ReplaceAllStringFunc(c, func(s string) string {
		if x := avorionMod.FindStringSubmatch(s)[1]; slices.Contains(ids, x) || slices.Contains(drop, x) {
			return ""
		}
		return s
	})
	at := avorionBlock.FindStringIndex(c)
	if at == nil {
		return "", errors.New("der Abschnitt mods fehlt")
	}
	list := "\n"
	for _, x := range ids {
		list += "\t{workshopid = \"" + x + "\"},\n"
	}
	return c[:at[1]] + list + strings.TrimLeft(c[at[1]:], "\r\n"), nil
}

// dstMods switches mods on in modoverrides.lua. Options that are set for a mod
// stay, so an entry is only added when it is missing.
func dstMods(c string, ids, drop []string) (string, error) {
	find := func(x string) (from, to int) {
		m := regexp.MustCompile(`[ \t]*\[\s*["']workshop-` + x + `["']\s*\]\s*=\s*\{`).FindStringIndex(c)
		if m == nil {
			return -1, -1
		}
		depth := 1
		for i := m[1]; i < len(c); i++ {
			switch c[i] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					end := i + 1
					for end < len(c) && strings.IndexByte(" \t\r,", c[end]) >= 0 {
						end++
					}
					if end < len(c) && c[end] == '\n' {
						end++
					}
					return m[0], end
				}
			}
		}
		return -1, -1
	}
	for _, x := range drop {
		if from, to := find(x); from >= 0 {
			c = c[:from] + c[to:]
		}
	}
	at := strings.Index(c, "{")
	if at < 0 {
		return "", errors.New("die Datei hat einen unerwarteten Aufbau")
	}
	list := ""
	for _, x := range ids {
		if from, _ := find(x); from < 0 {
			list += "\n\t[\"workshop-" + x + "\"] = { enabled = true, configuration_options = {} },"
		}
	}
	return c[:at+1] + list + c[at+1:], nil
}
