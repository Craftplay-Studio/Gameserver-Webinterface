package slave

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
)

// EA has closed its own download, StartersClan keeps the last version.
func findBF2(context.Context, string) (string, download, error) {
	return "1.5.3153", download{URL: "https://files.startersclan.com/ea/bf2/bf2-linuxded-1.5.3153.0-installer.tgz", Size: 330688322,
		sha2: "4d849218c1725e7bd6a7e7f164e27b036248f8ded2e30340dd0722c1dfffbab6"}, nil
}

// extractMakeself unpacks the installer without running it: a script of 375
// lines, followed by a tar.gz archive.
func extractMakeself(f io.Reader, dir string) error {
	outer, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return err
	}
	t := tar.NewReader(outer)
	if _, err := t.Next(); err != nil {
		return err
	}
	in := bufio.NewReader(t)
	for range 375 {
		if _, err := in.ReadSlice('\n'); err != nil {
			return err
		}
	}
	inner, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	return extract(inner, dir, false)
}

// bf2Extras are BF2Hub, which replaces the closed GameSpy, and libraries that
// Ubuntu and Debian no longer install.
var bf2Extras = []struct {
	name, file string
	download
}{
	{"BF2Hub", "bin/amd-64/libbf2hub.so", download{URL: "https://www.bf2hub.com/downloads/BF2Hub-Unranked-Linux-R3.tar.gz",
		sha2: "c4b3d583741c500e930502e96c6a43a40f223868c9ca1111c70d80c7e6d2cd2b"}},
	{"libncurses5", "lib/x86_64-linux-gnu/libncurses.so.5", download{URL: "https://deb.debian.org/debian/pool/main/n/ncurses/libncurses5_6.4-4_amd64.deb",
		sha2: "02f4f7f52c4ce2fc4021793a931bfd85f7870554b8e4d56576d73a4ed0bdb390"}},
	{"libtinfo5", "lib/x86_64-linux-gnu/libtinfo.so.5", download{URL: "https://deb.debian.org/debian/pool/main/n/ncurses/libtinfo5_6.4-4_amd64.deb",
		sha2: "dd347f794e651039e7b4c391f86c674fed7f415b3dca6b0937beb0d470f09c1a"}},
}

func finishBF2(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	// The maker's settings go, so that ours follow.
	const dir = "mods/bf2/settings/"
	if _, err := root.Lstat("admin/default.cfg"); err != nil {
		_ = root.Remove(dir + "serversettings.con")
		_ = root.Remove(dir + "maplist.con")
	}
	const name = ".extra"
	defer root.Remove(name)
	for _, e := range bf2Extras {
		if _, err := root.Lstat(e.file); err == nil {
			continue
		}
		say("%s", e.name)
		if err := fetch(ctx, root, e.download, name, 0o640, func(int64) {}); err != nil {
			return err
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(e.URL, ".deb") {
			err = extractDeb(f, root.Name())
		} else {
			var z *gzip.Reader
			if z, err = gzip.NewReader(f); err == nil {
				err = extract(z, root.Name(), false)
			}
		}
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// extractDeb unpacks the files of a Debian package, which is an ar archive.
func extractDeb(f io.Reader, dir string) error {
	h := make([]byte, 60)
	if _, err := io.ReadFull(f, h[:8]); err != nil || string(h[:8]) != "!<arch>\n" {
		return errors.New("kein Debian-Paket")
	}
	for {
		if _, err := io.ReadFull(f, h); err != nil {
			return err
		}
		size, err := strconv.ParseInt(strings.TrimSpace(string(h[48:58])), 10, 64)
		if err != nil || size < 0 {
			return errors.New("kein Debian-Paket")
		}
		if strings.HasPrefix(string(h), "data.tar.xz") {
			return extractXZ(io.LimitReader(f, size), dir, false)
		}
		if _, err := io.CopyN(io.Discard, f, size+size%2); err != nil {
			return err
		}
	}
}
