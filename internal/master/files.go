package master

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

type entryView struct {
	proto.Entry
	Path string
}

var archiveExt = regexp.MustCompile(`(?i)\.(zip|tar\.gz|tgz)$`)

func (e entryView) Archive() bool { return !e.Dir && !e.Link && archiveExt.MatchString(e.Name) }

// BigFiles says whether the owner has to upload the whole game.
func (r serverRow) BigFiles() bool { return r.Game.Source == proto.SourceGiants }

func joinDir(dir, name string) string {
	return strings.TrimPrefix(path.Join("/", dir, name), "/")
}

func (w *Web) listFiles(v serverRow, dir string, d *serverData) error {
	d.Dir = joinDir(dir, "")
	if d.Dir != "" {
		d.Parent = joinDir(path.Dir(d.Dir), "")
	}
	if v.Status.State == stateUnknown {
		return nil
	}
	var entries []proto.Entry
	if err := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/dir?path="+url.QueryEscape(d.Dir), nil, &entries); err != nil {
		return err
	}
	for _, e := range entries {
		d.Entries = append(d.Entries, entryView{e, joinDir(d.Dir, e.Name)})
	}
	return nil
}

// plainName refuses a name that would lead somewhere else.
func plainName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." || len(n) > 200 || strings.ContainsAny(n, "/\\\x00") {
		return "", errors.New("Bitte einen Namen ohne Schrägstriche angeben.")
	}
	return n, nil
}

func (w *Web) fileAction(r *http.Request, v serverRow, dir string) error {
	req := proto.FileAction{Action: r.PostFormValue("do"), Path: r.PostFormValue("path")}
	switch req.Action {
	case "mkdir":
		name, err := plainName(r.PostFormValue("name"))
		if err != nil {
			return err
		}
		req.Path = joinDir(dir, name)
	case "rename":
		name, err := plainName(r.PostFormValue("name"))
		if err != nil {
			return err
		}
		req.To = joinDir(path.Dir(req.Path), name)
	case "fetch":
		req.Path, req.To = dir, strings.TrimSpace(r.PostFormValue("url"))
	case "unpack":
		req.To = dir
		if r.PostFormValue("folder") != "" {
			req.To = joinDir(dir, archiveExt.ReplaceAllString(path.Base(req.Path), ""))
		}
	case "delete":
		if r.PostFormValue("sure") == "" {
			return errors.New("Bitte zum Löschen das Häkchen setzen.")
		}
	}
	return slaveCall(v.Slave, 2*time.Minute, "POST", apiPath(v)+"/dir", req, nil)
}

func (w *Web) downloadFile(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Manager {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	p := r.URL.Query().Get("path")
	resp, err := open(r.Context(), v.Slave, "GET", apiPath(v)+"/content?path="+url.QueryEscape(p), nil, nil)
	if err != nil {
		http.Error(rw, err.Error(), http.StatusNotFound)
		return
	}
	defer resp.Body.Close()
	name := strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, path.Base(p))
	// Always a download: a game server must not put a page into this site.
	rw.Header().Set("Content-Type", "application/octet-stream")
	rw.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
	if x := resp.Header.Get("Content-Length"); x != "" {
		rw.Header().Set("Content-Length", x)
	}
	w.store.Audit(s.who(), fmt.Sprintf("Server %d: Datei %s heruntergeladen", v.ID, p))
	_, _ = io.Copy(rw, resp.Body)
}

