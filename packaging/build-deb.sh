#!/bin/sh
# Builds gsw-master and gsw-slave as .deb packages into dist/.
# Usage: packaging/build-deb.sh [version]
set -eu
cd "$(dirname "$0")/.."
VERSION="${1:-0.30.0}"
ARCH=amd64
rm -rf dist
mkdir -p dist
packaging/licenses.sh

build() {
	name=$1 depends=$2 recommends=$3 description=$4
	root="dist/$name"
	mkdir -p "$root/DEBIAN" "$root/usr/bin" "$root/usr/share/doc/$name"
	cp LICENSE "$root/usr/share/doc/$name/copyright"
	cp THIRD-PARTY-LICENSES.txt "$root/usr/share/doc/$name/"
	CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$root/usr/bin/$name" "./cmd/$name"
	cat >"$root/DEBIAN/control" <<CONTROL
Package: $name
Version: $VERSION
Architecture: $ARCH
Maintainer: Craftplay-Studio
Depends: $depends
${recommends:+Recommends: $recommends
}Section: admin
Priority: optional
Description: $description
CONTROL
	cp "packaging/$name.postinst" "$root/DEBIAN/postinst"
	cp "packaging/$name.prerm" "$root/DEBIAN/prerm"
	chmod 0755 "$root/DEBIAN/postinst" "$root/DEBIAN/prerm" "$root/usr/bin/$name"
	dpkg-deb --root-owner-group --build "$root" "dist/${name}_${VERSION}_${ARCH}.deb"
	rm -rf "$root"
}

build gsw-master "ca-certificates" "" "Gameserver-Webinterface: Master"
build gsw-slave "ca-certificates, polkitd, lib32gcc-s1, lib32stdc++6, lib32z1, libatomic1, libpulse0, libicu74 | libicu76 | libicu72" "libfontconfig1" "Gameserver-Webinterface: Slave"

# Archive for the installation as a normal user.
dir="dist/gsw-$VERSION"
mkdir -p "$dir"
for name in gsw-master gsw-slave; do
	CGO_ENABLED=0 GOOS=linux GOARCH=$ARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$dir/$name" "./cmd/$name"
done
cp docs/INSTALL.md LICENSE THIRD-PARTY-LICENSES.txt "$dir/"
tar -C dist --owner=0 --group=0 -czf "dist/gsw-${VERSION}-linux-amd64.tar.gz" "gsw-$VERSION"
rm -rf "$dir"
