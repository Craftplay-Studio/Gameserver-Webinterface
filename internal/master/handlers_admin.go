package master

import (
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/key"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// --- slaves ---

func (w *Web) slaves(rw http.ResponseWriter, _ *http.Request, s *session) {
	rows, err := w.slaveRows(true)
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, s, "slaves", page{Title: "Slaves", Active: "slaves", D: w.slaveVersions(rows)})
}

type slaveData struct {
	ID           int64
	Name, Host   string
	Port         string
	Key          string
	MaxGB        string
	SFTP         string
	Info         *proto.Info
	KeyIsStored  bool
	ServersExist bool
}

func (w *Web) slaveForm(rw http.ResponseWriter, r *http.Request, s *session) {
	d := slaveData{Port: "9440"}
	if r.PathValue("id") != "new" {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		sl, err := w.store.Slave(id)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(rw, r)
			return
		}
		if err != nil {
			fatal(rw, err)
			return
		}
		d = slaveData{ID: sl.ID, Name: sl.Name, Host: sl.Host, Port: strconv.Itoa(sl.Port),
			MaxGB: strconv.Itoa(sl.MaxMB / 1024), KeyIsStored: true}
		if sl.SFTPPort != 0 {
			d.SFTP = strconv.Itoa(sl.SFTPPort)
		}
	}
	w.render(rw, s, "slave", page{Title: "Slave", Active: "slaves", D: d})
}

// saveSlave tests the connection and stores the slave only if it works.
func (w *Web) saveSlave(rw http.ResponseWriter, r *http.Request, s *session) {
	d := slaveData{Name: strings.TrimSpace(r.PostFormValue("name")), Host: strings.TrimSpace(r.PostFormValue("host")),
		Port: strings.TrimSpace(r.PostFormValue("port")), Key: strings.TrimSpace(r.PostFormValue("key")),
		MaxGB: strings.TrimSpace(r.PostFormValue("max")), SFTP: strings.TrimSpace(r.PostFormValue("sftp"))}
	d.ID, _ = strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	sl := Slave{ID: d.ID, Name: d.Name, Host: strings.Trim(d.Host, "[]"), Key: d.Key}
	err := func() (err error) {
		if sl.SFTPPort, err = sftpPort(d.SFTP); err != nil {
			return err
		}
		if d.ID != 0 {
			old, err := w.store.Slave(d.ID)
			if err != nil {
				return err
			}
			d.KeyIsStored = true
			if sl.Key == "" {
				sl.Key = old.Key
			}
		}
		if sl.Name == "" || len(sl.Name) > 60 {
			return errors.New("Bitte einen Namen vergeben.")
		}
		if sl.Host == "" || strings.ContainsAny(sl.Host, "/ ?#@") {
			return errors.New("Bitte IP-Adresse oder Hostname ohne https:// angeben.")
		}
		sl.Port, _ = strconv.Atoi(d.Port)
		if sl.Port < 1 || sl.Port > 65535 {
			return errors.New("Der Kontrollport ist ungültig.")
		}
		gb, _ := strconv.Atoi(d.MaxGB)
		if gb < 1 || gb > 4096 {
			return errors.New("Bitte den maximalen Arbeitsspeicher in ganzen GB angeben.")
		}
		sl.MaxMB = gb * 1024
		if _, err := key.Parse(sl.Key); err != nil {
			return err
		}
		var info proto.Info
		if err := slaveCall(sl, 8*time.Second, "GET", "/v1/info", nil, &info); err != nil {
			return err
		}
		d.Info = &info
		return nil
	}()
	ok := ""
	if err == nil && r.PostFormValue("test") == "" {
		if err = w.store.SaveSlave(sl); err == nil {
			w.store.Audit(s.who(), "Slave „"+sl.Name+"“ gespeichert")
			w.redirect(rw, r, s, "/admin/slaves", "Der Slave ist gespeichert.", w.startSFTP(sl))
			return
		}
		if strings.Contains(err.Error(), "UNIQUE") {
			err = errors.New("Diesen Namen gibt es schon.")
		}
	} else if err == nil {
		ok = "Verbindung steht, der Key passt."
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	w.render(rw, s, "slave", page{Title: "Slave", Active: "slaves", D: d, OK: ok, Err: msg})
}

func (w *Web) deleteSlave(rw http.ResponseWriter, r *http.Request, s *session) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	err := w.store.DeleteSlave(id)
	if err != nil {
		err = errors.New("Der Slave hat noch Gameserver. Bitte zuerst diese löschen.")
	} else {
		w.store.Audit(s.who(), "Slave "+r.PathValue("id")+" entfernt")
	}
	w.redirect(rw, r, s, "/admin/slaves", "Der Slave wurde entfernt.", err)
}

