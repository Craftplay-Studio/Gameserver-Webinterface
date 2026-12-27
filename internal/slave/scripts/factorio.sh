#!/bin/sh
# Legt beim ersten Start eine Welt an und lädt sonst den neuesten Spielstand.
if ! ls saves/*.zip >/dev/null 2>&1; then
	mkdir -p saves
	./bin/x64/factorio --create saves/server.zip || exit 1
fi
exec ./bin/x64/factorio --start-server-load-latest "$@"
