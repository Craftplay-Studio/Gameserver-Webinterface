#!/bin/sh
# Prints the version of this source, or with --notes its part of CHANGELOG.md.
set -eu
cd "$(dirname "$0")/.."
version=$(sed -n 's/^VERSION="${1:-\([0-9.]*\)}"$/\1/p' packaging/build-deb.sh)
[ -n "$version" ]
if [ "${1:-}" != --notes ]; then
	echo "$version"
	exit
fi
notes=$(awk -v v="## $version" '$0 == v {on = 1; next} /^## / {on = 0} on' CHANGELOG.md)
if [ -z "$notes" ]; then
	echo "In CHANGELOG.md fehlt der Abschnitt „## $version“." >&2
	exit 1
fi
echo "$notes"
