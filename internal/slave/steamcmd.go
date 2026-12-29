package slave

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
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
	return extract(gz, dir, false)
}

// extract unpacks a tar archive into dir, without its first folder if strip is
// set.
func extract(r io.Reader, dir string, strip bool) error {
	return extractMax(r, dir, strip, math.MaxInt64)
}

// extractMax stops when the files get larger than space.
func extractMax(r io.Reader, dir string, strip bool, space int64) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir) // refuses paths that leave dir
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if strip {
			_, rest, ok := strings.Cut(name, "/")
			if !ok {
				continue
			}
			name = rest
		}
		switch h.Typeflag {
		case tar.TypeSymlink:
			if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
				return err
			}
			_ = root.Remove(name)
			if err := root.Symlink(h.Linkname, name); err != nil {
				return err
			}
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			if space -= h.Size; space < 0 {
				return errors.New("Zu wenig Speicherplatz für den Inhalt des Archivs")
			}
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

var steamName = regexp.MustCompile(`^[A-Za-z0-9_.@-]{1,64}$`)

// steamScript writes the SteamCMD commands to a file. A password on the command
// line would be visible in the process list. The state folder is hidden from
// the game servers.
func (a *Agent) steamScript(dir string, login *proto.SteamLogin, windows bool, commands []string) (string, error) {
	lines := []string{"@ShutdownOnFailedCommand 1", "@NoPromptForPassword 1", "force_install_dir \"" + dir + "\""}
	if windows {
		lines = append(lines, "@sSteamCmdForcePlatformType windows")
	}
	if login == nil {
		lines = append(lines, "login anonymous")
	} else {
		if !steamName.MatchString(login.User) || strings.ContainsAny(login.Password, "\"\r\n") ||
			(login.Guard != "" && !steamName.MatchString(login.Guard)) {
			return "", errors.New("Der Steam-Zugang enthält unzulässige Zeichen")
		}
		if login.Guard != "" {
			lines = append(lines, "set_steam_guard_code "+login.Guard)
		}
		lines = append(lines, "login "+login.User+" \""+login.Password+"\"")
	}
	lines = append(append(lines, commands...), "quit")
	f, err := os.CreateTemp(a.cfg.State, "steam-*.txt")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(strings.Join(lines, "\n") + "\n")
	return f.Name(), errors.Join(err, f.Close())
}

// steamError turns SteamCMD output into a message the administrator can act on.
func steamError(line string) string {
	l := strings.ToLower(line)
	switch {
	case strings.Contains(l, "steam guard") || strings.Contains(l, "two-factor") || strings.Contains(l, "account logon denied") ||
		strings.Contains(l, "invalid login auth code") || strings.Contains(l, "two factor"):
		return "Steam verlangt einen Steam-Guard-Code. Der Administrator gibt ihn beim erneuten Ausführen ein"
	case strings.Contains(l, "invalid password"):
		return "Steam hat das Passwort des hinterlegten Zugangs abgelehnt"
	case strings.Contains(l, "rate limit"):
		return "Steam bremst die Anmeldung, bitte später erneut versuchen"
	case strings.Contains(l, "no subscription"):
		return "Dem Steam-Zugang fehlt die Lizenz für dieses Spiel"
	}
	return ""
}

