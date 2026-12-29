package games

import (
	"embed"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// The templates in this file follow the start parameters of LinuxGSM. The files
// in configs are our own short sample configurations, with placeholders for the
// name and the passwords. source.cfg and goldsrc.cfg serve all games of these
// engines, extra holds what a single one of them needs on top.

//go:embed configs
var configFiles embed.FS

func sample(name string) string {
	b, err := configFiles.ReadFile("configs/" + name)
	if err != nil {
		panic(err) // embedded, covered by tests
	}
	return string(b)
}

func initial(path, name string) proto.InitFile {
	return proto.InitFile{Path: path, Content: sample(name)}
}

// engineCfg is the server.cfg of a Source or GoldSrc game.
func engineCfg(engine, id string) string {
	text := sample(engine + ".cfg")
	if more, err := configFiles.ReadFile("configs/extra/" + id + ".cfg"); err == nil {
		text += "\n" + string(more)
	}
	return text
}

func udp(name, label string, port int) PortDef { return PortDef{name, label + " (UDP)", "udp", port} }
func tcp(name, label string, port int) PortDef { return PortDef{name, label + " (TCP)", "tcp", port} }

func game(port int) PortDef  { return udp("PORT", "Spielport", port) }
func query(port int) PortDef { return udp("QUERYPORT", "Query-Port", port) }

func put(v, file, format, key string) PortSetting { return PortSetting{v, file, format, key} }
func slot(file, format, key string) *PortSetting  { return &PortSetting{"", file, format, key} }

const i386 = "sudo dpkg --add-architecture i386 && sudo apt update && sudo apt install "

func valveTemplate(id, name, color string, app, slots int) Template {
	return Template{
		ID: id, Name: name, Short: strings.ToUpper(id[:2]), Color: color, AppID: app,
		Ports:      []PortDef{{"PORT", "Spielport (UDP und TCP)", "udp", 27015}},
		DefaultRAM: 2048, Console: true, NeedsSecret: true, DefaultSlots: slots, Query: "PORT",
	}
}

// source is a Source engine server.
func source(id, name string, app int, dir, level string, slots int, change func(*Template)) Template {
	t := valveTemplate(id, name, "#a3661a", app, slots)
	cfg := dir + "/cfg/server.cfg"
	t.Command = "./srcds_run -game " + dir + " -console -norestart -strictportbind -port {PORT} +map " + level + " +servercfgfile server.cfg -maxplayers 16"
	t.SlotFlag, t.RCON = "-maxplayers", "source"
	t.Env = []string{"LD_LIBRARY_PATH={DIR}:{DIR}/bin"}
	t.Init = []proto.InitFile{{Path: cfg, Content: engineCfg("source", id)}}
	t.Files = []string{cfg}
	t.Forms = []Form{{File: cfg, Format: settings.Cfg}}
	t.Fields = append(sourceFields(cfg), sourceRules(cfg)...)
	if change != nil {
		change(&t)
	}
	return t
}

// goldsrc is a server of the first Half-Life engine. mod is what SteamCMD
// needs to install it, dir the folder of the game.
func goldsrc(id, name string, app int, mod, dir, level string, slots int, change func(*Template)) Template {
	t := valveTemplate(id, name, "#8a5a2a", app, slots)
	cfg := dir + "/server.cfg"
	t.AppMod = mod
	t.Command = "./hlds_run -game " + dir + " -strictportbind -norestart -port {PORT} +map " + level + " +servercfgfile server.cfg -maxplayers 16"
	t.SlotFlag, t.RCON = "-maxplayers", "source"
	t.Env = []string{"LD_LIBRARY_PATH={DIR}"}
	t.Init = []proto.InitFile{{Path: cfg, Content: engineCfg("goldsrc", id)}}
	t.Files = []string{cfg}
	t.Forms = []Form{{File: cfg, Format: settings.Cfg}}
	t.Fields = append(goldsrcFields(cfg), goldsrcRules(cfg)...)
	if change != nil {
		change(&t)
	}
	return t
}

// thirdParty marks mods whose files do not come from Steam.
func thirdParty(t *Template) {
	t.Note = "Über Steam kommt nur der Half-Life-Server. Die Dateien dieser Mod lädst du unter „Dateien“ in ihren Ordner hoch."
}

func account(t *Template) { t.Account = true }

func catalogTemplates() []Template {
	return append(append(valveGames(), unrealGames()...), otherGames()...)
}

func valveGames() []Template {
	run := func(program string) func(*Template) {
		return func(t *Template) { t.Command = strings.Replace(t.Command, "./srcds_run", program, 1) }
	}
	curl := i386 + "libcurl4-gnutls-dev:i386"
	return []Template{
		source("ahl2", "Action: Source", 985050, "ahl2", "act_airport", 20, account),
		source("bb2", "BrainBread 2", 475370, "brainbread2", "bba_barracks", 20, func(t *Template) { t.Packages = curl }),
		source("bmdm", "Black Mesa: Deathmatch", 346680, "bms", "dm_bounce", 16, nil),
		source("bs", "Blade Symphony", 228780, "berimbau", "duel_winter", 16, func(t *Template) {
			t.Account, t.Dir = true, "bin"
			t.Command = `./srcds_run.sh -game "{DIR}/berimbau" -strictportbind -port {PORT} +map duel_winter +servercfgfile server.cfg -maxplayers 16`
		}),
		source("cc", "Codename CURE", 383410, "cure", "cbe_bunker", 6, nil),
		source("csgo", "Counter-Strike: Global Offensive", 740, "csgo", "de_mirage", 16, func(t *Template) {
			t.Command = `./srcds_run -game csgo -console -usercon -norestart -strictportbind -port {PORT} -tickrate 64 +game_type 0 +game_mode 0 +mapgroup mg_active +map de_mirage +servercfgfile server.cfg -maxplayers_override 16`
			t.SlotFlag, t.DiskGB = "-maxplayers_override", 35
		}),
		source("css", "Counter-Strike: Source", 232330, "cstrike", "de_dust2", 16, nil),
		source("dab", "Double Action: Boogaloo", 317800, "dab", "da_rooftops", 10, func(t *Template) {
			t.Command = `./dabds.sh -strictportbind -port {PORT} +map da_rooftops +servercfgfile server.cfg -maxplayers 10`
		}),
		source("dods", "Day of Defeat: Source", 232290, "dod", "dod_anzio", 16, nil),
		source("doi", "Day of Infamy", 462310, "doi", `"bastogne stronghold"`, 32, nil),
		source("dys", "Dystopia", 17585, "dystopia", "dys_broadcast", 16, func(t *Template) {
			t.Packages, t.Dir = curl, "bin"
			t.Command = `./srcds_run.sh -game "{DIR}/dystopia" -strictportbind -port {PORT} +map dys_broadcast +servercfgfile server.cfg -maxplayers 16`
		}),
		source("em", "Empires Mod", 460040, "empires", "con_district402", 62, nil),
		source("fof", "Fistful of Frags", 295230, "fof", "fof_depot", 20, nil),
		source("hl2dm", "Half-Life 2: Deathmatch", 232370, "hl2mp", "dm_lockdown", 16, nil),
		source("hldms", "Half-Life Deathmatch: Source", 255470, "hl1mp", "crossfire", 16, nil),
		source("ins", "Insurgency", 237410, "insurgency", `"embassy_coop checkpoint"`, 32, nil),
		source("ios", "IOSoccer", 673990, "iosoccer", "8v8_vienna", 32, run("./srcds_run_64")),
		source("jbep3", "Jabroni Brawl: Episode 3", 869800, "jbep3", "crossfire", 24, run("./srcds_run.sh")),
		source("l4d", "Left 4 Dead", 222840, "left4dead", "l4d_hospital01_apartment", 8, nil),
		source("l4d2", "Left 4 Dead 2", 222860, "left4dead2", "c5m1_waterfront", 8, nil),
		source("mcv", "Military Conflict: Vietnam", 1136190, "vietnam", "mcv_siege", 32, run("./srcds_run_x64")),
		source("nd", "Nuclear Dawn", 111710, "nucleardawn", "hydro", 32, account),
		source("nmrih", "No More Room in Hell", 317670, "nmrih", "nmo_broadway", 8, nil),
		source("pvkii", "Pirates, Vikings & Knights II", 17575, "pvkii", "bt_island", 24, nil),
		source("sfc", "SourceForts Classic", 244310, "sfclassic", "sf_astrodome", 32, sdkMod),
		source("tf2c", "Team Fortress 2 Classified", 3557020, "tf2classified", "4koth_frigid", 16, func(t *Template) {
			t.Packages = curl
			t.Command = `./srcds.sh -game tf2classified -tf_path "{DIR}/tf" -strictportbind -port {PORT} +map 4koth_frigid +servercfgfile server.cfg -maxplayers 16`
			t.Note = "Braucht zusätzlich die Dateien des Team-Fortress-2-Servers. Ihr Pfad steht im Startbefehl hinter -tf_path."
		}),
		source("zmr", "Zombie Master: Reborn", 244310, "zombie_master_reborn", "zm_docksofthedead", 16, sdkMod),
		source("zps", "Zombie Panic! Source", 17505, "zps", "zps_deadend", 20, func(t *Template) { t.Packages = i386 + "libcurl4t64:i386" }),

		goldsrc("ahl", "Action Half-Life", 90, "cstrike", "action", "ahl_hydro", 16, thirdParty),
		goldsrc("bb", "BrainBread", 90, "cstrike", "brainbread", "bb_chp4_slaywatch", 16, thirdParty),
		goldsrc("bd", "Base Defense", 817300, "", "bdef", "pve_tomb", 3, nil),
		goldsrc("cs", "Counter-Strike 1.6", 90, "cstrike", "cstrike", "de_dust2", 16, nil),
		goldsrc("cscz", "Counter-Strike: Condition Zero", 90, "czero", "czero", "de_dust2", 16, nil),
		goldsrc("dmc", "Deathmatch Classic", 90, "dmc", "dmc", "dcdm5", 16, nil),
		goldsrc("dod", "Day of Defeat", 90, "dod", "dod", "dod_anzio", 16, nil),
		goldsrc("hldm", "Half-Life: Deathmatch", 90, "", "valve", "crossfire", 16, nil),
		goldsrc("ns", "Natural Selection", 90, "cstrike", "ns", "ns_hera", 16, thirdParty),
		goldsrc("opfor", "Half-Life: Opposing Force", 90, "gearbox", "gearbox", "op4_bootcamp", 16, nil),
		goldsrc("ricochet", "Ricochet", 90, "ricochet", "ricochet", "rc_arena", 16, nil),
		goldsrc("sven", "Sven Co-op", 276060, "", "svencoop", "svencoop1", 16, func(t *Template) {
			t.Command = strings.Replace(t.Command, "./hlds_run -game svencoop", "./svends_run", 1)
			t.Packages = i386 + "zlib1g:i386"
		}),
		goldsrc("tfc", "Team Fortress Classic", 90, "tfc", "tfc", "dustbowl", 16, nil),
		goldsrc("ts", "The Specialists", 90, "cstrike", "ts", "ts_neobaroque", 32, thirdParty),
		goldsrc("vs", "Vampire Slayer", 90, "cstrike", "vs", "vs_frost", 16, thirdParty),
	}
}

func sdkMod(t *Template) {
	t.Note = "Über Steam kommt nur der allgemeine Source-Server. Die Dateien dieser Mod lädst du unter „Dateien“ in ihren Ordner hoch."
}

// unreal is an Unreal Engine 4 or 5 server. The configuration lies in the
// project folder, the program in Binaries/Linux.
func unreal(id, name, project, program string, app, slots int, ports []PortDef, args string, change func(*Template)) Template {
	t := Template{
		ID: id, Name: name, Short: strings.ToUpper(id[:2]), Color: "#3f5f8a", AppID: app, Ports: ports,
		DefaultRAM: 8192, DefaultSlots: slots, NeedsSecret: true,
		Command: "./" + project + "/Binaries/Linux/" + program + " " + args,
		LogFile: project + "/Saved/Logs/" + project + ".log",
	}
	for _, p := range ports {
		if p.Var == "QUERYPORT" {
			t.Query = "QUERYPORT"
		}
	}
	change(&t)
	return t
}

func ueConfig(project, file string) string { return project + "/Saved/Config/LinuxServer/" + file }

// withConfig adds the settings file of an Unreal server.
func withConfig(t *Template, file, sampleName string) {
	t.Files = append(t.Files, file)
	t.Forms = append(t.Forms, Form{File: file, Format: settings.Ini})
	if sampleName != "" {
		t.Init = append(t.Init, initial(file, sampleName))
	}
}

func unrealGames() []Template {
	return []Template{
		unreal("ce", "Conan Exiles", "ConanSandbox", "ConanSandboxServer-Linux-Shipping", 443030, 40,
			[]PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 7777), query(27015)},
			`ConanSandbox -log -Port={PORT} -QueryPort={QUERYPORT} "-ServerName={NAME}" -MaxPlayers=40`, func(t *Template) {
				t.SlotFlag, t.DefaultRAM = "-MaxPlayers=", 12288
				withConfig(t, ueConfig("ConanSandbox", "ServerSettings.ini"), "")
				t.Note = "Alle Einstellungen erscheinen nach dem ersten Start."
			}),
		unreal("dodr", "Day of Dragons", "Dragons", "DragonsServer-Linux-Shipping", 1088320, 100,
			[]PortDef{game(7777), query(27015)},
			`-Port={PORT} -QueryPort={QUERYPORT} "-SteamServerName={NAME}" -log`, func(t *Template) {
				file := ueConfig("Dragons", "Game.ini")
				withConfig(t, file, "dodr.ini")
				t.SlotSetting = slot(file, settings.Ini, "iMaxPlayers")
			}),
		unreal("hcu", "HYPERCHARGE: Unboxed", "Unboxed", "UnboxedServer-Linux-Shipping", 1045940, 8,
			[]PortDef{game(7777), query(27015)},
			`"KidsBedroom?MaxPlayers=8" "-ServerName={NAME}" -Port={PORT} -QueryPort={QUERYPORT}`, func(t *Template) {
				t.SlotFlag = "?MaxPlayers="
				withConfig(t, ueConfig("Unboxed", "GameUserSettings.ini"), "")
			}),
		unreal("hz", "HumanitZ", "HumanitZServer", "HumanitZServer-Linux-Shipping", 2728330, 0,
			[]PortDef{udp("PORT", "Spielport, die zwei folgenden gehören dazu", 7777), query(27015)},
			`-log -port={PORT} -queryport={QUERYPORT} "-steamservername={NAME}"`, func(t *Template) {
				withConfig(t, "HumanitZServer/GameServerSettings.ini", "")
			}),
		unreal("inss", "Insurgency: Sandstorm", "Insurgency", "InsurgencyServer-Linux-Shipping", 581330, 28,
			[]PortDef{game(27102), query(27131), tcp("RCONPORT", "RCON-Port", 27016)},
			`"Oilfield?Scenario=Scenario_Refinery_Push_Security?MaxPlayers=28" -Port={PORT} -QueryPort={QUERYPORT} "-hostname={NAME}" -Rcon -RconPassword={SECRET} -RconListenPort={RCONPORT} -log`, func(t *Template) {
				t.SlotFlag = "?MaxPlayers="
				t.Fields = []Field{
					{Key: "?", Label: "Karte", Format: Map},
					{Key: "-RconPassword=", Label: "RCON-Passwort", Format: Prefix},
					{Key: "-GSLTToken=", Label: "Game-Server-Login-Token", Format: Prefix},
				}
				withConfig(t, ueConfig("Insurgency", "Game.ini"), "")
			}),
		unreal("mh", "MORDHAU", "Mordhau", "MordhauServer-Linux-Shipping", 629800, 16,
			[]PortDef{game(7777), query(27015), udp("BEACONPORT", "Beacon-Port", 15000)},
			`Mordhau FFA_ThePit -Port={PORT} -BeaconPort={BEACONPORT} -QueryPort={QUERYPORT} -log`, func(t *Template) {
				file := ueConfig("Mordhau", "Game.ini")
				withConfig(t, file, "mh.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxSlots")
			}),
		unreal("ohd", "Operation: Harsh Doorstop", "HarshDoorstop", "HarshDoorstopServer-Linux-Shipping", 950900, 16,
			[]PortDef{game(7777), query(27005), tcp("RCONPORT", "RCON-Port", 7779)},
			`"AAS-TestMap?MaxPlayers=16" -Port={PORT} -QueryPort={QUERYPORT} -RconPort={RCONPORT} "-SteamServerName={NAME}" -log`, func(t *Template) {
				t.SlotFlag = "?MaxPlayers="
				t.Fields = []Field{{Key: "?", Label: "Karte", Format: Map}}
				withConfig(t, ueConfig("HarshDoorstop", "Game.ini"), "ohd.ini")
			}),
		unreal("pvr", "Pavlov VR", "Pavlov", "PavlovServer-Linux-Shipping", 622970, 10,
			[]PortDef{udp("PORT", "Spielport, Port + 400 gehört dazu", 7777)},
			`Pavlov datacenter -Port={PORT} -log`, func(t *Template) {
				file := ueConfig("Pavlov", "Game.ini")
				withConfig(t, file, "pvr.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayers")
				t.Packages = "sudo apt install libc++1"
			}),
		unreal("rsdw", "RuneScape: Dragonwilds", "RSDragonwilds", "RSDragonwildsServer-Linux-Shipping", 4019830, 0,
			[]PortDef{game(7777)}, `-Port={PORT} -log`, func(t *Template) {
				file := ueConfig("RSDragonwilds", "DedicatedServer.ini")
				withConfig(t, file, "")
				t.Note = "Nach dem ersten Start OwnerId, ServerName und Passwörter in den Einstellungen eintragen."
			}),
		unreal("sbots", "StickyBots", "blank1", "blank1Server-Linux-Shipping", 974130, 0,
			[]PortDef{game(7777), query(27015)},
			`-Port={PORT} -QueryPort={QUERYPORT} -startup_map StationKappa -server_name "{NAME}"`, func(t *Template) {
				t.Fields = []Field{arg("-startup_map", "Startkarte"), arg("-server_name", "Servername im Spiel")}
			}),
		unreal("sm", "Soulmask", "WS", "WSServer-Linux-Shipping", 3017300, 50,
			[]PortDef{game(8777), query(27015), tcp("ECHOPORT", "Wartungs-Port, nur lokal", 18888)},
			`WS Level01_Main -Port={PORT} -EchoPort={ECHOPORT} -QueryPort={QUERYPORT} "-SteamServerName={NAME}" -adminpsw={SECRET} -MaxPlayers=50 -initbackup -backupinterval=15 -UTF8Output -forcepassthrough -log`, func(t *Template) {
				t.SlotFlag, t.DefaultRAM = "-MaxPlayers=", 16384
				t.Fields = []Field{
					{Key: "-SteamServerName=", Label: "Servername im Spiel", Format: Prefix},
					{Key: "-PSW=", Label: "Server-Passwort", Format: Prefix},
					{Key: "-adminpsw=", Label: "Admin-Passwort", Format: Prefix},
					{Key: "-backupinterval=", Label: "Eigene Sicherung alle … Minuten", Format: Prefix, Number: true},
					{Key: "-pvp", Label: "PvP", Format: Flag, Options: onOff},
					{Key: "-pve", Label: "PvE", Format: Flag, Options: onOff},
				}
			}),
		unreal("tfront", "The Front", "ProjectWar", "TheFrontServer", 2334200, 40,
			[]PortDef{game(5001), udp("BEACONPORT", "Beacon-Port", 5002), tcp("SHUTDOWNPORT", "Wartungs-Port", 5003), query(27015)},
			`"ProjectWar_Start?DedicatedServer?MaxPlayers=40" -server -game -log -Port={PORT} -QueryPort={QUERYPORT} -BeaconPort={BEACONPORT} -ShutDownServicePort={SHUTDOWNPORT} -ConfigServerName=server "-UserDir={DIR}/server" "-ServerName={NAME}" -QueueThreshold=40 -ServerFightModeType=0 -IsCanSelfDamage=true -IsCanFriendDamage=true -SaveWorldInterval=300 -GreenHand=true -UseEAC=true`, func(t *Template) {
				t.SlotFlag, t.DefaultRAM = "?MaxPlayers=", 16384
				yes := []string{"true|Ja", "false|Nein"}
				t.Fields = []Field{
					{Key: "-ServerName=", Label: "Servername im Spiel", Format: Prefix},
					{Key: "-ServerPassword=", Label: "Server-Passwort", Format: Prefix},
					{Key: "-ServerAdminAccounts=", Label: "Admins (Steam-IDs, mit ; getrennt)", Format: Prefix},
					{Key: "-ServerFightModeType=", Label: "Spielart", Format: Prefix, Options: []string{"0|PvP", "1|PvE"}},
					{Key: "-IsCanSelfDamage=", Label: "Eigenschaden", Format: Prefix, Options: yes},
					{Key: "-IsCanFriendDamage=", Label: "Schaden an Verbündeten", Format: Prefix, Options: yes},
					{Key: "-GreenHand=", Label: "Schutz für Neulinge", Format: Prefix, Options: yes},
					{Key: "-UseEAC=", Label: "Easy Anti-Cheat", Format: Prefix, Options: yes},
					{Key: "-SaveWorldInterval=", Label: "Speichern alle … Sekunden", Format: Prefix, Number: true},
				}
			}),
		unreal("ti", "The Isle", "TheIsle", "TheIsleServer-Linux-Shipping", 412680, 50,
			[]PortDef{game(7777), tcp("RCONPORT", "RCON-Port", 8888), tcp("QUEUEPORT", "Warteschlangen-Port", 10000)},
			`"/Game/TheIsle/Maps/Game/Gateway/Gateway" -Port={PORT} -log`, func(t *Template) {
				file := ueConfig("TheIsle", "Game.ini")
				withConfig(t, file, "ti.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayerCount")
				t.PortSettings = []PortSetting{put("RCONPORT", file, settings.Ini, "RconPort"), put("QUEUEPORT", file, settings.Ini, "QueuePort")}
				t.Note = "Die aktuelle Spielversion braucht Zugangsdaten für die Epic Online Services im Startbefehl, siehe Anleitung des Spiels."
			}),
		unreal("tu", "Tower Unite", "Tower", "TowerServer-Linux-Shipping", 439660, 64,
			[]PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 7777), query(27015)},
			`-Port={PORT} -QueryPort={QUERYPORT} -TowerServerINI=TowerServer.ini -log`, func(t *Template) {
				file := "Tower/Binaries/Linux/TowerServer.ini"
				withConfig(t, file, "tu.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayers")
			}),
		squad("squad", "Squad", "SquadGame", "SquadGameServer.sh", 403240, 100, 7787, 27165),
		squad("squad44", "Squad 44", "PostScriptum", "PostScriptumServer.sh", 746200, 80, 10027, 10037),
	}
}

