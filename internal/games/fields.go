package games

import (
	"fmt"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// list describes the fields of one file. Every line is "key | label | kind |
// default". Lines starting with # are headings. Kinds: t text, n number,
// b True/False, l true/false, s 1/0, or a choice like "0=Aus;1=An".
func list(format, file, section string, text string) []Field {
	var out []Field
	group := ""
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		line = strings.TrimSpace(line)
		if h, ok := strings.CutPrefix(line, "#"); ok {
			group = strings.TrimSpace(h)
			continue
		}
		p := strings.Split(line, "|")
		if len(p) < 3 {
			panic("games: bad field " + line) // covered by tests
		}
		for i := range p {
			p[i] = strings.TrimSpace(p[i])
		}
		f := Field{Key: p[0], Label: p[1], Format: format, File: file, Section: section, Group: group, Create: true}
		if len(p) > 3 {
			f.Def = p[3]
		}
		switch p[2] {
		case "t":
		case "n":
			f.Number = true
		case "b":
			f.Options = []string{"True|Ja", "False|Nein"}
		case "l":
			f.Options = []string{"true|Ja", "false|Nein"}
		case "s":
			f.Options = []string{"1|Ja", "0|Nein"}
		default:
			for _, o := range strings.Split(p[2], ";") {
				f.Options = append(f.Options, strings.Replace(o, "=", "|", 1))
			}
		}
		out = append(out, f)
	}
	return out
}

// addSettings extends the forms of the templates from the first stages.
func addSettings() {
	for i := range Templates {
		t := &Templates[i]
		switch t.ID {
		case "ark":
			t.Fields = append(t.Fields, arkFields()...)
			t.Forms = []Form{
				{File: arkCfg, Format: settings.Ini, Sections: []string{"ServerSettings", "SessionSettings", "MessageOfTheDay"}},
				{File: arkGame, Format: settings.Ini},
			}
		case "cs2":
			t.Fields = append(t.Fields, cs2Fields()...)
			t.Files = append(t.Files, cs2Rules)
			t.Forms = []Form{{File: cs2Cfg, Format: settings.Cfg}, {File: cs2Rules, Format: settings.Cfg}}
			// The game modes set their own rules after server.cfg. These files
			// run last, so they are the place where changes last.
			for _, m := range []string{"casual", "competitive", "competitive2v2", "deathmatch", "armsrace"} {
				t.Init = append(t.Init, proto.InitFile{Path: "game/csgo/cfg/gamemode_" + m + "_server.cfg", Content: "exec gsw_rules.cfg\n"})
			}
			t.Init = append(t.Init, proto.InitFile{Path: cs2Rules, Content: "// Regeln aus dem Webinterface\n"})
		case "rust":
			t.Fields = append(t.Fields, rustFields()...)
			t.Forms = []Form{{File: rustCfg, Format: settings.Cfg}}
		case "valheim":
			t.Fields = append(t.Fields, valheimFields()...)
		case "7dtd":
			t.Fields = append(t.Fields, list(settings.XML, sdtdCfg, "", sdtdText)...)
			t.Forms = []Form{{File: sdtdCfg, Format: settings.XML}}
		case "palworld":
			t.Fields = append(t.Fields, list(settings.Tuple, palCfg, "", palText)...)
			t.Forms = []Form{{File: palCfg, Format: settings.Tuple}}
		case "zomboid":
			t.Fields = append(t.Fields, list(settings.Ini, zedCfg, "", zedText)...)
			t.Forms = []Form{{File: zedCfg, Format: settings.Ini}}
		case "dayz":
			t.Fields = append(t.Fields, list(settings.SQM, dayzCfg, "", dayzText)...)
			t.Forms = []Form{{File: dayzCfg, Format: settings.SQM}}
		case "arma3":
			t.Fields = append(t.Fields, list(settings.SQM, armaCfg, "", armaText)...)
			t.Forms = []Form{{File: armaCfg, Format: settings.SQM}}
		case "gmod":
			t.Fields = append(append(t.Fields, sourceRules(gmodCfg)...), list(settings.Cfg, gmodCfg, "", gmodText)...)
			t.Forms = []Form{{File: gmodCfg, Format: settings.Cfg}}
		case "tf2":
			t.Fields = append(append(t.Fields, sourceRules(tf2Cfg)...), list(settings.Cfg, tf2Cfg, "", tf2Text)...)
			t.Forms = []Form{{File: tf2Cfg, Format: settings.Cfg}}
		case "minecraft", "paper":
			t.Fields = list(settings.Ini, mcCfg, "", mcText)
		}
		if t.ID == "zomboid" || t.ID == "palworld" { // the game writes these files itself
			for k := range t.Fields {
				t.Fields[k].Create = false
			}
		}
	}
}

func sourceRules(file string) []Field { return list(settings.Cfg, file, "", sourceText) }

func goldsrcFields(file string) []Field {
	return []Field{
		arg("+map", "Startkarte"),
		in(settings.Cfg, file, "hostname", "Servername im Spiel"),
		in(settings.Cfg, file, "sv_password", "Server-Passwort"),
		in(settings.Cfg, file, "rcon_password", "RCON-Passwort"),
	}
}

func goldsrcRules(file string) []Field { return list(settings.Cfg, file, "", goldsrcText) }

const sourceText = `
# Runden
mp_timelimit | Zeit pro Karte (Minuten, 0 = ohne Ende) | n
mp_maxrounds | Runden pro Karte (0 = ohne Ende) | n
mp_friendlyfire | Schaden an Mitspielern | s | 0
mp_autoteambalance | Teams automatisch ausgleichen | s | 1
mp_limitteams | Höchster Unterschied zwischen Teams | n
# Sprache
sv_alltalk | Alle hören alle | s | 0
sv_voiceenable | Sprachchat | s | 1
# Server
sv_region | Region | 255=Welt;0=USA Ost;1=USA West;2=Südamerika;3=Europa;4=Asien;5=Australien;6=Naher Osten;7=Afrika | 255
sv_contact | Kontakt-Adresse | t
sv_tags | Schlagworte | t
sv_lan | Nur im lokalen Netz | s | 0
sv_pure | Dateien der Spieler prüfen | 0=Nein;1=Teilweise;2=Streng
sv_cheats | Cheats erlauben | s | 0
sv_pausable | Spieler dürfen pausieren | s | 0
sv_gravity | Schwerkraft | n | 800
sv_airaccelerate | Beschleunigung in der Luft | n
sv_hibernate_when_empty | Schlafen ohne Spieler | s
# Downloads
sv_downloadurl | FastDL-Adresse | t
sv_allowdownload | Downloads vom Server | s | 1
sv_allowupload | Uploads zum Server | s | 1
net_maxfilesize | Höchste Dateigröße (MB) | n
# Netzwerk
sv_minrate | Mindestrate | n
sv_maxrate | Höchstrate (0 = ohne Grenze) | n
sv_minupdaterate | Mindest-Updaterate | n
sv_maxupdaterate | Höchste Updaterate | n
# Abstimmungen
sv_allow_votes | Abstimmungen erlauben | s
sv_vote_issue_kick_allowed | Spieler per Abstimmung entfernen | s
sv_vote_issue_changelevel_allowed | Karte per Abstimmung wechseln | s
`

