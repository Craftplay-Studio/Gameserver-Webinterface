#!/bin/sh
# Landwirtschafts-Simulator: installiert beim ersten Start das hochgeladene
# Spiel, fragt danach auf dem Bildschirm nach dem Produktschlüssel und startet
# dann den Server mit der Weboberfläche von GIANTS.
year=$1
shift
port= web= tls= slots= user=admin password= ask=auto
while [ $# -gt 1 ]; do
	case $1 in
	-port) port=$2 ;;
	-web) web=$2 ;;
	-tls) tls=$2 ;;
	-slots) slots=$2 ;;
	-user) user=$2 ;;
	-password) password=$2 ;;
	-key) ask=$2 ;;
	esac
	shift 2
done

here=$PWD
game=$here/ls-spiel
server=$game/dedicatedServer.exe
asked=$here/ls-key-eingegeben.txt

fail() {
	echo "Fehler: $*"
	exit 1
}

wine() { "$WINE" "$@" </dev/null 2>&1 | cat; }

# window startet ein Programm auf einem Desktop mit Rahmen und Schließen-Knopf.
window() { wine explorer /desktop=gsw,1024x768 "$@"; }

winpath() { printf 'Z:%s' "$1" | tr / '\\'; }

setup() { # Programm, weitere Angaben
	program=$1
	shift
	window "$(winpath "$program")" /SP- "$@" /NORESTART /NOICONS "/DIR=$(winpath "$game")"
}

newest() { # Ordner, Endungen
	folder=$1
	shift
	for ext; do
		find "$folder" -type f -iname "*.$ext" -size +0 | sort | head -n 1
	done | head -n 1
}

