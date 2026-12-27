package games

import (
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Servers that come from their maker and not from Steam.

const (
	cfxCfg      = "server.cfg"
	beamCfg     = "ServerConfig.toml"
	factorioCfg = "server-settings.json"
	vintageCfg  = "data/serverconfig.json"
	hytaleCfg   = "Server/config.json"
)

var platforms = []Template{
	{
		ID: "bedrock", Name: "Minecraft Bedrock", Short: "MB", Color: "#5f8f3a", Source: proto.SourceBedrock,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", 19132)},
		DefaultRAM: 2048, DiskGB: 1,
		Command: "./bedrock_server",
		Env:     []string{"LD_LIBRARY_PATH={DIR}"},
		Console: true, Stop: "stop",
		EULA:     "https://minecraft.net/eula",
		Packages: "sudo apt install libcurl4t64",
		Files:    []string{mcCfg, "allowlist.json", "permissions.json"},
		// New versions switch the allowlist on, then nobody can join. The LAN
		// search uses one fixed port.
		Init:         []proto.InitFile{{Path: mcCfg, Content: "server-name={NAME}\nenable-lan-visibility=false\nallow-list=false\n"}},
		PortSettings: []PortSetting{put("PORT", mcCfg, settings.Ini, "server-port")},
		DefaultSlots: 10, SlotSetting: slot(mcCfg, settings.Ini, "max-players"),
		Query: "PORT", QueryKind: "bedrock",
		Forms:  []Form{{File: mcCfg, Format: settings.Ini}},
		Fields: []Field{{Key: "server-public-ip", Label: "Öffentliche IP-Adresse (nur hinter einem Router oder NAT)", Format: settings.Ini, File: mcCfg, Create: true}},
		Note:   "Für Handy, Konsole und Windows-App. Der Spielport muss für UDP und TCP offen sein. Spieler brauchen ein Microsoft-Konto. Konsolen zeigen eigene Server nicht ohne Weiteres in ihrer Liste an.",
	},
	teamspeak("ts3", "TeamSpeak 3", proto.SourceTeamSpeak,
		"./ts3server default_voice_port={PORT} filetransfer_port={FILEPORT} filetransfer_ip=0.0.0.0 query_port={QUERYPORT} query_protocols=raw license_accepted=1 serveradmin_password={SECRET}",
		tcp("QUERYPORT", "ServerQuery-Port", 10011), "logs"),
	trackmania("trackmania", "Trackmania (2020)", "TM", proto.SourceTrackmania, "UserData/Config/gsw.txt", "UserData/Config/dedicated_cfg.default.txt", "example.txt",
		"Im öffentlichen Netz braucht der Server einen kostenlosen Server-Login. Der Besitzer legt ihn unter trackmania.com/player/dedicated-servers an und trägt ihn in den Einstellungen ein."),
	trackmania("tmnf", "Trackmania Nations Forever", "NF", proto.SourceForever, "GameData/Config/gsw.txt", "GameData/Config/dedicated_cfg.txt", "Nations/NationsGreen.txt",
		"Im öffentlichen Netz braucht der Server den Login eines Forever-Kontos. Mit diesem Konto kann dann nicht gleichzeitig jemand spielen, am besten ein eigenes dafür anlegen. In den Einstellungen lässt sich auch United Forever wählen."),
	farming("ls22", "Landwirtschafts-Simulator 22", "22", "2022", 10822),
	farming("ls25", "Landwirtschafts-Simulator 25", "25", "2025", 10823),
	teamspeak("ts6", "TeamSpeak 6 (Beta)", proto.SourceTeamSpeak6,
		"./tsserver --accept-license --default-voice-port {PORT} --filetransfer-port {FILEPORT} --query-ssh-enable --query-ssh-port {QUERYPORT} --query-ssh-allow-guest=0 --query-admin-password {SECRET}",
		tcp("QUERYPORT", "ServerQuery-Port (SSH)", 10022), "logs"),
	cfx("fivem", "FiveM (GTA V)", "gta5"),
	cfx("redm", "RedM (Red Dead Redemption 2)", "rdr3"),
	{
		ID: "beammp", Name: "BeamMP (BeamNG.drive)", Short: "BM", Color: "#c05a1a", Source: proto.SourceBeamMP,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", 30814)},
		DefaultRAM: 1024, DiskGB: 1,
		Command: "./BeamMP-Server --port={PORT}",
		Console: true, Stop: "exit",
		Files:        []string{beamCfg},
		Init:         []proto.InitFile{initial(beamCfg, "beammp.toml")},
		DefaultSlots: 8, SlotSetting: slot(beamCfg, settings.SQM, "MaxPlayers"),
		Fields: []Field{
			in(settings.SQM, beamCfg, "AuthKey", "AuthKey (keymaster.beammp.com)"),
			in(settings.SQM, beamCfg, "Name", "Servername im Spiel"),
			in(settings.SQM, beamCfg, "Description", "Beschreibung"),
			in(settings.SQM, beamCfg, "Map", "Karte"),
			{Key: "MaxCars", Label: "Autos pro Spieler", Format: settings.SQM, File: beamCfg, Number: true},
			{Key: "Private", Label: "In der Serverliste verstecken", Format: settings.SQM, File: beamCfg, Options: []string{"false|Nein", "true|Ja"}},
		},
		Note: "Vor dem ersten Start trägt der Besitzer in den Einstellungen seinen kostenlosen AuthKey ein. Er bekommt ihn unter keymaster.beammp.com, ein Key gilt für einen Server. Mods kommen als ZIP in den Ordner Resources/Client. Der Spielport muss für UDP und TCP offen sein.",
	},
	{
		ID: "factorio", Name: "Factorio", Short: "FA", Color: "#b5651d", Source: proto.SourceFactorio,
		Ports:      []PortDef{udp("PORT", "Spielport", 34197)},
		DefaultRAM: 2048, DiskGB: 3,
		Command:      "/bin/sh gsw-start.sh --port {PORT} --server-settings server-settings.json --server-adminlist server-adminlist.json",
		Console:      true,
		Files:        []string{factorioCfg, "server-adminlist.json"},
		Init:         []proto.InitFile{initial(factorioCfg, "factorio.json"), {Path: "server-adminlist.json", Content: "[]\n"}},
		DefaultSlots: 10, SlotSetting: slot(factorioCfg, settings.JSON, "max_players"),
		Forms: []Form{{File: factorioCfg, Format: settings.JSON}},
		Fields: []Field{
			in(settings.JSON, factorioCfg, "name", "Servername im Spiel"),
			in(settings.JSON, factorioCfg, "description", "Beschreibung"),
			in(settings.JSON, factorioCfg, "game_password", "Server-Passwort"),
			{Key: "visibility.public", Label: "In der öffentlichen Serverliste zeigen", Format: settings.JSON, File: factorioCfg, Options: []string{"false|Nein", "true|Ja"}},
			in(settings.JSON, factorioCfg, "username", "Factorio-Benutzername (für die Serverliste)"),
			in(settings.JSON, factorioCfg, "token", "Factorio-Token (für die Serverliste)"),
		},
		Note: "Beim ersten Start wird eine Welt angelegt. Eigene Spielstände kommen in den Ordner saves, geladen wird der neueste. Mods kommen als ZIP in den Ordner mods. Für die öffentliche Serverliste trägt der Besitzer seinen Benutzernamen und Token von factorio.com ein, sonst treten Spieler über IP und Port bei.",
	},
	{
		ID: "vintage", Name: "Vintage Story", Short: "VS", Color: "#6b5a3a", Source: proto.SourceVintage,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", 42420)},
		DefaultRAM: 4096, DiskGB: 3,
		Command: "/bin/sh gsw-start.sh --port {PORT}",
		Env:     []string{"DOTNET_ROOT={DIR}/dotnet", "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1"},
		Console: true, Stop: "/stop",
		Files:        []string{vintageCfg},
		PortSettings: []PortSetting{put("PORT", vintageCfg, settings.JSON, "Port")},
		DefaultSlots: 16, SlotSetting: slot(vintageCfg, settings.JSON, "MaxClients"),
		Forms: []Form{{File: vintageCfg, Format: settings.JSON}},
		Fields: []Field{
			in(settings.JSON, vintageCfg, "ServerName", "Servername im Spiel"),
			in(settings.JSON, vintageCfg, "ServerDescription", "Beschreibung"),
			in(settings.JSON, vintageCfg, "Password", "Server-Passwort"),
			in(settings.JSON, vintageCfg, "WelcomeMessage", "Begrüßung"),
			{Key: "AdvertiseServer", Label: "In der öffentlichen Serverliste zeigen", Format: settings.JSON, File: vintageCfg, Options: []string{"false|Nein", "true|Ja"}},
			{Key: "WhitelistMode", Label: "Wer beitreten darf", Format: settings.JSON, File: vintageCfg, Options: []string{"1|Alle", "2|Nur Spieler von der Whitelist"}},
		},
		Note: "Die Einstellungen erscheinen nach dem ersten Start. Slots und Servername gelten ab dem zweiten Start. Mods kommen in den Ordner data/Mods. Zum Admin machst du dich in der Konsole mit /op Spielername, sobald du einmal auf dem Server warst. Der Spielport muss für UDP und TCP offen sein.",
	},
	{
		ID: "hytale", Name: "Hytale", Short: "HY", Color: "#3f7fa6", Source: proto.SourceHytale,
		Ports:      []PortDef{udp("PORT", "Spielport", 5520)},
		DefaultRAM: 6144, DiskGB: 10,
		Command:      "/bin/sh gsw-start.sh --bind 0.0.0.0:{PORT}",
		Env:          []string{"PATH={DIR}/java/bin:/usr/bin:/bin", "JAVA_HOME={DIR}/java", "JDK_JAVA_OPTIONS=-Xmx{HEAP}M"},
		Console:      true,
		Files:        []string{hytaleCfg, "jvm.options", "Server/whitelist.json", "Server/permissions.json"},
		DefaultSlots: 20, SlotSetting: slot(hytaleCfg, settings.JSON, "MaxPlayers"),
		Forms: []Form{{File: hytaleCfg, Format: settings.JSON}},
		Fields: []Field{
			in(settings.JSON, hytaleCfg, "ServerName", "Servername im Spiel"),
			in(settings.JSON, hytaleCfg, "MOTD", "Begrüßung"),
			in(settings.JSON, hytaleCfg, "Password", "Server-Passwort"),
		},
		Note: "Der Besitzer braucht ein Hytale-Konto mit dem Spiel. Beim ersten Start in der Konsole /auth login device eingeben, die angezeigte Adresse öffnen und sich anmelden, danach /update setup. Das lädt das Spiel. Steht der Server danach, ihn noch einmal starten. Updates lädt später /update download, danach /update apply --confirm.",
	},
}

// trackmania is one of the two games. Maps and modes have their own page.
func trackmania(id, name, short, source, cfg, from, list, note string) Template {
	field := func(key, label string) Field { return in(settings.Elem, cfg, key, label) }
	t := Template{
		ID: id, Name: name, Short: short, Color: "#0f7f5f", Source: source,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", 2350)},
		DefaultRAM: 1024, DiskGB: 2,
		Command: "/bin/sh gsw-start.sh",
		RCON:    "trackmania", QueryKind: "trackmania",
		Files:        []string{cfg, proto.TrackMaps(source) + "/MatchSettings/gsw.txt"},
		Init:         []proto.InitFile{{Path: cfg, CopyFrom: from}, {Path: proto.TrackMaps(source) + "/MatchSettings/gsw.txt", CopyFrom: proto.TrackMaps(source) + "/MatchSettings/" + list}},
		PortSettings: []PortSetting{put("PORT", cfg, settings.Elem, "system_config>server_port")},
		DefaultSlots: 32, SlotSetting: slot(cfg, settings.Elem, "server_options>max_players"),
		Fields: []Field{
			field("masterserver_account>login", "Server-Login"),
			field("masterserver_account>password", "Passwort des Server-Logins"),
			field("server_options>name", "Servername im Spiel"),
			field("server_options>comment", "Beschreibung"),
			field("server_options>password", "Server-Passwort"),
			field("server_options>password_spectator", "Passwort für Zuschauer"),
			number("server_options>max_spectators", "Höchstzahl Zuschauer", settings.Elem, cfg),
			{Key: "server_options>hide_server", Label: "In der Serverliste", Format: settings.Elem, File: cfg, Options: []string{"0|Zeigen", "1|Verstecken"}},
			{Key: "server_options>ladder_mode", Label: "Punkte für die Rangliste", Format: settings.Elem, File: cfg, Options: []string{"forced|Ja", "inactive|Nein"}},
		},
		Note: note + " Ohne Login läuft der Server nur im lokalen Netz. Maps, Modus, Zeitlimit und Spieler verwaltest du im Reiter „Maps und Modi“, Texte, Buttons, Musik und Rekorde im Reiter „Extras“. Der Spielport muss für UDP und TCP offen sein.",
	}
	if source == proto.SourceForever {
		t.Ports = append(t.Ports, tcp("P2PPORT", "Übertragung von Maps und Fahrzeugen", 3450))
		t.PortSettings = append(t.PortSettings, put("P2PPORT", cfg, settings.Elem, "system_config>server_p2p_port"))
		t.Fields = append(t.Fields, field("masterserver_account>validation_key", "Validierungsschlüssel (die letzten 3 Zeichen des Spielschlüssels, nur für United)"),
			Field{Key: "system_config>packmask", Label: "Spiel", Format: settings.Elem, File: cfg, Options: []string{"stadium|Nations Forever (kostenlos)", "united|United Forever"}})
	}
	return t
}

// farming is a Farming Simulator. The owner uploads the game and enters the key.
func farming(id, name, short, year string, port int) Template {
	return Template{
		ID: id, Name: name, Short: short, Color: "#5b7f2b", Source: proto.SourceGiants,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", port), tcp("WEBPORT", "Weboberfläche des Spiels", port+100), tcp("TLSPORT", "Weboberfläche mit HTTPS", port+200)},
		DefaultRAM: 8192, DiskGB: 120, Screen: true, NeedsSecret: true,
		Command:      "/bin/sh gsw-start.sh " + year + " -port {PORT} -web {WEBPORT} -tls {TLSPORT} -slots {SLOTS} -user admin -password {SECRET} -key auto",
		DefaultSlots: 16,
		Packages:     "sudo apt install xvfb 7zip libfontconfig1",
		Fields: []Field{
			arg("-user", "Benutzername der Weboberfläche des Spiels"),
			arg("-password", "Passwort der Weboberfläche (8 bis 16 Zeichen)"),
			{Key: "-key", Label: "Produktschlüssel", Format: Arg, Options: []string{"auto|Beim ersten Start abfragen", "immer|Beim nächsten Start neu abfragen", "nie|Nicht abfragen"}},
		},
		Note: "Der Besitzer braucht eine eigene Lizenz von GIANTS für den Server, die Steam-Version geht nicht. Er lädt den Installer in den Ordner ls-installer und gibt den Key im Reiter „Bildschirm“ ein. Höchstens 16 Spieler. Servername, Karte und Mods stellst du in der Weboberfläche des Spiels ein, ihr Port steht im Startbefehl hinter -web.",
	}
}

func teamspeak(id, name, source, command string, query PortDef, logs string) Template {
	return Template{
		ID: id, Name: name, Short: "TS", Color: "#2f5fa8", Source: source,
		Ports:      []PortDef{udp("PORT", "Sprachport", 9987), tcp("FILEPORT", "Dateitransfer", 30033), query},
		DefaultRAM: 1024, DiskGB: 1,
		Command:     command,
		Env:         []string{"LD_LIBRARY_PATH={DIR}"},
		NeedsSecret: true,
		EULA:        "https://www.teamspeak.com/en/privacy-and-terms/",
		Note: "Beim ersten Start steht in der Konsole ein Berechtigungsschlüssel (token). Wer ihn in TeamSpeak eingibt, wird Administrator. Er steht danach auch im Ordner " + logs + ". " +
			"Name, Passwort und Slots stellst du in TeamSpeak selbst ein. Ohne Lizenz von TeamSpeak sind bis zu 32 Plätze erlaubt. Den Sprachport übernimmt TeamSpeak nur beim ersten Start.",
	}
}

func cfx(id, name, game string) Template {
	field := func(key, label string) Field { return in(settings.Cfg, cfxCfg, key, label) }
	return Template{
		ID: id, Name: name, Short: name[:1] + "M", Color: "#8a4a1f", Source: proto.SourceFiveM,
		Ports:      []PortDef{udp("PORT", "Spielport, auch TCP", 30120)},
		DefaultRAM: 4096, DiskGB: 2,
		Command: `./alpine/opt/cfx-server/ld-musl-x86_64.so.1 --library-path "{DIR}/alpine/usr/lib/v8/:{DIR}/alpine/lib/:{DIR}/alpine/usr/lib/" -- ./alpine/opt/cfx-server/FXServer +set citizen_dir {DIR}/alpine/opt/cfx-server/citizen/ ` +
			`+set gamename ` + game + ` +endpoint_add_tcp "0.0.0.0:{PORT}" +endpoint_add_udp "0.0.0.0:{PORT}" +exec server.cfg`,
		Console: true, Stop: "quit",
		EULA:         "https://fivem.net/terms",
		Files:        []string{cfxCfg},
		Init:         []proto.InitFile{initial(cfxCfg, "cfx.cfg")},
		DefaultSlots: 48, SlotSetting: slot(cfxCfg, settings.Cfg, "sv_maxclients"),
		Query: "PORT", QueryKind: "fivem",
		Fields: []Field{
			field("sv_licenseKey", "Lizenzschlüssel (portal.cfx.re)"),
			field("sv_hostname", "Servername im Spiel"),
			field("sv_projectName", "Projektname"),
			field("sv_projectDesc", "Beschreibung"),
			field("locale", "Sprache, zum Beispiel de-DE"),
			field("steam_webApiKey", "Steam-Web-API-Schlüssel (none = ohne)"),
			field("rcon_password", "RCON-Passwort"),
		},
		Note: "Vor dem ersten Start in den Einstellungen den kostenlosen Lizenzschlüssel eintragen, du bekommst ihn unter portal.cfx.re. Eigene Ressourcen kommen in den Ordner resources und werden in der server.cfg mit ensure eingeschaltet.",
	}
}