const goldsrcText = `
# Runden
mp_timelimit | Zeit pro Karte (Minuten, 0 = ohne Ende) | n
mp_fraglimit | Abschüsse pro Karte (0 = ohne Ende) | n
mp_friendlyfire | Schaden an Mitspielern | s | 0
mp_autoteambalance | Teams automatisch ausgleichen | s
mp_limitteams | Höchster Unterschied zwischen Teams | n
mp_falldamage | Echter Fallschaden | s
mp_flashlight | Taschenlampe erlauben | s
mp_footsteps | Schritte hörbar | s
mp_forcerespawn | Sofort wieder einsteigen | s
mp_roundtime | Rundenzeit (Minuten, Counter-Strike) | n
mp_freezetime | Startpause (Sekunden, Counter-Strike) | n
mp_buytime | Kaufzeit (Minuten, Counter-Strike) | n
mp_startmoney | Startgeld (Counter-Strike) | n
mp_c4timer | Bombe (Sekunden, Counter-Strike) | n
# Server
sv_lan | Nur im lokalen Netz | s | 0
sv_region | Region | 255=Welt;0=USA Ost;1=USA West;2=Südamerika;3=Europa;4=Asien;5=Australien;6=Naher Osten;7=Afrika
sv_contact | Kontakt-Adresse | t
sv_alltalk | Alle hören alle | s
sv_voiceenable | Sprachchat | s | 1
sv_cheats | Cheats erlauben | s | 0
sv_gravity | Schwerkraft | n | 800
sv_maxspeed | Höchste Laufgeschwindigkeit | n | 320
sv_aim | Zielhilfe | s
pausable | Spieler dürfen pausieren | s | 0
allow_spectators | Zuschauer erlauben | s
# Downloads und Netzwerk
sv_downloadurl | FastDL-Adresse | t
sv_allowdownload | Downloads vom Server | s
sv_allowupload | Uploads zum Server | s
sv_minrate | Mindestrate | n
sv_maxrate | Höchstrate | n
sv_maxupdaterate | Höchste Updaterate | n
`

const gmodText = `
# Sandbox
sbox_noclip | Noclip erlauben | s
sbox_godmode | Unverwundbar | s
sbox_playershurtplayers | Spieler können sich verletzen | s
sbox_weapons | Waffen beim Start | s
sbox_maxprops | Props pro Spieler | n
sbox_maxragdolls | Ragdolls pro Spieler | n
sbox_maxnpcs | NPCs pro Spieler | n
sbox_maxvehicles | Fahrzeuge pro Spieler | n
sbox_maxeffects | Effekte pro Spieler | n
sbox_maxballoons | Ballons pro Spieler | n
sbox_maxdynamite | Dynamit pro Spieler | n
sbox_maxlamps | Lampen pro Spieler | n
sbox_maxthrusters | Triebwerke pro Spieler | n
sbox_maxwheels | Räder pro Spieler | n
sbox_maxhoverballs | Hoverballs pro Spieler | n
sbox_maxbuttons | Knöpfe pro Spieler | n
# Garry's Mod
sv_loadingurl | Adresse des Ladebildschirms | t
sv_allowcslua | Lua der Spieler erlauben | s | 0
sv_noclipspeed | Noclip-Geschwindigkeit | n | 5
gmod_physiterations | Physik-Durchläufe | n | 4
`

const tf2Text = `
# Team Fortress 2
mp_winlimit | Siege pro Karte | n
mp_stalemate_enable | Sudden Death | s
mp_disable_respawn_times | Sofort wieder einsteigen | s
mp_teams_unbalance_limit | Höchster Unterschied zwischen Teams | n
tf_weapon_criticals | Zufällige kritische Treffer | s | 1
tf_weapon_criticals_melee | Kritische Nahkampftreffer | 0=Nie;1=Wie bei Waffen;2=Immer möglich
tf_damage_disablespread | Feste Streuung | s
tf_use_fixed_weaponspreads | Festes Streumuster | s
tf_birthday | Geburtstagsmodus | s
tf_forced_holiday | Feiertag erzwingen | 0=Nein;1=Geburtstag;2=Halloween;3=Weihnachten
tf_mm_servermode | Über Valve-Suche spielbar | 0=Nein;1=Ja
tf_bot_quota | Bots | n
tf_bot_quota_mode | Bots verhalten sich | normal=Feste Zahl;fill=Auffüllen;match=Pro Spieler
tf_bot_difficulty | Stärke der Bots | 0=Leicht;1=Normal;2=Schwer;3=Experte
`

const cs2Rules = "game/csgo/cfg/gsw_rules.cfg"

