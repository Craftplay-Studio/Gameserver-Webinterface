#!/bin/sh
# Collects the licenses of everything by others that is part of the programs.
set -eu
cd "$(dirname "$0")/.."
{
	echo "Teile von anderen im Gameserver-Webinterface und ihre Lizenzen"
	echo
	echo "Startparameter und Mod-Ordner folgen LinuxGSM (Daniel Gibbs), ARK Server Tools und"
	echo "den Pelican Eggs, alle unter der MIT-Lizenz. Mehr dazu steht in README.md."
	printf '\n==== Go (Standardbibliothek) ====\n\n'
	cat "$(go env GOROOT)/LICENSE"
	printf '\n==== Red Hat Display und Text ====\n\n'
	cat internal/master/static/fonts/OFL.txt
	go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' ./cmd/... | sort -u |
		while read -r path version dir; do
			for f in "$dir"/LICENSE*; do
				case $f in *LOGO*) continue ;; esac
				printf '\n==== %s %s (%s) ====\n\n' "$path" "$version" "${f##*/}"
				cat "$f"
			done
		done
} >THIRD-PARTY-LICENSES.txt
