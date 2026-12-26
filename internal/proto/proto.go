// Package proto holds the messages exchanged between master and slave.
package proto

const (
	StateMissing    = "missing"
	StateInstalling = "installing"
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
	Progress int    `json:"progress"` // 0-100 while installing
	Message  string `json:"message"`
	MemMB    int    `json:"memMB"`
}

type InstallRequest struct {
	AppID int `json:"appId"`
}

type StartRequest struct {
	// Command is the raw start command. The slave splits it into arguments
	// itself; no shell is involved.
	Command  string            `json:"command"`
	Vars     map[string]string `json:"vars"` // values for {PLACEHOLDERS}
	Env      []string          `json:"env"`
	MemoryMB int               `json:"memoryMB"`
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

type Error struct {
	Error string `json:"error"`
}