// runSteamCMD runs the commands and succeeds if a line starts with success.
func (a *Agent) runSteamCMD(dir string, login *proto.SteamLogin, windows bool, commands []string, success, logPath string, status func(string, int)) error {
	logf, err := openLog(logPath)
	if err != nil {
		return err
	}
	defer logf.Close()
	script, err := a.steamScript(dir, login, windows, commands)
	if err != nil {
		return err
	}
	defer os.Remove(script)
	cmd := exec.Command(a.steamcmdPath(), "+runscript", script)
	cmd.Env = []string{"HOME=" + a.cfg.Home, "PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8"}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	ok := false
	last, known := "", ""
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
			if login != nil {
				line = strings.ReplaceAll(line, login.User, "***")
				if login.Password != "" {
					line = strings.ReplaceAll(line, login.Password, "***")
				}
			}
			fmt.Fprintln(logf, line)
			if m := progressRe.FindStringSubmatch(line); m != nil {
				n, _ := strconv.Atoi(m[1])
				status("Wird heruntergeladen", min(n, 100))
			}
			if strings.Contains(line, "Steam Mobile app") {
				status("Bitte die Anmeldung in der Steam-App bestätigen", 0)
			}
			if strings.HasPrefix(line, success) {
				ok = true
			}
			if strings.HasPrefix(line, "ERROR") || strings.Contains(line, "FAILED") {
				last = line
			}
			if e := steamError(line); e != "" {
				known = e
			}
		}
		_, _ = io.Copy(io.Discard, pr)
	}()
	err = cmd.Wait()
	pw.Close()
	<-done
	switch {
	case ok:
		return nil // SteamCMD's exit code is not reliable
	case known != "":
		return errors.New(known)
	case last != "":
		return errors.New("SteamCMD: " + last)
	case err != nil:
		return fmt.Errorf("SteamCMD wurde mit Fehler beendet: %w", err)
	}
	return errors.New("SteamCMD hat den Vorgang nicht bestätigt, siehe Protokoll")
}

// steam runs SteamCMD, one at a time. A fresh SteamCMD often fails its first
// run, so anonymous runs are tried twice. A second login attempt with an
// account would only burn the Steam Guard code.
func (a *Agent) steamRun(dir string, login *proto.SteamLogin, windows bool, commands []string, success, logPath string, status func(string, int)) error {
	a.steam.Lock()
	defer a.steam.Unlock()
	status("SteamCMD wird vorbereitet", 0)
	if err := a.ensureSteamCMD(); err != nil {
		return err
	}
	if err := dropOuterLinks(dir); err != nil {
		return err
	}
	status("Wird heruntergeladen", 0)
	err := a.runSteamCMD(dir, login, windows, commands, success, logPath, status)
	if err != nil && login == nil {
		err = a.runSteamCMD(dir, login, windows, commands, success, logPath, status)
	}
	return err
}

// dropOuterLinks removes links that lead out of the server folder. SteamCMD
// runs outside of the sandbox and follows them, so a game server could make it
// write into the folder of another one. The server does not run meanwhile.
func dropOuterLinks(dir string) error {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == winePrefix && d.IsDir() {
			return fs.SkipDir // Wine needs its links, and links into it are followed here
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		target, err := root.Readlink(p)
		if err != nil || staysInside(dir, p, target) {
			return err
		}
		return root.Remove(p)
	})
}

func staysInside(dir, link, target string) bool {
	inside := func(p string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }
	if real, err := filepath.EvalSymlinks(filepath.Join(dir, link)); err == nil {
		return inside(real)
	}
	// It leads to nothing yet, but writing would create the file.
	if !filepath.IsAbs(target) {
		target = filepath.Dir(filepath.Join(dir, link)) + "/" + target
	}
	// Cut by hand, because filepath.Dir would resolve ".." without the links.
	at := strings.LastIndex(strings.TrimRight(target, "/"), "/")
	parent, err := filepath.EvalSymlinks(target[:at+1])
	if err != nil { // not even its folder exists
		return inside(filepath.Clean(target))
	}
	return inside(parent) && filepath.Base(target) != ".."
}

// copySteamClient puts steamclient.so where game servers look for it, 32 and
// 64 bit. Their HOME is the server folder, and a game server can create
// symlinks there, so all writes go through os.Root.
func (a *Agent) copySteamClient(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, bits := range []string{"32", "64"} {
		src, err := os.ReadFile(filepath.Join(a.steamcmdDir(), "linux"+bits, "steamclient.so"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := root.MkdirAll(".steam/sdk"+bits, 0o750); err != nil {
			return err
		}
		_ = root.Remove(".steam/sdk" + bits + "/steamclient.so")
		if err := root.WriteFile(".steam/sdk"+bits+"/steamclient.so", src, 0o640); err != nil {
			return err
		}
	}
	return nil
}
