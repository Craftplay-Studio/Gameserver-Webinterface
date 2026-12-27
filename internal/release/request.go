package release

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// A service cannot replace itself, because the update stops it. So it leaves a
// request, and the updater runs in a unit of its own. System-wide, that is a
// unit of root that a path unit starts. It believes nothing in the request
// except the access token: it always installs the newest release from GitHub.

// Place is where one installed program keeps its update files.
type Place struct {
	Name   string // gsw-master or gsw-slave
	Data   string
	System bool // installed by root
}

func NewPlace(name, data string) Place {
	return Place{Name: name, Data: data, System: data == "/var/lib/"+name}
}

// Dir belongs to whoever runs the updater. In a folder of the service, root
// could be led to other files by a link.
func (p Place) Dir() string {
	if p.System {
		return "/var/lib/gsw-update/" + p.Name
	}
	return filepath.Join(p.Data, "update")
}

func (p Place) request() string { return filepath.Join(p.Data, "update-request") }
func (p Place) result() string  { return filepath.Join(p.Dir(), "result.json") }
func (p Place) unit() string    { return p.Name + "-update" }

// Units are the files that Setup writes for a system-wide installation.
func (p Place) Units() map[string]string {
	return map[string]string{
		"/etc/systemd/system/" + p.unit() + ".path": fmt.Sprintf(`[Unit]
Description=Update für %s auf Wunsch des Webinterfaces

[Path]
PathExists=%s

[Install]
WantedBy=multi-user.target
`, p.Name, p.request()),
		"/etc/systemd/system/" + p.unit() + ".service": fmt.Sprintf(`[Unit]
Description=Update für %s

[Service]
Type=oneshot
ExecStart=/usr/bin/%s update --requested
`, p.Name, p.Name),
	}
}

// PathUnit has to be enabled after Units are written.
func (p Place) PathUnit() string { return p.unit() + ".path" }

// Possible reports whether this installation can update itself.
func (p Place) Possible() bool {
	file := "/etc/systemd/system/" + p.PathUnit()
	if !p.System {
		home, err := os.UserHomeDir()
		if err != nil || p.Data != filepath.Join(home, ".local/share", p.Name) {
			return false
		}
		file = filepath.Join(home, ".local/bin", p.Name)
	}
	_, err := os.Stat(file)
	return err == nil
}

type request struct {
	Token string `json:"token"`
}

// Start asks for an update and returns at once.
func (p Place) Start(token string) error {
	if !p.Possible() {
		return errors.New("Diese Installation kann sich nicht selbst aktualisieren.")
	}
	if s := p.State(); s != nil && s.Running {
		return errors.New("Es läuft schon ein Update.")
	}
	b, _ := json.Marshal(request{token})
	tmp := p.request() + ".neu"
	_ = os.Remove(tmp)
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.request()); err != nil {
		return err
	}
	if p.System {
		return nil // the path unit sees it
	}
	home, _ := os.UserHomeDir()
	out, err := exec.Command("systemd-run", "--user", "--collect", "--quiet", "--unit", p.unit(),
		filepath.Join(home, ".local/bin", p.Name), "update", "--requested").CombinedOutput()
	if err != nil {
		_ = os.Remove(p.request())
		return fmt.Errorf("Das Update startet nicht: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Take removes the request and returns its token.
func (p Place) Take() (string, error) {
	f, err := os.OpenFile(p.request(), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if rerr := os.RemoveAll(p.request()); err == nil {
		err = rerr
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	var r request
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&r) != nil || strings.ContainsAny(r.Token, "\r\n") {
		return "", errors.New("die Anfrage ist unlesbar")
	}
	return r.Token, nil
}

// Report stores how the update goes. Only the updater calls it.
func (p Place) Report(s proto.Update) error {
	if err := os.MkdirAll(p.Dir(), 0o755); err != nil {
		return err
	}
	s.Time = time.Now().Unix()
	b, _ := json.Marshal(s)
	if err := os.WriteFile(p.result()+".neu", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p.result()+".neu", p.result())
}

// State is the running or the last update, nil if there was none.
func (p Place) State() *proto.Update {
	if st, err := os.Lstat(p.request()); err == nil {
		if time.Since(st.ModTime()) < time.Minute {
			return &proto.Update{Running: true, Time: st.ModTime().Unix()}
		}
		return &proto.Update{Error: "Das Update wurde nicht gestartet.", Time: st.ModTime().Unix()}
	}
	b, err := os.ReadFile(p.result())
	var s proto.Update
	if err != nil || json.Unmarshal(b, &s) != nil {
		return nil
	}
	if s.Running && time.Since(time.Unix(s.Time, 0)) > 20*time.Minute {
		s.Running, s.Error = false, "Das Update wurde unterbrochen."
	}
	return &s
}
