package master

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// secret reads an encrypted setting.
func (s *Store) secret(key string) string {
	b := s.Setting(key)
	if b == nil {
		return ""
	}
	v, _ := s.Open(b)
	return v
}

func (w *Web) offsite() *proto.Offsite {
	var o proto.Offsite
	if json.Unmarshal([]byte(w.store.secret("offsite")), &o) != nil || o.Host == "" {
		return nil
	}
	return &o
}

// --- Discord ---

// Only Discord's own webhooks, so that this cannot be used to reach other
// addresses from the master.
var discordPrefixes = []string{"https://discord.com/api/webhooks/", "https://discordapp.com/api/webhooks/"}

func isDiscord(u string) bool {
	for _, p := range discordPrefixes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

func postJSON(url string, body []byte) error {
	c := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return errors.New("Discord ist nicht erreichbar")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Discord antwortet mit %s", resp.Status)
	}
	return nil
}

func (w *Web) send2Discord(url, text string) error {
	// allowed_mentions: a server name must not ping anybody.
	body, _ := json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
	return w.post(url, body)
}

func (w *Web) notify(text string) {
	url := w.store.secret("discord")
	if url == "" {
		return
	}
	go func() {
		if err := w.send2Discord(url, text); err != nil {
			log.Printf("Meldung: %v", err)
		}
	}()
}

// --- watching ---

type monitorState struct {
	mu      sync.Mutex
	servers map[int64]proto.ServerStatus
	down    map[int64]int // missed checks per slave
}

// watch reports crashed servers, failed tasks and unreachable slaves once.
func (w *Web) watch() {
	if w.store.secret("discord") == "" {
		return
	}
	slaves, err := w.store.Slaves()
	if err != nil {
		return
	}
	servers, err := w.store.Servers()
	if err != nil {
		return
	}
	st, up := w.statuses(slaves)
	m := &w.monitor
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.servers == nil {
		m.servers, m.down = map[int64]proto.ServerStatus{}, map[int64]int{}
	}
	for _, sl := range slaves {
		switch {
		case !up[sl.ID]:
			if m.down[sl.ID]++; m.down[sl.ID] == 3 { // not for a short hiccup
				w.notify("⚠️ Der Slave „" + sl.Name + "“ ist nicht erreichbar.")
			}
		default:
			if m.down[sl.ID] >= 3 {
				w.notify("✅ Der Slave „" + sl.Name + "“ ist wieder erreichbar.")
			}
			m.down[sl.ID] = 0
		}
	}
	for _, v := range servers {
		now, ok := st[v.ID]
		if !ok {
			continue
		}
		before, known := m.servers[v.ID]
		m.servers[v.ID] = now
		if !known {
			continue
		}
		name := "„" + v.Name + "“ (" + strconv.FormatInt(v.ID, 10) + ")"
		switch {
		case before.State == proto.StateRunning && now.State == proto.StateError:
			w.notify("💥 Der Server " + name + " ist abgestürzt.")
		case now.Failed && (!before.Failed || before.Message != now.Message):
			w.notify("⚠️ Server " + name + ": " + now.Message)
		}
	}
}

// --- admin page ---

func (w *Web) extrasPage(rw http.ResponseWriter, _ *http.Request, s *session) {
	slaves, err := w.store.Slaves()
	if err != nil {
		fatal(rw, err)
		return
	}
	o := proto.Offsite{Port: 22, Dir: "gameserver-backups"}
	if cur := w.offsite(); cur != nil {
		o = *cur
	}
	o.Password = "" // never sent back
	w.render(rw, s, "extras", page{Title: "Einstellungen", Active: "extras",
		D: map[string]any{"Curse": w.packs.key() != "", "Discord": w.store.secret("discord") != "", "Offsite": o, "On": w.offsite() != nil, "Slaves": slaves}})
}

func (w *Web) saveDiscord(rw http.ResponseWriter, r *http.Request, s *session) {
	u := strings.TrimSpace(r.PostFormValue("url"))
	msg := "Gespeichert."
	err := func() error {
		if r.PostFormValue("off") != "" {
			msg = "Die Meldungen sind abgeschaltet."
			return w.store.SetSetting("discord", w.store.Seal(""))
		}
		if u == "" {
			if u = w.store.secret("discord"); u == "" {
				return errors.New("Bitte die Webhook-Adresse aus Discord einfügen.")
			}
		}
		if !isDiscord(u) {
			return errors.New("Das ist keine Discord-Webhook-Adresse.")
		}
		if err := w.send2Discord(u, "✅ Testmeldung vom Gameserver-Webinterface."); err != nil {
			return err
		}
		msg = "Gespeichert, die Testmeldung ist unterwegs."
		return w.store.SetSetting("discord", w.store.Seal(u))
	}()
	if err == nil {
		w.store.Audit(s.who(), "Discord-Meldungen geändert")
	}
	w.redirect(rw, r, s, "/admin/extras", msg, err)
}

func (w *Web) saveOffsite(rw http.ResponseWriter, r *http.Request, s *session) {
	msg := "Gespeichert."
	err := func() error {
		if r.PostFormValue("off") != "" {
			msg = "Der zweite Speicherort ist abgeschaltet."
			return w.store.SetSetting("offsite", w.store.Seal(""))
		}
		o := proto.Offsite{Host: strings.TrimSpace(r.PostFormValue("host")), User: strings.TrimSpace(r.PostFormValue("user")),
			Password: r.PostFormValue("password"), Dir: strings.TrimSpace(r.PostFormValue("dir"))}
		o.Port, _ = strconv.Atoi(r.PostFormValue("port"))
		old := w.offsite()
		if o.Password == "" && old != nil && old.Host == o.Host && old.User == o.User {
			o.Password = old.Password
		}
		if o.Host == "" || strings.ContainsAny(o.Host, "/ @") || o.Port < 1 || o.Port > 65535 || o.User == "" || o.Password == "" {
			return errors.New("Adresse, Port, Benutzer und Passwort werden gebraucht.")
		}
		id, _ := strconv.ParseInt(r.PostFormValue("slave"), 10, 64)
		sl, err := w.store.Slave(id)
		if err != nil {
			return errors.New("Bitte einen Slave für den Test wählen.")
		}
		// The fingerprint is shown once and accepted by saving a second time.
		accepted := strings.TrimSpace(r.PostFormValue("hostkey"))
		probe := o
		probe.HostKey = accepted
		var res proto.Offsite
		if err := slaveCall(sl, 40*time.Second, "POST", "/v1/offsite/test", probe, &res); err != nil {
			return err
		}
		if accepted == "" {
			return fmt.Errorf("Der Speicherort meldet sich mit dem Schlüssel %s. Trage ihn unten bei „Schlüssel“ ein, wenn er stimmt, und speichere noch einmal.", res.HostKey)
		}
		o.HostKey = accepted
		b, _ := json.Marshal(o)
		msg = "Gespeichert. Die Verbindung wurde geprüft."
		return w.store.SetSetting("offsite", w.store.Seal(string(b)))
	}()
	if err == nil {
		w.store.Audit(s.who(), "Zweiten Backup-Speicherort geändert")
	}
	w.redirect(rw, r, s, "/admin/extras", msg, err)
}
