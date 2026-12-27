package slave

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The public web server of a slave. Games load pictures, songs and mods from
// it, and every Trackmania server can have a page with its records. It starts
// by itself as soon as a server needs it.

const webFirst, webLast = 8090, 8189

// webTypes are the only files it gives out.
var webTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".dds": "image/vnd-ms.dds",
	".ogg": "audio/ogg", ".mux": "application/octet-stream", ".zip": "application/zip",
}

func (a *Agent) webFile() string { return filepath.Join(a.cfg.State, "web.json") }

// startWeb starts the web server if it does not run yet and returns its port.
// It keeps its port, so that addresses stay valid.
func (a *Agent) startWeb() (int, error) {
	a.webMu.Lock()
	defer a.webMu.Unlock()
	if a.webPort != 0 {
		return a.webPort, nil
	}
	var saved struct{ Port int }
	b, _ := os.ReadFile(a.webFile())
	_ = json.Unmarshal(b, &saved)
	l, err := net.Listen("tcp", ":"+strconv.Itoa(max(saved.Port, 1)))
	if saved.Port == 0 || err != nil {
		if saved.Port == 0 && err == nil {
			l.Close()
		}
		for port := webFirst; ; port++ {
			if port > webLast {
				return 0, fmt.Errorf("Für den Webserver ist kein Port zwischen %d und %d frei", webFirst, webLast)
			}
			if port == saved.Port {
				continue
			}
			if l, err = net.Listen("tcp", ":"+strconv.Itoa(port)); err == nil {
				break
			}
		}
	}
	port := l.Addr().(*net.TCPAddr).Port
	if port != saved.Port {
		saved.Port = port
		b, _ = json.Marshal(saved)
		if err := os.WriteFile(a.webFile(), b, 0o600); err != nil {
			l.Close()
			return 0, err
		}
	}
	a.webPort = port
	srv := &http.Server{Handler: a.webHandler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10}
	go func() { log.Printf("Webserver für Spieler: %v", srv.Serve(l)) }()
	log.Printf("Der Webserver für Spieler läuft auf Port %d", port)
	return port, nil
}

// ResumeWeb starts the web server again if it was in use before.
func (a *Agent) ResumeWeb() {
	if _, err := os.Stat(a.webFile()); err != nil {
		return
	}
	if _, err := a.startWeb(); err != nil {
		log.Print(err)
	}
}

func (a *Agent) webHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{id}/f/{name}", a.withID(a.webServe))
	m.HandleFunc("GET /{id}/go/{n}", a.withID(a.webLink))
	m.HandleFunc("GET /{id}/{$}", a.withID(a.webPage))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		m.ServeHTTP(w, r)
	})
}

func (a *Agent) webServe(w http.ResponseWriter, r *http.Request, id int64) {
	name := r.PathValue("name")
	kind := webTypes[strings.ToLower(path.Ext(name))]
	if kind == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := root.OpenFile(proto.TrackWeb+"/"+name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, name, st.ModTime(), f)
}

// webLink opens links that a game does not open itself, such as TeamSpeak.
func (a *Agent) webLink(w http.ResponseWriter, r *http.Request, id int64) {
	x, ok := a.loadExtras(id)
	n, err := strconv.Atoi(r.PathValue("n"))
	if !ok || err != nil || n < 0 || n >= len(x.Buttons) || x.Buttons[n].Link == "" {
		http.NotFound(w, r)
		return
	}
	// The scheme was checked when the button was saved, but the game server can
	// write to the file.
	if !trackLink(x.Buttons[n].Link) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Location", x.Buttons[n].Link)
	w.WriteHeader(http.StatusFound)
}

var webTemplate = template.Must(template.New("").Funcs(template.FuncMap{"lap": trackTime, "date": func(t int64) string {
	if t <= 0 {
		return ""
	}
	return time.Unix(t, 0).Format("02.01.2006")
}, "hours": func(s int) string { return fmt.Sprintf("%.1f h", float64(s)/3600) }}).Parse(`<!doctype html><html lang="de"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Name}}</title>
<style>body{margin:0;font:16px/1.5 system-ui,sans-serif;background:#0f1a24;color:#e6eef4}main{max-width:900px;margin:0 auto;padding:28px 18px}h1{margin:0 0 4px}h2{margin:32px 0 8px;font-size:19px}p{color:#9fb3c2;margin:0}a{color:#6fd3b0}table{width:100%;border-collapse:collapse;background:#172635;border-radius:10px;overflow:hidden}td,th{padding:9px 13px;text-align:left;border-top:1px solid #24384a}th{font-size:13px;color:#9fb3c2;border:0}.t{font-variant-numeric:tabular-nums}div{overflow-x:auto}</style>
<main><h1>{{.Name}}</h1><p>{{if .Online}}{{.Players}} Spieler online{{if .Map}}, Map {{.Map}}{{end}}{{else}}Der Server ist gerade offline.{{end}}</p>
{{with .R}}{{if .Records}}<h2>Rekorde auf {{$.RecordMap}}</h2><div><table><tr><th>Platz</th><th>Spieler</th><th>Zeit</th><th>Datum</th></tr>{{range .Records}}<tr><td>{{.Rank}}</td><td>{{.Name}}</td><td class="t">{{lap .Time}}</td><td>{{date .Date}}</td></tr>{{end}}</table></div>{{end}}
{{if .Maps}}<h2>Maps</h2><div><table><tr><th>Map</th><th>Bestzeit</th><th>Von</th><th>Rekorde</th></tr>{{range .Maps}}<tr><td>{{if .Records}}<a href="?map={{.ID}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</td><td class="t">{{lap .Best}}</td><td>{{.Holder}}</td><td>{{.Records}}</td></tr>{{end}}</table></div>{{end}}
{{if .Players}}<h2>Fleißigste Fahrer</h2><div><table><tr><th>Spieler</th><th>Rekorde</th><th>Erste Plätze</th><th>Spielzeit</th></tr>{{range .Players}}<tr><td>{{.Name}}</td><td>{{.Records}}</td><td>{{.Firsts}}</td><td>{{hours .Played}}</td></tr>{{end}}</table></div>{{end}}{{end}}</main></html>`))

// trackTime writes a time like the game, 1:02.345.
func trackTime(ms int) string {
	if ms <= 0 {
		return "–"
	}
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

func (a *Agent) webPage(w http.ResponseWriter, r *http.Request, id int64) {
	x, ok := a.loadExtras(id)
	if !ok || !x.Page {
		http.NotFound(w, r)
		return
	}
	d := struct {
		Name, Map, RecordMap string
		Online               bool
		Players              int
		R                    proto.TrackRecords
	}{Name: "Trackmania-Server"}
	if s := a.trackSession(id); s != nil {
		s.mu.Lock()
		d.Online, d.Players, d.Map = true, len(s.players), trackName(s.mapName)
		if s.server != "" {
			d.Name = trackName(s.server)
		}
		s.mu.Unlock()
		want, _ := strconv.ParseInt(r.URL.Query().Get("map"), 10, 64)
		d.R, _ = a.cachedRecords(id, want)
		for _, m := range d.R.Maps {
			if m.ID == d.R.Map {
				d.RecordMap = m.Name
			}
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = webTemplate.Execute(w, d)
}
