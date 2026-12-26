package master

import (
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
)

func TestClusterStore(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	owner, err := store.CreateUser("chef", "a@example.de", "correct-horse-1", RoleAdmin, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("INSERT INTO slaves(id,name,host,port,key,max_ram) VALUES(1,'A','h',1,x'00',1),(2,'B','h',1,x'00',1)"); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, v := range []Server{{SlaveID: 1, Game: "ark"}, {SlaveID: 1, Game: "ark"}, {SlaveID: 2, Game: "ark"}, {SlaveID: 1, Game: "valheim"}} {
		v.OwnerID, v.Name = owner, "x"
		id, err := store.CreateServer(v)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	first, _ := store.Server(ids[0])
	if err := store.CreateCluster("Archen", first); err != nil {
		t.Fatal(err)
	}
	all, err := store.Clusters()
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	c := all[0].ID
	if err := store.SetCluster(ids[1], c); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids[2:] { // another slave, another game
		if store.SetCluster(id, c) == nil {
			t.Error(id, "may join")
		}
	}
	if store.SetCluster(ids[0], 99) == nil {
		t.Error("joined a cluster that does not exist")
	}
	w := &Web{store: store}
	g, _ := games.ByID("ark")
	for _, id := range ids[:2] {
		v, _ := store.Server(id)
		if got := w.startRequest(serverRow{Server: v, Game: g}).Cluster; got == "" || got != all[0].Key {
			t.Errorf("%d starts with %q", id, got)
		}
	}
	if store.DeleteCluster(c) == nil {
		t.Error("deleted with members")
	}
	for _, id := range ids[:2] {
		if err := store.SetCluster(id, 0); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := store.Server(ids[0]); v.ClusterKey != "" {
		t.Error("still in the cluster")
	}
	if err := store.DeleteCluster(c); err != nil {
		t.Fatal(err)
	}
}