func cs2Fields() []Field {
	out := []Field{{Key: "+game_type", Label: "Spielart", Format: Arg, Options: []string{"0|Klassisch (Modus: Gelegenheit, Wettkampf, Wingman)", "1|Arcade (Modus 0: Wettrüsten, Modus 2: Deathmatch)"}}}
	out = append(out, list(settings.Cfg, cs2Cfg, "", `
# Server
hostname | Servername im Spiel | t
sv_tags | Schlagworte | t
sv_region | Region | 255=Welt;0=USA Ost;1=USA West;2=Südamerika;3=Europa;4=Asien;5=Australien;6=Naher Osten;7=Afrika
sv_lan | Nur im lokalen Netz | s | 0
sv_visiblemaxplayers | Angezeigte Slots (-1 = echte) | n | -1
sv_hibernate_when_empty | Schlafen ohne Spieler | s | 1
sv_pure | Dateien der Spieler prüfen | s | 1
tv_enable | CSTV (Übertragung) | s | 0
`)...)
	return append(out, list(settings.Cfg, cs2Rules, "", `
# Runden
mp_roundtime | Rundenzeit (Minuten) | n
mp_roundtime_defuse | Rundenzeit Bombe (Minuten) | n
mp_roundtime_hostage | Rundenzeit Geiseln (Minuten) | n
mp_maxrounds | Runden pro Spiel | n
mp_timelimit | Zeit pro Karte (Minuten) | n
mp_freezetime | Kaufpause am Anfang (Sekunden) | n
mp_buytime | Kaufzeit (Sekunden) | n
mp_c4timer | Bombe (Sekunden) | n
mp_halftime | Halbzeit mit Seitenwechsel | s
mp_match_can_clinch | Ende bei uneinholbarem Vorsprung | s
mp_overtime_enable | Verlängerung | s
mp_round_restart_delay | Pause nach der Runde (Sekunden) | n
mp_warmup_enabled | Aufwärmphase | s
mp_warmuptime | Aufwärmzeit (Sekunden) | n
mp_match_end_changelevel | Kartenwechsel am Ende | s
mp_endmatch_votenextmap | Abstimmung über die nächste Karte | s
# Teams
mp_autoteambalance | Teams automatisch ausgleichen | s
mp_limitteams | Höchster Unterschied zwischen Teams | n
mp_friendlyfire | Schaden an Mitspielern | s
mp_solid_teammates | Mitspieler sind im Weg | 0=Nein;1=Ja;2=Nur von oben
mp_autokick | Untätige und Teamkiller entfernen | s
mp_teammates_are_enemies | Jeder gegen jeden | s
# Geld und Ausrüstung
mp_startmoney | Startgeld | n
mp_maxmoney | Höchstes Geld | n
mp_buy_anywhere | Überall kaufen | 0=Nein;1=Beide Teams;2=Terroristen;3=Antiterror
mp_free_armor | Kostenlose Rüstung | 0=Nein;1=Weste;2=Weste und Helm
mp_defuser_allocation | Kostenlose Entschärfer | 0=Keine;1=Zufällig;2=Alle
mp_death_drop_gun | Waffe fallen lassen | 0=Nein;1=Beste;2=Aktuelle
mp_weapons_allow_map_placed | Waffen auf der Karte | s
sv_infinite_ammo | Unendlich Munition | 0=Nein;1=Ja;2=Mit Nachladen
ammo_grenade_limit_total | Granaten pro Spieler | n
# Wiedereinstieg
mp_respawn_on_death_ct | Antiterror steigt sofort wieder ein | s
mp_respawn_on_death_t | Terroristen steigen sofort wieder ein | s
mp_respawn_immunitytime | Unverwundbar nach dem Einstieg (Sekunden) | n
# Bots
bot_quota | Anzahl | n
bot_quota_mode | Verhalten | normal=Feste Zahl;fill=Auffüllen;match=Pro Spieler
bot_difficulty | Stärke | 0=Leicht;1=Normal;2=Schwer;3=Experte
# Sprache und Bewegung
sv_alltalk | Alle hören alle | s
sv_deadtalk | Tote hören Lebende ihres Teams | s
sv_full_alltalk | Alle hören immer alle | s
sv_talk_enemy_dead | Tote sprechen mit Gegnern | s
sv_falldamage_scale | Fallschaden | n
sv_gravity | Schwerkraft | n
sv_airaccelerate | Beschleunigung in der Luft | n
sv_autobunnyhopping | Automatisches Bunnyhopping | s
sv_enablebunnyhopping | Bunnyhopping ohne Tempogrenze | s
sv_cheats | Cheats erlauben | s
`)...)
}

func rustFields() []Field {
	out := []Field{
		{Key: "+server.gamemode", Label: "Spielmodus", Format: Arg, Options: []string{"vanilla|Vanilla", "softcore|Softcore", "hardcore|Hardcore", "survival|Survival"}},
		{Key: "+server.level", Label: "Karte", Format: Arg, Options: []string{"Procedural Map|Procedural Map", "Barren|Barren", "HapisIsland|Hapis Island", "CraggyIsland|Craggy Island", "SavasIsland|Savas Island"}},
		{Key: "+server.levelurl", Label: "Adresse einer eigenen Karte", Format: Arg},
		{Key: "+server.saveinterval", Label: "Speichern alle … Sekunden", Format: Arg, Number: true, Def: "600"},
		{Key: "+server.tickrate", Label: "Tickrate", Format: Arg, Number: true, Def: "10"},
	}
	return append(out, list(settings.Cfg, rustCfg, "", `
# Serverliste
server.url | Webseite | t
server.headerimage | Kopfbild (Adresse, 1024 × 512) | t
server.logoimage | Logo für Rust+ (Adresse) | t
server.tags | Schlagworte (z. B. monthly,vanilla,EU) | t
# Regeln
server.pve | PvE (Angreifer nimmt den Schaden) | l | false
server.radiation | Strahlung | l | true
server.stability | Statik der Gebäude | l | true
server.globalchat | Chat für alle | l | true
server.idlekick | Untätige entfernen nach Minuten | n | 30
server.idlekickmode | Untätige entfernen | 0=Nie;1=Wenn der Server voll ist;2=Immer | 1
server.itemdespawn | Gegenstände verschwinden nach Sekunden | n | 300
server.respawnresetrange | Schlafsack-Abstand (Meter) | n | 50
server.secure | EasyAntiCheat | l | true
server.encryption | Verschlüsselung | 0=Aus;1=Einfach;2=EAC
server.maxteamsize | Teamgröße | n
relationshipmanager.maxteamsize | Höchste Teamgröße | n | 8
falldamage.enabled | Fallschaden | l | true
craft.instant | Sofort herstellen | l | false
# Verfall
decay.scale | Verfall (0 = aus) | n | 1
decay.upkeep | Unterhalt für Gebäude | l | true
decay.upkeep_period_minutes | Unterhalt pro … Minuten | n | 1440
# Welt
env.time | Uhrzeit beim Start | n
spawn.min_rate | Nachwachsen, langsam | n | 0.5
spawn.max_rate | Nachwachsen, schnell | n | 1
spawn.min_density | Dichte, wenig Spieler | n | 0.5
spawn.max_density | Dichte, viele Spieler | n | 1
server.events | Ereignisse (Hubschrauber, Abwurf) | l | true
server.radiationreduction | Weniger Strahlung ohne Spieler | l
heli.lifetimeminutes | Hubschrauber bleibt … Minuten | n | 15
heli.bulletdamagescale | Schaden des Hubschraubers | n | 1
heli.bulletaccuracy | Ungenauigkeit des Hubschraubers | n | 2
bradley.enabled | Bradley-Panzer | l | true
bradley.respawndelayminutes | Bradley kommt wieder nach Minuten | n | 60
# Tiere und NPCs
ai.think | Tiere denken | l | true
ai.move | Tiere bewegen sich | l | true
bear.population | Bären pro km² | n | 2
wolf.population | Wölfe pro km² | n | 2
boar.population | Wildschweine pro km² | n | 5
stag.population | Hirsche pro km² | n | 3
chicken.population | Hühner pro km² | n | 3
minicopter.population | Minicopter pro km² | n | 0
`)...)
}

