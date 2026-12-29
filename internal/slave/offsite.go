package slave

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

var errHostKey = errors.New("Der Schlüssel des zweiten Speicherorts passt nicht zum gespeicherten")

// dialOffsite connects by SFTP. The server is recognised by its host key. An
// empty fingerprint is only used to learn it, without sending the password.
func dialOffsite(o proto.Offsite) (*ssh.Client, *sftp.Client, string, error) {
	seen := ""
	cfg := &ssh.ClientConfig{
		User: o.User,
		Auth: []ssh.AuthMethod{ssh.Password(o.Password)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = ssh.FingerprintSHA256(key)
			if o.HostKey == "" || o.HostKey != seen {
				return errHostKey
			}
			return nil
		},
		Timeout: 15 * time.Second,
	}
	conn, err := ssh.Dial("tcp", net.JoinHostPort(o.Host, strconv.Itoa(o.Port)), cfg)
	if err != nil {
		if o.HostKey != "" && seen != "" && seen != o.HostKey {
			return nil, nil, seen, errHostKey
		}
		return nil, nil, seen, fmt.Errorf("zweiter Speicherort: %w", err)
	}
	c, err := sftp.NewClient(conn)
	if err != nil {
		conn.Close()
		return nil, nil, seen, fmt.Errorf("zweiter Speicherort: %w", err)
	}
	return conn, c, seen, nil
}

// copyOffsite uploads a backup to <dir>/<server ID>/.
func copyOffsite(o proto.Offsite, id int64, file string, keep int, progress func(int)) error {
	conn, c, _, err := dialOffsite(o)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer c.Close()
	dir := path.Join(o.Dir, strconv.FormatInt(id, 10))
	if dir == "" {
		dir = "."
	}
	if err := c.MkdirAll(dir); err != nil {
		return err
	}
	src, err := os.Open(file)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	name := path.Join(dir, filepath.Base(file))
	dst, err := c.Create(name + ".part")
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, io.TeeReader(src, &counter{total: st.Size(), report: progress}))
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := c.PosixRename(name+".part", name); err != nil {
		if err := c.Rename(name+".part", name); err != nil {
			return err
		}
	}
	if keep > 0 && strings.HasSuffix(name, scheduled+".tar.gz") {
		entries, err := c.ReadDir(dir)
		if err != nil {
			return err
		}
		var autos []string
		for _, e := range entries {
			if m := backupName.FindStringSubmatch(e.Name()); m != nil && m[3] == scheduled {
				autos = append(autos, e.Name())
			}
		}
		slices.Sort(autos)
		for _, old := range autos[:max(0, len(autos)-keep)] {
			_ = c.Remove(path.Join(dir, old))
		}
	}
	return nil
}

// copyLater uploads after the server is running again.
func (a *Agent) copyLater(j *job, id int64, file string, req proto.BackupRequest) {
	if req.Offsite == nil {
		return
	}
	j.after = func() error {
		err := copyOffsite(*req.Offsite, id, file, req.Keep, func(p int) { a.report(j, fmt.Sprintf("Backup wird kopiert (%d %%)", p), p) })
		if err != nil {
			return fmt.Errorf("Das Backup ist erstellt, die Kopie ist aber fehlgeschlagen: %w", err)
		}
		return nil
	}
}

// testOffsite checks the access. Without a fingerprint it only reports the one
// of the server, so that the administrator can accept it.
func (a *Agent) testOffsite(w http.ResponseWriter, r *http.Request) {
	var o proto.Offsite
	if !decode(w, r, &o) {
		return
	}
	conn, c, seen, err := dialOffsite(o)
	if o.HostKey == "" && seen != "" {
		reply(w, proto.Offsite{HostKey: seen})
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	defer conn.Close()
	defer c.Close()
	if err := c.MkdirAll(path.Join(".", o.Dir)); err != nil {
		fail(w, http.StatusBadGateway, "Im Zielordner kann nicht geschrieben werden: "+err.Error())
		return
	}
	reply(w, proto.Offsite{HostKey: seen})
}

// offsiteBackups lists the copies of a server in the second place.
func (a *Agent) offsiteBackups(w http.ResponseWriter, r *http.Request, id int64) {
	var o proto.Offsite
	if !decode(w, r, &o) {
		return
	}
	conn, c, _, err := dialOffsite(o)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	defer conn.Close()
	defer c.Close()
	out := []proto.Backup{}
	entries, err := c.ReadDir(path.Join(o.Dir, strconv.FormatInt(id, 10)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusBadGateway, "zweiter Speicherort: "+err.Error())
		return
	}
	for _, e := range entries {
		if m := backupName.FindStringSubmatch(e.Name()); m != nil && m[1] == strconv.FormatInt(id, 10) && e.Mode().IsRegular() {
			out = append(out, listed(e.Name(), e.Size(), e.ModTime()))
		}
	}
	slices.SortFunc(out, func(x, y proto.Backup) int { return strings.Compare(y.Name, x.Name) })
	reply(w, out)
}

// fetchBackup brings a copy back to the other backups. The server may run
// meanwhile, restoring is a step of its own.
func (a *Agent) fetchBackup(w http.ResponseWriter, r *http.Request, id int64) {
	var o proto.Offsite
	if !decode(w, r, &o) {
		return
	}
	name := r.PathValue("name")
	m := backupName.FindStringSubmatch(name)
	if m == nil || m[1] != strconv.FormatInt(id, 10) {
		fail(w, http.StatusNotFound, "unbekanntes Backup")
		return
	}
	to := name
	if m[3] != "" { // otherwise the next schedule would remove it again
		to = m[1] + "_" + m[2] + brought + ".tar.gz"
	}
	to = filepath.Join(a.backupDir(id), to)
	if _, err := os.Lstat(to); err == nil {
		fail(w, http.StatusConflict, "Dieses Backup gibt es hier schon")
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Backup wird zurückgeholt", false, func(j *job) error {
		err := copyBack(o, path.Join(o.Dir, m[1], name), to, func(p int) { a.report(j, "Backup wird zurückgeholt", p) })
		if err != nil {
			return fmt.Errorf("Das Backup ließ sich nicht zurückholen: %w", err)
		}
		return nil
	}))
}

func copyBack(o proto.Offsite, from, to string, progress func(int)) error {
	conn, c, _, err := dialOffsite(o)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer c.Close()
	src, err := c.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
		return err
	}
	if err := checkSpace(filepath.Dir(to), st.Size()+sftpReserve); err != nil {
		return err
	}
	part := to + ".part"
	defer os.Remove(part) // gone after the rename
	dst, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = src.WriteTo(io.MultiWriter(dst, &counter{total: st.Size(), report: progress}))
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if _, err = verify(part); err != nil {
			err = fmt.Errorf("die Kopie ist beschädigt: %w", err)
		}
	}
	if err != nil {
		return err
	}
	return os.Rename(part, to)
}
