# Installation auf Ubuntu 24.04 und Debian 12 oder 13

Master und Slave lassen sich als normaler User installieren. Du brauchst dafür
`gsw-0.30.0-linux-amd64.tar.gz`, eine Domain für den Master und einen freien Port ab 1024
(Beispiel: 8443). Ersetze `panel.example.de`, `MASTER-IP` und `SLAVE-IP` durch deine Werte.

## A. Installation als normaler User

### Einmalig mit root (pro Rechner)

    sudo apt install lib32gcc-s1 lib32stdc++6 lib32z1 libatomic1 libfontconfig1 libpulse0 libicu74
    # Debian 13: libicu76 statt libicu74, dazu dbus-user-session. Debian 12: libicu72
    sudo loginctl enable-linger DEINUSER     # Dienste laufen ohne Anmeldung und nach Neustarts
    sudo ufw allow 8443/tcp                  # Master, falls ufw aktiv ist
    sudo ufw allow from MASTER-IP to any port 9440 proto tcp   # Slave
    sudo ufw allow 2456:2457/udp             # Spielports, hier Valheim

### Als User

Melde dich direkt per SSH als dieser User an (nicht mit `su`).

    scp gsw-0.30.0-linux-amd64.tar.gz DEINUSER@SERVER-IP:
    tar xzf gsw-0.30.0-linux-amd64.tar.gz && cd gsw-0.30.0
    ./gsw-slave setup        # auf jedem Gameserver-Rechner, zeigt den Key
    ./gsw-master setup       # nur auf dem Master-Rechner

Die Programme landen in `~/.local/bin`, Daten in `~/.local/share`, Gameserver in `~/server`.
Später: `~/.local/bin/gsw-slave key`. Protokolle: `journalctl --user -u gsw-slave` (oder `gsw-master`).

**Zertifikat:** Ohne Angabe erzeugt das Setup ein eigenes, dann warnt der Browser. Ein
Let's-Encrypt-Zertifikat darf nur root lesen. Dafür braucht dein User eine eigene Kopie, die
nach jeder Erneuerung neu angelegt wird. Gib dann im Setup die Pfade dieser Kopie an:

    sudo tee /etc/letsencrypt/renewal-hooks/deploy/gsw <<'EOF'
    #!/bin/sh
    install -o DEINUSER -m 600 /etc/letsencrypt/live/panel.example.de/fullchain.pem /home/DEINUSER/cert.pem
    install -o DEINUSER -m 600 /etc/letsencrypt/live/panel.example.de/privkey.pem /home/DEINUSER/key.pem
    EOF
    sudo chmod 755 /etc/letsencrypt/renewal-hooks/deploy/gsw
    sudo /etc/letsencrypt/renewal-hooks/deploy/gsw

Im Setup sind das `/home/DEINUSER/cert.pem` und `/home/DEINUSER/key.pem`. Erneuerungen übernimmt der Master selbst.

**Hinter Plesk (oder einem anderen nginx auf demselben Rechner):** Plesk behält das Zertifikat und erneuert es selbst. Der Master
lauscht dann nur auf `127.0.0.1`, sein Port muss in der Firewall nicht offen sein.

1. Subdomain in Plesk anlegen und das Let's-Encrypt-Zertifikat dafür ausstellen. Unter „Hosting-Einstellungen“ die Umleitung von HTTP auf HTTPS einschalten.
2. In den PHP-Einstellungen der Subdomain PHP abschalten.
3. Unter „Einstellungen für Apache & nginx“ den **Proxy-Modus ausschalten** und auf „Übernehmen“ klicken. Erst danach geht der nächste Schritt.
4. Dort bei „Zusätzliche nginx-Anweisungen“ eintragen (den Port anpassen) und speichern:

       location / {
           proxy_pass https://127.0.0.1:8443;
           proxy_http_version 1.1;
           proxy_set_header Host $host;
           proxy_set_header X-Real-IP $remote_addr;
           proxy_request_buffering off;
           proxy_buffering off;
           proxy_read_timeout 1h;
           proxy_send_timeout 1h;
           client_max_body_size 0;
       }

5. `gsw-master setup`: die Subdomain ohne `https://`, den Port `8443` und bei der Frage nach der Weiterleitung `ja`.

Wer in Plesk lieber Apache weiterleiten lässt, lässt den Proxy-Modus eingeschaltet, schaltet „Statische Dateien direkt durch nginx
bereitstellen“ aus und trägt statt Schritt 3 und 4 bei „Zusätzliche Anweisungen für HTTPS“ ein:

    SSLProxyEngine On
    SSLProxyVerify none
    SSLProxyCheckPeerCN off
    SSLProxyCheckPeerName off
    SSLProxyCheckPeerExpire off
    ProxyPreserveHost On
    ProxyTimeout 3600
    LimitRequestBody 0
    ProxyPass /.well-known/acme-challenge/ !
    ProxyPass / https://127.0.0.1:8443/
    ProxyPassReverse / https://127.0.0.1:8443/

Das Webinterface öffnest du dann ohne Port, zum Beispiel `https://panel.example.de/admin/login`.

