package slave

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestMergeListKeepsEntriesAddedByHand(t *testing.T) {
	got := mergeList("A=1\nMods=eigene;alt\nB=2\n", "Mods", []string{"neu"}, []string{"alt"})
	if got != "A=1\nMods=eigene;neu\nB=2\n" {
		t.Fatalf("%q", got)
	}
}

func put(t *testing.T, dir, name string, content []byte) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, content, 0o644)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func arkString(s string) []byte {
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(s)+1)), s+"\x00"...)
}

// arkCompress makes a .z file as the Workshop has it.
func arkCompress(data []byte, block int) []byte {
	var sizes, body []byte
	packed := 0
	for part := range slices.Chunk(data, block) {
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		_, _ = z.Write(part)
		z.Close()
		sizes = binary.LittleEndian.AppendUint64(sizes, uint64(b.Len()))
		sizes = binary.LittleEndian.AppendUint64(sizes, uint64(len(part)))
		body = append(body, b.Bytes()...)
		packed += b.Len()
	}
	out := []byte{0xC1, 0x83, 0x2A, 0x9E, 0, 0, 0, 0}
	for _, n := range []int{block, packed, len(data)} {
		out = binary.LittleEndian.AppendUint64(out, uint64(n))
	}
	return append(append(out, sizes...), body...)
}

func TestArkMod(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const content = "steamapps/workshop/content/346110/731604991"
	src := content + "/WindowsNoEditor/"
	data := bytes.Repeat([]byte("ARK mod data. "), 40000)
	info := append(arkString("StructuresPlusMod"), 1, 0, 0, 0)
	put(t, dir, src+"mod.info", append(info, arkString("StructuresPlus")...))
	put(t, dir, src+"modmeta.info", []byte("META"))
	put(t, dir, src+"Sub/a.uasset.z", arkCompress(data, 131072))
	put(t, dir, src+"Sub/a.uasset.z.uncompressed_size", []byte("1"))
	put(t, dir, content+"/LinuxNoEditor/mod.info", []byte("x"))
	put(t, dir, arkMods+"/731604991/old.uasset", []byte("x"))
	m := installedMod{Mod: proto.Mod{ID: 731604991}, Kind: proto.ModsArk}
	if err := placeMod(root, content, &m); err != nil {
		t.Fatal(err)
	}
	if read(t, dir, arkMods+"/731604991/Sub/a.uasset") != string(data) {
		t.Fatal("content differs")
	}
	for _, gone := range []string{"/731604991/old.uasset", "/731604991/Sub/a.uasset.z", "/731604991/Sub/a.uasset.z.uncompressed_size", "/731604991.neu"} {
		if _, err := os.Stat(filepath.Join(dir, arkMods+gone)); err == nil {
			t.Fatal(gone, "is still there")
		}
	}
	want := binary.LittleEndian.AppendUint32(nil, 731604991)
	want = append(want, 0, 0, 0, 0)
	want = append(want, arkString("StructuresPlusMod")...)
	want = append(want, arkString("../../../ShooterGame/Content/Mods/731604991")...)
	want = append(want, 1, 0, 0, 0)
	want = append(want, arkString("StructuresPlus")...)
	want = append(want, "\x33\xff\x22\xff\x02\x00\x00\x00\x01META"...)
	if read(t, dir, arkMods+"/731604991.mod") != string(want) {
		t.Fatal(".mod file differs")
	}

	// Damaged files are refused and leave the installed version alone.
	bad := arkCompress(data, 131072)
	put(t, dir, src+"mod.info", append(info, arkString("StructuresPlus")...))
	for _, b := range [][]byte{bad[:len(bad)-9], bad[:50], []byte("x"), append([]byte{0xC1, 0x83, 0x2A, 0x9E, 0, 0, 0, 0}, bytes.Repeat([]byte{255}, 64)...)} {
		put(t, dir, src+"b.uasset.z", b)
		if err := placeMod(root, content, &m); err == nil {
			t.Fatal("damaged file accepted")
		}
	}
	if read(t, dir, arkMods+"/731604991/Sub/a.uasset") != string(data) {
		t.Fatal("installed version changed")
	}
}

func modAgent(t *testing.T, kind, path string, ids ...uint64) (*Agent, string) {
	t.Helper()
	a := &Agent{cfg: Config{Home: t.TempDir(), State: t.TempDir()}}
	var mods []installedMod
	for _, id := range ids {
		mods = append(mods, installedMod{Mod: proto.Mod{ID: id}, Kind: kind, Path: path})
	}
	if err := errors.Join(os.MkdirAll(a.serverDir(1), 0o755), a.saveMods(1, mods)); err != nil {
		t.Fatal(err)
	}
	return a, a.serverDir(1)
}

