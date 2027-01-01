# Neues in jeder Version

## 0.31.0

- Erste Version der Android-App: anmelden, Serverliste, Start und Stopp, Konsole, Spieler, Auslastung und „Mein Konto“. Administratoren sehen dazu die Übersicht mit allen Slaves. Der Master erkennt am Konto, welcher Bereich sich öffnet.
- Der Master hat dafür einen eigenen Zugang mit denselben Rechten wie im Browser. Die App speichert nie das Passwort, sondern einen Schlüssel je Handy.
- „Mein Konto“ und die Benutzerverwaltung zeigen die Handys, auf denen die App angemeldet ist. Jedes lässt sich einzeln abmelden. Ein neues Passwort meldet alle anderen ab.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.30.0

- Neuer Befehl `gsw-master password`: ändert per SSH das Passwort eines Administrators, der zweite Faktor bleibt dabei erhalten. `gsw-master reset-admin` setzt wie bisher beides zurück. Beide zeigen jetzt die vorhandenen Administratoren an.
- Ein neues Passwort hebt die Sperre nach zu vielen falschen Versuchen sofort auf. Bisher musste man bis zu 15 Minuten warten.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.29.0

- Trackmania: neuer Reiter „Controller“ für XAseco, Trakman und PyPlanet. Dort stellst du jede Funktion und jedes Plugin einzeln ein, ohne Dateien zu bearbeiten.
- Eigene Plugins für XAseco, Trakman und PyPlanet lassen sich hochladen, einstellen, abschalten und löschen. Der Slave prüft sie vorher auf Fehler.
- Buttons im Spiel können jetzt Rekorde, die besten Spieler, die nächsten Maps, die Spieler auf dem Server und die Chat-Befehle zeigen oder eine Abstimmung starten. Fertige Vorschläge füllen einen Button mit einem Klick aus.
- Beim Hochladen einer Map prüft der Slave, ob sie zu genau diesem Trackmania gehört: Nations Forever, United Forever oder Trackmania (2020). Passt sie nicht oder ist sie zu groß, bleibt sie draußen, und das Webinterface nennt den Grund. Die übrigen Maps kommen trotzdem in die Liste.
- Bilder für Battlefield 1942, Battlefield Vietnam, Battlefield 2, Hytale, Vintage Story, Path of Titans, Luanti, Action Half-Life, BrainBread, Natural Selection, The Specialists, SourceForts Classic, Zombie Master: Reborn, Star Wars: Battlefront, Jedi Outcast, Jedi Academy und Quake 4.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.28.0

- Neue Vorlagen: Battlefield 1942, Battlefield Vietnam und Battlefield 2, mit Spielerzahl und Einstellungen. Battlefield 2 meldet sich bei BF2Hub und hat eine Konsole, eine Spielerliste und Kicken.
- Trackmania: Maps, Modus und Regeln lassen sich jetzt auch ändern, während der Server aus ist.
- Behoben: Bei Trackmania brach eine einzige abgelehnte Map das Hinzufügen der ganzen Auswahl ab. Jetzt kommen alle anderen in die Liste, und das Webinterface nennt jede abgelehnte Map mit dem Grund. Auch bei ausgeschaltetem Server hochgeladene Maps landen jetzt wirklich in der Liste.
- Behoben: Die Vorlage für Wreckfest 2 ließ sich nicht fertig installieren, und bei Unturned und Hytale ließ sich je eine Datei nicht im Config-Editor öffnen.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.27.0

- Neue Vorlagen: Call of Duty 4: Modern Warfare (mit CoD4x) und Call of Duty: World at War, mit Spielerzahl, Spielerliste und Kicken.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.26.0

- Ein Slave nimmt jetzt mehr Server auf, als gleichzeitig in seinen Arbeitsspeicher passen. Nur ein einzelner Server darf nicht größer sein als das Limit des Slaves. Laufen zu viele zugleich, warnt das Webinterface beim Starten.
- Admins sehen in der Übersicht und unter „Einstellungen“ → „Slaves“ live CPU, verbauten und belegten RAM, Festplatte und den zugewiesenen RAM jedes Slaves.
- User sehen auf der Karte und der Serverseite live CPU und RAM ihres Servers, dazu was ihm zugewiesen ist.

Bitte zuerst den Master und danach die Slaves aktualisieren. Ein Slave zeigt seine Live-Werte erst nach seinem Update.

## 0.25.1

- Läuft jetzt auch auf Debian 12 und 13. Der Assistent zeigt die Pakete mit den Namen, die auf dem System des Slaves gelten.
- Neue README mit Voraussetzungen, Installation Schritt für Schritt, allen Spielen und dem Weg zum Landwirtschafts-Simulator.

## 0.25.0

- Eigener Name, eigenes Logo und eigene Farbe unter „Einstellungen“ → „Aussehen“. Das gilt auch für die Anmeldung, E-Mails und das Symbol im Browser-Tab.
- Die Übersicht aktualisiert Status, Spieler und RAM von selbst.
- Suche und Filter in der Übersicht. Starten, Stoppen und Neustarten geht direkt auf der Karte und für mehrere Server auf einmal.
- Die Serverseite hat höchstens sieben Reiter, zusammengehörende Seiten liegen darunter.
- Neuer Reiter „Spieler“: sehen, wer online ist, und je nach Spiel kicken, bannen und entsperren.
- Neustart mit Ankündigung: Die Spieler werden 15, 5 und 1 Minute vorher im Spiel gewarnt, auch vor Aufgaben aus dem Zeitplan.
- Öffentliche Statusseite unter /status, die du unter „Einstellungen“ → „Statusseite“ einschaltest.
- Sicherheit: Der gesamte Code wurde geprüft und an mehreren Stellen gehärtet. Bitte auch die Slaves aktualisieren.
- Eigene Beispielkonfigurationen für alle Spiele.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.24.0

- Backups: Kopien vom zweiten Speicherort lassen sich im Reiter „Backups“ anzeigen und zurückholen.
- Backups: Ein heruntergeladenes Backup oder ein eigenes tar.gz lässt sich hochladen und wiederherstellen.
- SFTP: User vergeben ihr Passwort selbst. Adresse, Port und Benutzername bleiben unter „Mein Konto“ sichtbar, Fehler stehen direkt dort.
- Die ID steht jetzt in der Übersicht und auf jeder Serverseite.
- Nach einem Update zeigen die Seiten von Master und Slaves von selbst, dass wieder alles online ist.

Bitte zuerst den Master und danach die Slaves aktualisieren.

## 0.23.0

- SFTP-Zugang pro User, zum Beispiel für FileZilla oder WinSCP. Jeder User sieht nur die Ordner seiner Server.
- Lizenz und Lizenzen der verwendeten Bibliotheken liegen bei.