**Abschottung der Gameserver:** Ubuntu 24.04 verbietet normalen Usern von Haus aus die
Technik dafür, Debian erlaubt sie. `gsw-slave setup` prüft das und meldet es. Ohne Abschottung kann ein Gameserver
(zum Beispiel eine bösartige Mod) die Dateien der anderen Server, den Key und auf dem
Master-Rechner auch die Datenbank lesen. Erlauben kannst du sie einmalig mit root:

    echo 'kernel.apparmor_restrict_unprivileged_userns=0' | sudo tee /etc/sysctl.d/60-gsw.conf
    sudo sysctl --system

Das lockert diesen Schutz für alle Programme auf dem Rechner. Danach `gsw-slave setup` erneut ausführen.

## B. Systemweite Installation mit root

Alternativ als Pakete für Ubuntu und Debian. Die Abschottung geht dann ohne die Lockerung oben.
Der Slave und die Gameserver laufen auch hier unter einem normalen User, nie als root.

### 1. Zertifikat (auf dem Master)

Ports 80 und 443 gehören deinem vorhandenen Webserver. Hole das Zertifikat mit ihm,
zum Beispiel bei nginx:

    sudo apt install certbot python3-certbot-nginx
    sudo certbot certonly --nginx -d panel.example.de

Zum Testen kannst du diesen Schritt auslassen. Dann erzeugt das Setup ein eigenes
Zertifikat und der Browser warnt.

### 2. Master

    scp gsw-master_0.30.0_amd64.deb root@MASTER-IP:/root/
    ssh root@MASTER-IP
    ss -tlnp | grep ':8443'          # keine Ausgabe = Port ist frei
    apt install ./gsw-master_0.30.0_amd64.deb
    gsw-master setup
    ufw allow 8443/tcp               # nur falls ufw aktiv ist

Das Setup fragt nach Domain, Port, Zertifikat und dem ersten Administrator.
Port oder Zertifikat änderst du später durch erneutes `gsw-master setup`.

### 3. Slave (auf jedem Gameserver-Rechner, auch der Master-Rechner ist möglich)

    scp gsw-slave_0.30.0_amd64.deb root@SLAVE-IP:/root/
    ssh root@SLAVE-IP
    apt install ./gsw-slave_0.30.0_amd64.deb
    gsw-slave setup                  # oder: gsw-slave setup --user NAME --listen :9440

`setup` legt den User an (Standard `gameserver`), richtet die Dienste ein und zeigt
den Key. Später zeigt ihn `gsw-slave key` erneut an, `gsw-slave key --new` erzeugt einen neuen.

Firewall (SSH zuerst freigeben, bei anderem SSH-Port diesen eintragen):

    ufw allow OpenSSH
    ufw allow from MASTER-IP to any port 9440 proto tcp
    ufw allow 2456:2457/udp          # Valheim
    ufw allow 27015                  # CS2
    ufw allow 28015/udp              # Rust
    ufw allow 28017/udp              # Rust (Query)
    ufw enable

Laufen Master und Slave auf demselben Rechner, ist die Adresse des Slaves `127.0.0.1`.

## Im Webinterface (beide Varianten)

1. `https://panel.example.de:8443/admin/login` öffnen. Beim ersten Mal den Code leer lassen,
   dann den QR-Code mit einer Authentifikator-App scannen.
2. **Einstellungen** → **E-Mail-Server**: SMTP-Zugang eintragen und Testmail senden.
3. **Einstellungen** → **Slaves**: Name, Adresse, Port, Key und maximalen Arbeitsspeicher eintragen.
4. **Server** → **Server erstellen**.
5. **Einstellungen** → **Steam-Login**: nur nötig für Spiele, die einen Steam-Account brauchen.
6. **Benutzerverwaltung**: User anlegen. Zugriff gibst du auf der Seite des jeweiligen Servers. „Als User ansehen“
   zeigt dir die Oberfläche genau so, wie dieser User sie sieht.

Ein Klick auf den Namen oben rechts öffnet **Mein Konto**. Dort ändern User und Administratoren ihr Passwort,
ihre E-Mail-Adresse und ihren Authentifikator. Für User ist er freiwillig, für Administratoren Pflicht. Hat
ein User sein Handy verloren, setzt du den Authentifikator in der Benutzerverwaltung zurück.

### Name, Logo und Farbe

Unter „Einstellungen“ → „Aussehen“ gibst du dem Webinterface einen eigenen Namen, ein Logo (PNG, JPG oder WebP bis 1 MB)
und eine Farbe. In der Authentifikator-App steht der neue Name erst, wenn der Code dort neu eingerichtet wird.

### Öffentliche Statusseite

Unter „Einstellungen“ → „Statusseite“ schaltest du die Seite `/status` ein und wählst die Server dafür aus. Ohne Anmeldung
sieht man dort nur Name, Spiel, ob der Server läuft, die Spielerzahl und die Adresse. Die Adresse kannst du je Server selbst
eintragen, zum Beispiel deine Subdomain mit dem Port.

### Spieler und Neustart mit Ankündigung

