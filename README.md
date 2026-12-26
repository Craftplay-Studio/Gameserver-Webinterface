# Gameserver-Webinterface

Ein Master mit Weboberfläche steuert beliebig viele Slaves, auf denen Steam-Gameserver laufen.

- `cmd/gsw-master`, `internal/master`: Weboberfläche, Accounts, Datenbank (SQLite)
- `cmd/gsw-slave`, `internal/slave`: Agent auf den Gameserver-Rechnern (SteamCMD, systemd)
- `internal/games`: Spielvorlagen (CS2, Rust, Valheim) und Spielekatalog
- `packaging/`: Ubuntu-Pakete

Installation: [docs/INSTALL.md](docs/INSTALL.md). Konzept: [docs/Konzept.pdf](docs/Konzept.pdf).

## Bauen und testen (Linux, Go 1.27)

    go test ./...
    packaging/build-deb.sh 0.2.1     # erzeugt dist/*.deb und dist/*.tar.gz

## Stand: Stufe 1

Vorhanden: beide Logins (Administratoren mit zweitem Faktor), Accountverwaltung,
"Passwort vergessen", Slaves mit Name und RAM-Grenze, Serverübersicht,
Einrichtungsassistent, Spieleseite, Installieren, Starten, Stoppen, Konsolenausgabe,
anpassbare Startbefehle, Installation als normaler User oder systemweit.

Noch nicht: Steam-Accounts, Backups, Updates nach Zeitplan, Befehle an die Konsole,
Mods, Config-Editor, Einstellungsformular, weitere Vorlagen.

Der Spielekatalog stammt aus den Konfigurationen von
[LinuxGSM](https://github.com/GameServerManagers/LinuxGSM) (MIT-Lizenz, Daniel Gibbs).
