// Package proto holds the messages exchanged between master and slave.
package proto

const (
	StateMissing    = "missing"
	StateInstalling = "installing" // installation or update
	StateBusy       = "busy"       // backup, restore or mods
	StateStopped    = "stopped"
	StateRunning    = "running"
	StateError      = "error"
)

// MsgCrashed goes with StateError when the server itself ended with an error,
// not a task such as an installation.
const MsgCrashed = "Der Server hat sich mit einem Fehler beendet, siehe Protokoll"

type Info struct {
	Version    string `json:"version"`
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	CPUs       int    `json:"cpus"`
	CPU        int    `json:"cpu"` // percent of all cores together
	MemTotalMB int    `json:"memTotalMB"`
	MemUsedMB  int    `json:"memUsedMB"`
	DiskFreeGB int    `json:"diskFreeGB"`
	DiskUsedGB int    `json:"diskUsedGB"`
	ServerRoot string `json:"serverRoot"`
	SteamCMD   bool   `json:"steamcmd"`
	Sandbox    bool   `json:"sandbox"` // game servers are isolated from each other

	SelfUpdate bool    `json:"selfUpdate,omitempty"` // can fetch new versions itself
	Update     *Update `json:"update,omitempty"`
}

// Update is the running or the last update of a program.
type Update struct {
	Running bool   `json:"running,omitempty"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
	Time    int64  `json:"time"`
}

// UpdateRequest asks a slave to install the newest release.
type UpdateRequest struct {
	Token string `json:"token"`
}

type ServerStatus struct {
	ID       int64  `json:"id"`
	State    string `json:"state"`
	Failed   bool   `json:"failed,omitempty"` // Message reports a failed task
	Progress int    `json:"progress"`         // 0-100 while a job runs
	Message  string `json:"message"`
	MemMB    int    `json:"memMB"`
	CPU      *int   `json:"cpu,omitempty"`   // 100 = one core, nil = not known yet
	Cores    int    `json:"cores,omitempty"` // of the machine
	// Players and Slots come from the Steam server query; Slots 0 = unknown.
	Players int `json:"players"`
	Slots   int `json:"slots"`
}

// SteamLogin is an account stored by the administrator. Without one, SteamCMD
// logs in anonymously.
type SteamLogin struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Guard    string `json:"guard,omitempty"` // one-time Steam Guard code
}

// InitFile is written after an installation if the file does not exist yet.
type InitFile struct {
	Path     string `json:"path"`
	Content  string `json:"content,omitempty"`
	CopyFrom string `json:"copyFrom,omitempty"`
}

// Offsite is a second place for backups, reached by SFTP.
type Offsite struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Dir      string `json:"dir"`
	HostKey  string `json:"hostKey"` // fingerprint, pinned by the administrator
}

// BackupRequest describes one backup.
type BackupRequest struct {
	Auto    bool     `json:"auto,omitempty"` // made by a schedule
	Keep    int      `json:"keep,omitempty"` // automatic backups that are kept
	Offsite *Offsite `json:"offsite,omitempty"`
}

// Entry is one file or folder of the file manager.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Link bool   `json:"link"`
	Size int64  `json:"size"`
	Time int64  `json:"time"`
}

// FileAction changes the folder of a server.
type FileAction struct {
	Action string `json:"action"` // "mkdir", "delete", "rename", "unpack" or "fetch"
	Path   string `json:"path"`
	To     string `json:"to,omitempty"` // new path, the folder to unpack into, or the address to load from
}

// Usage is what a server needed in the past.
type Usage struct {
	Cores int `json:"cores"` // of the machine
	// Samples are averages, oldest first. Times without a sample are times
	// in which the server did not run.
	Samples []Sample `json:"samples"`
	Step    int      `json:"step"` // seconds between two samples
	MaxCPU  int      `json:"maxCPU"`
	MaxMem  int      `json:"maxMem"`
}

// Sample is one moment: Unix time, percent of one CPU core, memory in MB.
type Sample struct {
	Time int64 `json:"t"`
	CPU  int   `json:"cpu"`
	Mem  int   `json:"mem"`
}

// Move is what a server needs on its new slave besides its folder.
type Move struct {
	Marker  string    `json:"marker"`
	Mods    []byte    `json:"mods,omitempty"`
	Pending []Setting `json:"pending,omitempty"`
	Size    int64     `json:"size"` // of all files
	Wine    bool      `json:"wine,omitempty"`
}

// Limit for uploads through the file manager.
const (
	MaxUpload    = 4 << 30
	MaxInstaller = 120 << 30 // for games that the owner uploads
)

type InstallRequest struct {
	AppID    int         `json:"appId"`
	Update   bool        `json:"update"` // keep changed files, restart if it was running
	Backup   bool        `json:"backup"` // take a backup first
	Steam    *SteamLogin `json:"steam,omitempty"`
	Init     []InitFile  `json:"init,omitempty"`
	MemoryMB int         `json:"memoryMB"`
	Offsite  *Offsite    `json:"offsite,omitempty"`
	AppMod   string      `json:"appMod,omitempty"`  // mod of the Half-Life server (app 90)
	Windows  bool        `json:"windows,omitempty"` // the depot is marked as Windows
	Wine     bool        `json:"wine,omitempty"`    // a Windows server that runs with Wine
	// Source is "" for Steam or one of the Source constants. Version is the
	// version of the server, "" for the latest release.
	Source  string `json:"source,omitempty"`
	Version string `json:"version,omitempty"`
}

const (
	SourceMinecraft = "minecraft"
	SourcePaper     = "paper"

	SourceBedrock    = "bedrock"
	SourceTeamSpeak  = "teamspeak"
	SourceTeamSpeak6 = "teamspeak6"
	SourceFiveM      = "fivem"
	SourceBeamMP     = "beammp"
	SourceFactorio   = "factorio"
	SourceVintage    = "vintagestory"
	SourceGiants     = "giants" // the owner uploads the game
	SourceHytale     = "hytale"
	SourceTModLoader = "tmodloader"
	SourceOpenMP     = "openmp"
	SourceLuanti     = "luanti"
	SourceMTA        = "mta"
	SourceTitans     = "titans"
	SourceTrackmania = "trackmania"
	SourceForever    = "tmforever" // Nations Forever and United Forever
	SourceCoD4       = "cod4"
	SourceCoDWaW     = "codwaw"
	SourceBF1942     = "bf1942"
	SourceBFV        = "bfv"
	SourceBF2        = "bf2"
)

// ModpackRequest installs a Minecraft modpack, or removes it again.
type ModpackRequest struct {
	Source  string `json:"source"`  // one of the Pack constants
	Project string `json:"project"` // IDs of the source
	Version string `json:"version"`
	Name    string `json:"name"`
	Title   string `json:"title"` // name of the version
	// URL is the pack for Modrinth and the server pack for CurseForge and Technic.
	URL  string `json:"url,omitempty"`
	SHA1 string `json:"sha1,omitempty"`
	// Manifest is the pack for players at CurseForge, it names the mod loader.
	Manifest     string `json:"manifest,omitempty"`
	ManifestSHA1 string `json:"manifestSha1,omitempty"`
	Key          string `json:"key,omitempty"` // API key for CurseForge downloads
	// Minecraft and Loader are only needed where the pack does not name them.
	Minecraft     string `json:"minecraft,omitempty"`
	Loader        string `json:"loader,omitempty"`
	LoaderVersion string `json:"loaderVersion,omitempty"`

	Backup   bool            `json:"backup"`
	NewWorld bool            `json:"newWorld"`
	AllMods  bool            `json:"allMods,omitempty"` // also mods that are only for players
	Offsite  *Offsite        `json:"offsite,omitempty"`
	Remove   *InstallRequest `json:"remove,omitempty"` // remove the pack and install this
}

const (
	PackModrinth   = "modrinth"
	PackCurseForge = "curseforge"
	PackFTB        = "ftb"
	PackTechnic    = "technic"
)

// Modpack is the pack installed on a server.
type Modpack struct {
	Source    string `json:"source"`
	Project   string `json:"project"`
	Version   string `json:"version"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Minecraft string `json:"minecraft"`
	Loader    string `json:"loader"`
}

