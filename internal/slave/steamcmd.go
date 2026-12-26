package slave

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const steamcmdURL = "https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz"

var (
	progressRe = regexp.MustCompile(`progress: (\d+)`)
	// SteamCMD colors its output even into a pipe, so lines start with codes.
	ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

func (a *Agent) steamcmdDir() string  { return filepath.Join(a.cfg.Home, "steamcmd") }
func (a *Agent) steamcmdPath() string { return filepath.Join(a.steamcmdDir(), "steamcmd.sh") }

func (a *Agent) ensureSteamCMD() error {
	if _, err := os.Stat(a.steamcmdPath()); err == nil {
		return nil
	}
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Get(steamcmdURL)
	if err != nil {
		return fmt.Errorf("SteamCMD konnte nicht geladen werden: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SteamCMD konnte nicht geladen werden: %s", resp.Status)
	}
	return untar(resp.Body, a.steamcmdDir())
}

func untar(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir) // refuses paths that leave dir
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
				return err
			}
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(h.Mode)&0o750|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

// splitLines also splits on \r, which SteamCMD uses for progress output.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// runSteamCMD downloads or updates appID into dir.
func (a *Agent) runSteamCMD(dir string, appID int, logPath string, progress func(int)) error {
	logf, err := openLog(logPath)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(a.steamcmdPath(),
		"+force_install_dir", dir, "+login", "anonymous",
		"+app_update", strconv.Itoa(appID), "validate", "+quit")
	cmd.Env = []string{"HOME=" + a.cfg.Home, "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8"}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	ok := false
	last := ""
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Split(splitLines)
		for sc.Scan() {
			line := strings.TrimSpace(ansiRe.ReplaceAllString(sc.Text(), ""))
			if line == "" {
				continue
			}
			fmt.Fprintln(logf, line)
			if m := progressRe.FindStringSubmatch(line); m != nil {
				n, _ := strconv.Atoi(m[1])
				progress(min(n, 100))
			}
			if strings.HasPrefix(line, fmt.Sprintf("Success! App '%d'", appID)) {
				ok = true
			}
			if strings.HasPrefix(line, "ERROR") {
				last = line
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()
	err = cmd.Wait()
	pw.Close()
	<-done
	if ok {
		return nil // SteamCMD's exit code is not reliable
	}
	if last != "" {
		return errors.New("SteamCMD: " + last)
	}
	if err != nil {
		return fmt.Errorf("SteamCMD wurde mit Fehler beendet: %w", err)
	}
	return errors.New("SteamCMD hat die Installation nicht bestätigt, siehe Protokoll")
}

// copySteamClient puts steamclient.so where game servers look for it. Their
// HOME is the server folder, and a game server can create symlinks there, so
// all writes go through os.Root.
func (a *Agent) copySteamClient(dir string) error {
	src, err := os.ReadFile(filepath.Join(a.steamcmdDir(), "linux64", "steamclient.so"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(".steam/sdk64", 0o750); err != nil {
		return err
	}
	_ = root.Remove(".steam/sdk64/steamclient.so")
	return root.WriteFile(".steam/sdk64/steamclient.so", src, 0o640)
}
