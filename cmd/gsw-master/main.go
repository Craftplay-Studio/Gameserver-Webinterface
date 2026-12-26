// gsw-master is the web interface of the Gameserver-Webinterface.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/master"
)

const usage = `gsw-master
  setup                     einrichten oder Port und Zertifikat ändern (als User oder root)
  serve [--config DATEI]    Master starten (macht sonst systemd)
  reset-admin NAME          Passwort und zweiten Faktor eines Administrators zurücksetzen
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	f := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	config := f.String("config", master.DefaultConfig(), "Konfigurationsdatei")
	_ = f.Parse(os.Args[2:])
	var err error
	switch os.Args[1] {
	case "setup":
		err = master.Setup(os.Stdin, os.Stdout)
	case "serve":
		var c master.Config
		if c, err = master.LoadConfig(*config); err == nil {
			err = master.Serve(c)
		}
	case "reset-admin":
		err = master.ResetAdmin(*config, f.Arg(0), os.Stdin, os.Stdout)
	case "copy-cert":
		err = master.CopyCert(*config)
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}
