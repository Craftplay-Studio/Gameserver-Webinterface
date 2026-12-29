package slave

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
)

// Downloads of BeamMP, Factorio, Vintage Story and Hytale.

var (
	beamReleases  = "https://github.com/BeamMP/BeamMP-Server/releases/"
	factorioSite  = "https://factorio.com"
	vintageStable = "https://api.vintagestory.at/stable.json"
	dotnetIndex   = "https://builds.dotnet.microsoft.com/dotnet/release-metadata/"
	hytaleMaven   = "https://maven.hytale.com/release/com/hypixel/hytale/Server/"
)

const hytaleJava = "java-runtime-epsilon" // Java 25

func findBeamMP(_ context.Context, version string) (string, download, error) {
	where, name := "latest/download", "neueste"
	if version != "" {
		name = strings.TrimPrefix(version, "v")
		where = "download/v" + name
	}
	system := "ubuntu.24.04"
	if v := osRelease("VERSION_ID"); osRelease("ID") == "debian" && (v == "12" || v == "13") {
		system = "debian." + v
	}
	return name, download{URL: beamReleases + where + "/BeamMP-Server." + system + ".x86_64", unchecked: true}, nil
}

func findFactorio(ctx context.Context, version string) (string, download, error) {
	if version == "" {
		var latest struct{ Stable struct{ Headless string } }
		if err := getJSON(ctx, factorioSite+"/api/latest-releases", &latest); err != nil {
			return "", download{}, err
		}
		if version = latest.Stable.Headless; version == "" {
			return "", download{}, errors.New("Factorio nennt keine aktuelle Version")
		}
	}
	d := download{URL: factorioSite + "/get-download/" + version + "/headless/linux64"}
	resp, err := get(ctx, factorioSite+"/download/sha256sums/")
	if err != nil {
		return "", d, err
	}
	defer resp.Body.Close()
	for s := bufio.NewScanner(io.LimitReader(resp.Body, 8<<20)); s.Scan(); {
		f := strings.Fields(s.Text())
		if len(f) == 2 && f[1] == "factorio-headless_linux_"+version+".tar.xz" {
			d.sha2 = f[0]
			return version, d, nil
		}
	}
	return "", d, errors.New("Factorio " + version + " gibt es nicht als Server für Linux")
}

func findVintageStory(ctx context.Context, version string) (string, download, error) {
	// The newest version is marked with "latest".
	var list map[string]map[string]struct {
		URLs   struct{ CDN string }
		Latest int
	}
	if err := getJSON(ctx, vintageStable, &list); err != nil {
		return "", download{}, err
	}
	for v, files := range list {
		if f, ok := files["linuxserver"]; ok && f.URLs.CDN != "" && (v == version || version == "" && f.Latest == 1) {
			return v, download{URL: f.URLs.CDN, unchecked: true}, nil
		}
	}
	return "", download{}, errors.New("Diese Version von Vintage Story gibt es nicht")
}

var dotnetVersion = regexp.MustCompile(`^(\d+\.\d+)\.\d+`)

// addDotnet loads the .NET runtime that the file of the server asks for into the folder
// dotnet, so that nothing has to be installed on the machine.
func addDotnet(ctx context.Context, root *os.Root, config string, say func(string, ...any)) error {
	b, err := root.ReadFile(config)
	if err != nil {
		return err
	}
	var conf struct {
		RuntimeOptions struct {
			Framework  struct{ Name, Version string }
			Frameworks []struct{ Name, Version string }
		}
	}
	if err := json.Unmarshal(b, &conf); err != nil {
		return err
	}
	want := conf.RuntimeOptions.Framework.Version
	for _, f := range conf.RuntimeOptions.Frameworks {
		if f.Name == "Microsoft.NETCore.App" {
			want = f.Version
		}
	}
	m := dotnetVersion.FindStringSubmatch(want)
	if m == nil {
		return errors.New("die nötige Version von .NET ist unbekannt")
	}
	var list struct {
		Latest   string `json:"latest-runtime"`
		Releases []struct {
			Runtime struct {
				Version string
				Files   []struct{ Name, RID, URL string }
			}
		}
	}
	if err := getJSON(ctx, dotnetIndex+m[1]+"/releases.json", &list); err != nil {
		return err
	}
	if have, err := root.ReadFile("dotnet/.version"); err == nil && string(have) == list.Latest {
		return nil
	}
	for _, r := range list.Releases {
		if r.Runtime.Version != list.Latest {
			continue
		}
		for _, f := range r.Runtime.Files {
			if f.Name != "dotnet-runtime-linux-x64.tar.gz" {
				continue
			}
			say(".NET %s", list.Latest)
			const name = ".dotnet.tar.gz"
			defer root.Remove(name)
			if err := fetch(ctx, root, download{URL: f.URL, unchecked: true}, name, 0o640, func(int64) {}); err != nil {
				return err
			}
			if err := root.RemoveAll("dotnet"); err != nil {
				return err
			}
			in, err := root.Open(name)
			if err != nil {
				return err
			}
			defer in.Close()
			if err := root.Mkdir("dotnet", 0o750); err != nil {
				return err
			}
			if err := (platform{kind: "tar.gz"}).unpack(in, root.Name()+"/dotnet", nil); err != nil {
				return err
			}
			return root.WriteFile("dotnet/.version", []byte(list.Latest), 0o640)
		}
	}
	return errors.New(".NET " + m[1] + " gibt es nicht für Linux")
}

// findHytale loads the server without the game. It gets the game itself, once
// the owner has signed in.
func findHytale(ctx context.Context, version string) (string, download, error) {
	if version == "" {
		resp, err := get(ctx, hytaleMaven+"maven-metadata.xml")
		if err != nil {
			return "", download{}, err
		}
		defer resp.Body.Close()
		var meta struct {
			Release string `xml:"versioning>release"`
			Latest  string `xml:"versioning>latest"`
		}
		if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&meta); err != nil {
			return "", download{}, err
		}
		if version = meta.Release; version == "" {
			version = meta.Latest
		}
		if version == "" {
			return "", download{}, errors.New("Hytale nennt keine aktuelle Version")
		}
	}
	return version, download{URL: hytaleMaven + version + "/Server-" + version + ".jar", unchecked: true}, nil
}

func addHytaleStart(ctx context.Context, a *Agent, root *os.Root, say func(string, ...any)) error {
	if err := writeStart(root, "scripts/hytale.sh"); err != nil {
		return err
	}
	return a.installJava(ctx, root, hytaleJava, say, func(int) {})
}

func addVintageStart(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	if err := writeStart(root, "scripts/vintagestory.sh"); err != nil {
		return err
	}
	return addDotnet(ctx, root, "VintagestoryServer.runtimeconfig.json", say)
}

func addFactorioStart(_ context.Context, _ *Agent, root *os.Root, _ func(string, ...any)) error {
	return writeStart(root, "scripts/factorio.sh")
}

//go:embed scripts
var scripts embed.FS

// writeStart places the script that the start command of the template names.
func writeStart(root *os.Root, name string) error {
	b, err := scripts.ReadFile(name)
	if err != nil {
		return err
	}
	_ = root.Remove("gsw-start.sh") // it may be a link
	return root.WriteFile("gsw-start.sh", b, 0o750)
}
