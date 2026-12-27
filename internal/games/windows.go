package games

import (
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// The templates in this file are servers that exist only for Windows and run
// with Wine. They follow the start parameters of the Pelican eggs
// (https://github.com/pelican-eggs/games-steamcmd, MIT). Games that need the
// .NET Framework are left out, it cannot be installed unattended.

// CustomWindows is Custom for a server that exists only for Windows.
var CustomWindows = Template{
	ID: "customwin", Name: "Eigene App-ID (Windows)", Short: "ID", Color: "#54646c",
	Ports:      []PortDef{{"PORT", "Spielport", "udp", 27015}},
	DefaultRAM: 4096,
	Wine:       true,
	Console:    true,
	Query:      "PORT",
	Note:       "Startbefehl selbst eintragen, zum Beispiel ./Server.exe -port {PORT}. {WDIR} ist der Serverordner als Windows-Pfad. Server mit .NET Framework oder eigenem Fenster laufen meist nicht.",
}

const (
	asaCfg  = "ShooterGame/Saved/Config/WindowsServer/GameUserSettings.ini"
	asaGame = "ShooterGame/Saved/Config/WindowsServer/Game.ini"
)

// windows fills in what the Windows servers have in common.
func windows(id, name string, app, slots, ram int, ports []PortDef, command string, change func(*Template)) Template {
	t := Template{ID: id, Name: name, Short: strings.ToUpper(name[:2]), Color: "#3a5f7d", AppID: app, Ports: ports,
		DefaultRAM: ram, DefaultSlots: slots, Command: command, NeedsSecret: true, Wine: true}
	for _, p := range ports {
		if p.Var == "QUERYPORT" {
			t.Query = "QUERYPORT"
		}
	}
	change(&t)
	return t
}

// unrealWindows is windows for a server made with the Unreal Engine.
func unrealWindows(id, name, project, program string, app, slots, ram int, ports []PortDef, args string, change func(*Template)) Template {
	return windows(id, name, app, slots, ram, ports, "./"+project+"/Binaries/Win64/"+program+" "+args, func(t *Template) {
		t.LogFile = project + "/Saved/Logs/" + project + ".log"
		change(t)
	})
}

func winConfig(project, file string) string { return project + "/Saved/Config/WindowsServer/" + file }

func appIDFile(folder, id string) proto.InitFile {
	return proto.InitFile{Path: folder + "steam_appid.txt", Content: id + "\n"}
}

// asaFields are the fields of ARK: Survival Evolved that the successor shares.
func asaFields() []Field {
	out := []Field{
		arkName(asaCfg),
		{Key: "?", Label: "Karte", Format: Map, Options: []string{"TheIsland_WP|The Island", "ScorchedEarth_WP|Scorched Earth", "TheCenter_WP|The Center", "Aberration_WP|Aberration", "Extinction_WP|Extinction", "Astraeos_WP|Astraeos", "Ragnarok_WP|Ragnarok", "Valguero_WP|Valguero", "LostColony_WP|Lost Colony"}},
		{Key: "-mods=", Label: "Mods (CurseForge-IDs, mit Komma getrennt)", Format: Prefix},
		ark("ServerPassword", "Server-Passwort"),
		{Key: "-NoBattlEye", Label: "BattlEye abschalten", Format: Flag, Options: onOff},
		{Key: "-ServerPlatform=", Label: "Plattformen", Format: Prefix, Options: []string{"|Standard", "ALL|Alle (Crossplay)", "PC|Nur PC"}},
	}
	out = append(out, arkFields()...)
	for i, f := range out {
		switch f.File {
		case arkCfg:
			out[i].File = asaCfg
		case arkGame:
			out[i].File = asaGame
		}
	}
	return out
}

func windowsGames() []Template {
	return []Template{
		windows("asa", "ARK: Survival Ascended", 2430930, 70, 16384, []PortDef{game(7777)},
			`./ShooterGame/Binaries/Win64/ArkAscendedServer.exe "TheIsland_WP?listen?ServerAdminPassword={SECRET}" -Port={PORT} -WinLiveMaxPlayers=70 -oldconsole -servergamelog -NoBattlEye`, func(t *Template) {
				t.Short, t.DiskGB = "AA", 35
				t.LogFile = "ShooterGame/Saved/Logs/ShooterGame.log"
				t.SlotFlag, t.RCON = "-WinLiveMaxPlayers=", "ark"
				t.Files = []string{asaCfg, asaGame}
				t.Forms = []Form{
					{File: asaCfg, Format: settings.Ini, Sections: []string{"ServerSettings", "SessionSettings", "MessageOfTheDay"}},
					{File: asaGame, Format: settings.Ini},
				}
				t.Fields = asaFields()
				t.Console = true
				t.Note = "Der Server erscheint nicht in der Serverliste von Steam, sondern nur im Spiel unter „Join Game“, „Unofficial“. Direkt geht es in der Spielkonsole mit open IP:PORT. Der erste Start dauert mehrere Minuten. Mods lädt der Server beim Start selbst, wenn ihre CurseForge-IDs in den Einstellungen stehen."
			}),
		windows("vr", "V Rising", 1829350, 40, 6144, []PortDef{game(9876), query(9877)},
			`./VRisingServer.exe -persistentDataPath save-data -address 0.0.0.0 -serverName "{NAME}" -saveName server`, func(t *Template) {
				host, rules := "save-data/Settings/ServerHostSettings.json", "save-data/Settings/ServerGameSettings.json"
				defaults := "VRisingServer_Data/StreamingAssets/Settings/"
				t.Files = []string{host, rules, "save-data/Settings/adminlist.txt"}
				t.Forms = []Form{{File: host, Format: settings.JSON}, {File: rules, Format: settings.JSON}}
				t.Init = []proto.InitFile{
					{Path: host, CopyFrom: defaults + "ServerHostSettings.json"},
					{Path: rules, CopyFrom: defaults + "ServerGameSettings.json"},
				}
				t.PortSettings = []PortSetting{put("PORT", host, settings.JSON, "Port"), put("QUERYPORT", host, settings.JSON, "QueryPort")}
				t.SlotSetting = slot(host, settings.JSON, "MaxConnectedUsers")
				t.Note = "Admins stehen mit ihrer SteamID64 in save-data/Settings/adminlist.txt, eine pro Zeile. Damit der Server in der Liste erscheint, ListOnSteam und ListOnEOS auf true setzen."
			}),
		windows("ens", "Enshrouded", 2278520, 16, 8192, []PortDef{{"QUERYPORT", "Spiel- und Query-Port", "udp", 15637}},
			`./enshrouded_server.exe`, func(t *Template) {
				t.Ports[0].Var, t.Query = "PORT", "PORT"
				t.LogFile = "logs/enshrouded_server.log"
				t.config("enshrouded_server.json", settings.JSON, "ens.json")
				t.PortSettings = []PortSetting{put("PORT", "enshrouded_server.json", settings.JSON, "queryPort")}
				t.SlotSetting = slot("enshrouded_server.json", settings.JSON, "slotCount")
				t.Fields = []Field{
					in(settings.JSON, "enshrouded_server.json", "userGroups[0].password", "Admin-Passwort"),
					in(settings.JSON, "enshrouded_server.json", "userGroups[1].password", "Passwort für Spieler (leer = offen)"),
				}
				t.Note = "Das Passwort beim Beitreten entscheidet über die Rechte. Weitere Gruppen lassen sich im Config-Editor anlegen."
			}),
		windows("sotf", "Sons of the Forest", 2465200, 8, 8192,
			[]PortDef{game(8766), query(27016), udp("BLOBPORT", "Abgleich-Port", 9700)},
			`./SonsOfTheForestDS.exe -userdatapath "{WDIR}\serverconfig" -dedicatedserver.SkipNetworkAccessibilityTest "true"`, func(t *Template) {
				file := "serverconfig/dedicatedserver.cfg"
				t.config(file, settings.JSON, "sotf.json")
				t.Files = append(t.Files, "serverconfig/ownerswhitelist.txt")
				t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "GamePort"), put("QUERYPORT", file, settings.JSON, "QueryPort"), put("BLOBPORT", file, settings.JSON, "BlobSyncPort")}
				t.SlotSetting = slot(file, settings.JSON, "MaxPlayers")
			}),
		windows("tforest", "The Forest", 556450, 8, 4096,
			[]PortDef{game(27015), query(27016), udp("STEAMPORT", "Steam-Port", 8766)},
			`./TheForestDedicatedServer.exe -batchmode -nographics -nosteamclient -savefolderpath "{WDIR}\saves" -configfilepath "{WDIR}\server.cfg" -serverip 0.0.0.0 -servergameport {PORT} -serverqueryport {QUERYPORT} -serversteamport {STEAMPORT} -servername "{NAME}" -serverplayers 8 -serverpassword_admin {SECRET} -difficulty Normal -inittype Continue -slot 1`, func(t *Template) {
				t.SlotFlag = "-serverplayers"
				t.Fields = []Field{
					arg("-servername", "Servername im Spiel"),
					arg("-serverpassword", "Server-Passwort"),
					arg("-serverpassword_admin", "Admin-Passwort"),
					{Key: "-difficulty", Label: "Schwierigkeit", Format: Arg, Options: []string{"Peaceful|Friedlich", "Normal|Normal", "Hard|Schwer", "HardSurvival|Schweres Überleben"}},
					{Key: "-inittype", Label: "Beim Start", Format: Arg, Options: []string{"Continue|Spielstand fortsetzen", "New|Neues Spiel"}},
					{Key: "-slot", Label: "Speicherplatz", Format: Arg, Options: []string{"1|1", "2|2", "3|3", "4|4", "5|5"}},
				}
			}),
		unrealWindows("af", "Abiotic Factor", "AbioticFactor", "AbioticFactorServer-Win64-Shipping.exe", 2857200, 6, 6144,
			[]PortDef{game(7777), query(27015)},
			`-log -useperfthreads -NoAsyncLoadingThread -MaxServerPlayers=6 -Port={PORT} -QueryPort={QUERYPORT} "-SteamServerName={NAME}" -SandboxIniPath=Config/WindowsServer/SandboxSettings.ini`, func(t *Template) {
				t.SlotFlag = "-MaxServerPlayers="
				t.config(winConfig("AbioticFactor", "SandboxSettings.ini"), settings.Ini, "wabi.ini")
				t.Files = append(t.Files, "AbioticFactor/Saved/SaveGames/Server/Admin.ini")
				t.Fields = []Field{
					{Key: "-SteamServerName=", Label: "Servername im Spiel (Leerzeichen werden zu _)", Format: Prefix},
					{Key: "-ServerPassword=", Label: "Server-Passwort", Format: Prefix},
					{Key: "-AdminPassword=", Label: "Admin-Passwort", Format: Prefix},
				}
			}),
		unrealWindows("astro", "ASTRONEER", "Astro", "AstroServer-Win64-Shipping.exe", 728470, 0, 4096, []PortDef{game(7777)}, "", func(t *Template) {
			file, engine := winConfig("Astro", "AstroServerSettings.ini"), winConfig("Astro", "Engine.ini")
			t.Command = strings.TrimSpace(t.Command)
			t.config(file, settings.Ini, "astro.ini")
			t.Files = append(t.Files, engine)
			t.Init = append(t.Init, initial(engine, "astro-engine.ini"))
			t.PortSettings = []PortSetting{put("PORT", engine, settings.Ini, "URL|Port")}
			t.Note = "Vor dem Start PublicIP (öffentliche IP-Adresse) und OwnerName in den Einstellungen eintragen. Der Server läuft ohne Verschlüsselung. Jeder Spieler braucht deshalb in seiner Engine.ini im Abschnitt [SystemSettings] die Zeile net.AllowEncryption=False."
		}),
		unrealWindows("moria", "Der Herr der Ringe: Return to Moria", "Moria", "MoriaServer-Win64-Shipping.exe", 3349480, 0, 8192,
			[]PortDef{udp("PORT", "Spielport, auch TCP", 7777)}, "", func(t *Template) {
				t.Short, t.Command = "RM", strings.TrimSpace(t.Command)
				t.config("MoriaServerConfig.ini", settings.Ini, "moria.ini")
				t.PortSettings = []PortSetting{put("PORT", "MoriaServerConfig.ini", settings.Ini, "Host|ListenPort")}
				t.Note = "Das Spiel erlaubt bis zu 8 Spieler. Der Einladungscode steht nach dem Start in der Konsole."
			}),
		unrealWindows("moe", "Myth of Empires", "MOE", "MOEServer.exe", 1794810, 50, 16384,
			[]PortDef{game(11888), query(12888), tcp("SHUTDOWNPORT", "Wartungs-Port, nur lokal", 13888)},
			`LargeTerrain_Central_Main -game -server -DataLocalFile -NotCheckServerSteamAuth -LOCALLOGTIMES -PrivateServer -MultiHome=0.0.0.0 "-SessionName={NAME}" -GameServerPVPType=1 -MaxPlayers=50 -MapDifficultyRate=1 -UseACE -EnableVACBan=1 -ServerId=100 -ClusterId=1 -Port={PORT} -QueryPort={QUERYPORT} -bStartShutDownServiceInPrivateServer=1 -ShutDownServiceIP=127.0.0.1 -ShutDownServicePort={SHUTDOWNPORT} -ShutDownServiceKey={SECRET}`, func(t *Template) {
				t.SlotFlag = "-MaxPlayers="
				t.Fields = []Field{
					{Key: "-SessionName=", Label: "Servername im Spiel (Leerzeichen werden zu _)", Format: Prefix},
					{Key: "-GameServerPVPType=", Label: "PvP-Typ (Zahl)", Format: Prefix, Number: true},
					{Key: "-ServerAdminAccounts=", Label: "Admins (Steam-IDs, mit ; getrennt)", Format: Prefix},
					{Key: "-OutAddress=", Label: "Öffentliche IP-Adresse", Format: Prefix},
				}
				t.Note = "Vor dem Start in den Einstellungen die öffentliche IP-Adresse eintragen."
			}),
		unrealWindows("notd", "Night of the Dead", "LF", "LFServer-Win64-Shipping.exe", 1420710, 16, 8192,
			[]PortDef{game(27015), query(27016)}, `?listen -Port={PORT} -QueryPort={QUERYPORT} -console -log --CRASHREPORTS`, func(t *Template) {
				file := "LF/Saved/Config/ServerSettings.ini"
				t.config(file, settings.Ini, "notd.ini")
				t.SlotSetting = slot(file, settings.Ini, "ServerSettings|MaxPlayers")
			}),
		unrealWindows("nos", "No One Survived", "WRSH", "WRSHServer-Win64-Shipping.exe", 2329680, 50, 8192,
			[]PortDef{udp("PORT", "Spielport, auch TCP", 7777), query(27015)}, `-server -log -Port={PORT} -QueryPort={QUERYPORT}`, func(t *Template) {
				file, engine := winConfig("WRSH", "Game.ini"), winConfig("WRSH", "Engine.ini")
				t.config(file, settings.Ini, "nos.ini")
				t.Files = append(t.Files, engine)
				t.Init = append(t.Init, initial(engine, "nos-engine.ini"))
				t.PortSettings = []PortSetting{put("PORT", engine, settings.Ini, "URL|Port"), put("QUERYPORT", engine, settings.Ini, "OnlineSubsystemSteam|GameServerQueryPort")}
				t.SlotSetting = slot(file, settings.Ini, "ServerSetting|MaxPlayers")
			}),
		unrealWindows("gb", "Ground Branch", "GroundBranch", "GroundBranchServer-Win64-Shipping.exe", 476400, 16, 6144,
			[]PortDef{game(7777), query(27015)}, `MultiHome=0.0.0.0 Port={PORT} QueryPort={QUERYPORT} -log`, func(t *Template) {
				file := "GroundBranch/ServerConfig/Server.ini"
				t.config(file, settings.Ini, "gb.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayers")
				t.Note = "Zum Admin wirst du im Spiel: Die Konsole mit ` öffnen und „admin setup“ mit dem Code aus GroundBranch/ServerConfig/AdminSetupPassword.txt eingeben."
			}),
		unrealWindows("mgh", "Midnight Ghost Hunt", "MidnightGhostHunt", "MidnightGhostHuntServer-Win64-Shipping.exe", 1118810, 0, 4096,
			[]PortDef{game(7777), query(27015), udp("BEACONPORT", "Beacon-Port", 7787)},
			`-server -log -port={PORT} -queryport={QUERYPORT} -BeaconPort={BEACONPORT} -multihome=0.0.0.0 -Map=Asylum "-Gamename={NAME}" -Region=Europe -BotDifficulty=Auto`, func(t *Template) {
				t.Fields = []Field{
					{Key: "-Gamename=", Label: "Servername im Spiel (Leerzeichen werden zu _)", Format: Prefix},
					{Key: "-password=", Label: "Server-Passwort", Format: Prefix},
					{Key: "-Map=", Label: "Karte", Format: Prefix},
				}
			}),
		unrealWindows("nll", "No Love Lost", "NoLoveLost", "NoLoveLostServer-Win64-Shipping.exe", 2833050, 0, 4096,
			[]PortDef{game(7777), query(27015)}, `-port={PORT} -queryport={QUERYPORT} "-servername={NAME}" -log`, func(t *Template) {
				t.Init = []proto.InitFile{appIDFile("", "1873120")}
				t.Fields = []Field{{Key: "-servername=", Label: "Servername im Spiel (Leerzeichen werden zu _)", Format: Prefix}}
			}),
		unrealWindows("srup", "StarRupture", "StarRupture", "StarRuptureServerEOS-Win64-Shipping.exe", 3809400, 0, 8192,
			[]PortDef{game(7777), query(27015)}, `-Log -Port={PORT} -QueryPort={QUERYPORT} -RCWebControlDisable -RCWebInterfaceDisable`, func(t *Template) {
				t.Files = []string{"DSSettings.txt"}
				t.Note = "Die Welt legst du nach dem ersten Start im Spiel über die Server-Verwaltung an."
			}),
		unrealWindows("ttw", "TerraTech Worlds", "TT2", "TT2Server-Win64-Shipping.exe", 2533070, 6, 8192, []PortDef{game(7777)}, `-log`, func(t *Template) {
			file := "dedicated_server_config.json"
			t.config(file, settings.JSON, "")
			t.Init = append(t.Init, appIDFile("", "2313330"))
			t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "Port")}
			t.SlotSetting = slot(file, settings.JSON, "SlotCount")
		}),
		unrealWindows("nera", "Voyagers of Nera", "BoatGame", "BoatGameServer-Win64-Shipping.exe", 3937860, 10, 8192,
			[]PortDef{udp("PORT", "Spielport, der folgende gehört dazu", 27700)}, `-log -port={PORT}`, func(t *Template) {
				file := "BoatGame/Saved/PersistedData/CustomConfig/CustomHostServerUserSettings.ini"
				t.config(file, settings.Ini, "nera.ini")
				t.Init = append(t.Init, appIDFile("BoatGame/Binaries/Win64/", "3937860"))
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayers")
			}),
		unrealWindows("windrose", "Windrose", "R5", "WindroseServer-Win64-Shipping.exe", 4129620, 4, 8192,
			[]PortDef{udp("PORT", "Direktverbindung, auch TCP", 7777)}, "-log", func(t *Template) {
				file := "R5/ServerDescription.json"
				t.config(file, settings.JSON, "")
				t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "ServerDescription_Persistent.DirectConnectionServerPort")}
				t.SlotSetting = slot(file, settings.JSON, "ServerDescription_Persistent.MaxPlayerCount")
				t.Note = "Einmal starten und stoppen, danach erscheinen die Einstellungen mit dem Einladungscode. Port und Slots gelten ab dem zweiten Start. Für die Verbindung über IP und Port UseDirectConnection auf true setzen."
			}),
		windows("sw", "Stormworks: Build and Rescue", 1247090, 32, 4096,
			[]PortDef{udp("PORT", "Spielport, die zwei folgenden gehören dazu", 25564)},
			`./server64.exe +server_dir "{WDIR}\server_data"`, func(t *Template) {
				file := "server_data/server_config.xml"
				t.config(file, settings.Attr, "")
				t.PortSettings = []PortSetting{put("PORT", file, settings.Attr, "port")}
				t.SlotSetting = slot(file, settings.Attr, "max_players")
				t.Note = "Einmal starten und stoppen, danach erscheinen die Einstellungen. Port und Slots gelten ab dem zweiten Start."
			}),
		windows("wf2", "Wreckfest 2", 3519390, 0, 4096, []PortDef{udp("PORT", "Spielport, auch TCP", 30100)},
			`./Wreckfest2.exe --server "--save-dir={WDIR}\save"`, func(t *Template) {
				file := "save/server_config.scnf"
				t.LogFile = "server.log"
				t.Files = []string{file, "save/default_loop.becl"}
				t.Init = []proto.InitFile{initial(file, "wf2.json"), appIDFile("", "1203190")}
				t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "net server config[0].game port")}
				t.Fields = []Field{
					in(settings.JSON, file, "net server config[0].name", "Servername im Spiel"),
					in(settings.JSON, file, "net server config[0].description", "Beschreibung"),
					in(settings.JSON, file, "net server config[0].password", "Server-Passwort"),
				}
			}),
		windows("fdry", "FOUNDRY", 2915550, 16, 6144, []PortDef{game(3724), query(27015)},
			`./FoundryDedicatedServer.exe -log`, func(t *Template) {
				t.config("App.cfg", settings.Ini, "foundry.ini")
				t.PortSettings = []PortSetting{put("PORT", "App.cfg", settings.Ini, "server_port"), put("QUERYPORT", "App.cfg", settings.Ini, "server_query_port")}
				t.SlotSetting = slot("App.cfg", settings.Ini, "server_max_players")
			}),
		unrealWindows("snm", "Swords 'n Magic and Stuff", "SNM2020", "SNMASServer-Win64-Shipping.exe", 2058450, 0, 4096,
			[]PortDef{game(7777), query(27015)}, `-port={PORT} -QueryPort={QUERYPORT} -log`, func(t *Template) {
				file := winConfig("SNM2020", "Game.ini")
				t.config(file, settings.Ini, "")
				t.Init = append(t.Init, proto.InitFile{Path: file, CopyFrom: "SNM2020/Content/Docs/Dedicated-Server-Game.ini"})
			}),
		unrealWindows("scum", "SCUM", "SCUM", "SCUMServer.exe", 3792580, 64, 16384,
			[]PortDef{udp("PORT", "Spielport, auch die zwei folgenden", 7777), query(27015)}, `-Port={PORT} -QueryPort={QUERYPORT} -MaxPlayers=64 -log`, func(t *Template) {
				file := winConfig("SCUM", "ServerSettings.ini")
				t.DiskGB, t.SlotFlag, t.NeedsSecret = 25, "-MaxPlayers=", false
				t.config(file, settings.Ini, "")
				t.Files = append(t.Files, winConfig("SCUM", "AdminUsers.ini"), winConfig("SCUM", "WhitelistedUsers.ini"), winConfig("SCUM", "BannedUsers.ini"))
				t.Fields = []Field{
					{Key: "scum.ServerName", Label: "Servername im Spiel", Format: settings.Ini, File: file, Section: "General"},
					{Key: "scum.ServerDescription", Label: "Beschreibung", Format: settings.Ini, File: file, Section: "General"},
					{Key: "scum.ServerPassword", Label: "Server-Passwort", Format: settings.Ini, File: file, Section: "General"},
				}
				t.Note = "Die Einstellungen erscheinen nach dem ersten Start. Zum direkten Beitreten geben Spieler den Spielport plus 2 an, bei 7777 also 7779. Admins stehen mit ihrer SteamID64 in AdminUsers.ini, eine pro Zeile."
			}),
		unrealWindows("icarus", "Icarus", "Icarus", "IcarusServer-Win64-Shipping.exe", 2089300, 8, 12288,
			[]PortDef{game(17777), query(27015)}, `"-SteamServerName={NAME}" -PORT={PORT} -QueryPort={QUERYPORT} "-UserDir={WDIR}\userdata" -Log`, func(t *Template) {
				file := "userdata/Saved/Config/WindowsServer/ServerSettings.ini"
				t.DiskGB, t.LogFile = 20, "userdata/Saved/Logs/Icarus.log"
				t.config(file, settings.Ini, "icarus.ini")
				t.SlotSetting = slot(file, settings.Ini, "MaxPlayers")
				t.Fields = []Field{
					{Key: "-SteamServerName=", Label: "Servername im Spiel", Format: Prefix},
					in(settings.Ini, file, "JoinPassword", "Server-Passwort"),
					in(settings.Ini, file, "AdminPassword", "Admin-Passwort"),
				}
				t.Note = "Höchstens 8 Spieler. Eine Mission legst du nach dem Beitreten im Spiel an. Als Admin meldest du dich im Chat mit /AdminLogin und dem Admin-Passwort an."
			}),
	}
}