// --- accounts ---

var nameRe = regexp.MustCompile(`^[\p{L}\p{N}._-]{2,32}$`)

func checkAccount(name, email, role string) error {
	if !nameRe.MatchString(name) {
		return errors.New("Benutzername: 2 bis 32 Zeichen aus Buchstaben, Ziffern, Punkt, Strich.")
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return errors.New("Bitte eine gültige E-Mail-Adresse angeben.")
	}
	if role != RoleUser && role != RoleAdmin {
		return errors.New("Unbekannte Rolle.")
	}
	return nil
}

func uniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errors.New("Diesen Benutzernamen gibt es schon.")
	}
	return err
}

type accountRow struct {
	User
	Servers int
}

func (w *Web) accounts(rw http.ResponseWriter, _ *http.Request, s *session) {
	users, err := w.store.Users()
	if err != nil {
		fatal(rw, err)
		return
	}
	var rows []accountRow
	for _, u := range users {
		var n int
		_ = w.store.db.QueryRow("SELECT COUNT(*) FROM perms WHERE user_id=?", u.ID).Scan(&n)
		rows = append(rows, accountRow{u, n})
	}
	w.render(rw, s, "accounts", page{Title: "Benutzerverwaltung", Active: "accounts", D: rows})
}

// viewAccount opens the user area as the given user. The admin session stays.
func (w *Web) viewAccount(rw http.ResponseWriter, r *http.Request, s *session) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	u, err := w.store.UserByID(id)
	if err != nil || u.Role != RoleUser {
		http.NotFound(rw, r)
		return
	}
	if err := w.newSession(rw, u, areaUser, s.user.ID); err != nil {
		fatal(rw, err)
		return
	}
	w.store.Audit(s.who(), "Ansicht als „"+u.Name+"“ geöffnet")
	http.Redirect(rw, r, "/", http.StatusSeeOther)
}

func (w *Web) createAccount(rw http.ResponseWriter, r *http.Request, s *session) {
	name, email := strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("email"))
	role, pw := r.PostFormValue("role"), r.PostFormValue("password")
	err := checkAccount(name, email, role)
	if err == nil {
		err = checkNewPassword(pw, pw)
	}
	if err == nil {
		_, err = w.store.CreateUser(name, email, pw, role, true)
		err = uniqueErr(err)
	}
	if err == nil {
		w.store.Audit(s.who(), "Benutzer „"+name+"“ angelegt")
	}
	w.redirect(rw, r, s, "/admin/accounts", "Der Benutzer ist angelegt.", err)
}

func (w *Web) account(rw http.ResponseWriter, r *http.Request) (User, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	u, err := w.store.UserByID(id)
	if err != nil {
		http.NotFound(rw, r)
		return u, false
	}
	return u, true
}

type accountData struct {
	User
	Devices []device
}

func (w *Web) accountForm(rw http.ResponseWriter, r *http.Request, s *session) {
	if u, ok := w.account(rw, r); ok {
		list, err := w.store.devices(u.ID)
		if err != nil {
			fatal(rw, err)
			return
		}
		w.render(rw, s, "account", page{Title: "Benutzer " + u.Name, Active: "accounts", D: accountData{u, list}})
	}
}

