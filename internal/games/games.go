// Package games holds the game templates and the catalog of Steam servers.
package games

import (
	_ "embed"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

type PortDef struct {
	Var   string // placeholder name, e.g. "PORT"
	Label string
	Proto string
	Def   int
}

type Template struct {
	ID          string
	Name        string
	Short       string
	Color       string
	AppID       int
	Ports       []PortDef
	ExtraPorts  []proto.Port // fixed offsets are listed relative to the first port
	DefaultRAM  int          // MB
	DiskGB      int
	Command     string
	Env         []string
	NeedsSecret bool // {SECRET} is replaced with a random password at creation
	Note        string
}

var Templates = []Template{
	{
		ID: "cs2", Name: "Counter-Strike 2", Short: "CS", Color: "#a3661a", AppID: 730,
		Ports:      []PortDef{{"PORT", "Spielport (UDP und TCP)", "udp", 27015}},
		DefaultRAM: 4096, DiskGB: 70,
		Command: `./game/bin/linuxsteamrt64/cs2 -dedicated -port {PORT} -maxplayers 16 +hostname "{NAME}" +map de_dust2`,
		Env:     []string{"LD_LIBRARY_PATH={DIR}/game/bin/linuxsteamrt64"},
		Note:    "Für die öffentliche Serverliste braucht CS2 ein Game-Server-Login-Token: +sv_setsteamaccount TOKEN an den Startbefehl anhängen.",
	},
	{
		ID: "rust", Name: "Rust", Short: "RU", Color: "#a33c2a", AppID: 258550,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP)", "udp", 28015},
			{"RCONPORT", "RCON-Port (TCP)", "tcp", 28016},
			{"QUERYPORT", "Query-Port (UDP)", "udp", 28017},
		},
		DefaultRAM: 12288, DiskGB: 15,
		Command:     `./RustDedicated -batchmode -nographics +server.port {PORT} +server.queryport {QUERYPORT} +rcon.port {RCONPORT} +rcon.password "{SECRET}" +rcon.web 1 +server.identity "{ID}" +server.hostname "{NAME}" +server.maxplayers 50 +server.worldsize 3500`,
		Env:         []string{"LD_LIBRARY_PATH={DIR}:{DIR}/RustDedicated_Data/Plugins/x86_64"},
		NeedsSecret: true,
		Note:        "Das RCON-Passwort steht im Startbefehl.",
	},
	{
		ID: "valheim", Name: "Valheim", Short: "VA", Color: "#3d6b8e", AppID: 896660,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP)", "udp", 2456},
			{"QUERYPORT", "Query-Port (UDP, Spielport + 1)", "udp", 2457},
		},
		DefaultRAM: 4096, DiskGB: 3,
		Command:     `./valheim_server.x86_64 -nographics -batchmode -name "{NAME}" -port {PORT} -world "Dedicated" -password "{SECRET}" -savedir "{DIR}/saves" -public 1`,
		Env:         []string{"LD_LIBRARY_PATH={DIR}/linux64", "SteamAppId=892970"},
		NeedsSecret: true,
		Note:        "Das Server-Passwort steht im Startbefehl. Der Query-Port ist immer Spielport + 1.",
	},
}

func ByID(id string) (Template, bool) {
	for _, t := range Templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

type Entry struct {
	Name    string
	AppID   int
	Account bool
}

//go:embed catalog.csv
var catalogCSV string

// Catalog returns the known Steam dedicated servers with a Linux install path.
func Catalog() []Entry {
	rows, err := csv.NewReader(strings.NewReader(catalogCSV)).ReadAll()
	if err != nil {
		panic(err) // embedded file, covered by tests
	}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		id, err := strconv.Atoi(r[1])
		if err != nil {
			panic(err)
		}
		out = append(out, Entry{r[0], id, r[2] == "1"})
	}
	return out
}
