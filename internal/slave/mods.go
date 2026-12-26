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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// installedMod is what the slave remembers about a mod.
type installedMod struct {
	proto.Mod
	Kind  string   `json:"kind"`
	Names []string `json:"names"` // Project Zomboid mod IDs inside the item
}

func (a *Agent) modsFile(id int64) string {
	return filepath.Join(a.cfg.State, "mods", strconv.FormatInt(id, 10)+".json")
}

func (a *Agent) loadMods(id int64) (out []installedMod) {
	b, _ := os.ReadFile(a.modsFile(id))
	_ = json.Unmarshal(b, &out)
	return out
}

func (a *Agent) saveMods(id int64, mods []installedMod) error {
	if err := os.MkdirAll(filepath.Dir(a.modsFile(id)), 0o750); err != nil {
		return err
	}
	b, _ := json.Marshal(mods)
	return os.WriteFile(a.modsFile(id), b, 0o600)
}

func modFolder(id uint64) string { return "@" + strconv.FormatUint(id, 10) }

// modParameter is the value of {MODS} in start commands.
func (a *Agent) modParameter(id int64) string {
	var names []string
	for _, m := range a.loadMods(id) {
		if m.Kind == proto.ModsFolder {
			names = append(names, modFolder(m.ID))
		}
	}
	return strings.Join(names, ";")
}

func (a *Agent) mods(w http.ResponseWriter, _ *http.Request, id int64) {
	out := []proto.Mod{}
	for _, m := range a.loadMods(id) {
		out = append(out, m.Mod)
	}
	reply(w, out)
}

func (a *Agent) installMods(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.ModsRequest
	if !decode(w, r, &req) {
		return
	}
	if len(req.Mods) == 0 || len(req.Mods) > 200 || req.GameApp <= 0 ||
		(req.Kind != proto.ModsFolder && req.Kind != proto.ModsZomboid) {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	// The server is stopped while its mod files change.
	accepted(w, a.startJob(id, proto.StateBusy, "Mods werden geladen", true, func(j *job) error {
		return a.doInstallMods(id, req, j)
	}))
}

func (a *Agent) doInstallMods(id int64, req proto.ModsRequest, j *job) error {
	dir := a.serverDir(id)
	if err := os.MkdirAll(a.logDir(id), 0o700); err != nil {
		return err
	}
	for i, m := range req.Mods {
		label := fmt.Sprintf("Mod %d von %d wird geladen", i+1, len(req.Mods))
		command := fmt.Sprintf("workshop_download_item %d %d validate", req.GameApp, m.ID)
		err := a.steamRun(dir, req.Steam, false, []string{command}, fmt.Sprintf("Success. Downloaded item %d", m.ID),
			filepath.Join(a.logDir(id), "install.log"), func(_ string, p int) { a.report(j, label, p) })
		if err != nil {
			return fmt.Errorf("Mod %d: %w", m.ID, err)
		}
		n := installedMod{Mod: m, Kind: req.Kind}
		n.Installed = time.Now().Unix()
		content := fmt.Sprintf("steamapps/workshop/content/%d/%d", req.GameApp, m.ID)
		switch req.Kind {
		case proto.ModsFolder:
			err = linkMod(dir, content, m.ID)
		case proto.ModsZomboid:
			n.Names = zomboidNames(dir, content)
		}
		if err != nil {
			return err
		}
		mods := a.loadMods(id)
		if at := slices.IndexFunc(mods, func(x installedMod) bool { return x.ID == m.ID }); at >= 0 {
			mods[at] = n
		} else {
			mods = append(mods, n)
		}
		if err := a.saveMods(id, mods); err != nil {
			return err
		}
	}
	if req.Kind == proto.ModsZomboid {
		return a.zomboidIni(id, req.Ini, nil)
	}
	return nil
}

// linkMod makes a downloaded item loadable for Arma 3 and DayZ: a folder @ID,
// lower case names because Linux cares, and the signature keys in keys/.
func linkMod(dir, content string, id uint64) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var names []string
	err = fs.WalkDir(root.FS(), content, func(p string, d fs.DirEntry, err error) error {
		if p != content {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, p := range slices.Backward(names) { // contents before their folder
		if base := path.Base(p); base != strings.ToLower(base) {
			if err := root.Rename(p, path.Join(path.Dir(p), strings.ToLower(base))); err != nil {
				return err
			}
		}
	}
	link := modFolder(id)
	_ = root.Remove(link)
	if err := root.Symlink(content, link); err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), content, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || path.Ext(p) != ".bikey" {
			return err
		}
		b, err := root.ReadFile(p)
		if err != nil {
			return err
		}
		if err := root.MkdirAll("keys", 0o750); err != nil {
			return err
		}
		_ = root.Remove("keys/" + path.Base(p))
		return root.WriteFile("keys/"+path.Base(p), b, 0o640)
	})
}

// zomboidNames reads the mod IDs from the mod.info files of a Workshop item.
func zomboidNames(dir, content string) (out []string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	_ = fs.WalkDir(root.FS(), content, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != "mod.info" || !d.Type().IsRegular() {
			return nil
		}
		b, err := root.ReadFile(p)
		if err != nil {
			return nil
		}
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "id="); ok && v != "" && !strings.ContainsAny(v, ";=") && !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
		return nil
	})
	return out
}

// zomboidIni lists the installed mods in the server's ini file. The entries of
// removed mods are taken out, anything added by hand stays.
func (a *Agent) zomboidIni(id int64, ini string, removed []installedMod) error {
	dir := a.serverDir(id)
	content, err := readConfig(dir, ini)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var items, names, dropItems, dropNames []string
	for _, m := range a.loadMods(id) {
		items = append(items, strconv.FormatUint(m.ID, 10))
		names = append(names, m.Names...)
	}
	for _, m := range removed {
		dropItems = append(dropItems, strconv.FormatUint(m.ID, 10))
		dropNames = append(dropNames, m.Names...)
	}
	content = mergeList(content, "WorkshopItems", items, dropItems)
	content = mergeList(content, "Mods", names, dropNames)
	return saveConfig(dir, ini, content)
}

// mergeList edits a line "key=a;b;c".
func mergeList(content, key string, add, drop []string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, key+"=") })
	var cur []string
	if at >= 0 {
		for _, v := range strings.Split(strings.TrimSpace(strings.TrimPrefix(lines[at], key+"=")), ";") {
			if v != "" && !slices.Contains(drop, v) {
				cur = append(cur, v)
			}
		}
	}
	for _, v := range add {
		if !slices.Contains(cur, v) {
			cur = append(cur, v)
		}
	}
	line := key + "=" + strings.Join(cur, ";")
	switch {
	case at >= 0:
		lines[at] = line
	case content == "":
		lines = []string{line}
	default:
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

func (a *Agent) removeMods(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.ModsRequest
	if !decode(w, r, &req) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	var keep, removed []installedMod
	for _, m := range a.loadMods(id) {
		if slices.ContainsFunc(req.Mods, func(x proto.Mod) bool { return x.ID == m.ID }) {
			removed = append(removed, m)
		} else {
			keep = append(keep, m)
		}
	}
	err := a.saveMods(id, keep)
	if root, rerr := os.OpenRoot(a.serverDir(id)); rerr == nil {
		for _, m := range removed {
			_ = root.Remove(modFolder(m.ID))
			_ = root.RemoveAll(fmt.Sprintf("steamapps/workshop/content/%d/%d", req.GameApp, m.ID))
		}
		root.Close()
	}
	if err == nil && req.Kind == proto.ModsZomboid {
		err = a.zomboidIni(id, req.Ini, removed)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
