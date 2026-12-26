package games

import (
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

const (
	cs2Cfg   = "game/csgo/cfg/server.cfg"
	rustCfg  = "server/{ID}/cfg/server.cfg"
	sdtdCfg  = "serverconfig.xml"
	palCfg   = "Pal/Saved/Config/LinuxServer/PalWorldSettings.ini"
	gmodCfg  = "garrysmod/cfg/server.cfg"
	tf2Cfg   = "tf/cfg/server.cfg"
	zedCfg   = "Zomboid/Server/server.ini"
	arkCfg   = "ShooterGame/Saved/Config/LinuxServer/GameUserSettings.ini"
	arkGame  = "ShooterGame/Saved/Config/LinuxServer/Game.ini"
	dayzCfg  = "serverDZ.cfg"
	armaCfg  = "server.cfg"
	yesNo    = "true|Ja"
	noOption = "false|Nein"
)

func arg(flag, label string) Field { return Field{Key: flag, Label: label, Format: "arg"} }

func number(key, label, format, file string) Field {
	return Field{Key: key, Label: label, Format: format, File: file, Number: true}
}

func in(format, file, key, label string) Field {
	return Field{Key: key, Label: label, Format: format, File: file}
}

func ark(key, label string) Field {
	return Field{Key: key, Label: label, Format: settings.Ini, File: arkCfg, Section: "ServerSettings", Create: true}
}

var sourceFields = func(file string) []Field {
	return []Field{
		arg("+sv_setsteamaccount", "Game-Server-Login-Token"),
		arg("+map", "Startkarte"),
		in(settings.Cfg, file, "hostname", "Name in der Serverliste"),
		in(settings.Cfg, file, "sv_password", "Server-Passwort"),
		in(settings.Cfg, file, "rcon_password", "RCON-Passwort"),
	}
}

// more holds the templates added in the second stage. Start parameters follow
// the Linux configurations of LinuxGSM.
var more = []Template{
	{
		ID: "7dtd", Name: "7 Days to Die", Short: "7D", Color: "#7a4a2b", AppID: 294420,
		Ports:      []PortDef{{"PORT", "Spielport (TCP und UDP, die zwei folgenden gehören dazu)", "udp", 26900}},
		DefaultRAM: 8192, DiskGB: 15,
		Command:      `./7DaysToDieServer.x86_64 -logfile - -quit -batchmode -nographics -dedicated -configfile=serverconfig.xml`,
		Env:          []string{"LD_LIBRARY_PATH={DIR}"},
		Files:        []string{sdtdCfg},
		PortSettings: []PortSetting{{"PORT", sdtdCfg, settings.XML, "ServerPort"}},
		DefaultSlots: 8, SlotSetting: &PortSetting{"", sdtdCfg, settings.XML, "ServerMaxPlayerCount"}, Query: "PORT",
		Fields: []Field{
			in(settings.XML, sdtdCfg, "ServerName", "Name in der Serverliste"),
			in(settings.XML, sdtdCfg, "ServerDescription", "Beschreibung"),
			in(settings.XML, sdtdCfg, "ServerPassword", "Server-Passwort"),
			in(settings.XML, sdtdCfg, "GameWorld", "Welt"),
			in(settings.XML, sdtdCfg, "GameName", "Spielstand"),
			number("GameDifficulty", "Schwierigkeit (0 bis 5)", settings.XML, sdtdCfg),
		},
	},
	{
		ID: "palworld", Name: "Palworld", Short: "PW", Color: "#2f7f9e", AppID: 2394010,
		Ports:      []PortDef{{"PORT", "Spielport (UDP)", "udp", 8211}},
		DefaultRAM: 16384, DiskGB: 8,
		Command:      `./Pal/Binaries/Linux/PalServer-Linux-Shipping Pal -port={PORT} -publiclobby -useperfthreads -NoAsyncLoadingThread -UseMultithreadForDS`,
		Files:        []string{palCfg},
		Init:         []proto.InitFile{{Path: palCfg, CopyFrom: "DefaultPalWorldSettings.ini"}},
		DefaultSlots: 32, SlotSetting: &PortSetting{"", palCfg, settings.Tuple, "ServerPlayerMaxNum"}, RCON: "palworld", Console: true,
		Fields: []Field{
			in(settings.Tuple, palCfg, "ServerName", "Name in der Serverliste"),
			in(settings.Tuple, palCfg, "ServerPassword", "Server-Passwort"),
			in(settings.Tuple, palCfg, "AdminPassword", "Admin-Passwort"),
			number("ExpRate", "EP-Faktor", settings.Tuple, palCfg),
			number("PalCaptureRate", "Fangrate", settings.Tuple, palCfg),
		},
	},
	{
		ID: "satisfactory", Name: "Satisfactory", Short: "SF", Color: "#c46a12", AppID: 1690800,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP und TCP)", "udp", 7777},
			{"RELIABLEPORT", "Zweiter Port (TCP)", "tcp", 8888},
		},
		DefaultRAM: 12288, DiskGB: 15,
		Command:      `./Engine/Binaries/Linux/FactoryServer-Linux-Shipping FactoryGame -Port={PORT} -ReliablePort={RELIABLEPORT} -log -unattended`,
		DefaultSlots: 4, SlotFlag: "-ini:Game:[/Script/Engine.GameSession]:MaxPlayers=",
		Note: "Name, Passwort und Spielstand werden im Spiel unter „Server Manager“ eingerichtet.",
	},
	{
		ID: "gmod", Name: "Garry's Mod", Short: "GM", Color: "#1f6fb2", AppID: 4020,
		Ports:      []PortDef{{"PORT", "Spielport (UDP und TCP)", "udp", 27015}},
		DefaultRAM: 4096, DiskGB: 10,
		Command:      `./srcds_run -game garrysmod -console -norestart -strictportbind -port {PORT} +maxplayers 16 +gamemode sandbox +map gm_construct`,
		Env:          []string{"LD_LIBRARY_PATH={DIR}:{DIR}/bin"},
		Console:      true,
		DefaultSlots: 16, SlotFlag: "+maxplayers", Query: "PORT", RCON: "source",
		Files:  []string{gmodCfg},
		Init:   []proto.InitFile{{Path: gmodCfg, Content: "hostname \"{NAME}\"\n"}},
		Fields: append(sourceFields(gmodCfg), arg("+gamemode", "Spielmodus"), arg("+host_workshop_collection", "Workshop-Sammlung (ID)")),
	},
	{
		ID: "zomboid", Name: "Project Zomboid", Short: "PZ", Color: "#6d2f2f", AppID: 380870,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP)", "udp", 16261},
			{"UDPPORT", "Zweiter Port (UDP)", "udp", 16262},
		},
		DefaultRAM: 8192, DiskGB: 8,
		Command:     `./start-server.sh -servername server -adminpassword "{SECRET}" -port {PORT} -udpport {UDPPORT}`,
		NeedsSecret: true,
		Console:     true,
		Files:       []string{zedCfg},
		Mods:        proto.ModsZomboid, WorkshopApp: 108600, ModsIni: zedCfg,
		DefaultSlots: 16, SlotSetting: &PortSetting{"", zedCfg, settings.Ini, "MaxPlayers"}, Query: "PORT", RCON: "zomboid",
		Note: "Die Einstellungen erscheinen nach dem ersten Start.",
		Fields: []Field{
			in(settings.Ini, zedCfg, "PublicName", "Name in der Serverliste"),
			in(settings.Ini, zedCfg, "Password", "Server-Passwort"),
			{Key: "Public", Label: "In der Serverliste", Format: settings.Ini, File: zedCfg, Options: []string{yesNo, noOption}},
			{Key: "PauseEmpty", Label: "Pause ohne Spieler", Format: settings.Ini, File: zedCfg, Options: []string{yesNo, noOption}},
		},
	},
	{
		ID: "tf2", Name: "Team Fortress 2", Short: "TF", Color: "#a3461a", AppID: 232250,
		Ports:      []PortDef{{"PORT", "Spielport (UDP und TCP)", "udp", 27015}},
		DefaultRAM: 4096, DiskGB: 30,
		Command:      `./srcds_run_64 -game tf -console -norestart -strictportbind -port {PORT} +maxplayers 24 +map cp_badlands`,
		Env:          []string{"LD_LIBRARY_PATH={DIR}:{DIR}/bin/linux64"},
		Console:      true,
		DefaultSlots: 24, SlotFlag: "+maxplayers", Query: "PORT", RCON: "source",
		Files:  []string{tf2Cfg},
		Init:   []proto.InitFile{{Path: tf2Cfg, Content: "hostname \"{NAME}\"\n"}},
		Fields: sourceFields(tf2Cfg),
	},
	{
		ID: "ark", Name: "ARK: Survival Evolved", Short: "AR", Color: "#2f6b4f", AppID: 376030,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP, der folgende gehört dazu)", "udp", 7777},
			{"QUERYPORT", "Query-Port (UDP)", "udp", 27015},
		},
		DefaultRAM: 12288, DiskGB: 25,
		Command:      `./ShooterGame/Binaries/Linux/ShooterGameServer "TheIsland?listen?SessionName={NAME}?Port={PORT}?QueryPort={QUERYPORT}?ServerAdminPassword={SECRET}" -server -log -servergamelog`,
		NeedsSecret:  true,
		Files:        []string{arkCfg, arkGame},
		LogFile:      "ShooterGame/Saved/Logs/ShooterGame.log",
		Note:         "Der erste Start dauert einige Minuten. Ein leeres Feld bedeutet: Standard des Spiels.",
		DefaultSlots: 70, SlotFlag: "?MaxPlayers=", Query: "QUERYPORT", RCON: "ark", Console: true,
		Fields: []Field{
			{Key: "?", Label: "Karte", Format: Map, Options: []string{"TheIsland|The Island", "TheCenter|The Center", "ScorchedEarth_P|Scorched Earth", "Ragnarok|Ragnarok", "Aberration_P|Aberration", "Extinction|Extinction", "Valguero_P|Valguero", "Genesis|Genesis: Part 1", "Gen2|Genesis: Part 2", "CrystalIsles|Crystal Isles", "LostIsland|Lost Island", "Fjordur|Fjordur"}},
			ark("ServerPassword", "Server-Passwort"),
			{Key: "-NoBattlEye", Label: "BattlEye abschalten", Format: Flag, Options: onOff},
			{Key: "-crossplay", Label: "Spieler aus dem Epic Games Store", Format: Flag, Options: onOff},
			{Key: "-ForceAllowCaveFlyers", Label: "Flieger in Höhlen", Format: Flag, Options: onOff},
			{Key: "-NoTransferFromFiltering", Label: "Transfer aus anderen Clustern verhindern", Format: Flag, Options: onOff},
			{Key: "-ActiveEvent=", Label: "Event", Format: Prefix, Options: []string{"|keins", "Easter|Ostern", "Summer|Sommer", "FearEvolved|Halloween", "TurkeyTrial|Thanksgiving", "WinterWonderland|Winter", "vday|Valentinstag", "Arkaeology|Arkaeology", "birthday|Geburtstag"}},
		},
	},
	{
		ID: "dayz", Name: "DayZ", Short: "DZ", Color: "#4d5a32", AppID: 223350,
		Ports: []PortDef{
			{"PORT", "Spielport (UDP)", "udp", 2302},
			{"QUERYPORT", "Query-Port (UDP)", "udp", 27016},
		},
		DefaultRAM: 8192, DiskGB: 10,
		Command:      `./DayZServer -config=serverDZ.cfg -port={PORT} -profiles=profiles "-mod={MODS}" -dologs -adminlog -freezecheck`,
		Account:      true,
		Files:        []string{dayzCfg},
		PortSettings: []PortSetting{{"QUERYPORT", dayzCfg, settings.SQM, "steamQueryPort"}},
		Mods:         proto.ModsFolder, WorkshopApp: 221100,
		DefaultSlots: 60, SlotSetting: &PortSetting{"", dayzCfg, settings.SQM, "maxPlayers"}, Query: "QUERYPORT",
		Fields: []Field{
			in(settings.SQM, dayzCfg, "hostname", "Name in der Serverliste"),
			in(settings.SQM, dayzCfg, "password", "Server-Passwort"),
			in(settings.SQM, dayzCfg, "passwordAdmin", "Admin-Passwort"),
		},
	},
	{
		ID: "arma3", Name: "Arma 3", Short: "A3", Color: "#5a5a2a", AppID: 233780,
		Ports:      []PortDef{{"PORT", "Spielport (UDP, die vier folgenden gehören dazu)", "udp", 2302}},
		DefaultRAM: 8192, DiskGB: 10,
		Command:     `./arma3server_x64 -port={PORT} -config=server.cfg -profiles=profiles -name=server "-mod={MODS}"`,
		Account:     true,
		Files:       []string{armaCfg},
		Init:        []proto.InitFile{{Path: armaCfg, Content: "hostname = \"{NAME}\";\npassword = \"\";\npasswordAdmin = \"{SECRET}\";\nmaxPlayers = 32;\n"}},
		NeedsSecret: true,
		Mods:        proto.ModsFolder, WorkshopApp: 107410,
		DefaultSlots: 32, SlotSetting: &PortSetting{"", armaCfg, settings.SQM, "maxPlayers"}, Query: "PORT", QueryOffset: 1,
		Fields: []Field{
			in(settings.SQM, armaCfg, "hostname", "Name in der Serverliste"),
			in(settings.SQM, armaCfg, "password", "Server-Passwort"),
			in(settings.SQM, armaCfg, "passwordAdmin", "Admin-Passwort"),
		},
	},
}