func squad(id, name, project, program string, app, slots, port, queryPort int) Template {
	cfg := project + "/ServerConfig/Server.cfg"
	return Template{
		ID: id, Name: name, Short: "SQ", Color: "#4f5a3a", AppID: app,
		Ports:      []PortDef{game(port), query(queryPort)},
		DefaultRAM: 8192, DefaultSlots: slots, Query: "QUERYPORT",
		Command:     "./" + program + " -Port={PORT} -QueryPort={QUERYPORT} -log",
		LogFile:     project + "/Saved/Logs/" + project + ".log",
		Files:       []string{cfg, project + "/ServerConfig/Admins.cfg", project + "/ServerConfig/Rcon.cfg", project + "/ServerConfig/LayerRotation.cfg"},
		Forms:       []Form{{File: cfg, Format: settings.Ini}, {File: project + "/ServerConfig/Rcon.cfg", Format: settings.Ini}},
		SlotSetting: slot(cfg, settings.Ini, "MaxPlayers"),
	}
}

var onOff = []string{"1|Ja", "|Nein"}

// simple fills in what most of the remaining games have in common.
func simple(id, name string, app, slots int, ports []PortDef, command string, change func(*Template)) Template {
	t := Template{ID: id, Name: name, Short: strings.ToUpper(id[:2]), Color: "#5b4a8a", AppID: app, Ports: ports,
		DefaultRAM: 4096, DefaultSlots: slots, Command: command, NeedsSecret: true, Console: true}
	if change != nil {
		change(&t)
	}
	return t
}

