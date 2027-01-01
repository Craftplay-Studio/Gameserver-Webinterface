package master

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type loginData struct {
	Name string
	Sent bool
}

func (w *Web) loginForm(area string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		p := page{Title: "Anmelden", Area: area, D: loginData{}}
		if r.URL.Query().Has("reset") {
			p.OK = "Das Passwort ist geändert. Du kannst dich jetzt anmelden."
		}
		w.render(rw, nil, "login", p)
	}
}

// checkLogin checks name, password and code. msg says why it failed. area is ""
// where users and administrators may log in.
func (w *Web) checkLogin(r *http.Request, area string) (u User, msg string, err error) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	ip := clientIP(r)
	u, unknown := w.store.UserByName(name)
	// A new password, for example from the console, ends the lock.
	k := source(ip) + "|" + strings.ToLower(name) + "|" + u.PwHash
	// Counted before the check, or many attempts at once would all pass.
	if len(name) > 100 || !w.limit.try(source(ip), 30) || !w.limit.try(k, 5) {
		return u, "Zu viele Fehlversuche. Bitte in 15 Minuten erneut versuchen.", nil
	}
	hash := u.PwHash
	if unknown != nil {
		hash = dummyHash
	}
	ok := CheckPassword(hash, r.PostFormValue("password")) && unknown == nil && (area == "" || area == u.Role)
	code := strings.ReplaceAll(r.PostFormValue("code"), " ", "")
	failed := "Anmeldung fehlgeschlagen."
	if area == "" && code == "" {
		failed += " Administratoren brauchen auch den Code aus der Authentifikator-App."
	}
	var step int64
	if ok && u.TOTP != nil { // users may do without, administrators may not
		secret, err := w.store.Open(u.TOTP)
		if err != nil {
			return u, "", err
		}
		if step, ok = checkTOTP(secret, code, u.TOTPStep, time.Now()); code == "" && u.Role == RoleUser {
			failed = "Dieses Konto braucht auch den Code aus der Authentifikator-App."
		}
	}
	if !ok {
		return u, failed, nil
	}
	w.limit.reset(k)
	w.limit.undo(source(ip))
	if u.Role == RoleAdmin && u.TOTP == nil {
		return u, "", nil // not logged in yet, has to set up the second factor
	}
	_, err = w.store.db.Exec("UPDATE users SET last_login=?, totp_step=MAX(totp_step,?) WHERE id=?", time.Now().Unix(), step, u.ID)
	return u, "", err
}

func (w *Web) login(area string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		u, msg, err := w.checkLogin(r, area)
		if err != nil {
			fatal(rw, err)
			return
		}
		if msg != "" {
			w.render(rw, nil, "login", page{Title: "Anmelden", Area: area, Err: msg, D: loginData{Name: strings.TrimSpace(r.PostFormValue("name"))}})
			return
		}
		target, to := area, "/"
		if area == areaAdmin {
			to = "/admin"
			if u.TOTP == nil {
				target, to = areaEnroll, "/admin/2fa"
			}
		}
		if target != areaEnroll {
			w.store.Audit(u.Name, "angemeldet von "+clientIP(r))
		}
		if err := w.startSession(rw, u, target); err != nil {
			fatal(rw, err)
			return
		}
		http.Redirect(rw, r, to, http.StatusSeeOther)
	}
}

type enrollData struct {
	Secret string
	QR     any
	URI    string // for an authenticator on the same phone
}

func (w *Web) enrollSession(rw http.ResponseWriter, r *http.Request) *session {
	s := w.session(r, areaAdmin)
	if s == nil || s.area != areaEnroll || s.user.Role != RoleAdmin || s.user.TOTP != nil {
		http.Redirect(rw, r, "/admin/login", http.StatusSeeOther)
		return nil
	}
	return s
}

func pendingKey(id int64) string { return "totp-pending-" + strconv.FormatInt(id, 10) }

// pendingSecret is kept until the first code was entered correctly.
func (w *Web) pendingSecret(u User) (string, error) {
	key := pendingKey(u.ID)
	if b := w.store.Setting(key); b != nil {
		return w.store.Open(b)
	}
	secret := newTOTPSecret()
	return secret, w.store.SetSetting(key, w.store.Seal(secret))
}

func (w *Web) showEnroll(rw http.ResponseWriter, s *session, msg string) {
	d, err := w.enrollData(s.user)
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, nil, "enroll", page{Title: "Authentifikator einrichten", Area: areaAdmin, Err: msg, D: d})
}

func (w *Web) enrollForm(rw http.ResponseWriter, r *http.Request) {
	if s := w.enrollSession(rw, r); s != nil {
		w.showEnroll(rw, s, "")
	}
}

func (w *Web) enroll(rw http.ResponseWriter, r *http.Request) {
	s := w.enrollSession(rw, r)
	if s == nil {
		return
	}
	k := "2fa|" + s.user.Name
	if !w.limit.try(k, 10) {
		w.showEnroll(rw, s, "Zu viele Fehlversuche. Bitte in 15 Minuten erneut versuchen.")
		return
	}
	secret, err := w.pendingSecret(s.user)
	if err != nil {
		fatal(rw, err)
		return
	}
	step, ok := checkTOTP(secret, r.PostFormValue("code"), 0, time.Now())
	if !ok {
		w.showEnroll(rw, s, "Der Code passt nicht. Stimmt die Uhrzeit auf Server und Handy?")
		return
	}
	err = w.setTOTP(s.user, w.store.Seal(secret), step)
	if err == nil {
		_, err = w.store.db.Exec("UPDATE users SET last_login=? WHERE id=?", time.Now().Unix(), s.user.ID)
	}
	if err == nil {
		_, err = w.store.db.Exec("DELETE FROM sessions WHERE token=?", s.hash)
	}
	if err == nil {
		err = w.startSession(rw, s.user, areaAdmin)
	}
	if err != nil {
		fatal(rw, err)
		return
	}
	w.store.Audit(s.who(), "zweiten Faktor eingerichtet")
	http.Redirect(rw, r, "/admin", http.StatusSeeOther)
}