func valheimFields() []Field {
	out := []Field{
		{Key: "-preset", Label: "Voreinstellung der Welt", Format: Arg, Options: []string{"normal|Normal", "casual|Gemütlich", "easy|Leicht", "hard|Schwer", "hardcore|Hardcore", "immersive|Immersiv", "hammer|Hammer (Bauen)"}},
		{Key: "-crossplay", Label: "Crossplay", Format: Flag, Options: onOff},
		{Key: "-saveinterval", Label: "Speichern alle … Sekunden", Format: Arg, Number: true, Def: "1800"},
		{Key: "-backups", Label: "Eigene Sicherungen der Welt", Format: Arg, Number: true, Def: "4"},
		{Key: "-backupshort", Label: "Erste Sicherung nach Sekunden", Format: Arg, Number: true, Def: "7200"},
		{Key: "-backuplong", Label: "Weitere Sicherungen nach Sekunden", Format: Arg, Number: true, Def: "43200"},
	}
	for _, m := range []struct {
		key, label string
		options    []string
	}{
		{"combat", "Kampf", []string{"veryeasy|Sehr leicht", "easy|Leicht", "hard|Schwer", "veryhard|Sehr schwer"}},
		{"deathpenalty", "Strafe beim Tod", []string{"casual|Gemütlich", "veryeasy|Sehr leicht", "easy|Leicht", "hard|Schwer", "hardcore|Hardcore"}},
		{"resources", "Rohstoffe", []string{"muchless|Viel weniger", "less|Weniger", "more|Mehr", "muchmore|Viel mehr", "most|Am meisten"}},
		{"raids", "Überfälle", []string{"none|Keine", "muchless|Viel weniger", "less|Weniger", "more|Mehr", "muchmore|Viel mehr"}},
		{"portals", "Portale", []string{"casual|Alles erlaubt", "hard|Nicht bei Bossen", "veryhard|Keine Portale"}},
	} {
		out = append(out, Field{Key: "-modifier " + m.key, Label: m.label, Format: Arg, Options: m.options, Group: "Weltregeln"})
	}
	// The server reads -setkey more than once, the form edits the first one.
	out = append(out, Field{Key: "-setkey", Label: "Besondere Regel", Format: Arg, Group: "Weltregeln", Options: []string{
		"nobuildcost|Bauen kostet nichts", "playerevents|Überfälle richten sich nach dem Spieler", "passivemobs|Gegner greifen nicht zuerst an", "nomap|Keine Karte"}})
	return out
}

const sdtdText = `
# Server
ServerWebsiteURL | Webseite | t
ServerVisibility | In der Serverliste | 2=Öffentlich;1=Nur Freunde;0=Nein
ServerLoginConfirmationText | Text beim Beitreten | t
ServerReservedSlots | Reservierte Slots | n
ServerAdminSlots | Zusätzliche Admin-Slots | n
EACEnabled | EasyAntiCheat | l
# Welt
WorldGenSeed | Seed (bei RWG) | t
WorldGenSize | Kartengröße (bei RWG) | n
DayNightLength | Länge eines Tages (Minuten) | n
DayLightLength | Helle Stunden pro Tag | n
DropOnDeath | Beim Tod verlieren | 0=Nichts;1=Alles;2=Gürtel;3=Rucksack;4=Alles löschen
DropOnQuit | Beim Verlassen verlieren | 0=Nichts;1=Alles;2=Gürtel;3=Rucksack
PlayerKillingMode | Spieler töten Spieler | 0=Nie;1=Nur Verbündete;2=Nur Fremde;3=Alle
DeathPenalty | Strafe beim Tod | 0=Keine;1=EP;2=Verletzung;3=Permanent
BuildCreate | Kreativmodus | l
XPMultiplier | EP (Prozent) | n
PlayerSafeZoneLevel | Schutz bis Stufe | n
PlayerSafeZoneHours | Schutz für Stunden | n
# Zombies
EnemySpawnMode | Gegner erscheinen | l
EnemyDifficulty | Gegner | 0=Normal;1=Wild
ZombieMove | Tempo am Tag | 0=Gehen;1=Joggen;2=Laufen;3=Sprinten;4=Albtraum
ZombieMoveNight | Tempo in der Nacht | 0=Gehen;1=Joggen;2=Laufen;3=Sprinten;4=Albtraum
ZombieFeralMove | Tempo wilder Zombies | 0=Gehen;1=Joggen;2=Laufen;3=Sprinten;4=Albtraum
ZombieBMMove | Tempo beim Blutmond | 0=Gehen;1=Joggen;2=Laufen;3=Sprinten;4=Albtraum
BloodMoonFrequency | Blutmond alle … Tage | n
BloodMoonRange | Abweichung in Tagen | n
BloodMoonEnemyCount | Zombies pro Spieler beim Blutmond | n
MaxSpawnedZombies | Zombies gleichzeitig | n
MaxSpawnedAnimals | Tiere gleichzeitig | n
# Beute und Blöcke
LootAbundance | Beute (Prozent) | n
LootRespawnDays | Beute kommt wieder nach Tagen | n
AirDropFrequency | Abwurf alle … Stunden | n
AirDropMarker | Abwurf auf der Karte | l
BlockDamagePlayer | Blockschaden der Spieler (Prozent) | n
BlockDamageAI | Blockschaden der Zombies (Prozent) | n
BlockDamageAIBM | Blockschaden beim Blutmond (Prozent) | n
# Landanspruch
LandClaimCount | Ansprüche pro Spieler | n
LandClaimSize | Größe | n
LandClaimDeadZone | Abstand | n
LandClaimExpiryTime | Verfällt nach Tagen | n
LandClaimOnlineDurabilityModifier | Schutz, Besitzer da | n
LandClaimOfflineDurabilityModifier | Schutz, Besitzer weg | n
BedrollDeadZoneSize | Schutz um den Schlafsack | n
PartySharedKillRange | Geteilte EP bis Meter | n
`

