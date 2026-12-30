package master

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/safefile"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/slave"
)

const (
	ConfigFile  = "/etc/gsw-master/config.json"
	DataDir     = "/var/lib/gsw-master"
	serviceUser = "gsw-master"
	hookFile    = "/etc/letsencrypt/renewal-hooks/deploy/gsw-master"
)

// setupConfig additionally remembers where the certificate originally comes
// from (usually readable by root only) so it can be copied again after renewal.
type setupConfig struct {
	Config
	SourceCert string `json:"sourceCert,omitempty"`
	SourceKey  string `json:"sourceKey,omitempty"`
}

const unitFile = `[Unit]
Description=Gameserver-Webinterface Master
After=network-online.target
Wants=network-online.target

[Service]
User=gsw-master
ExecStart=/usr/bin/gsw-master serve --config /etc/gsw-master/config.json
Restart=on-failure
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/var/lib/gsw-master
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes

[Install]
WantedBy=multi-user.target
`

type prompter struct {
	in  *bufio.Scanner
	out io.Writer
}

func (p prompter) ask(question, def string) string {
	if def != "" {
		fmt.Fprintf(p.out, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(p.out, "%s: ", question)
	}
	if !p.in.Scan() {
		return def
	}
	if v := strings.TrimSpace(p.in.Text()); v != "" {
		return v
	}
	return def
}

// secret asks for a value without echoing it on a terminal.
func (p prompter) secret(question string) string {
	stty := func(arg string) {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		_ = c.Run()
	}
	stty("-echo")
	defer func() {
		stty("echo")
		fmt.Fprintln(p.out)
	}()
	return p.ask(question, "")
}

func (p prompter) newPassword() (string, error) {
	for range 3 {
		a := p.secret("Passwort (mindestens 10 Zeichen)")
		if err := checkNewPassword(a, p.secret("Passwort wiederholen")); err != nil {
			fmt.Fprintln(p.out, err)
			continue
		}
		return a, nil
	}
	return "", errors.New("kein gültiges Passwort eingegeben")
}

type paths struct {
	config, data, unit, bin string
	user                    bool // installed without root
}

func installPaths() paths {
	if home, err := os.UserHomeDir(); err == nil && os.Geteuid() != 0 {
		return paths{config: home + "/.config/gsw-master/config.json", data: home + "/.local/share/gsw-master",
			unit: home + "/.config/systemd/user/gsw-master.service", bin: home + "/.local/bin/gsw-master", user: true}
	}
	return paths{config: ConfigFile, data: DataDir, unit: "/etc/systemd/system/gsw-master.service", bin: "/usr/bin/gsw-master"}
}

// DefaultConfig is the config file of this kind of installation.
func DefaultConfig() string { return installPaths().config }

func userUnit(pt paths) string {
	return fmt.Sprintf(`[Unit]
Description=Gameserver-Webinterface Master

[Service]
ExecStart=%s serve --config %s
Restart=on-failure
NoNewPrivileges=yes

[Install]
WantedBy=default.target
`, pt.bin, pt.config)
}

func requireRoot() error {
	if os.Geteuid() != 0 {
		return errors.New("bitte als root ausführen (sudo)")
	}
	return nil
}

func ownerIDs() (int, int, error) {
	u, err := user.Lookup(serviceUser)
	if err != nil {
		if out, err := exec.Command("useradd", "--system", "--home-dir", DataDir, "--shell", "/usr/sbin/nologin", serviceUser).CombinedOutput(); err != nil {
			return 0, 0, fmt.Errorf("useradd: %s", out)
		}
		if u, err = user.Lookup(serviceUser); err != nil {
			return 0, 0, err
		}
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return uid, gid, nil
}

func chownAll(dir string, uid, gid int) error {
	return filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(path, uid, gid)
	})
}

