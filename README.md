# Gameserver-Webinterface

Ein Master mit Weboberfläche steuert beliebig viele Slaves, auf denen Steam- und Minecraft-Gameserver laufen.

- `cmd/gsw-master`, `internal/master`: Weboberfläche, Accounts, Datenbank (SQLite)
- `cmd/gsw-slave`, `internal/slave`: Agent auf den Gameserver-Rechnern (SteamCMD, systemd)
- `internal/games`: Spielvorlagen und Spielekatalog
- `packaging/`: Ubuntu-Pakete

Installation: [docs/INSTALL.md](docs/INSTALL.md). Konzept: [docs/Konzept.pdf](docs/Konzept.pdf).

## Bauen und testen (Linux, Go 1.27)

    go test ./...
    packaging/build-deb.sh 0.10.0     # erzeugt dist/*.deb und dist/*.tar.gz

## Stand: Stufe 8

Vorhanden: beide Logins (Administratoren mit zweitem Faktor), Accounts mit Rechten pro
Server, "Passwort vergessen", Slaves mit Name und RAM-Grenze, Einrichtungsassistent mit
über 120 Spielvorlagen und eigener App-ID, Windows-Server über Wine (zum Beispiel ARK:
Survival Ascended, V Rising, Enshrouded), Minecraft Java (Vanilla und Paper) samt Java,
Minecraft Bedrock, TeamSpeak 3 und 6, FiveM und RedM,
Modpacks von Modrinth, Feed the Beast, Technic und CurseForge (mit Forge, NeoForge, Fabric, Quilt), Installieren, Starten, Stoppen, Live-Konsole mit
Befehlen, Updates, Backups mit Wiederherstellen und Download, Einstellungsformular mit Gruppen und Suche,
Config-Editor, Workshop-Mods (DayZ, Arma 3, Project Zomboid), Steam-Zugänge,
anpassbare Startbefehle, Installation als normaler User oder systemweit, Spielerzahl und
Slots, Verlauf von CPU und RAM, Umzug auf einen anderen Slave, Zeitpläne für Backups, Neustarts und
Updates, Dateimanager mit Entpacken von ZIP und tar.gz, Discord-Meldungen und
Backup-Kopien per SFTP auf einen zweiten Ort.

Mit echten Servern erprobt sind bisher Counter-Strike 2, ARK: Survival Evolved und Minecraft
(Vanilla, Paper und Modpacks). Installation, Start und Stopp sind auch mit den echten Servern von
Minecraft Bedrock, TeamSpeak 3 und TeamSpeak 6 geprüft, FiveM nur bis zur Prüfung des Lizenzschlüssels. CurseForge ist nur gegen einen nachgebauten Dienst getestet. Die übrigen Vorlagen folgen den Startparametern von LinuxGSM.
Die Windows-Vorlagen folgen den Startparametern der [Pelican-Eggs](https://github.com/pelican-eggs/games-steamcmd)
(MIT-Lizenz). Wine selbst ist mit einem kleinen Windows-Testserver geprüft, noch mit keinem dieser Spiele.

Der Spielekatalog und die Startparameter stammen aus den Konfigurationen von
[LinuxGSM](https://github.com/GameServerManagers/LinuxGSM) (MIT-Lizenz, Daniel Gibbs).
Die Beispielkonfigurationen in `internal/games/configs` kommen aus
[Game-Server-Configs](https://github.com/GameServerManagers/Game-Server-Configs). Dieses
Repository nennt keine Lizenz.
