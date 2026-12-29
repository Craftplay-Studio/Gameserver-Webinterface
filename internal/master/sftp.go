package master

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Every user can have one SFTP access. Its password is separate from the one
// for this interface. The slaves do the work, so the master tells them who may
// reach which servers.

const sftpRepeat = 5 * time.Minute // in case a slave was set up again

type sftpSync struct {
	wake chan struct{}

	mu   sync.Mutex
	sent map[int64]sftpSent
}

type sftpSent struct {
	digest [sha256.Size]byte
	at     time.Time
	failed bool
	state  proto.SFTPState
}

// poke makes the slaves learn about changes soon.
func (s *sftpSync) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (w *Web) watchSFTP() {
	for {
		w.syncSFTP()
		select {
		case <-w.sftp.wake:
		case <-time.After(30 * time.Second):
		}
	}
}

// syncSFTP sends every slave its users if something changed.
func (w *Web) syncSFTP() {
	slaves, err := w.store.Slaves()
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, sl := range slaves {
		c, err := w.store.sftpFor(sl)
		if err != nil {
			continue
		}
		b, _ := json.Marshal(c)
		w.sftp.mu.Lock()
		last, known := w.sftp.sent[sl.ID]
		w.sftp.mu.Unlock()
		same := known && last.digest == sha256.Sum256(b)
		// Slaves before 0.23.0 do not know this, which is fine while it is off.
		// One that is too old for own passwords is asked again soon.
		if same && time.Since(last.at) < sftpRepeat && (!last.failed && last.state.Own || c.Port == 0) {
			continue
		}
		wg.Go(func() { _ = w.sendSFTP(sl, c) })
	}
	wg.Wait()
}

func (w *Web) sendSFTP(sl Slave, c proto.SFTP) error {
	b, _ := json.Marshal(c)
	s := sftpSent{digest: sha256.Sum256(b), at: time.Now()}
	err := slaveCall(sl, 10*time.Second, "PUT", "/v1/sftp", c, &s.state)
	s.failed = err != nil
	w.sftp.mu.Lock()
	defer w.sftp.mu.Unlock()
	if s.failed {
		s.state = w.sftp.sent[sl.ID].state
	}
	w.sftp.sent[sl.ID] = s
	return err
}

// sftpFor lists who may use SFTP on a slave: administrators all servers, users
// those where they have the right "Dateien".
func (s *Store) sftpFor(sl Slave) (proto.SFTP, error) {
	c := proto.SFTP{Port: sl.SFTPPort, Users: []proto.SFTPUser{}}
	if c.Port == 0 {
		return c, nil
	}
	users, err := s.Users()
	if err != nil {
		return c, err
	}
	servers, err := s.Servers()
	if err != nil {
		return c, err
	}
	servers = slices.DeleteFunc(servers, func(v Server) bool { return v.SlaveID != sl.ID })
	for _, u := range users {
		if u.SFTP == "" {
			continue
		}
		out := proto.SFTPUser{Name: u.Name, Hash: u.SFTP}
		for _, v := range servers {
			if s.mayFiles(u, v.ID) {
				out.Servers = append(out.Servers, proto.SFTPServer{ID: v.ID, Name: v.Name})
			}
		}
		if len(out.Servers) > 0 {
			c.Users = append(c.Users, out)
		}
	}
	return c, nil
}

func (s *Store) mayFiles(u User, server int64) bool {
	if u.Role == RoleAdmin {
		return true
	}
	p, ok := s.Perm(u.ID, server)
	return ok && p.Manager
}

func (s *Store) SetSFTP(userID int64, hash string) error {
	_, err := s.db.Exec("UPDATE users SET sftp=? WHERE id=?", hash, userID)
	return err
}

// sftpPlace is one connection a user can set up in FileZilla.
type sftpPlace struct {
	Slave, Host string
	Port        int
	Fingerprint string
	Old         bool // the slave does not know the kind of password yet
	Servers     []string
}

// sftpNote is the result of the form.
type sftpNote struct{ OK, Err string }

type sftpData struct {
	sftpNote
	On     bool
	Places []sftpPlace
	Off    bool // no slave offers SFTP
}

