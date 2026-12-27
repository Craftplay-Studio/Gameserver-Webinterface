#!/bin/sh
# Solange das Spiel fehlt, startet nur der Teil, der es lädt.
# Ohne permissions.json bricht der Server beim ersten Start ab.
rights() {
	[ -e "$1" ] || echo '{}' >"$1"
}
if [ ! -f Server/HytaleServer.jar ]; then
	echo "Das Spiel fehlt noch. Gib hier in der Konsole nacheinander ein:"
	echo "  /auth login device   (Adresse im Browser öffnen und mit dem Hytale-Konto anmelden)"
	echo "  /update setup        (lädt das Spiel)"
	echo "Wenn der Server danach gestoppt ist, ihn noch einmal starten."
	rights permissions.json
	exec java -jar HytaleServer.jar --bootstrap
fi
rights Server/permissions.json
exec ./start.sh "$@"