type StartRequest struct {
	// Command is the raw start command. The slave splits it into arguments
	// itself; no shell is involved.
	Command  string            `json:"command"`
	Vars     map[string]string `json:"vars"` // values for {PLACEHOLDERS}
	Env      []string          `json:"env"`
	MemoryMB int               `json:"memoryMB"`
	// Set writes values into configuration files before the start, for games
	// that take their port from a file.
	Set []Setting `json:"set,omitempty"`
	// QueryPort answers Steam server queries, 0 = none.
	QueryPort int `json:"queryPort,omitempty"`
	// QueryKind is "" for Steam, "minecraft", "bedrock", "fivem", "trackmania", "quake" or "gamespy".
	QueryKind string `json:"queryKind,omitempty"`
	// QueryPassword is for games that count their players only for the admin.
	QueryPassword string `json:"queryPassword,omitempty"`
	// Dir is the working directory inside the server folder.
	Dir string `json:"dir,omitempty"`
	// Init are files that are written if they are missing.
	Init []InitFile `json:"init,omitempty"`
	// Wine says that the program is for Windows.
	Wine bool `json:"wine,omitempty"`
	// Stop is the console command that ends the server, "" for a signal.
	Stop string `json:"stop,omitempty"`
	// Cluster is the ID that connects servers of ARK, "" for none.
	Cluster string `json:"cluster,omitempty"`
	// Screen gives the server a screen that the customer can use.
	Screen bool `json:"screen,omitempty"`
	// Host is the address of the slave for players.
	Host string `json:"host,omitempty"`
}