const palText = `
# Allgemein
ServerDescription | Beschreibung | t
Difficulty | Schwierigkeit | None=Eigene;Normal=Normal;Difficult=Schwer
CoopPlayerMaxNum | Spieler pro Gruppe | n
GuildPlayerMaxNum | Spieler pro Gilde | n
bIsPvP | PvP | b
bEnablePlayerToPlayerDamage | Spieler verletzen Spieler | b
bEnableFriendlyFire | Schaden an Mitspielern | b
DeathPenalty | Beim Tod verlieren | None=Nichts;Item=Gegenstände;ItemAndEquipment=Gegenstände und Ausrüstung;All=Alles mit Pals
bEnableFastTravel | Schnellreise | b
bShowPlayerList | Spielerliste zeigen | b
bUseAuth | Anmeldung prüfen | b
# Faktoren
DayTimeSpeedRate | Tempo am Tag | n
NightTimeSpeedRate | Tempo in der Nacht | n
PalSpawnNumRate | Anzahl Pals | n
CollectionDropRate | Sammelmenge | n
CollectionObjectRespawnSpeedRate | Nachwachsen | n
EnemyDropItemRate | Beute von Gegnern | n
WorkSpeedRate | Arbeitstempo | n
PalEggDefaultHatchingTime | Brutzeit großer Eier (Stunden) | n
SupplyDropSpan | Abwurf alle … Minuten | n
# Kampf
PlayerDamageRateAttack | Schaden der Spieler | n
PlayerDamageRateDefense | Schaden an Spielern | n
PalDamageRateAttack | Schaden der Pals | n
PalDamageRateDefense | Schaden an Pals | n
PlayerStomachDecreaceRate | Hunger der Spieler | n
PlayerStaminaDecreaceRate | Ausdauer der Spieler | n
PlayerAutoHPRegeneRate | Heilung der Spieler | n
PlayerAutoHpRegeneRateInSleep | Heilung im Schlaf | n
PalStomachDecreaceRate | Hunger der Pals | n
PalStaminaDecreaceRate | Ausdauer der Pals | n
PalAutoHPRegeneRate | Heilung der Pals | n
PalAutoHpRegeneRateInSleep | Heilung der Pals in der Palbox | n
# Basis
BaseCampMaxNum | Basen auf dem Server | n
BaseCampMaxNumInGuild | Basen pro Gilde | n
BaseCampWorkerMaxNum | Pals pro Basis | n
BuildObjectDamageRate | Schaden an Gebäuden | n
BuildObjectDeteriorationDamageRate | Verfall der Gebäude | n
DropItemMaxNum | Gegenstände in der Welt | n
DropItemAliveMaxHours | Gegenstände verschwinden nach Stunden | n
bEnableInvaderEnemy | Überfälle | b
bAutoResetGuildNoOnlinePlayers | Verlassene Gilden löschen | b
AutoResetGuildTimeNoOnlinePlayers | Verlassen nach Stunden | n
AutoSaveSpan | Speichern alle … Sekunden | n
bIsUseBackupSaveData | Eigene Sicherungen | b
`

const zedText = `
# Server
PublicDescription | Beschreibung | t
ServerWelcomeMessage | Begrüßung | t
Open | Jeder darf beitreten | l
AutoCreateUserInWhiteList | Neue Spieler auf die Whitelist | l
PingLimit | Höchster Ping (0 = ohne Grenze) | n
SaveWorldEveryMinutes | Speichern alle … Minuten (0 = automatisch) | n
SteamVAC | Steam-VAC | l
DoLuaChecksum | Dateien der Spieler prüfen | l
# Spiel
PVP | PvP | l
PVPFirearmDamageModifier | Schaden durch Schusswaffen (Prozent) | n
PVPMeleeDamageModifier | Schaden im Nahkampf (Prozent) | n
SafetySystem | Spieler schalten PvP selbst um | l
ShowSafety | Zeigen, wer PvP an hat | l
SleepAllowed | Schlafen erlaubt | l
SleepNeeded | Schlafen nötig | l
NoFire | Kein Feuer | l
AnnounceDeath | Tod ansagen | l
AllowDestructionBySledgehammer | Vorschlaghammer zerstört Gebäude | l
PlayerRespawnWithSelf | Am Ort des Todes wieder einsteigen | l
PlayerRespawnWithOther | Beim Mitspieler wieder einsteigen | l
FastForwardMultiplier | Zeitraffer im Schlaf | n
SpeedLimit | Höchsttempo der Fahrzeuge | n
MinutesPerPage | Minuten pro Buchseite | n
# Beute
HoursForLootRespawn | Beute kommt wieder nach Stunden (0 = nie) | n
MaxItemsForLootRespawn | Nur bei höchstens … Gegenständen | n
ConstructionPreventsLootRespawn | Nicht neben Bauten von Spielern | l
RemovePlayerCorpsesOnCorpseRemoval | Leichen der Spieler entfernen | l
TrashDeleteAll | Mülleimer leeren | l
# Schutzraum und Fraktion
PlayerSafehouse | Spieler dürfen einen Schutzraum haben | l
AdminSafehouse | Nur Admins vergeben Schutzräume | l
SafehouseAllowTrepass | Fremde dürfen hinein | l
SafehouseAllowFire | Feuer möglich | l
SafehouseAllowLoot | Fremde dürfen plündern | l
SafehouseAllowRespawn | Dort wieder einsteigen | l
SafeHouseRemovalTime | Verfällt nach Stunden | n
Faction | Fraktionen | l
# Chat und Sprache
GlobalChat | Chat für alle | l
VoiceEnable | Sprachchat | l
Voice3D | Sprache aus der Richtung | l
VoiceMinDistance | Volle Lautstärke bis Felder | n
VoiceMaxDistance | Hörbar bis Felder | n
DisplayUserName | Namen anzeigen | l
ShowFirstAndLastName | Vor- und Nachnamen anzeigen | l
MouseOverToSeeDisplayName | Namen erst bei Mauszeiger | l
HidePlayersBehindYou | Spieler hinter dir verbergen | l
`

const dayzText = `
# Zugang
enableWhitelist | Whitelist | s
forceSameBuild | Gleiche Spielversion verlangen | s
verifySignatures | Mods prüfen | 0=Nein;2=Ja
maxPing | Höchster Ping | n
loginQueueConcurrentPlayers | Gleichzeitig beitretende Spieler | n
loginQueueMaxPlayers | Länge der Warteschlange | n
# Spiel
disable3rdPerson | Dritte Person verbieten | s
disableCrosshair | Fadenkreuz verbieten | s
disablePersonalLight | Eigenes Licht abschalten | s
lightingConfig | Nächte | 0=Heller;1=Dunkler
disableVoN | Sprachchat abschalten | s
vonCodecQuality | Sprachqualität (0 bis 30) | n
motdInterval | Nachrichten alle … Sekunden | n
# Zeit
serverTime | Uhrzeit (SystemTime oder 2026/7/1/12/00) | t
serverTimeAcceleration | Zeitraffer (0.1 bis 64) | n
serverNightTimeAcceleration | Zeitraffer nachts (0.1 bis 64) | n
serverTimePersistent | Uhrzeit nach Neustart behalten | s
# Welt
instanceId | Nummer der Welt (Speicherordner) | n
storageAutoFix | Beschädigte Speicherdateien ersetzen | s
disableBaseDamage | Basen unverwundbar | s
disableContainerDamage | Zelte und Fässer unverwundbar | s
disableRespawnDialog | Auswahl beim Wiedereinstieg abschalten | s
respawnTime | Wiedereinstieg nach Sekunden | n
`