func (w *Web) updateAccount(rw http.ResponseWriter, r *http.Request, s *session) {
	u, ok := w.account(rw, r)
	if !ok {
		return
	}
	name, email := strings.TrimSpace(r.PostFormValue("name")), strings.TrimSpace(r.PostFormValue("email"))
	role, pw := r.PostFormValue("role"), r.PostFormValue("password")
	err := checkAccount(name, email, role)
	if err == nil && pw != "" {
		err = checkNewPassword(pw, pw)
	}
	if err == nil {
		err = uniqueErr(w.store.UpdateUser(u.ID, name, email, role))
	}
	if err == nil && pw != "" {
		if u.ID == s.user.ID {
			err = errors.New("Dein eigenes Passwort änderst du unter „Mein Konto“.")
		} else {
			err = w.store.SetPassword(u.ID, pw, true)
		}
	}
	if err == nil && r.PostFormValue("reset2fa") != "" && u.ID != s.user.ID {
		_, err = w.store.db.Exec("UPDATE users SET totp=NULL, totp_step=0 WHERE id=?", u.ID)
		if err == nil {
			_, err = w.store.db.Exec("DELETE FROM sessions WHERE user_id=? OR actor=?", u.ID, u.ID)
		}
		if err == nil {
			_, err = w.store.db.Exec("DELETE FROM devices WHERE user_id=?", u.ID)
		}
		if err == nil { // whoever saw the old QR code must not know the next one
			_, err = w.store.db.Exec("DELETE FROM settings WHERE k=?", pendingKey(u.ID))
		}
	}
	if err == nil {
		w.store.Audit(s.who(), "Benutzer „"+name+"“ geändert")
	}
	w.redirect(rw, r, s, "/admin/accounts/"+r.PathValue("id"), "Gespeichert.", err)
}

func (w *Web) deleteAccount(rw http.ResponseWriter, r *http.Request, s *session) {
	u, ok := w.account(rw, r)
	if !ok {
		return
	}
	var err error
	if u.ID == s.user.ID {
		err = errors.New("Dein eigenes Konto kannst du nicht löschen.")
	} else {
		err = w.store.DeleteUser(u.ID, s.user.ID)
	}
	if err == nil {
		w.store.Audit(s.who(), "Benutzer „"+u.Name+"“ gelöscht")
	}
	w.redirect(rw, r, s, "/admin/accounts", "Der Benutzer ist gelöscht. Seine Server gehören jetzt dir.", err)
}

// --- email ---

func (w *Web) emailForm(rw http.ResponseWriter, _ *http.Request, s *session) {
	c, err := w.store.MailConfig()
	if err != nil {
		fatal(rw, err)
		return
	}
	if c.Port == 0 {
		c.Port, c.Mode = 587, "starttls"
	}
	has := c.Password != ""
	c.Password = "" // never sent back to the browser
	w.render(rw, s, "email", page{Title: "E-Mail-Versand", Active: "email",
		D: map[string]any{"C": c, "HasPassword": has}})
}

func (w *Web) saveEmail(rw http.ResponseWriter, r *http.Request, s *session) {
	old, err := w.store.MailConfig()
	if err != nil {
		fatal(rw, err)
		return
	}
	f := func(k string) string { return strings.TrimSpace(r.PostFormValue(k)) }
	c := MailConfig{Host: f("host"), Mode: f("mode"), User: f("user"), Password: r.PostFormValue("password"), From: f("from")}
	c.Port, _ = strconv.Atoi(f("port"))
	// The stored password is only reused for the same server and user.
	if c.Password == "" && c.Host == old.Host && c.User == old.User {
		c.Password = old.Password
	}
	switch {
	case c.Host == "" || strings.ContainsAny(c.Host, "/ ") || net.ParseIP(c.Host) == nil && !strings.Contains(c.Host, "."):
		err = errors.New("Bitte den SMTP-Server angeben.")
	case c.Port < 1 || c.Port > 65535:
		err = errors.New("Der Port ist ungültig.")
	case c.Mode != "starttls" && c.Mode != "tls":
		err = errors.New("Unbekannte Verschlüsselung.")
	default:
		if _, perr := mail.ParseAddress(c.From); perr != nil {
			err = errors.New("Bitte eine gültige Absenderadresse angeben.")
		}
	}
	if err == nil {
		err = w.store.SetMailConfig(c)
	}
	msg := "Gespeichert."
	if err == nil {
		w.store.Audit(s.who(), "E-Mail-Versand geändert")
		if r.PostFormValue("test") != "" {
			err = w.send(c, s.user.Email, w.subject("Testmail"), "Der E-Mail-Versand funktioniert.\n")
			msg = "Gespeichert. Die Testmail ging an " + s.user.Email + "."
		}
	}
	w.redirect(rw, r, s, "/admin/email", msg, err)
}

func (w *Web) auditLog(rw http.ResponseWriter, _ *http.Request, s *session) {
	entries, err := w.store.AuditLog(200)
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, s, "log", page{Title: "Protokoll", Active: "log", D: entries})
}