Der Reiter „Spieler“ am Server zeigt, wer online ist. Kicken und Bannen braucht das Recht „Konsole“, ein angekündigter
Neustart das Recht „Start/Stopp“. Was davon geht, hängt vom Spiel ab: Manche Server verraten nur die Anzahl, und bei manchen
gibt es keinen Befehl für Nachrichten. Im „Zeitplan“ (unter „Wartung“) lässt sich die Warnung für jede Aufgabe einschalten.

## Starten, Stoppen und Status

Beide Programme kennen dieselben Befehle, hier am Beispiel des Slaves. Für den Master heißt es `gsw-master`:

    gsw-slave status          # läuft er, welche Version, wie viele Gameserver
    gsw-slave start
    gsw-slave stop            # die Gameserver laufen weiter
    gsw-slave stop --all      # auch alle Gameserver, zum Beispiel vor Arbeiten am Rechner
    gsw-slave restart

Aus dem entpackten Ordner geht es genauso mit `./gsw-slave`. Bei der systemweiten Installation gehört `sudo` davor. Findet die
Konsole `gsw-slave` nicht, einmal ab- und wieder anmelden oder `~/.local/bin/gsw-slave` schreiben.

- Nach `stop` startet das Programm erst wieder mit `start` oder beim nächsten Neustart des Rechners.
- Nach `stop --all` startet der Slave mit `start` auch die Gameserver wieder, die vorher liefen.

## Update auf eine neue Version

### Im Webinterface

Ab Version 0.22.0 aktualisieren sich Master und Slaves über die Releases auf GitHub.

Das Repository ist öffentlich, deshalb musst du nichts einrichten. Stellst du es auf privat, braucht der Master einen
Zugriffsschlüssel, der nur lesen darf. Wie du ihn anlegst, steht dann unter „Einstellungen“ → „Updates“.

**Eine neue Version veröffentlichen:**

1. Auf GitHub im Repository auf „Actions“, links auf „Release“ und rechts auf „Run workflow“ klicken, im Feld darunter noch
   einmal auf „Run workflow“.
2. GitHub testet und baut alles und veröffentlicht das Release mit den Dateien. Das dauert ein paar Minuten.

Die Version steht in `packaging/build-deb.sh`, die Beschreibung in `CHANGELOG.md`. Sie erscheint auch im Webinterface. Gibt es
das Release schon, bricht der Ablauf ab und ändert nichts.

Von Hand geht es weiterhin mit „Draft a new release“: Tag `v0.30.0`, dazu die Datei `gsw-0.30.0-linux-amd64.tar.gz` unter genau
diesem Namen. Entwürfe und „Pre-releases“ zählen nicht.

**Installieren:** Der Master sieht alle 6 Stunden nach, „Jetzt nachsehen“ geht sofort. Zuerst unter „Updates“ den Master
aktualisieren, danach unter „Slaves“ jeden Slave mit seinem Knopf. Die Slaves laden die Datei selbst von GitHub.

### Auf der Konsole

    gsw-slave update gsw-VERSION-linux-amd64.tar.gz
    gsw-master update gsw-VERSION-linux-amd64.tar.gz

Entpacken musst du nichts.

### Was bei jedem Update passiert

Das Programm wird gestoppt, die bisherige Version und beim Master auch die Datenbank gesichert, dann startet die neue. Startet
sie nicht, kommt die bisherige samt Datenbank zurück. Die letzten drei Sicherungen liegen in `~/.local/share/gsw-master/vor-update`
und `~/.local/share/gsw-slave/vor-update`, systemweit in `/var/lib/gsw-update`. Laufende Gameserver laufen weiter. Der Slave lehnt
ein Update im Webinterface ab, solange er installiert oder sichert. Auf der Konsole bricht es solche Aufgaben ab.

**Von einer Version vor 0.20.0** geht es noch einmal auf dem alten Weg:

    tar xzf gsw-0.30.0-linux-amd64.tar.gz && cd gsw-0.30.0
    ./gsw-slave setup
    ./gsw-master setup       # nur auf dem Master-Rechner, Fragen mit Enter bestätigen

Bei der systemweiten Installation geht statt `update` auch das neue Paket mit `apt install ./gsw-slave_….deb`.

## Backups, Steam-Zugänge, Mods

- **Backups** liegen auf dem Slave in `~/backups/ID/`. Gesichert wird der ganze Serverordner samt
  Spieldateien, bei CS2 also rund 70 GB pro Backup. Der Server ist solange gestoppt.
- **Steam-Zugänge** brauchen zum Beispiel DayZ und Arma 3 (alle stehen unter „Einstellungen“ → „Steam-Login“). Das Passwort liegt verschlüsselt auf
  dem Master und geht nur an den Slave. Der Schlüssel dazu liegt auf demselben Rechner.

### Ein Backup wiederherstellen

Im Reiter „Backups“ am Server beim gewünschten Backup „ersetzen“ ankreuzen und „Wiederherstellen“ klicken. Das Backup ersetzt
den ganzen Serverordner. Geht dabei etwas schief, bleibt der bisherige Stand.

- **Vom zweiten Speicherort:** Unter „Backups dort anzeigen“ stehen die Kopien dieses Servers. „Zurückholen“ legt eine davon
  wieder zu den anderen Backups, der Server läuft dabei weiter.
