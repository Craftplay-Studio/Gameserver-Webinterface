// Package games holds the game templates and the catalog of Steam servers.
package games

import (
	_ "embed"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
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
	LogFile     string // shown in the console, for servers that print little

	DefaultSlots int
	SlotFlag     string       // argument of the start command that takes the slots
	SlotSetting  *PortSetting // or the line of a configuration file
	Query        string       // port variable that answers Steam server queries
	QueryOffset  int
	QueryKind    string // "" for Steam, "minecraft", "bedrock", "fivem", "trackmania", "quake" or "gamespy"
	Cluster      bool   // servers can be connected, with the options of ARK
	RCON         string // how the remote console is switched on: "source", "ark", "rust", "palworld", "zomboid", "trackmania", "bf2"

	Fields       []Field          // settings form
	Files        []string         // main configuration files, {ID} is replaced
	Init         []proto.InitFile // written after installation if missing, {NAME} is replaced
	PortSettings []PortSetting    // ports that belong into a file
	Console      bool             // the server reads commands from its input
	Mods         string           // one of the proto.Mods constants
	WorkshopApp  int
	ModsPath     string // list file or folder, depends on the kind
	ModsNote     string
	Account      bool // needs a Steam account with the game

	Dir      string // working directory inside the server folder
	AppMod   string // mod of the Half-Life server (app 90)
	Windows  bool   // the depot is marked as Windows
	Wine     bool   // a Windows server that runs with Wine
	Source   string // one of the proto.Source constants instead of Steam
	Screen   bool   // the customer sees and uses the windows of the program
	Stop     string // console command that ends the server, "" for a signal
	EULA     string // address of terms the administrator has to accept
	Confirm  string // what else the administrator has to confirm
	Packages string // packages the server needs on the slave, with the names of Ubuntu 24.04
	Forms    []Form // files whose other values also appear in the settings form
}

// Form is a configuration file that is shown completely in the settings form.
type Form struct {
	File, Format string
	Sections     []string // only these, empty for all
}

// HasSlots says whether the number of slots can be set.
func (t Template) HasSlots() bool {
	return t.SlotFlag != "" || t.SlotSetting != nil || strings.Contains(t.Command, "{SLOTS}")
}

// Custom says whether the administrator gives the app ID and start command.
func (t Template) Custom() bool { return t.ID == Custom.ID || t.ID == CustomWindows.ID }

// Minecraft says whether it is the Java edition, which takes modpacks.
func (t Template) Minecraft() bool {
	return t.Source == proto.SourceMinecraft || t.Source == proto.SourcePaper
}

// Steam says whether the game is installed with SteamCMD.
func (t Template) Steam() bool { return t.Source == "" }

// Formats of fields that edit the start command.
const (
	Arg    = "arg"  // -name value
	Prefix = "arg=" // -name=value
	Flag   = "flag" // -name is there or not
	Map    = "map"  // the map before the first ? of an Unreal server
)

// Field is one entry of the settings form.
type Field struct {
	Key, Label string
	Format     string
	File       string
	Section    string
	Number     bool
	Options    []string // "value|Label"
	Group      string   // heading in the form
	Def        string   // default of the game, shown while nothing is set
	Create     bool     // the file may be created before the first start
}

// PortSetting writes the port of Var into a configuration file. In an ini file
// the key may be "Section|Key".
type PortSetting struct{ Var, File, Format, Key string }

