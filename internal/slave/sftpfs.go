package slave

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"

	"github.com/pkg/sftp"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// sftpFS is what one user sees: a folder for each of the servers, and in it the
// real files. Like the file manager it reaches them only through os.Root.
type sftpFS struct {
	a    *Agent
	user string
}

const (
	sftpReserve = 1 << 30  // free space that uploads leave
	sftpCheck   = 64 << 20 // bytes between two checks of the free space
)

var errTopLevel = errors.New("Hier liegen nur die Ordner deiner Server. Bitte zuerst einen öffnen.")

// folderID finds the server also after it got another name.
var folderID = regexp.MustCompile(`\((\d{1,18})\)$`)

func folderName(s proto.SFTPServer) string {
	name := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, s.Name))
	return fmt.Sprintf("%s (%d)", name, s.ID)
}

// at opens the folder of the server that p is in. rel is "" for the top level.
func (f *sftpFS) at(p string) (root *os.Root, rel string, id int64, err error) {
	p = strings.Trim(path.Clean("/"+p), "/")
	if p == "" {
		return nil, "", 0, nil
	}
	folder, rel, _ := strings.Cut(p, "/")
	m := folderID.FindStringSubmatch(folder)
	if m == nil {
		return nil, "", 0, os.ErrNotExist
	}
	id, _ = strconv.ParseInt(m[1], 10, 64)
	if !hasServer(&proto.SFTPUser{Servers: f.a.sftp.servers(f.user)}, id) {
		return nil, "", 0, os.ErrNotExist
	}
	if rel, err = localPath(rel); err != nil {
		return nil, "", 0, err
	}
	root, err = os.OpenRoot(f.a.serverDir(id))
	return root, rel, id, err
}

// inside is at for changes: below the folder of a server and only while no
// backup or installation works on it.
func (f *sftpFS) inside(p string) (*os.Root, string, int64, error) {
	root, rel, id, err := f.at(p)
	if err != nil {
		return nil, "", 0, err
	}
	if root == nil {
		return nil, "", 0, errTopLevel
	}
	if rel == "." {
		err = errors.New("Der Ordner des Servers selbst bleibt.")
	} else if f.a.busy(id) {
		err = errBusy
	}
	if err != nil {
		root.Close()
		return nil, "", 0, err
	}
	return root, rel, id, nil
}

func regular(f *os.File, err error) (*os.File, error) {
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("Das ist keine Datei.")
	}
	return f, nil
}

func (f *sftpFS) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	root, rel, _, err := f.at(r.Filepath)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errTopLevel
	}
	defer root.Close()
	return regular(root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0))
}

func (f *sftpFS) Filewrite(r *sftp.Request) (io.WriterAt, error) { return f.OpenFile(r) }

