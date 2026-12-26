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
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/slave"
)

var version = "dev"

const usage = `gsw-slave ` + "\n" + `
  setup [--user gameserver] [--listen :9440]   einrichten (als root)
  key [--new]                                  Key anzeigen oder neu erzeugen (als root)
  serve [--config DATEI]                       Agent starten (macht sonst systemd)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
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
	case "run-server":
		if len(args) != 1 {
			log.Fatal("Server-ID fehlt")
		}
		id, perr := strconv.ParseInt(args[0], 10, 64)
		if perr != nil {
			log.Fatal(perr)
		}
		err = slave.Exec(filepath.Join(slave.StateDir, "run", strconv.FormatInt(id, 10)+".json"))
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

func setup(args []string) error {
	f := flag.NewFlagSet("setup", flag.ExitOnError)
	user := f.String("user", "gameserver", "Benutzer, unter dem Slave und Gameserver laufen")
	listen := f.String("listen", ":9440", "Adresse und Kontrollport")
	_ = f.Parse(args)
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
	config := f.String("config", slave.ConfigFile, "Konfigurationsdatei")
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
			if err := os.Chown(filepath.Join(cfg.State, n), int(st.Uid), int(st.Gid)); err != nil {
				return err
			}
		}
		fmt.Println("Jetzt den Dienst neu starten: systemctl restart gsw-slave")
	}
	return nil
}

func serve(args []string) error {
	f := flag.NewFlagSet("serve", flag.ExitOnError)
	config := f.String("config", slave.ConfigFile, "Konfigurationsdatei")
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
	if cfg.Runner == "process" {
		log.Print("WARNUNG: Testmodus ohne Sandbox und RAM-Grenze")
		runner = slave.NewProcess()
	}
	agent, err := slave.NewAgent(cfg, k.Token(), runner, version)
	if err != nil {
		return err
	}
	go agent.Resume()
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
