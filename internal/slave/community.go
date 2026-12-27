package slave

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"
)

// Servers that are offered on GitHub or by their communities: tModLoader,
// Luanti, open.mp, Multi Theft Auto, and Path of Titans.

var (
	tmlReleases    = "https://github.com/tModLoader/tModLoader/releases/"
	ompReleases    = "https://github.com/openmultiplayer/open.mp/releases/"
	luantiReleases = "https://github.com/rollerozxa/luantiserver/releases/" // recommended by the documentation of Luanti
	luantiGame     = "https://codeload.github.com/luanti-org/minetest_game/zip/refs/heads/master"
	mtaFiles       = "https://linux.multitheftauto.com/dl/"
	mtaResources   = "https://mirror.multitheftauto.com/mtasa/resources/mtasa-resources-latest.zip"
	titansFile     = "https://launcher-cdn.alderongames.com/AlderonGamesCmd-Linux-x64"
)

const (
	luantiFolder = "games/minetest_game"
	mtaFolder    = "mods/deathmatch"
)

// projectFile is a file of a GitHub project that has the same name in every version.
func projectFile(site, version, file string) (string, download, error) {
	if version == "" {
		return "neueste", download{URL: site + "latest/download/" + file, unchecked: true}, nil
	}
	return version, download{URL: site + "download/" + version + "/" + file, unchecked: true}, nil
}

func findTModLoader(_ context.Context, version string) (string, download, error) {
	if version != "" && !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return projectFile(tmlReleases, version, "tModLoader.zip")
}

func addTModLoader(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	return addDotnet(ctx, root, "tModLoader.runtimeconfig.json", say)
}

func findOpenMP(_ context.Context, version string) (string, download, error) {
	if version != "" && !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return projectFile(ompReleases, version, "open.mp-linux-x86.tar.gz")
}

// findLuanti follows the address of the newest version, which ends with its number.
func findLuanti(ctx context.Context, version string) (string, download, error) {
	if version == "" {
		resp, err := get(ctx, luantiReleases+"latest")
		if err != nil {
			return "", download{}, err
		}
		resp.Body.Close()
		version = path.Base(resp.Request.URL.Path)
		if !mcVersion.MatchString(version) || version == "latest" || version == "releases" {
			return "", download{}, errors.New("GitHub nennt keine aktuelle Version von Luanti")
		}
	}
	return version, download{URL: luantiReleases + "download/" + version + "/luantiserver-" + version + ".tar.gz", unchecked: true}, nil
}

// addLuantiGame adds the basic game, because the engine alone has no blocks.
func addLuantiGame(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	if err := root.MkdirAll("worlds", 0o750); err != nil {
		return err
	}
	if _, err := root.Lstat(luantiFolder); err == nil {
		return nil
	}
	say("Grundspiel (Minetest Game)")
	return addZip(ctx, root, luantiGame, "minetest_game-master/", luantiFolder)
}

// addZip loads an archive and unpacks one of its folders.
func addZip(ctx context.Context, root *os.Root, address, prefix, to string) error {
	const name = ".data.zip"
	defer root.Remove(name)
	if err := fetch(ctx, root, download{URL: address, unchecked: true}, name, 0o640, func(int64) {}); err != nil {
		return err
	}
	z, f, err := openZip(root, name)
	if err != nil {
		return err
	}
	defer f.Close()
	return unzip(z, prefix, root, to)
}

func findMTA(_ context.Context, version string) (string, download, error) {
	if version != "" {
		return "", download{}, errors.New("Von Multi Theft Auto gibt es hier nur die neueste Version. Bitte das Feld leer lassen")
	}
	return "neueste", download{URL: mtaFiles + "multitheftauto_linux_x64.tar.gz", unchecked: true}, nil
}

// addMTAData adds the basic settings and resources, but never replaces them.
func addMTAData(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	if _, err := root.Lstat(mtaFolder + "/mtaserver.conf"); err != nil {
		say("Grundeinstellungen")
		const name = ".config.tar.gz"
		defer root.Remove(name)
		if err := fetch(ctx, root, download{URL: mtaFiles + "baseconfig.tar.gz", unchecked: true}, name, 0o640, func(int64) {}); err != nil {
			return err
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := (platform{kind: "tar.gz", strip: true}).unpack(f, root.Name()+"/"+mtaFolder, nil); err != nil {
			return err
		}
	}
	if _, err := root.Lstat(mtaFolder + "/resources"); err == nil {
		return nil
	}
	say("Grundausstattung (mtasa-resources)")
	return addZip(ctx, root, mtaResources, "", mtaFolder+"/resources")
}

// findTitans loads only the installer. It gets the game at the first start,
// with the token of the owner.
func findTitans(_ context.Context, version string) (string, download, error) {
	if version != "" {
		return "", download{}, errors.New("Path of Titans lädt immer die neueste Version. Bitte das Feld leer lassen")
	}
	return "neueste", download{URL: titansFile, unchecked: true}, nil
}

func addTitansStart(_ context.Context, _ *Agent, root *os.Root, _ func(string, ...any)) error {
	return writeStart(root, "scripts/titans.sh")
}
