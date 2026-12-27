#!/bin/sh
# Legt beim ersten Start die Einstellungen an. Ohne den Eintrag dürften nur
# Spieler von der Whitelist auf den Server.
set -- ./dotnet/dotnet VintagestoryServer.dll --dataPath "$PWD/data" "$@"
if [ ! -f data/serverconfig.json ]; then
	"$@" --setconfig='{ WhitelistMode: 1 }' </dev/null # endet auch bei Erfolg mit einem Fehlercode
fi
exec "$@"
