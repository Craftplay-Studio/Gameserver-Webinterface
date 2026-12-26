package master

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

func TestOptions(t *testing.T) {
	def := games.Field{Key: "x", Format: settings.Ini, Def: "False", Options: []string{"True|Ja", "False|Nein"}}
	o := options(def, "", false)
	if len(o) != 3 || o[0].Label != "Standard (Nein)" || !o[0].Selected {
		t.Fatalf("%+v", o)
	}
	if o = options(def, "true", true); o[0].Selected || !o[1].Selected {
		t.Fatalf("%+v", o)
	}
	if o = options(def, "auto", true); o[0].Label != "unverändert auto" || !o[0].Selected {
		t.Fatalf("%+v", o)
	}
	flag := games.Field{Key: "-x", Format: games.Flag, Options: []string{"1|Ja", "|Nein"}}
	if o = options(flag, "", false); len(o) != 2 || !o[1].Selected {
		t.Fatalf("%+v", o)
	}
}

func TestManagedKeys(t *testing.T) {
	for _, k := range []string{"Port", "QueryPort", "server-port", "query.port", "MaxPlayers", "max-players", "sv_maxclients", "RCONEnabled", "server-ip", "hostPort"} {
		if !managed.MatchString(k) {
			t.Error(k, "is shown")
		}
	}
	for _, k := range []string{"bEnableFastTeleport", "MaxPlayersInTeam", "Support", "Tip", "allowTeleport", "motd"} {
		if managed.MatchString(k) {
			t.Error(k, "is hidden")
		}
	}
}

// stage4 changes settings of the DayZ server from stage 2.
func stage4(t *testing.T, admin *browser, home, sid string) {
	t.Helper()
	const base = "/admin/server/1002"
	cfg := filepath.Join(home, "server", "1002", "serverDZ.cfg")
	if err := os.WriteFile(cfg, []byte("hostname = \"DayZ\";\nmaxPlayers = 60; // Slots\nspeedhackDetection = 1; // 1-10\ndisable3rdPerson=0;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, body := admin.get(base + "?tab=settings")
	want(t, body, "Dritte Person verbieten")
	want(t, body, "Weitere: serverDZ.cfg")
	want(t, body, `name="g0||speedhackDetection"`)
	if strings.Contains(body, `"g0||maxPlayers"`) || strings.Contains(body, `"g0||disable3rdPerson"`) {
		t.Fatal("managed or known value listed again")
	}
	dayz, _ := games.ByID("dayz")
	var third string
	for i, f := range dayz.Fields {
		if f.Key == "disable3rdPerson" {
			third = "f" + strconv.Itoa(i)
		}
	}
	_, _, body = admin.post(base+"/settings", "g0||speedhackDetection", "7", third, "1", "g0||maxPlayers", "999")
	want(t, body, "Gespeichert.")
	b, _ := os.ReadFile(cfg)
	want(t, string(b), "speedhackDetection = 7; // 1-10")
	want(t, string(b), "disable3rdPerson=1;")
	want(t, string(b), "maxPlayers = 60;")
	_, _, body = admin.post(base+"/settings", third, "")
	want(t, body, "Gespeichert.")
	if b, _ = os.ReadFile(cfg); strings.Contains(string(b), "disable3rdPerson") {
		t.Fatalf("not back to the default: %s", b)
	}

	// Minecraft asks for the terms of the publisher.
	create := []string{"game", "minecraft", "slave", sid, "ram", "1", "name", "MC", "owner", "1", "port_PORT", "42565", "slots", "10"}
	_, _, body = admin.post("/admin/servers", create...)
	want(t, body, "Lizenzbedingungen")
	_, _, body = admin.post("/admin/servers", append(create, "eula", "1", "version", "1.2/../x")...)
	want(t, body, "Version ist ungültig")
	for _, g := range games.Templates {
		code, _, body := admin.get("/admin/servers/new?game=" + g.ID)
		if code != 200 || !strings.Contains(body, "</html>") {
			t.Fatal(g.ID, code)
		}
	}
}
