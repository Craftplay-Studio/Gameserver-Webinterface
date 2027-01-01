package master

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ownData is the page "Mein Konto".
type ownData struct {
	HasTOTP bool
	Setup   *enrollData // while a new app is being set up
	Email   string      // keeps the input after an error
	SFTP    sftpData
	Devices []device
}

func ownPath(s *session) string {
	if s.area == areaAdmin {
		return "/admin/password"
	}
	return "/password"
}

func (w *Web) showOwn(rw http.ResponseWriter, s *session, p page, setup bool, note ...sftpNote) {
	if s.app != nil {
		if len(note) > 0 {
			p.OK, p.Err = note[0].OK, note[0].Err
		}
		answerResult(rw, p.OK, p.Err)
		return
	}
	d := ownData{HasTOTP: s.user.TOTP != nil, Email: s.user.Email}
	var err error
	if d.SFTP, err = w.sftpData(s.user); err != nil {
		fatal(rw, err)
		return
	}
	if d.Devices, err = w.store.devices(s.user.ID); err != nil {
		fatal(rw, err)
		return
	}
	if len(note) > 0 {
		d.SFTP.sftpNote = note[0]
	}
	if setup {
		e, err := w.enrollData(s.user)
		if err != nil {
			fatal(rw, err)
			return
		}
		d.Setup = &e
	}
	p.Title, p.Active, p.D = "Mein Konto", "account", d
	w.render(rw, s, "password", p)
}

func (w *Web) passwordForm(rw http.ResponseWriter, r *http.Request, s *session) {
	w.showOwn(rw, s, page{}, r.URL.Query().Has("app") && !s.user.MustChange)
}

var errWrongPassword = errors.New("Das bisherige Passwort ist falsch.")

// confirmPassword protects changes to the own account, for example when
// somebody left the browser open.
func (w *Web) confirmPassword(r *http.Request, s *session) error {
	k := "pw|" + s.user.Name
	if !w.limit.try(k, 5) {
		return errors.New("Zu viele Fehlversuche. Bitte in 15 Minuten erneut versuchen.")
	}
	if !CheckPassword(s.user.PwHash, r.PostFormValue("old")) {
		return errWrongPassword
	}
	w.limit.reset(k)
	return nil
}

func (w *Web) changePassword(rw http.ResponseWriter, r *http.Request, s *session) {
	pw := r.PostFormValue("new")
	err := w.confirmPassword(r, s)
	if err == nil {
		err = checkNewPassword(pw, r.PostFormValue("repeat"))
	}
	if err == nil {
		err = w.store.SetPassword(s.user.ID, pw, false)
	}
	if err != nil {
		w.showOwn(rw, s, page{Err: err.Error()}, false)
		return
	}
	// SetPassword ended all sessions, so open a new one.
	if s.app != nil {
		err = w.store.addDevice(*s.app)
	} else {
		err = w.startSession(rw, s.user, s.area)
	}
	if err != nil {
		fatal(rw, err)
		return
	}
	s.user.MustChange = false
	w.showOwn(rw, s, page{OK: "Das Passwort ist geändert."}, false)
}

func (w *Web) changeEmail(rw http.ResponseWriter, r *http.Request, s *session) {
	email := strings.TrimSpace(r.PostFormValue("email"))
	err := w.confirmPassword(r, s)
	if err == nil {
		err = checkAccount(s.user.Name, email, s.user.Role)
	}
	if err == nil && strings.EqualFold(email, s.user.Email) {
		err = errors.New("Das ist schon deine E-Mail-Adresse.")
	}
	if err == nil {
		err = uniqueErr(w.store.UpdateUser(s.user.ID, s.user.Name, email, s.user.Role))
	}
	if err == nil {
		// A link that went to the old address must not work any more.
		_, err = w.store.db.Exec("DELETE FROM resets WHERE user_id=?", s.user.ID)
	}
	if err == nil {
		w.store.Audit(s.who(), "eigene E-Mail-Adresse geändert")
		go w.tell(s.user, "Deine E-Mail-Adresse wurde geändert",
			"für dein Konto gilt jetzt eine andere E-Mail-Adresse. Diese hier wird nicht mehr benutzt.")
	}
	w.redirect(rw, r, s, ownPath(s), "Die E-Mail-Adresse ist geändert.", err)
}