func TestModArgs(t *testing.T) {
	a, dir := modAgent(t, proto.ModsArk, "", 20, 10)
	put(t, dir, arkSettings, []byte("[ServerSettings]\nActiveMods=5,10\n"))
	got := a.modArgs(1, []string{"Server", "TheIsland?listen?GameModIds=7?Port=1", "-log"})
	if want := "TheIsland?listen?Port=1?GameModIds=5,7,20,10"; got[1] != want {
		t.Fatal(got[1])
	}
	if err := a.listMods(1, []installedMod{{Mod: proto.Mod{ID: 5}, Kind: proto.ModsArk}}); err != nil {
		t.Fatal(err)
	}
	if s := read(t, dir, arkSettings); s != "[ServerSettings]\nActiveMods=10\n" {
		t.Fatalf("%q", s)
	}

	a, _ = modAgent(t, proto.ModsArg, "", 2, 3)
	if got := a.modArgs(1, []string{"s", `-mod=1,2`, "-log"}); strings.Join(got, " ") != "s -log -mod=1,2,3" {
		t.Fatal(got)
	}
	a, _ = modAgent(t, proto.ModsHurt, "", 2, 3)
	if got := a.modArgs(1, []string{"s", "-exec", "host 1;loadmod 3"}); got[2] != "host 1;loadmod 3;loadmod 2" {
		t.Fatal(got)
	}
	a, _ = modAgent(t, proto.ModsIDs, "x.txt", 2)
	if got := a.modArgs(1, []string{"s"}); strings.Join(got, " ") != "s -workshop +sv_workshop_enabled 1" {
		t.Fatal(got)
	}
}

// Every list keeps entries added by hand, is the same after writing it twice,
// and loses the mod 9 when that is removed.
func TestModLists(t *testing.T) {
	for _, c := range []struct{ kind, file, before, after string }{
		{proto.ModsIDs, "l.txt", "5\n9\n", "5\n1\n2\n"},
		{proto.ModsUnturned, "l.json", `{"Port":4294967296123,"File_IDs":[5,9]}`, "{\n  \"File_IDs\": [\n    5,\n    1,\n    2\n  ],\n  \"Port\": 4294967296123\n}\n"},
		{proto.ModsUnturned, "l.json", "", "{\n  \"File_IDs\": [\n    1,\n    2\n  ]\n}\n"},
		{proto.ModsGmod, "l.txt", "\"x\"\n{ \"1\" { \"wsid\" \"5\" } \"2\" { \"wsid\" \"9\" } }", "\"my_workshop_addons\"\n{\n\t\"1\"\n\t{\n\t\t\"wsid\" \"5\"\n\t}\n\t\"2\"\n\t{\n\t\t\"wsid\" \"1\"\n\t}\n\t\"3\"\n\t{\n\t\t\"wsid\" \"2\"\n\t}\n}\n"},
		{proto.ModsAvorion, "l.lua", "modLocation = \"\"\nmods = {\n\t{workshopid = \"9\"},\n\t{workshopid = \"5\"},\n\t{path = \"mods/eigene\"},\n}\nallowed = {\n\t{id = \"5\"},\n}\n",
			"modLocation = \"\"\nmods = {\n\t{workshopid = \"1\"},\n\t{workshopid = \"2\"},\n\t{workshopid = \"5\"},\n\t{path = \"mods/eigene\"},\n}\nallowed = {\n\t{id = \"5\"},\n}\n"},
		{proto.ModsKF2, "l.ini", "[IpDrv.TcpNetDriver]\r\nDownloadManagers=IpDrv.HTTPDownload\r\n[OnlineSubsystemSteamworks.KFWorkshopSteamworks]\r\nServerSubscribedWorkshopItems=5\r\nServerSubscribedWorkshopItems=9\r\n",
			"[IpDrv.TcpNetDriver]\r\nDownloadManagers=OnlineSubsystemSteamworks.SteamWorkshopDownload\r\nDownloadManagers=IpDrv.HTTPDownload\r\n[OnlineSubsystemSteamworks.KFWorkshopSteamworks]\r\nServerSubscribedWorkshopItems=5\r\nServerSubscribedWorkshopItems=1\r\nServerSubscribedWorkshopItems=2\r\n"},
		{proto.ModsDST, "l.lua", "return {\n  [\"workshop-9\"]={ configuration_options={ a={1} }, enabled=true },\n  [\"workshop-2\"]={ configuration_options={ b=\"x\" }, enabled=true }\n}\n",
			"return {\n\t[\"workshop-1\"] = { enabled = true, configuration_options = {} },\n  [\"workshop-2\"]={ configuration_options={ b=\"x\" }, enabled=true }\n}\n"},
		{proto.ModsBaro, baroConfig, "<config>\n  <contentpackages>\n    <corepackage path=\"Content/x.xml\" />\n    <regularpackages>\n      <package path=\"LocalMods/9/filelist.xml\" />\n      <package path=\"LocalMods/eigene/filelist.xml\" />\n    </regularpackages>\n  </contentpackages>\n</config>\n",
			"<config>\n  <contentpackages>\n    <corepackage path=\"Content/x.xml\" />\n    <regularpackages>\n      <package path=\"LocalMods/eigene/filelist.xml\" />\n      <package path=\"LocalMods/1/filelist.xml\" />\n      <package path=\"LocalMods/2/filelist.xml\" />\n    </regularpackages>\n  </contentpackages>\n</config>\n"},
	} {
		a, dir := modAgent(t, c.kind, c.file, 1, 2)
		if c.before != "" {
			put(t, dir, c.file, []byte(c.before))
		}
		for range 2 {
			if err := a.listMods(1, []installedMod{{Mod: proto.Mod{ID: 9}, Kind: c.kind, Path: c.file}}); err != nil {
				t.Fatal(c.kind, err)
			}
			if got := read(t, dir, c.file); got != c.after {
				t.Fatalf("%s:\n%q\n%q", c.kind, got, c.after)
			}
		}
	}
	a, dir := modAgent(t, proto.ModsDST, "o.lua", 1)
	put(t, dir, dstSetup, []byte("-- Hinweis\n\nServerModSetup(\"9\")\n"))
	if err := a.listMods(1, []installedMod{{Mod: proto.Mod{ID: 9}, Kind: proto.ModsDST, Path: "o.lua"}}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir, dstSetup); got != "-- Hinweis\n\nServerModSetup(\"1\")\n" {
		t.Fatalf("%q", got)
	}
}

