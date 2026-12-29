package slave

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"os"
	"path/filepath"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/safefile"
)

// Identity loads the slave's secret and certificate and creates them on first
// start. With renew set, both are replaced and the old key stops working.
func Identity(state string, renew bool) (key.Key, tls.Certificate, error) {
	var k key.Key
	var none tls.Certificate
	secretFile := filepath.Join(state, "secret")
	certFile := filepath.Join(state, "cert.pem")
	keyFile := filepath.Join(state, "key.pem")
	if err := os.MkdirAll(state, 0o700); err != nil {
		return k, none, err
	}
	_, err := os.Stat(secretFile)
	if renew || errors.Is(err, os.ErrNotExist) {
		secret := make([]byte, key.SecretLen)
		rand.Read(secret)
		host, _ := os.Hostname()
		c, p, err := key.SelfSigned(host)
		if err != nil {
			return k, none, err
		}
		// The secret is written last: its presence marks a complete identity.
		for _, f := range []struct {
			path string
			data []byte
		}{{certFile, c}, {keyFile, p}, {secretFile, secret}} {
			if err := safefile.Write(f.path, f.data, 0o600); err != nil {
				return k, none, err
			}
		}
	}
	secret, err := os.ReadFile(secretFile)
	if err != nil || len(secret) != key.SecretLen {
		return k, none, errors.Join(errors.New("Key-Datei ist beschädigt: "+secretFile), err)
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return k, none, err
	}
	copy(k.Secret[:], secret)
	k.Fingerprint = sha256.Sum256(cert.Certificate[0])
	return k, cert, nil
}
