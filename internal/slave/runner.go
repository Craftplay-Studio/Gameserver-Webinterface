package slave

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

// Exec replaces the current process with the game server. It is run by the
// systemd unit inside the sandbox ("gsw-slave run-server").
func Exec(launchFile string) error {
	b, err := os.ReadFile(launchFile)
	if err != nil {
		return err
	}
	var l Launch
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	logf, err := openLog(l.Log)
	if err != nil {
		return err
	}
	if err := syscall.Dup3(int(logf.Fd()), 1, 0); err != nil {
		return err
	}
	if err := syscall.Dup3(int(logf.Fd()), 2, 0); err != nil {
		return err
	}
	if l.Stdin != "" {
		in, err := openStdin(l.Stdin)
		if err != nil {
			return err
		}
		if err := syscall.Dup3(int(in.Fd()), 0, 0); err != nil {
			return err
		}
	}
	if err := os.Chdir(l.Dir); err != nil {
		return err
	}
	err = syscall.Exec(l.Argv[0], l.Argv, l.Env)
	fmt.Fprintf(os.Stderr, "Start fehlgeschlagen: %s: %v\n", l.Argv[0], err)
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
	MemoryMB(id int64) int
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

func (s Systemd) MemoryMB(id int64) int {
	out, err := s.systemctl("show", "-p", "MemoryCurrent", "--value", unit(id))
	if err != nil {
		return 0
	}
	n, err := strconv.ParseUint(out, 10, 64)
	if err != nil || n > 1<<50 {
		return 0
	}
	return int(n >> 20)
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
}

func NewProcess() *Process { return &Process{procs: map[int64]*proc{}} }

func (p *Process) Start(id int64, launchFile string, _ int) error {
	b, err := os.ReadFile(launchFile)
	if err != nil {
		return err
	}
	var l Launch
	if err := json.Unmarshal(b, &l); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.Log), 0o700); err != nil {
		return err
	}
	logf, err := openLog(l.Log)
	if err != nil {
		return err
	}
	cmd := &exec.Cmd{Path: l.Argv[0], Args: l.Argv, Env: l.Env, Dir: l.Dir, Stdout: logf, Stderr: logf,
		SysProcAttr: &syscall.SysProcAttr{Setpgid: true}}
	if l.Stdin != "" {
		in, err := openStdin(l.Stdin)
		if err != nil {
			logf.Close()
			return err
		}
		defer in.Close() // the child keeps its own descriptor
		cmd.Stdin = in
	}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return err
	}
	pr := &proc{cmd: cmd, done: make(chan struct{})}
	p.mu.Lock()
	p.procs[id] = pr
	p.mu.Unlock()
	go func() {
		err := cmd.Wait()
		logf.Close()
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
	_ = syscall.Kill(-pr.cmd.Process.Pid, syscall.SIGINT)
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

func (p *Process) MemoryMB(int64) int { return 0 }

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
	lines := strings.Split(strings.TrimRight(strings.ToValidUTF8(string(b), "?"), "\n"), "\n")
	if st.Size() > window && len(lines) > 1 {
		lines = lines[1:]
	}
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return lines
}