func readSetupConfig(path string) (setupConfig, error) {
	var c setupConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// writeCert copies a certificate pair into the data directory.
func writeCert(c setupConfig, uid, gid int) error {
	if c.SourceCert == "" {
		return nil
	}
	if _, err := tls.LoadX509KeyPair(c.SourceCert, c.SourceKey); err != nil {
		return fmt.Errorf("Zertifikat: %w", err)
	}
	for src, dst := range map[string]string{c.SourceKey: c.KeyFile, c.SourceCert: c.CertFile} {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		_ = os.Remove(dst) // it could be a link of the service user
		if err := safefile.Write(dst, b, 0o600); err != nil {
			return err
		}
		if err := os.Lchown(dst, uid, gid); err != nil {
			return err
		}
	}
	return os.Lchown(filepath.Dir(c.CertFile), uid, gid)
}

// CopyCert is run by certbot after a renewal.
func CopyCert(config string) error {
	if err := requireRoot(); err != nil {
		return err
	}
	c, err := readSetupConfig(config)
	if err != nil {
		return err
	}
	uid, gid, err := ownerIDs()
	if err != nil {
		return err
	}
	return writeCert(c, uid, gid)
}

// nginxRules pass everything on to the master.
func nginxRules(port int) string {
	return fmt.Sprintf(`location / {
    proxy_pass https://127.0.0.1:%d;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_request_buffering off;
    proxy_buffering off;
    proxy_read_timeout 1h;
    proxy_send_timeout 1h;
    client_max_body_size 0;
}
`, port)
}

// Setup asks for domain, port, certificate and the first administrator.
func Setup(in io.Reader, out io.Writer) error {
	pt := installPaths()
	if pt.user {
		if err := slave.EnsureUserBus(); err != nil {
			return err
		}
	}
	p := prompter{bufio.NewScanner(in), out}
	old, _ := readSetupConfig(pt.config)
	oldHost, oldPort := "", "8443"
	if old.PublicURL != "" {
		oldHost = strings.TrimPrefix(old.PublicURL, "https://")
		if h, _, err := net.SplitHostPort(oldHost); err == nil {
			oldHost = h
		}
		if _, port, err := net.SplitHostPort(old.Listen); err == nil {
			oldPort = port
		}
	}
	domain := p.ask("Domain oder IP-Adresse des Webinterfaces", oldHost)
	if domain == "" || strings.ContainsAny(domain, "/ ") {
		return errors.New("bitte nur Domain oder IP angeben, ohne https://")
	}
	port, err := strconv.Atoi(p.ask("Port des Webinterfaces", oldPort))
	if err != nil || port < 1 || port > 65535 {
		return errors.New("ungültiger Port")
	}
	def := "nein"
	if old.Proxy {
		def = "ja"
	}
	proxy := false
	switch strings.ToLower(p.ask("Leitet ein Webserver auf diesem Rechner, zum Beispiel Plesk, die Domain hierher weiter? (ja/nein)", def)) {
	case "ja", "j", "yes", "y":
		proxy = true
	case "nein", "n", "no":
	default:
		return errors.New("bitte mit ja oder nein antworten")
	}
	listen := ":" + strconv.Itoa(port)
	publicURL := "https://" + net.JoinHostPort(domain, strconv.Itoa(port))
	if proxy {
		listen = "127.0.0.1" + listen
		publicURL = "https://" + domain
	}
	if old.Listen == "" || oldPort != strconv.Itoa(port) {
		l, err := net.Listen("tcp", listen)
		if err != nil {
			return fmt.Errorf("Port %d ist schon belegt", port)
		}
		l.Close()
	}
	uid, gid := os.Getuid(), os.Getgid()
	if !pt.user {
		if uid, gid, err = ownerIDs(); err != nil {
			return err
		}
	} else if port < 1024 {
		return errors.New("ohne root geht nur ein Port ab 1024")
	}
	c := setupConfig{Config: Config{Listen: listen, DataDir: pt.data,
		PublicURL: publicURL, Proxy: proxy,
		CertFile: pt.data + "/tls/cert.pem", KeyFile: pt.data + "/tls/key.pem"}}

	le := "/etc/letsencrypt/live/" + domain
	def = old.SourceCert
	if def == "" {
		if _, err := os.ReadFile(le + "/privkey.pem"); err == nil {
			def = le + "/fullchain.pem"
		}
	}
	if !proxy { // the web server in front has the certificate that visitors see
		c.SourceCert = p.ask("Zertifikatsdatei (leer = selbst erzeugtes Zertifikat)", def)
	}
	if c.SourceCert != "" {
		defKey := old.SourceKey
		if defKey == "" {
			defKey = filepath.Join(filepath.Dir(c.SourceCert), "privkey.pem")
		}
		c.SourceKey = p.ask("Schlüsseldatei", defKey)
		if pt.user {
			// Read the files where they are, so a renewal is picked up by itself.
			c.CertFile, c.KeyFile = c.SourceCert, c.SourceKey
			if _, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile); err != nil {
				return fmt.Errorf("Zertifikat: %w", err)
			}
		} else if err := writeCert(c, uid, gid); err != nil {
			return err
		}
	} else if _, err := os.Stat(c.CertFile); err != nil || old.SourceCert != "" || oldHost != domain {
		certPEM, keyPEM, err := key.SelfSigned(domain)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(pt.data+"/tls", 0o700); err != nil {
			return err
		}
		if err := errors.Join(safefile.Write(c.CertFile, certPEM, 0o600), safefile.Write(c.KeyFile, keyPEM, 0o600)); err != nil {
			return err
		}
	}

	store, err := OpenStore(pt.data)
	if err != nil {
		return err
	}
	defer store.Close()
	if n, err := store.adminCount(); err != nil {
		return err
	} else if n == 0 {
		fmt.Fprintln(out, "\nErster Administrator")
		name := p.ask("Benutzername", "admin")
		email := p.ask("E-Mail-Adresse", "")
		if err := checkAccount(name, email, RoleAdmin); err != nil {
			return err
		}
		pw, err := p.newPassword()
		if err != nil {
			return err
		}
		if _, err := store.CreateUser(name, email, pw, RoleAdmin, false); err != nil {
			return uniqueErr(err)
		}
	}
	store.Close()
	if err := chownAll(pt.data, uid, gid); err != nil {
		return err
	}

	b, _ := json.MarshalIndent(c, "", "  ")
	unit := unitFile
	if pt.user {
		unit = userUnit(pt)
		if err := slave.CopySelf(pt.bin); err != nil {
			return err
		}
	}
	files := map[string]string{pt.config: string(b) + "\n", pt.unit: unit}
	place := release.NewPlace("gsw-master", pt.data)
	if place.System {
		maps.Copy(files, place.Units())
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	// A certificate that only root can renew and read is copied by a certbot hook.
	if !pt.user {
		if strings.HasPrefix(c.SourceCert, "/etc/letsencrypt/") {
			if err := os.MkdirAll(filepath.Dir(hookFile), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(hookFile, []byte("#!/bin/sh\nexec /usr/bin/gsw-master copy-cert\n"), 0o755); err != nil {
				return err
			}
		} else {
			_ = os.Remove(hookFile)
		}
	}
	steps := [][]string{{"daemon-reload"}, {"enable", "gsw-master"}, {"restart", "gsw-master"}}
	if place.System {
		steps = append(steps, []string{"enable", "--now", place.PathUnit()})
	}
	for _, args := range steps {
		if pt.user {
			args = append([]string{"--user"}, args...)
		}
		if o, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), o)
		}
	}
	if pt.user && !slave.EnableLinger() {
		fmt.Fprintf(out, "\nDamit der Master nach dem Abmelden und nach Neustarts läuft, einmalig mit root:\n  sudo loginctl enable-linger %s\n", os.Getenv("USER"))
	}
	if proxy {
		fmt.Fprintf(out, "\nFalls die Weiterleitung noch fehlt: in Plesk den Proxy-Modus der Domain ausschalten und als zusätzliche nginx-Anweisungen eintragen:\n\n%s", nginxRules(port))
	}
	fmt.Fprintf(out, "\nFertig. Anmeldung für Administratoren: %s/admin/login\n", c.PublicURL)
	return nil
}

