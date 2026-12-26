package master

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

type Config struct {
	Listen    string `json:"listen"`
	PublicURL string `json:"publicUrl"` // used in e-mail links
	CertFile  string `json:"certFile"`
	KeyFile   string `json:"keyFile"`
	DataDir   string `json:"dataDir"`
}

func LoadConfig(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("Konfiguration fehlt, zuerst \"sudo gsw-master setup\" ausführen: %w", err)
	}
	return c, json.Unmarshal(b, &c)
}

func Serve(c Config) error {
	store, err := OpenStore(c.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	web, err := NewWeb(store, c.PublicURL)
	if err != nil {
		return err
	}
	go web.background()
	srv := &http.Server{
		Addr:              c.Listen,
		Handler:           web.Handler(),
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certLoader(c.CertFile, c.KeyFile)},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("Master läuft auf %s (%s)", c.Listen, c.PublicURL)
	return srv.ListenAndServeTLS("", "")
}
