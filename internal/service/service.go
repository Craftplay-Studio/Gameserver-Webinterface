// Package service has the commands that control an installed master or slave:
// start, stop, restart, status and update.
package service

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/slave"
)

// Usage lists the commands for the help of both programs.
const Usage = `  start                                        starten
  stop                                         stoppen (beim Slave mit --all auch alle Gameserver)
  restart                                      neu starten
  status                                       zeigen, ob alles läuft
  update DATEI.tar.gz                          auf eine neue Version aktualisieren
  version                                      Version anzeigen
`

const (
	maxProgram = 300 << 20
	oldCopies  = 3
)

// Service is the master or the slave on this machine.
type Service struct {
	Name    string // gsw-master or gsw-slave, also the name of the unit
	Version string
	Out     io.Writer

	// These differ between an installation with and without root.
	bin, config, data string
	user              bool
}

func New(name, version string) *Service {
	s := &Service{Name: name, Version: version, Out: os.Stdout,
		bin: "/usr/bin/" + name, config: "/etc/" + name + "/config.json", data: "/var/lib/" + name}
	if os.Geteuid() == 0 {
		return s
	}
	home, _ := os.UserHomeDir() // empty only inside the sandbox, which needs none of this
	s.user = true
	s.bin, s.config, s.data = home+"/.local/bin/"+name, home+"/.config/"+name+"/config.json", home+"/.local/share/"+name
	return s
}

// Handle runs args if they are one of the commands here.
func (s *Service) Handle(args []string) (known bool, err error) {
	switch args[0] {
	case "version", "--version":
		fmt.Fprintln(s.Out, s.Version)
		return true, nil
	case "setup": // done by the program itself, but never with an old copy
		return false, s.useNewer(args)
	case "start", "stop", "restart", "status", "update":
	default:
		return false, nil
	}
	f := flag.NewFlagSet(args[0], flag.ExitOnError)
	all := new(bool)
	if args[0] == "stop" && s.Name == "gsw-slave" {
		all = f.Bool("all", false, "auch alle Gameserver stoppen")
	}
	requested := new(bool)
	if args[0] == "update" {
		requested = f.Bool("requested", false, "vom Webinterface angefordert, lädt das neueste Release")
	}
	_ = f.Parse(args[1:])
	if err := s.installed(); err != nil {
		return true, err
	}
	if err := s.useNewer(args); err != nil {
		return true, err
	}
	if s.user {
		if err := slave.EnsureUserBus(); err != nil {
			return true, err
		}
	}
	switch args[0] {
	case "start", "restart":
		return true, s.start(args[0])
	case "stop":
		return true, s.stop(*all)
	case "status":
		return true, s.status()
	}
	if *requested {
		return true, s.requested()
	}
	if f.NArg() != 1 {
		return true, fmt.Errorf("Aufruf: %s update gsw-VERSION-linux-amd64.tar.gz", s.Name)
	}
	return true, s.update(f.Arg(0))
}

// installed checks that there is something to control and says how to reach it.
func (s *Service) installed() error {
	if _, err := os.Stat(s.config); err == nil {
		return nil
	}
	if s.user {
		if _, err := os.Stat("/etc/" + s.Name); err == nil {
			return fmt.Errorf("%s ist systemweit installiert, bitte mit sudo ausführen", s.Name)
		}
		return fmt.Errorf("%s ist für diesen User noch nicht eingerichtet, zuerst „setup“ ausführen", s.Name)
	}
	return fmt.Errorf("%s ist nicht systemweit eingerichtet. Läuft es unter einem normalen User, melde dich bitte als dieser User an", s.Name)
}

func (s *Service) ctl(args ...string) *exec.Cmd {
	if s.user {
		args = append([]string{"--user"}, args...)
	}
	return exec.Command("systemctl", args...)
}

func (s *Service) run(args ...string) error {
	if out, err := s.ctl(args...).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return nil
}

func (s *Service) property(name string) string {
	out, _ := s.ctl("show", s.Name, "-p", name, "--value").Output()
	return strings.TrimSpace(string(out))
}

// settle waits and reports whether the service stays up. It fails for example
// if the port is in use, and systemd then tries again.
func (s *Service) settle() error {
	for range 8 {
		time.Sleep(500 * time.Millisecond)
		if s.property("ActiveState") != "active" || s.property("NRestarts") != "0" {
			args := []string{"-u", s.Name, "-n", "8", "--no-pager", "-o", "cat"}
			if s.user {
				args = append([]string{"--user"}, args...)
			}
			lines, _ := exec.Command("journalctl", args...).Output()
			return fmt.Errorf("%s startet nicht. Die letzten Meldungen:\n%s", s.Name, lines)
		}
	}
	return nil
}

func (s *Service) start(verb string) error {
	if verb == "start" && s.property("ActiveState") == "active" {
		fmt.Fprintf(s.Out, "%s läuft schon.\n", s.Name)
		return nil
	}
	// Forget earlier failures, or systemd refuses after too many of them.
	_ = s.ctl("reset-failed", s.Name).Run()
	if err := s.run(verb, s.Name); err != nil {
		return err
	}
	if err := s.settle(); err != nil {
		return err
	}
	fmt.Fprintf(s.Out, "%s läuft.\n", s.Name)
	return nil
}

