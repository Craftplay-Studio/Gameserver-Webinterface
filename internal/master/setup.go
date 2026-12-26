package master

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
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
ExecStart=/usr/bin/gsw-master serve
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
		if err := os.WriteFile(dst, b, 0o600); err != nil {
			return err
		}
		if err := os.Chown(dst, uid, gid); err != nil {
			return err
		}
	}
	return os.Chown(filepath.Dir(c.CertFile), uid, gid)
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

// Setup asks for domain, port, certificate and the first administrator.
func Setup(in io.Reader, out io.Writer) error {
	if err := requireRoot(); err != nil {
		return err
	}
	p := prompter{bufio.NewScanner(in), out}
	old, _ := readSetupConfig(ConfigFile)
	oldHost, oldPort := "", "8443"
	if old.PublicURL != "" {
		if h, port, err := net.SplitHostPort(strings.TrimPrefix(old.PublicURL, "https://")); err == nil {
			oldHost, oldPort = h, port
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
	listen := ":" + strconv.Itoa(port)
	if old.Listen != listen {
		l, err := net.Listen("tcp", listen)
		if err != nil {
			return fmt.Errorf("Port %d ist schon belegt", port)
		}
		l.Close()
	}
	uid, gid, err := ownerIDs()
	if err != nil {
		return err
	}
	c := setupConfig{Config: Config{Listen: listen, DataDir: DataDir,
		PublicURL: "https://" + net.JoinHostPort(domain, strconv.Itoa(port)),
		CertFile:  DataDir + "/tls/cert.pem", KeyFile: DataDir + "/tls/key.pem"}}

	le := "/etc/letsencrypt/live/" + domain
	def := old.SourceCert
	if def == "" {
		if _, err := os.Stat(le + "/fullchain.pem"); err == nil {
			def = le + "/fullchain.pem"
		}
	}
	c.SourceCert = p.ask("Zertifikatsdatei (leer = selbst erzeugtes Zertifikat)", def)
	if c.SourceCert != "" {
		defKey := old.SourceKey
		if defKey == "" {
			defKey = filepath.Join(filepath.Dir(c.SourceCert), "privkey.pem")
		}
		c.SourceKey = p.ask("Schlüsseldatei", defKey)
		if err := writeCert(c, uid, gid); err != nil {
			return err
		}
	} else if _, err := os.Stat(c.CertFile); err != nil || old.SourceCert != "" || oldHost != domain {
		certPEM, keyPEM, err := key.SelfSigned(domain)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(DataDir+"/tls", 0o700); err != nil {
			return err
		}
		if err := errors.Join(os.WriteFile(c.CertFile, certPEM, 0o600), os.WriteFile(c.KeyFile, keyPEM, 0o600)); err != nil {
			return err
		}
	}

	store, err := OpenStore(DataDir)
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
	if err := chownAll(DataDir, uid, gid); err != nil {
		return err
	}

	b, _ := json.MarshalIndent(c, "", "  ")
	files := map[string]string{ConfigFile: string(b) + "\n", "/etc/systemd/system/gsw-master.service": unitFile}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	if c.SourceCert != "" && strings.HasPrefix(c.SourceCert, "/etc/letsencrypt/") {
		if err := os.MkdirAll(filepath.Dir(hookFile), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(hookFile, []byte("#!/bin/sh\nexec /usr/bin/gsw-master copy-cert\n"), 0o755); err != nil {
			return err
		}
	} else {
		_ = os.Remove(hookFile)
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "gsw-master"}, {"restart", "gsw-master"}} {
		if o, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %s", args[0], o)
		}
	}
	fmt.Fprintf(out, "\nFertig. Anmeldung für Administratoren: %s/admin/login\n", c.PublicURL)
	return nil
}

// ResetAdmin is the way back in when password or phone are lost.
func ResetAdmin(config, name string, in io.Reader, out io.Writer) error {
	if name == "" {
		return errors.New("Aufruf: gsw-master reset-admin NAME")
	}
	c, err := LoadConfig(config)
	if err != nil {
		return err
	}
	store, err := OpenStore(c.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	u, err := store.UserByName(name)
	if err != nil || u.Role != RoleAdmin {
		return errors.New("diesen Administrator gibt es nicht")
	}
	pw, err := prompter{bufio.NewScanner(in), out}.newPassword()
	if err != nil {
		return err
	}
	if err := store.SetPassword(u.ID, pw, false); err != nil {
		return err
	}
	if _, err := store.db.Exec("UPDATE users SET totp=NULL, totp_step=0 WHERE id=?", u.ID); err != nil {
		return err
	}
	store.Audit("konsole", "Administrator „"+u.Name+"“ zurückgesetzt")
	fmt.Fprintln(out, "Zurückgesetzt. Bei der nächsten Anmeldung wird der zweite Faktor neu eingerichtet.")
	return nil
}
