package games

import (
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Survival games from Steam that LinuxGSM does not know, and servers from
// GitHub and from their communities.

func noYes(format, file, key, label string) Field {
	return Field{Key: key, Label: label, Format: format, File: file, Options: []string{"false|Nein", "true|Ja"}}
}

func maker(id, name, short, source string, slots int, ports []PortDef, command string, change func(*Template)) Template {
	t := Template{ID: id, Name: name, Short: short, Color: "#7a4a5e", Source: source, Ports: ports,
		DefaultRAM: 2048, DiskGB: 2, DefaultSlots: slots, Command: command, Console: true}
	change(&t)
	return t
}

func community() []Template {
	prefix := func(key, label string) Field { return Field{Key: key, Label: label, Format: Prefix} }
	return []Template{
		simple("romestead", "Romestead", 4763510, 8, []PortDef{game(8050)}, "dotnet Server.dll", func(t *Template) {
			t.config("config.json", settings.JSON, "romestead.json")
			t.Env = []string{"DOTNET_CLI_TELEMETRY_OPTOUT=1", "LD_LIBRARY_PATH={DIR}:{DIR}/linux64"}
			t.Stop, t.NeedsSecret = "stop", false
			t.Packages = "sudo apt install dotnet-runtime-8.0"
			t.PortSettings = []PortSetting{put("PORT", "config.json", settings.JSON, "Port")}
			t.SlotSetting = slot("config.json", settings.JSON, "MaxPlayers")
			t.Fields = []Field{
				in(settings.JSON, "config.json", "Password", "Server-Passwort"),
				in(settings.JSON, "config.json", "AutoStartWorldName", "Welt, die geladen wird (leer = neue Welt)"),
				number("AutoCreateWorldSize", "Größe der neuen Welt (1 = normal)", settings.JSON, "config.json"),
				noYes(settings.JSON, "config.json", "EnableCheats", "Cheats erlauben"),
			}
			t.Note = "Das Spiel ist für höchstens 8 Spieler gedacht. Der Befehl stop speichert und beendet den Server."
		}),
		simple("vein", "VEIN", 2131400, 16, []PortDef{game(7777), query(27015)}, "./Vein/Binaries/Linux/VeinServer-Linux-Test -Port={PORT} -QueryPort={QUERYPORT} -log", func(t *Template) {
			file := "Vein/Saved/Config/LinuxServer/Game.ini"
			t.Short, t.Query, t.Console, t.NeedsSecret, t.DiskGB = "VN", "QUERYPORT", false, false, 10
			t.config(file, settings.Ini, "vein.ini")
			t.PortSettings = []PortSetting{put("PORT", file, settings.Ini, "URL|Port"), put("QUERYPORT", file, settings.Ini, "OnlineSubsystemSteam|GameServerQueryPort")}
			t.SlotSetting = slot(file, settings.Ini, "/Script/Engine.GameSession|MaxPlayers")
			session := func(key, label string) Field {
				f := in(settings.Ini, file, key, label)
				f.Section = "/Script/Vein.VeinGameSession"
				return f
			}
			public := session("bPublic", "In der Serverliste zeigen")
			public.Options = []string{"True|Ja", "False|Nein"}
			t.Fields = []Field{session("ServerName", "Servername im Spiel"), session("ServerDescription", "Beschreibung"), session("Password", "Server-Passwort"), public}
			t.Note = "Admins trägst du im Config-Editor im Abschnitt [/Script/Vein.VeinGameSession] mit SuperAdminSteamIDs=SteamID64 ein, eine Zeile pro Admin."
		}),
		simple("nightingale", "Nightingale", 3796810, 6, []PortDef{game(7777)},
			`./NWX/Binaries/Linux/NWXServer-Linux-Shipping -port={PORT} -multihome=0.0.0.0 -ini:Game:[/Script/Engine.GameSession]:MaxPlayers=6 -ini:ServerSettings:[/Script/NWX.NWXServerSettings]:AdminPassword={SECRET} -ini:ServerSettings:[/Script/NWX.NWXServerSettings]:StartingDifficulty=easy`, func(t *Template) {
				const set = "-ini:ServerSettings:[/Script/NWX.NWXServerSettings]:"
				file := "NWX/Config/ServerSettings.ini"
				t.Short, t.Console, t.DefaultRAM, t.DiskGB = "NG", false, 8192, 20
				t.config(file, settings.Ini, "")
				t.Init = []proto.InitFile{{Path: file, CopyFrom: "NWX/Config/ExampleServerSettings.ini"}}
				t.SlotFlag = "-ini:Game:[/Script/Engine.GameSession]:MaxPlayers="
				difficulty := prefix(set+"StartingDifficulty=", "Schwierigkeit am Anfang")
				difficulty.Options = []string{"easy|Leicht", "medium|Mittel", "hard|Schwer", "extreme|Extrem"}
				t.Fields = []Field{prefix(set+"Password=", "Server-Passwort"), prefix(set+"AdminPassword=", "Admin-Passwort"), difficulty}
				t.Note = "Empfohlen sind höchstens 6 Spieler."
			}),
		simple("smalland", "Smalland: Survive the Wilds", 808040, 0, []PortDef{game(7777)},
			`./SMALLAND/Binaries/Linux/SMALLANDServer-Linux-Shipping SMALLAND '/Game/Maps/WorldGame/WorldGame_Smalland?SERVERNAME="{NAME}"?WORLDNAME="World"?lengthofdayseconds=1800?lengthofseasonseconds=10800?creaturehealthmodifier=100?creaturedamagemodifier=100?nourishmentlossmodifier=100?falldamagemodifier=100' -ini:Engine:[EpicOnlineServices]:DeploymentId=50f2b148496e4cbbbdeefbecc2ccd6a3 -ini:Engine:[EpicOnlineServices]:DedicatedServerClientId=xyza78918KT08TkA6emolUay8yhvAAy2 -ini:Engine:[EpicOnlineServices]:DedicatedServerClientSecret=aN2GtVw7aHb6hx66HwohNM+qktFaO3vtrLSbGdTzZWk -ini:Engine:[EpicOnlineServices]:DedicatedServerPrivateKey= -port={PORT} -NOSTEAM -log`, func(t *Template) {
				t.Console, t.NeedsSecret, t.DefaultRAM, t.DiskGB = false, false, 8192, 15
				t.Note = "Die Regeln stehen im Startbefehl hinter der Karte, mit ? getrennt. Möglich sind auch ?PASSWORD=\"geheim\", ?FRIENDLYFIRE, ?PEACEFULMODE, ?KEEPINVENTORY, ?NODETERIORATION und ?PRIVATE. Der Server steht in der Serverliste des Spiels."
			}),
		windows("aska", "ASKA", 3246670, 0, 8192, []PortDef{game(7777), query(27015)}, `./AskaServer.exe -propertiesPath "{WDIR}\gsw-aska.txt"`, func(t *Template) {
			const file = "gsw-aska.txt"
			field := func(key, label string) Field { return in(settings.Ini, file, key, label) }
			t.NeedsSecret, t.Query, t.DiskGB = false, "", 10
			t.config(file, settings.Ini, "aska.txt")
			t.Env = []string{"SteamAppId=1898300"}
			t.Init = append(t.Init, appIDFile("", "1898300"))
			t.PortSettings = []PortSetting{put("PORT", file, settings.Ini, "steam game port"), put("QUERYPORT", file, settings.Ini, "steam query port")}
			t.Fields = []Field{
				field("authentication token", "Game-Server-Login-Token (nötig, für App-ID 1898300)"),
				field("display name", "Name in der Serverliste"),
				field("password", "Server-Passwort"),
				field("region", "Region, zum Beispiel europe"),
				noYes(settings.Ini, file, "keep server world alive", "Welt läuft ohne Spieler weiter"),
				field("save id", "Spielstand, der geladen wird"),
				{Key: "mode", Label: "Modus", Format: settings.Ini, File: file, Options: []string{"normal|Normal", "custom|Eigene Regeln"}},
			}
			t.Note = "Höchstens 4 Spieler. Vor dem ersten Start legt der Besitzer unter steamcommunity.com/dev/managegameservers einen Token für die App-ID 1898300 an und trägt ihn in den Einstellungen ein."
		}),
		windows("sunkenland", "Sunkenland", 2667530, 8, 6144, []PortDef{udp("PORT", "Spielport, auch TCP", 29000), query(29002)},
			`./Sunkenland-DedicatedServer.exe -nographics -batchmode -worldGuid fehlt -region eu -maxPlayerCapacity 8 -port {PORT} -queryport {QUERYPORT}`, func(t *Template) {
				t.SlotFlag, t.Query, t.NeedsSecret = "-maxPlayerCapacity", "", false
				t.Fields = []Field{arg("-worldGuid", "Kennung der Welt (der Teil hinter ~ im Ordnernamen)"), arg("-password", "Server-Passwort (höchstens 8 Zeichen)"), arg("-region", "Region, zum Beispiel eu, us oder asia")}
				t.Note = "3 bis 15 Spieler. Der Server legt keine Welt an. Der Besitzer erstellt sie im Spiel und startet diesen Server einmal. Danach lädt er den Ordner der Welt nach .wine/drive_c/users/…/AppData/LocalLow/Vector3 Studio/Sunkenland/Worlds hoch und trägt ihre Kennung in den Einstellungen ein. Auf dem PC liegt sie unter AppData/LocalLow/Vector3 Studio/Sunkenland/Worlds."
			}),

		maker("tmodloader", "tModLoader (Terraria mit Mods)", "TL", proto.SourceTModLoader, 8, []PortDef{tcp("PORT", "Spielport", 7777)},
			`./dotnet/dotnet tModLoader.dll -server -config gsw-server.txt -nosteam -tmlsavedirectory "{DIR}/saves"`, func(t *Template) {
				const file = "gsw-server.txt"
				t.DefaultRAM, t.DiskGB, t.Stop = 4096, 3, "exit"
				t.Env = []string{"DOTNET_ROOT={DIR}/dotnet", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1", "DOTNET_SYSTEM_GLOBALIZATION_PREDEFINED_CULTURES_ONLY=0"}
				t.config(file, settings.Ini, "tmodloader.txt")
				t.Files = append(t.Files, "saves/Mods/enabled.json")
				t.PortSettings = []PortSetting{put("PORT", file, settings.Ini, "port")}
				t.SlotSetting = slot(file, settings.Ini, "maxplayers")
				t.Fields = []Field{
					in(settings.Ini, file, "password", "Server-Passwort"), in(settings.Ini, file, "motd", "Begrüßung"),
					in(settings.Ini, file, "world", "Datei der Welt"),
					{Key: "autocreate", Label: "Größe einer neuen Welt", Format: settings.Ini, File: file, Options: []string{"1|Klein", "2|Mittel", "3|Groß"}},
					{Key: "difficulty", Label: "Schwierigkeit einer neuen Welt", Format: settings.Ini, File: file, Options: []string{"0|Klassisch", "1|Experte", "2|Meister", "3|Reise"}},
				}
				t.Note = "Mods (.tmod) kommen in den Ordner saves/Mods und werden dort in der Datei enabled.json eingeschaltet, zum Beispiel [\"BossChecklist\"]. Beides kopierst du am einfachsten aus deinem eigenen tModLoader-Ordner. Die erste Welt braucht einige Minuten."
			}),
		maker("luanti", "Luanti (früher Minetest)", "LU", proto.SourceLuanti, 15, []PortDef{game(30000)},
			"./bin/luantiserver --config minetest.conf --world worlds/welt --gameid minetest_game --port {PORT}", func(t *Template) {
				const file = "minetest.conf"
				t.Console = false
				t.Packages = "sudo apt install libcurl4t64 libsqlite3-0 libncursesw6"
				t.config(file, settings.Ini, "luanti.conf")
				t.PortSettings = []PortSetting{put("PORT", file, settings.Ini, "port")}
				t.SlotSetting = slot(file, settings.Ini, "max_users")
				t.Fields = []Field{
					in(settings.Ini, file, "server_name", "Servername im Spiel"), in(settings.Ini, file, "server_description", "Beschreibung"),
					in(settings.Ini, file, "motd", "Begrüßung"), in(settings.Ini, file, "name", "Name des Administrators im Spiel"),
					in(settings.Ini, file, "default_password", "Passwort für neue Spieler"),
					noYes(settings.Ini, file, "server_announce", "In der öffentlichen Serverliste zeigen"),
					noYes(settings.Ini, file, "creative_mode", "Kreativmodus"), noYes(settings.Ini, file, "enable_pvp", "Spieler können sich angreifen"),
					arg("--gameid", "Spiel (Name des Ordners unter games)"),
				}
				t.Note = "Dabei ist das Grundspiel Minetest Game. Andere Spiele, zum Beispiel VoxeLibre, gibt es unter content.luanti.org. Sie kommen entpackt in den Ordner games, Mods in den Ordner mods. Für ein anderes Spiel braucht es eine neue Welt."
			}),
		maker("openmp", "open.mp (GTA San Andreas, SA-MP)", "OM", proto.SourceOpenMP, 50, []PortDef{udp("PORT", "Spielport, auch TCP", 7777)}, "./omp-server", func(t *Template) {
			const file = "config.json"
			t.DefaultRAM, t.Stop = 1024, "exit"
			t.Packages = i386 + "libstdc++6:i386 libatomic1:i386"
			t.config(file, settings.JSON, "")
			t.PortSettings = []PortSetting{put("PORT", file, settings.JSON, "network.port"), put("PORT", file, settings.JSON, "artwork.port")}
			t.SlotSetting = slot(file, settings.JSON, "max_players")
			t.Fields = []Field{
				in(settings.JSON, file, "name", "Servername im Spiel"), in(settings.JSON, file, "password", "Server-Passwort"),
				in(settings.JSON, file, "pawn.main_scripts[0]", "Spielmodus (Datei im Ordner gamemodes ohne .amx)"),
				in(settings.JSON, file, "language", "Sprache"), in(settings.JSON, file, "website", "Webseite"),
				noYes(settings.JSON, file, "announce", "In der öffentlichen Serverliste zeigen"),
				noYes(settings.JSON, file, "network.allow_037_clients", "Spieler mit SA-MP 0.3.7 erlauben"),
			}
			t.Note = "Dabei sind drei Beispiel-Modi: gungame, derby und simpletdm. Eigene Modi kommen als .amx in den Ordner gamemodes, Plugins in den Ordner plugins. Der Spielport muss für UDP und TCP offen sein."
		}),
		maker("mta", "Multi Theft Auto (GTA San Andreas)", "MT", proto.SourceMTA, 32,
			[]PortDef{game(22003), tcp("HTTPPORT", "Downloads für Spieler", 22005)}, "./mta-server64 -n -t", func(t *Template) {
				const file = "mods/deathmatch/mtaserver.conf"
				t.Stop = "shutdown"
				t.Packages = "sudo apt install libncursesw6"
				t.Files = []string{file, "mods/deathmatch/acl.xml"}
				t.PortSettings = []PortSetting{put("PORT", file, settings.Elem, "serverport"), put("HTTPPORT", file, settings.Elem, "httpport")}
				t.SlotSetting = slot(file, settings.Elem, "maxplayers")
				t.Fields = []Field{
					in(settings.Elem, file, "servername", "Servername im Spiel"), in(settings.Elem, file, "password", "Server-Passwort"),
					{Key: "ase", Label: "In der öffentlichen Serverliste zeigen", Format: settings.Elem, File: file, Options: []string{"1|Ja", "0|Nein"}},
				}
				t.Note = "Der Port für die Serverliste ist immer der Spielport plus 123. Ressourcen kommen in den Ordner mods/deathmatch/resources. Welche beim Start laufen, steht in der mtaserver.conf. Ein Admin-Konto legst du in der Konsole mit addaccount Name Passwort an und trägst es in der acl.xml in der Gruppe Admin ein."
			}),
		callOfDuty("cod4", "Call of Duty 4: Modern Warfare", "C4", proto.SourceCoD4),
		callOfDuty("codwaw", "Call of Duty: World at War", "WW", proto.SourceCoDWaW),
		battlefield("bf1942", "Battlefield 1942", "42", proto.SourceBF1942, "./bf1942_lnxded.static", "bf1942", 14567, 23000),
		battlefield("bf2", "Battlefield 2", "B2", proto.SourceBF2, "./bin/amd-64/bf2", "bf2", 16567, 29900),
		battlefield("bfv", "Battlefield Vietnam", "BV", proto.SourceBFV, "./bfv_linded.static", "bfvietnam", 15567, 23000),
		maker("titans", "Path of Titans", "PT", proto.SourceTitans, 50, []PortDef{udp("PORT", "Spielport, die vier folgenden gehören dazu, auch TCP", 7777)},
			`/bin/sh gsw-start.sh -token fehlt -name "{NAME}" -map Island -slots {SLOTS} -port {PORT} -database Local`, func(t *Template) {
				file := "server/PathOfTitans/Saved/Config/LinuxServer/Game.ini"
				t.DefaultRAM, t.DiskGB, t.Console = 8192, 30, false
				t.config(file, settings.Ini, "")
				t.Fields = []Field{arg("-token", "Hosting-Token"), arg("-name", "Servername im Spiel (höchstens 25 Zeichen)"), arg("-map", "Karte (Island, Panjura, Gondwa oder Riparia)")}
				t.Note = "Der Besitzer braucht ein Alderon-Konto mit dem Spiel. Vor dem ersten Start erstellt er unter alderongames.com/oauth/hosting-token einen Token und trägt ihn in den Einstellungen ein. Beim Start lädt der Server das Spiel und seine Updates selbst. Höchstens 200 Spieler. Passwort und weitere Regeln stehen in der Game.ini."
			}),
	}
}

// callOfDuty is a server from the time before Steam had servers. CoD4x replaces
// the server of Call of Duty 4.
func callOfDuty(id, name, short, source string) Template {
	const file = "main/server.cfg"
	program, first, team := "./cod4x18_dedrun", "mp_crossfire", "war"
	if id == "codwaw" {
		program, first, team = "./codwaw_lnxded", "mp_castle", "tdm"
	}
	return maker(id, name, short, source, 20, []PortDef{game(28960)}, program+` +set fs_homepath "{DIR}" +set sv_punkbuster 0 +set dedicated 2 +set net_port {PORT} +set sv_maxclients 20 +exec server.cfg +map `+first, func(t *Template) {
		t.Color, t.DiskGB, t.NeedsSecret, t.Stop = "#4a5232", 4, true, "quit"
		t.Confirm = "Ich besitze " + name + ". Der Server benutzt Dateien des Spiels, und Activision verlangt dafür ein gekauftes Exemplar."
		t.SlotFlag, t.Query, t.QueryKind = "sv_maxclients", "PORT", "quake"
		t.Env = []string{"TERM=dumb"} // no line editing in the console
		t.config(file, settings.Cfg, id+".cfg")
		t.Fields = []Field{
			in(settings.Cfg, file, "sv_hostname", "Servername im Spiel"), in(settings.Cfg, file, "g_password", "Server-Passwort"),
			{Key: "g_gametype", Label: "Spielart", Format: settings.Cfg, File: file, Options: []string{team + "|Team-Deathmatch", "dm|Jeder gegen jeden", "sd|Suchen und Zerstören", "dom|Herrschaft", "koth|Hauptquartier", "sab|Sabotage"}},
			in(settings.Cfg, file, "sv_mapRotation", "Karten der Reihe nach"),
			arg("+map", "Startkarte"),
		}
		if id == "cod4" {
			t.Fields = append(t.Fields, in(settings.Cfg, file, "sv_authtoken", "Token für die Serverliste von CoD4x"),
				Field{Key: "sv_authorizemode", Label: "Nur gekaufte Spiele zulassen", Format: settings.Cfg, File: file, Options: []string{"1|Ja", "-1|Nein"}})
			t.Note = "Der Server läuft mit CoD4x, das der Spieler beim ersten Beitritt automatisch bekommt. In der Serverliste steht er erst mit einem kostenlosen Token von cod4master.cod4x.ovh, ohne Token geht der Beitritt über die Adresse. Mods kommen in den Ordner Mods, eigene Karten in usermaps."
		} else {
			t.DiskGB = 9
			t.Fields = append(t.Fields, Field{Key: "dedicated", Label: "Reichweite", Format: Arg, Options: []string{"2|Internet", "1|Lokales Netz"}})
			t.Note = "Der Server hat Version 1.7, die Spieler brauchen dieselbe. Das Entpacken kann eine Viertelstunde dauern. Steht beim Start „Dedicated server authentication failure“ in der Konsole, ist der Anmeldedienst von Activision nicht erreichbar. Dann hilft die Reichweite „Lokales Netz“. Der Beitritt geht über die Konsole des Spiels mit connect ADRESSE:PORT."
		}
	})
}

// battlefield is one of the servers that EA gave away without the game.
func battlefield(id, name, short, source, program, mod string, port, query int) Template {
	dir := "mods/" + mod + "/settings/"
	file := dir + "serversettings.con"
	return maker(id, name, short, source, 32, []PortDef{game(port), udp("QUERYPORT", "Abfrage-Port", query)}, program, func(t *Template) {
		t.Color, t.DiskGB, t.DefaultRAM = "#5a4a2e", 1, 1024
		t.Confirm = "Ich nutze den Server privat und nicht gewerblich. Das verlangt die Lizenz von EA, die danach im Ordner readmes liegt."
		t.Query, t.QueryKind = "QUERYPORT", "gamespy"
		t.config(file, settings.Cfg, id+".con")
		t.Files = append(t.Files, dir+"maplist.con")
		set := func(name, key string) { t.PortSettings = append(t.PortSettings, put(name, file, settings.Cfg, key)) }
		num := func(key, label string) Field { return number(key, label, settings.Cfg, file) }
		const maps = "Die Karten stehen im Config-Editor in der Datei maplist.con, eine pro Zeile. "
		if id == "bf2" {
			t.RCON = "bf2"
			t.Env = []string{"LD_LIBRARY_PATH={DIR}/bin/amd-64:{DIR}/lib/x86_64-linux-gnu", "LD_PRELOAD={DIR}/bin/amd-64/libbf2hub.so", "TERM=dumb"}
			t.Files = append(t.Files, "admin/default.cfg")
			t.Init = append(t.Init, initial(dir+"maplist.con", "bf2-maps.con"), initial("admin/default.cfg", "bf2-rcon.cfg"))
			t.Ports = append(t.Ports, udp("VOIPPORT", "Sprachchat", 55125), udp("VOICEPORT", "Sprachchat, zweiter Port", 55124))
			set("PORT", "sv.serverPort")
			set("QUERYPORT", "sv.gameSpyPort")
			set("VOIPPORT", "sv.voipServerPort")
			set("VOICEPORT", "sv.voipBFServerPort")
			t.SlotSetting = slot(file, settings.Cfg, "sv.maxPlayers")
			t.Fields = []Field{
				in(settings.Cfg, file, "sv.serverName", "Servername im Spiel"), in(settings.Cfg, file, "sv.password", "Server-Passwort"),
				{Key: "sv.internet", Label: "Serverliste", Format: settings.Cfg, File: file, Options: []string{"1|Bei BF2Hub anmelden", "0|Nur lokales Netz"}},
				num("sv.numPlayersNeededToStart", "Spieler bis zum Start der Runde"), num("sv.roundsPerMap", "Runden je Karte"), num("sv.timeLimit", "Spielzeit in Minuten (0 = ohne Grenze)"),
				num("sv.ticketRatio", "Tickets in Prozent"), num("sv.spawnTime", "Wartezeit bis zum Einstieg in Sekunden"), num("sv.soldierFriendlyFire", "Schaden an eigenen Soldaten in Prozent"),
			}
			t.Note = maps + "Der Server meldet sich bei BF2Hub, dem Ersatz für die abgeschalteten Listen von GameSpy. Spieler brauchen dafür das Programm von www.bf2hub.com."
			return
		}
		t.Console = false
		t.Env = []string{"LD_LIBRARY_PATH={DIR}", "TERM=dumb"}
		set("PORT", "game.serverPort")
		set("QUERYPORT", "game.gameSpyPort")
		set("QUERYPORT", "game.gameSpyLANPort")
		if id == "bf1942" {
			t.Init = append(t.Init, initial(dir+"maplist.con", "bf1942-maps.con"))
			t.Ports = append(t.Ports, udp("ASEPORT", "Zweiter Abfrage-Port", 14690))
			set("ASEPORT", "game.ASEPort")
		}
		t.SlotSetting = slot(file, settings.Cfg, "game.serverMaxPlayers")
		t.Fields = []Field{
			in(settings.Cfg, file, "game.serverName", "Servername im Spiel"), in(settings.Cfg, file, "game.serverPassword", "Server-Passwort"),
			{Key: "game.serverInternet", Label: "Reichweite", Format: settings.Cfg, File: file, Options: []string{"1|Internet", "0|Lokales Netz"}},
			num("game.serverNumberOfRounds", "Runden je Karte"), num("game.serverGameTime", "Spielzeit in Minuten (0 = ohne Grenze)"), num("game.serverTicketRatio", "Tickets in Prozent"),
			num("game.serverSpawnTime", "Wartezeit bis zum Einstieg in Sekunden"), num("game.serverSoldierFriendlyFire", "Schaden an eigenen Soldaten in Prozent"),
		}
		t.Note = maps + "Der Server hat keine Konsole. Die alten Serverlisten von GameSpy gibt es nicht mehr, deshalb treten Spieler am sichersten über die Adresse bei."
	})
}
