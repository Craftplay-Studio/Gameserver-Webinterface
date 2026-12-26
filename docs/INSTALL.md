# Installation auf Ubuntu 24.04

Master und Slave lassen sich als normaler User installieren. Du brauchst dafür
`gsw-0.5.0-linux-amd64.tar.gz`, eine Domain für den Master und einen freien Port ab 1024
(Beispiel: 8443). Ersetze `panel.example.de`, `MASTER-IP` und `SLAVE-IP` durch deine Werte.

## A. Installation als normaler User

### Einmalig mit root (pro Rechner)

    sudo apt install lib32gcc-s1 lib32stdc++6 lib32z1 libatomic1 libpulse0 libicu74
    sudo loginctl enable-linger DEINUSER     # Dienste laufen ohne Anmeldung und nach Neustarts
    sudo ufw allow 8443/tcp                  # Master, falls ufw aktiv ist
    sudo ufw allow from MASTER-IP to any port 9440 proto tcp   # Slave
    sudo ufw allow 2456:2457/udp             # Spielports, hier Valheim

### Als User

Melde dich direkt per SSH als dieser User an (nicht mit `su`).

    scp gsw-0.5.0-linux-amd64.tar.gz DEINUSER@SERVER-IP:
    tar xzf gsw-0.5.0-linux-amd64.tar.gz && cd gsw-0.5.0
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

**Abschottung der Gameserver:** Ubuntu 24.04 verbietet normalen Usern von Haus aus die
Technik dafür. `gsw-slave setup` prüft das und meldet es. Ohne Abschottung kann ein Gameserver
(zum Beispiel eine bösartige Mod) die Dateien der anderen Server, den Key und auf dem
Master-Rechner auch die Datenbank lesen. Erlauben kannst du sie einmalig mit root:

    echo 'kernel.apparmor_restrict_unprivileged_userns=0' | sudo tee /etc/sysctl.d/60-gsw.conf
    sudo sysctl --system

Das lockert diesen Schutz für alle Programme auf dem Rechner. Danach `gsw-slave setup` erneut ausführen.

## B. Systemweite Installation mit root

Alternativ als Ubuntu-Pakete. Die Abschottung geht dann ohne die Lockerung oben.
Der Slave und die Gameserver laufen auch hier unter einem normalen User, nie als root.

### 1. Zertifikat (auf dem Master)

Ports 80 und 443 gehören deinem vorhandenen Webserver. Hole das Zertifikat mit ihm,
zum Beispiel bei nginx:

    sudo apt install certbot python3-certbot-nginx
    sudo certbot certonly --nginx -d panel.example.de

Zum Testen kannst du diesen Schritt auslassen. Dann erzeugt das Setup ein eigenes
Zertifikat und der Browser warnt.

### 2. Master

    scp gsw-master_0.5.0_amd64.deb root@MASTER-IP:/root/
    ssh root@MASTER-IP
    ss -tlnp | grep ':8443'          # keine Ausgabe = Port ist frei
    apt install ./gsw-master_0.5.0_amd64.deb
    gsw-master setup
    ufw allow 8443/tcp               # nur falls ufw aktiv ist

Das Setup fragt nach Domain, Port, Zertifikat und dem ersten Administrator.
Port oder Zertifikat änderst du später durch erneutes `gsw-master setup`.

### 3. Slave (auf jedem Gameserver-Rechner, auch der Master-Rechner ist möglich)

    scp gsw-slave_0.5.0_amd64.deb root@SLAVE-IP:/root/
    ssh root@SLAVE-IP
    apt install ./gsw-slave_0.5.0_amd64.deb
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
   dann den QR-Code mit einer Authenticator-App scannen.
2. **E-Mail**: SMTP-Zugang eintragen und Testmail senden.
3. **Slaves**: Name, Adresse, Port, Key und maximalen Arbeitsspeicher eintragen.
4. **Server** → **Server erstellen**.
5. **Accounts**: User anlegen. Zugriff gibst du auf der Seite des jeweiligen Servers. „Als User ansehen“
   zeigt dir die Oberfläche genau so, wie dieser User sie sieht.

## Update auf eine neue Version

Als User, erst auf jedem Slave-Rechner, dann auf dem Master-Rechner:

    export XDG_RUNTIME_DIR=/run/user/$(id -u)
    cp -a ~/.local/share/gsw-master ~/gsw-sicherung-$(date +%F)    # nur auf dem Master
    tar xzf gsw-0.5.0-linux-amd64.tar.gz && cd gsw-0.5.0
    ./gsw-slave setup
    ./gsw-master setup       # nur auf dem Master-Rechner, Fragen mit Enter bestätigen

Bei der systemweiten Installation: `apt install ./gsw-slave_….deb`, danach
`systemctl restart gsw-slave`, beim Master ebenso. Master und Slaves brauchen dieselbe Version.
Laufende Gameserver werden nicht gestoppt. Befehle an die Konsole nehmen sie erst nach
einem Neustart an.

## Backups, Steam-Zugänge, Mods

- **Backups** liegen auf dem Slave in `~/backups/ID/`. Gesichert wird der ganze Serverordner samt
  Spieldateien, bei CS2 also rund 70 GB pro Backup. Der Server ist solange gestoppt.
- **Steam-Zugänge** brauchen DayZ und Arma 3 (Seite „Steam“). Das Passwort liegt verschlüsselt auf
  dem Master und geht nur an den Slave. Der Schlüssel dazu liegt auf demselben Rechner.
- **Mods** gibt es für DayZ, Arma 3 und Project Zomboid. Bei CS2 und Garry's Mod trägst du
  Workshop-Karte oder Sammlung in den Einstellungen ein.

## Zeitpläne, Dateimanager, Extras

- **Zeitplan** (Reiter am Server): Backup, Neustart oder Update zu einer Uhrzeit an gewählten
  Wochentagen. Es gilt die Uhr des Master-Rechners (`timedatectl`). Bei Backups legst du fest,
  wie viele automatische Backups bleiben. Von Hand erstellte Backups werden nie gelöscht.
- **Dateien** (Reiter am Server): hochladen, herunterladen, umbenennen, löschen. User brauchen
  dafür ein eigenes Recht. Es erlaubt, Programme hochzuladen, die dann auf dem Slave laufen.
- **Extras** (Menü): Discord-Webhook und ein zweiter Ort für Backups per SFTP. Bei einer Hetzner
  Storage Box ist der Port 23. Beim ersten Speichern wird der Schlüssel des Speicherorts
  angezeigt, den du zur Bestätigung einträgst.

## Wenn etwas nicht geht

    journalctl -u gsw-master -n 50
    journalctl -u gsw-slave -n 50
    journalctl -u gsw-server@1001 -n 50

Administrator ausgesperrt: `gsw-master reset-admin NAME`.
