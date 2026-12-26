package master

import (
	"errors"
	"net/http"
	"net/url"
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

func foundMods(v serverRow) (mods []proto.FoundMod, err error) {
	q := url.Values{"kind": {v.Game.Mods}, "path": {v.Game.ModsPath}}
	err = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/mods/found?"+q.Encode(), nil, &mods)
	return mods, err
}

// importMods takes over mods that were uploaded with a server. Only those that
// the slave has found are accepted, in the order of the game.
func (w *Web) importMods(v serverRow, chosen []string, guard string) error {
	found, err := foundMods(v)
	if err != nil {
		return err
	}
	var ids []uint64
	titles := map[uint64]string{}
	for _, m := range found {
		if slices.Contains(chosen, strconv.FormatUint(m.ID, 10)) {
			ids = append(ids, m.ID)
			titles[m.ID] = m.Title
		}
	}
	if len(ids) == 0 || len(ids) > maxMods {
		return errors.New("Bitte 1 bis 200 Mods auswählen.")
	}
	req, err := w.modsRequest(v, ids, guard)
	if err != nil {
		return err
	}
	req.Keep = true
	for i := range req.Mods {
		if req.Mods[i].Title == "" {
			req.Mods[i].Title = titles[req.Mods[i].ID]
		}
	}
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/mods", req, nil)
}
