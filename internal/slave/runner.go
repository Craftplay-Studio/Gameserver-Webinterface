package slave

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Launch is what the sandboxed process needs to start one game server.
type Launch struct {
	Argv []string `json:"argv"`
	Env  []string `json:"env"`
	Dir  string   `json:"dir"`
	Log  string   `json:"log"`
	// Stdin is a named pipe for console commands.
	Stdin string `json:"stdin"`
	Wine  bool   `json:"wine,omitempty"` // a Windows program, Argv starts with Wine
	Stop  string `json:"stop,omitempty"` // console command that ends the server
	// Screen is the socket of the virtual screen, "" for none.
	Screen string `json:"screen,omitempty"`
	Sides  []Side `json:"sides,omitempty"`
}

// asked says whether the server has to be asked to end.
func (l Launch) asked() bool { return l.Wine || l.Stop != "" }

func readLaunch(file string) (l Launch, err error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(b, &l)
}

// openStdin creates the pipe. It is opened for reading and writing, so the game
// server never sees the end of its input.
func openStdin(path string) (*os.File, error) {
	_ = os.Remove(path)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_RDWR|syscall.O_NOFOLLOW, 0)
}

// writeStdin sends a line to a running server. The server can replace the file,
// so only a pipe with a reader is written to, and never blocking.
func writeStdin(path, line string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return errors.New("Der Server nimmt keine Befehle an, bitte einmal neu starten")
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || st.Mode()&os.ModeNamedPipe == 0 {
		return errors.New("Der Server nimmt keine Befehle an")
	}
	_, err = f.WriteString(line + "\n")
	return err
}

// Exec runs the game server in a terminal and waits for it. It is run by the
// systemd unit inside the sandbox ("gsw-slave run-server").
func Exec(launchFile string) error {
	l, err := readLaunch(launchFile)
	if err != nil {
		return err
	}
	// systemd stops the whole unit; this process waits until the server has
	// saved and ended. Notify, not Ignore: the server must keep the signals.
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	stop := make(chan os.Signal, 4)
	signal.Notify(stop, syscall.SIGUSR1)
	t, err := startTerminal(l)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Start fehlgeschlagen: %s: %v\n", l.Argv[0], err)
		if f, ferr := openLog(l.Log); ferr == nil {
			fmt.Fprintf(f, "Start fehlgeschlagen: %v\n", err)
			f.Close()
		}
		return err
	}
	if l.asked() {
		go func() {
			<-stop
			t.askToEnd(l)
		}()
	}
	endSides := startSides(l.Sides)
	err = t.wait()
	endSides()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if st, ok := exit.Sys().(syscall.WaitStatus); ok && st.Signaled() &&
			(st.Signal() == syscall.SIGINT || st.Signal() == syscall.SIGTERM) {
			return nil // stopped on request
		}
		os.Exit(max(exit.ExitCode(), 1))
	}
	return err
}

func openLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
}

// Runner starts and supervises game server processes.
type Runner interface {
	Start(id int64, launchFile string, memoryMB int) error
	Stop(id int64) error
	// State returns "running", "stopped" or "error".
	State(id int64) string
	// Usage returns the CPU time since the start and the memory in use.
	Usage(id int64) (cpu time.Duration, memMB int)
}

// Systemd runs every game server as its own gsw-server@ID unit, either system
// wide or in the user's own systemd.
type Systemd struct{ User bool }

func unit(id int64) string { return "gsw-server@" + strconv.FormatInt(id, 10) + ".service" }

func (s Systemd) systemctl(args ...string) (string, error) {
	base := []string{"--no-ask-password"}
	if s.User {
		base = append(base, "--user")
	}
	out, err := exec.Command("systemctl", append(base, args...)...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return text, fmt.Errorf("systemctl %s: %s", args[0], text)
	}
	return text, nil
}

func (s Systemd) Start(id int64, _ string, memoryMB int) error {
	_, _ = s.systemctl("reset-failed", unit(id))
	if memoryMB > 0 {
		if _, err := s.systemctl("set-property", "--runtime", unit(id), "MemoryMax="+strconv.Itoa(memoryMB)+"M", "MemorySwapMax=0"); err != nil {
			return err
		}
	}
	_, err := s.systemctl("start", unit(id))
	return err
}

func (s Systemd) Stop(id int64) error {
	_, err := s.systemctl("stop", unit(id))
	_, _ = s.systemctl("reset-failed", unit(id))
	return err
}

func (s Systemd) State(id int64) string {
	out, _ := s.systemctl("is-active", unit(id))
	switch out {
	case "active", "activating", "reloading", "deactivating":
		return "running"
	case "failed":
		return "error"
	}
	return "stopped"
}