- **Vom eigenen PC:** „Backup hochladen“ nimmt ein heruntergeladenes Backup oder ein eigenes tar.gz mit dem Inhalt des
  Serverordners, höchstens 120 GB. Der Slave prüft es vorher. User brauchen dafür die Rechte „Backups“ und „Dateien“.

Zurückgeholte und hochgeladene Backups haben `_upload` im Namen oder kein Kürzel und werden nie von selbst gelöscht.

## SFTP-Zugang für User

Mit SFTP laden deine User große Dateien direkt mit FileZilla oder WinSCP hoch. Der Slave bringt den SFTP-Server mit. Er ist
aus, bis du ihn einschaltest:

1. Auf dem Slave den Port freigeben: `sudo ufw allow 2022/tcp`. Hat dein Anbieter eine eigene Firewall, auch dort.
2. Unter „Einstellungen“ → „Slaves“ den Slave bearbeiten und bei „Port für SFTP“ zum Beispiel 2022 eintragen.
3. Beim Server unter „Verwaltung“ dem User das Recht „Dateien“ geben. Auch der Besitzer hat es nicht von selbst, weil er
   damit eigene Programme hochladen kann. Gib es nur Leuten, denen du vertraust.
4. Der User vergibt unter „Mein Konto“ im Kasten „SFTP-Zugang“ ein eigenes SFTP-Passwort und klickt auf „SFTP-Zugang
   einschalten“. Danach stehen dort Adresse, Port und Benutzername. In FileZilla wählt er als Protokoll „SFTP“.

Jeder User sieht nur die Ordner seiner Server, Administratoren sehen alle Server des Slaves. Nimmst du jemandem ein Recht weg,
trennt der Slave dessen Verbindung innerhalb weniger Sekunden. Ist der Slave gerade nicht erreichbar, passiert das, sobald er
es wieder ist. Nach 10 falschen Passwörtern ist eine Adresse 15 Minuten gesperrt. Während einer Installation oder eines
Backups sind die Dateien nur lesbar, und 1 GB der Festplatte bleibt immer frei. Liegen Server auf mehreren Slaves, braucht
jeder Slave eine eigene Verbindung.

## Mods aus dem Steam Workshop

- Im Reiter „Mods“ suchen und „Installieren“ klicken, oder Links und IDs einfügen. Von einer Sammlung werden
  alle Mods installiert. Mods, die eine andere voraussetzen, stehen mit diesem Hinweis auf ihrer Workshop-Seite.
- **Der Slave lädt die Mods** bei ARK: Survival Evolved, Conan Exiles, DayZ, Arma 3, Project Zomboid, Squad,
  Squad 44, Operation: Harsh Doorstop, Stationeers, Barotrauma, Starbound, Left 4 Dead 2 und Hurtworld. Der
  Server wird dafür kurz gestoppt. Neue Versionen lädt „Updates laden“ oder ein Zeitplan „Mods aktualisieren“.
  Der Zeitplan stoppt den Server nur, wenn es etwas Neues gibt.
- **Hochgeladene Server:** Bringt ein hochgeladener Server schon Mods mit, stehen sie unter „Gefundene Mods“.
  „Ausgewählte übernehmen“ nimmt sie in die Liste auf. Bei ARK: Survival Evolved zählen `ActiveMods` in
  `GameUserSettings.ini` und die Ordner in `ShooterGame/Content/Mods`. Vorhandene Dateien bleiben, fehlende werden
  geladen. Bei den Spielen, die ihre Mods selbst laden, zählt deren Mod-Liste (außer Soulmask).
- **Der Server lädt die Mods selbst** bei Garry's Mod, Don't Starve Together, Unturned, Killing Floor 2,
  Avorion, Soulmask, Insurgency und Day of Infamy, und zwar bei jedem Start.
- Die Reihenfolge stellst du über die Spalte „Platz“ ein. Mods, die du selbst in die Dateien des Spiels
  eingetragen hast, bleiben erhalten.
- Barotrauma und Killing Floor 2 müssen vorher einmal gestartet worden sein.
- ARK: Survival Ascended nutzt CurseForge. Dort stehen die IDs in den Einstellungen unter „Mods“.
- Der Master braucht Zugriff auf `steamcommunity.com` und `api.steampowered.com`. Die Vorschaubilder lädt der
  Browser direkt von `images.steamusercontent.com`.

## ARK-Cluster

- Unter „Verwaltung“ → „Cluster“ legst du als Admin einen Cluster an und nimmst weitere Server von ARK: Survival
  Evolved auf. Danach startest du alle Server des Clusters neu. Die nötigen Startoptionen setzt das Webinterface.
- Alle Server eines Clusters liegen auf demselben Slave. Ein Server im Cluster kann nicht umziehen.
- Was Spieler hochgeladen haben, liegt in `~/clusters/CLUSTER-ID/` auf dem Slave. Dieser Ordner ist nicht in den
  Backups der Server und bleibt beim Löschen eines Clusters erhalten.
