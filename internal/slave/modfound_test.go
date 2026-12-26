package slave

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestFoundArkMods(t *testing.T) {
	a, dir := modAgent(t, proto.ModsArk, "", 50)
	put(t, dir, arkSettings, toUTF16("[ServerSettings]\r\nServerPassword=Tür\r\nActiveMods=40,10, 50,20\r\n"))
	info := append(arkString("Alte Mod"), 1, 0, 0, 0)
	info = append(info, arkString("Karte")...)
	for _, id := range []string{"10", "30", "40"} {
		put(t, dir, arkMods+"/"+id+"/mod.info", info)
	}
	put(t, dir, arkMods+"/30/a.uasset.z", []byte("x")) // as in the Workshop
	put(t, dir, arkMods+"/40.mod", []byte("eigene"))
	put(t, dir, arkMods+"/111111111/x", []byte("x"))
	put(t, dir, arkMods+"/Ragnarok/x", []byte("x"))

	type want struct {
		id            uint64
		listed, files bool
	}
	var got []want
	for _, m := range a.foundMods(1, proto.ModsArk, "") {
		got = append(got, want{m.ID, m.Listed, m.Files})
	}
	if !slices.Equal(got, []want{{40, true, true}, {10, true, true}, {20, true, false}, {30, false, false}}) {
		t.Fatal(got)
	}
	if _, err := os.Stat(filepath.Join(dir, arkMods, "10.mod")); err == nil {
		t.Fatal("looking changes the files")
	}

	m := installedMod{Mod: proto.Mod{ID: 10, Updated: 5}, Kind: proto.ModsArk}
	if !a.keepMod(1, &m) || m.Title != "Alte Mod" || m.Updated != 0 || m.Maps[0] != "Karte" || len(m.Files) != 2 {
		t.Fatal(m)
	}
	if b := read(t, dir, arkMods+"/10.mod"); binary.LittleEndian.Uint32([]byte(b)) != 10 {
		t.Fatalf("%q", b)
	}
	m.ID = 40
	if !a.keepMod(1, &m) || read(t, dir, arkMods+"/40.mod") != "eigene" {
		t.Fatal("the .mod file was replaced")
	}
	m.ID = 30
	if a.keepMod(1, &m) || m.Files != nil {
		t.Fatal("packed files accepted")
	}

	// The game keeps its encoding when a mod is removed.
	if err := a.listMods(1, []installedMod{{Mod: proto.Mod{ID: 10}, Kind: proto.ModsArk}}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, arkSettings); got != string(toUTF16("[ServerSettings]\r\nServerPassword=Tür\r\nActiveMods=40,50,20\n")) {
		t.Fatalf("%q", got)
	}
}

func TestFoundModLists(t *testing.T) {
	for kind, c := range map[string]string{
		proto.ModsIDs:      "7\r\n8\n# 9\n",
		proto.ModsGmod:     "\"my_workshop_addons\"\n{\n\"1\"\n{\n\"wsid\" \"7\"\n}\n\"2\" { \"wsid\" \"8\" }\n}\n",
		proto.ModsKF2:      "[X]\nServerSubscribedWorkshopItems=7\r\nServerSubscribedWorkshopItems=8\r\n;ServerSubscribedWorkshopItems=9\n",
		proto.ModsAvorion:  "mods = {\n\t{workshopid = \"7\"},\n\t{workshopid = \"8\"},\n}\n",
		proto.ModsDST:      "return {\n [\"workshop-7\"] = { enabled = true },\n [\"workshop-8\"] = { enabled = true },\n -- [\"workshop-9\"] = {},\n}\n",
		proto.ModsUnturned: `{"File_IDs":[7,8],"Ignore_Children_File_IDs":[9]}`,
	} {
		a, dir := modAgent(t, kind, "list.txt")
		if got := a.foundMods(1, kind, "list.txt"); len(got) != 0 {
			t.Error(kind, "without a file", got)
		}
		put(t, dir, "list.txt", []byte(c))
		got := a.foundMods(1, kind, "list.txt")
		if len(got) != 2 || got[0].ID != 7 || got[1].ID != 8 || !got[0].Listed {
			t.Error(kind, got)
		}
	}
}
