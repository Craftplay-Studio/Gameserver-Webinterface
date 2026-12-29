package master

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

const backupTime = "2006-01-02_150405"

// backupDate is the part of the name that tells backups of a server apart.
var backupDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}_\d{6}`)

type offsiteView struct {
	On   bool // there is a second place
	Open bool // its list was asked for
	List []offsiteBackup
}

type offsiteBackup struct {
	proto.Backup
	Here bool
}

// offsiteList asks for the copies in the second place, which can take a while.
func (w *Web) offsiteList(v serverRow, here []proto.Backup) ([]offsiteBackup, error) {
	var l []proto.Backup
	if err := slaveCall(v.Slave, 40*time.Second, "POST", apiPath(v)+"/offsite", w.offsite(), &l); err != nil {
		return nil, needsSlave(v.Slave, "0.24.0", err)
	}
	have := map[string]bool{}
	for _, b := range here {
		have[backupDate.FindString(b.Name)] = true
	}
	out := make([]offsiteBackup, len(l))
	for i, b := range l {
		out[i] = offsiteBackup{b, have[backupDate.FindString(b.Name)]}
	}
	return out, nil
}

func (w *Web) fetchOffsite(v serverRow, name string) error {
	o := w.offsite()
	if o == nil {
		return errors.New("Es ist kein zweiter Speicherort eingerichtet.")
	}
	err := slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/offsite/"+url.PathEscape(name), o, nil)
	return needsSlave(v.Slave, "0.24.0", err)
}

// needsSlave explains an error by a slave that is too old for the request.
func needsSlave(sl Slave, version string, err error) error {
	var i proto.Info
	if err != nil && slaveCall(sl, 4*time.Second, "GET", "/v1/info", nil, &i) == nil && len(release.Parse(i.Version)) > 0 && release.Newer(version, i.Version) {
		return fmt.Errorf("Der Slave %s braucht dafür erst ein Update auf %s.", sl.Name, version)
	}
	return err
}

// uploadBackup passes an archive through to the slave, which checks it. It can
// contain programs, so it needs the same right as the file manager.
func (w *Web) uploadBackup(rw http.ResponseWriter, r *http.Request, s *session) {
	v, ok := w.access(rw, r, s)
	if !ok {
		return
	}
	if !v.Perm.Backups || !v.Perm.Manager {
		http.Error(rw, "Dafür fehlt das Recht.", http.StatusForbidden)
		return
	}
	back := fmt.Sprintf("/server/%d?tab=backups", v.ID)
	if s.area == areaAdmin {
		back = "/admin" + back
	}
	_ = http.NewResponseController(rw).SetReadDeadline(time.Time{}) // large files take longer
	name := ""
	err := func() error {
		if w.moves.active(v.ID) {
			return errMoving
		}
		var here []proto.Backup
		if err := slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/backups", nil, &here); err != nil {
			return err
		}
		parts, err := r.MultipartReader()
		if err != nil {
			return errors.New("Bitte eine Datei wählen.")
		}
		for {
			part, err := parts.NextPart()
			if errors.Is(err, io.EOF) {
				return errors.New("Bitte eine Datei wählen.")
			}
			if err != nil {
				return errors.New("Das Hochladen wurde abgebrochen oder war zu groß.")
			}
			if part.FileName() == "" {
				continue
			}
			// The date of a downloaded backup stays visible, if it is free.
			t, err := time.Parse(backupTime, backupDate.FindString(part.FileName()))
			if err != nil {
				t = time.Now()
			}
			for {
				name = fmt.Sprintf("%d_%s_upload.tar.gz", v.ID, t.Format(backupTime))
				if !slices.ContainsFunc(here, func(b proto.Backup) bool { return b.Name == name }) {
					break
				}
				t = t.Add(time.Second)
			}
			resp, err := open(r.Context(), v.Slave, "PUT", apiPath(v)+"/backups/"+name+"/content?new=1", rawBody{part}, nil)
			if err != nil {
				return needsSlave(v.Slave, "0.24.0", err)
			}
			return resp.Body.Close()
		}
	}()
	if err == nil {
		w.store.Audit(s.who(), fmt.Sprintf("Server %d: Backup %s hochgeladen", v.ID, name))
	}
	w.redirect(rw, r, s, back, "Das Backup ist hochgeladen und geprüft. Du kannst es jetzt wiederherstellen.", err)
}
