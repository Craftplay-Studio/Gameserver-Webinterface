# Gameserver-Webinterface

Ein Master mit Weboberfläche steuert beliebig viele Slaves, auf denen Steam-Gameserver laufen.

- `cmd/gsw-master`, `internal/master`: Weboberfläche, Accounts, Datenbank (SQLite)
- `cmd/gsw-slave`, `internal/slave`: Agent auf den Gameserver-Rechnern (SteamCMD, systemd)
- `internal/games`: Spielvorlagen und Spielekatalog
- `packaging/`: Ubuntu-Pakete

Installation: [docs/INSTALL.md](docs/INSTALL.md). Konzept: [docs/Konzept.pdf](docs/Konzept.pdf).

## Bauen und testen (Linux, Go 1.27)

    go test ./...
    packaging/build-deb.sh 0.5.0     # erzeugt dist/*.deb und dist/*.tar.gz

## Stand: Stufe 3

Vorhanden: beide Logins (Administratoren mit zweitem Faktor), Accounts mit Rechten pro
Server, "Passwort vergessen", Slaves mit Name und RAM-Grenze, Einrichtungsassistent mit
zwölf Vorlagen und eigener App-ID, Installieren, Starten, Stoppen, Live-Konsole mit
Befehlen, Updates, Backups mit Wiederherstellen und Download, Einstellungsformular,
Config-Editor, Workshop-Mods (DayZ, Arma 3, Project Zomboid), Steam-Zugänge,
anpassbare Startbefehle, Installation als normaler User oder systemweit, Spielerzahl und
Slots, Zeitpläne für Backups, Neustarts und Updates, Dateimanager, Discord-Meldungen und
Backup-Kopien per SFTP auf einen zweiten Ort.

Noch nicht: Windows-Spiele und Plattformen außerhalb von Steam.

Die Vorlagen sind noch nicht alle mit echten Spielservern erprobt.

Der Spielekatalog stammt aus den Konfigurationen von
[LinuxGSM](https://github.com/GameServerManagers/LinuxGSM) (MIT-Lizenz, Daniel Gibbs).