func (w *Web) logout(rw http.ResponseWriter, r *http.Request, s *session) {
	_, _ = w.store.db.Exec("DELETE FROM sessions WHERE token=?", s.hash)
	http.SetCookie(rw, &http.Cookie{Name: cookieName(s.area), Path: "/", Secure: true, MaxAge: -1})
	to := "/login"
	if s.area == areaAdmin {
		to = "/admin/login"
		_, _ = w.store.db.Exec("DELETE FROM sessions WHERE actor=?", s.user.ID)
	}
	if s.actor != nil {
		to = "/admin/accounts"
	}
	http.Redirect(rw, r, to, http.StatusSeeOther)
}

func checkNewPassword(a, b string) error {
	if len([]rune(a)) < MinPassword {
		return errors.New("Das Passwort braucht mindestens 10 Zeichen.")
	}
	if a != b {
		return errors.New("Die beiden Eingaben sind nicht gleich.")
	}
	return nil
}

func (w *Web) forgotForm(area string) http.HandlerFunc {
	return func(rw http.ResponseWriter, _ *http.Request) {
		w.render(rw, nil, "forgot", page{Title: "Passwort vergessen", Area: area, D: loginData{}})
	}
}

func (w *Web) forgot(area string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		ip := "forgot|" + source(clientIP(r))
		if w.limit.try(ip, 5) {
			// In the background, so the answer takes the same time either way.
			go w.sendReset(strings.TrimSpace(r.PostFormValue("name")), area)
		}
		w.render(rw, nil, "forgot", page{Title: "Passwort vergessen", Area: area, D: loginData{Sent: true}})
	}
}

func (w *Web) sendReset(name, area string) {
	role := RoleUser
	if area == areaAdmin {
		role = RoleAdmin
	}
	users, err := w.store.users("WHERE (name=? OR email=?) AND role=?", name, name, role)
	if err != nil || name == "" {
		return
	}
	cfg, err := w.store.MailConfig()
	if err != nil {
		log.Print(err)
		return
	}
	for _, u := range users {
		if !w.limit.try("mail|"+u.Name, 3) {
			continue
		}
		tok, hash := newToken()
		_, _ = w.store.db.Exec("DELETE FROM resets WHERE user_id=? OR expires<?", u.ID, time.Now().Unix())
		if _, err := w.store.db.Exec("INSERT INTO resets(token,user_id,expires) VALUES(?,?,?)",
			hash, u.ID, time.Now().Add(30*time.Minute).Unix()); err != nil {
			log.Print(err)
			return
		}
		text := "Hallo " + u.Name + ",\n\nüber diesen Link setzt du ein neues Passwort. Er gilt 30 Minuten und nur einmal:\n\n" +
			w.publicURL + "/reset?token=" + tok + "\n\nWenn du das nicht angefordert hast, ignoriere diese E-Mail.\n"
		if err := w.send(cfg, u.Email, w.subject("Neues Passwort setzen"), text); err != nil {
			log.Printf("E-Mail an %s: %v", u.Name, err)
		}
	}
}

func (w *Web) resetUser(token string) (User, error) {
	var id, exp int64
	err := w.store.db.QueryRow("SELECT user_id,expires FROM resets WHERE token=?", tokenHash(token)).Scan(&id, &exp)
	if err == nil && exp < time.Now().Unix() {
		err = sql.ErrNoRows
	}
	if err != nil {
		return User{}, errors.New("Der Link ist abgelaufen oder wurde schon benutzt.")
	}
	return w.store.UserByID(id)
}

type resetData struct {
	Token string
	Valid bool
}

func (w *Web) resetForm(rw http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	p := page{Title: "Neues Passwort", Area: areaUser}
	u, err := w.resetUser(token)
	if err != nil {
		p.Err = err.Error()
	} else if u.Role == RoleAdmin {
		p.Area = areaAdmin
	}
	p.D = resetData{token, err == nil}
	w.render(rw, nil, "reset", p)
}

func (w *Web) reset(rw http.ResponseWriter, r *http.Request) {
	token := r.PostFormValue("token")
	u, err := w.resetUser(token)
	p := page{Title: "Neues Passwort", Area: areaUser}
	if err == nil && u.Role == RoleAdmin {
		p.Area = areaAdmin
	}
	valid := err == nil
	pw := r.PostFormValue("new")
	if err == nil {
		err = checkNewPassword(pw, r.PostFormValue("repeat"))
	}
	if err == nil {
		err = w.store.SetPassword(u.ID, pw, false) // also deletes the token
	}
	if err != nil {
		p.Err, p.D = err.Error(), resetData{token, valid}
		w.render(rw, nil, "reset", p)
		return
	}
	w.store.Audit(u.Name, "Passwort per E-Mail-Link neu gesetzt")
	to := "/login?reset"
	if u.Role == RoleAdmin {
		to = "/admin/login?reset"
	}
	http.Redirect(rw, r, to, http.StatusSeeOther)
}
