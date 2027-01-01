# Gameserver-Webinterface

Verwalte deine Gameserver im Browser: anlegen, starten, einstellen, sichern und mit deinen Leuten teilen. Es gibt
163 fertige Vorlagen, dazu kannst du jeden anderen Steam-Server über seine App-ID anlegen.

Das Programm besteht aus zwei Teilen:

- **Master:** die Weboberfläche mit eigenem Webserver, Accounts und Datenbank. Davon brauchst du einen.
- **Slave:** läuft auf jedem Rechner, auf dem Gameserver laufen sollen. Ein Master steuert beliebig viele Slaves.

Beide können auf demselben Rechner laufen.

**Inhalt:** [Funktionen](#funktionen) · [Voraussetzungen](#voraussetzungen) · [Installation](#installation-schritt-für-schritt) ·
[Spiele](#spiele) · [Landwirtschafts-Simulator](#landwirtschafts-simulator-22-und-25) · [Updates](#updates) · [Hilfe](#hilfe) · [Lizenz](#lizenz)

## Funktionen

- **Übersicht:** Status, Spieler, CPU und RAM aktualisieren sich von selbst. Admins sehen dort auch CPU, RAM und Festplatte jedes Slaves. Suchen, filtern und mehrere Server auf einmal starten oder stoppen.
- **Server:** Live-Konsole mit Befehlen, Einstellungsformular, Config-Editor, eigener Startbefehl, Verlauf von CPU und RAM.
- **Spieler:** sehen, wer online ist, und je nach Spiel kicken und bannen. Neustarts lassen sich im Spiel ankündigen.
- **Mods:** Steam Workshop mit Suche, Modpacks für Minecraft (Modrinth, Feed the Beast, Technic, CurseForge), Maps, Extras und Controller für Trackmania.
- **Backups:** von Hand oder nach Zeitplan, auf Wunsch zusätzlich per SFTP an einen zweiten Ort. Wiederherstellen geht im Browser.
- **Dateien:** Dateimanager im Browser und SFTP-Zugang pro User.
- **User:** Rechte pro Server, Zwei-Faktor-Anmeldung, „Passwort vergessen“ per E-Mail. Steam-Zugänge sehen die User nicht.
- **Eigener Auftritt:** Name, Logo und Farbe änderst du im Webinterface. Auf Wunsch gibt es eine öffentliche Statusseite.
- **Android-App:** Server starten und stoppen, Konsole, Spieler und Auslastung auf dem Handy. Sie braucht ab Version 0.31.0 nur die Adresse des Webinterface und deine Zugangsdaten. Mehr dazu in [docs/android.md](docs/android.md).
- **Betrieb:** Updates per Klick, Umzug auf einen anderen Slave, Meldungen in Discord.

## Voraussetzungen

### Hardware

| | Master | Slave |
| --- | --- | --- |
| Prozessor | 64 Bit von Intel oder AMD (x86-64), 1 Kern | 64 Bit von Intel oder AMD (x86-64), ab 2 Kernen. Viele Spiele brauchen vor allem schnelle Kerne |
| Arbeitsspeicher | Das Programm braucht rund 100 MB | Rund 50 MB, dazu der RAM deiner Gameserver (siehe [Spiele](#spiele)) |
| Festplatte | 1 GB | Platz für Spiele und Backups, am besten SSD. Ein Backup enthält den ganzen Serverordner |
| Netz | Ein freier Port ab 1024, zum Beispiel 8443 | Port 9440 für den Master, dazu die Ports der Spiele |

ARM-Rechner wie der Raspberry Pi gehen nicht. Die Werte für Kerne und Festplatte sind Empfehlungen.

### Software

| System | Status |
| --- | --- |
| Ubuntu 24.04 | empfohlen, damit wird entwickelt |
| Debian 13 | getestet, ab Version 0.25.1 |
| Debian 12 | getestet, ab Version 0.25.1. Die Controller für Trackmania (Trakman, XAseco, PyPlanet) laufen hier nicht |

- systemd muss laufen, das ist bei diesen Systemen der Normalfall.
- Eine Domain oder Subdomain für den Master, am besten mit Zertifikat. Zum Ausprobieren geht es auch ohne.
- Eine Authentifikator-App auf dem Handy, für Administratoren ist sie Pflicht.
- Internetzugang. SteamCMD, Java, Wine und die Spiele lädt der Slave selbst.
- Ein eigener Webserver, PHP oder eine Datenbank sind nicht nötig. Hinter Plesk oder nginx geht es auch.

Auf Debian sind Installation, Start und Stopp mit Minecraft Java geprüft, unter Debian 13 auch Trackmania Nations Forever
mit Controller. Windows-Server über Wine sind dort noch nicht geprüft.

## Installation Schritt für Schritt

So installierst du Master und Slave auf einem Rechner als normaler User. In den Befehlen ersetzt du `DEINUSER`.
Wer lieber systemweit mit `.deb`-Paketen installiert, findet das in der [ausführlichen Anleitung](docs/INSTALL.md#b-systemweite-installation-mit-root).

**1. Rechner vorbereiten** (einmalig, mit root-Rechten). Auf Debian fehlt `sudo` manchmal, dann führst du die Befehle ohne `sudo` als root aus.

Ubuntu 24.04:

    sudo apt update
    sudo apt install curl lib32gcc-s1 lib32stdc++6 lib32z1 libatomic1 libpulse0 libfontconfig1 libicu74

Debian 13 (bei Debian 12 heißt das letzte Paket `libicu72`):

    sudo apt update
    sudo apt install curl dbus-user-session lib32gcc-s1 lib32stdc++6 lib32z1 libatomic1 libpulse0 libfontconfig1 libicu76

**2. User anlegen**, unter dem alles läuft. Hast du schon einen, reicht die zweite Zeile:

    sudo adduser DEINUSER
    sudo loginctl enable-linger DEINUSER

Die zweite Zeile sorgt dafür, dass alles nach dem Abmelden und nach einem Neustart weiterläuft.

**3. Nur Ubuntu: Abschottung erlauben.** Damit kommt ein Gameserver nicht an die Dateien der anderen. Ubuntu verbietet normalen
Usern diese Technik, Debian erlaubt sie. Die Zeilen lockern diesen Schutz für alle Programme auf dem Rechner:

    echo 'kernel.apparmor_restrict_unprivileged_userns=0' | sudo tee /etc/sysctl.d/60-gsw.conf
    sudo sysctl --system

**4. Herunterladen und entpacken.** Melde dich direkt per SSH als `DEINUSER` an, nicht mit `su`:

    curl -s https://api.github.com/repos/Craftplay-Studio/Gameserver-Webinterface/releases/latest | grep -o 'https://[^"]*linux-amd64.tar.gz' | head -n 1 | xargs curl -LO
    tar xzf gsw-*-linux-amd64.tar.gz
    cd gsw-*/

Oder du lädst die Datei von der [Seite mit den Releases](https://github.com/Craftplay-Studio/Gameserver-Webinterface/releases/latest).

**5. Slave einrichten.** Am Ende steht ein Key, der mit `GSW1-` beginnt. Den brauchst du in Schritt 8:

    ./gsw-slave setup

**6. Master einrichten.** Das Setup fragt nach Domain, Port, Zertifikat und dem ersten Administrator:

    ./gsw-master setup

Ohne eigenes Zertifikat erzeugt es eines, vor dem der Browser warnt. Wie du Let's Encrypt oder Plesk nutzt, steht in der
[Anleitung](docs/INSTALL.md#als-user).

**7. Firewall öffnen**, falls `ufw` läuft. Hat dein Anbieter eine eigene Firewall, gib die Ports auch dort frei:

    sudo ufw allow 8443/tcp

Welche Ports ein Spiel braucht, zeigt der Assistent beim Anlegen des Servers.

**8. Anmelden und Slave verbinden:**

1. Öffne `https://DEINE-DOMAIN:8443/admin/login`. Lass den Code beim ersten Mal leer und scanne danach den QR-Code mit der App.
2. Klick unter „Einstellungen“ → „Slaves“ auf „Slave hinzufügen“. Auf demselben Rechner ist die Adresse `127.0.0.1` und der Port `9440`. Trag dazu den Key ein und wie viel RAM für Gameserver da ist. Zusammen dürfen die Server mehr zugewiesen bekommen, solange nicht alle gleichzeitig laufen.
3. Trag unter „Einstellungen“ → „E-Mail-Server“ deinen SMTP-Zugang ein, damit „Passwort vergessen“ funktioniert.

**9. Ersten Gameserver anlegen:** Klick auf „+ Server erstellen“, wähle Spiel, Slave, RAM und Ports. Danach installiert der Slave das Spiel, und du drückst „Starten“.

**Weitere Slaves:** Auf jedem weiteren Rechner machst du die Schritte 1 bis 5. Gib dort Port 9440 nur für den Master frei, mit
`sudo ufw allow from MASTER-IP to any port 9440 proto tcp`. Danach trägst du den Slave wie in Schritt 8 ein.

## Spiele

Die RAM-Werte sind die Vorgaben des Assistenten und lassen sich ändern. „–“ beim Platz heißt, dass wir keinen Wert kennen.

- **Zusätzliche Pakete:** Der Assistent zeigt den passenden Befehl für das System deines Slaves an.
- **Steam-Zugang nötig:** Ein Administrator hinterlegt den Account unter „Einstellungen“ → „Steam-Login“. User sehen ihn nicht.
- **Spiel nicht dabei?** Mit „Eigene App-ID“ legst du jeden Steam-Server an, auch Windows-Server.

<details>
<summary><b>Alle 163 Vorlagen anzeigen</b></summary>

| Spiel | RAM | Platz | Hinweis |
| --- | --- | --- | --- |
| 7 Days to Die | 8 GB | ca. 15 GB | – |
| Abiotic Factor | 6 GB | – | Windows-Server über Wine |
| Action Half-Life | 2 GB | – | – |
| Action: Source | 2 GB | – | Steam-Zugang nötig |
| American Truck Simulator | 4 GB | – | zusätzliche Pakete |
| ARK: Survival Ascended | 16 GB | ca. 35 GB | Windows-Server über Wine |
| ARK: Survival Evolved | 12 GB | ca. 25 GB | – |
| Arma 3 | 8 GB | ca. 10 GB | Steam-Zugang nötig |
| Arma Reforger | 8 GB | – | zusätzliche Pakete |
| ASKA | 8 GB | ca. 10 GB | Windows-Server über Wine |
| Assetto Corsa | 2 GB | – | Steam-Zugang nötig |
| ASTRONEER | 4 GB | – | Windows-Server über Wine |
| Avorion | 4 GB | – | – |
| Ballistic Overkill | 4 GB | – | – |
| Barotrauma | 4 GB | – | – |
| Base Defense | 2 GB | – | – |
| Battlefield 1942 | 1 GB | ca. 1 GB | nur privat, nicht gewerblich |
| Battlefield 2 | 1 GB | ca. 1 GB | nur privat, nicht gewerblich |
| Battlefield Vietnam | 1 GB | ca. 1 GB | nur privat, nicht gewerblich |
| BeamMP (BeamNG.drive) | 1 GB | ca. 1 GB | kostenloser AuthKey nötig |
| Black Mesa: Deathmatch | 2 GB | – | – |
| Blade Symphony | 2 GB | – | Steam-Zugang nötig |
| BrainBread 2 | 2 GB | – | zusätzliche Pakete |
| BrainBread | 2 GB | – | – |
| Call of Duty 4: Modern Warfare | 2 GB | ca. 4 GB | eigenes Spiel nötig |
| Call of Duty: World at War | 2 GB | ca. 9 GB | eigenes Spiel nötig |
| Chivalry: Medieval Warfare | 4 GB | – | – |
| Codename CURE | 2 GB | – | – |
| Colony Survival | 4 GB | – | – |
| Conan Exiles | 12 GB | – | – |
| Core Keeper | 4 GB | – | zusätzliche Pakete |
| Counter-Strike 1.6 | 2 GB | – | – |
| Counter-Strike 2 | 4 GB | ca. 70 GB | – |
| Counter-Strike: Condition Zero | 2 GB | – | – |
| Counter-Strike: Global Offensive | 2 GB | ca. 35 GB | – |
| Counter-Strike: Source | 2 GB | – | – |
| Craftopia | 4 GB | – | – |
| Day of Defeat: Source | 2 GB | – | – |
| Day of Defeat | 2 GB | – | – |
| Day of Dragons | 8 GB | – | – |
| Day of Infamy | 2 GB | – | – |
| DayZ | 8 GB | ca. 10 GB | Steam-Zugang nötig |
| Deathmatch Classic | 2 GB | – | – |
| Der Herr der Ringe: Return to Moria | 8 GB | – | Windows-Server über Wine |
| Don't Starve Together | 4 GB | – | zusätzliche Pakete |
| Double Action: Boogaloo | 2 GB | – | – |
| Dystopia | 2 GB | – | zusätzliche Pakete |
| Eco | 8 GB | – | zusätzliche Pakete |
| Empires Mod | 2 GB | – | – |
| Enshrouded | 8 GB | – | Windows-Server über Wine |
| Euro Truck Simulator 2 | 4 GB | – | zusätzliche Pakete |
| Factorio | 2 GB | ca. 3 GB | – |
| Fistful of Frags | 2 GB | – | – |
| FiveM (GTA V) | 4 GB | ca. 2 GB | kostenloser Lizenzschlüssel nötig |
| FOUNDRY | 6 GB | – | Windows-Server über Wine |
| Garry's Mod | 4 GB | ca. 10 GB | – |
| Ground Branch | 6 GB | – | Windows-Server über Wine |
| Half-Life 2: Deathmatch | 2 GB | – | – |
| Half-Life Deathmatch: Source | 2 GB | – | – |
| Half-Life: Deathmatch | 2 GB | – | – |
| Half-Life: Opposing Force | 2 GB | – | – |
| HumanitZ | 8 GB | – | – |
| Hurtworld | 4 GB | – | zusätzliche Pakete |
| HYPERCHARGE: Unboxed | 8 GB | – | – |
| Hytale | 6 GB | ca. 10 GB | Hytale-Konto nötig |
| Icarus | 12 GB | ca. 20 GB | Windows-Server über Wine |
| Insurgency: Sandstorm | 8 GB | – | – |
| Insurgency | 2 GB | – | – |
| IOSoccer | 2 GB | – | – |
| Jabroni Brawl: Episode 3 | 2 GB | – | – |
| Just Cause 2 Multiplayer | 4 GB | – | – |
| Just Cause 3 Multiplayer | 4 GB | – | zusätzliche Pakete |
| Killing Floor 2 | 4 GB | ca. 35 GB | – |
| Killing Floor | 4 GB | – | Steam-Zugang nötig |
| Landwirtschafts-Simulator 22 | 8 GB | ca. 120 GB | zusätzliche Pakete, [eigene Lizenz und Installer nötig](#landwirtschafts-simulator-22-und-25) |
| Landwirtschafts-Simulator 25 | 8 GB | ca. 120 GB | zusätzliche Pakete, [eigene Lizenz und Installer nötig](#landwirtschafts-simulator-22-und-25) |
| Left 4 Dead 2 | 2 GB | – | – |
| Left 4 Dead | 2 GB | – | – |
| Luanti (früher Minetest) | 2 GB | ca. 2 GB | zusätzliche Pakete |
| Midnight Ghost Hunt | 4 GB | – | Windows-Server über Wine |
| Military Conflict: Vietnam | 2 GB | – | – |
| Minecraft Bedrock | 2 GB | ca. 1 GB | zusätzliche Pakete |
| Minecraft Java (Paper, mit Plugins) | 4 GB | ca. 2 GB | – |
| Minecraft Java (Vanilla) | 4 GB | ca. 2 GB | – |
| MORDHAU | 8 GB | – | – |
| Multi Theft Auto (GTA San Andreas) | 2 GB | ca. 2 GB | zusätzliche Pakete |
| Myth of Empires | 16 GB | – | Windows-Server über Wine |
| Natural Selection 2 | 4 GB | – | zusätzliche Pakete |
| Natural Selection | 2 GB | – | – |
| Necesse | 4 GB | – | – |
| Night of the Dead | 8 GB | – | Windows-Server über Wine |
| Nightingale | 8 GB | ca. 20 GB | – |
| No Love Lost | 4 GB | – | Windows-Server über Wine |
| No More Room in Hell | 2 GB | – | – |
| No One Survived | 8 GB | – | Windows-Server über Wine |
| NS2: Combat | 4 GB | – | zusätzliche Pakete |
| Nuclear Dawn | 2 GB | – | Steam-Zugang nötig |
| open.mp (GTA San Andreas, SA-MP) | 1 GB | ca. 2 GB | zusätzliche Pakete |
| Operation: Harsh Doorstop | 8 GB | – | – |
| Palworld | 16 GB | ca. 8 GB | – |
| Path of Titans | 8 GB | ca. 30 GB | Hosting-Token des Besitzers nötig |
| Pavlov VR | 8 GB | – | zusätzliche Pakete |
| Pirates, Vikings & Knights II | 2 GB | – | – |
| Project Cars 2 | 4 GB | – | Steam-Zugang nötig |
| Project Cars | 4 GB | – | – |
| Project Zomboid | 8 GB | ca. 8 GB | – |
| Quake Live | 4 GB | – | – |
| Red Orchestra: Ostfront 41-45 | 4 GB | – | Steam-Zugang nötig |
| RedM (Red Dead Redemption 2) | 4 GB | ca. 2 GB | kostenloser Lizenzschlüssel nötig |
| Ricochet | 2 GB | – | – |
| Rising World | 4 GB | – | zusätzliche Pakete |
| Romestead | 4 GB | – | zusätzliche Pakete |
| RuneScape: Dragonwilds | 8 GB | – | – |
| Running With Rifles | 4 GB | – | Steam-Zugang nötig, zusätzliche Pakete |
| Rust | 12 GB | ca. 15 GB | – |
| Satisfactory | 12 GB | ca. 15 GB | – |
| SCP: Secret Laboratory | 4 GB | – | zusätzliche Pakete |
| SCUM | 16 GB | ca. 25 GB | Windows-Server über Wine |
| Smalland: Survive the Wilds | 8 GB | ca. 15 GB | – |
| Soldat | 1 GB | – | – |
| Sons of the Forest | 8 GB | – | Windows-Server über Wine |
| Soulmask | 16 GB | – | – |
| SourceForts Classic | 2 GB | – | – |
| Squad 44 | 8 GB | – | – |
| Squad | 8 GB | – | – |
| Starbound | 4 GB | – | Steam-Zugang nötig |
| StarRupture | 8 GB | – | Windows-Server über Wine |
| Stationeers | 8 GB | – | – |
| StickyBots | 8 GB | – | – |
| Stormworks: Build and Rescue | 4 GB | – | Windows-Server über Wine |
| Sunkenland | 6 GB | – | Windows-Server über Wine, Welt vom eigenen PC nötig |
| Survive the Nights | 8 GB | – | – |
| Sven Co-op | 2 GB | – | zusätzliche Pakete |
| Swords 'n Magic and Stuff | 4 GB | – | Windows-Server über Wine |
| Team Fortress 2 Classified | 2 GB | – | zusätzliche Pakete |
| Team Fortress 2 | 4 GB | ca. 30 GB | – |
| Team Fortress Classic | 2 GB | – | – |
| TeamSpeak 3 | 1 GB | ca. 1 GB | – |
| TeamSpeak 6 (Beta) | 1 GB | ca. 1 GB | – |
| Teeworlds | 1 GB | – | Steam-Zugang nötig |
| Terraria | 2 GB | – | Steam-Zugang nötig |
| TerraTech Worlds | 8 GB | – | Windows-Server über Wine |
| The Forest | 4 GB | – | Windows-Server über Wine |
| The Front | 16 GB | – | – |
| The Isle | 8 GB | – | – |
| The Specialists | 2 GB | – | – |
| tModLoader (Terraria mit Mods) | 4 GB | ca. 3 GB | – |
| Tower Unite | 8 GB | – | – |
| Trackmania (2020) | 1 GB | ca. 2 GB | kostenloser Server-Login fürs Internet |
| Trackmania Nations Forever | 1 GB | ca. 2 GB | Server-Login fürs Internet |
| Unturned | 4 GB | – | – |
| V Rising | 6 GB | – | Windows-Server über Wine |
| Valheim | 4 GB | ca. 3 GB | – |
| Vampire Slayer | 2 GB | – | – |
| VEIN | 4 GB | ca. 10 GB | – |
| Vintage Story | 4 GB | ca. 3 GB | – |
| Voyagers of Nera | 8 GB | – | Windows-Server über Wine |
| Warfork | 4 GB | – | – |
| Windrose | 8 GB | – | Windows-Server über Wine |
| Wreckfest 2 | 4 GB | – | Windows-Server über Wine |
| Wurm Unlimited | 4 GB | – | zusätzliche Pakete |
| Zombie Master: Reborn | 2 GB | – | – |
| Zombie Panic! Source | 2 GB | – | zusätzliche Pakete |

</details>

Besonderheiten zu einzelnen Spielen stehen in der [Anleitung](docs/INSTALL.md#spiele-einstellungen-minecraft).

<details>
<summary><b>Was mit echten Servern getestet ist</b></summary>

Mit echten Servern und Spielern erprobt sind bisher Counter-Strike 2, ARK: Survival Evolved samt Mods und Cluster,
ARK: Survival Ascended (über Wine) und Minecraft (Vanilla, Paper und Modpacks). Installation, Start und Stopp sind auch mit den echten Servern von
Minecraft Bedrock, TeamSpeak 3 und TeamSpeak 6 geprüft, FiveM nur bis zur Prüfung des Lizenzschlüssels.
Bei Factorio und Vintage Story sind Installation, Start und Stopp mit den echten Servern geprüft, aber ohne Spieler und ohne
Anmeldung beim Hersteller. Hytale ist nur bis zur Anmeldung geprüft, BeamMP nur bis zur Prüfung des AuthKeys.
Beide Trackmania-Server, tModLoader, Luanti und Multi Theft Auto sind mit den echten Servern über das Webinterface geprüft, Trackmania nur im lokalen Netz ohne Server-Login und ohne Spieler: Das Aussehen von Buttons, Fenstern und Banner ist noch nicht im Spiel selbst angesehen worden.
Call of Duty 4 und World at War sind mit den echten Servern über das Webinterface geprüft, aber ohne Spieler und World at War nur im lokalen Netz.
Battlefield 1942, Vietnam und 2 sind ebenso geprüft, auch ohne Spieler. Die Anmeldung bei BF2Hub ist nur gegen einen nachgebauten Dienst getestet.
Von open.mp ist der echte Server gestartet worden, Path of Titans ist nur bis zur Prüfung des Tokens geprüft.
Romestead, VEIN, Nightingale, Smalland, ASKA und Sunkenland folgen den Anleitungen und sind noch nicht mit den echten Servern geprüft.
Der Landwirtschafts-Simulator ist nur mit einem Ersatzprogramm und einem echten Inno-Setup-Installer geprüft, noch nicht mit dem Spiel. CurseForge ist nur gegen einen nachgebauten Dienst getestet. Die übrigen Vorlagen folgen den Startparametern von LinuxGSM.
Die Windows-Vorlagen folgen den Startparametern der [Pelican-Eggs](https://github.com/pelican-eggs/games-steamcmd)
(MIT-Lizenz). Wine selbst ist mit einem kleinen Windows-Testserver geprüft, von diesen Spielen bisher nur ARK: Survival Ascended.

Die Workshop-Suche ist gegen die echte Steam-Seite geprüft. Mods bei ARK laufen auf echten Servern, bei den anderen Spielen ist das Laden nur mit nachgebauten Dateien getestet. Die Ordner folgen LinuxGSM,
das Entpacken der ARK-Mods folgt [ARK Server Tools](https://github.com/arkmanager/ark-server-tools) (beide MIT-Lizenz).

Der Spielekatalog und die Startparameter stammen aus den Konfigurationen von
[LinuxGSM](https://github.com/GameServerManagers/LinuxGSM) (MIT-Lizenz, Daniel Gibbs).
Die Beispielkonfigurationen in `internal/games/configs` sind eigene.

</details>

## Landwirtschafts-Simulator 22 und 25

GIANTS gibt das Spiel nur an Käufer heraus. Deshalb lädt das Webinterface es nicht selbst, sondern der Besitzer des Servers
lädt es hoch.

**Du brauchst:**

- Eine eigene Lizenz von GIANTS für den Server. Mit dem Key, mit dem du selbst spielst, geht es nicht gleichzeitig.
- Den Installer für Windows von [eshop.giants-software.com](https://eshop.giants-software.com/downloads.php). Die Steam-Version geht nicht.
- Kurzzeitig etwa 150 GB freien Platz, danach 50 bis 70 GB, und mindestens 8 GB RAM.

**Vorbereitung durch den Administrator:**

1. Auf dem Slave einmalig `sudo apt install xvfb 7zip libfontconfig1` ausführen.
2. Einen Server mit Landwirtschafts-Simulator 22 oder 25 anlegen und die Ports freigeben:

   | | LS22 | LS25 | Art |
   | --- | --- | --- | --- |
   | Spiel | 10822 | 10823 | TCP und UDP |
   | Weboberfläche des Spiels | 10922 | 10923 | TCP |
   | Weboberfläche mit HTTPS | 11022 | 11023 | TCP |

3. Dem Besitzer unter „Verwaltung“ die Rechte „Start/Stopp“, „Dateien“, „Konsole“ und „Einstellungen“ geben.

**Einrichtung durch den Besitzer:**

1. Den Installer (IMG, ISO oder ZIP) unter „Dateien“ in den Ordner `ls-installer` hochladen, ohne ihn zu entpacken. Bei so großen Dateien ist der SFTP-Zugang mit FileZilla bequemer.
2. „Starten“ drücken. Der Server installiert das Spiel, die Konsole zeigt den Stand.
3. Meldet die Konsole, dass du den „Bildschirm“ öffnen sollst, klick dort in das Feld für den Key, füg ihn unter dem Bild ein, drück „Eintippen“ und bestätige im Bild.
4. Der Server beendet sich danach. Drück noch einmal „Starten“.
5. Öffne die Weboberfläche des Spiels, zum Beispiel `http://ADRESSE:10923`. Benutzername und Passwort stehen unter „Einstellungen“.
6. Stell dort Servername, Karte und Mods ein und drück „Start“. Erst dann ist der Server im Spiel zu finden.

**Im Alltag:**

- Nach jedem Neustart musst du das Spiel in seiner Weboberfläche wieder starten.
- Speichere vor dem Stoppen, sonst fehlt der Stand seit dem letzten automatischen Speichern.
- Updates und DLCs (EXE) kommen in den Ordner `ls-dlc` und werden beim nächsten Start installiert.
- Backups enthalten Spielstände, Mods und Einstellungen, aber nicht das Spiel. Heb den Installer auf.
- Mehr als 16 Spieler gleichzeitig sind nicht möglich. Vor dem Vermieten prüfst du bitte die Bedingungen von GIANTS.

Die [bebilderte Anleitung](docs/Landwirtschafts-Simulator.pdf) kannst du dem Besitzer des Servers weitergeben. Der Ablauf ist
bisher mit einem Ersatzprogramm geprüft, noch nicht mit dem echten Spiel.

## Updates

Neue Versionen erscheinen im Webinterface. Aktualisiere zuerst unter „Einstellungen“ → „Updates“ den Master und danach unter
„Slaves“ jeden Slave. Laufende Gameserver laufen dabei weiter. Startet die neue Version nicht, kommt die alte von selbst zurück.
Was sich geändert hat, steht in [CHANGELOG.md](CHANGELOG.md).

## Hilfe

    ~/.local/bin/gsw-slave status            # läuft der Slave?
    ~/.local/bin/gsw-master status           # läuft der Master?
    ~/.local/bin/gsw-slave key               # Key noch einmal anzeigen
    ~/.local/bin/gsw-master password         # Passwort eines Administrators ändern
    ~/.local/bin/gsw-master reset-admin      # dazu den zweiten Faktor zurücksetzen
    journalctl --user -u gsw-master -n 50    # Protokoll

Alles Weitere steht in der [ausführlichen Anleitung](docs/INSTALL.md): Zertifikate, Plesk, SFTP, Mods, Cluster, Zeitpläne und Umzug.

## Lizenz

Du darfst den Code ansehen und das Programm unverändert benutzen. Verändern, Weitergeben und Verkaufen geht nur mit
Zustimmung, und niemand darf es als sein eigenes Werk ausgeben. Es gilt der Text in [LICENSE](LICENSE). Teile von anderen
stehen in [THIRD-PARTY-LICENSES.txt](THIRD-PARTY-LICENSES.txt).

Die Bilder der Spiele gehören den Herstellern und liegen nicht in diesem Repository. Der Master lädt sie beim ersten Anzeigen
von Steam oder vom Hersteller. Die Schrift ist [Red Hat Display und Text](https://github.com/RedHatOfficial/RedHatFont)
(SIL Open Font License).

## Für Entwickler

- `cmd/gsw-master`, `internal/master`: Weboberfläche, Accounts, Datenbank (SQLite)
- `cmd/gsw-slave`, `internal/slave`: Agent auf den Gameserver-Rechnern (SteamCMD, systemd)
- `internal/games`: Spielvorlagen und Spielekatalog
- `android/`: die Android-App (Kotlin, Jetpack Compose), siehe [docs/android.md](docs/android.md)
- `packaging/`: Pakete für Ubuntu und Debian. Konzept: [docs/Konzept.pdf](docs/Konzept.pdf)

Bauen und testen (Linux, Go 1.27):

    go test ./...
    packaging/build-deb.sh 0.31.0     # erzeugt dist/*.deb und dist/*.tar.gz
