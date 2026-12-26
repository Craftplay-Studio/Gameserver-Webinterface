package slave

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Packs are often wrong about the mods a server needs. Many mark every mod as
// needed, and a server crashes with some that draw something. Others leave out
// libraries that are needed. So mods for players are left out, unless a mod
// that stays depends on them.

var modrinthFile = regexp.MustCompile(`^https://cdn\.modrinth\.com/data/([0-9A-Za-z]+)/`)

// clientMods returns the mods of a pack that do not run on a server according
// to Modrinth: path to title.
func clientMods(ctx context.Context, index modrinthIndex) (map[string]string, error) {
	files := map[string]string{} // project ID to path
	for _, f := range index.Files {
		if len(f.Downloads) > 0 && strings.HasPrefix(f.Path, "mods/") {
			if m := modrinthFile.FindStringSubmatch(f.Downloads[0]); m != nil {
				files[m[1]] = path.Clean(f.Path)
			}
		}
	}
	var ids []string
	for id := range files {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := map[string]string{}
	for part := range slices.Chunk(ids, 100) {
		q, _ := json.Marshal(part)
		var projects []struct {
			ID, Title string
			Server    string `json:"server_side"`
		}
		if err := getJSON(ctx, modrinthAPI+"/projects?ids="+url.QueryEscape(string(q)), &projects); err != nil {
			return nil, err
		}
		for _, p := range projects {
			if f := files[p.ID]; f != "" && p.Server == "unsupported" {
				out[f] = p.Title
			}
		}
	}
	return out, nil
}

// dropClientMods removes these mods from the folder files/mods, except those
// that a remaining mod needs.
func dropClientMods(stage *os.Root, client map[string]string, say func(string, ...any)) error {
	entries, err := fs.ReadDir(stage.FS(), "files/mods")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	type mod struct{ ids, needs []string }
	mods := map[string]mod{}
	var open []string // mods that stay and are not looked at yet
	for _, e := range entries {
		p := "mods/" + e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(p, ".jar") {
			continue
		}
		ids, needs := modInfo(stage, "files/"+p)
		mods[p] = mod{ids, needs}
		if _, drop := client[p]; !drop {
			open = append(open, p)
		}
	}
	keep := map[string]bool{}
	for len(open) > 0 {
		p := open[0]
		open = open[1:]
		for _, need := range mods[p].needs {
			for c := range client {
				if !keep[c] && slices.Contains(mods[c].ids, need) {
					keep[c] = true
					open = append(open, c)
				}
			}
		}
	}
	for p, title := range client {
		if _, there := mods[p]; !there || keep[p] {
			continue
		}
		say("Nur für Spieler, weggelassen: %s", title)
		if err := stage.Remove("files/" + p); err != nil {
			return err
		}
	}
	return nil
}

// modInfo reads the names of the mods in a file and what they need.
func modInfo(root *os.Root, name string) (ids, needs []string) {
	z, f, err := openZip(root, name)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	for _, n := range []string{"META-INF/neoforge.mods.toml", "META-INF/mods.toml"} {
		if ids, needs = readModsToml(z, n); len(ids) > 0 {
			break
		}
	}
	var fabric struct {
		ID, Environment string
		Provides        []string
		Depends         map[string]any
	}
	if len(ids) == 0 && zipJSON(z, "fabric.mod.json", &fabric) == nil && fabric.ID != "" {
		ids = append(fabric.Provides, fabric.ID)
		if fabric.Environment != "client" { // otherwise the loader ignores it
			needs = slices.Collect(maps.Keys(fabric.Depends))
		}
	}
	var quilt struct {
		Loader struct {
			ID      string
			Depends []any
		} `json:"quilt_loader"`
	}
	if len(ids) == 0 && zipJSON(z, "quilt.mod.json", &quilt) == nil && quilt.Loader.ID != "" {
		ids = []string{quilt.Loader.ID}
		for _, d := range quilt.Loader.Depends {
			if m, ok := d.(map[string]any); ok {
				d = m["id"]
			}
			if id, ok := d.(string); ok {
				needs = append(needs, id[strings.LastIndex(id, ":")+1:])
			}
		}
	}
	return ids, needs
}

var tomlLine = regexp.MustCompile(`^\s*"?(\w+)"?\s*=\s*["']?([^"'#]*)`)

// readModsToml understands the few lines of this format that matter here.
func readModsToml(z *zip.Reader, name string) (ids, needs []string) {
	f, err := z.Open(name)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	section, block := "", map[string]string{}
	end := func() {
		id := block["modId"]
		switch {
		case id == "":
		case section == "mods":
			ids = append(ids, id)
		case section == "dependencies":
			required := block["mandatory"] == "true" || block["type"] == "required" || (block["mandatory"] == "" && block["type"] == "")
			if required && !strings.EqualFold(block["side"], "CLIENT") {
				needs = append(needs, id)
			}
		}
		block = map[string]string{}
	}
	s := bufio.NewScanner(io.LimitReader(f, 1<<20))
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if strings.HasPrefix(line, "[") {
			end()
			section, _, _ = strings.Cut(strings.Trim(line, "[] \t"), ".")
			section, _, _ = strings.Cut(section, "]")
		} else if m := tomlLine.FindStringSubmatch(line); m != nil {
			block[m[1]] = strings.TrimSpace(m[2])
		}
	}
	end()
	return ids, needs
}
