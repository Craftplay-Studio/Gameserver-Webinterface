package games

import (
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

const mcCfg = "server.properties"

func minecraftTemplate(id, name, source, note string) Template {
	return Template{
		ID: id, Name: name, Short: "MC", Color: "#4f7f3a", Source: source,
		Ports:      []PortDef{{"PORT", "Spielport (TCP)", "tcp", 25565}},
		DefaultRAM: 4096, DiskGB: 2,
		Command: `./java/bin/java -Xms512M -Xmx{HEAP}M -jar server.jar nogui`,
		Console: true,
		EULA:    "https://aka.ms/MinecraftEULA",
		Note:    note,
		Files:   []string{mcCfg, "ops.json", "whitelist.json"},
		Init: []proto.InitFile{
			{Path: "eula.txt", Content: "eula=true\n"},
			// Newer versions switch the whitelist on by default, then nobody can join.
			{Path: mcCfg, Content: "motd={NAME}\nwhite-list=false\n"},
		},
		PortSettings: []PortSetting{{"PORT", mcCfg, settings.Ini, "server-port"}},
		DefaultSlots: 20, SlotSetting: &PortSetting{"", mcCfg, settings.Ini, "max-players"},
		Query: "PORT", QueryKind: "minecraft",
		Forms: []Form{{File: mcCfg, Format: settings.Ini}},
	}
}

var minecraft = []Template{
	minecraftTemplate("minecraft", "Minecraft Java (Vanilla)", proto.SourceMinecraft,
		"Das passende Java wird mitgeladen. {HEAP} im Startbefehl ist der Arbeitsspeicher für Java, etwas weniger als der des Servers."),
	minecraftTemplate("paper", "Minecraft Java (Paper, mit Plugins)", proto.SourcePaper,
		"Plugins kommen als .jar in den Ordner plugins (Reiter „Dateien“). Das passende Java wird mitgeladen."),
}
