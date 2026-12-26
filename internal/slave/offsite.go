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
			if m := backupName.FindStringSubmatch(e.Name()); m != nil && m[2] == scheduled {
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