case $user$password in
*[!A-Za-z0-9._-]*) fail "Benutzername und Passwort der Weboberfläche dürfen nur Buchstaben, Ziffern, Punkt, Minus und Unterstrich enthalten." ;;
esac
[ ${#password} -ge 8 ] && [ ${#password} -le 16 ] || fail "Das Passwort der Weboberfläche braucht 8 bis 16 Zeichen. Du änderst es unter Einstellungen."

if [ ! -f "$WINEPREFIX/system.reg" ]; then
	echo "Die Windows-Umgebung wird eingerichtet, das dauert etwa eine Minute."
	DISPLAY= wine wineboot -i
fi

# 1. Installieren
if [ ! -f "$server" ]; then
	unpacked=$here/ls-installer/entpackt
	image=$(newest "$here/ls-installer" img iso zip)
	if [ -n "$image" ]; then
		echo "$(basename "$image") wird entpackt, das dauert mehrere Minuten."
		rm -rf "$unpacked"
		7z x -y -bd -bso0 -bsp0 "-o$unpacked" "$image" || fail "Die Datei lässt sich nicht entpacken. Bitte prüfen, ob sie vollständig hochgeladen ist und genug Speicherplatz frei ist."
		rm -f "$image" # sonst liegt alles doppelt auf der Platte
	fi
	program=$(find "$here/ls-installer" -type f -iname 'setup*.exe' | sort | head -n 1)
	[ -n "$program" ] || program=$(newest "$here/ls-installer" exe)
	if [ -z "$program" ]; then
		echo "Das Spiel fehlt noch. So geht es weiter:"
		echo "  1. Unter „Dateien“ den Ordner ls-installer öffnen."
		echo "  2. Dort den Installer von GIANTS hochladen oder über seine Download-Adresse laden (IMG, ISO oder ZIP)."
		echo "  3. Den Server noch einmal starten."
		exit 0
	fi
	echo "Das Spiel wird installiert, das dauert mehrere Minuten."
	setup "$program" /SILENT /SUPPRESSMSGBOXES
	if [ ! -f "$server" ]; then
		echo "Die Installation braucht dich: Öffne den Reiter „Bildschirm“ und klicke dich durch das Fenster."
		echo "Als Zielordner muss $(winpath "$game") stehen."
		setup "$program"
	fi
	[ -f "$server" ] || fail "Nach der Installation fehlt dedicatedServer.exe im Ordner ls-spiel. Ist es der Installer des Landwirtschafts-Simulators von GIANTS, nicht von Steam?"
	rm -rf "$here/ls-installer"
	mkdir -p "$here/ls-installer"
	echo "Das Spiel ist installiert."
fi

# 2. Updates und DLCs
mkdir -p "$here/ls-dlc/fertig"
for f in "$here"/ls-dlc/*; do
	case $f in
	*.[eE][xX][eE])
		echo "$(basename "$f") wird installiert. Fragt es nach einem Key, siehst du das im Reiter „Bildschirm“."
		setup "$f" /SILENT /SUPPRESSMSGBOXES
		mv "$f" "$here/ls-dlc/fertig/"
		;;
	esac
done

# 3. Produktschlüssel
program=$(find "$game" -maxdepth 1 -iname "FarmingSimulator$year.exe" | head -n 1)
if [ "$ask" = immer ] || { [ "$ask" = auto ] && [ ! -f "$asked" ]; }; then
	[ -n "$program" ] || fail "Im Ordner ls-spiel fehlt FarmingSimulator$year.exe. Gehört der Installer zu diesem Spiel?"
	echo "Öffne jetzt den Reiter „Bildschirm“ und gib dort den Produktschlüssel ein."
	echo "Schließe danach das Fenster des Spiels, wenn es offen bleibt. Eine Fehlermeldung zur Grafikkarte kannst du wegklicken."
	cd "$game" || exit 1
	window "$(winpath "$program")"
	echo "Diese Datei löschen, um beim nächsten Start wieder nach dem Key zu fragen." >"$asked"
	echo "Fertig. Starte den Server jetzt noch einmal, dann läuft die Weboberfläche des Spiels."
	exit 0
fi

# 4. Server mit Weboberfläche. Ersetzt werden die Ports des Spiels oder die vom
# letzten Start.
xml=$game/dedicatedServer.xml
[ -f "$xml" ] || fail "Im Ordner ls-spiel fehlt dedicatedServer.xml."
swap() { # Merkdatei, Port des Spiels, neuer Port
	old=$(cat "$here/$1" 2>/dev/null)
	for p in $old "$2"; do
		sed -i "s/\([pP]ort=\"\)$p\"/\1$3\"/" "$xml"
	done
	echo "$3" >"$here/$1"
}
swap .ls-web 8080 "$web"
swap .ls-tls 8443 "$tls"
sed -i -e "s|<username>[^<]*</username>|<username>$user</username>|" \
	-e "s|<passphrase>[^<]*</passphrase>|<passphrase>$password</passphrase>|" "$xml"
grep -q "[pP]ort=\"$web\"" "$xml" || fail "Der Port der Weboberfläche ließ sich nicht in dedicatedServer.xml eintragen."
grep -q "<passphrase>$password</passphrase>" "$xml" || fail "Das Passwort der Weboberfläche ließ sich nicht in dedicatedServer.xml eintragen."

config=$(find "$WINEPREFIX/drive_c/users" -path "*/FarmingSimulator$year/dedicated_server/dedicatedServerConfig.xml" 2>/dev/null | head -n 1)
if [ -n "$config" ]; then
	sed -i -e "s|<port>[0-9]*</port>|<port>$port</port>|" -e "s|<\(max_players\{0,1\}\)>[0-9]*<|<\1>$slots<|" "$config"
fi

echo "Die Weboberfläche des Spiels läuft auf Port $web. Benutzername und Passwort stehen unter Einstellungen."
echo "Dort wählst du Karte, Spielstand und Mods und startest das Spiel. Der Spielport ist $port."
cd "$game" || exit 1
wine dedicatedServer.exe
echo "Der Server wurde beendet."