func TestPlaceMod(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, c := range []struct{ kind, path, src, dst string }{
		{proto.ModsDir, "mods", "About/a.xml", "mods/7/About/a.xml"},
		{proto.ModsPlugin, "HD/Mods", "MyMap/m.uplugin", "HD/Mods/MyMap/m.uplugin"},
		{proto.ModsConan, "C/Mods", "Pippi.pak", "C/Mods/Pippi.pak"},
		{proto.ModsPak, "mods", "contents.pak", "mods/7-contents.pak"},
		{proto.ModsVPK, "l/addons", "123_legacy.bin", "l/addons/7.vpk"},
	} {
		put(t, dir, "c/"+c.kind+"/"+c.src, []byte("x"))
		m := installedMod{Mod: proto.Mod{ID: 7}, Kind: c.kind, Path: c.path}
		if err := placeMod(root, "c/"+c.kind, &m); err != nil {
			t.Fatal(c.kind, err)
		}
		if read(t, dir, c.dst) != "x" || len(m.Files) != 1 || !strings.HasPrefix(c.dst, m.Files[0]) {
			t.Fatal(c.kind, m.Files)
		}
	}
	put(t, dir, "c/leer/readme.txt", []byte("x"))
	if err := placeMod(root, "c/leer", &installedMod{Kind: proto.ModsPak, Path: "mods"}); err == nil {
		t.Fatal("item without mod files accepted")
	}
}

func TestDefaultSettingKeepsAValue(t *testing.T) {
	dir := t.TempDir()
	set := []proto.Setting{{Path: "a.ini", Format: "ini", Section: "S", Key: "Name", Value: "neu", Create: true, Default: true}}
	for _, c := range [][2]string{{"", "[S]\nName=neu\n"}, {"[S]\nName=\n", "[S]\nName=neu\n"}, {"[S]\nName=alt\n", "[S]\nName=alt\n"}} {
		if c[0] != "" {
			put(t, dir, "a.ini", []byte(c[0]))
		}
		if err := applySettings(dir, set); err != nil {
			t.Fatal(err)
		}
		if got := read(t, dir, "a.ini"); got != c[1] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
}
