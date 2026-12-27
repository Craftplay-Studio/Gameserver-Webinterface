#!/bin/sh
# Lädt Path of Titans mit dem Token des Besitzers und startet den Server.
token= name=Server map=Island slots=50 port=7777 db=Local
while [ $# -gt 1 ]; do
	case $1 in
	-token) token=$2 ;;
	-name) name=$2 ;;
	-map) map=$2 ;;
	-slots) slots=$2 ;;
	-port) port=$2 ;;
	-database) db=$2 ;;
	*) break ;;
	esac
	shift 2
done
if [ -z "$token" ] || [ "$token" = fehlt ]; then
	echo "Bitte unter Einstellungen den Hosting-Token eintragen. Der Besitzer bekommt ihn mit seinem Alderon-Konto unter alderongames.com/oauth/hosting-token"
	exit 1
fi
export AG_AUTH_TOKEN="$token"
echo "Das Spiel wird geladen oder aktualisiert. Beim ersten Mal dauert das eine Weile."
if ! ./AlderonGamesCmd-Linux --game path-of-titans --server true --beta-branch production --install-dir ./server; then
	[ -f server/PathOfTitansServer.sh ] || exit 1
	echo "Das Update hat nicht geklappt, der Server startet mit der vorhandenen Version."
fi
if [ ! -f server/PathOfTitansServer.sh ]; then
	echo "Das Spiel wurde nicht geladen. Bitte den Token prüfen."
	exit 1
fi
# Die Kennung muss über alle Starts gleich bleiben.
[ -s gsw-guid.txt ] || cat /proc/sys/kernel/random/uuid >gsw-guid.txt
chmod +x server/PathOfTitansServer.sh server/PathOfTitans/Binaries/Linux/* 2>/dev/null
cd server && exec ./PathOfTitansServer.sh "$map?listen?MaxPlayers=$slots" -nullRHI "-ServerName=$name" "-ServerGUID=$(cat ../gsw-guid.txt)" -BranchKey=production "-Database=$db" "-Port=$port" -log "$@"
