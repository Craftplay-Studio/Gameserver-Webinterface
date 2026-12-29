package slave

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// --- console ---

func (a *Agent) command(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.Console
	if !decode(w, r, &req) {
		return
	}
	if req.Line == "" || len(req.Line) > 500 || strings.ContainsAny(req.Line, "\r\n\x00") {
		fail(w, http.StatusBadRequest, "ungültiger Befehl")
		return
	}
	if a.busy(id) || a.runner.State(id) != proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft nicht")
		return
	}
	if req.RCON == nil {
		if err := writeStdin(filepath.Join(a.logDir(id), "stdin"), req.Line); err != nil {
			fail(w, http.StatusConflict, err.Error())
			return
		}
		reply(w, proto.Log{})
		return
	}
	answer, err := rconCommand(*req.RCON, req.Line)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	a.remember(id, req.Line, clean(answer))
	reply(w, proto.Log{})
}

// remember keeps the last remote console exchanges of a server, so that they
// show up in the web console.
func (a *Agent) remember(id int64, line, answer string) {
	lines := []string{time.Now().Format("15:04:05") + " > " + line}
	if answer = strings.TrimRight(answer, "\n"); answer == "" {
		lines = append(lines, "(keine Antwort)")
	} else {
		lines = append(lines, strings.Split(answer, "\n")...)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	all := append(a.answers[id], lines...)
	a.answers[id] = all[max(0, len(all)-200):]
}

func (a *Agent) remembered(id int64) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.answers[id])
}

// --- backups ---

func (a *Agent) backups(w http.ResponseWriter, _ *http.Request, id int64) {
	reply(w, a.listBackups(id))
}

func (a *Agent) backup(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.BackupRequest
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	if _, err := os.Stat(a.serverDir(id)); err != nil {
		fail(w, http.StatusConflict, "Es gibt noch nichts zu sichern")
		return
	}
	// The server is stopped so that the saved game is complete.
	accepted(w, a.startJob(id, proto.StateBusy, "Backup wird erstellt", true, func(j *job) error {
		suffix := ""
		if req.Auto {
			suffix = scheduled
		}
		file, err := a.createBackup(id, suffix, req.Keep, func(p int) { a.report(j, "Backup wird erstellt", p) })
		if err == nil {
			a.copyLater(j, id, file, req)
		}
		return err
	}))
}

func (a *Agent) download(w http.ResponseWriter, r *http.Request, id int64) {
	p, err := a.backupPath(id, r.PathValue("name"))
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	http.ServeFile(w, r, p)
}

func (a *Agent) deleteBackup(w http.ResponseWriter, r *http.Request, id int64) {
	p, err := a.backupPath(id, r.PathValue("name"))
	if err == nil {
		err = os.Remove(p)
	}
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Agent) restoreBackup(w http.ResponseWriter, r *http.Request, id int64) {
	p, err := a.backupPath(id, r.PathValue("name"))
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Backup wird wiederhergestellt", true, func(j *job) error {
		return a.restore(id, p, func(pct int) { a.report(j, "Backup wird wiederhergestellt", pct) })
	}))
}

// --- configuration files ---

var configExt = []string{".becl", ".cfg", ".con", ".conf", ".config", ".eco", ".ini", ".json", ".options", ".properties", ".scnf", ".sii", ".toml", ".txt", ".xml", ".yaml", ".yml", ".lua"}

// cleanPath accepts only relative paths to configuration files, so that the
// editor cannot be used to place programs.
func cleanPath(p string) (string, error) {
	c := path.Clean(p)
	if !filepath.IsLocal(c) || !slices.Contains(configExt, strings.ToLower(path.Ext(c))) && path.Base(c) != "Commands.dat" { // Unturned
		return "", errors.New("nur Konfigurationsdateien im Serverordner sind erlaubt")
	}
	return c, nil
}

// files lists configuration files, newest first.
func (a *Agent) files(w http.ResponseWriter, _ *http.Request, id int64) {
	type entry struct {
		path string
		at   time.Time
	}
	var found []entry
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		reply(w, []string{})
		return
	}
	defer root.Close()
	seen := 0
	_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > 50000 {
			return fs.SkipAll
		}
		if d.IsDir() {
			if n := d.Name(); n == "steamapps" || n == ".steam" || strings.HasPrefix(n, "@") || strings.Count(p, "/") > 6 {
				return fs.SkipDir
			}
			return nil
		}
		if _, err := cleanPath(p); err != nil || !d.Type().IsRegular() {
			return nil
		}
		if i, err := d.Info(); err == nil && i.Size() <= proto.MaxFileSize {
			found = append(found, entry{p, i.ModTime()})
		}
		return nil
	})
	// Files changed after the installation are the interesting ones.
	slices.SortFunc(found, func(x, y entry) int { return y.at.Compare(x.at) })
	out := []string{}
	for _, f := range found[:min(len(found), 300)] {
		out = append(out, f.path)
	}
	slices.Sort(out)
	reply(w, out)
}