// ChangePassword gives an administrator a new password from the console. With
// reset the second factor has to be set up again, for a lost phone.
func ChangePassword(config, name string, reset bool, in io.Reader, out io.Writer) error {
	c, err := LoadConfig(config)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(c.DataDir, "gsw.db")); err != nil {
		return fmt.Errorf("die Daten des Masters sind nicht lesbar, bitte als root oder mit sudo aufrufen: %w", err)
	}
	store, err := OpenStore(c.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	p := prompter{bufio.NewScanner(in), out}
	if name == "" {
		users, err := store.Users()
		if err != nil {
			return err
		}
		var names []string
		for _, u := range users {
			if u.Role == RoleAdmin {
				names = append(names, u.Name)
			}
		}
		if len(names) == 0 {
			return errors.New("es gibt noch keinen Administrator, lege ihn mit gsw-master setup an")
		}
		fmt.Fprintln(out, "Administratoren:", strings.Join(names, ", "))
		def := ""
		if len(names) == 1 {
			def = names[0]
		}
		name = p.ask("Name", def)
	}
	u, err := store.UserByName(name)
	if err != nil || u.Role != RoleAdmin {
		return errors.New("diesen Administrator gibt es nicht")
	}
	fmt.Fprintf(out, "Neues Passwort für „%s“. Beim Tippen ist nichts zu sehen.\n", u.Name)
	pw, err := p.newPassword()
	if err != nil {
		return err
	}
	if err := store.SetPassword(u.ID, pw, false); err != nil {
		return err
	}
	if !reset {
		store.Audit("konsole", "Passwort von Administrator „"+u.Name+"“ geändert")
		fmt.Fprintln(out, "Das Passwort ist geändert, alle Anmeldungen dieses Kontos sind beendet. Der zweite Faktor bleibt wie er war.")
		return nil
	}
	if _, err := store.db.Exec("UPDATE users SET totp=NULL, totp_step=0 WHERE id=?", u.ID); err != nil {
		return err
	}
	store.Audit("konsole", "Administrator „"+u.Name+"“ zurückgesetzt")
	fmt.Fprintln(out, "Zurückgesetzt. Bei der nächsten Anmeldung wird der zweite Faktor neu eingerichtet.")
	return nil
}
