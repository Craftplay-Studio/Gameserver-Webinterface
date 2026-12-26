package master

import (
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Servers from before the names were separated keep the name players know.
func TestGameNameMigration(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.CreateUser("chef", "a@example.de", "correct-horse-1", RoleAdmin, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec("INSERT INTO slaves(id,name,host,port,key,max_ram) VALUES(1,'S','h',1,x'00',1)"); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][3]string{
		{"ark", "Arche", `./S "TheIsland?listen?SessionName={NAME}?Port={PORT}" -log`},
		{"asa", "Zweite", `./S "TheIsland_WP?listen?SessionName=Mein Server" -log`},
		{"valheim", "Midgard", `./v -name "{NAME}"`},
	} {
		if _, err := store.CreateServer(Server{SlaveID: 1, OwnerID: owner, Name: v[1], Game: v[0], Command: v[2]}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.db.Exec("ALTER TABLE servers DROP COLUMN game_name"); err != nil {
		t.Fatal(err)
	}
	store.Close()
	for range 2 { // the second start must not change anything
		if store, err = OpenStore(dir); err != nil {
			t.Fatal(err)
		}
		all, err := store.Servers()
		if err != nil || len(all) != 3 {
			t.Fatal(all, err)
		}
		for i, want := range [][2]string{
			{"Arche", `./S "TheIsland?listen?Port={PORT}" -log`},
			{"Mein Server", `./S "TheIsland_WP?listen" -log`},
			{"Midgard", `./v -name "{NAME}"`},
		} {
			if all[i].GameName != want[0] || all[i].Command != want[1] {
				t.Errorf("%q %q", all[i].GameName, all[i].Command)
			}
		}
		store.Close()
	}
}

func TestArkNameComesFromTheFile(t *testing.T) {
	for _, id := range []string{"ark", "asa"} {
		g, _ := games.ByID(id)
		if strings.Contains(g.Command, "SessionName") {
			t.Error(id, "has the name in its start command")
		}
		v := serverRow{Server: Server{ID: 1001, Name: "Panel", GameName: "ARK 1001", Command: g.Command}, Game: g}
		found := false
		for _, s := range (&Web{store: &Store{}}).startRequest(v).Set {
			found = found || s.Key == "SessionName" && s.Default && s.Value == "ARK 1001" && s.Section == "SessionSettings"
		}
		if !found {
			t.Error(id, "does not get a first name")
		}
	}
	squad, _ := games.ByID("squad")
	if !namesServer(squad, squad.Forms[0], settings.Item{Key: "ServerName"}) || namesServer(squad, squad.Forms[0], settings.Item{Key: "MaxPlayers"}) {
		t.Error("name of Squad servers not found")
	}
}