const armaText = `
# Zugang
serverCommandPassword | Passwort für Server-Befehle | t
BattlEye | BattlEye | s | 1
verifySignatures | Mods prüfen | 0=Nein;2=Ja
kickDuplicate | Doppelte IDs entfernen | s
requiredBuild | Mindestversion des Spiels | n
maxPing | Höchster Ping | n
maxPacketLoss | Höchster Paketverlust | n
maxDesync | Höchste Abweichung | n
disconnectTimeout | Trennen nach Sekunden | n | 90
loopback | Nur im lokalen Netz | s
# Spiel
persistent | Läuft ohne Spieler weiter | s
forcedDifficulty | Schwierigkeit | Recruit=Rekrut;Regular=Normal;Veteran=Veteran;Custom=Eigene
autoSelectMission | Mission automatisch wählen | s
randomMissionOrder | Missionen mischen | s
missionsToServerRestart | Neustart nach Missionen | n
voteMissionPlayers | Spieler für den Missionsstart | n
voteThreshold | Mehrheit bei Abstimmungen (0 bis 1) | n
allowedVotedAdminCmds | Befehle gewählter Admins | n
drawingInMap | Zeichnen auf der Karte | s
# Sprache und Text
disableVoN | Sprachchat abschalten | s
vonCodec | Codec | 0=SPEEX;1=OPUS
vonCodecQuality | Sprachqualität (1 bis 30) | n
motdInterval | Nachrichten alle … Sekunden | n
timeStampFormat | Zeit im Protokoll | none=Keine;short=Kurz;full=Voll
statisticsEnabled | Statistik an Bohemia | s
`

const mcText = `
# Allgemein
motd | Beschreibung in der Serverliste | t
gamemode | Spielmodus | survival=Überleben;creative=Kreativ;adventure=Abenteuer;spectator=Zuschauer | survival
difficulty | Schwierigkeit | peaceful=Friedlich;easy=Leicht;normal=Normal;hard=Schwer | easy
hardcore | Hardcore | l | false
pvp | PvP (ältere Versionen) | l | true
force-gamemode | Spielmodus beim Beitreten erzwingen | l | false
allow-flight | Fliegen erlauben (Überleben mit Mods) | l | false
enable-command-block | Befehlsblöcke | l | false
player-idle-timeout | Untätige entfernen nach Minuten (0 = nie) | n | 0
# Zugang
online-mode | Nur gekaufte Accounts | l | true
white-list | Whitelist (nur eingetragene Spieler) | l
enforce-whitelist | Whitelist sofort durchsetzen | l | false
enforce-secure-profile | Signierte Chat-Nachrichten verlangen | l | true
prevent-proxy-connections | Verbindungen über VPN verhindern | l | false
hide-online-players | Spielerliste verbergen | l | false
op-permission-level | Rechte der Operatoren | 1=Spawn-Schutz umgehen;2=Cheats;3=Spieler verwalten;4=Alles | 4
# Welt
level-name | Name der Welt | t | world
level-seed | Seed (nur neue Welten) | t
level-type | Art der Welt (nur neue Welten) | minecraft\:normal=Normal;minecraft\:flat=Flach;minecraft\:large_biomes=Große Biome;minecraft\:amplified=Zerklüftet
generate-structures | Dörfer und Bauwerke | l | true
allow-nether | Nether (ältere Versionen) | l | true
spawn-monsters | Monster (ältere Versionen) | l | true
spawn-animals | Tiere (ältere Versionen) | l | true
spawn-npcs | Dorfbewohner (ältere Versionen) | l | true
spawn-protection | Spawn-Schutz (Blöcke) | n | 16
max-world-size | Radius der Welt | n | 29999984
# Leistung
view-distance | Sichtweite (Chunks) | n | 10
simulation-distance | Aktive Umgebung (Chunks) | n | 10
entity-broadcast-range-percentage | Sichtweite für Tiere und Monster (Prozent) | n | 100
max-tick-time | Abbruch bei Hängern (Millisekunden) | n | 60000
network-compression-threshold | Komprimieren ab Byte | n | 256
pause-when-empty-seconds | Pause ohne Spieler nach Sekunden | n | 60
sync-chunk-writes | Sicheres Schreiben | l | true
# Ressourcenpaket
resource-pack | Adresse | t
resource-pack-sha1 | SHA-1 | t
require-resource-pack | Spieler müssen es annehmen | l | false
`

// arkName is the name of the server in the game. It is not in the start
// command, because that would win over the file.
func arkName(file string) Field {
	return Field{Key: "SessionName", Label: "Servername im Spiel", Format: settings.Ini, File: file, Section: "SessionSettings", Create: true}
}

