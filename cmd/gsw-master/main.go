// gsw-master is the web interface of the Gameserver-Webinterface.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/master"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/service"
)

var version = "dev"

const usage = `gsw-master

  setup                                        einrichten oder Port und Zertifikat ändern
` + service.Usage + `  password [NAME]                              Passwort eines Administrators ändern
  reset-admin [NAME]                           Passwort und zweiten Faktor eines Administrators zurücksetzen
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	if known, err := service.New("gsw-master", version).Handle(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	} else if known {
		return
	}
	var err error
	f := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	config := f.String("config", master.DefaultConfig(), "Konfigurationsdatei")
	_ = f.Parse(os.Args[2:])
	switch os.Args[1] {
	case "setup":
		err = master.Setup(os.Stdin, os.Stdout)
	case "serve":
		var c master.Config
		if c, err = master.LoadConfig(*config); err == nil {
			err = master.Serve(c, version)
		}
	case "password", "reset-admin":
		err = master.ChangePassword(*config, f.Arg(0), os.Args[1] == "reset-admin", os.Stdin, os.Stdout)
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
