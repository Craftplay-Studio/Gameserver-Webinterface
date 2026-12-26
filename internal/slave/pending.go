package slave

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Many games write their configuration when they stop and would undo a change
// made while they run. Such changes are kept and applied again at the start.

func (a *Agent) pendingFile(id int64) string {
	return filepath.Join(a.cfg.State, "run", strconv.FormatInt(id, 10)+".pending")
}

func (a *Agent) pending(id int64) []proto.Setting {
	var out []proto.Setting
	b, _ := os.ReadFile(a.pendingFile(id))
	_ = json.Unmarshal(b, &out)
	return out
}

func (a *Agent) setPending(id int64, set []proto.Setting) error {
	if len(set) == 0 {
		err := os.Remove(a.pendingFile(id))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	b, _ := json.Marshal(set)
	return os.WriteFile(a.pendingFile(id), b, 0o600)
}

func (a *Agent) applyPending(id int64) error {
	for _, s := range a.pending(id) {
		// A value the game no longer knows must not prevent the start.
		_ = applySettings(a.serverDir(id), []proto.Setting{s})
	}
	return a.setPending(id, nil)
}

// dropPending forgets the changes to a file that was edited by hand.
func (a *Agent) dropPending(id int64, file string) {
	var keep []proto.Setting
	for _, s := range a.pending(id) {
		if path.Clean(s.Path) != path.Clean(file) {
			keep = append(keep, s)
		}
	}
	_ = a.setPending(id, keep)
}

// saveSettings changes single values of configuration files.
func (a *Agent) saveSettings(w http.ResponseWriter, r *http.Request, id int64) {
	var set []proto.Setting
	if !decode(w, r, &set) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	running := a.runner.State(id) == proto.StateRunning
	if !running {
		_ = a.applyPending(id)
	}
	err := applySettings(a.serverDir(id), set)
	if err == nil && running {
		all := a.pending(id)
		for _, s := range set {
			same := func(o proto.Setting) bool { return o.Path == s.Path && o.Section == s.Section && o.Key == s.Key }
			replaced := false
			for i := range all {
				if same(all[i]) {
					all[i], replaced = s, true
				}
			}
			if !replaced {
				all = append(all, s)
			}
		}
		err = a.setPending(id, all)
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