func arkFields() []Field {
	out := list(settings.Ini, arkCfg, "ServerSettings", `
# Regeln
serverPVE | PvE | b | False
serverHardcore | Hardcore (Tod setzt auf Stufe 1) | b | False
DifficultyOffset | Schwierigkeit (0 bis 1) | n | 0.2
OverrideOfficialDifficulty | Höchste Dino-Stufe geteilt durch 30 (5 = Stufe 150) | n
ShowMapPlayerLocation | Eigene Position auf der Karte | b | False
allowThirdPersonPlayer | Dritte Person | b | False
ServerCrosshair | Fadenkreuz | b | False
ServerForceNoHUD | HUD abschalten | b | False
AllowHitMarkers | Treffer anzeigen | b | True
ShowFloatingDamageText | Schaden als Zahl anzeigen | b | False
globalVoiceChat | Sprachchat für alle | b | False
proximityChat | Chat nur in der Nähe | b | False
alwaysNotifyPlayerJoined | Beitritte melden | b | False
alwaysNotifyPlayerLeft | Verlassen melden | b | False
DisableDeathSpectator | Zuschauen nach dem Tod verbieten | b | False
EnablePVPGamma | Gamma im PvP | b | False
DisablePvEGamma | Gamma im PvE verbieten | b | False
KickIdlePlayersPeriod | Untätige entfernen nach Sekunden | n | 3600
AutoSavePeriodMinutes | Speichern alle … Minuten | n | 15
AdminLogging | Admin-Befehle im Chat zeigen | b | False
SpectatorPassword | Zuschauer-Passwort | t
MaxTribeLogs | Einträge im Stammesprotokoll | n | 100
# Faktoren
XPMultiplier | EP | n | 1
TamingSpeedMultiplier | Zähmtempo | n | 1
HarvestAmountMultiplier | Erntemenge | n | 1
HarvestHealthMultiplier | Haltbarkeit der Rohstoffe | n | 1
ResourcesRespawnPeriodMultiplier | Nachwachsen (kleiner = schneller) | n | 1
ItemStackSizeMultiplier | Stapelgröße | n | 1
DayCycleSpeedScale | Tempo von Tag und Nacht | n | 1
DayTimeSpeedScale | Tempo am Tag | n | 1
NightTimeSpeedScale | Tempo in der Nacht | n | 1
# Spieler
PlayerDamageMultiplier | Schaden | n | 1
PlayerResistanceMultiplier | Erlittener Schaden (kleiner = zäher) | n | 1
PlayerCharacterFoodDrainMultiplier | Hunger | n | 1
PlayerCharacterWaterDrainMultiplier | Durst | n | 1
PlayerCharacterStaminaDrainMultiplier | Ausdauerverbrauch | n | 1
PlayerCharacterHealthRecoveryMultiplier | Heilung | n | 1
OxygenSwimSpeedStatMultiplier | Schwimmtempo durch Sauerstoff | n | 1
# Dinos
DinoCountMultiplier | Anzahl | n | 1
MaxTamedDinos | Gezähmte auf dem Server | n | 5000
MaxPersonalTamedDinos | Gezähmte pro Stamm (0 = ohne Grenze) | n | 0
DinoDamageMultiplier | Schaden wilder Dinos | n | 1
TamedDinoDamageMultiplier | Schaden gezähmter Dinos | n | 1
DinoResistanceMultiplier | Erlittener Schaden wilder Dinos | n | 1
TamedDinoResistanceMultiplier | Erlittener Schaden gezähmter Dinos | n | 1
DinoCharacterFoodDrainMultiplier | Hunger | n | 1
DinoCharacterStaminaDrainMultiplier | Ausdauerverbrauch | n | 1
DinoCharacterHealthRecoveryMultiplier | Heilung | n | 1
RaidDinoCharacterFoodDrainMultiplier | Hunger der Titanosaurier | n | 1
AllowRaidDinoFeeding | Titanosaurier dauerhaft füttern | b | False
AllowFlyerCarryPvE | Flieger tragen Dinos (PvE) | b | False
bForceCanRideFliers | Flieger reiten erzwingen | b
AllowMultipleAttachedC4 | Mehrere C4 pro Dino | b | False
AllowAnyoneBabyImprintCuddle | Jeder darf Babys prägen | b | False
DisableImprintDinoBuff | Bonus durch Prägung abschalten | b | False
DisableDinoDecayPvE | Dinos verfallen nicht (PvE) | b | False
PvEDinoDecayPeriodMultiplier | Dinos verfallen nach (Faktor) | n | 1
AutoDestroyDecayedDinos | Verfallene Dinos löschen | b | False
EnableCryopodNerf | Cryopod schwächt Dinos | b | False
EnableCryoSicknessPVE | Cryo-Krankheit im PvE | b | False
# Gebäude
StructureDamageMultiplier | Schaden der Gebäude | n | 1
StructureResistanceMultiplier | Erlittener Schaden der Gebäude | n | 1
TheMaxStructuresInRange | Gebäude pro Gebiet | n | 10500
PerPlatformMaxStructuresMultiplier | Gebäude pro Plattform (Faktor) | n | 1
PlatformSaddleBuildAreaBoundsMultiplier | Baufläche auf Plattformsätteln | n | 1
DisableStructureDecayPvE | Gebäude verfallen nicht (PvE) | b | False
PvEStructureDecayPeriodMultiplier | Gebäude verfallen nach (Faktor) | n | 1
PvPStructureDecay | Gebäude verfallen im PvP | b | False
AutoDestroyOldStructuresMultiplier | Alte Gebäude löschen (Faktor, 0 = nie) | n | 0
FastDecayUnsnappedCoreStructures | Lose Fundamente verfallen schneller | b | False
OnlyAutoDestroyCoreStructures | Nur Grundbauteile löschen | b | False
AlwaysAllowStructurePickup | Gebäude immer aufheben | b | False
StructurePickupTimeAfterPlacement | Aufheben möglich für Sekunden | n | 30
StructurePickupHoldDuration | Zum Aufheben halten (Sekunden) | n | 0.5
StructurePreventResourceRadiusMultiplier | Rohstoffe wachsen neben Gebäuden (Abstand) | n | 1
AllowIntegratedSPlusStructures | S+-Gebäude | b | True
AllowCaveBuildingPvE | Bauen in Höhlen (PvE) | b | False
AllowCaveBuildingPvP | Bauen in Höhlen (PvP) | b | True
AllowCrateSpawnsOnTopOfStructures | Abwürfe auf Gebäuden | b | False
OverrideStructurePlatformPrevention | Türme auf Plattformen | b | False
# PvP und Stämme
PreventOfflinePvP | Schutz, wenn niemand online ist | b | False
PreventOfflinePvPInterval | Schutz beginnt nach Sekunden | n | 0
PreventTribeAlliances | Bündnisse verbieten | b | False
TribeNameChangeCooldown | Stammesname änderbar nach Minuten | n | 15
MaxTributeDinos | Dinos im Transfer | n | 20
MaxTributeItems | Gegenstände im Transfer | n | 50
# Transfer zwischen Servern
NoTributeDownloads | Alle Downloads verbieten | b | False
PreventDownloadSurvivors | Download von Spielern verbieten | b | False
PreventDownloadItems | Download von Gegenständen verbieten | b | False
PreventDownloadDinos | Download von Dinos verbieten | b | False
PreventUploadSurvivors | Upload von Spielern verbieten | b | False
PreventUploadItems | Upload von Gegenständen verbieten | b | False
PreventUploadDinos | Upload von Dinos verbieten | b | False
TributeCharacterExpirationSeconds | Hochgeladene Spieler verfallen nach Sekunden | n |
TributeDinoExpirationSeconds | Hochgeladene Dinos verfallen nach Sekunden | n |
TributeItemExpirationSeconds | Hochgeladene Gegenstände verfallen nach Sekunden | n |
MinimumDinoReuploadInterval | Dino erneut hochladen erst nach Sekunden | n |
CrossARKAllowForeignDinoDownloads | Dinos aus anderen Karten auf Aberration | b | False
# Wetter und Krankheit
DisableWeatherFog | Nebel abschalten | b | False
PreventDiseases | Krankheiten abschalten | b | False
NonPermanentDiseases | Krankheiten enden mit dem Tod | b | False
PreventSpawnAnimations | Aufwach-Animation abschalten | b | False
RandomSupplyCratePoints | Abwürfe an zufälligen Orten | b | False
ClampResourceHarvestDamage | Ernte nach Schaden begrenzen | b | False
ClampItemStats | Werte von Gegenständen begrenzen | b | False
`)
	out = append(out, list(settings.Ini, arkCfg, "MessageOfTheDay", `
# Begrüßung
Message | Nachricht | t
Duration | Anzeige in Sekunden | n | 20
`)...)
	const mode = "/script/shootergame.shootergamemode"
	out = append(out, list(settings.Ini, arkGame, mode, `
# Zucht
MatingIntervalMultiplier | Pause zwischen Paarungen (kleiner = kürzer) | n | 1
MatingSpeedMultiplier | Tempo der Paarung | n | 1
EggHatchSpeedMultiplier | Bruttempo | n | 1
BabyMatureSpeedMultiplier | Tempo beim Aufwachsen | n | 1
BabyFoodConsumptionSpeedMultiplier | Hunger der Babys | n | 1
BabyCuddleIntervalMultiplier | Abstand beim Kuscheln (kleiner = öfter) | n | 1
BabyCuddleGracePeriodMultiplier | Zeit zum Kuscheln | n | 1
BabyCuddleLoseImprintQualitySpeedMultiplier | Verlust der Prägung | n | 1
BabyImprintAmountMultiplier | Prägung pro Kuscheln | n | 1
BabyImprintingStatScaleMultiplier | Bonus durch Prägung | n | 1
LayEggIntervalMultiplier | Abstand zwischen Eiern | n | 1
# EP nach Tätigkeit
KillXPMultiplier | Töten | n | 1
HarvestXPMultiplier | Ernten | n | 1
CraftXPMultiplier | Herstellen | n | 1
GenericXPMultiplier | Zeit | n | 1
SpecialXPMultiplier | Besonderes | n | 1
OverrideMaxExperiencePointsPlayer | Höchste EP der Spieler | n
OverrideMaxExperiencePointsDino | Höchste EP der Dinos | n
# Ernte und Verfall
DinoHarvestingDamageMultiplier | Ernteschaden der Dinos | n | 3.2
PlayerHarvestingDamageMultiplier | Ernteschaden der Spieler | n | 1
GlobalSpoilingTimeMultiplier | Verderben (größer = später) | n | 1
GlobalItemDecompositionTimeMultiplier | Gegenstände verschwinden (größer = später) | n | 1
GlobalCorpseDecompositionTimeMultiplier | Leichen verschwinden (größer = später) | n | 1
CropGrowthSpeedMultiplier | Pflanzen wachsen | n | 1
CropDecaySpeedMultiplier | Pflanzen vergehen | n | 1
PoopIntervalMultiplier | Abstand beim Kot | n | 1
HairGrowthSpeedMultiplier | Haarwuchs | n | 1
SupplyCrateLootQualityMultiplier | Beute in Abwürfen | n | 1
FishingLootQualityMultiplier | Beute beim Angeln | n | 1
CraftingSkillBonusMultiplier | Bonus durch Handwerk | n | 1
CustomRecipeEffectivenessMultiplier | Wirkung eigener Rezepte | n | 1
FuelConsumptionIntervalMultiplier | Brennstoff hält länger | n | 1
ResourceNoReplenishRadiusPlayers | Rohstoffe neben Spielern (Abstand) | n | 1
ResourceNoReplenishRadiusStructures | Rohstoffe neben Gebäuden (Abstand) | n | 1
# Weitere Regeln
bAllowUnlimitedRespecs | Mindwipe beliebig oft | b | False
bAutoUnlockAllEngrams | Alle Engramme freischalten | b | False
bOnlyAllowSpecifiedEngrams | Nur festgelegte Engramme | b | False
bDisableFriendlyFire | Kein Schaden an Mitgliedern (PvP) | b | False
bPvEDisableFriendlyFire | Kein Schaden an Mitgliedern (PvE) | b | False
bAllowCustomRecipes | Eigene Rezepte | b | True
bAllowUnclaimDinos | Dinos freigeben | b | True
bDisableDinoRiding | Reiten verbieten | b | False
bDisableDinoTaming | Zähmen verbieten | b | False
bDisableStructurePlacementCollision | Bauen durch Gelände | b | False
bUseSingleplayerSettings | Einstellungen wie im Einzelspieler | b | False
bUseCorpseLocator | Lichtstrahl über der Leiche | b | True
bShowCreativeMode | Kreativmodus | b | False
bPvEAllowTribeWar | Stammeskriege im PvE | b | True
bPvEAllowTribeWarCancel | Stammeskriege abbrechen | b | False
bIncreasePvPRespawnInterval | Längerer Wiedereinstieg im PvP | b | True
MaxNumberOfPlayersInTribe | Spieler pro Stamm (0 = ohne Grenze) | n | 0
MaxAlliancesPerTribe | Bündnisse pro Stamm | n
MaxTribesPerAlliance | Stämme pro Bündnis | n
# Türme
bLimitTurretsInRange | Türme pro Gebiet begrenzen | b | True
LimitTurretsNum | Türme pro Gebiet | n | 100
LimitTurretsRange | Gebiet der Grenze | n | 10000
bHardLimitTurretsInRange | Feste Grenze | b | False
PvPZoneStructureDamageMultiplier | Schaden an Gebäuden in Höhlen | n | 6
StructureDamageRepairCooldown | Reparieren nach Schaden (Sekunden) | n | 180
`)...)
	stats := []struct {
		n    int
		name string
	}{{0, "Leben"}, {1, "Ausdauer"}, {2, "Betäubung"}, {3, "Sauerstoff"}, {4, "Nahrung"}, {5, "Wasser"}, {7, "Gewicht"}, {8, "Nahkampf"}, {9, "Tempo"}, {10, "Widerstand"}, {11, "Handwerk"}}
	for _, g := range []struct{ key, title string }{
		{"PerLevelStatsMultiplier_Player", "Werte pro Stufe: Spieler"},
		{"PerLevelStatsMultiplier_DinoTamed", "Werte pro Stufe: gezähmte Dinos"},
		{"PerLevelStatsMultiplier_DinoWild", "Werte pro Stufe: wilde Dinos"},
	} {
		for _, s := range stats {
			if s.n > 9 && !strings.HasSuffix(g.key, "Player") || s.n == 5 && !strings.HasSuffix(g.key, "Player") {
				continue
			}
			out = append(out, Field{Key: fmt.Sprintf("%s[%d]", g.key, s.n), Label: s.name, Format: settings.Ini, File: arkGame,
				Section: mode, Number: true, Group: g.title, Create: true, Def: "Standard"})
		}
	}
	return out
}
