package slave

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

const (
	ConfigFile = "/etc/gsw-slave/config.json"
	StateDir   = "/var/lib/gsw-slave"
)

var userRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// ServiceUnit is the unit of the slave agent itself.
func ServiceUnit(name string) string {
	return fmt.Sprintf(`[Unit]
Description=Gameserver-Webinterface Slave
After=network-online.target
Wants=network-online.target

[Service]
User=%s
ExecStart=/usr/bin/gsw-slave serve --config /etc/gsw-slave/config.json
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=full
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
`, name)
}

// ServerUnit is the template for the game server units. Every instance sees
// only its own folder. PrivateUsers keeps it from reaching into other
// processes of the same user, and without D-Bus it cannot control units.
func ServerUnit(name, home string) string {
	return fmt.Sprintf(`[Unit]
Description=Gameserver %%i
After=network-online.target

[Service]
User=%[1]s
ExecStart=/usr/bin/gsw-slave run-server %%i
ExecStop=-/usr/bin/gsw-slave stop-server %%i $MAINPID
KillSignal=SIGINT
TimeoutStopSec=90
LimitNOFILE=100000
NoNewPrivileges=yes
PrivateUsers=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectKernelTunables=yes
ProtectControlGroups=yes
ProtectProc=invisible
TemporaryFileSystem=%[2]s:ro %[3]s:ro
BindPaths=%[2]s/server/%%i %[3]s/logs/%%i -%[2]s/clusters/links/%%i
BindReadOnlyPaths=%[3]s/run/%%i.json -%[3]s/wine -%[3]s/tools
InaccessiblePaths=-/root -/run/dbus -/run/systemd/private
`, name, home, StateDir)
}

// PolkitRule lets the slave user control the game server units and nothing else.
func PolkitRule(name string) string {
	return fmt.Sprintf(`polkit.addRule(function(action, subject) {
    if (action.id == "org.freedesktop.systemd1.manage-units" && subject.user == %q) {
        var unit = action.lookup("unit");
        var verb = action.lookup("verb");
        if (unit && /^gsw-server@[0-9]+\.service$/.test(unit) &&
            ["start", "stop", "restart", "reset-failed", "set-property"].indexOf(verb) >= 0) {
            return polkit.Result.YES;
        }
    }
});
`, name)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v: %s", name, err, out)
	}
	return nil
}

// Setup installs the slave for the given user. It must run as root.
func Setup(name, listen string) error {
	if os.Geteuid() != 0 {
		return errors.New("bitte als root ausführen (sudo gsw-slave setup)")
	}
	if !userRe.MatchString(name) || name == "root" {
		return errors.New("ungültiger Benutzername (root ist nicht erlaubt)")
	}
	u, err := user.Lookup(name)
	if err != nil {
		if err := run("useradd", "--create-home", "--shell", "/usr/sbin/nologin", name); err != nil {
			return err
		}
		if u, err = user.Lookup(name); err != nil {
			return err
		}
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if uid == 0 {
		return errors.New("der Slave darf nicht als root laufen")
	}
	dirs := []string{StateDir, StateDir + "/run", StateDir + "/logs", StateDir + "/installed", StateDir + "/desired",
		u.HomeDir + "/server", u.HomeDir + "/backups", u.HomeDir + "/steamcmd"}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
		// Lchown, because the slave user could have put a link here.
		if err := os.Lchown(d, uid, gid); err != nil {
			return err
		}
	}
	if _, _, err := Identity(StateDir, false); err != nil {
		return err
	}
	for _, f := range []string{"secret", "cert.pem", "key.pem"} {
		if err := os.Lchown(filepath.Join(StateDir, f), uid, gid); err != nil {
			return err
		}
	}
	cfg, _ := json.MarshalIndent(Config{Listen: listen, Home: u.HomeDir, State: StateDir, Runner: "systemd"}, "", "  ")
	files := map[string]string{
		ConfigFile:                                 string(cfg) + "\n",
		"/etc/systemd/system/gsw-slave.service":    ServiceUnit(name),
		"/etc/systemd/system/gsw-server@.service":  ServerUnit(name, u.HomeDir),
		"/etc/polkit-1/rules.d/50-gsw-slave.rules": PolkitRule(name),
	}
	place := release.NewPlace("gsw-slave", StateDir)
	maps.Copy(files, place.Units())
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "gsw-slave"}, {"enable", "--now", place.PathUnit()}, {"restart", "gsw-slave"}} {
		if err := run("systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

// LoadConfig reads the config file written by Setup.
func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("Konfiguration fehlt, zuerst \"sudo gsw-slave setup\" ausführen: %w", err)
	}
	return c, json.Unmarshal(b, &c)
}

// OwnerName returns the user a home directory belongs to.
func OwnerName(home string) (string, error) {
	var st syscall.Stat_t
	if err := syscall.Stat(home, &st); err != nil {
		return "", err
	}
	u, err := user.LookupId(strconv.Itoa(int(st.Uid)))
	if err != nil {
		return "", err
	}
	return u.Username, nil
}
