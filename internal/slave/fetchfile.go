package slave

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// fetchFile loads a file from the internet into a folder of the server.
func (a *Agent) fetchFile(w http.ResponseWriter, id int64, req proto.FileAction) {
	u, err := url.Parse(req.To)
	if err != nil || u.Scheme != "https" && !allowPrivate || u.Host == "" || u.User != nil {
		fail(w, http.StatusBadRequest, "Bitte eine vollständige Adresse mit https:// angeben")
		return
	}
	root, dir, ok := a.inServer(w, id, req.Path)
	if !ok {
		return
	}
	defer root.Close()
	if st, err := root.Stat(dir); err != nil || !st.IsDir() {
		fail(w, http.StatusNotFound, "Den Ordner gibt es nicht")
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Datei wird geladen", false, func(j *job) error {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		return a.loadInto(ctx, id, u.String(), dir, func(name string, done, size int64) {
			msg, pct := fmt.Sprintf("%s wird geladen (%d MB)", name, done>>20), 0
			if size > 0 {
				msg, pct = name+" wird geladen", int(min(100, done*100/size))
			}
			a.report(j, msg, pct)
		})
	}))
}

func (a *Agent) loadInto(ctx context.Context, id int64, address, dir string, progress func(string, int64, int64)) error {
	resp, err := getWith(ctx, bigDownloads, address)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	name, err := downloadName(resp)
	if err != nil {
		return err
	}
	if t, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); t == "text/html" && !strings.HasPrefix(strings.ToLower(path.Ext(name)), ".htm") {
		return errors.New("Unter der Adresse liegt eine Webseite, keine Datei. Bitte die Adresse des Downloads selbst angeben")
	}
	if resp.ContentLength > proto.MaxInstaller {
		return errors.New("Die Datei ist zu groß")
	}
	if err := checkSpace(a.serverDir(id), max(resp.ContentLength, 0)+1<<30); err != nil {
		return err
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	p := path.Join(dir, name)
	if st, err := root.Lstat(p); err == nil && !st.Mode().IsRegular() {
		return errors.New("an dieser Stelle liegt ein Ordner oder Verweis")
	}
	tmp := p + ".upload"
	_ = root.Remove(tmp)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	var done int64
	n, err := io.Copy(f, io.LimitReader(io.TeeReader(resp.Body, tick(func(n int64) {
		done += n
		progress(name, done, resp.ContentLength)
	})), proto.MaxInstaller+1))
	if err == nil && n > proto.MaxInstaller {
		err = errors.New("Die Datei ist zu groß")
	}
	if err = errors.Join(err, f.Close()); err != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("%s wurde nicht vollständig geladen: %w", name, err)
	}
	return root.Rename(tmp, p)
}

// downloadName is the name the other side gives the file, or the end of the
// address.
func downloadName(resp *http.Response) (string, error) {
	name := ""
	if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		name = p["filename"]
	}
	if name == "" {
		name = path.Base(resp.Request.URL.Path)
	}
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	if !filepath.IsLocal(name) || name == "." || len(name) > 200 || strings.ContainsFunc(name, func(r rune) bool { return r < 32 }) {
		return "", errors.New("Die Adresse nennt keinen Dateinamen")
	}
	return name, nil
}
