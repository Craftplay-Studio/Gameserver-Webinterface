package slave

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Side is a program that runs beside a game server in its sandbox, such as a
// database. They start in order and end in the opposite one.
type Side struct {
	Name string   `json:"name"`
	Argv []string `json:"argv"`
	Env  []string `json:"env"`
	Dir  string   `json:"dir"`
	Log  string   `json:"log"`
	// Ready is a file that exists as soon as the next program may start.
	Ready string `json:"ready,omitempty"`
}

const sideLog = 2 << 20

// startSides keeps the programs running until the returned function is called.
func startSides(sides []Side) (stop func()) {
	quit := make(chan struct{})
	ended := make([]chan struct{}, len(sides))
	over := make([]chan struct{}, len(sides)) // closed in turn at the end
	for i := range sides {
		ended[i], over[i] = make(chan struct{}), make(chan struct{})
	}
	for i, s := range sides {
		go func() {
			defer close(ended[i])
			if i > 0 && sides[i-1].Ready != "" {
				for {
					if _, err := os.Stat(sides[i-1].Ready); err == nil {
						break
					}
					select {
					case <-quit:
						return
					case <-time.After(200 * time.Millisecond):
					}
				}
			}
			s.keep(quit, over[i])
		}()
	}
	return func() {
		close(quit)
		for i := len(sides) - 1; i >= 0; i-- {
			close(over[i])
			<-ended[i]
		}
	}
}

// keep runs one program again and again until quit. over asks a running one to end.
func (s Side) keep(quit, over <-chan struct{}) {
	wait := 3 * time.Second
	for {
		logf, err := s.openLog()
		if err != nil {
			return
		}
		cmd := &exec.Cmd{Path: s.Argv[0], Args: s.Argv, Env: s.Env, Dir: s.Dir, Stdout: logf, Stderr: logf, SysProcAttr: &syscall.SysProcAttr{Setsid: true}}
		started := time.Now()
		if err = cmd.Start(); err == nil {
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			select {
			case err = <-done:
			case <-over:
				group := func(sig syscall.Signal) { _ = syscall.Kill(-cmd.Process.Pid, sig) }
				group(syscall.SIGTERM)
				select {
				case <-done:
				case <-time.After(15 * time.Second):
					group(syscall.SIGKILL)
					<-done
				}
				group(syscall.SIGKILL) // what it left behind
				logf.Close()
				return
			}
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		select {
		case <-quit: // systemd ends all programs at once
			logf.Close()
			return
		default:
		}
		if err == nil {
			err = errors.New("ohne Fehler")
		}
		if time.Since(started) > time.Minute {
			wait = 3 * time.Second
		}
		fmt.Fprintf(logf, "%s hat sich beendet (%v), neuer Start in %s\n", s.Name, err, wait)
		logf.Close()
		select {
		case <-quit:
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 2*time.Minute)
	}
}

// openLog continues the log and begins a new one when it is too long.
func (s Side) openLog() (*os.File, error) {
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND | syscall.O_NOFOLLOW
	if st, err := os.Lstat(s.Log); err == nil && st.Size() > sideLog {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(s.Log, flags, 0o600)
}