- Spielport und Query-Port jedes Servers müssen von außen erreichbar sein, und alle Server brauchen dieselben Mods.
  Verbote und Fristen stehen in den Einstellungen unter „Transfer zwischen Servern“.

## Spiele, Einstellungen, Minecraft

- **Zusätzliche Pakete:** Manche Spiele brauchen weitere Pakete auf dem Slave. Der Assistent zeigt den
  Befehl dazu an. Er wird einmal mit root ausgeführt. Pakete mit `:i386` brauchen vorher
  `sudo dpkg --add-architecture i386 && sudo apt update`.
- **Servername:** Der Name beim Anlegen gilt nur im Webinterface, du änderst ihn unter „Verwaltung“. Der
  Servername im Spiel ist davon getrennt und steht unter „Einstellungen“ oder in der Konfigurationsdatei. Ein
  neuer Server heißt zuerst wie sein Spiel mit seiner ID, zum Beispiel „Valheim 1001“. Bei ARK steht der Name in
  `GameUserSettings.ini` unter `[SessionSettings]` als `SessionName`.
- **Einstellungen:** Unter „Weitere“ stehen alle übrigen Werte aus den Dateien des Spiels. Viele
  Spiele legen diese Dateien erst beim ersten Start an. Änderungen bei laufendem Server gelten ab dem
  nächsten Start. Ports und Slots setzt das Webinterface selbst.
- **Counter-Strike 2:** Die Regeln liegen in `game/csgo/cfg/gsw_rules.cfg`. Sie werden aus den Dateien
  `gamemode_…_server.cfg` geladen. Hast du diese schon selbst angelegt, ergänze dort `exec gsw_rules.cfg`.
- **Minecraft Java:** Vanilla kommt von Mojang, Paper von PaperMC, das passende Java wird mitgeladen. Ohne
  Angabe wird die neueste Version genommen, bei Paper die neueste stabile. Plugins lädst du unter
  „Dateien“ in den Ordner `plugins` hoch. Eine Welt lässt sich nicht auf eine ältere Version zurücksetzen.
  Der Slave braucht Zugriff auf `piston-meta.mojang.com`, `piston-data.mojang.com`, `fill.papermc.io`
  und `fill-data.papermc.io`.

## Windows-Server

- Spiele mit dem Hinweis „Windows“ laufen über Wine. Der Slave lädt es bei der ersten Installation eines
  solchen Spiels selbst (68 MB von `github.com`, entpackt 700 MB), ohne root und nur einmal für alle Server.
- Wine braucht einmalig als root `apt install libfontconfig1`. Fehlt das Paket, sagt es das Webinterface.
- Jeder Windows-Server legt beim ersten Start seine eigene Windows-Umgebung an (Ordner `.wine`, etwa 550 MB).
  Backups enthalten davon nur die Benutzerdaten, den Rest legt Wine neu an.
- Einige Programme schreiben ihre Meldungen in eine Protokolldatei. Die Konsole zeigt dann diese Datei.
- Spiele ohne Vorlage: „Eigene App-ID (Windows)“ wählen und den Startbefehl eintragen. Server, die das
  .NET Framework brauchen (zum Beispiel Space Engineers), laufen nicht.

## Call of Duty 4 und World at War

- **Herkunft:** Beide Server gibt es nicht über Steam. Der Slave lädt das Paket von LinuxGSM und prüft es. Darin stecken Dateien
  des Spiels, deshalb fragt der Assistent, ob du das Spiel besitzt.
- **Platz und Zeit:** Beim Installieren braucht Call of Duty 4 kurz 7 GB, World at War 16 GB. Das Entpacken von World at War
  kann eine Viertelstunde dauern.
- **Call of Duty 4** läuft mit CoD4x. In dessen Serverliste steht der Server erst mit einem kostenlosen Token von
  `cod4master.cod4x.ovh`, das in die Einstellungen kommt. Ohne Token treten Spieler über die Adresse bei.
- **World at War** hat Version 1.7. Spieler treten über die Konsole des Spiels mit `connect ADRESSE:PORT` bei. Beim Start meldet
  sich der Server bei Activision an. Klappt das nicht („Dedicated server authentication failure“), stell in den Einstellungen die
  Reichweite auf „Lokales Netz“.

## Battlefield 1942, Vietnam und 2

- **Lizenz:** EA hat die Server kostenlos veröffentlicht, aber nur für private, nicht gewerbliche Nutzung. Das fragt der
  Assistent ab. Ein eigenes Spiel braucht der Server nicht.
- **Herkunft:** 1942 und Vietnam kommen von LinuxGSM, Battlefield 2 (Version 1.5) kommt von StartersClan. Der Slave prüft die Dateien.
- **Karten** stehen im Config-Editor in der Datei `maplist.con`, eine pro Zeile. Eine Änderung gilt nach dem Neustart.
- **1942 und Vietnam** haben keine Konsole. Die alten Serverlisten von GameSpy gibt es nicht mehr, deshalb treten Spieler am
  sichersten über die Adresse und den Spielport bei.