func (w *Web) sftpData(u User) (sftpData, error) {
	d := sftpData{On: u.SFTP != "", Off: true}
	slaves, err := w.store.Slaves()
	if err != nil {
		return d, err
	}
	servers, err := w.store.Servers()
	if err != nil {
		return d, err
	}
	for _, sl := range slaves {
		if sl.SFTPPort == 0 {
			continue
		}
		d.Off = false
		p := sftpPlace{Slave: sl.Name, Host: w.publicHost(sl), Port: sl.SFTPPort}
		w.sftp.mu.Lock()
		state := w.sftp.sent[sl.ID].state
		w.sftp.mu.Unlock()
		p.Fingerprint, p.Old = state.Fingerprint, state.Fingerprint != "" && !state.Own
		for _, v := range servers {
			if v.SlaveID == sl.ID && w.store.mayFiles(u, v.ID) {
				p.Servers = append(p.Servers, fmt.Sprintf("%s (%d)", v.Name, v.ID))
			}
		}
		if len(p.Servers) > 0 {
			d.Places = append(d.Places, p)
		}
	}
	return d, nil
}

// publicHost is the address of a slave for users. A slave on the same machine
// as the master may be entered as 127.0.0.1.
func (w *Web) publicHost(sl Slave) string {
	if ip := net.ParseIP(sl.Host); sl.Host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return sl.Host
	}
	if u, err := url.Parse(w.publicURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return sl.Host
}

func (w *Web) changeSFTP(rw http.ResponseWriter, r *http.Request, s *session) {
	if r.PostFormValue("off") != "" {
		err := w.store.SetSFTP(s.user.ID, "")
		if err == nil {
			w.store.Audit(s.who(), "eigenen SFTP-Zugang abgeschaltet")
		}
		w.redirect(rw, r, s, ownPath(s), "Der SFTP-Zugang ist abgeschaltet.", err)
		return
	}
	// The messages are in the box, because the browser scrolls down to it.
	pw := r.PostFormValue("new")
	err := checkNewPassword(pw, r.PostFormValue("repeat"))
	if err == nil {
		if err = w.confirmPassword(r, s); errors.Is(err, errWrongPassword) {
			err = errors.New("Das Passwort für das Webinterface ist falsch. Gib unten das ein, mit dem du dich hier anmeldest.")
		}
	}
	if err == nil && CheckPassword(s.user.PwHash, pw) {
		err = errors.New("Nimm für SFTP bitte ein anderes Passwort als für das Webinterface.")
	}
	if err != nil {
		w.showOwn(rw, s, page{}, false, sftpNote{Err: err.Error()})
		return
	}
	msg := "Dein SFTP-Zugang ist eingeschaltet."
	if s.user.SFTP != "" {
		msg = "Dein SFTP-Passwort ist geändert."
	}
	s.user.SFTP = proto.HashSFTP(pw)
	if err := w.store.SetSFTP(s.user.ID, s.user.SFTP); err != nil {
		w.showOwn(rw, s, page{}, false, sftpNote{Err: err.Error()})
		return
	}
	w.store.Audit(s.who(), "SFTP-Passwort festgelegt")
	w.showOwn(rw, s, page{}, false, sftpNote{OK: msg})
}

// sftpOff lets an administrator end the access of a user.
func (w *Web) sftpOff(rw http.ResponseWriter, r *http.Request, s *session) {
	u, ok := w.account(rw, r)
	if !ok {
		return
	}
	err := w.store.SetSFTP(u.ID, "")
	if err == nil {
		w.store.Audit(s.who(), "SFTP-Zugang von „"+u.Name+"“ abgeschaltet")
	}
	w.redirect(rw, r, s, "/admin/accounts/"+r.PathValue("id"), "Der SFTP-Zugang ist abgeschaltet.", err)
}

// sftpPort reads the port of the form of a slave, empty means off.
func sftpPort(v string) (int, error) {
	if v = strings.TrimSpace(v); v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0, errors.New("Der Port für SFTP ist ungültig.")
	}
	return n, nil
}

// startSFTP sends the port of a slave that was just saved, to tell at once if
// it does not work.
func (w *Web) startSFTP(sl Slave) error {
	if sl.ID == 0 { // new, its number is only in the database
		all, err := w.store.Slaves()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(o Slave) bool { return o.Name == sl.Name })
		if i < 0 {
			return nil
		}
		sl = all[i]
	}
	c, err := w.store.sftpFor(sl)
	if err != nil {
		return err
	}
	if err := w.sendSFTP(sl, c); err != nil && c.Port != 0 {
		return fmt.Errorf("Der Slave ist gespeichert, aber SFTP läuft dort nicht: %w", err)
	}
	return nil
}
