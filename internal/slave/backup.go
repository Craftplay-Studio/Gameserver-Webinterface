package slave

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

const (
	beforeUpdate = "_update"
	scheduled    = "_auto"
	keptUpdates  = 3 // automatic backups before updates that are kept
)

var backupName = regexp.MustCompile(`^(\d+)_\d{4}-\d{2}-\d{2}_\d{6}(_update|_auto)?\.tar\.gz$`)

func (a *Agent) backupDir(id int64) string {
	return filepath.Join(a.cfg.Home, "backups", strconv.FormatInt(id, 10))
}

// backupPath returns the file of a backup that belongs to the server.
func (a *Agent) backupPath(id int64, name string) (string, error) {
	m := backupName.FindStringSubmatch(name)
	if m == nil || m[1] != strconv.FormatInt(id, 10) {
		return "", errors.New("unbekanntes Backup")
	}
	p := filepath.Join(a.backupDir(id), name)
	if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
		return "", errors.New("unbekanntes Backup")
	}
	return p, nil
}

func (a *Agent) listBackups(id int64) []proto.Backup {
	out := []proto.Backup{}
	entries, _ := os.ReadDir(a.backupDir(id))
	for _, e := range entries {
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() && backupName.MatchString(e.Name()) {
			out = append(out, proto.Backup{Name: e.Name(), Size: i.Size(), Time: i.ModTime().Unix()})
		}
	}
	slices.SortFunc(out, func(x, y proto.Backup) int { return strings.Compare(y.Name, x.Name) })
	return out
}

// dirSize adds up all files except those that skip names.
func dirSize(dir string, skip func(string) bool) (n int64) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if rel, rerr := filepath.Rel(dir, p); rerr == nil && err == nil && skip(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

func checkSpace(dir string, need int64) error {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return err
	}
	if free := int64(st.Bavail) * st.Bsize; free < need {
		return fmt.Errorf("Zu wenig Speicherplatz: %d GB nötig, %d GB frei", need>>30+1, free>>30)
	}
	return nil
}

// createBackup packs the whole server folder and reads the archive once before
// it counts.
func (a *Agent) createBackup(id int64, suffix string, keep int, progress func(int)) (string, error) {
	dir := a.backupDir(id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	total := dirSize(a.serverDir(id), skipBackup)
	if err := checkSpace(dir, total); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%d_%s%s.tar.gz", id, time.Now().Format("2006-01-02_150405"), suffix)
	part := filepath.Join(dir, name+".part")
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer os.Remove(part) // gone after the rename
	err = pack(f, a.serverDir(id), total, skipBackup, progress)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = verify(part)
	}
	if err != nil {
		return "", fmt.Errorf("Backup fehlgeschlagen: %w", err)
	}
	if err := os.Rename(part, filepath.Join(dir, name)); err != nil {
		return "", err
	}
	if suffix != "" && keep > 0 { // manual backups are never removed
		n := 0
		for _, b := range a.listBackups(id) {
			if strings.HasSuffix(b.Name, suffix+".tar.gz") {
				if n++; n > keep {
					_ = os.Remove(filepath.Join(dir, b.Name))
				}
			}
		}
	}
	return filepath.Join(dir, name), nil
}

type counter struct {
	n, total int64
	report   func(int)
	last     int
}

func (c *counter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	if c.total > 0 {
		if pct := int(min(c.n*100/c.total, 100)); pct != c.last {
			c.last = pct
			c.report(pct)
		}
	}
	return len(p), nil
}

// pack writes dir as tar.gz. A game server controls the content of dir, so
// every access goes through os.Root and symlinks are stored, never followed.
func pack(w io.Writer, dir string, total int64, skip func(string) bool, progress func(int)) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	gz, err := gzip.NewWriterLevel(w, gzip.BestSpeed)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	count := &counter{total: total, report: progress}
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		if skip(p) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := root.Lstat(p)
		if err != nil {
			return err
		}
		link := ""
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			if link, err = root.Readlink(p); err != nil {
				return err
			}
		case !info.IsDir() && !info.Mode().IsRegular():
			return nil // sockets and pipes
		}
		h, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		h.Name = p
		if info.IsDir() {
			h.Name += "/"
		}
		h.Uname, h.Gname = "", ""
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		f, err := root.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.CopyN(io.MultiWriter(tw, count), f, h.Size)
		return err
	})
	return errors.Join(err, tw.Close(), gz.Close())
}

// verify reads an archive to the end, which also checks the gzip checksum.
func verify(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		if _, err := tr.Next(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
	}
	_, err = io.Copy(io.Discard, gz)
	return err
}

// restore replaces the server folder with a backup. The old folder is kept
// until the backup is unpacked completely.
func (a *Agent) restore(id int64, file string, progress func(int)) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	// The unpacked size is unknown, the compressed size is the lower bound.
	if err := checkSpace(a.serverRoot(), st.Size()); err != nil {
		return err
	}
	dir := a.serverDir(id)
	old := dir + ".alt"
	if err := os.RemoveAll(old); err != nil {
		return err
	}
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err = untar(io.TeeReader(f, &counter{total: st.Size(), report: progress}), dir)
	if err != nil {
		_ = os.RemoveAll(dir)
		return errors.Join(fmt.Errorf("Wiederherstellen fehlgeschlagen, der alte Stand bleibt: %w", err), os.Rename(old, dir))
	}
	for _, n := range giantsFolders { // not in the backup
		if _, err := os.Lstat(filepath.Join(dir, n)); errors.Is(err, os.ErrNotExist) {
			if err := os.Rename(filepath.Join(old, n), filepath.Join(dir, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return os.RemoveAll(old)
}

// recoverRestores puts folders back if the slave was stopped during a restore.
func (a *Agent) recoverRestores() {
	old, _ := filepath.Glob(filepath.Join(a.serverRoot(), "*.alt"))
	for _, o := range old {
		dir := strings.TrimSuffix(o, ".alt")
		_ = os.RemoveAll(dir) // half unpacked
		_ = os.Rename(o, dir)
	}
}
