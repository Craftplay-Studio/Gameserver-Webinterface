package slave

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

var (
	arkActive = regexp.MustCompile(`(?im)^[ \t]*ActiveMods[ \t]*=(.*)$`)
	plainID   = regexp.MustCompile(`(?m)^[ \t]*(\d+)[ \t]*\r?$`)
	kf2ID     = regexp.MustCompile(`(?im)^[ \t]*ServerSubscribedWorkshopItems[ \t]*=[ \t]*(\d+)`)
	dstID     = regexp.MustCompile(`(?m)^[ \t]*\[\s*["']workshop-(\d+)["']\s*\]`)
	dstCall   = regexp.MustCompile(`(?m)^[ \t]*ServerModSetup\(\s*["'](\d+)["']\s*\)`)
)

// foundMods are mods that came with uploaded files: from the lists of the game
// and, for ARK, from its folder. Installed ones are left out.
func (a *Agent) foundMods(id int64, kind, list string) []proto.FoundMod {
	dir := a.serverDir(id)
	out := []proto.FoundMod{}
	known := modIDs(a.loadMods(id))
	add := func(s string, listed bool) {
		n, err := strconv.ParseUint(strings.Trim(strings.TrimSpace(s), `"`), 10, 64)
		if err != nil || n == 0 || slices.Contains(known, strconv.FormatUint(n, 10)) {
			return
		}
		known = append(known, strconv.FormatUint(n, 10))
		out = append(out, proto.FoundMod{Mod: proto.Mod{ID: n}, Listed: listed})
	}
	each := func(file string, re *regexp.Regexp) {
		c, _ := readConfig(dir, file) // often there is none yet
		for _, m := range re.FindAllStringSubmatch(c, -1) {
			for _, s := range strings.Split(m[1], ",") {
				add(s, true)
			}
		}
	}
	switch kind {
	case proto.ModsArk:
		each(arkSettings, arkActive)
		root, err := os.OpenRoot(dir)
		if err != nil {
			return out
		}
		defer root.Close()
		entries, _ := fs.ReadDir(root.FS(), arkMods)
		for _, e := range entries {
			if e.IsDir() && e.Name() != arkOwnMod {
				add(e.Name(), false)
			}
		}
		for i := range out {
			m := installedMod{Mod: out[i].Mod, Kind: kind}
			out[i].Files = keepArk(root, &m, false) == nil
			out[i].Mod = m.Mod
		}
	case proto.ModsIDs:
		each(list, plainID)
	case proto.ModsGmod:
		each(list, gmodID)
	case proto.ModsKF2:
		each(list, kf2ID)
	case proto.ModsAvorion:
		each(list, avorionMod)
	case proto.ModsDST:
		each(list, dstID)
		each(dstSetup, dstCall)
	case proto.ModsUnturned:
		c, _ := readConfig(dir, list)
		var conf struct {
			IDs []json.Number `json:"File_IDs"`
		}
		_ = json.Unmarshal([]byte(c), &conf)
		for _, n := range conf.IDs {
			add(n.String(), true)
		}
	}
	return out
}

func (a *Agent) modsFound(w http.ResponseWriter, r *http.Request, id int64) {
	q := r.URL.Query()
	if p := q.Get("path"); p != "" && !filepath.IsLocal(p) {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	reply(w, a.foundMods(id, q.Get("kind"), q.Get("path")))
}

const arkOwnMod = "111111111" // Primitive Plus is part of the server

// keepArk checks whether the server can load the files of a mod as they are.
// Uploads often lack the .mod file next to the folder, write adds it.
func keepArk(root *os.Root, m *installedMod, write bool) error {
	id := strconv.FormatUint(m.ID, 10)
	folder := arkMods + "/" + id
	info, err := root.ReadFile(folder + "/mod.info")
	name := ""
	if err == nil {
		name, m.Maps, err = arkInfo(info)
	}
	if m.Title == "" {
		m.Title = name
	}
	m.Files = []string{folder, folder + ".mod"}
	if st, err := root.Stat(folder + ".mod"); err == nil && st.Size() > 0 {
		entries, err := fs.ReadDir(root.FS(), folder)
		if err == nil && len(entries) == 0 {
			err = errors.New("der Ordner ist leer")
		}
		return err
	}
	if err != nil {
		return err
	}
	// The Workshop has compressed files, the server cannot read them.
	err = fs.WalkDir(root.FS(), folder, func(p string, d fs.DirEntry, err error) error {
		if err == nil && path.Ext(p) == ".z" {
			return errors.New("die Dateien sind noch gepackt")
		}
		return err
	})
	if err != nil || !write {
		return err
	}
	return writeArkMod(root, folder, id, name, m.Maps)
}

func (a *Agent) keepMod(id int64, m *installedMod) bool {
	if m.Kind != proto.ModsArk {
		return false
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return false
	}
	defer root.Close()
	if keepArk(root, m, true) != nil {
		m.Files, m.Maps = nil, nil
		return false
	}
	m.Updated = 0 // nobody knows which version this is
	return true
}

func modError(m proto.Mod, err error) error {
	if m.Title != "" {
		return fmt.Errorf("Mod %d (%s): %w", m.ID, m.Title, err)
	}
	return fmt.Errorf("Mod %d: %w", m.ID, err)
}
