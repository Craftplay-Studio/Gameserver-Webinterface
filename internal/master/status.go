package master

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// statusConfig is the public page: which servers it shows, and where players
// find them if that is not the address of the slave.
type statusConfig struct {
	On      bool             `json:"on"`
	Title   string           `json:"title"`
	Servers map[int64]string `json:"servers"`
}

const statusTitle = "Unsere Server"

func (w *Web) statusConfig() statusConfig {
	var c statusConfig
	_ = json.Unmarshal(w.store.Setting("status"), &c)
	return c
}

// publicServer is everything a visitor without an account learns.
type publicServer struct {
	ID      int64          `json:"id"`
	Name    string         `json:"-"`
	Game    games.Template `json:"-"`
	Address string         `json:"-"`
	Online  bool           `json:"online"`
	Players string         `json:"players"`
	Full    int            `json:"full"`
	count   int
}

type publicView struct {
	Title   string         `json:"-"`
	Line    string         `json:"line"`
	Servers []publicServer `json:"servers"`
}

func (w *Web) publicView() (publicView, error) {
	c := w.statusConfig()
	d := publicView{Title: cmp.Or(c.Title, statusTitle), Servers: []publicServer{}}
	rows, _, _, err := w.rowsWith(&session{area: areaAdmin}, 0, func([]Slave) (map[int64]proto.ServerStatus, map[int64]bool, error) {
		return w.liveStatuses(10 * time.Second)
	})
	if err != nil {
		return d, err
	}
	players := 0
	for _, v := range rows {
		address, ok := c.Servers[v.ID]
		if !ok {
			continue
		}
		l := liveOf(v)
		x := publicServer{ID: v.ID, Name: v.Name, Game: v.Game, Address: cmp.Or(address, v.Address()), Online: v.Running(), Players: "Gerade offline", Full: l.Full}
		if x.Online {
			x.Players = l.Count + " Spieler"
			players += l.Players
		}
		d.Servers = append(d.Servers, x)
	}
	switch players {
	case 0:
		d.Line = "Gerade ist niemand online"
	case 1:
		d.Line = "1 Spieler ist gerade online"
	default:
		d.Line = fmt.Sprintf("%d Spieler sind gerade online", players)
	}
	return d, nil
}

func (w *Web) statusPage(rw http.ResponseWriter, r *http.Request) {
	if !w.statusConfig().On {
		http.NotFound(rw, r)
		return
	}
	d, err := w.publicView()
	if err != nil {
		fatal(rw, err)
		return
	}
	w.render(rw, nil, "status", page{Title: d.Title, Area: areaUser, Wide: true, D: d})
}

func (w *Web) statusLive(rw http.ResponseWriter, r *http.Request) {
	if !w.statusConfig().On {
		http.NotFound(rw, r)
		return
	}
	d, err := w.publicView()
	if err != nil {
		http.Error(rw, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(rw).Encode(d)
}

// --- for the administrator ---

type statusRow struct {
	serverRow
	Shown bool
	Own   string // address given by the administrator
}

func (w *Web) statusForm(rw http.ResponseWriter, _ *http.Request, s *session) {
	rows, _, _, err := w.rowsWith(s, 0, func([]Slave) (map[int64]proto.ServerStatus, map[int64]bool, error) { return nil, nil, nil })
	if err != nil {
		fatal(rw, err)
		return
	}
	c := w.statusConfig()
	var list []statusRow
	for _, v := range rows {
		own, shown := c.Servers[v.ID]
		list = append(list, statusRow{v, shown, own})
	}
	w.render(rw, s, "statusform", page{Title: "Statusseite", Active: "status",
		D: map[string]any{"C": c, "Rows": list, "Address": w.publicURL + "/status", "Default": statusTitle}})
}

func (w *Web) saveStatus(rw http.ResponseWriter, r *http.Request, s *session) {
	err := func() error {
		if err := r.ParseForm(); err != nil {
			return errors.New("Die Eingabe ist zu groß.")
		}
		c := statusConfig{On: r.PostFormValue("on") != "", Title: strings.TrimSpace(r.PostFormValue("title")), Servers: map[int64]string{}}
		if len([]rune(c.Title)) > 60 {
			return errors.New("Die Überschrift darf höchstens 60 Zeichen lang sein.")
		}
		servers, err := w.store.Servers()
		if err != nil {
			return err
		}
		for _, v := range servers {
			id := strconv.FormatInt(v.ID, 10)
			if !slices.Contains(r.PostForm["show"], id) {
				continue
			}
			address := strings.TrimSpace(r.PostFormValue("address" + id))
			if len(address) > 120 || strings.ContainsAny(address, "\r\n\t") {
				return errors.New("Eine Adresse darf höchstens 120 Zeichen lang sein.")
			}
			c.Servers[v.ID] = address
		}
		text, _ := json.Marshal(c)
		return w.store.SetSetting("status", text)
	}()
	if err == nil {
		w.store.Audit(s.who(), "Statusseite geändert")
	}
	w.redirect(rw, r, s, "/admin/status", "Gespeichert.", err)
}

// publicGame says whether visitors may see the picture of a game.
func (w *Web) publicGame(id string) bool {
	c := w.statusConfig()
	if !c.On {
		return false
	}
	servers, err := w.store.Servers()
	return err == nil && slices.ContainsFunc(servers, func(v Server) bool {
		_, ok := c.Servers[v.ID]
		return ok && v.Game == id
	})
}
