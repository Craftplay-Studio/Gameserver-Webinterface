package slave

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/ulikunitz/xz"
)

// Game servers that exist only for Windows run with Wine. The slave loads a
// fixed build once for all servers. It needs neither root nor more packages.

const (
	wineVersion = "proton-10.0-4"
	wineFolder  = "wine-" + wineVersion + "-amd64-wow64"
	winePrefix  = ".wine" // in the server folder
	// stopTime is how long a server may take to save. It is shorter than
	// TimeoutStopSec of the units.
	stopTime = 75 * time.Second
)

var (
	wineURL    = "https://github.com/Kron4ek/Wine-Builds/releases/download/" + wineVersion + "/" + wineFolder + ".tar.xz"
	wineSHA256 = "aa841c5041b3818e11ef8fa69b0199e42329c1dc6def5f82e8193bed67e147f0"
	wineEnv    = []string{
		"WINEDEBUG=-all",
		// No questions about .NET and HTML, no menu entries.
		"WINEDLLOVERRIDES=mscoree,mshtml=;winemenubuilder.exe=d",
	}
)

// wineRegistry gives Windows programs invisible windows. Without it every
// program that opens one ends, because the machine has no screen.
const wineRegistry = "WINE REGISTRY Version 2\n;; All keys relative to REGISTRY\\\\User\\\\S-1-5-21-0-0-0-1000\n\n" +
	"[Software\\\\Wine\\\\Drivers]\n\"Graphics\"=\"null\"\n"

func (a *Agent) wineDir() string    { return filepath.Join(a.cfg.State, "wine", wineVersion) }
func (a *Agent) wineBinary() string { return filepath.Join(a.wineDir(), "bin", "wine") }

// ensureWine loads Wine if this version is not there yet.
func (a *Agent) ensureWine(status func(string, int)) error {
	a.wine.Lock()
	defer a.wine.Unlock()
	if _, err := os.Stat(a.wineBinary()); err == nil {
		return nil
	}
	status("Windows-Umgebung (Wine) wird geladen", 0)
	base := filepath.Dir(a.wineDir())
	if err := os.MkdirAll(base, 0o750); err != nil {
		return err
	}
	if err := checkSpace(base, 1<<30); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(base, "neu-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := loadWine(tmp, status); err != nil {
		return fmt.Errorf("Wine konnte nicht geladen werden: %w", err)
	}
	_ = os.RemoveAll(a.wineDir()) // incomplete
	return os.Rename(filepath.Join(tmp, wineFolder), a.wineDir())
}