func (s *Service) stop(all bool) error {
	if err := s.run("stop", s.Name); err != nil {
		return err
	}
	fmt.Fprintf(s.Out, "%s ist gestoppt.", s.Name)
	if s.Name != "gsw-slave" {
		fmt.Fprintln(s.Out)
		return nil
	}
	n := len(s.servers())
	switch {
	case n > 0 && all:
		fmt.Fprintf(s.Out, " %d Gameserver werden gestoppt, das kann etwas dauern.\n", n)
		if err := s.run("stop", "gsw-server@*"); err != nil {
			return err
		}
		fmt.Fprintln(s.Out, "Alle Gameserver sind gestoppt. Sie starten wieder mit dem Slave.")
	case n > 0:
		fmt.Fprintf(s.Out, " %d Gameserver laufen weiter. „%s stop --all“ stoppt auch sie.\n", n, s.Name)
	default:
		fmt.Fprintln(s.Out)
	}
	return nil
}

// servers are the units of the running game servers.
func (s *Service) servers() []string {
	out, _ := s.ctl("list-units", "gsw-server@*", "--state=active", "--no-legend", "--plain").Output()
	return slices.Collect(strings.Lines(string(out)))
}

func (s *Service) status() error {
	state := "gestoppt"
	active := s.property("ActiveState")
	switch active {
	case "active":
		state = "läuft seit " + s.property("ActiveEnterTimestamp")
	case "activating":
		state = "startet immer wieder neu, siehe Protokoll"
	case "failed":
		state = "abgestürzt, siehe Protokoll"
	}
	fmt.Fprintf(s.Out, "%s %s: %s\n", s.Name, programVersion(s.bin), state)
	if s.Name == "gsw-slave" {
		fmt.Fprintf(s.Out, "Laufende Gameserver: %d\n", len(s.servers()))
	}
	log := "journalctl "
	if s.user {
		log += "--user "
	}
	fmt.Fprintf(s.Out, "Protokoll: %s-u %s -f\n", log, s.Name)
	if active != "active" {
		os.Exit(3) // like systemctl
	}
	return nil
}

// --- versions ---

// programVersion asks a program, "" for those before 0.20.0.
func programVersion(bin string) string {
	out, err := exec.Command(bin, "version").Output()
	v := strings.TrimSpace(string(out))
	if err != nil || release.Parse(v) == nil {
		return ""
	}
	return v
}

// useNewer continues with the installed program if it is newer than this one.
// Otherwise a copy in an old folder would undo an update.
func (s *Service) useNewer(args []string) error {
	if release.Parse(s.Version) == nil || !release.Newer(programVersion(s.bin), s.Version) {
		return nil
	}
	return syscall.Exec(s.bin, append([]string{s.bin}, args...), os.Environ())
}

// --- update ---

func (s *Service) place() release.Place { return release.NewPlace(s.Name, s.data) }

// requested installs the newest release for the web interface, which reads
// the result later.
func (s *Service) requested() error {
	p := s.place()
	token, err := p.Take()
	if err != nil {
		return fmt.Errorf("Anfrage: %w", err)
	}
	if err := p.Report(proto.Update{Running: true}); err != nil {
		return err
	}
	res := proto.Update{}
	err = func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		rel, err := release.Latest(ctx, token)
		if err != nil {
			return err
		}
		res.Version = rel.Version
		_ = p.Report(proto.Update{Running: true, Version: rel.Version})
		archive := filepath.Join(p.Dir(), rel.File())
		defer os.Remove(archive)
		if err := rel.Download(ctx, token, archive); err != nil {
			return err
		}
		return s.update(archive)
	}()
	if err != nil {
		res.Error = err.Error()
	}
	return errors.Join(err, p.Report(res))
}

