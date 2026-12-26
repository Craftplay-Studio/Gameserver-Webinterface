package games

import (
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Servers that come from their maker and not from Steam.

const cfxCfg = "server.cfg"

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
	teamspeak("ts6", "TeamSpeak 6 (Beta)", proto.SourceTeamSpeak6,
		"./tsserver --accept-license --default-voice-port {PORT} --filetransfer-port {FILEPORT} --query-ssh-enable --query-ssh-port {QUERYPORT} --query-ssh-allow-guest=0 --query-admin-password {SECRET}",
		tcp("QUERYPORT", "ServerQuery-Port (SSH)", 10022), "logs"),
	cfx("fivem", "FiveM (GTA V)", "gta5"),
	cfx("redm", "RedM (Red Dead Redemption 2)", "rdr3"),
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
			field("sv_hostname", "Name in der Serverliste"),
			field("sv_projectName", "Projektname"),
			field("sv_projectDesc", "Beschreibung"),
			field("locale", "Sprache, zum Beispiel de-DE"),
			field("steam_webApiKey", "Steam-Web-API-Schlüssel (none = ohne)"),
			field("rcon_password", "RCON-Passwort"),
		},
		Note: "Vor dem ersten Start in den Einstellungen den kostenlosen Lizenzschlüssel eintragen, du bekommst ihn unter portal.cfx.re. Eigene Ressourcen kommen in den Ordner resources und werden in der server.cfg mit ensure eingeschaltet.",
	}
}
