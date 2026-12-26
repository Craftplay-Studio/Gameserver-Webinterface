package games

import "github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"

type workshop struct {
	kind string
	app  int    // the game in the Workshop, not the server
	path string // list file or folder
	note string
}

// workshops are the games whose servers take mods from the Steam Workshop. The
// folders follow LinuxGSM (MIT license).
var workshops = map[string]workshop{
	"zomboid": {proto.ModsZomboid, 108600, zedCfg, ""},
	"dayz":    {proto.ModsFolder, 221100, "", "Der Startbefehl muss den Platzhalter {MODS} enthalten, wie in der Vorlage."},
	"arma3":   {proto.ModsFolder, 107410, "", "Der Startbefehl muss den Platzhalter {MODS} enthalten, wie in der Vorlage."},
	"ark": {proto.ModsArk, 346110, "",
		"Große Mods und Karten brauchen einige Minuten. Für eine Karte aus dem Workshop trägst du ihren internen Namen vorn im Startbefehl ein, er steht nach der Installation in der Liste. Mods, die in den Einstellungen unter ActiveMods stehen, werden weiter geladen."},
	"ce":      {proto.ModsConan, 440900, "ConanSandbox/Mods", "Spieler brauchen dieselben Mods in derselben Version und Reihenfolge."},
	"squad":   {proto.ModsDir, 393380, "SquadGame/Plugins/Mods", "Karten und Modi einer Mod trägst du im Config-Editor in die Kartenrotation ein."},
	"squad44": {proto.ModsDir, 736220, "PostScriptum/Plugins/Mods", "Karten einer Mod trägst du im Config-Editor in die Kartenrotation ein."},
	"ohd":     {proto.ModsPlugin, 736590, "HarshDoorstop/Mods", "Karten einer Mod trägst du im Startbefehl oder in der Kartenrotation ein."},
	"st":      {proto.ModsDir, 544550, "mods", "Mods, die BepInEx oder StationeersLaunchPad brauchen, laufen nur, wenn du diese selbst im Serverordner einrichtest."},
	"bt":      {proto.ModsBaro, 602960, "LocalMods", "Spieler laden die Mods beim Beitreten vom Server."},
	"sb":      {proto.ModsPak, 211820, "mods", ""},
	"l4d2":    {proto.ModsVPK, 550, "left4dead2/addons", "Spieler brauchen eigene Karten auch bei sich."},
	"hw":      {proto.ModsHurt, 393420, "", "Die Mods werden über loadmod im Startbefehl geladen."},

	"gmod": {proto.ModsGmod, 4000, "garrysmod/cfg/srcds_workshop_ids.txt",
		"Spieler laden die Addons beim Beitreten aus dem Workshop. Eine Sammlung aus den Einstellungen gilt zusätzlich."},
	"dst": {proto.ModsDST, 322330, ".klei/DoNotStarveTogether/Cluster_1/Master/modoverrides.lua",
		"Optionen einer Mod stellst du im Config-Editor in modoverrides.lua ein, sie bleiben erhalten."},
	"unt": {proto.ModsUnturned, 304930, "Servers/server/WorkshopDownloadConfig.json", "Für eine Karte aus dem Workshop trägst du ihren Namen in den Einstellungen unter „Karte“ ein."},
	"kf2": {proto.ModsKF2, 232090, "KFGame/Config/LinuxServer-KFEngine.ini", "Der Server muss vorher einmal gelaufen sein."},
	"av":  {proto.ModsAvorion, 445220, "galaxy/server/modconfig.lua", ""},
	"sm":  {proto.ModsArg, 2646460, "", ""},
	"ins": {proto.ModsIDs, 222880, "insurgency/subscribed_file_ids.txt", ""},
	"doi": {proto.ModsIDs, 447820, "doi/subscribed_file_ids.txt", ""},
}

// ModsBySlave says whether the slave loads the mods, and not the server itself.
func (t Template) ModsBySlave() bool { return proto.ModsBySlave(t.Mods) }

func addWorkshops() {
	for i := range Templates {
		t := &Templates[i]
		if w, ok := workshops[t.ID]; ok {
			t.Mods, t.WorkshopApp, t.ModsPath, t.ModsNote = w.kind, w.app, w.path, w.note
		}
	}
}