// tell sends a notice to the address the user had until now, if mail is set up.
func (w *Web) tell(u User, subject, what string) {
	cfg, err := w.store.MailConfig()
	if err != nil || cfg.Host == "" {
		return
	}
	text := "Hallo " + u.Name + ",\n\n" + what + "\n\nWenn du das nicht warst, melde dich bitte sofort bei deinem Administrator.\n"
	if err := w.send(cfg, u.Email, w.subject(subject), text); err != nil {
		log.Printf("E-Mail an %s: %v", u.Name, err)
	}
}

func (w *Web) enrollData(u User) (enrollData, error) {
	secret, err := w.pendingSecret(u)
	name := w.brand().Name
	uri := "otpauth://totp/" + url.PathEscape(name+":"+u.Name) + "?secret=" + secret + "&issuer=" + url.PathEscape(name)
	return enrollData{secret, qrDataURL(uri), uri}, err
}

// setTOTP stores the confirmed secret, or none, and forgets the pending one.
func (w *Web) setTOTP(u User, secret []byte, step int64) error {
	_, err := w.store.db.Exec("UPDATE users SET totp=?, totp_step=? WHERE id=?", secret, step, u.ID)
	if err == nil {
		_, err = w.store.db.Exec("DELETE FROM settings WHERE k=?", pendingKey(u.ID))
	}
	return err
}

// changeTOTP connects a new authenticator app. The previous one stays valid
// until the first code of the new one was entered.
func (w *Web) changeTOTP(rw http.ResponseWriter, r *http.Request, s *session) {
	err := w.confirmPassword(r, s)
	var secret string
	if err == nil {
		secret, err = w.pendingSecret(s.user)
	}
	var step int64
	if err == nil {
		var ok bool
		k := "2fa|" + s.user.Name
		if !w.limit.try(k, 10) {
			err = errors.New("Zu viele Fehlversuche. Bitte in 15 Minuten erneut versuchen.")
		} else if step, ok = checkTOTP(secret, r.PostFormValue("code"), 0, time.Now()); !ok {
			err = errors.New("Der Code passt nicht. Stimmt die Uhrzeit auf Server und Handy?")
		}
	}
	if err == nil {
		err = w.setTOTP(s.user, w.store.Seal(secret), step)
	}
	if err != nil {
		w.showOwn(rw, s, page{Err: err.Error()}, true)
		return
	}
	w.endOtherSessions(s)
	w.store.Audit(s.who(), "Authentifikator eingerichtet")
	go w.tell(s.user, "Neuer Authentifikator", "für dein Konto wurde ein neuer Authentifikator eingerichtet.")
	w.redirect(rw, r, s, ownPath(s), "Der Authentifikator ist eingerichtet. Bei der nächsten Anmeldung brauchst du einen Code daraus.", nil)
}

func (w *Web) removeTOTP(rw http.ResponseWriter, r *http.Request, s *session) {
	err := w.confirmPassword(r, s)
	if err == nil && s.user.Role == RoleAdmin {
		err = errors.New("Administratoren brauchen immer einen Authentifikator.")
	}
	if err == nil {
		err = w.setTOTP(s.user, nil, 0)
	}
	if err == nil {
		w.endOtherSessions(s)
		w.store.Audit(s.who(), "Authentifikator abgeschaltet")
		go w.tell(s.user, "Authentifikator abgeschaltet", "der Authentifikator für dein Konto wurde abgeschaltet.")
	}
	w.redirect(rw, r, s, ownPath(s), "Der Authentifikator ist abgeschaltet.", err)
}

func (w *Web) endOtherSessions(s *session) {
	if _, err := w.store.db.Exec("DELETE FROM sessions WHERE (user_id=? AND actor=0 OR actor=?) AND token<>?", s.user.ID, s.user.ID, s.hash); err != nil {
		log.Print(err)
	}
	if _, err := w.store.db.Exec("DELETE FROM devices WHERE user_id=? AND token<>?", s.user.ID, s.hash); err != nil {
		log.Print(err)
	}
}
