package slave

import (
	"errors"
	"log"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// job is a long task of one server: installing, backing up, restoring, mods.
type job struct {
	state    string // proto.StateInstalling or proto.StateBusy
	active   bool   // blocks other tasks
	failed   bool
	progress int
	message  string
	after    func() error // runs when the server is up again
}

var errBusy = errors.New("Für diesen Server läuft gerade eine Aufgabe, bitte warten")

func (a *Agent) busy(id int64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[id]
	return j != nil && j.active
}

func (a *Agent) report(j *job, msg string, pct int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j.message, j.progress = msg, pct
}

// startJob runs task in the background. If stop is set, a running game server
// is stopped first and started again afterwards. A failed installation marks
// the server as broken, other failures only leave a message.
func (a *Agent) startJob(id int64, state, message string, stop bool, task func(*job) error) error {
	a.mu.Lock()
	if j := a.jobs[id]; j != nil && j.active {
		a.mu.Unlock()
		return errBusy
	}
	j := &job{state: state, active: true, message: message}
	a.jobs[id] = j
	a.mu.Unlock()
	go func() {
		err := func() error {
			wasRunning := a.runner.State(id) == proto.StateRunning
			if wasRunning && stop {
				a.report(j, "Der Server wird gestoppt", 0)
				if err := a.runner.Stop(id); err != nil {
					return err
				}
			}
			err := task(j)
			if wasRunning && stop {
				a.report(j, "Der Server wird wieder gestartet", 100)
				a.relaunch(id)
				if serr := a.runner.Start(id, a.launchFile(id), a.desiredMemory(id)); serr != nil {
					err = errors.Join(err, serr)
				}
			}
			return err
		}()
		if err == nil && j.after != nil {
			// The server runs again, so this must not block anything.
			a.mu.Lock()
			j.active, j.message = false, "Backup wird kopiert"
			a.mu.Unlock()
			err = j.after()
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if err != nil {
			log.Printf("Server %d: %v", id, err)
			j.active, j.failed, j.message = false, true, err.Error()
			return
		}
		if a.jobs[id] == j { // a newer task may have taken its place
			delete(a.jobs, id)
		}
	}()
	return nil
}

// occupy blocks other tasks of a server during a request. The caller calls
// done at the end; nothing is left to see then.
func (a *Agent) occupy(id int64, message string) (j *job, done func(), err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if j := a.jobs[id]; j != nil && j.active {
		return nil, nil, errBusy
	}
	j = &job{state: proto.StateBusy, active: true, message: message}
	a.jobs[id] = j
	return j, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.jobs, id)
	}, nil
}