- **Battlefield 2** meldet sich bei [BF2Hub](https://www.bf2hub.com/), dem Ersatz für GameSpy. Bricht der Server beim Start mit
  „Debug assertion failed“ ab, erreicht er BF2Hub nicht. Dann hilft in den Einstellungen „Nur lokales Netz“.
  Das RCON-Passwort steht in `admin/default.cfg`. Damit bist du im Spiel mit `rcon login PASSWORT` Administrator.
- **Ports:** Spielport und Abfrage-Port müssen für UDP offen sein, bei Battlefield 2 auch die beiden Ports für den Sprachchat.
- Für neuere Teile (2142, Bad Company 2, 3, 4 und danach) gibt es keine frei ladbaren Serverdateien, daher auch keine Vorlagen.

## Minecraft Bedrock, TeamSpeak, FiveM und RedM

- **Minecraft Bedrock:** einmalig mit root `apt install libcurl4t64`. Der Spielport muss für UDP und TCP
  offen sein. Steht der Slave hinter einem Router, in den Einstellungen die öffentliche IP-Adresse eintragen.
- **TeamSpeak:** beim ersten Start steht in der Konsole ein Berechtigungsschlüssel (`token=…`). Damit wird
  man im TeamSpeak-Programm Administrator. Dort werden auch Name, Passwort und Slots eingestellt.
- **FiveM und RedM:** vor dem ersten Start unter `portal.cfx.re` einen kostenlosen Lizenzschlüssel anlegen und in
  den Einstellungen eintragen. Der Spielport muss für UDP und TCP offen sein.

## Factorio, Hytale, Vintage Story und BeamMP

Der Slave lädt diese Server direkt beim Hersteller. Ein Steam-Zugang ist nicht nötig.

- **Factorio** (UDP): Beim ersten Start entsteht eine Welt. Eigene Spielstände kommen in den Ordner `saves`,
  geladen wird der neueste. Mods kommen als ZIP in den Ordner `mods`. Der Server meldet sich beim Start bei
  factorio.com und beendet sich, wenn er die Seite nicht erreicht.
- **Vintage Story** (UDP und TCP): .NET lädt der Slave in den Serverordner mit. Servername, Slots und Einstellungen
  gelten ab dem zweiten Start. Ohne weitere Einstellung darf jeder beitreten, der die Adresse kennt. Auf eine Whitelist
  stellst du unter Einstellungen um. Mods kommen in den Ordner `data/Mods`.
- **Hytale** (UDP): Der Besitzer braucht ein Hytale-Konto mit dem Spiel. Nach dem ersten Start gibt er in der Konsole
  `/auth login device` ein, öffnet die angezeigte Adresse und meldet sich an. Danach lädt `/update setup` das Spiel.
  Steht der Server danach, startet er ihn noch einmal. Verlangt der Server dann wieder eine Anmeldung,
  gibt er `/auth login device` noch einmal ein. Neue Versionen lädt `/update download`, `/update apply --confirm` spielt sie ein.
- **BeamMP** (UDP und TCP): Der Besitzer legt unter `keymaster.beammp.com` einen kostenlosen AuthKey an und trägt ihn
  unter Einstellungen ein. Ein Key gilt für einen Server. Mods kommen als ZIP in den Ordner `Resources/Client`.

## Trackmania (2020) und Trackmania Nations Forever

- Der Reiter „Maps und Modi“ zeigt, was gerade läuft. Dort wechselst du die Map, änderst Modus, Zeitlimit und andere Regeln,
  lädst eigene Maps hoch (jede wird geprüft, ob sie zu diesem Trackmania gehört), suchst welche bei Trackmania Exchange und entfernst Spieler. Der User braucht dafür das Recht „Mods“.
- Änderungen gelten sofort oder ab der nächsten Map und bleiben auch nach einem Neustart.
- Ohne Server-Login läuft der Server nur im lokalen Netz. Den Login für Trackmania (2020) legt der Besitzer kostenlos unter
  `trackmania.com/player/dedicated-servers` an. Nations Forever braucht den Login eines Forever-Kontos, am besten eines eigenen,
  weil damit nicht gleichzeitig jemand spielen kann. Beides kommt unter „Einstellungen“ hinein.
- Der Spielport muss für UDP und TCP offen sein, bei Nations Forever zusätzlich der Port für die Übertragung (TCP).
- Nach einem Neustart wartet der Server bis zu einer Minute, bis seine Ports wieder frei sind.
- Der Slave lädt Trackmania (2020) von `nadeo-download.cdn.ubi.com` und Nations Forever von `files2.trackmaniaforever.com`
  (mit fester Prüfsumme, weil es dort kein HTTPS gibt).

### Extras und Rekorde

- Der Reiter „Extras“ enthält Begrüßung, Fenster, wechselnde Infotexte, eigene Chat-Befehle, Buttons (mit Vorschlägen), Banner, Musik,
  Strecken-Mods (nur Forever), Quiz, Lotterie und K.-o.-Cup (beide nur Forever), Buttons zu den anderen Servern desselben Besitzers und eine
  öffentliche Seite. Das alles zeigt der Slave selbst an, dafür muss nichts installiert werden.
- **Webserver**: Bilder, Musik und die öffentliche Seite liefert der Slave aus. Er startet den Webserver beim ersten Speichern von selbst
  und nimmt den ersten freien Port ab 8090. Der Port steht unter „Extras“ und **muss in der Firewall für TCP offen sein**. Er gilt für alle
  Trackmania-Server des Slaves und bleibt gleich. Ausgegeben werden nur Bilder, Musik und ZIP aus dem Ordner `gsw-web` der Server.
- **Controller** (Ubuntu 24.04 oder Debian 13, dort einmalig `apt install ubuntu-keyring`): Für Nations Forever gibt es Trakman und XAseco (einer läuft, umschalten geht jederzeit), für Trackmania (2020) PyPlanet.
  Der Slave lädt die Programme samt PostgreSQL, MariaDB, PHP, Node.js und Python in den Ordner `tools` seines Datenordners, ohne root und ohne
  etwas am System zu ändern. Das braucht auf dem Slave einmalig bis zu 1 GB Platz. Jeder Server hat seine eigene Datenbank in seinem Ordner `controller`, sie ist in Backups
  und Umzügen enthalten und hat keinen offenen Port. Ein Controller braucht mit Datenbank etwa 100 bis 250 MB RAM, gib dem Server also mindestens 1 GB.
- Unter „Administratoren im Spiel“ stehen die Logins der Spieler, die den Controller im Spiel bedienen dürfen.
- Dedimania (weltweite Rekorde) braucht einen Server-Login und seinen Code. Ob Dedimania und ManiaKarma noch Daten annehmen, haben wir nicht geprüft.
- Der Reiter „Controller“ stellt jede Funktion und jedes Plugin einzeln ein. Der User braucht dafür das Recht „Mods“.
- **Plugins** lädst du dort hoch: bei XAseco eine `.php`-Datei oder ein ZIP, bei Trakman ein ZIP oder eine `.ts`-Datei, bei PyPlanet ein ZIP.
  Der Slave prüft sie vorher auf Fehler. Ältere Plugins für XAseco laufen meist auch mit PHP 8, weil die
  Funktionen des alten PHP ergänzt werden. Ein Plugin ist ein Programm: Lade nur welche hoch, deren Quelle du vertraust.
- Der Reiter „Rekorde“ zeigt Bestzeiten, Spieler und Maps, solange der Server mit Controller läuft.
- Der Slave lädt von `archive.ubuntu.com`, `nodejs.org`, `github.com` und `pypi.org`.
- Nach dem Umzug auf einen anderen Slave den Controller dort einmal neu installieren, die Rekorde bleiben.

## tModLoader, Luanti, open.mp, Multi Theft Auto und Path of Titans

- **tModLoader** (TCP): Mods (`.tmod`) kommen nach `saves/Mods`, eingeschaltet werden sie dort in `enabled.json`. .NET lädt der
  Slave mit. Die erste Welt braucht einige Minuten. Zum Beitreten brauchen Spieler dieselben Mods, tModLoader lädt sie ihnen nach.
- **Luanti** (UDP): Dabei ist „Minetest Game“. Andere Spiele kommen in den Ordner `games`, Mods in den Ordner `mods`. Den Server
  baut die Community (`rollerozxa/luantiserver`), die Anleitung von Luanti verweist darauf.
- **open.mp** (UDP und TCP): einmalig als root `dpkg --add-architecture i386 && apt update && apt install libstdc++6:i386 libatomic1:i386`.
- **Multi Theft Auto** (UDP, Downloads über TCP): einmalig `apt install libncursesw6`. Der Port für die Serverliste ist der Spielport plus 123 (UDP).
- **Path of Titans** (UDP und TCP): Der Besitzer braucht das Spiel und trägt seinen Hosting-Token von `alderongames.com/oauth/hosting-token`
  ein. Das Spiel lädt der Server beim Start selbst.
- **Romestead** aus Steam braucht einmalig `apt install dotnet-runtime-8.0`.

## Landwirtschafts-Simulator 22 und 25

GIANTS gibt das Spiel nur an Käufer. Der Besitzer des Servers lädt es deshalb selbst hoch und gibt seinen Key ein. Die
bebilderte Anleitung für ihn ist `docs/Landwirtschafts-Simulator.pdf`.

- Einmalig als root auf dem Slave: `apt install xvfb 7zip libfontconfig1`.
- Der Besitzer braucht eine eigene Lizenz von GIANTS für den Server. Die Steam-Version geht nicht. Die Bedingungen von
  GIANTS für den Betrieb und die Vermietung prüfst du bitte selbst.
- Gib dem Besitzer unter Verwaltung das Recht „Dateien“, dazu „Konsole“ und „Einstellungen“.
- Der Installer (IMG, ISO oder ZIP) kommt in den Ordner `ls-installer`, Updates und DLCs (EXE) in den Ordner `ls-dlc`.
- Während der Installation braucht der Server bis zu 150 GB Platz, danach etwa 50 bis 70 GB.
- Das Backup enthält Spielstände, Mods und Einstellungen, aber nicht das Spiel selbst (Ordner `ls-spiel`, `ls-installer`, `ls-dlc`).
- Nach jedem Start des Servers startet der Besitzer das Spiel in der Weboberfläche von GIANTS.
- Beim Stoppen geht verloren, was seit dem letzten automatischen Speichern des Spiels passiert ist.

## Modpacks für Minecraft

- Erst einen Minecraft-Server anlegen, dann im Reiter „Modpacks“ suchen, eine Version wählen und
  installieren. User brauchen dafür das Recht „Mods“, das der Besitzer von Anfang an hat.
- Mod-Loader und Java werden mitinstalliert. Ports, Slots, Beschreibung und Whitelist bleiben, wie sie
  sind. Der Ordner `mods` wird ersetzt. Die bisherige Welt wird auf Wunsch in `…_alt_DATUM` umbenannt.
- Große Modpacks brauchen 6 bis 10 GB RAM, und der erste Start dauert mehrere Minuten.
- Manche Modpacks sind nur für Spieler gemacht und stürzen als Server ab. Dann hilft das Backup oder
  „Modpack entfernen“.
- **Technic:** angeboten werden nur Modpacks, zu denen der Autor Dateien für Server veröffentlicht hat.
- **CurseForge** verlangt einen eigenen API-Key. Er wird unter „Einstellungen“ eingetragen, verschlüsselt
  gespeichert und keinem User gezeigt. Installiert werden Versionen mit Serverpaket.
- Für Modpacks brauchen Master und Slave Zugriff auf `api.modrinth.com`, `api.feed-the-beast.com`,
  `api.technicpack.net` und `api.curseforge.com`, der Slave dazu auf die Dateiserver dieser Anbieter und
  der Mod-Loader. Mit einer Firewall ohne Regeln für ausgehende Verbindungen ist nichts zu tun.

## Zeitpläne, Dateimanager, Discord, Backup-Kopien

- **Zeitplan** (Reiter am Server): Backup, Neustart oder Update zu einer Uhrzeit an gewählten
  Wochentagen. Es gilt die Uhr des Master-Rechners (`timedatectl`). Bei Backups legst du fest,
  wie viele automatische Backups bleiben. Von Hand erstellte Backups werden nie gelöscht.
- **Dateien** (Reiter am Server): hochladen, herunterladen, umbenennen, löschen, ZIP und tar.gz
  entpacken (bei gestopptem Server, gleichnamige Dateien werden ersetzt). User brauchen
  dafür ein eigenes Recht. Es erlaubt, Programme hochzuladen, die dann auf dem Slave laufen.
- **Einstellungen** → **Discord, Backups, CurseForge**: Discord-Webhook und ein zweiter Ort für Backups per SFTP. Bei einer Hetzner
  Storage Box ist der Port 23. Beim ersten Speichern wird der Schlüssel des Speicherorts
  angezeigt, den du zur Bestätigung einträgst.

## Auslastung und Umzug

- **Live:** Die Übersicht zeigt Admins für jeden Slave CPU, RAM und Festplatte. Die Seite eines Servers zeigt allen, die ihn sehen
  dürfen, seine CPU (100 % sind ein Kern), seinen RAM und was ihm zugewiesen ist.
- **Mehr zuweisen als da ist:** Die Server eines Slaves dürfen zusammen mehr RAM bekommen, als er hat. Laufen zu viele gleichzeitig,
  warnt das Webinterface beim Starten, verhindert den Start aber nicht. Wird der RAM wirklich knapp, beendet Linux einzelne Server.
- **Auslastung** (Reiter am Server): CPU und RAM der letzten Stunde bis sieben Tage. Der Slave misst einmal
  pro Minute. 100 % CPU sind ein ganzer Kern. Startet der Slave neu, können bis zu zehn Minuten fehlen.
- **Umzug** (Reiter „Verwaltung“, ab zwei Slaves): kopiert den Server über den Master auf den anderen Slave,
  auf Wunsch mit Backups. Ein Umzug läuft zur Zeit. Der Server ist gestoppt, während seine Dateien
  kopiert werden, und der alte Stand wird erst danach gelöscht. Geht etwas schief, bleibt der Server, wo er war.
- Vorher am neuen Slave die Ports freigeben und die Pakete installieren, die das Spiel braucht. Die
  Spieler brauchen die neue Adresse. Der Verlauf der Auslastung zieht nicht mit um.
- Wird der Master während eines Umzugs neu gestartet, bricht der Umzug ab. Der Server bleibt dann gestoppt
  auf dem alten Slave und lässt sich dort wieder starten.

## Wenn etwas nicht geht

    journalctl -u gsw-master -n 50
    journalctl -u gsw-slave -n 50
    journalctl -u gsw-server@1001 -n 50

**Administrator ausgesperrt:** Melde dich per SSH am Rechner des Masters an.

    gsw-master password        # nur das Passwort ändern
    gsw-master reset-admin     # Passwort ändern und zweiten Faktor neu einrichten, wenn das Handy weg ist

Beide zeigen die Administratoren an und fragen nach Namen und neuem Passwort. Ohne root installiert heißt der Befehl
`~/.local/bin/gsw-master`. Nach fünf falschen Versuchen sperrt das Webinterface die Anmeldung bis zu 15 Minuten. Ein neues Passwort
hebt diese Sperre sofort auf.