func loadWine(dir string, status func(string, int)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wineURL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	file, err := os.Create(filepath.Join(dir, "wine.tar.xz"))
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	progress := &counter{total: resp.ContentLength, report: func(p int) { status("Windows-Umgebung (Wine) wird geladen", p) }}
	if _, err := io.Copy(io.MultiWriter(file, hash, progress), io.LimitReader(resp.Body, 1<<30)); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != wineSHA256 {
		return errors.New("die Prüfsumme stimmt nicht")
	}
	st, err := file.Stat()
	if err != nil {
		return err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	progress = &counter{total: st.Size(), report: func(p int) { status("Windows-Umgebung (Wine) wird entpackt", p) }}
	r, err := xz.NewReader(bufio.NewReaderSize(io.TeeReader(file, progress), 1<<20))
	if err != nil {
		return err
	}
	return extract(r, dir, false)
}

// windowsPath is how a Windows program sees a path of the machine.
func windowsPath(p string) string { return "Z:" + strings.ReplaceAll(p, "/", "\\") }

var switchValue = regexp.MustCompile(`^-[A-Za-z]+=.* `)

// wineLaunch turns the start of a Windows program into a start of Wine.
func (a *Agent) wineLaunch(id int64, l Launch) (Launch, error) {
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return l, err
	}
	defer root.Close()
	if err := root.MkdirAll(winePrefix, 0o750); err != nil {
		return l, err
	}
	f, err := root.OpenFile(winePrefix+"/user.reg", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err == nil {
		_, err = f.WriteString(wineRegistry)
		err = errors.Join(err, f.Close())
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		return l, err
	}
	l.Wine = true
	argv := []string{a.wineBinary()}
	for _, s := range l.Argv {
		if switchValue.MatchString(s) {
			// Windows programs get one line. Wine puts quotes around the whole
			// argument, and the Unreal Engine then stops at the first space.
			s = strings.ReplaceAll(s, " ", "_")
		}
		argv = append(argv, s)
	}
	l.Argv = argv
	l.Env = append(append([]string{"WINEPREFIX=" + filepath.Join(a.serverDir(id), winePrefix)}, wineEnv...), l.Env...)
	return l, nil
}

// skipWine leaves out the part of Wine's folder that it creates again. Saved
// games of the Windows user stay.
func skipWine(p string) bool {
	rest, ok := strings.CutPrefix(p, winePrefix+"/")
	if !ok {
		return false
	}
	if rest == "drive_c" {
		return false
	}
	rest, ok = strings.CutPrefix(rest, "drive_c/")
	return !ok || rest != "users" && !strings.HasPrefix(rest, "users/")
}

// wineNoise are messages of Wine that would only worry the customer.
var wineNoise = []string{
	"wine: created the configuration directory",
	"wineserver: using ",
	"Failed to read /etc/machine-id",
	"Wine cannot find the FreeType font library.",
	"use TrueType fonts please install a version of FreeType",
	"or equal to 2.0.5.",
	"http://www.freetype.org",
}

func copyWineOutput(w io.Writer, r io.Reader) {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadSlice('\n')
		noise := false
		for _, n := range wineNoise {
			noise = noise || strings.HasPrefix(string(line), n)
		}
		if !noise {
			_, _ = w.Write(line)
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return
		}
	}
}

// startWine starts a Windows program. It gets pipes, because Wine draws whole
// screens into a terminal.
func startWine(l Launch) (*terminal, error) {
	logf, err := openLog(l.Log)
	if err != nil {
		return nil, err
	}
	in, err := openStdin(l.Stdin)
	if err != nil {
		logf.Close()
		return nil, err
	}
	out, side, err := os.Pipe()
	if err != nil {
		logf.Close()
		in.Close()
		return nil, err
	}
	defer side.Close()
	cmd := &exec.Cmd{Path: l.Argv[0], Args: l.Argv, Env: l.Env, Dir: l.Dir, Stdin: in, Stdout: side, Stderr: side,
		SysProcAttr: &syscall.SysProcAttr{Setsid: true}}
	t := &terminal{cmd: cmd, output: make(chan struct{})}
	t.close = func() {
		out.Close()
		in.Close()
		logf.Close()
		// Wine's helpers write the registry and end.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, filepath.Join(filepath.Dir(l.Argv[0]), "wineserver"), "-k")
		c.Env = l.Env
		_ = c.Run()
	}
	if err := cmd.Start(); err != nil {
		out.Close()
		in.Close()
		logf.Close()
		return nil, err
	}
	go func() {
		defer close(t.output)
		copyWineOutput(logf, out)
	}()
	return t, nil
}

// askToEnd asks a server to save and end that does not do so when systemd stops
// the unit. The signal must reach only the Windows program: if Wine's helpers
// end first, nothing is saved.
func (t *terminal) askToEnd(l Launch) {
	if l.Wine {
		_ = t.cmd.Process.Signal(syscall.SIGINT)
	} else {
		_, _ = io.WriteString(t.input, l.Stop+"\n")
	}
	time.AfterFunc(stopTime, func() { _ = t.cmd.Process.Kill() })
}

// StopServer runs before systemd signals the whole unit ("gsw-slave
// stop-server"). It does nothing for servers that end on a signal.
func StopServer(launchFile string, pid int) error {
	l, err := readLaunch(launchFile)
	if err != nil || !l.asked() || pid <= 1 {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
		return nil // already gone
	}
	for end := time.Now().Add(stopTime + 8*time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if syscall.Kill(pid, 0) != nil {
			return nil
		}
	}
	return nil
}