func readConfig(dir, p string) (string, error) {
	p, err := cleanPath(p)
	if err != nil {
		return "", err
	}
	return readText(dir, p)
}

// readText reads any text file below dir.
func readText(dir, p string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > proto.MaxFileSize {
		return "", errors.New("die Datei ist zu groß oder keine normale Datei")
	}
	b := make([]byte, st.Size())
	n, _ := f.Read(b)
	if s, ok := fromUTF16(b[:n]); ok {
		return s, nil
	}
	if !utf8.Valid(b[:n]) {
		return "", errors.New("die Datei ist keine Textdatei in UTF-8")
	}
	return string(b[:n]), nil
}

const utf16Mark = "\xff\xfe"

// fromUTF16 reads what games with the Unreal Engine write as soon as a value
// has an umlaut.
func fromUTF16(b []byte) (string, bool) {
	b, ok := bytes.CutPrefix(b, []byte(utf16Mark))
	if !ok || len(b)%2 != 0 {
		return "", false
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u)), true
}

func toUTF16(s string) []byte {
	b := []byte(utf16Mark)
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// saveConfig replaces a file and keeps the previous version as .bak.
func saveConfig(dir, p, content string) error {
	p, err := cleanPath(p)
	if err != nil {
		return err
	}
	if len(content) > proto.MaxFileSize {
		return errors.New("die Datei ist zu groß")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(path.Dir(p), 0o750); err != nil {
		return err
	}
	data := []byte(content)
	if st, err := root.Lstat(p); err == nil && st.Mode().IsRegular() {
		if old, err := root.ReadFile(p); err == nil {
			_ = root.Remove(p + ".bak")
			_ = root.WriteFile(p+".bak", old, 0o640)
			if _, ok := fromUTF16(old); ok { // stays as the game wrote it
				data = toUTF16(content)
			}
		}
	}
	tmp := p + ".neu"
	_ = root.Remove(tmp)
	if err := root.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return root.Rename(tmp, p)
}

func writeInitFiles(dir string, files []proto.InitFile) error {
	for _, f := range files {
		if _, err := os.Lstat(filepath.Join(dir, f.Path)); err == nil {
			continue
		}
		content := f.Content
		if f.CopyFrom != "" {
			c, err := readConfig(dir, f.CopyFrom)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			content = c
		}
		if err := saveConfig(dir, f.Path, content); err != nil {
			return err
		}
	}
	return nil
}

func applySettings(dir string, set []proto.Setting) error {
	type file struct{ old, content string }
	files := map[string]*file{}
	var order []string
	for _, v := range set {
		f := files[v.Path]
		if f == nil {
			c, err := readConfig(dir, v.Path)
			if errors.Is(err, os.ErrNotExist) {
				if !v.Create || v.Remove {
					continue // the game writes the file at its first start
				}
				c, err = "", nil
			}
			if err != nil {
				return fmt.Errorf("%s: %w", v.Path, err)
			}
			f = &file{c, c}
			files[v.Path] = f
			order = append(order, v.Path)
		}
		if v.Default {
			if have, _ := settings.GetIn(v.Format, f.content, v.Section, v.Key); strings.TrimSpace(have) != "" {
				continue
			}
		}
		var err error
		if v.Remove {
			f.content, err = settings.Remove(v.Format, f.content, v.Section, v.Key)
		} else {
			f.content, err = settings.Set(v.Format, f.content, v.Section, v.Key, v.Value)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", v.Key, err)
		}
	}
	for _, p := range order { // nothing is written if one value is refused
		if files[p].content != files[p].old {
			if err := saveConfig(dir, p, files[p].content); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *Agent) readFile(w http.ResponseWriter, r *http.Request, id int64) {
	p := r.URL.Query().Get("path")
	if a.runner.State(id) == proto.StateStopped && !a.busy(id) {
		_ = a.applyPending(id) // the game has written its files by now
	}
	c, err := readConfig(a.serverDir(id), p)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, "Die Datei gibt es noch nicht")
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, proto.File{Path: p, Content: c})
}

func (a *Agent) writeFile(w http.ResponseWriter, r *http.Request, id int64) {
	var f proto.File
	if !decode(w, r, &f) {
		return
	}
	if a.busy(id) {
		fail(w, http.StatusConflict, errBusy.Error())
		return
	}
	if err := saveConfig(a.serverDir(id), f.Path, f.Content); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	a.dropPending(id, f.Path)
	w.WriteHeader(http.StatusNoContent)
}
