package proto

// SFTP is everything a slave needs for its SFTP server. The master sends it
// again after every change, and the slave forgets who is no longer in it.
type SFTP struct {
	Port  int        `json:"port"` // 0 = off
	Users []SFTPUser `json:"users"`
}

type SFTPUser struct {
	Name    string       `json:"name"`
	Hash    string       `json:"hash"` // SHA-256 of a long random password
	Servers []SFTPServer `json:"servers"`
}

type SFTPServer struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type SFTPState struct {
	Fingerprint string `json:"fingerprint"`
}
