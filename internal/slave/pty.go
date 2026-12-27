package slave

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// terminal is a running game server attached to its own pseudo terminal. Many
// servers hold back their output, or take no commands, without one.
type terminal struct {
	cmd    *exec.Cmd
	output chan struct{} // closed when all output is in the log
	close  func()
	input  io.Writer // typed input, not for Wine
}

func openPTY() (master, side *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := int(master.Fd())
	if err = unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err == nil {
		var n int
		if n, err = unix.IoctlGetInt(fd, unix.TIOCGPTN); err == nil {
			side, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY, 0)
		}
	}
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	_ = unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 50, Col: 200})
	return master, side, nil
}

// startTerminal starts the server. Its output goes to the log file, and what is
// written into the pipe l.Stdin arrives as typed input.
func startTerminal(l Launch) (*terminal, error) {
	if l.Wine {
		return startWine(l)
	}
	endScreen := func() {}
	if l.Screen != "" {
		display, end, err := startScreen(l.Screen)
		if err != nil {
			return nil, err
		}
		endScreen, l.Env = end, append(slices.Clip(l.Env), "DISPLAY="+display)
	}
	logf, err := openLog(l.Log)
	if err != nil {
		endScreen()
		return nil, err
	}
	master, side, err := openPTY()
	if err != nil {
		logf.Close()
		endScreen()
		return nil, errors.Join(errors.New("kein Terminal verfügbar"), err)
	}
	defer side.Close()
	var in *os.File
	if l.Stdin != "" {
		if in, err = openStdin(l.Stdin); err != nil {
			logf.Close()
			master.Close()
			endScreen()
			return nil, err
		}
	}
	env := append([]string{"TERM=xterm"}, l.Env...)
	cmd := &exec.Cmd{Path: l.Argv[0], Args: l.Argv, Env: env, Dir: l.Dir, Stdin: side, Stdout: side, Stderr: side,
		SysProcAttr: &syscall.SysProcAttr{Setsid: true, Setctty: true}}
	t := &terminal{cmd: cmd, output: make(chan struct{}), input: master}
	t.close = func() {
		endScreen()
		master.Close()
		logf.Close()
		if in != nil {
			in.Close()
		}
	}
	if err := cmd.Start(); err != nil {
		t.close()
		return nil, err
	}
	go func() {
		defer close(t.output)
		_, _ = io.Copy(logf, master) // ends with an error when the server is gone
	}()
	if in != nil {
		go func() { _, _ = io.Copy(master, in) }()
	}
	return t, nil
}

// wait returns when the server has ended and its output is written.
func (t *terminal) wait() error {
	err := t.cmd.Wait()
	select {
	case <-t.output:
	case <-time.After(time.Second): // a helper process may keep the terminal open
	}
	t.close()
	return err
}