// ScreenInput is what the customer does on the screen of a server. A click has
// a button, 1 is the left one.
type ScreenInput struct {
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Button int    `json:"button,omitempty"`
	Double bool   `json:"double,omitempty"`
	Text   string `json:"text,omitempty"`
	Key    string `json:"key,omitempty"` // one of ScreenKeys
}

// ScreenKeys are the keys that are not text.
var ScreenKeys = []string{"Enter", "Tab", "Escape", "Backspace", "Delete", "Up", "Down", "Left", "Right", "Alt+F4"}

// Setting is one value in a configuration file, see package settings.
type Setting struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	Key    string `json:"key"`
	Value  string `json:"value"`
	// Section is where a missing ini key goes. Create makes a missing file.
	Section string `json:"section,omitempty"`
	Create  bool   `json:"create,omitempty"`
	Remove  bool   `json:"remove,omitempty"`  // back to the default of the game
	Default bool   `json:"default,omitempty"` // only if there is no value yet
}

type Port struct {
	Number int    `json:"number"`
	Proto  string `json:"proto"` // "udp" or "tcp"
}

type PortCheckRequest struct {
	Ports []Port `json:"ports"`
}

type PortCheckResponse struct {
	Busy []Port `json:"busy"`
}

type Log struct {
	Lines []string `json:"lines"`
}

// RCON is the remote console of a game server.
type RCON struct {
	Port     int    `json:"port"`
	Password string `json:"password"`
	Kind     string `json:"kind,omitempty"` // "" for Source, or "bf2"
}

// Console is one command line for the running game server.
type Console struct {
	Line string `json:"line"`
	RCON *RCON  `json:"rcon,omitempty"` // nil: type it into the terminal
}

// Player is somebody on a game server. ID is what the commands of the game need,
// empty if that is the name.
type Player struct {
	ID      string `json:"id,omitempty"`
	Steam   string `json:"steam,omitempty"` // for bans, where ID is only the number of this visit
	Name    string `json:"name"`
	Ping    int    `json:"ping,omitempty"`
	Seconds int    `json:"seconds,omitempty"` // since the player joined
}

// PlayerList can hold fewer names than Online, some games do not tell all.
type PlayerList struct {
	Online  int      `json:"online"`
	Players []Player `json:"players"`
}

// TrackAction changes the maps and the mode of a Trackmania server. An empty
// Action only asks for the state.
type TrackAction struct {
	RCON
	Source string `json:"source"` // SourceTrackmania or SourceForever
	Action string `json:"action,omitempty"`
	// Files are maps, below the folder of all maps.
	Files []string `json:"files,omitempty"`
	// Exchange is the number of a map at Trackmania Exchange.
	Exchange int               `json:"exchange,omitempty"`
	Login    string            `json:"login,omitempty"`
	Mode     string            `json:"mode,omitempty"`
	Text     string            `json:"text,omitempty"`
	Values   map[string]string `json:"values,omitempty"`
}

