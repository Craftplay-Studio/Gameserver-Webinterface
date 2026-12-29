package master

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

type Config struct {
	Listen    string `json:"listen"`
	PublicURL string `json:"publicUrl"` // used in e-mail links
	CertFile  string `json:"certFile"`
	KeyFile   string `json:"keyFile"`
	DataDir   string `json:"dataDir"`
	// Proxy says that another web server on this machine, such as Plesk,
	// passes the requests on.
	Proxy bool `json:"proxy,omitempty"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("Konfiguration fehlt, zuerst \"sudo gsw-master setup\" ausführen: %w", err)
	}
	return c, json.Unmarshal(b, &c)
}

// behindProxy takes the address of the visitor from the web server in front.
// Otherwise a few wrong passwords would lock out everybody.
func behindProxy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		from, err := netip.ParseAddrPort(r.RemoteAddr)
		ip, bad := netip.ParseAddr(r.Header.Get("X-Real-IP"))
		if err == nil && bad == nil && from.Addr().Unmap().IsLoopback() {
			r.RemoteAddr = netip.AddrPortFrom(ip, 0).String()
		}
		next.ServeHTTP(rw, r)
	})
}

func Serve(c Config, version string) error {
	store, err := OpenStore(c.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	web, err := NewWeb(store, c.PublicURL)
	if err != nil {
		return err
	}
	web.updates.version, web.updates.place = version, release.NewPlace("gsw-master", c.DataDir)
	go web.background()
	go web.updates.watch()
	go web.watchSFTP()
	handler := web.Handler()
	if c.Proxy {
		handler = behindProxy(handler)
	}
	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           handler,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certLoader(c.CertFile, c.KeyFile)},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("Master läuft auf %s (%s)", c.Listen, c.PublicURL)
	return srv.ListenAndServeTLS("", "")
}