func (s Systemd) Usage(id int64) (cpu time.Duration, memMB int) {
	out, err := s.systemctl("show", "-p", "ControlGroup", "-p", "MemoryCurrent", "-p", "CPUUsageNSec", unit(id))
	if err != nil {
		return 0, 0
	}
	v := map[string]string{}
	for line := range strings.Lines(out) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		v[key] = value
	}
	number := func(s string) uint64 { // systemd says "[not set]" or 2^64-1
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || n > 1<<60 {
			return 0
		}
		return n
	}
	mem := number(v["MemoryCurrent"])
	// Files that Linux only keeps in case they are read again do not count.
	b, _ := os.ReadFile(filepath.Join("/sys/fs/cgroup", v["ControlGroup"], "memory.stat"))
	for line := range strings.Lines(string(b)) {
		if n, ok := strings.CutPrefix(line, "inactive_file "); ok {
			mem -= min(mem, number(strings.TrimSpace(n)))
		}
	}
	cpu = time.Duration(number(v["CPUUsageNSec"]))
	if cpu == 0 || mem == 0 { // systemd does not count here
		c, m := processUsage(v["ControlGroup"])
		if cpu == 0 {
			cpu = c
		}
		if mem == 0 {
			mem = m
		}
	}
	return cpu, int(mem >> 20)
}

// processUsage adds up the processes of a control group. Those that have ended
// are missing, and shared memory counts more than once.
func processUsage(group string) (cpu time.Duration, mem uint64) {
	if group == "" {
		return 0, 0
	}
	b, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", group, "cgroup.procs"))
	if err != nil {
		b, _ = os.ReadFile(filepath.Join("/sys/fs/cgroup/systemd", group, "cgroup.procs"))
	}
	for _, pid := range strings.Fields(string(b)) {
		stat, _ := os.ReadFile(filepath.Join("/proc", pid, "stat"))
		// The name in brackets may contain spaces, field 3 follows it.
		f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(f) < 22 {
			continue
		}
		for _, i := range []int{11, 12, 13, 14} { // own time and that of ended children, in 1/100 s
			n, _ := strconv.ParseInt(f[i], 10, 64)
			cpu += time.Duration(n) * 10 * time.Millisecond
		}
		pages, _ := strconv.ParseUint(f[21], 10, 64)
		mem += pages * uint64(os.Getpagesize())
	}
	return cpu, mem
}

// Process runs game servers as plain child processes, without sandbox or
// memory limit. It exists for development and tests only.
type Process struct {
	mu    sync.Mutex
	procs map[int64]*proc
}

type proc struct {
	cmd    *exec.Cmd
	done   chan struct{}
	failed bool
	stop   func()
}

func NewProcess() *Process { return &Process{procs: map[int64]*proc{}} }

func (p *Process) Start(id int64, launchFile string, _ int) error {
	l, err := readLaunch(launchFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.Log), 0o700); err != nil {
		return err
	}
	t, err := startTerminal(l)
	if err != nil {
		return err
	}
	cmd := t.cmd
	pr := &proc{cmd: cmd, done: make(chan struct{})}
	pr.stop = func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	if l.asked() {
		pr.stop = func() { t.askToEnd(l) }
	}
	p.mu.Lock()
	p.procs[id] = pr
	p.mu.Unlock()
	endSides := startSides(l.Sides)
	go func() {
		err := t.wait()
		endSides()
		p.mu.Lock()
		pr.failed = err != nil
		p.mu.Unlock()
		close(pr.done)
	}()
	return nil
}

func (p *Process) Stop(id int64) error {
	p.mu.Lock()
	pr := p.procs[id]
	delete(p.procs, id)
	p.mu.Unlock()
	if pr == nil {
		return nil
	}
	pr.stop()
	select {
	case <-pr.done:
		return nil
	case <-time.After(20 * time.Second):
	}
	if err := syscall.Kill(-pr.cmd.Process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func (p *Process) State(id int64) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr := p.procs[id]
	if pr == nil {
		return "stopped"
	}
	select {
	case <-pr.done:
		if pr.failed {
			return "error"
		}
		return "stopped"
	default:
		return "running"
	}
}

func (p *Process) Usage(int64) (time.Duration, int) { return 0, 0 }

// tail returns the last lines of a log file that a game server can write to,
// so it refuses symlinks and anything that is not a regular file.
func tail(path string, max int) []string {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	return tailFile(f, max)
}

// tailInside is tail for a file the game server writes in its own folder. A
// symlink that leaves the folder is refused.
func tailInside(dir, path string, max int) []string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	return tailFile(f, max)
}

func tailFile(f *os.File, max int) []string {
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	const window = 64 << 10
	if st.Size() > window {
		if _, err := f.Seek(-window, io.SeekEnd); err != nil {
			return nil
		}
	}
	b, _ := io.ReadAll(io.LimitReader(f, window))
	lines := strings.Split(strings.TrimRight(unpaint(clean(string(b))), "\n"), "\n")
	if st.Size() > window && len(lines) > 1 {
		lines = lines[1:]
	}
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return lines
}

var paint = regexp.MustCompile(` {40,}`)

// unpaint removes what is left of a status screen like that of Battlefield 2,
// which fills whole lines with spaces.
func unpaint(s string) string {
	if !paint.MatchString(s) {
		return s
	}
	lines := strings.Split(paint.ReplaceAllString(s, "\n"), "\n")
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { l = strings.TrimSpace(l); return l == "" || l == ">" }), "\n")
}

// terminalCodes are colours, cursor movements and window titles.
var terminalCodes = regexp.MustCompile(`\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b.|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]`)

// clean turns terminal output into plain lines.
func clean(s string) string {
	s = terminalCodes.ReplaceAllString(strings.ToValidUTF8(s, "?"), "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
