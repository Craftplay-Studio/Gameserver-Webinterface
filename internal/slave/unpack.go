package slave

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

const maxArchiveFiles = 500_000

// unpackFile unpacks an uploaded archive in the folder of a server.
func (a *Agent) unpackFile(w http.ResponseWriter, id int64, req proto.FileAction) {
	if a.runner.State(id) == proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft. Bitte zum Entpacken zuerst stoppen")
		return
	}
	root, p, ok := a.inServer(w, id, req.Path)
	if !ok {
		return
	}
	defer root.Close()
	to, err := localPath(req.To)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if st, err := root.Stat(p); err != nil || !st.Mode().IsRegular() {
		fail(w, http.StatusBadRequest, "Das ist keine Datei")
		return
	}
	unpack := a.unpackZip
	switch name := strings.ToLower(p); {
	case strings.HasSuffix(name, ".zip"):
	case strings.HasSuffix(name, ".tar.gz"), strings.HasSuffix(name, ".tgz"):
		unpack = a.unpackTar
	default:
		fail(w, http.StatusBadRequest, "Nur ZIP und tar.gz lassen sich entpacken")
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Archiv wird entpackt", false, func(j *job) error {
		root, err := os.OpenRoot(a.serverDir(id))
		if err != nil {
			return err
		}
		defer root.Close()
		f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if err := unpack(id, root, f, st.Size(), to, func(pct int) { a.report(j, "Archiv wird entpackt", pct) }); err != nil {
			return fmt.Errorf("%s wurde nicht vollständig entpackt: %w", path.Base(p), err)
		}
		return nil
	}))
}

// archiveName turns the name of an entry into a path below the target. A ZIP
// made on an older Windows has its names in the DOS code page.
func archiveName(name string) (string, error) {
	if !utf8.ValidString(name) {
		umlauts := map[byte]rune{0x81: 'ü', 0x84: 'ä', 0x8e: 'Ä', 0x94: 'ö', 0x99: 'Ö', 0x9a: 'Ü', 0xe1: 'ß'}
		var b strings.Builder
		for _, c := range []byte(name) {
			if r, ok := umlauts[c]; ok {
				b.WriteRune(r)
			} else if c < 0x80 {
				b.WriteByte(c)
			} else {
				b.WriteByte('_')
			}
		}
		name = b.String()
	}
	c := path.Clean(strings.ReplaceAll(name, `\`, "/"))
	if !filepath.IsLocal(c) || strings.ContainsRune(c, 0) {
		return "", errors.New("das Archiv enthält einen unzulässigen Pfad: " + name)
	}
	return c, nil
}

// placeFile writes one file of an archive. A program stays executable.
func placeFile(root *os.Root, name string, mode os.FileMode, r io.Reader) error {
	if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NONBLOCK, mode&0o110|0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Close())
}

func (a *Agent) unpackZip(id int64, root *os.Root, f *os.File, size int64, to string, progress func(int)) error {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return errors.New("die Datei ist kein gültiges ZIP-Archiv")
	}
	var total uint64
	for _, x := range z.File {
		if x.UncompressedSize64 > 1<<50 {
			return errors.New("das Archiv ist zu groß")
		}
		if x.Flags&1 != 0 {
			return errors.New("das Archiv ist mit einem Passwort geschützt")
		}
		if _, err := archiveName(x.Name); err != nil {
			return err // before anything is written
		}
		total += x.UncompressedSize64
	}
	if len(z.File) > maxArchiveFiles || total > 1<<50 {
		return errors.New("das Archiv ist zu groß")
	}
	if err := checkSpace(a.serverDir(id), int64(total)); err != nil {
		return err
	}
	count := &counter{total: int64(total), report: progress}
	for _, x := range z.File {
		name, _ := archiveName(x.Name)
		name = path.Join(to, name)
		switch {
		case strings.HasSuffix(strings.ReplaceAll(x.Name, `\`, "/"), "/"):
			err = root.MkdirAll(name, 0o750)
		case x.Mode().IsRegular():
			var in io.ReadCloser
			if in, err = x.Open(); err == nil {
				// Not more than announced, the free space was checked for that.
				err = placeFile(root, name, x.Mode(), io.TeeReader(io.LimitReader(in, int64(x.UncompressedSize64)), count))
				in.Close()
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func (a *Agent) unpackTar(id int64, root *os.Root, f *os.File, size int64, to string, progress func(int)) error {
	each := func(progress func(int), do func(name string, h *tar.Header, r io.Reader) error) error {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		gz, err := gzip.NewReader(io.TeeReader(f, &counter{total: size, report: progress}))
		if err != nil {
			return errors.New("die Datei ist kein gültiges tar.gz-Archiv")
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return err
			}
			name, err := archiveName(h.Name)
			if err != nil {
				return err
			}
			if err := do(path.Join(to, name), h, tr); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	var total int64
	n := 0
	err := each(func(p int) { progress(p / 2) }, func(_ string, h *tar.Header, _ io.Reader) error {
		total += h.Size
		if n++; n > maxArchiveFiles {
			return errors.New("das Archiv ist zu groß")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := checkSpace(a.serverDir(id), total); err != nil {
		return err
	}
	return each(func(p int) { progress(50 + p/2) }, func(name string, h *tar.Header, r io.Reader) error {
		switch h.Typeflag {
		case tar.TypeDir:
			return root.MkdirAll(name, 0o750)
		case tar.TypeReg:
			return placeFile(root, name, os.FileMode(h.Mode), r)
		}
		return nil // links are left out
	})
}
