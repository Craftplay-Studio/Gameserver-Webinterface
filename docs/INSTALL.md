# Installation auf Ubuntu 24.04

Du brauchst die beiden Pakete `gsw-master_0.1.0_amd64.deb` und `gsw-slave_0.1.0_amd64.deb`,
root-Zugang, eine Domain für den Master und einen freien Port (Beispiel: 8443).
Ersetze `panel.example.de`, `MASTER-IP` und `SLAVE-IP` durch deine Werte.

## 1. Zertifikat (auf dem Master)

Ports 80 und 443 gehören deinem vorhandenen Webserver. Hole das Zertifikat mit ihm,
zum Beispiel bei nginx:

    sudo apt install certbot python3-certbot-nginx
    sudo certbot certonly --nginx -d panel.example.de

Zum Testen kannst du diesen Schritt auslassen. Dann erzeugt das Setup ein eigenes
Zertifikat und der Browser warnt.

## 2. Master

    scp gsw-master_0.1.0_amd64.deb root@MASTER-IP:/root/
    ssh root@MASTER-IP
    ss -tlnp | grep ':8443'          # keine Ausgabe = Port ist frei
    apt install ./gsw-master_0.1.0_amd64.deb
    gsw-master setup
    ufw allow 8443/tcp               # nur falls ufw aktiv ist

Das Setup fragt nach Domain, Port, Zertifikat und dem ersten Administrator.
Port oder Zertifikat änderst du später durch erneutes `gsw-master setup`.

## 3. Slave (auf jedem Gameserver-Rechner, auch der Master-Rechner ist möglich)

    scp gsw-slave_0.1.0_amd64.deb root@SLAVE-IP:/root/
    ssh root@SLAVE-IP
    apt install ./gsw-slave_0.1.0_amd64.deb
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

## 4. Im Webinterface

1. `https://panel.example.de:8443/admin/login` öffnen. Beim ersten Mal den Code leer lassen,
   dann den QR-Code mit einer Authenticator-App scannen.
2. **E-Mail**: SMTP-Zugang eintragen und Testmail senden.
3. **Slaves**: Name, Adresse, Port, Key und maximalen Arbeitsspeicher eintragen.
4. **Server** → **Server erstellen**.
5. **Accounts**: User anlegen. Zugriff gibst du auf der Seite des jeweiligen Servers.

## Wenn etwas nicht geht

    journalctl -u gsw-master -n 50
    journalctl -u gsw-slave -n 50
    journalctl -u gsw-server@1001 -n 50

Administrator ausgesperrt: `gsw-master reset-admin NAME`.
