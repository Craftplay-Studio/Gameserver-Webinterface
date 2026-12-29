package slave

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

// UserPaths are the files of an installation without root.
type UserPaths struct{ Bin, Config, State, Units string }

func NewUserPaths(home string) UserPaths {
	return UserPaths{
		Bin:    filepath.Join(home, ".local/bin/gsw-slave"),
		Config: filepath.Join(home, ".config/gsw-slave/config.json"),
		State:  filepath.Join(home, ".local/share/gsw-slave"),
		Units:  filepath.Join(home, ".config/systemd/user"),
	}
}

func userServiceUnit(p UserPaths) string {
	return fmt.Sprintf(`[Unit]
Description=Gameserver-Webinterface Slave

[Service]
ExecStart=%s serve --config %s
Restart=on-failure
NoNewPrivileges=yes

[Install]
WantedBy=default.target
`, p.Bin, p.Config)
}

// sandboxProps hide everything in the home directory except the server's own
// folder. They need unprivileged user namespaces.
func sandboxProps(home, state, instance string) []string {
	return []string{
		"PrivateUsers=yes",
		"PrivateTmp=yes",
		"TemporaryFileSystem=" + home + ":ro",
		"BindReadOnlyPaths=" + filepath.Join(home, ".local/bin/gsw-slave") + " " + state + "/run/" + instance + ".json -" + state + "/wine -" + state + "/tools",
		"BindPaths=" + home + "/server/" + instance + " " + state + "/logs/" + instance + " -" + home + "/clusters/links/" + instance,
		"InaccessiblePaths=-%t/bus -%t/systemd",
	}
}

func userServerUnit(p UserPaths, home string, sandbox bool) string {
	s := fmt.Sprintf(`[Unit]
Description=Gameserver %%i

[Service]
ExecStart=%s run-server %s/run/%%i.json
ExecStop=-%s stop-server %s/run/%%i.json $MAINPID
KillSignal=SIGINT
TimeoutStopSec=90
NoNewPrivileges=yes
LimitNOFILE=100000
`, p.Bin, p.State, p.Bin, p.State)
	if sandbox {
		s += strings.Join(sandboxProps(home, p.State, "%i"), "\n") + "\n"
	}
	return s
}

// probeSandbox checks that the sandbox really hides files. Ubuntu can forbid
// user namespaces, and systemd may then fail or silently skip parts.
func probeSandbox(home, state string) bool {
	marker := filepath.Join(home, ".gsw-sandbox-probe")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return false
	}
	defer os.Remove(marker)
	args := []string{"--user", "--wait", "--collect", "--quiet",
		"-p", "PrivateUsers=yes", "-p", "TemporaryFileSystem=" + home + ":ro",
		"/usr/bin/test", "!", "-e", marker}
	return exec.Command("systemd-run", args...).Run() == nil
}

// MissingLibraries lists packages SteamCMD and the game servers need.
func MissingLibraries() []string {
	var missing []string
	for _, p := range []string{"lib32gcc-s1", "lib32stdc++6", "lib32z1", "libatomic1", "libpulse0"} {
		out, err := exec.Command("dpkg-query", "-W", "-f=${Status}", p).Output()
		if err != nil || !strings.Contains(string(out), "install ok installed") {
			missing = append(missing, p)
		}
	}
	// The number in the name differs from system to system, .NET takes any.
	if found, _ := filepath.Glob("/usr/lib/x86_64-linux-gnu/libicuuc.so.*"); len(found) == 0 {
		icu := map[string]string{"12": "libicu72", "13": "libicu76"}[osRelease("VERSION_ID")]
		missing = append(missing, cmp.Or(icu, "libicu74"))
	}
	return missing
}

// EnsureUserBus makes "systemctl --user" work in shells that did not set it up.
func EnsureUserBus() error {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		os.Setenv("XDG_RUNTIME_DIR", fmt.Sprintf("/run/user/%d", os.Getuid()))
	}
	if out, err := exec.Command("systemctl", "--user", "show-environment").CombinedOutput(); err != nil {
		return fmt.Errorf("systemd für diesen User ist nicht erreichbar. Bitte direkt per SSH als dieser User anmelden (nicht mit su). %s", out)
	}
	return nil
}

// CopySelf installs the running program to dst.
func CopySelf(dst string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if same, err := filepath.EvalSymlinks(dst); err == nil && same == self {
		return nil
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	// Write next to it and rename, because the old program may be running.
	if err := os.WriteFile(dst+".neu", b, 0o755); err != nil {
		return err
	}
	return os.Rename(dst+".neu", dst)
}

// EnableLinger keeps the user's services running without a login and starts
// them at boot. It reports whether that is in effect.
func EnableLinger() bool {
	u, err := user.Current()
	if err != nil {
		return false
	}
	_ = exec.Command("loginctl", "--no-ask-password", "enable-linger").Run()
	out, _ := exec.Command("loginctl", "show-user", u.Username, "-p", "Linger", "--value").Output()
	return strings.TrimSpace(string(out)) == "yes"
}

type UserResult struct{ Sandbox, Linger bool }

// SetupUser installs the slave for the current user, without root.
func SetupUser(listen string) (UserResult, error) {
	var res UserResult
	if os.Geteuid() == 0 {
		return res, errors.New("als normaler User ausführen")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return res, err
	}
	if strings.ContainsAny(home, " \t\"'%") {
		return res, errors.New("das Home-Verzeichnis darf keine Leer- oder Sonderzeichen enthalten")
	}
	if err := EnsureUserBus(); err != nil {
		return res, err
	}
	p := NewUserPaths(home)
	for _, d := range []string{p.State, p.State + "/run", p.State + "/logs", p.State + "/installed", p.State + "/desired",
		filepath.Dir(p.Config), p.Units, home + "/server", home + "/backups", home + "/steamcmd"} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return res, err
		}
	}
	if err := CopySelf(p.Bin); err != nil {
		return res, err
	}
	if _, _, err := Identity(p.State, false); err != nil {
		return res, err
	}
	res.Sandbox = probeSandbox(home, p.State)
	cfg, _ := json.MarshalIndent(Config{Listen: listen, Home: home, State: p.State, Runner: "systemd-user", Sandbox: res.Sandbox}, "", "  ")
	for path, content := range map[string]string{
		p.Config:                         string(cfg) + "\n",
		p.Units + "/gsw-slave.service":   userServiceUnit(p),
		p.Units + "/gsw-server@.service": userServerUnit(p, home, res.Sandbox),
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return res, err
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "gsw-slave"}, {"restart", "gsw-slave"}} {
		if err := run("systemctl", append([]string{"--user"}, args...)...); err != nil {
			return res, err
		}
	}
	res.Linger = EnableLinger()
	return res, nil
}
