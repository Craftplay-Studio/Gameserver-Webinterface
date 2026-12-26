// Package key encodes the slave key: a random secret plus the fingerprint of
// the slave's TLS certificate, so the master can verify the slave on first contact.
package key

import (
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"strings"
)

const (
	prefix    = "GSW1"
	SecretLen = 16
)

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

type Key struct {
	Secret      [SecretLen]byte
	Fingerprint [sha256.Size]byte
}

// Token is the bearer token the master sends to the slave.
func (k Key) Token() string { return enc.EncodeToString(k.Secret[:]) }

func (k Key) String() string {
	raw := enc.EncodeToString(append(k.Secret[:], k.Fingerprint[:]...))
	parts := []string{prefix}
	for len(raw) > 5 {
		parts = append(parts, raw[:5])
		raw = raw[5:]
	}
	return strings.Join(append(parts, raw), "-")
}

func Parse(s string) (Key, error) {
	var k Key
	invalid := errors.New("Der Key ist unvollständig oder falsch geschrieben")
	s = strings.ToUpper(strings.Join(strings.Fields(s), ""))
	rest, ok := strings.CutPrefix(s, prefix+"-")
	if !ok {
		return k, invalid
	}
	b, err := enc.DecodeString(strings.ReplaceAll(rest, "-", ""))
	if err != nil || len(b) != SecretLen+sha256.Size {
		return k, invalid
	}
	copy(k.Secret[:], b)
	copy(k.Fingerprint[:], b[SecretLen:])
	return k, nil
}
