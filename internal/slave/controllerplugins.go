package slave

import (
	"archive/zip"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Plugins that the owner uploads for a controller. They run in the sandbox of
// the game server like the controller itself. The slave only copies them, and
// checks their syntax without running anything.

//go:embed scripts/pyplanet_start.py
var pyplanetStart string

//go:embed scripts/pyplanet_web.py
var pyplanetWeb string

//go:embed scripts/xaseco_php8.php
var oldPHP string

const (
	oldPHPFile    = "gsw-php8.php"
	pluginList    = "gsw-plugins.json"
	ownLabel      = "Eigenes Plugin: "
	ownImports    = "// Eigene Plugins, diese Zeilen schreibt das Webinterface bei jedem Start."
	maxPluginSize = 64 << 20
	maxPluginN    = 3000 // files of one plugin
)

var (
	ownPHP      = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.php$`)
	ownFolder   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,60}$`)
	pythonEntry = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	pluginTypes = map[string][]string{
		"xaseco":   {".php", ".inc", ".xml", ".txt", ".tpl", ".csv", ".json", ".png", ".jpg", ".jpeg", ".gif", ".ini"},
		"trakman":  {".js", ".mjs", ".json", ".txt", ".xml", ".csv", ".sql"},
		"pyplanet": {".py", ".json", ".xml", ".txt", ".csv", ".jinja", ".jinja2", ".html", ".sql", ".yaml", ".yml", ".toml", ".ini"},
	}
	docFile = regexp.MustCompile(`(?i)^(readme|changelog|changes|license|licence|install|history|credits|todo)[^/]*$`)
)

// ownPlugin is an uploaded plugin.
type ownPlugin struct {
	Files []string `json:"files"`
	Entry string   `json:"entry,omitempty"` // what starts it: the file for Trakman, the module for PyPlanet
}

func (a *Agent) ownPlugins(id int64, name string) map[string]ownPlugin {
	out := map[string]ownPlugin{}
	if s, err := readText(a.serverDir(id), controllerDir+"/"+name+"/"+pluginList); err == nil {
		_ = json.Unmarshal([]byte(s), &out)
	}
	return out
}

// original lists the names in a folder of the program itself.
func (a *Agent) original(c *controller, dir string) map[string]bool {
	entries, _ := fs.ReadDir(os.DirFS(a.toolDir(c.program)), dir)
	known := map[string]bool{}
	for _, e := range entries {
		known[e.Name()] = true
	}
	return known
}

// pluginsOf adds the plugins that the owner uploaded.
func (a *Agent) pluginsOf(id int64, c *controller) []proto.TrackSwitch {
	out := slices.Clone(c.switches)
	var own []string
	for name := range a.ownPlugins(id, c.name) {
		own = append(own, name)
	}
	if c.name == "xaseco" { // some come over SFTP
		own = slices.DeleteFunc(own, func(n string) bool { return !ownPHP.MatchString(n) })
		if known := a.original(c, "plugins"); len(known) > 0 {
			have, _ := fs.ReadDir(os.DirFS(a.serverDir(id)), controllerDir+"/xaseco/plugins")
			for _, e := range have {
				if e.Type().IsRegular() && !known[e.Name()] && ownPHP.MatchString(e.Name()) && !slices.Contains(own, e.Name()) {
					own = append(own, e.Name())
				}
			}
		}
	}
	slices.Sort(own)
	for _, n := range own {
		if n != "" && len(n) <= 100 {
			out = append(out, proto.TrackSwitch{ID: n, Label: ownLabel + n, Own: true})
		}
	}
	return out
}

func (a *Agent) addPlugin(w http.ResponseWriter, r *http.Request, id int64) {
	c := a.controllerOf(id)
	switch {
	case c == nil:
		fail(w, http.StatusConflict, "Es ist kein Controller installiert")
		return
	case !a.hasTools(c):
		fail(w, http.StatusConflict, "Auf diesem Slave fehlen die Programme für "+c.label)
		return
	case a.busy(id):
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, proto.MaxPlugin))
	if err != nil {
		fail(w, http.StatusBadRequest, "Das Hochladen wurde abgebrochen oder ist größer als 32 MB")
		return
	}
	a.controllerMu.Lock()
	defer a.controllerMu.Unlock()
	msg, err := a.storePlugin(r.Context(), id, c, r.URL.Query().Get("name"), data)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, proto.ControllerUpload{Message: msg})
}