// TrackFolder is where uploaded and loaded maps go, below the folder of all maps.
const TrackFolder = "Eigene"

// TrackMaps is the folder of all maps inside the server folder.
func TrackMaps(source string) string {
	if source == SourceForever {
		return "GameData/Tracks"
	}
	return "UserData/Maps"
}

// TrackState is what a Trackmania server plays.
type TrackState struct {
	Current string            `json:"current"` // file of the map
	Mode    string            `json:"mode"`
	Next    string            `json:"next"` // mode from the next map on
	Modes   []TrackMode       `json:"modes"`
	Values  []TrackValue      `json:"values"`
	Maps    []TrackMap        `json:"maps"`
	Players []TrackPlayer     `json:"players"`
	Others  []string          `json:"others"`            // maps on the disk that are not played
	Skipped []string          `json:"skipped,omitempty"` // maps that could not be added, with the reason
	Unfit   map[string]string `json:"unfit,omitempty"`   // uploaded maps that the server cannot play
}

type TrackMode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TrackValue is one rule of the mode.
type TrackValue struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Bool  bool   `json:"bool,omitempty"`
}

type TrackMap struct {
	File   string `json:"file"`
	Name   string `json:"name"`
	Author string `json:"author"`
	Gold   int    `json:"gold"` // milliseconds
}

type TrackPlayer struct {
	Login string `json:"login"`
	Name  string `json:"name"`
}

type Backup struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Time int64  `json:"time"`
}

// File is a configuration file inside the server folder.
type File struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Kinds of Workshop mods, they differ in how a server loads them.
const (
	// The slave downloads these with SteamCMD.
	ModsFolder  = "folder"  // Arma 3 and DayZ: @folder and -mod={MODS}
	ModsZomboid = "zomboid" // Project Zomboid: WorkshopItems= and Mods= in the ini
	ModsArk     = "ark"     // unpacked into Content/Mods, ?GameModIds=
	ModsDir     = "dir"     // one folder per mod in Path
	ModsPlugin  = "plugin"  // like ModsDir, but a single folder in the item is the mod
	ModsBaro    = "baro"    // LocalMods and config_player.xml
	ModsConan   = "conan"   // .pak files and modlist.txt
	ModsPak     = "pak"     // .pak files in Path
	ModsVPK     = "vpk"     // .vpk files in Path
	ModsHurt    = "hurt"    // "loadmod" in the start command

	// The server downloads these at its start.
	ModsGmod     = "gmod"
	ModsDST      = "dst"
	ModsUnturned = "unturned"
	ModsKF2      = "kf2"
	ModsAvorion  = "avorion"
	ModsIDs      = "ids" // a file with one ID per line
	ModsArg      = "arg" // -mod=1,2
)

// ModsBySlave says whether the slave downloads the mods of a kind.
func ModsBySlave(kind string) bool {
	switch kind {
	case ModsGmod, ModsDST, ModsUnturned, ModsKF2, ModsAvorion, ModsIDs, ModsArg:
		return false
	}
	return kind != ""
}

type Mod struct {
	ID        uint64 `json:"id"`
	Title     string `json:"title"`
	Updated   int64  `json:"updated"` // Workshop time of the installed version
	Installed int64  `json:"installed"`
	// Maps are the maps inside, as far as the game names them.
	Maps []string `json:"maps,omitempty"`
}

// FoundMod is a mod that came with uploaded files and is not managed yet.
type FoundMod struct {
	Mod
	Listed bool `json:"listed"` // the configuration of the game names it
	Files  bool `json:"files"`  // its files are complete, no download needed
}

type ModsRequest struct {
	Kind    string      `json:"kind"`
	GameApp int         `json:"gameApp"`         // app ID the Workshop items belong to
	Path    string      `json:"path,omitempty"`  // list file or folder, depends on the kind
	Mods    []Mod       `json:"mods"`            // to install or update; to remove for DELETE
	Keep    bool        `json:"keep,omitempty"`  // take over files that are there, download the rest
	Order   []uint64    `json:"order,omitempty"` // with DELETE: load order of the others
	Steam   *SteamLogin `json:"steam,omitempty"`
}

type Error struct {
	Error string `json:"error"`
}

// Limit for edited configuration files.
const MaxFileSize = 512 << 10
