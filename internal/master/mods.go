package master

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func installedMods(v serverRow) (mods []proto.Mod, err error) {
	err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/mods", nil, &mods)
	return mods, err
}

// modsToUpdate are the installed mods with a newer version in the Workshop.
func (w *Web) modsToUpdate(v serverRow, all bool) ([]uint64, error) {
	mods, err := installedMods(v)
	if err != nil {
		return nil, err
	}
	if len(mods) == 0 {
		return nil, errors.New("Es sind keine Mods installiert.")
	}
	var ids []uint64
	for _, m := range mods {
		ids = append(ids, m.ID)
	}
	if all {
		return ids, nil
	}
	current, err := w.workshop(ids)
	if err != nil {
		return nil, err
	}
	var old []uint64
	for _, m := range mods {
		if current[m.ID].Updated > m.Updated {
			old = append(old, m.ID)
		}
	}
	return old, nil
}

func (w *Web) loadMods(v serverRow, ids []uint64, guard string) error {
	req, err := w.modsRequest(v, ids, guard)
	if err != nil {
		return err
	}
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/mods", req, nil)
}

// changeMods removes one mod or sorts them by the numbers of the form.
func (w *Web) changeMods(r *http.Request, v serverRow, remove bool) error {
	req := proto.ModsRequest{Kind: v.Game.Mods, GameApp: v.Game.WorkshopApp, Path: v.Game.ModsPath}
	if remove {
		id, err := strconv.ParseUint(r.PostFormValue("mod"), 10, 64)
		if err != nil {
			return errors.New("Diese Mod gibt es nicht.")
		}
		req.Mods = []proto.Mod{{ID: id}}
	} else {
		mods, err := installedMods(v)
		if err != nil {
			return err
		}
		place := map[uint64]int{}
		for i, m := range mods {
			req.Order = append(req.Order, m.ID)
			n, err := strconv.Atoi(r.PostFormValue("place" + strconv.FormatUint(m.ID, 10)))
			if err != nil {
				n = i + 1
			}
			place[m.ID] = 2 * n
			if n < i+1 { // a mod that moves up goes before the one with this number
				place[m.ID]--
			} else if n > i+1 {
				place[m.ID]++
			}
		}
		slices.SortStableFunc(req.Order, func(a, b uint64) int { return place[a] - place[b] })
	}
	return slaveCall(v.Slave, time.Minute, "DELETE", apiPath(v)+"/mods", req, nil)
}
