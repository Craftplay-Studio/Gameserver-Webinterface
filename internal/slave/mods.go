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
	Names []string `json:"names"` // Project Zomboid mod IDs or .pak files inside the item
	App   int      `json:"app"`
	Path  string   `json:"path"`
	Files []string `json:"files"` // files and folders to delete with the mod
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

// modIDs are the installed mods in load order.
func modIDs(mods []installedMod) (out []string) {
	for _, m := range mods {
		out = append(out, strconv.FormatUint(m.ID, 10))
	}
	return out
}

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
	if len(req.Mods) == 0 || len(req.Mods) > 200 || req.GameApp <= 0 || req.Kind == "" || req.Path != "" && !filepath.IsLocal(req.Path) {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	if file := map[string]string{proto.ModsBaro: baroConfig, proto.ModsKF2: req.Path}[req.Kind]; file != "" {
		if _, err := os.Stat(filepath.Join(a.serverDir(id), file)); err != nil {
			fail(w, http.StatusConflict, "Dieses Spiel legt seine Mod-Liste beim ersten Start an. Bitte den Server einmal starten")
			return
		}
	}
	// The server is stopped while its mod files change.
	accepted(w, a.startJob(id, proto.StateBusy, "Mods werden geladen", true, func(j *job) error {
		return a.doInstallMods(id, req, j)
	}))
}

func (a *Agent) doInstallMods(id int64, req proto.ModsRequest, j *job) error {
	if err := os.MkdirAll(a.logDir(id), 0o700); err != nil {
		return err
	}
	a.addPaths(id, req.Path)
	var failed []error
	for i, m := range req.Mods {
		n := installedMod{Mod: m, Kind: req.Kind, App: req.GameApp, Path: req.Path}
		n.Installed = time.Now().Unix()
		if proto.ModsBySlave(req.Kind) && !(req.Keep && a.keepMod(id, &n)) {
			label := fmt.Sprintf("Mod %d von %d wird geladen", i+1, len(req.Mods))
			if err := a.loadMod(id, req, &n, func(p int) { a.report(j, label, p) }); err != nil {
				err = modError(m, err)
				if !req.Keep {
					return err
				}
				failed = append(failed, err) // old servers often have mods that are gone
				continue
			}
		}
		mods := a.loadMods(id)
		if at := slices.IndexFunc(mods, func(x installedMod) bool { return x.ID == m.ID }); at >= 0 {
			for _, f := range mods[at].Files { // names inside a mod may change
				if !slices.Contains(n.Files, f) {
					a.dropFile(id, f)
				}
			}
			mods[at] = n
		} else {
			mods = append(mods, n)
		}
		if err := a.saveMods(id, mods); err != nil {
			return err
		}
	}
	return errors.Join(append(failed, a.listMods(id, nil))...)
}

// loadMod downloads one item and puts it where the game looks for it.
func (a *Agent) loadMod(id int64, req proto.ModsRequest, n *installedMod, progress func(int)) error {
	dir := a.serverDir(id)
	command := fmt.Sprintf("workshop_download_item %d %d validate", req.GameApp, n.ID)
	err := a.steamRun(dir, req.Steam, false, []string{command}, fmt.Sprintf("Success. Downloaded item %d", n.ID),
		filepath.Join(a.logDir(id), "install.log"), func(_ string, p int) { progress(p) })
	if err != nil {
		return err
	}
	content := modContent(req.GameApp, n.ID)
	switch req.Kind {
	case proto.ModsFolder:
		return linkMod(dir, content, n.ID)
	case proto.ModsZomboid:
		n.Names = zomboidNames(dir, content)
		return nil
	case proto.ModsHurt:
		return nil // loaded from where SteamCMD puts it
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := placeMod(root, content, n); err != nil {
		return err
	}
	// The files have moved. Without this SteamCMD would miss them.
	_ = root.RemoveAll(content)
	_ = root.Remove(fmt.Sprintf("steamapps/workshop/appworkshop_%d.acf", req.GameApp))
	return nil
}

func modContent(app int, id uint64) string {
	return fmt.Sprintf("steamapps/workshop/content/%d/%d", app, id)
}

func (a *Agent) dropFile(id int64, name string) {
	if root, err := os.OpenRoot(a.serverDir(id)); err == nil {
		if name != "" && name != "." {
			_ = root.RemoveAll(name)
		}
		root.Close()
	}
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

// addPaths completes what versions before 0.11.0 did not store.
func (a *Agent) addPaths(id int64, path string) {
	mods := a.loadMods(id)
	for i := range mods {
		if mods[i].Path == "" {
			mods[i].Path = path
		}
	}
	if len(mods) > 0 {
		_ = a.saveMods(id, mods)
	}
}

// removeMods takes mods out and sorts the others.
func (a *Agent) removeMods(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.ModsRequest
	if !decode(w, r, &req) {
		return
	}
	// The server is stopped, because some games write their list at the end.
	if req.Path != "" && !filepath.IsLocal(req.Path) {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Mods werden geändert", true, func(*job) error {
		a.addPaths(id, req.Path)
		var keep, removed []installedMod
		for _, m := range a.loadMods(id) {
			if slices.ContainsFunc(req.Mods, func(x proto.Mod) bool { return x.ID == m.ID }) {
				removed = append(removed, m)
			} else {
				keep = append(keep, m)
			}
		}
		place := func(m installedMod) int {
			if at := slices.Index(req.Order, m.ID); at >= 0 {
				return at
			}
			return len(req.Order)
		}
		slices.SortStableFunc(keep, func(x, y installedMod) int { return place(x) - place(y) })
		if err := a.saveMods(id, keep); err != nil {
			return err
		}
		for _, m := range removed {
			if m.Kind == proto.ModsFolder {
				a.dropFile(id, modFolder(m.ID))
			}
			for _, f := range append(m.Files, modContent(req.GameApp, m.ID)) {
				a.dropFile(id, f)
			}
		}
		return a.listMods(id, removed)
	}))
}
