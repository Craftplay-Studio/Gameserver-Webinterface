package proto

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

const (
	sftpRounds = 600_000
	sftpPrefix = "pbkdf2$"
)

// HashSFTP makes the hash of a password a user chose. It is slow on purpose,
// but needs next to no memory, because the slave runs game servers.
func HashSFTP(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return sftpPrefix + hex.EncodeToString(salt) + "$" + sftpKey(pw, salt)
}

func sftpKey(pw string, salt []byte) string {
	k, err := pbkdf2.Key(sha256.New, pw, salt, sftpRounds, sha256.Size)
	if err != nil { // only for lengths that do not occur here
		panic(err)
	}
	return hex.EncodeToString(k)
}

// CheckSFTP compares a password with its hash. Version 0.23.0 made long random
// passwords, for which a plain SHA-256 was enough.
func CheckSFTP(hash, pw string) bool {
	got := ""
	if rest, ok := strings.CutPrefix(hash, sftpPrefix); ok {
		salt, want, _ := strings.Cut(rest, "$")
		b, err := hex.DecodeString(salt)
		if err != nil {
			return false
		}
		hash, got = want, sftpKey(pw, b)
	} else {
		sum := sha256.Sum256([]byte(pw))
		got = hex.EncodeToString(sum[:])
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(hash)) == 1
}

// SFTP is everything a slave needs for its SFTP server. The master sends it
// again after every change, and the slave forgets who is no longer in it.
type SFTP struct {
	Port  int        `json:"port"` // 0 = off
	Users []SFTPUser `json:"users"`
}

type SFTPUser struct {
	Name    string       `json:"name"`
	Hash    string       `json:"hash"` // see HashSFTP
	Servers []SFTPServer `json:"servers"`
}

type SFTPServer struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type SFTPState struct {
	Fingerprint string `json:"fingerprint"`
	Own         bool   `json:"own"` // knows passwords users chose, since 0.23.1
}
