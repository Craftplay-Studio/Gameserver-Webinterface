package slave

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

func (a *Agent) place() release.Place { return release.NewPlace("gsw-slave", a.cfg.State) }

// update lets the updater replace this program. Game servers keep running,
// but tasks would be lost.
func (a *Agent) update(w http.ResponseWriter, r *http.Request) {
	var in proto.UpdateRequest
	if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	a.mu.Lock()
	working := false
	for _, j := range a.jobs {
		working = working || j.active
	}
	a.mu.Unlock()
	if working {
		fail(w, http.StatusConflict, "Auf diesem Slave läuft gerade eine Aufgabe, zum Beispiel eine Installation oder ein Backup. Bitte warte, bis sie fertig ist.")
		return
	}
	if err := a.place().Start(in.Token); err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	reply(w, struct{}{})
}