func (f *sftpFS) OpenFile(r *sftp.Request) (sftp.WriterAtReaderAt, error) {
	root, rel, id, err := f.inside(r.Filepath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := checkSpace(f.a.serverDir(id), sftpReserve); err != nil {
		return nil, err
	}
	p := r.Pflags()
	flags := os.O_WRONLY | syscall.O_NONBLOCK
	if p.Read {
		flags = os.O_RDWR | syscall.O_NONBLOCK
	}
	if p.Creat {
		flags |= os.O_CREATE
	}
	if p.Excl {
		flags |= os.O_EXCL
	}
	if p.Trunc {
		flags |= os.O_TRUNC
	}
	file, err := regular(root.OpenFile(rel, flags, 0o640))
	if err != nil {
		return nil, err
	}
	return &sftpUpload{File: file, a: f.a, id: id}, nil
}

// sftpUpload stops when the disk gets full or a backup begins.
type sftpUpload struct {
	*os.File
	a    *Agent
	id   int64
	left atomic.Int64
}

func (u *sftpUpload) WriteAt(b []byte, off int64) (int, error) {
	if u.a.busy(u.id) {
		return 0, errBusy
	}
	if u.left.Add(-int64(len(b))) < 0 {
		if err := checkSpace(u.a.serverDir(u.id), sftpReserve); err != nil {
			return 0, err
		}
		u.left.Store(sftpCheck)
	}
	return u.File.WriteAt(b, off)
}

func (f *sftpFS) Filecmd(r *sftp.Request) error {
	switch r.Method {
	case "Setstat", "Rename", "Rmdir", "Mkdir", "Remove":
	default: // no links, they are only good for leading outside
		return sftp.ErrSSHFxOpUnsupported
	}
	root, rel, id, err := f.inside(r.Filepath)
	if err != nil {
		return err
	}
	defer root.Close()
	switch r.Method {
	case "Mkdir":
		return root.Mkdir(rel, 0o750)
	case "Setstat":
		return setstat(root, rel, r)
	case "Rename":
		return f.rename(root, rel, id, r.Target, false)
	}
	st, err := root.Lstat(rel)
	if err != nil {
		return err
	}
	if st.IsDir() != (r.Method == "Rmdir") {
		return errors.New("Das ist kein Ordner oder keine Datei.")
	}
	return root.Remove(rel)
}

// PosixRename may replace the target.
func (f *sftpFS) PosixRename(r *sftp.Request) error {
	root, rel, id, err := f.inside(r.Filepath)
	if err != nil {
		return err
	}
	defer root.Close()
	return f.rename(root, rel, id, r.Target, true)
}

func (f *sftpFS) rename(root *os.Root, from string, id int64, target string, replace bool) error {
	other, to, toID, err := f.inside(target)
	if err != nil {
		return err
	}
	other.Close()
	if toID != id {
		return errors.New("Zwischen zwei Servern geht nur Herunterladen und wieder Hochladen.")
	}
	if _, err := root.Lstat(to); err == nil && !replace {
		return errors.New("Das Ziel gibt es schon.")
	}
	return root.Rename(from, to)
}

func setstat(root *os.Root, rel string, r *sftp.Request) error {
	set, v := r.AttrFlags(), r.Attributes()
	if set.Size {
		file, err := regular(root.OpenFile(rel, os.O_WRONLY|syscall.O_NONBLOCK, 0))
		if err != nil {
			return err
		}
		if err := errors.Join(file.Truncate(int64(v.Size)), file.Close()); err != nil {
			return err
		}
	}
	if set.Permissions {
		st, err := root.Stat(rel)
		if err != nil {
			return err
		}
		mode := v.FileMode().Perm() | 0o600 // the slave itself still has to read it
		if st.IsDir() {
			mode |= 0o700
		}
		if err := root.Chmod(rel, mode); err != nil {
			return err
		}
	}
	if set.Acmodtime {
		return root.Chtimes(rel, time.Unix(int64(v.Atime), 0), time.Unix(int64(v.Mtime), 0))
	}
	return nil
}

// --- listing ---

type infoList []os.FileInfo

func (l infoList) ListAt(out []os.FileInfo, off int64) (int, error) {
	if off >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[off:])
	if n < len(out) {
		return n, io.EOF
	}
	return n, nil
}

// folderInfo is a folder that does not exist on disk under this name.
type folderInfo struct {
	name string
	time time.Time
}

func (i folderInfo) Name() string       { return i.name }
func (folderInfo) Size() int64          { return 4096 }
func (folderInfo) Mode() fs.FileMode    { return fs.ModeDir | 0o750 }
func (i folderInfo) ModTime() time.Time { return i.time }
func (folderInfo) IsDir() bool          { return true }
func (folderInfo) Sys() any             { return nil }

func (f *sftpFS) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method == "Stat" {
		return f.stat(r.Filepath, (*os.Root).Stat)
	}
	if r.Method != "List" {
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	root, rel, _, err := f.at(r.Filepath)
	if err != nil {
		return nil, err
	}
	var out infoList
	if root == nil {
		for _, s := range f.a.sftp.servers(f.user) {
			if st, err := os.Stat(f.a.serverDir(s.ID)); err == nil {
				out = append(out, folderInfo{folderName(s), st.ModTime()})
			}
		}
		return out, nil
	}
	defer root.Close()
	dir, err := root.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			out = append(out, info)
		}
	}
	return out, nil
}

func (f *sftpFS) Lstat(r *sftp.Request) (sftp.ListerAt, error) {
	return f.stat(r.Filepath, (*os.Root).Lstat)
}

func (f *sftpFS) stat(p string, stat func(*os.Root, string) (os.FileInfo, error)) (sftp.ListerAt, error) {
	root, rel, _, err := f.at(p)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return infoList{folderInfo{"/", time.Now()}}, nil
	}
	defer root.Close()
	info, err := stat(root, rel)
	if err != nil {
		return nil, err
	}
	return infoList{info}, nil
}
