# Gameserver-Webinterface

Ein Master mit Weboberfläche steuert beliebig viele Slaves, auf denen Steam- und Minecraft-Gameserver laufen.

- `cmd/gsw-master`, `internal/master`: Weboberfläche, Accounts, Datenbank (SQLite)
- `cmd/gsw-slave`, `internal/slave`: Agent auf den Gameserver-Rechnern (SteamCMD, systemd)
- `internal/games`: Spielvorlagen und Spielekatalog
- `packaging/`: Ubuntu-Pakete

Installation: [docs/INSTALL.md](docs/INSTALL.md). Konzept: [docs/Konzept.pdf](docs/Konzept.pdf).

## Lizenz

Du darfst den Code ansehen und das Programm unverändert benutzen. Verändern, Weitergeben und Verkaufen geht nur mit
Zustimmung, und niemand darf es als sein eigenes Werk ausgeben. Es gilt der Text in [LICENSE](LICENSE). Teile von anderen
stehen in [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

## Bauen und testen (Linux, Go 1.27)

    go test ./...
    packaging/build-deb.sh 0.23.2     # erzeugt dist/*.deb und dist/*.tar.gz

## Stand: Stufe 10

Vorhanden: beide Logins (Authentifikator für Administratoren Pflicht, für User freiwillig), Accounts mit Rechten pro
Server, "Passwort vergessen", Slaves mit Name und RAM-Grenze, Einrichtungsassistent mit
158 Vorlagen und eigener App-ID, Windows-Server über Wine (zum Beispiel ARK:
Survival Ascended, V Rising, Enshrouded, SCUM, Icarus), Minecraft Java (Vanilla und Paper) samt Java,
Minecraft Bedrock, TeamSpeak 3 und 6, FiveM und RedM, Factorio, Hytale, Vintage Story und BeamMP,
Landwirtschafts-Simulator 22 und 25 (das Spiel lädt der Besitzer hoch),
Trackmania (2020) und Trackmania Nations Forever mit eigener Seite für Maps, Modi und Spieler samt Suche bei Trackmania Exchange,
dazu eigene Texte, Buttons, Banner, Musik, Quiz und K.-o.-Cup im Spiel, die Controller Trakman, XAseco und PyPlanet mit Datenbank, Rekorde und eine öffentliche Seite,
Romestead, VEIN, Nightingale, Smalland, ASKA, Sunkenland, Path of Titans, tModLoader, Luanti, open.mp und Multi Theft Auto,
Modpacks von Modrinth, Feed the Beast, Technic und CurseForge (mit Forge, NeoForge, Fabric, Quilt), Installieren, Starten, Stoppen, Live-Konsole mit
Befehlen, Updates, Backups mit Wiederherstellen und Download, Einstellungsformular mit Gruppen und Suche,
Config-Editor, Mod-Manager für den Steam Workshop mit Suche (ARK: Survival Evolved, Conan Exiles, Garry's Mod,
Don't Starve Together, DayZ, Arma 3 und 15 weitere Spiele), Steam-Zugänge,
anpassbare Startbefehle, Installation als normaler User oder systemweit, Spielerzahl und
Slots, Verlauf von CPU und RAM, Umzug auf einen anderen Slave, Zeitpläne für Backups, Neustarts,
Updates und Mods, Dateimanager mit Entpacken von ZIP und tar.gz, Discord-Meldungen und
Backup-Kopien per SFTP auf einen zweiten Ort und ein SFTP-Zugang für User auf ihre eigenen Server.

Die Bilder der Spiele gehören den Herstellern und liegen nicht in diesem Repository. Der Master lädt sie beim ersten
Anzeigen von Steam oder vom Hersteller. Ein eigenes Bild lässt sich unter „Spiele“ hochladen. Die Schrift ist
[Red Hat Display und Text](https://github.com/RedHatOfficial/RedHatFont) (SIL Open Font License).

Mit echten Servern und Spielern erprobt sind bisher Counter-Strike 2, ARK: Survival Evolved samt Mods und Cluster,
ARK: Survival Ascended (über Wine) und Minecraft (Vanilla, Paper und Modpacks). Installation, Start und Stopp sind auch mit den echten Servern von
Minecraft Bedrock, TeamSpeak 3 und TeamSpeak 6 geprüft, FiveM nur bis zur Prüfung des Lizenzschlüssels.
Bei Factorio und Vintage Story sind Installation, Start und Stopp mit den echten Servern geprüft, aber ohne Spieler und ohne
Anmeldung beim Hersteller. Hytale ist nur bis zur Anmeldung geprüft, BeamMP nur bis zur Prüfung des AuthKeys.
Beide Trackmania-Server, tModLoader, Luanti und Multi Theft Auto sind mit den echten Servern über das Webinterface geprüft, Trackmania nur im lokalen Netz ohne Server-Login und ohne Spieler: Das Aussehen von Buttons, Fenstern und Banner ist noch nicht im Spiel selbst angesehen worden.
Von open.mp ist der echte Server gestartet worden, Path of Titans ist nur bis zur Prüfung des Tokens geprüft.
Romestead, VEIN, Nightingale, Smalland, ASKA und Sunkenland folgen den Anleitungen und sind noch nicht mit den echten Servern geprüft.
Der Landwirtschafts-Simulator ist nur mit einem Ersatzprogramm und einem echten Inno-Setup-Installer geprüft, noch nicht mit dem Spiel. CurseForge ist nur gegen einen nachgebauten Dienst getestet. Die übrigen Vorlagen folgen den Startparametern von LinuxGSM.
Die Windows-Vorlagen folgen den Startparametern der [Pelican-Eggs](https://github.com/pelican-eggs/games-steamcmd)
(MIT-Lizenz). Wine selbst ist mit einem kleinen Windows-Testserver geprüft, von diesen Spielen bisher nur ARK: Survival Ascended.

Die Workshop-Suche ist gegen die echte Steam-Seite geprüft. Mods bei ARK laufen auf echten Servern, bei den anderen Spielen ist das Laden nur mit nachgebauten Dateien getestet. Die Ordner folgen LinuxGSM,
das Entpacken der ARK-Mods folgt [ARK Server Tools](https://github.com/arkmanager/ark-server-tools) (beide MIT-Lizenz).

Der Spielekatalog und die Startparameter stammen aus den Konfigurationen von
[LinuxGSM](https://github.com/GameServerManagers/LinuxGSM) (MIT-Lizenz, Daniel Gibbs).
Die Beispielkonfigurationen in `internal/games/configs` kommen aus
[Game-Server-Configs](https://github.com/GameServerManagers/Game-Server-Configs). Dieses
Repository nennt keine Lizenz.
