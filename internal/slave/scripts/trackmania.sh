#!/bin/sh
# Startet einen Trackmania-Server mit den Einstellungen aus gsw.txt.
config=CONFIGFOLDER/gsw.txt
value() { sed -n "s|.*<$1>\([^<]*\)</$1>.*|\1|p" "$config" | head -n 1; }

# Ist ein Port vom letzten Lauf noch belegt, nimmt das Spiel ohne Meldung den
# nächsten. Darum warten, bis das System ihn freigibt.
told=
n=0
for port in "$(value server_port)" "$(value xmlrpc_port)"; do
	hex=$(printf ':%04X' "$port")
	while [ $n -lt 75 ] && awk -v p="$hex" 'index($2, p) && length($2) - index($2, ":") == 4 && $4 != "01" { found = 1 } END { exit !found }' /proc/net/tcp /proc/net/tcp6 2>/dev/null; do
		[ -n "$told" ] || echo "Port $port ist noch vom letzten Lauf belegt, das dauert höchstens eine Minute."
		told=1
		n=$((n + 1))
		sleep 1
	done
done

where=/internet
if [ -z "$(sed -n '/<masterserver_account>/,/<\/masterserver_account>/p' "$config" | sed -n 's|.*<login>\(.*\)</login>.*|\1|p')" ]; then
	echo "Unter Einstellungen fehlt der Server-Login. Der Server läuft deshalb nur im lokalen Netz."
	where=/lan
fi
exec ./TrackmaniaServer /nodaemon $where /dedicated_cfg=gsw.txt /game_settings=MatchSettings/gsw.txt "$@"
