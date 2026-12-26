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

type Info struct {
	Version    string `json:"version"`
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	CPUs       int    `json:"cpus"`
	MemTotalMB int    `json:"memTotalMB"`
	DiskFreeGB int    `json:"diskFreeGB"`
	ServerRoot string `json:"serverRoot"`
	SteamCMD   bool   `json:"steamcmd"`
	Sandbox    bool   `json:"sandbox"` // game servers are isolated from each other
}

type ServerStatus struct {
	ID       int64  `json:"id"`
	State    string `json:"state"`
	Progress int    `json:"progress"` // 0-100 while a job runs
	Message  string `json:"message"`
	MemMB    int    `json:"memMB"`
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

type InstallRequest struct {
	AppID    int         `json:"appId"`
	Update   bool        `json:"update"` // keep changed files, restart if it was running
	Backup   bool        `json:"backup"` // take a backup first
	Steam    *SteamLogin `json:"steam,omitempty"`
	Init     []InitFile  `json:"init,omitempty"`
	MemoryMB int         `json:"memoryMB"`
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
}

// Setting is one value in a configuration file, see package settings.
type Setting struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	Key    string `json:"key"`
	Value  string `json:"value"`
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

// Console is one command line for the running game server.
type Console struct {
	Line string `json:"line"`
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
	ModsFolder  = "folder"  // Arma 3 and DayZ: @folder and -mod={MODS}
	ModsZomboid = "zomboid" // Project Zomboid: WorkshopItems= and Mods= in the ini
)

type Mod struct {
	ID        uint64 `json:"id"`
	Title     string `json:"title"`
	Updated   int64  `json:"updated"` // Workshop time of the installed version
	Installed int64  `json:"installed"`
}

type ModsRequest struct {
	Kind    string      `json:"kind"`
	GameApp int         `json:"gameApp"` // app ID the Workshop items belong to
	Ini     string      `json:"ini,omitempty"`
	Mods    []Mod       `json:"mods"` // to install or update; to remove for DELETE
	Steam   *SteamLogin `json:"steam,omitempty"`
}

type Error struct {
	Error string `json:"error"`
}

// Limit for edited configuration files.
const MaxFileSize = 512 << 10