func (s *Service) update(archive string) error {
	next := s.bin + ".neu"
	defer os.Remove(next)
	if err := extract(archive, s.Name, next); err != nil {
		return err
	}
	have, version := programVersion(s.bin), programVersion(next)
	switch {
	case version == "":
		return errors.New("diese Datei enthält eine Version vor 0.20.0 oder ist nicht für diesen Rechner. Zurück auf eine ältere Version geht so nicht")
	case release.Newer(have, version):
		return fmt.Errorf("installiert ist schon die neuere Version %s", have)
	case have == version:
		fmt.Fprintf(s.Out, "Version %s ist schon installiert.\n", version)
		return nil
	}
	was := s.property("ActiveState")
	fmt.Fprintf(s.Out, "%s wird auf Version %s aktualisiert ...\n", s.Name, version)
	if err := s.run("stop", s.Name); err != nil {
		return err
	}
	saved, err := s.save()
	if err != nil {
		return errors.Join(fmt.Errorf("Sicherung: %w", err), s.run("start", s.Name))
	}
	if err := os.Rename(next, s.bin); err == nil {
		err = s.apply()
		if err == nil {
			err = s.settle()
		}
		if err != nil {
			fmt.Fprintln(s.Out, "Das hat nicht geklappt, die bisherige Version wird wiederhergestellt ...")
			if back := s.restore(saved); back != nil {
				return fmt.Errorf("%w\nAuch das Wiederherstellen ist fehlgeschlagen: %v\nDie Sicherung liegt in %s", err, back, saved)
			}
			return fmt.Errorf("Update abgebrochen, die bisherige Version läuft wieder.\n%w", err)
		}
	} else {
		return errors.Join(err, s.run("start", s.Name))
	}
	if was != "active" { // it was stopped on purpose
		if err := s.run("stop", s.Name); err != nil {
			return err
		}
		fmt.Fprintf(s.Out, "Fertig. %s hat jetzt Version %s und ist gestoppt wie vorher.\n", s.Name, version)
	} else {
		fmt.Fprintf(s.Out, "Fertig. %s läuft jetzt mit Version %s.\n", s.Name, version)
	}
	fmt.Fprintf(s.Out, "Sicherung der bisherigen Version: %s\n", saved)
	s.mentionOther(archive, version)
	return nil
}

// mentionOther reminds of the second program, because both need the same version.
func (s *Service) mentionOther(archive, version string) {
	name := map[string]string{"gsw-master": "gsw-slave", "gsw-slave": "gsw-master"}[s.Name]
	other := New(name, version)
	if other.installed() != nil || !release.Newer(version, programVersion(other.bin)) {
		return
	}
	fmt.Fprintf(s.Out, "Auf diesem Rechner ist auch %s installiert. Beide brauchen dieselbe Version:\n  %s update %s\n", name, name, archive)
}

// apply lets the program that is installed now write its units and start.
func (s *Service) apply() error {
	_ = s.ctl("reset-failed", s.Name).Run()
	c := exec.Command(s.bin, "setup") // without input it keeps all answers
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("setup: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// extract writes the program called name from the archive to dst.
func extract(archive, name, dst string) error {
	if !strings.HasSuffix(archive, ".tar.gz") {
		return errors.New("bitte die Datei gsw-VERSION-linux-amd64.tar.gz angeben")
	}
	f, err := os.Open(archive)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("die Datei %s gibt es hier nicht", archive)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%s ist beschädigt oder kein tar.gz: %w", archive, err)
	}
	found := false
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s ist beschädigt oder unvollständig: %w", archive, err)
		}
		if found || h.Typeflag != tar.TypeReg || path.Base(h.Name) != name {
			continue
		}
		if h.Size > maxProgram {
			return errors.New("das Programm im Archiv ist zu groß")
		}
		_ = os.Remove(dst)
		out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, t)
		if err := errors.Join(err, out.Close()); err != nil {
			return fmt.Errorf("%s ist beschädigt oder unvollständig: %w", archive, err)
		}
		found = true
	}
	if !found {
		return fmt.Errorf("in %s steckt kein %s", archive, name)
	}
	return nil
}

// databases are the files of the master that a new version may change.
var databases = []string{"gsw.db", "gsw.db-wal", "gsw.db-shm"}

func (s *Service) backups() string {
	if p := s.place(); p.System {
		return filepath.Join(p.Dir(), "vor-update")
	}
	return filepath.Join(s.data, "vor-update")
}

// save copies the program and the database while the service is stopped.
func (s *Service) save() (string, error) {
	dir := filepath.Join(s.backups(), time.Now().Format("2006-01-02_150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := copyFile(s.bin, filepath.Join(dir, s.Name)); err != nil {
		return "", err
	}
	for _, n := range databases {
		if err := copyFile(filepath.Join(s.data, n), filepath.Join(dir, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	all, err := os.ReadDir(s.backups()) // sorted by date
	if err != nil {
		return "", err
	}
	for _, e := range all[:max(0, len(all)-oldCopies)] {
		if err := os.RemoveAll(filepath.Join(s.backups(), e.Name())); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func (s *Service) restore(dir string) error {
	_ = s.run("stop", s.Name)
	for _, n := range databases {
		if s.Name != "gsw-master" {
			break
		}
		if err := os.Remove(filepath.Join(s.data, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := copyFile(filepath.Join(dir, n), filepath.Join(s.data, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := errors.Join(copyFile(filepath.Join(dir, s.Name), s.bin+".neu"), os.Rename(s.bin+".neu", s.bin)); err != nil {
		return err
	}
	if err := s.apply(); err != nil {
		return err
	}
	return s.settle()
}

// copyFile keeps mode and owner. It follows no links, because root also copies
// files in the folder of the service.
func copyFile(from, to string) error {
	in, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if err := os.Remove(to); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, st.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if o, ok := st.Sys().(*syscall.Stat_t); ok && err == nil {
		err = out.Chown(int(o.Uid), int(o.Gid))
	}
	return errors.Join(err, out.Close())
}
