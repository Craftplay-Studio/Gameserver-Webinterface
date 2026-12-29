// gsw-slave runs game servers on behalf of the master.
package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/service"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/slave"
)

var version = "dev"

const usage = `gsw-slave

  setup [--listen :9440]                       als normaler User einrichten
  setup [--user NAME]                          als root systemweit einrichten
  key [--new]                                  Key anzeigen oder neu erzeugen
` + service.Usage

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	if known, err := service.New("gsw-slave", version).Handle(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	} else if known {
		return
	}
	var err error
	args := os.Args[2:]
	switch os.Args[1] {
	case "setup":
		err = setup(args)
	case "key":
		err = showKey(args)
	case "serve":
		err = serve(args)
	case "run-server", "stop-server":
		if len(args) < 1 {
			log.Fatal("Server-ID fehlt")
		}
		file := args[0]
		// The system-wide unit passes only the ID, the user unit the file.
		if id, perr := strconv.ParseInt(file, 10, 64); perr == nil {
			file = filepath.Join(slave.StateDir, "run", strconv.FormatInt(id, 10)+".json")
		}
		if os.Args[1] == "run-server" {
			err = slave.Exec(file)
		} else if len(args) == 2 { // without a process there is nothing to stop
			pid, _ := strconv.Atoi(args[1])
			err = slave.StopServer(file, pid)
		}
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func printKey(state, listen string, renew bool) error {
	k, _, err := slave.Identity(state, renew)
	if err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(listen)
	fmt.Printf("Kontrollport: %s\nKey: %s\nTrage Adresse, Port und Key im Webinterface unter \"Slaves\" ein.\n", port, k)
	return nil
}

// defaultConfig is the system-wide file for root and the user's own otherwise.
func defaultConfig() string {
	if home, err := os.UserHomeDir(); err == nil && os.Geteuid() != 0 {
		return slave.NewUserPaths(home).Config
	}
	return slave.ConfigFile
}

func setupUser(listen string) error {
	res, err := slave.SetupUser(listen)
	if err != nil {
		return err
	}
	home, _ := os.UserHomeDir()
	if err := printKey(slave.NewUserPaths(home).State, listen, false); err != nil {
		return err
	}
	if miss := slave.MissingLibraries(); len(miss) > 0 {
		fmt.Printf("\nEs fehlen Systembibliotheken. Einmalig mit root:\n  sudo apt install %s\n", strings.Join(miss, " "))
	}
	if !res.Linger {
		fmt.Printf("\nDamit alles nach dem Abmelden und nach Neustarts läuft, einmalig mit root:\n  sudo loginctl enable-linger %s\n", os.Getenv("USER"))
	}
	if !res.Sandbox {
		fmt.Println("\nHinweis: Dieser Rechner erlaubt keine Abschottung für normale User. Die Gameserver\nkönnen gegenseitig auf ihre Dateien und auf den Key zugreifen (siehe Anleitung).")
	}
	return nil
}

func setup(args []string) error {
	f := flag.NewFlagSet("setup", flag.ExitOnError)
	user := f.String("user", "gameserver", "Benutzer, unter dem Slave und Gameserver laufen")
	listen := f.String("listen", ":9440", "Adresse und Kontrollport")
	_ = f.Parse(args)
	if os.Geteuid() != 0 {
		given := false
		f.Visit(func(fl *flag.Flag) { given = given || fl.Name == "listen" })
		if old, err := slave.LoadConfig(defaultConfig()); err == nil && !given {
			*listen = old.Listen
		}
		if _, _, err := net.SplitHostPort(*listen); err != nil {
			return fmt.Errorf("--listen: %w", err)
		}
		return setupUser(*listen)
	}
	// Without flags, keep what an earlier setup chose.
	given := map[string]bool{}
	f.Visit(func(fl *flag.Flag) { given[fl.Name] = true })
	if old, err := slave.LoadConfig(slave.ConfigFile); err == nil {
		if !given["user"] {
			name, err := slave.OwnerName(old.Home)
			if err != nil {
				return err
			}
			*user = name
		}
		if !given["listen"] {
			*listen = old.Listen
		}
	}
	if _, _, err := net.SplitHostPort(*listen); err != nil {
		return fmt.Errorf("--listen: %w", err)
	}
	if err := slave.Setup(*user, *listen); err != nil {
		return err
	}
	return printKey(slave.StateDir, *listen, false)
}

func showKey(args []string) error {
	f := flag.NewFlagSet("key", flag.ExitOnError)
	renew := f.Bool("new", false, "neuen Key erzeugen")
	config := f.String("config", defaultConfig(), "Konfigurationsdatei")
	_ = f.Parse(args)
	cfg, err := slave.LoadConfig(*config)
	if err != nil {
		return err
	}
	// Keep the files owned by the slave user when root renews them.
	var st syscall.Stat_t
	if err := syscall.Stat(cfg.State, &st); err != nil {
		return err
	}
	if err := printKey(cfg.State, cfg.Listen, *renew); err != nil {
		return err
	}
	if *renew {
		for _, n := range []string{"secret", "cert.pem", "key.pem"} {
			if err := os.Lchown(filepath.Join(cfg.State, n), int(st.Uid), int(st.Gid)); err != nil {
				return err
			}
		}
		fmt.Println("Jetzt den Slave neu starten: gsw-slave restart")
	}
	return nil
}

func serve(args []string) error {
	f := flag.NewFlagSet("serve", flag.ExitOnError)
	config := f.String("config", defaultConfig(), "Konfigurationsdatei")
	_ = f.Parse(args)
	cfg, err := slave.LoadConfig(*config)
	if err != nil {
		return err
	}
	if os.Geteuid() == 0 && cfg.Runner != "process" {
		return fmt.Errorf("der Slave darf nicht als root laufen")
	}
	// Not dumpable: other processes of this user cannot read our memory or files via /proc.
	_, _, _ = syscall.RawSyscall(syscall.SYS_PRCTL, 4 /* PR_SET_DUMPABLE */, 0, 0)
	k, cert, err := slave.Identity(cfg.State, false)
	if err != nil {
		return err
	}
	var runner slave.Runner = slave.Systemd{}
	if cfg.Runner == "systemd-user" {
		if err := slave.EnsureUserBus(); err != nil {
			return err
		}
		runner = slave.Systemd{User: true}
	}
	if cfg.Runner == "process" {
		log.Print("WARNUNG: Testmodus ohne Sandbox und RAM-Grenze")
		runner = slave.NewProcess()
	}
	agent, err := slave.NewAgent(cfg, k.Token(), runner, version)
	if err != nil {
		return err
	}
	go agent.Resume()
	go agent.WatchUsage()
	go agent.WatchLoad()
	go agent.WatchTracks()
	agent.ResumeWeb()
	agent.ResumeSFTP()
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           agent.Handler(),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
	}
	log.Printf("Slave %s läuft auf %s", version, cfg.Listen)
	return srv.ListenAndServeTLS("", "")
}