// config sets the main configuration file.
func (t *Template) config(file, format, sampleName string) {
	t.Files = append(t.Files, file)
	t.Forms = append(t.Forms, Form{File: file, Format: format})
	if sampleName != "" {
		t.Init = append(t.Init, initial(file, sampleName))
	}
}

func truck(id, name, folder, program string, app int) Template {
	return simple(id, name, app, 8, []PortDef{game(27015), query(27016)}, "./"+program+" -nosingle", func(t *Template) {
		file := ".local/share/" + folder + "/server_config.sii"
		t.Dir = "bin/linux_x64"
		t.Env = []string{"LD_LIBRARY_PATH={DIR}/linux64"}
		t.config(file, settings.Colon, id+".sii")
		t.PortSettings = []PortSetting{put("PORT", file, settings.Colon, "connection_dedicated_port"), put("QUERYPORT", file, settings.Colon, "query_dedicated_port")}
		t.SlotSetting = slot(file, settings.Colon, "max_players")
		t.Query, t.Packages = "QUERYPORT", "sudo apt install libatomic1"
		t.Note = "Aus dem Spiel brauchst du server_packages.sii und server_packages.dat (Konsole im Spiel: export_server_packages). Lade beide unter „Dateien“ nach .local/share/" + folder + " hoch."
	})
}