// uploadFile passes files through to the slave without storing them here.
func (w *Web) uploadFile(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	// Maps of Trackmania have their own page, which needs other permissions.
	maps := r.URL.Query().Get("maps") != "" && v.Game.RCON == "trackmania"
	media := r.URL.Query().Get("web") != "" && v.Game.RCON == "trackmania"
	plugin := r.URL.Query().Get("plugin") != "" && v.Game.RCON == "trackmania"
	if (maps || media || plugin) && !v.Perm.Mods || !maps && !media && !plugin && !v.Perm.Manager {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	if w.moves.active(v.ID) {
		http.Error(rw, errMoving.Error(), http.StatusConflict)
		return
	}
	if !v.BigFiles() {
		r.Body = http.MaxBytesReader(rw, r.Body, proto.MaxUpload)
	}
	_ = http.NewResponseController(rw).SetReadDeadline(time.Time{}) // large files take longer
	dir := r.URL.Query().Get("dir")
	if maps {
		dir = proto.TrackMaps(v.Game.Source) + "/" + proto.TrackFolder
	}
	if media {
		dir = proto.TrackWeb
	}
	base := fmt.Sprintf("/server/%d", v.ID)
	if s.area == areaAdmin {
		base = "/admin" + base
	}
	count := 0
	var added, notes, refused []string
	err := func() error {
		parts, err := r.MultipartReader()
		if err != nil {
			return errors.New("Bitte eine Datei wählen.")
		}
		for {
			part, err := parts.NextPart()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return errors.New("Das Hochladen wurde abgebrochen oder war zu groß.")
			}
			if part.FileName() == "" {
				continue
			}
			name, err := plainName(part.FileName())
			if err != nil {
				return err
			}
			if maps { // one that does not fit must not stop the others
				err := errors.New("ist keine Map. Maps enden auf .Map.Gbx oder .Challenge.Gbx")
				if strings.EqualFold(path.Ext(name), ".gbx") {
					err = w.sendTrack(r.Context(), v, joinDir(dir, name), part)
				}
				if err != nil {
					refused = append(refused, name+": "+strings.TrimSuffix(err.Error(), "."))
					continue
				}
				added = append(added, proto.TrackFolder+"/"+name)
				count++
				w.store.Audit(s.who(), fmt.Sprintf("Server %d: Map %s hochgeladen", v.ID, name))
				continue
			}
			if media && !slices.Contains(proto.TrackMedia, strings.ToLower(path.Ext(name))) {
				return fmt.Errorf("%s passt nicht. Möglich sind Bilder (PNG, JPG, DDS), Musik (OGG, MUX) und Strecken-Mods (ZIP).", name)
			}
			if plugin {
				note, err := w.sendPlugin(r.Context(), v, name, part)
				if err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
				notes = append(notes, note)
				count++
				w.store.Audit(s.who(), fmt.Sprintf("Server %d: Plugin %s hochgeladen", v.ID, name))
				continue
			}
			if err := w.sendFile(r.Context(), v, joinDir(dir, name), part); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			count++
			w.store.Audit(s.who(), fmt.Sprintf("Server %d: Datei %s hochgeladen", v.ID, joinDir(dir, name)))
		}
	}()
	if err == nil && count == 0 && len(refused) == 0 {
		err = errors.New("Bitte eine Datei wählen.")
	}
	if maps {
		msg := ""
		if count > 0 { // also when a later file failed
			state, failed := w.track(v, proto.TrackAction{Action: "add", Files: added[:count]})
			if failed == nil {
				msg, failed = addedTracks(count+len(refused), append(refused, state.Skipped...))
			} else {
				failed = fmt.Errorf("Hochgeladen, aber nicht in der Liste: %w", failed)
			}
			err = cmp.Or(err, failed)
		} else if len(refused) > 0 {
			_, failed := addedTracks(len(refused), refused)
			err = cmp.Or(err, failed)
		}
		w.redirect(rw, r, s, base+"?tab=maps", msg, err)
		return
	}
	if plugin {
		w.redirect(rw, r, s, base+"?tab=controller", strings.Join(notes, " "), err)
		return
	}
	if media {
		w.redirect(rw, r, s, base+"?tab=extras", fmt.Sprintf("%d Datei(en) hochgeladen. Du kannst sie jetzt unten auswählen.", count), err)
		return
	}
	w.redirect(rw, r, s, base+"?tab=manager&dir="+url.QueryEscape(dir), fmt.Sprintf("%d Datei(en) hochgeladen.", count), err)
}

// sendTrack is sendFile for a map. The slave refuses one of another game.
func (w *Web) sendTrack(ctx context.Context, v serverRow, p string, data io.Reader) error {
	resp, err := open(ctx, v.Slave, "PUT", apiPath(v)+"/content?track="+url.QueryEscape(v.Game.Source)+"&path="+url.QueryEscape(p), rawBody{data}, nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (w *Web) sendFile(ctx context.Context, v serverRow, p string, data io.Reader) error {
	resp, err := open(ctx, v.Slave, "PUT", apiPath(v)+"/content?path="+url.QueryEscape(p), rawBody{data}, nil)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}
