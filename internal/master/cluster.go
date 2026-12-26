package master

import (
	"crypto/rand"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// Cluster connects servers of one game, so that players can travel between
// them. They share a folder and therefore are on the same slave.
type Cluster struct {
	ID      int64
	Name    string
	SlaveID int64
	Game    string
	Key     string // ID of the cluster in the game, unique worldwide
}

type clusterView struct {
	Cluster
	Members []serverRow
}

func (s *Store) Clusters() ([]Cluster, error) {
	rows, err := s.db.Query("SELECT id,name,slave_id,game,key FROM clusters ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cluster
	for rows.Next() {
		var c Cluster
		if err := rows.Scan(&c.ID, &c.Name, &c.SlaveID, &c.Game, &c.Key); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateCluster makes a cluster with this server as its first member.
func (s *Store) CreateCluster(name string, v Server) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT INTO clusters(name,slave_id,game,key) VALUES(?,?,?,?)", name, v.SlaveID, v.Game, strings.ToLower(rand.Text()))
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	if _, err := tx.Exec("UPDATE servers SET cluster_id=? WHERE id=?", id, v.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// SetCluster changes the cluster of a server, 0 = none. It must fit to it.
func (s *Store) SetCluster(serverID, clusterID int64) error {
	res, err := s.db.Exec(`UPDATE servers SET cluster_id=?1 WHERE id=?2 AND (?1=0 OR EXISTS(
		SELECT 1 FROM clusters c WHERE c.id=?1 AND c.slave_id=servers.slave_id AND c.game=servers.game))`, clusterID, serverID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Diesen Cluster gibt es auf dem Slave des Servers nicht.")
	}
	return nil
}

func (s *Store) DeleteCluster(id int64) error {
	res, err := s.db.Exec("DELETE FROM clusters WHERE id=? AND NOT EXISTS(SELECT 1 FROM servers WHERE cluster_id=clusters.id)", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Der Cluster hat noch Server. Nimm sie zuerst heraus.")
	}
	return nil
}

// clusters are the ones that this server can join.
func (w *Web) clusters(v serverRow) ([]clusterView, error) {
	all, err := w.store.Clusters()
	if err != nil {
		return nil, err
	}
	servers, err := w.store.Servers()
	if err != nil {
		return nil, err
	}
	var out []clusterView
	for _, c := range all {
		if c.SlaveID != v.SlaveID || c.Game != v.Server.Game {
			continue
		}
		view := clusterView{Cluster: c}
		for _, s := range servers {
			if s.ClusterID == c.ID {
				view.Members = append(view.Members, serverRow{Server: s})
			}
		}
		out = append(out, view)
	}
	return out, nil
}

func (w *Web) changeCluster(r *http.Request, v serverRow, action string) (string, error) {
	if !v.Game.Cluster {
		return "", errors.New("Für dieses Spiel gibt es hier keine Cluster.")
	}
	id, _ := strconv.ParseInt(r.PostFormValue("cluster"), 10, 64)
	switch action {
	case "cluster-new":
		name, err := panelName(r.PostFormValue("name"))
		if err != nil {
			return "", err
		}
		if all, err := w.clusters(v); err != nil {
			return "", err
		} else {
			for _, c := range all {
				if strings.EqualFold(c.Name, name) {
					return "", errors.New("Einen Cluster mit diesem Namen gibt es schon.")
				}
			}
		}
		return "Der Cluster ist angelegt. Er gilt ab dem nächsten Start des Servers.", w.store.CreateCluster(name, v.Server)
	case "cluster-delete":
		return "Der Cluster ist gelöscht.", w.store.DeleteCluster(id)
	}
	return "Gespeichert. Die Änderung gilt ab dem nächsten Start des Servers.", w.store.SetCluster(v.ID, id)
}