func otherGames() []Template {
	return []Template{
		simple("ac", "Assetto Corsa", 302550, 18, []PortDef{udp("PORT", "Spielport, auch TCP", 9600), tcp("HTTPPORT", "HTTP-Port", 8081)},
			"./acServer", func(t *Template) {
				file := "cfg/server_cfg.ini"
				t.Account, t.Windows, t.DefaultRAM = true, true, 2048
				t.config(file, settings.Ini, "ac.ini")
				t.PortSettings = []PortSetting{put("PORT", file, settings.Ini, "SERVER|UDP_PORT"), put("PORT", file, settings.Ini, "SERVER|TCP_PORT"), put("HTTPPORT", file, settings.Ini, "SERVER|HTTP_PORT")}
				t.SlotSetting = slot(file, settings.Ini, "SERVER|MAX_CLIENTS")
				t.Files = append(t.Files, "cfg/entry_list.ini")
				t.Note = "Die Fahrzeuge stehen in cfg/entry_list.ini. Es braucht mindestens so viele Einträge wie Slots."
			}),
		simple("armar", "Arma Reforger", 1874900, 64, []PortDef{game(2001), query(17777)},
			`./ArmaReforgerServer -config "{DIR}/server.json" -profile "{DIR}/profiles" -maxFPS 60`, func(t *Template) {
				t.config("server.json", settings.JSON, "armar.json")
				t.PortSettings = []PortSetting{put("PORT", "server.json", settings.JSON, "bindPort"), put("PORT", "server.json", settings.JSON, "publicPort"), put("QUERYPORT", "server.json", settings.JSON, "a2s.port")}
				t.SlotSetting = slot("server.json", settings.JSON, "game.maxPlayers")
				t.Query, t.DefaultRAM, t.Packages = "QUERYPORT", 8192, "sudo apt install libcurl4t64"
			}),
		truck("ats", "American Truck Simulator", "American Truck Simulator", "amtrucks_server", 2239530),
		truck("ets2", "Euro Truck Simulator 2", "Euro Truck Simulator 2", "eurotrucks2_server", 1948160),
		simple("av", "Avorion", 565060, 10, []PortDef{udp("PORT", "Spielport, auch TCP", 27000), query(27020), udp("STEAMPORT", "Steam-Port", 27021)},
			`./bin/AvorionServer --galaxy-name server --server-name "{NAME}" --datapath "{DIR}/galaxy" --port {PORT} --query-port {QUERYPORT} --steam-query-port {QUERYPORT} --steam-master-port {STEAMPORT} --max-players {SLOTS}`, func(t *Template) {
				t.Env = []string{"LD_LIBRARY_PATH={DIR}:{DIR}/linux64"}
				t.Files = []string{"galaxy/server/server.ini"}
				t.Forms = []Form{{File: "galaxy/server/server.ini", Format: settings.Ini}}
				t.Query = "QUERYPORT"
				t.Note = "Die Einstellungen erscheinen nach dem ersten Start."
			}),
		simple("bo", "Ballistic Overkill", 416880, 12, []PortDef{game(27015), query(27016)},
			"./BODS.x86_64 -batchmode -nographics -dedicated", func(t *Template) {
				t.config("config.txt", settings.Ini, "bo.txt")
				t.PortSettings = []PortSetting{put("PORT", "config.txt", settings.Ini, "ServerPort"), put("QUERYPORT", "config.txt", settings.Ini, "QueryPort")}
				t.SlotSetting, t.Query = slot("config.txt", settings.Ini, "MaxPlayers"), "QUERYPORT"
			}),
		simple("bt", "Barotrauma", 1026340, 10, []PortDef{game(27015), query(27016)}, "./DedicatedServer.exe", func(t *Template) {
			t.config("serversettings.xml", settings.Attr, "bt.xml")
			t.PortSettings = []PortSetting{put("PORT", "serversettings.xml", settings.Attr, "port"), put("QUERYPORT", "serversettings.xml", settings.Attr, "queryport")}
			t.SlotSetting, t.Query = slot("serversettings.xml", settings.Attr, "maxplayers"), "QUERYPORT"
		}),
		simple("cmw", "Chivalry: Medieval Warfare", 220070, 0, []PortDef{game(7777), query(7779)},
			"./UDKGameServer-Linux AOCTD-Frigid_p?steamsockets -Port={PORT} -QueryPort={QUERYPORT} -seekfreeloadingserver", func(t *Template) {
				t.Dir, t.Query = "Binaries/Linux", "QUERYPORT"
				t.Files = []string{"UDKGame/Config/PCServer-UDKGame.ini"}
				t.Fields = []Field{{Key: "?", Label: "Karte", Format: Map}}
				t.Forms = []Form{{File: "UDKGame/Config/PCServer-UDKGame.ini", Format: settings.Ini, Sections: []string{"Engine.GameReplicationInfo", "Engine.AccessControl", "AOC.AOCGame", "Engine.GameInfo"}}}
				t.Env = []string{"LD_LIBRARY_PATH={DIR}/linux64:{DIR}/Binaries/Linux/lib"}
			}),
		simple("col", "Colony Survival", 748090, 10, []PortDef{game(27004), query(27005)},
			`./colonyserver.x86_64 -batchmode -nographics +server.config "{DIR}/gamedata/settings/server.json"`, func(t *Template) {
				file := "gamedata/settings/server.json"
				t.config(file, settings.JSON, "col.json")
				t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "ServerSettings.ServerGamePort"), put("QUERYPORT", file, settings.JSON, "ServerSettings.ServerSteamPort")}
				t.SlotSetting, t.Query = slot(file, settings.JSON, "ServerSettings.MaxPlayerCount"), "QUERYPORT"
			}),
		simple("ck", "Core Keeper", 1963720, 8, []PortDef{game(27015)},
			`/usr/bin/xvfb-run -a ./CoreKeeperServer -batchmode -port {PORT} -datapath "{DIR}/gamedata" -logfile "{DIR}/CoreKeeperServerLog.txt"`, func(t *Template) {
				file := "gamedata/ServerConfig.json"
				t.config(file, settings.JSON, "ck.json")
				t.SlotSetting = slot(file, settings.JSON, "maxNumberPlayers")
				t.Env = []string{"LD_LIBRARY_PATH={DIR}/linux64"}
				t.LogFile, t.Packages = "CoreKeeperServerLog.txt", "sudo apt install xvfb libxi6"
				t.Note = "Die Game-ID zum Verbinden steht nach dem Start in GameID.txt und in der Konsole."
			}),
		simple("ct", "Craftopia", 1670340, 7, []PortDef{game(6587)}, "./Craftopia.x86_64 -batchmode -showlogs", func(t *Template) {
			t.config("ServerSetting.ini", settings.Ini, "ct.ini")
			t.PortSettings = []PortSetting{put("PORT", "ServerSetting.ini", settings.Ini, "Host|port")}
			t.SlotSetting = slot("ServerSetting.ini", settings.Ini, "Host|maxPlayerNumber")
		}),
		simple("dst", "Don't Starve Together", 343050, 6, []PortDef{game(10999), udp("STEAMPORT", "Steam-Port", 27016), udp("AUTHPORT", "Anmelde-Port", 8766)},
			`./dontstarve_dedicated_server_nullrenderer -persistent_storage_root "{DIR}/.klei" -conf_dir DoNotStarveTogether -cluster Cluster_1 -shard Master`, func(t *Template) {
				dir := ".klei/DoNotStarveTogether/Cluster_1/"
				t.Dir = "bin"
				t.config(dir+"cluster.ini", settings.Ini, "dst-cluster.ini")
				t.config(dir+"Master/server.ini", settings.Ini, "dst-server.ini")
				t.Files = append(t.Files, dir+"cluster_token.txt")
				t.PortSettings = []PortSetting{put("PORT", dir+"Master/server.ini", settings.Ini, "NETWORK|server_port"),
					put("STEAMPORT", dir+"Master/server.ini", settings.Ini, "STEAM|master_server_port"), put("AUTHPORT", dir+"Master/server.ini", settings.Ini, "STEAM|authentication_port")}
				t.SlotSetting = slot(dir+"cluster.ini", settings.Ini, "GAMEPLAY|max_players")
				t.Packages = i386 + "libcurl4-gnutls-dev:i386"
				t.Note = "Der Server braucht einen Token von accounts.klei.com. Trage ihn im Config-Editor in " + dir + "cluster_token.txt ein."
			}),
		simple("eco", "Eco", 739590, 0, []PortDef{game(3000), tcp("WEBPORT", "Web-Port", 3001)}, "./EcoServer -nogui", func(t *Template) {
			t.config("Configs/Network.eco", settings.JSON, "eco.json")
			t.PortSettings = []PortSetting{put("PORT", "Configs/Network.eco", settings.JSON, "GameServerPort"), put("WEBPORT", "Configs/Network.eco", settings.JSON, "WebServerPort")}
			t.Files = append(t.Files, "Configs/Difficulty.eco", "Configs/WorldGenerator.eco")
			t.Forms = append(t.Forms, Form{File: "Configs/Difficulty.eco", Format: settings.JSON})
			t.Fields = []Field{{Key: "-userToken=", Label: "User-Token (von play.eco)", Format: Prefix}}
			t.DefaultRAM, t.Packages = 8192, "sudo apt install libgdiplus libicu74"
		}),
		simple("hw", "Hurtworld", 405100, 20, []PortDef{game(12871), query(12881)},
			`./Hurtworld.x86_64 -batchmode -nographics -logfile "{DIR}/output.txt" -exec "host {PORT} nullius;queryport {QUERYPORT};maxplayers {SLOTS};servername {NAME};creativemode 0"`, func(t *Template) {
				t.Env = []string{"LD_LIBRARY_PATH={DIR}/Hurtworld_Data/Plugins/x86_64"}
				t.LogFile, t.Query, t.Packages = "output.txt", "QUERYPORT", "sudo apt install lib32z1"
				t.Note = "Karte und weitere Befehle stehen im Startbefehl hinter -exec, mit ; getrennt."
			}),
		simple("jc2", "Just Cause 2 Multiplayer", 261140, 100, []PortDef{game(7777)}, "./Jcmp-Server", func(t *Template) {
			t.config("config.lua", settings.Lua, "jc2.lua")
			t.PortSettings = []PortSetting{put("PORT", "config.lua", settings.Lua, "BindPort")}
			t.SlotSetting = slot("config.lua", settings.Lua, "MaxPlayers")
		}),
		simple("jc3", "Just Cause 3 Multiplayer", 619960, 32, []PortDef{game(4200), query(4201), udp("STEAMPORT", "Steam-Port", 4202), tcp("HTTPPORT", "HTTP-Port", 4203)},
			"./Server", func(t *Template) {
				t.config("config.json", settings.JSON, "jc3.json")
				for v, k := range map[string]string{"PORT": "port", "QUERYPORT": "queryPort", "STEAMPORT": "steamPort", "HTTPPORT": "httpPort"} {
					t.PortSettings = append(t.PortSettings, put(v, "config.json", settings.JSON, k))
				}
				t.SlotSetting, t.Packages = slot("config.json", settings.JSON, "maxPlayers"), "sudo apt install libatomic1"
			}),
		simple("kf", "Killing Floor", 215360, 6, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 7707)},
			"./ucc-bin server KF-BioticsLab.rom?game=KFmod.KFGameType?VACSecured=true?MaxPlayers=6 -nohomedir ini=server.ini", func(t *Template) {
				t.Dir, t.Account, t.SlotFlag = "System", true, "?MaxPlayers="
				t.config("System/server.ini", settings.Ini, "kf.ini")
				t.Forms[0].Sections = []string{"Engine.GameInfo", "Engine.GameReplicationInfo", "Engine.AccessControl", "KFMod.KFGameType", "UWeb.WebServer"}
				t.PortSettings = []PortSetting{put("PORT", "System/server.ini", settings.Ini, "URL|Port")}
				t.Query, t.QueryOffset = "PORT", 1
				t.Fields = []Field{{Key: "?", Label: "Karte", Format: Map}}
			}),
		simple("kf2", "Killing Floor 2", 232130, 6, []PortDef{game(7777), query(27015), tcp("WEBPORT", "Web-Admin", 8080)},
			`./KFGameSteamServer.bin.x86_64 "KF-BioticsLab?Game=KFGameContent.KFGameInfo_Survival?MaxPlayers=6?AdminPassword={SECRET}" -Port={PORT} -QueryPort={QUERYPORT} -WebAdminPort={WEBPORT}`, func(t *Template) {
				t.Dir, t.SlotFlag, t.Query, t.DiskGB = "Binaries/Win64", "?MaxPlayers=", "QUERYPORT", 35
				t.Env = []string{"LD_LIBRARY_PATH={DIR}/linux64"}
				t.Files = []string{"KFGame/Config/LinuxServer-KFGame.ini", "KFGame/Config/LinuxServer-KFEngine.ini", "KFGame/Config/KFWeb.ini"}
				t.Fields = []Field{{Key: "?", Label: "Karte", Format: Map}}
				t.Forms = []Form{{File: "KFGame/Config/LinuxServer-KFGame.ini", Format: settings.Ini, Sections: []string{"Engine.GameReplicationInfo", "Engine.AccessControl", "KFGame.KFGameInfo", "KFGameContent.KFGameInfo_Survival", "Engine.GameInfo"}}}
				t.Note = "Die Einstellungen erscheinen nach dem ersten Start."
			}),
		simple("nec", "Necesse", 1169370, 10, []PortDef{game(14159)}, "./StartServer-nogui.sh -localdir -world MyWorld", func(t *Template) {
			t.config("cfg/server.cfg", settings.Lua, "nec.cfg")
			t.PortSettings = []PortSetting{put("PORT", "cfg/server.cfg", settings.Lua, "port")}
			t.SlotSetting = slot("cfg/server.cfg", settings.Lua, "slots")
			t.Fields = []Field{arg("-world", "Weltname")}
		}),
		simple("ns2", "Natural Selection 2", 4940, 20, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 27015), tcp("WEBPORT", "Web-Admin", 8080), tcp("MODPORT", "Mod-Port", 27031)},
			`./server_linux -name "{NAME}" -port {PORT} -webadmin -webdomain 127.0.0.1 -webuser admin -webpassword "{SECRET}" -webport {WEBPORT} -startmodserver -modserverport {MODPORT} -map ns2_summit -limit 20 -speclimit 5 -config_path "{DIR}/server" -logdir "{DIR}/server/logs" -modstorage "{DIR}/server/Workshop"`, func(t *Template) {
				t.Dir, t.SlotFlag, t.Query, t.QueryOffset, t.Packages = "x64", "-limit", "PORT", 1, "sudo apt install speex"
				t.Fields = []Field{arg("-name", "Servername im Spiel"), arg("-password", "Server-Passwort"), arg("-map", "Startkarte"), arg("-speclimit", "Zuschauerplätze"), arg("-mods", "Mods (IDs mit Leerzeichen)"), arg("-webpassword", "Web-Admin-Passwort")}
			}),
		simple("ns2c", "NS2: Combat", 313900, 24, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 27015), tcp("WEBPORT", "Web-Admin", 8080)},
			`./ns2combatserver_linux32 -name "{NAME}" -port {PORT} -webadmin -webdomain 127.0.0.1 -webuser admin -webpassword "{SECRET}" -webport {WEBPORT} -map co_core -limit 24 -config_path "{DIR}/server" -modstorage "{DIR}/server/Workshop"`, func(t *Template) {
				t.Dir, t.SlotFlag, t.Query, t.QueryOffset, t.Packages = "ia32", "-limit", "PORT", 1, i386+"speex:i386"
				t.Fields = []Field{arg("-name", "Servername im Spiel"), arg("-password", "Server-Passwort"), arg("-map", "Startkarte"), arg("-mods", "Mods (IDs mit Leerzeichen)"), arg("-webpassword", "Web-Admin-Passwort")}
			}),
		projectCars("pc", "Project Cars", "DedicatedServerCmd", 332670, false),
		projectCars("pc2", "Project Cars 2", "DedicatedServerCmd.elf", 413770, true),
		simple("ql", "Quake Live", 349090, 16, []PortDef{udp("PORT", "Spielport, auch TCP", 27960)}, "./run_server_x64.sh +set net_port {PORT} +exec server.cfg", func(t *Template) {
			t.config("baseq3/server.cfg", settings.Cfg, "ql.cfg")
			t.PortSettings = []PortSetting{put("PORT", "baseq3/server.cfg", settings.Cfg, "net_port")}
			t.SlotSetting, t.Query = slot("baseq3/server.cfg", settings.Cfg, "sv_maxClients"), "PORT"
		}),
		simple("ro", "Red Orchestra: Ostfront 41-45", 223250, 16, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 7757)},
			"./ucc-bin server RO-Arad.rom?game=ROGame.ROTeamGame?VACSecured=true?MaxPlayers=16 -nohomedir ini=server.ini", func(t *Template) {
				t.Dir, t.Account, t.SlotFlag = "system", true, "?MaxPlayers="
				t.config("system/server.ini", settings.Ini, "ro.ini")
				t.Forms[0].Sections = []string{"Engine.GameInfo", "Engine.GameReplicationInfo", "Engine.AccessControl", "ROEngine.ROTeamGame", "UWeb.WebServer"}
				t.PortSettings = []PortSetting{put("PORT", "system/server.ini", settings.Ini, "URL|Port")}
				t.Query, t.QueryOffset = "PORT", 1
				t.Fields = []Field{{Key: "?", Label: "Karte", Format: Map}}
			}),
		simple("rw", "Rising World", 339010, 10, []PortDef{udp("PORT", "Spielport, der Port davor gehört dazu", 4255)}, "./RisingWorldServer.x64", func(t *Template) {
			t.Files = []string{"server.properties"}
			t.Forms = []Form{{File: "server.properties", Format: settings.Ini}}
			t.PortSettings = []PortSetting{put("PORT", "server.properties", settings.Ini, "Server_Port")}
			t.SlotSetting = slot("server.properties", settings.Ini, "Server_MaxPlayers")
			t.Query, t.QueryOffset, t.Packages = "PORT", -1, "sudo apt install openjdk-25-jre"
			t.Note = "Port und Slots gelten, sobald server.properties da ist. Starte den Server beim ersten Mal zweimal."
		}),
		simple("rwr", "Running With Rifles", 270150, 0, []PortDef{udp("PORT", "Spielport, auch TCP", 1234)}, "./launch_server", func(t *Template) {
			t.Account, t.Packages = true, i386+"libgpg-error0:i386 libx11-6:i386 libxext6:i386 zlib1g:i386 libidn2-0:i386"
			t.Note = "Port, Name und Spieler stehen in media/packages/vanilla/scripts/start_invasion.as. Den Port oben trägst du dort von Hand ein. Gestartet wird das Spiel in der Konsole mit start_script start_invasion.as."
		}),
		simple("sb", "Starbound", 211820, 8, []PortDef{udp("PORT", "Spielport, auch TCP", 21025), tcp("RCONPORT", "RCON-Port", 21026)}, "./starbound_server", func(t *Template) {
			file := "storage/starbound_server.config"
			t.Dir, t.Account = "linux", true
			t.config(file, settings.JSON, "sb.json")
			t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "gameServerPort"), put("PORT", file, settings.JSON, "queryServerPort"), put("RCONPORT", file, settings.JSON, "rconServerPort")}
			t.SlotSetting, t.Query = slot(file, settings.JSON, "maxPlayers"), "PORT"
		}),
		simple("scpsl", "SCP: Secret Laboratory", 996560, 20, []PortDef{game(7777)}, "./LocalAdmin {PORT} --acceptEULA", func(t *Template) {
			t.EULA = "https://scpslgame.com/"
			t.Packages = "sudo apt install mono-complete libicu74"
			t.Note = "Die Einstellungen liegen nach dem ersten Start in .config/SCP Secret Laboratory/config/PORT/config_gameplay.txt (Config-Editor). Dort stehen auch die Slots."
			t.DefaultSlots = 0
		}),
		simple("sol", "Soldat", 638500, 32, []PortDef{udp("PORT", "Spielport, auch TCP", 23073)}, "./soldatserver -m mapslist.txt -c soldat.ini", func(t *Template) {
			t.config("soldat.ini", settings.Ini, "sol.ini")
			t.PortSettings = []PortSetting{put("PORT", "soldat.ini", settings.Ini, "NETWORK|Port")}
			t.SlotSetting = slot("soldat.ini", settings.Ini, "NETWORK|Max_Players")
			t.DefaultRAM = 1024
		}),
		simple("st", "Stationeers", 600760, 10, []PortDef{game(27016), query(27015)},
			`./rocketstation_DedicatedServer.x86_64 -LOAD moon_save Lunar -settings StartLocalHost true ServerVisible true GamePort {PORT} UpdatePort {QUERYPORT} ServerMaxPlayers {SLOTS} ServerName "{NAME}" ServerPassword "" AutoSave true SaveInterval 300`, func(t *Template) {
				t.Files, t.Query, t.DefaultRAM = []string{"setting.xml"}, "QUERYPORT", 8192
				t.Fields = []Field{arg("ServerName", "Servername im Spiel"), arg("ServerPassword", "Server-Passwort"), arg("-LOAD", "Spielstand"), arg("SaveInterval", "Speichern alle … Sekunden"),
					{Key: "ServerVisible", Label: "In der Serverliste", Format: Arg, Options: []string{"true|Ja", "false|Nein"}}}
			}),
		simple("stn", "Survive the Nights", 1502300, 20, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 7950)}, "./Server_Linux_x64 -mc {SLOTS} -r 0", func(t *Template) {
			t.config("Config/ServerConfig.txt", settings.Ini, "stn.txt")
			t.PortSettings = []PortSetting{put("PORT", "Config/ServerConfig.txt", settings.Ini, "ServerPort")}
			t.Query, t.QueryOffset, t.DefaultRAM = "PORT", 1, 8192
		}),
		simple("terraria", "Terraria", 105600, 16, []PortDef{tcp("PORT", "Spielport", 7777)}, `./TerrariaServer -config "{DIR}/serverconfig.txt" -players {SLOTS}`, func(t *Template) {
			t.config("serverconfig.txt", settings.Ini, "terraria.txt")
			t.Account, t.DefaultRAM = true, 2048
			t.PortSettings = []PortSetting{put("PORT", "serverconfig.txt", settings.Ini, "port")}
		}),
		simple("tw", "Teeworlds", 380840, 12, []PortDef{game(8303)}, "./teeworlds_srv -f server.cfg", func(t *Template) {
			t.Dir, t.Account, t.DefaultRAM = "tw", true, 1024
			t.config("tw/server.cfg", settings.Cfg, "tw.cfg")
			t.PortSettings = []PortSetting{put("PORT", "tw/server.cfg", settings.Cfg, "sv_port")}
			t.SlotSetting = slot("tw/server.cfg", settings.Cfg, "sv_max_clients")
		}),
		simple("unt", "Unturned", 1110390, 20, []PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 27015)},
			`./Unturned_Headless.x86_64 -nographics -batchmode -port {PORT} -maxplayers 20 -perspective first -mode normal -name "{NAME}" -map PEI +InternetServer/server`, func(t *Template) {
				t.Env = []string{"LD_LIBRARY_PATH={DIR}/linux64"}
				t.SlotFlag, t.Query = "-maxplayers", "PORT"
				t.Files = []string{"Servers/server/Config.json", "Servers/server/Config.txt", "Servers/server/Server/Commands.dat"}
				t.Forms = []Form{{File: "Servers/server/Config.json", Format: settings.JSON}}
				t.Fields = []Field{arg("-name", "Servername im Spiel"), arg("-password", "Server-Passwort"), arg("-map", "Karte"), arg("-gslt", "Game-Server-Login-Token"),
					{Key: "-mode", Label: "Schwierigkeit", Format: Arg, Options: []string{"easy|Leicht", "normal|Normal", "hard|Schwer"}},
					{Key: "-perspective", Label: "Ansicht", Format: Arg, Options: []string{"first|Erste Person", "third|Dritte Person", "both|Beide", "vehicle|Dritte Person nur im Fahrzeug"}}}
			}),
		simple("wf", "Warfork", 1136510, 16, []PortDef{game(44400), tcp("HTTPPORT", "HTTP-Port", 44444)},
			"./wf_server.x86_64 +exec server.cfg +set sv_http_port {HTTPPORT} +set sv_port {PORT}", func(t *Template) {
				t.config("basewf/server.cfg", settings.Cfg, "wf.cfg")
				t.SlotSetting = slot("basewf/server.cfg", settings.Cfg, "sv_maxclients")
				t.Note = "Startet das Programm nicht, liegt es in einem Unterordner. Den Pfad kannst du im Startbefehl anpassen."
			}),
		simple("wurm", "Wurm Unlimited", 402370, 200, []PortDef{tcp("PORT", "Spielport", 3724), query(27016), tcp("RMIPORT", "RMI-Port", 7221), tcp("REGPORT", "RMI-Registry-Port", 7220)},
			`./WurmServerLauncher start=Creative adminpwd={SECRET} epicsettings=false externalport={PORT} homeserver=true homekingdom=4 loginserver=true maxplayers=200 queryport={QUERYPORT} rmiport={RMIPORT} rmiregport={REGPORT} "servername={NAME}"`, func(t *Template) {
				t.SlotFlag, t.Query, t.Packages = "maxplayers=", "QUERYPORT", "sudo apt install xvfb"
				t.Fields = []Field{
					{Key: "servername=", Label: "Servername im Spiel", Format: Prefix}, {Key: "serverpassword=", Label: "Server-Passwort", Format: Prefix},
					{Key: "adminpwd=", Label: "Admin-Passwort", Format: Prefix}, {Key: "start=", Label: "Welt", Format: Prefix, Options: []string{"Creative|Creative", "Adventure|Adventure"}},
					{Key: "homekingdom=", Label: "Königreich", Format: Prefix, Options: []string{"0|Keines", "1|Jenn-Kellon", "2|Mol-Rehan", "3|Horde of the Summoned", "4|Freedom"}},
					{Key: "epicsettings=", Label: "Epic-Regeln", Format: Prefix, Options: []string{"true|Ja", "false|Nein"}}}
			}),
	}
}

func projectCars(id, name, program string, app int, needsAccount bool) Template {
	return simple(id, name, app, 32, []PortDef{game(27015), query(27016), udp("STEAMPORT", "Steam-Port", 8766)}, "./"+program+" --config server.cfg", func(t *Template) {
		t.Account, t.Query = needsAccount, "QUERYPORT"
		t.config("server.cfg", settings.Colon, "")
		if needsAccount {
			t.Init = []proto.InitFile{{Path: "server.cfg", CopyFrom: "config_sample/server.cfg"}}
		} else {
			t.Init = []proto.InitFile{initial("server.cfg", "pc.cfg")}
		}
		t.PortSettings = []PortSetting{put("PORT", "server.cfg", settings.Colon, "hostPort"), put("QUERYPORT", "server.cfg", settings.Colon, "queryPort"), put("STEAMPORT", "server.cfg", settings.Colon, "steamPort")}
		t.SlotSetting = slot("server.cfg", settings.Colon, "maxPlayerCount")
	})
}