// pluginSet is what gets copied, by path below the folder of the controller.
type pluginSet struct {
	files   map[string][]byte
	plugins map[string]ownPlugin // without the files
	skipped []string
}

func (a *Agent) storePlugin(ctx context.Context, id int64, c *controller, name string, data []byte) (string, error) {
	files := map[string][]byte{}
	base := path.Base(strings.ReplaceAll(name, `\`, "/"))
	if strings.EqualFold(path.Ext(base), ".zip") {
		var err error
		if files, err = unzipPlugin(data); err != nil {
			return "", err
		}
	} else {
		if !fs.ValidPath(base) || base == "." {
			return "", errors.New("der Dateiname ist ungültig")
		}
		files[base] = data
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	var set pluginSet
	var err error
	switch c.name {
	case "xaseco":
		set, err = xasecoPlugin(files, func(p string) bool {
			_, err := os.Lstat(filepath.Join(a.toolDir(c.program), filepath.FromSlash(p)))
			return err == nil
		})
	case "trakman":
		set, err = trakmanPlugin(files, stem, a.original(c, "built/plugins"))
	case "pyplanet":
		set, err = pyplanetPlugin(files, stem)
	}
	if err != nil {
		return "", err
	}
	for n := range set.plugins {
		if slices.ContainsFunc(c.switches, func(s proto.TrackSwitch) bool { return s.ID == n }) {
			return "", fmt.Errorf("„%s“ gibt es bei %s schon", n, c.label)
		}
	}
	if err := a.checkPlugin(ctx, c, set.files); err != nil {
		return "", err
	}
	if c.name == "trakman" {
		for id, p := range set.plugins {
			if p.Entry = trakmanMain(id, set.files); p.Entry == "" {
				return "", fmt.Errorf("in „%s“ ist keine Datei zu finden, die das Plugin startet", id)
			}
			set.plugins[id] = p
		}
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := checkSpace(a.serverDir(id), maxPluginSize); err != nil {
		return "", err
	}
	dir := controllerDir + "/" + c.name + "/"
	var kept, all []string
	for p := range set.files {
		all = append(all, p)
	}
	slices.Sort(all)
	for _, p := range all {
		if _, err := root.Lstat(dir + p); err == nil && pluginSettings(c.name, p) {
			kept = append(kept, path.Base(p)) // the owner has changed it
			continue
		}
		if err := root.MkdirAll(path.Dir(dir+p), 0o750); err != nil {
			return "", err
		}
		_ = root.Remove(dir + p) // it may be a link
		if err := root.WriteFile(dir+p, set.files[p], 0o640); err != nil {
			return "", err
		}
	}
	msg := ""
	if len(set.plugins) == 0 {
		msg = "Hochgeladen: " + strings.Join(all, ", ") + "."
	} else {
		list := a.ownPlugins(id, c.name)
		x, _ := a.loadExtras(id)
		if x.Switches == nil {
			x.Switches = map[string]bool{}
		}
		var names []string
		for n, p := range set.plugins {
			names = append(names, n)
			for _, f := range all {
				if c.name == "trakman" && !strings.HasPrefix(f, "built/plugins/"+n+"/") {
					continue
				}
				// The other plugins of the same archive go on their own.
				if c.name == "xaseco" && f != "plugins/"+n && set.plugins[strings.TrimPrefix(f, "plugins/")].Files != nil {
					continue
				}
				p.Files = append(p.Files, f)
			}
			list[n] = p
			x.Switches[n] = true
		}
		slices.Sort(names)
		b, _ := json.MarshalIndent(list, "", "  ")
		if err := errors.Join(a.putFile(id, dir+pluginList, string(b)), a.saveExtras(id, x)); err != nil {
			return "", err
		}
		msg = strings.Join(names, ", ") + " ist hochgeladen und eingeschaltet, aktiv ab dem nächsten Start des Servers."
	}
	if len(kept) > 0 {
		msg += " Deine Einstellungen in " + strings.Join(kept, ", ") + " sind geblieben."
	}
	if len(set.skipped) > 0 {
		msg += " Übersprungen, weil es zu " + c.label + " selbst gehört: " + strings.Join(set.skipped[:min(len(set.skipped), 8)], ", ") + "."
	}
	return msg, nil
}

// pluginSettings are files that a newer version of a plugin must not replace.
func pluginSettings(controller, p string) bool {
	switch controller {
	case "xaseco":
		return !strings.Contains(p, "/") && strings.HasSuffix(p, ".xml")
	case "trakman":
		return strings.HasSuffix(strings.ToLower(p), "config.js")
	}
	return strings.HasPrefix(p, "settings/")
}

func unzipPlugin(data []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New("die Datei ist kein gültiges ZIP")
	}
	out := map[string][]byte{}
	left := int64(maxPluginSize)
	for _, f := range z.File {
		p := strings.ReplaceAll(f.Name, `\`, "/")
		if !f.Mode().IsRegular() || strings.HasSuffix(p, "/") {
			continue
		}
		if p = path.Clean(p); !fs.ValidPath(p) {
			return nil, errors.New("das ZIP enthält ungültige Pfade")
		}
		if hiddenPart(p) {
			continue
		}
		if len(out) == maxPluginN {
			return nil, errors.New("das ZIP hat zu viele Dateien")
		}
		r, err := f.Open()
		if err != nil {
			return nil, errors.New("das ZIP lässt sich nicht lesen")
		}
		b, err := io.ReadAll(io.LimitReader(r, left+1))
		r.Close()
		if err != nil {
			return nil, errors.New("das ZIP ist beschädigt")
		}
		if left -= int64(len(b)); left < 0 {
			return nil, errors.New("das ZIP ist entpackt größer als 64 MB")
		}
		out[p] = b
	}
	if len(out) == 0 {
		return nil, errors.New("das ZIP ist leer")
	}
	return out, nil
}

func hiddenPart(p string) bool {
	for part := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(part, ".") || part == "__MACOSX" || part == "__pycache__" || part == "node_modules" {
			return true
		}
	}
	return false
}

// under returns the files below a folder, without its name.
func under(files map[string][]byte, dir string) map[string][]byte {
	out := map[string][]byte{}
	for p, b := range files {
		if rest, ok := strings.CutPrefix(p, dir); ok {
			out[rest] = b
		}
	}
	return out
}

// top is the only folder at the top, with a slash, or "".
func top(files map[string][]byte) string {
	dir := ""
	for p := range files {
		first, _, ok := strings.Cut(p, "/")
		if !ok || dir != "" && dir != first+"/" {
			return ""
		}
		dir = first + "/"
	}
	return dir
}

// shortest finds the outermost place where a folder of this name lies.
func shortest(files map[string][]byte, folder string) (prefix string, ok bool) {
	for p := range files {
		at := strings.Index("/"+p, "/"+folder+"/")
		if at >= 0 && (!ok || at < len(prefix)) {
			prefix, ok = p[:at], true
		}
	}
	return prefix, ok
}

func allowedFile(controller, p string) bool {
	return slices.Contains(pluginTypes[controller], strings.ToLower(path.Ext(p)))
}

func xasecoPlugin(files map[string][]byte, original func(string) bool) (pluginSet, error) {
	set := pluginSet{files: map[string][]byte{}, plugins: map[string]ownPlugin{}}
	if prefix, ok := shortest(files, "plugins"); ok {
		files = under(files, prefix)
	} else {
		files = under(files, top(files))
	}
	for p, b := range files {
		if !allowedFile("xaseco", p) || docFile.MatchString(path.Base(p)) {
			continue
		}
		if !strings.Contains(p, "/") && strings.HasSuffix(p, ".php") && !original(p) {
			if strings.HasSuffix(p, ".inc.php") || strings.HasSuffix(p, ".config.php") || strings.HasSuffix(p, ".settings.php") {
				p = "includes/" + p
			} else {
				p = "plugins/" + p
			}
		}
		if original(p) || p == oldPHPFile || p == pluginList {
			set.skipped = append(set.skipped, p)
			continue
		}
		set.files[p] = b
		name, ok := strings.CutPrefix(p, "plugins/")
		// Others are only used by the plugins.
		if ok && ownPHP.MatchString(name) && bytes.Contains(b, []byte("Aseco::")) {
			set.plugins[name] = ownPlugin{Files: []string{}}
		}
	}
	slices.Sort(set.skipped)
	if len(set.files) == 0 {
		if len(set.skipped) > 0 {
			return set, errors.New("diese Dateien gehören schon zu XAseco: " + strings.Join(set.skipped[:min(len(set.skipped), 8)], ", "))
		}
		return set, errors.New("darin ist kein Plugin für XAseco, erwartet wird eine PHP-Datei")
	}
	return set, nil
}

var (
	branchName = regexp.MustCompile(`-(main|master|v?\d[\w.]*)$`)
	notName    = regexp.MustCompile(`[^A-Za-z0-9_]+`)
)

// pluginFolder makes a name for a folder from that of an archive.
func pluginFolder(s string) string {
	s = strings.Trim(notName.ReplaceAllString(branchName.ReplaceAllString(strings.TrimSuffix(s, "/"), ""), "_"), "_")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "trakman_"), "pyplanet_")
	return s[:min(len(s), 60)]
}

func trakmanPlugin(files map[string][]byte, stem string, original map[string]bool) (pluginSet, error) {
	set := pluginSet{files: map[string][]byte{}, plugins: map[string]ownPlugin{}}
	add := func(id string, files map[string][]byte) error {
		if !ownFolder.MatchString(id) {
			return fmt.Errorf("„%s“ ist als Name eines Plugins nicht möglich", id)
		}
		for p, b := range files {
			switch base := path.Base(p); {
			case strings.HasSuffix(p, ".d.ts"), base == "package.json", base == "package-lock.json", base == "tsconfig.json", docFile.MatchString(base):
			case strings.HasSuffix(p, ".ts"):
				set.files["built/plugins/"+id+"/"+strings.TrimSuffix(p, ".ts")+".js"] = b
				set.plugins[id] = ownPlugin{Files: []string{}}
			case allowedFile("trakman", p):
				at := "built/plugins/" + id + "/" + p
				if _, ok := files[strings.TrimSuffix(p, ".js")+".ts"]; ok { // the source counts
					continue
				}
				set.files[at] = b
				if strings.HasSuffix(p, ".js") {
					set.plugins[id] = ownPlugin{Files: []string{}}
				}
			}
		}
		return nil
	}
	if prefix, ok := shortest(files, "plugins"); ok {
		folders := map[string]bool{}
		inside := under(files, prefix+"plugins/")
		for p := range inside {
			if dir, _, ok := strings.Cut(p, "/"); ok {
				folders[dir] = true
			}
		}
		for dir := range folders {
			if original[dir] {
				set.skipped = append(set.skipped, dir)
			} else if err := add(dir, under(inside, dir+"/")); err != nil {
				return set, err
			}
		}
	} else {
		id := pluginFolder(stem)
		if t := top(files); t != "" {
			id, files = pluginFolder(t), under(files, t)
		}
		if original[id] {
			return set, fmt.Errorf("„%s“ gehört schon zu Trakman", id)
		}
		if err := add(id, files); err != nil {
			return set, err
		}
	}
	slices.Sort(set.skipped)
	if len(set.plugins) == 0 {
		return set, errors.New("darin ist kein Plugin für Trakman, erwartet wird ein Ordner mit JavaScript oder TypeScript")
	}
	return set, nil
}

// trakmanMain finds the file that starts a plugin. In Trakman it has the name
// of the folder.
func trakmanMain(id string, files map[string][]byte) string {
	bare := func(s string) string {
		return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(s))
	}
	var all []string
	for p := range files {
		name, ok := strings.CutPrefix(p, "built/plugins/"+id+"/")
		if ok && !strings.Contains(name, "/") && strings.HasSuffix(name, ".js") && !strings.HasSuffix(strings.ToLower(name), "config.js") {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	for _, want := range []string{bare(id), "index", "main", "plugin"} {
		for _, n := range all {
			if bare(strings.TrimSuffix(n, ".js")) == want {
				return n
			}
		}
	}
	for _, n := range all {
		if len(all) == 1 || bytes.Contains(files["built/plugins/"+id+"/"+n], []byte("tm.addListener")) {
			return n
		}
	}
	return ""
}

// importTrakman loads a plugin. If that fails the others still run.
func (a *Agent) importTrakman(id int64, name string) string {
	entry := a.ownPlugins(id, "trakman")[name].Entry
	if !ownFolder.MatchString(name) || !regexp.MustCompile(`^[A-Za-z0-9_.-]+\.js$`).MatchString(entry) {
		return ""
	}
	return fmt.Sprintf("try { await import('./plugins/%s/%s') } catch (e) { console.error('Das eigene Plugin %s laesst sich nicht laden:', e) }", name, entry, name)
}

var (
	pythonClass = regexp.MustCompile(`(?m)^class\s+([A-Za-z_]\w*)\s*\(\s*(?:\w+\.)*AppConfig\s*\)`)
)

func pyplanetPlugin(files map[string][]byte, stem string) (pluginSet, error) {
	set := pluginSet{files: map[string][]byte{}, plugins: map[string]ownPlugin{}}
	t := top(files)
	if _, pkg := files[t+"__init__.py"]; pkg { // the folder or the archive is the package itself
		name := pluginFolder(stem)
		if t != "" {
			name = pluginFolder(t)
		}
		moved := map[string][]byte{}
		for p, b := range under(files, t) {
			moved[strings.ToLower(name)+"/"+p] = b
		}
		files = moved
	} else {
		files = under(files, t)
	}
	if _, ok := shortest(files, "src"); ok && len(under(files, "src/")) > 0 {
		for p, b := range under(files, "src/") {
			files[p] = b
			delete(files, "src/"+p)
		}
	}
	// PyPlanet finds only apps inside another package.
	nested := map[string][]byte{}
	for p, b := range files {
		first, _, _ := strings.Cut(p, "/")
		_, app := files[first+"/__init__.py"]
		if app = app && (pythonClass.Match(files[first+"/__init__.py"]) || pythonClass.Match(files[first+"/app.py"])); app {
			if first == "pyplanet" || first == "gsw" {
				return set, fmt.Errorf("„%s“ ist als Name eines Plugins nicht möglich", first)
			}
			p = "apps/" + p
		}
		nested[p] = b
	}
	files = nested
	entries := map[string]string{} // package: entry
	for p, b := range files {
		dir, base := path.Split(p)
		module := strings.ReplaceAll(strings.TrimSuffix(dir, "/"), "/", ".")
		if module == "" || !pythonEntry.MatchString(module) || strings.HasPrefix(module, "settings") || base != "__init__.py" && base != "app.py" {
			continue
		}
		m := pythonClass.FindSubmatch(b)
		last := module[strings.LastIndex(module, ".")+1:]
		switch {
		case m == nil:
		case base == "__init__.py" && last == strings.ToLower(last):
			entries[module] = module
		case base == "app.py" && entries[module] == "":
			entries[module] = module + ".app." + string(m[1])
		}
	}
	if len(entries) == 0 {
		return set, errors.New("darin ist kein Plugin für PyPlanet, erwartet wird ein Python-Paket mit einer AppConfig")
	}
	var roots []string
	for module, entry := range entries {
		// The label of an app is the last part of its name.
		id := module[strings.LastIndex(module, ".")+1:]
		set.plugins[id] = ownPlugin{Files: []string{}, Entry: entry}
		first, _, _ := strings.Cut(module, ".")
		if first == "pyplanet" || first == "gsw" {
			return set, fmt.Errorf("„%s“ ist als Name eines Plugins nicht möglich", first)
		}
		roots = append(roots, first)
	}
	for p, b := range files {
		first, rest, _ := strings.Cut(p, "/")
		switch {
		case !allowedFile("pyplanet", p):
		case first == "settings" && strings.HasSuffix(rest, ".json") && !strings.Contains(rest, "/"):
			set.files[p] = b
		case slices.Contains(roots, first):
			set.files["plugins/"+p] = b
		}
	}
	return set, nil
}

// --- check of the syntax ---

// Types go away, nothing gets executed.
const stripTypes = `import { stripTypeScriptTypes } from 'node:module'
let s = ''
for await (const c of process.stdin) s += c
const out = {}
for (const [k, v] of Object.entries(JSON.parse(s))) {
  try { out[k] = { code: stripTypeScriptTypes(v, { mode: 'transform' }) } } catch (e) { out[k] = { error: String(e.message).split('\n')[0] } }
}
process.stdout.write(JSON.stringify(out))`

const checkPython = `import json, sys
out = {}
for k, v in json.load(sys.stdin).items():
	try:
		compile(v, k, 'exec', dont_inherit=True)
	except (SyntaxError, ValueError) as e:
		out[k] = {'error': str(e)}
json.dump(out, sys.stdout)`

func (a *Agent) checkPlugin(ctx context.Context, c *controller, files map[string][]byte) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ext := map[string]string{"xaseco": ".php", "trakman": ".js", "pyplanet": ".py"}[c.name]
	sources := map[string]string{}
	for p, b := range files {
		if strings.HasSuffix(p, ext) {
			sources[p] = string(b)
		}
	}
	bad := func(p, why string) error {
		return fmt.Errorf("%s passt nicht zu dieser Version von %s: %s", p, c.label, why)
	}
	if c.name == "xaseco" {
		php := a.toolDir(toolPHP) + "/usr/bin/php8.3"
		for p, s := range sources {
			out, err := a.helper(ctx, []string{a.libraries(toolPHP)}, s, php, "-n", "-d", "display_errors=stdout", "-d", "short_open_tag=1", "-l")
			if err != nil {
				why := strings.TrimSpace(string(out))
				if i := strings.Index(why, "error:"); i >= 0 {
					why = strings.TrimSpace(why[i+6:])
				}
				why, _, _ = strings.Cut(why, "\n")
				if why == "" {
					why = err.Error()
				}
				return bad(p, strings.Replace(why, "in Standard input code ", "", 1))
			}
		}
		return nil
	}
	in, _ := json.Marshal(sources)
	name, args, env := a.toolDir(toolNode)+"/bin/node", []string{"--no-warnings", "--input-type=module", "-e", stripTypes}, []string(nil)
	if c.name == "pyplanet" {
		name, args = a.toolDir(toolPyplanet)+"/home/bin/python3.8", []string{"-I", "-c", checkPython}
	}
	out, err := a.helper(ctx, env, string(in), name, args...)
	if err != nil {
		return fmt.Errorf("das Plugin ließ sich nicht prüfen (%w)", err)
	}
	var res map[string]struct{ Code, Error string }
	if err := json.Unmarshal(out, &res); err != nil {
		return errors.New("das Plugin ließ sich nicht prüfen")
	}
	for p, r := range res {
		if r.Error != "" {
			return bad(p, r.Error)
		}
		if c.name == "trakman" {
			files[p] = []byte(r.Code)
		}
	}
	return nil
}

// helper runs one of our programs on a text.
func (a *Agent) helper(ctx context.Context, env []string, in, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = os.TempDir()
	cmd.Env = append([]string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "HOME=" + os.TempDir()}, env...)
	cmd.Stdin, cmd.WaitDelay = strings.NewReader(in), 5*time.Second
	return cmd.Output()
}

// --- delete ---

func (a *Agent) removePlugin(w http.ResponseWriter, r *http.Request, id int64) {
	c := a.controllerOf(id)
	name := r.URL.Query().Get("name")
	if c == nil || !slices.ContainsFunc(a.pluginsOf(id, c), func(s proto.TrackSwitch) bool { return s.Own && s.ID == name }) {
		fail(w, http.StatusNotFound, "Dieses Plugin gibt es nicht")
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	a.controllerMu.Lock()
	defer a.controllerMu.Unlock()
	if err := a.deletePlugin(id, c, name); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) deletePlugin(id int64, c *controller, name string) error {
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	list := a.ownPlugins(id, c.name)
	files := list[name].Files
	if c.name == "xaseco" && ownPHP.MatchString(name) && !slices.Contains(files, "plugins/"+name) {
		files = append(files, "plugins/"+name)
	}
	delete(list, name)
	used := map[string]bool{}
	for _, p := range list {
		for _, f := range p.Files {
			used[f] = true
		}
	}
	dir := controllerDir + "/" + c.name + "/"
	for _, f := range files {
		// The game could have changed the list. Files of the controller stay.
		if !fs.ValidPath(f) || used[f] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(a.toolDir(c.program), filepath.FromSlash(f))); err == nil && c.copied {
			continue
		}
		if err := root.Remove(dir + f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for d := path.Dir(f); d != "." && d != "plugins" && d != "settings"; d = path.Dir(d) {
			_ = root.RemoveAll(dir + d + "/__pycache__")
			if root.Remove(dir+d) != nil { // not empty
				break
			}
		}
	}
	if c.name == "trakman" && ownFolder.MatchString(name) { // also what it wrote itself
		if err := root.RemoveAll(dir + "built/plugins/" + name); err != nil {
			return err
		}
	}
	b, _ := json.MarshalIndent(list, "", "  ")
	x, _ := a.loadExtras(id)
	delete(x.Switches, name)
	return errors.Join(a.putFile(id, dir+pluginList, string(b)), a.saveExtras(id, x))
}
