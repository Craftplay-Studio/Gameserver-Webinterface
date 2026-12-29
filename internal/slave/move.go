package slave

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// A server moves to another slave through the master: it reads the folder here
// and writes it there. The new copy counts only after finishMove, and the
// master deletes the old one after that.

const moving = "Der Server zieht um"

func (a *Agent) arrival(id int64) string { return a.serverDir(id) + ".neu" }

// dropArrivals removes what is left of moves that were interrupted.
func (a *Agent) dropArrivals() {
	left, _ := filepath.Glob(filepath.Join(a.serverRoot(), "*.neu"))
	parts, _ := filepath.Glob(filepath.Join(a.cfg.Home, "backups", "*", "*.part"))
	for _, p := range append(left, parts...) {
		_ = os.RemoveAll(p)
	}
}

func (a *Agent) moveInfo(w http.ResponseWriter, _ *http.Request, id int64) {
	marker, err := os.ReadFile(a.marker(id))
	if err != nil {
		fail(w, http.StatusConflict, "Der Server ist noch nicht fertig installiert")
		return
	}
	mods, err := os.ReadFile(a.modsFile(id))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, proto.Move{Marker: string(marker), Mods: mods, Pending: a.pending(id), Size: dirSize(a.serverDir(id), skipWine)})
}

func (a *Agent) sendServer(w http.ResponseWriter, _ *http.Request, id int64) {
	j, done, err := a.occupy(id, moving)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	defer done()
	if a.runner.State(id) == proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft, bitte zuerst stoppen")
		return
	}
	dir := a.serverDir(id)
	w.Header().Set("Content-Type", "application/gzip")
	if err := pack(w, dir, dirSize(dir, skipWine), skipWine, func(p int) { a.report(j, moving, p) }); err != nil {
		log.Printf("Server %d: Umzug: %v", id, err)
		panic(http.ErrAbortHandler) // the other side must not take it for complete
	}
}

func (a *Agent) receiveServer(w http.ResponseWriter, r *http.Request, id int64) {
	j, done, err := a.occupy(id, moving)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	defer done()
	dir, tmp := a.serverDir(id), a.arrival(id)
	if _, err := os.Lstat(dir); err == nil {
		fail(w, http.StatusConflict, "Auf dem Ziel gibt es schon den Ordner "+dir+". Bitte prüfen und entfernen")
		return
	}
	size, _ := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	err = checkSpace(a.serverRoot(), size)
	if err == nil {
		err = os.RemoveAll(tmp)
	}
	if err == nil {
		a.report(j, moving, 0)
		if err = untar(r.Body, tmp); err == nil {
			_, err = io.Copy(io.Discard, r.Body) // fails if the sender gave up
		}
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
		fail(w, http.StatusBadRequest, "Übertragung fehlgeschlagen: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) finishMove(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.Move
	if !decode(w, r, &req) {
		return
	}
	j, done, err := a.occupy(id, moving)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	defer done()
	err = func() error {
		tmp := a.arrival(id)
		if _, err := os.Stat(tmp); err != nil {
			return errors.New("Der übertragene Ordner fehlt")
		}
		if got := dirSize(tmp, skipWine); got != req.Size {
			return fmt.Errorf("Es kamen %d statt %d Byte an", got, req.Size)
		}
		if req.Wine || req.Marker == proto.SourceGiants {
			build := wineProton
			if !req.Wine {
				build = wineStable
			}
			if err := a.ensureWine(build, func(msg string, p int) { a.report(j, msg, p) }); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(a.logDir(id), 0o700); err != nil {
			return err
		}
		err := a.setPending(id, req.Pending)
		if len(req.Mods) > 0 {
			err = errors.Join(err, os.WriteFile(a.modsFile(id), req.Mods, 0o600))
		}
		err = errors.Join(err, os.WriteFile(a.marker(id), []byte(req.Marker), 0o600))
		if err == nil {
			err = os.Rename(tmp, a.serverDir(id))
		}
		if err != nil {
			for _, f := range []string{a.pendingFile(id), a.modsFile(id), a.marker(id)} {
				_ = os.Remove(f)
			}
		}
		return err
	}()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) cancelMove(w http.ResponseWriter, _ *http.Request, id int64) {
	_, done, err := a.occupy(id, moving)
	if err == nil {
		defer done()
		err = os.RemoveAll(a.arrival(id))
	}
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// receiveBackup stores a backup that was made on another slave.
func (a *Agent) receiveBackup(w http.ResponseWriter, r *http.Request, id int64) {
	name := r.PathValue("name")
	if m := backupName.FindStringSubmatch(name); m == nil || m[1] != strconv.FormatInt(id, 10) {
		fail(w, http.StatusBadRequest, "unbekanntes Backup")
		return
	}
	err := func() error {
		dir := a.backupDir(id)
		chosen := r.URL.Query().Has("new") // by a person, not from another slave
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil && chosen {
			return errors.New("Dieses Backup gibt es hier schon")
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		if err := checkSpace(dir, max(r.ContentLength, 0)+sftpReserve); err != nil {
			return err
		}
		part := filepath.Join(dir, name+".part")
		f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer os.Remove(part) // gone after the rename
		_, err = io.Copy(&spaceWriter{w: f, dir: dir}, r.Body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			var c contents
			if c, err = verify(part); err != nil && chosen {
				err = errors.New("Die Datei ist kein vollständiges tar.gz-Archiv")
			} else if chosen {
				err = a.fits(id, c)
			}
		}
		if err != nil {
			return err
		}
		return os.Rename(part, filepath.Join(dir, name))
	}()
	if err != nil && r.URL.Query().Has("new") {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "Backup "+strings.TrimSuffix(name, ".tar.gz")+": "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// spaceWriter stops before the disk is full. The size of an upload is not
// known at the beginning.
type spaceWriter struct {
	w    io.Writer
	dir  string
	left int64 // until the next look
}

func (s *spaceWriter) Write(b []byte) (int, error) {
	if s.left -= int64(len(b)); s.left < 0 {
		if err := checkSpace(s.dir, sftpReserve); err != nil {
			return 0, err
		}
		s.left = 64 << 20
	}
	return s.w.Write(b)
}
