// Package release finds finished versions on GitHub and lets the master and
// the slaves replace themselves with them.
package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxArchive = 300 << 20
	maxNotes   = 20000
)

// The updater installs only what is published here, whoever asked for it.
// API is replaced in tests.
var (
	API  = "https://api.github.com"
	repo = "Craftplay-Studio/Gameserver-Webinterface"
)

var assetRe = regexp.MustCompile(`^gsw-(\d+\.\d+\.\d+)-linux-amd64\.tar\.gz$`)

// ErrNone says that nothing has been published yet.
var ErrNone = errors.New("Auf GitHub gibt es noch kein veröffentlichtes Release.")

// Release is one finished version.
type Release struct {
	Version   string
	Notes     string
	Published time.Time

	file   string
	url    string
	size   int64
	sha256 string // "" if GitHub does not tell
}

func get(ctx context.Context, url, accept, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("User-Agent", "gsw (self-hosted game server panel)")
	if token != "" {
		// Go drops this header when GitHub redirects to its file storage.
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub ist nicht erreichbar: %w", err)
	}
	return resp, nil
}

func refused(code int, token string) error {
	switch {
	case code == http.StatusUnauthorized:
		return errors.New("GitHub lehnt den Zugriffsschlüssel ab. Er ist falsch oder abgelaufen.")
	case code == http.StatusNotFound && token == "":
		return errors.New("Das Repository ist privat. Es fehlt ein Zugriffsschlüssel.")
	case code == http.StatusNotFound:
		return errors.New("Der Zugriffsschlüssel gilt nicht für dieses Repository.")
	case code == http.StatusForbidden || code == http.StatusTooManyRequests:
		return errors.New("GitHub nimmt gerade keine Anfragen an oder dem Zugriffsschlüssel fehlt das Recht „Contents: Read-only“.")
	}
	return fmt.Errorf("GitHub antwortet mit Fehler %d.", code)
}

// Latest asks for the newest version. Drafts and pre-releases do not count.
func Latest(ctx context.Context, token string) (*Release, error) {
	const accept = "application/vnd.github+json"
	resp, err := get(ctx, API+"/repos/"+repo+"/releases/latest", accept, token)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// The same answer means "no release" and "no access".
		r, err := get(ctx, API+"/repos/"+repo, accept, token)
		if err != nil {
			return nil, err
		}
		r.Body.Close()
		if r.StatusCode == http.StatusOK {
			return nil, ErrNone
		}
		return nil, refused(r.StatusCode, token)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, refused(resp.StatusCode, token)
	}
	var in struct {
		Tag       string    `json:"tag_name"`
		Body      string    `json:"body"`
		Published time.Time `json:"published_at"`
		Assets    []struct {
			Name   string `json:"name"`
			URL    string `json:"url"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&in); err != nil {
		return nil, fmt.Errorf("Antwort von GitHub: %w", err)
	}
	for _, a := range in.Assets {
		m := assetRe.FindStringSubmatch(a.Name)
		if m == nil {
			continue
		}
		if a.Size > maxArchive {
			return nil, errors.New("Die Datei im Release ist zu groß.")
		}
		if !strings.HasPrefix(a.URL, API+"/") {
			return nil, errors.New("Die Antwort von GitHub ist unerwartet.")
		}
		notes := []rune(strings.TrimSpace(strings.ReplaceAll(in.Body, "\r\n", "\n")))
		sum, _ := strings.CutPrefix(a.Digest, "sha256:")
		return &Release{Version: m[1], Notes: string(notes[:min(len(notes), maxNotes)]), Published: in.Published,
			file: a.Name, url: a.URL, size: a.Size, sha256: sum}, nil
	}
	return nil, fmt.Errorf("Im Release „%s“ fehlt die Datei gsw-%s-linux-amd64.tar.gz.", in.Tag, strings.TrimPrefix(in.Tag, "v"))
}

// File is the name of the archive.
func (r *Release) File() string { return r.file }

// Download writes the archive to dst and checks that it is complete.
func (r *Release) Download(ctx context.Context, token, dst string) error {
	resp, err := get(ctx, r.url, "application/octet-stream", token)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return refused(resp.StatusCode, token)
	}
	_ = os.Remove(dst)
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxArchive+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return fmt.Errorf("Download: %w", err)
	}
	if n != r.size || r.sha256 != "" && hex.EncodeToString(h.Sum(nil)) != r.sha256 {
		return errors.New("Der Download ist unvollständig oder beschädigt.")
	}
	return nil
}

// Parse splits a version like 1.2.3, nil for anything else.
func Parse(v string) []int {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// Newer reports whether a is a later version than b. Unknown ones are the oldest.
func Newer(a, b string) bool { return slices.Compare(Parse(a), Parse(b)) > 0 }
