package slave

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The file manager. A game server controls the content of its folder, so every
// access goes through os.Root, which refuses anything that leads outside.

func localPath(p string) (string, error) {
	if p == "" {
		return ".", nil
	}
	c := path.Clean(p)
	if !filepath.IsLocal(c) || strings.ContainsRune(c, 0) {
		return "", errors.New("ungültiger Pfad")
	}
	return c, nil
}

func (a *Agent) inServer(w http.ResponseWriter, id int64, p string) (*os.Root, string, bool) {
	c, err := localPath(p)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return nil, "", false
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		fail(w, http.StatusNotFound, "Der Serverordner fehlt")
		return nil, "", false
	}
	return root, c, true
}

func (a *Agent) listDir(w http.ResponseWriter, r *http.Request, id int64) {
	root, p, ok := a.inServer(w, id, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		fail(w, http.StatusNotFound, "Den Ordner gibt es nicht")
		return
	}
	defer f.Close()
	entries, err := f.ReadDir(2000)
	if err != nil && !errors.Is(err, io.EOF) {
		fail(w, http.StatusBadRequest, "Das ist kein Ordner")
		return
	}
	out := []proto.Entry{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, proto.Entry{Name: e.Name(), Dir: e.IsDir(), Link: info.Mode()&os.ModeSymlink != 0,
			Size: info.Size(), Time: info.ModTime().Unix()})
	}
	slices.SortFunc(out, func(x, y proto.Entry) int {
		if x.Dir != y.Dir {
			if x.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	reply(w, out)
}

func (a *Agent) fileAction(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.FileAction
	if !decode(w, r, &req) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	switch req.Action {
	case "unpack":
		a.unpackFile(w, id, req)
		return
	case "fetch":
		a.fetchFile(w, id, req)
		return
	}
	root, p, ok := a.inServer(w, id, req.Path)
	if !ok {
		return
	}
	defer root.Close()
	var err error
	switch {
	case p == ".":
		err = errors.New("der Serverordner selbst bleibt")
	case req.Action == "mkdir":
		err = root.MkdirAll(p, 0o750)
	case req.Action == "delete":
		err = root.RemoveAll(p)
	case req.Action == "rename":
		var to string
		if to, err = localPath(req.To); err == nil && to != "." {
			if _, serr := root.Lstat(to); serr == nil {
				err = errors.New("das Ziel gibt es schon")
			} else {
				err = root.Rename(p, to)
			}
		}
	default:
		err = errors.New("unbekannte Aktion")
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) getContent(w http.ResponseWriter, r *http.Request, id int64) {
	root, p, ok := a.inServer(w, id, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		fail(w, http.StatusNotFound, "Die Datei gibt es nicht")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		fail(w, http.StatusBadRequest, "Das ist keine Datei")
		return
	}
	http.ServeContent(w, r, path.Base(p), st.ModTime(), f)
}

// putContent stores an upload. It becomes visible only when it is complete.
func (a *Agent) putContent(w http.ResponseWriter, r *http.Request, id int64) {
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	root, p, ok := a.inServer(w, id, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	defer root.Close()
	if p == "." {
		fail(w, http.StatusBadRequest, "Dateiname fehlt")
		return
	}
	err := func() error {
		if err := checkSpace(a.serverDir(id), max(r.ContentLength, 0)); err != nil {
			return err
		}
		mode := os.FileMode(0o640)
		if st, err := root.Lstat(p); err == nil {
			if !st.Mode().IsRegular() {
				return errors.New("an dieser Stelle liegt ein Ordner oder Verweis")
			}
			mode = st.Mode().Perm() // a replaced program stays executable
		}
		if path.Dir(p) == proto.TrackWeb { // the first upload for a Trackmania server
			if err := root.MkdirAll(proto.TrackWeb, 0o750); err != nil {
				return err
			}
		}
		tmp := p + ".upload"
		_ = root.Remove(tmp)
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, r.Body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = root.Remove(tmp)
			return err
		}
		if source := r.URL.Query().Get("track"); source != "" { // a map for this game?
			if err := a.trackRules(id, source).check(root, tmp); err != nil {
				_ = root.Remove(tmp)
				return err
			}
		}
		return root.Rename(tmp, p)
	}()
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