var Templates = []Template{
	{
		ID: "cs2", Name: "Counter-Strike 2", Short: "CS", Color: "#a3661a", AppID: 730,
		Ports:      []PortDef{{"PORT", "Spielport (UDP und TCP)", "udp", 27015}},
		DefaultRAM: 4096, DiskGB: 70,
		Command:      `./game/bin/linuxsteamrt64/cs2 -dedicated -port {PORT} -maxplayers 16 +hostname "{NAME}" +map de_dust2`,
		Env:          []string{"LD_LIBRARY_PATH={DIR}/game/bin/linuxsteamrt64"},
		Note:         "Für die öffentliche Serverliste braucht CS2 ein Game-Server-Login-Token (Einstellungen).",
		Console:      true,
		DefaultSlots: 16, SlotFlag: "-maxplayers", Query: "PORT", RCON: "source",
		Files: []string{cs2Cfg},
		Fields: []Field{
			arg("+sv_setsteamaccount", "Game-Server-Login-Token"),
			arg("+map", "Startkarte"),
			arg("+host_workshop_map", "Workshop-Karte (ID, leer = keine)"),
			{Key: "+game_mode", Label: "Spielmodus", Format: "arg", Options: []string{"0|Gelegenheit", "1|Wettkampf", "2|Wingman"}},
			{Key: "sv_password", Label: "Server-Passwort", Format: settings.Cfg, File: cs2Cfg},
			{Key: "rcon_password", Label: "RCON-Passwort", Format: settings.Cfg, File: cs2Cfg},
		},
	},
	{
		ID: "rust", Name: "Rust", Short: "RU", Color: "#a33c2a", AppID: 258550,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP)", "udp", 28015},
			{"RCONPORT", "RCON-Port (TCP)", "tcp", 28016},
			{"QUERYPORT", "Query-Port (UDP)", "udp", 28017},
		},
		DefaultRAM: 12288, DiskGB: 15,
		Command:      `./RustDedicated -batchmode -nographics +server.port {PORT} +server.queryport {QUERYPORT} +rcon.port {RCONPORT} +rcon.password "{SECRET}" +rcon.web 1 +server.identity "{ID}" +server.hostname "{NAME}" +server.maxplayers 50 +server.worldsize 3500`,
		Env:          []string{"LD_LIBRARY_PATH={DIR}:{DIR}/RustDedicated_Data/Plugins/x86_64"},
		NeedsSecret:  true,
		DefaultSlots: 50, SlotFlag: "+server.maxplayers", Query: "QUERYPORT", RCON: "rust", Console: true,
		Files: []string{rustCfg},
		Fields: []Field{
			number("+server.worldsize", "Kartengröße", "arg", ""),
			number("+server.seed", "Karten-Seed", "arg", ""),
			arg("+rcon.password", "RCON-Passwort"),
			{Key: "server.description", Label: "Beschreibung", Format: settings.Cfg, File: rustCfg},
		},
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
		Query:       "QUERYPORT",
		Note:        "Der Query-Port ist immer Spielport + 1. Valheim erlaubt fest 10 Spieler.",
		Fields: []Field{
			arg("-name", "Servername im Spiel"),
			arg("-password", "Server-Passwort (mindestens 5 Zeichen)"),
			arg("-world", "Weltname"),
			{Key: "-public", Label: "In der Serverliste", Format: "arg", Options: []string{"1|Ja", "0|Nein"}},
		},
	},
}

func init() {
	Templates = append(Templates, more...)
	Templates = append(Templates, minecraft...)
	Templates = append(Templates, platforms...)
	Templates = append(Templates, catalogTemplates()...)
	Templates = append(Templates, windowsGames()...)
	Templates = append(Templates, community()...)
	slices.SortStableFunc(Templates, func(a, b Template) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	addSettings()
	addWorkshops()
}

// Custom is used for any Steam server without a template. App ID, start command
// and port come from the administrator.
var Custom = Template{
	ID: "custom", Name: "Eigene App-ID", Short: "ID", Color: "#54646c",
	Ports:      []PortDef{{"PORT", "Spielport", "udp", 27015}},
	DefaultRAM: 4096,
	Console:    true,
	Query:      "PORT",
	Note:       "Startbefehl selbst eintragen, zum Beispiel ./server -port {PORT}.",
}

func ByID(id string) (Template, bool) {
	for _, t := range []Template{Custom, CustomWindows} {
		if t.ID == id {
			return t, true
		}
	}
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

// PackagesFor is the command for the system of a slave, as /etc/os-release names it.
func (t Template) PackagesFor(system string) string {
	switch {
	case strings.Contains(system, "Debian GNU/Linux 12"):
		return strings.NewReplacer("libicu74", "libicu72", "libcurl4t64", "libcurl4").Replace(t.Packages)
	case strings.Contains(system, "Debian GNU/Linux 13"):
		return strings.ReplaceAll(t.Packages, "libicu74", "libicu76")
	}
	return t.Packages
}
