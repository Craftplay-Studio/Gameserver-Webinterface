package slave

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Mod loaders for Minecraft. Forge, NeoForge and Quilt come with an installer
// that has to be run. This happens in a fresh folder with a fresh Java, because
// everything else in the server folder may have been changed by the server.

var (
	fabricMeta    = "https://meta.fabricmc.net"
	quiltMeta     = "https://meta.quiltmc.org"
	forgeMaven    = "https://maven.minecraftforge.net/net/minecraftforge/forge"
	neoForgeMaven = "https://maven.neoforged.net/releases/net/neoforged"
	mojangObjects = "https://piston-data.mojang.com/v1/objects/"
)

const minecraftFile = ".gsw.json" // in the server folder, so that backups contain it

// minecraftState says how a Minecraft server is started. The server itself could
// change it, but that only concerns arguments of its own process.
type minecraftState struct {
	Java   []string       `json:"java,omitempty"`   // arguments for Java
	Launch []string       `json:"launch,omitempty"` // instead of -jar server.jar
	Pack   *proto.Modpack `json:"pack,omitempty"`
	Files  []string       `json:"files,omitempty"` // that came with the pack
}

func loadMinecraft(dir string) minecraftState {
	var s minecraftState
	root, err := os.OpenRoot(dir)
	if err != nil {
		return s
	}
	defer root.Close()
	f, err := root.OpenFile(minecraftFile, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return s
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return s
	}
	_ = json.NewDecoder(io.LimitReader(f, 32<<20)).Decode(&s)
	return s
}

func saveMinecraft(root *os.Root, s minecraftState) error {
	b, _ := json.Marshal(s)
	_ = root.RemoveAll(minecraftFile)
	return root.WriteFile(minecraftFile, b, 0o640)
}

// minecraftArgs replaces "-jar server.jar" in the start command by what the
// installed mod loader needs.
func minecraftArgs(dir string, argv []string) []string {
	at := slices.Index(argv, "server.jar")
	if at < 2 || argv[at-1] != "-jar" {
		return argv
	}
	s := loadMinecraft(dir)
	launch := s.Launch
	if len(launch) == 0 {
		launch = []string{"-jar", "server.jar"}
	}
	return slices.Concat(argv[:at-1], s.Java, launch, argv[at+1:])
}

// versionParts turns "1.16.5" into 1, 16, 5.
func versionParts(v string) [3]int {
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		n := 0
		for n < len(p) && p[n] >= '0' && p[n] <= '9' {
			n++
		}
		out[i], _ = strconv.Atoi(p[:n])
	}
	return out
}

func versionBetween(v, from, to string) bool {
	x, a, b := versionParts(v), versionParts(from), versionParts(to)
	return slices.Compare(x[:], a[:]) >= 0 && slices.Compare(x[:], b[:]) <= 0
}

// log4jFix closes the Log4Shell hole of old versions the way Mojang describes.
func log4jFix(ctx context.Context, root *os.Root, version string) ([]string, error) {
	var sum, name string
	switch {
	case versionBetween(version, "1.7", "1.11.2"):
		sum, name = "4bb89a97a66f350bc9f73b3ca8509632682aea2e", "log4j2_17-111.xml"
	case versionBetween(version, "1.12", "1.16.5"):
		sum, name = "02937d122c86ce73319ef9975b58896fc1b491d1", "log4j2_112-116.xml"
	case versionBetween(version, "1.17", "1.18"):
		return []string{"-Dlog4j2.formatMsgNoLookups=true"}, nil
	default:
		return nil, nil
	}
	if err := fetch(ctx, root, download{URL: mojangObjects + sum + "/" + name, SHA1: sum}, name, 0o640, func(int64) {}); err != nil {
		return nil, err
	}
	return []string{"-Dlog4j.configurationFile=" + name}, nil
}

var loaderVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,60}$`)

// installLoader puts a mod loader for a Minecraft version into the empty folder
// dir and returns the arguments that start it.
func installLoader(ctx context.Context, dir, java, minecraft, loader, version string, logf io.Writer) ([]string, error) {
	if !mcVersion.MatchString(minecraft) || (loader != "" && !loaderVersion.MatchString(version)) {
		return nil, errors.New("Das Modpack nennt keine gültige Version")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	load := func(address, name string) error {
		return fetch(ctx, root, download{URL: address, unchecked: true}, name, 0o640, func(int64) {})
	}
	run := func(args ...string) error {
		cmd := exec.CommandContext(ctx, java, args...)
		cmd.Dir, cmd.Stdout, cmd.Stderr = dir, logf, logf
		cmd.Env = append(proxyEnv(), "HOME="+dir, "PATH=/usr/bin:/bin", "LANG=C.UTF-8")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Die Installation von %s ist fehlgeschlagen: %w", loader, err)
		}
		return nil
	}
	vanilla := func(name string) error {
		rel, err := mojangVersion(ctx, minecraft)
		if err != nil {
			return err
		}
		if rel.Downloads.Server == nil {
			return errors.New("Für Minecraft " + minecraft + " gibt es keinen Server")
		}
		return fetch(ctx, root, *rel.Downloads.Server, name, 0o640, func(int64) {})
	}
	switch loader {
	case "":
		return nil, vanilla("server.jar")
	case "fabric":
		var installers []struct {
			Version string
			Stable  bool
		}
		if err := getJSON(ctx, fabricMeta+"/v2/versions/installer", &installers); err != nil {
			return nil, err
		}
		for _, i := range installers {
			if i.Stable && loaderVersion.MatchString(i.Version) {
				// The launcher would load Minecraft itself at the first start.
				if err := errors.Join(root.MkdirAll(".fabric/server", 0o750), vanilla(".fabric/server/"+minecraft+"-server.jar")); err != nil {
					return nil, err
				}
				return nil, load(fmt.Sprintf("%s/v2/versions/loader/%s/%s/%s/server/jar", fabricMeta, minecraft, version, i.Version), "server.jar")
			}
		}
		return nil, errors.New("Fabric bietet gerade keinen Installer an")
	case "quilt":
		var installers []struct{ URL, Version string }
		if err := getJSON(ctx, quiltMeta+"/v3/versions/installer", &installers); err != nil {
			return nil, err
		}
		if len(installers) == 0 {
			return nil, errors.New("Quilt bietet gerade keinen Installer an")
		}
		if err := load(installers[0].URL, "installer.jar"); err != nil {
			return nil, err
		}
		if err := run("-jar", "installer.jar", "install", "server", minecraft, version, "--install-dir="+dir, "--download-server"); err != nil {
			return nil, err
		}
		_ = root.Remove("installer.jar")
		return []string{"-jar", "quilt-server-launch.jar"}, nil
	case "forge", "neoforge":
		full := minecraft + "-" + version
		var try []string
		switch {
		case loader == "neoforge" && minecraft == "1.20.1":
			full = minecraft + "-" + strings.TrimPrefix(version, minecraft+"-")
			try = []string{neoForgeMaven + "/forge/" + full + "/forge-" + full + "-installer.jar"}
		case loader == "neoforge":
			try = []string{neoForgeMaven + "/neoforge/" + version + "/neoforge-" + version + "-installer.jar"}
		default:
			if strings.HasPrefix(version, minecraft+"-") {
				full = version
			}
			for _, f := range []string{full, full + "-" + minecraft} { // 1.7.10 has it twice
				try = append(try, forgeMaven+"/"+f+"/forge-"+f+"-installer.jar")
			}
		}
		for _, address := range try {
			if err = load(address, "installer.jar"); err == nil {
				break
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%s %s wurde nicht gefunden: %w", loader, version, err)
		}
		if err := run("-jar", "installer.jar", "--installServer"); err != nil {
			return nil, err
		}
		for _, n := range []string{"installer.jar", "installer.jar.log", "run.sh", "run.bat", "user_jvm_args.txt"} {
			_ = root.Remove(n)
		}
		return forgeLaunch(dir)
	}
	return nil, errors.New("Der Mod-Loader „" + loader + "“ wird nicht unterstützt")
}

func proxyEnv() (out []string) {
	for _, e := range os.Environ() {
		if k, _, _ := strings.Cut(e, "="); strings.EqualFold(k, "https_proxy") || strings.EqualFold(k, "http_proxy") || k == "JAVA_TOOL_OPTIONS" || k == "SSL_CERT_FILE" || k == "NODE_EXTRA_CA_CERTS" {
			out = append(out, e)
		}
	}
	return out
}

// forgeLaunch finds out how the installed Forge or NeoForge wants to be started.
func forgeLaunch(dir string) ([]string, error) {
	for _, p := range []string{"net/minecraftforge/forge", "net/neoforged/neoforge", "net/neoforged/forge"} {
		if m, _ := filepath.Glob(filepath.Join(dir, "libraries", p, "*", "unix_args.txt")); len(m) == 1 {
			rel, err := filepath.Rel(dir, m[0])
			return []string{"@" + rel}, err
		}
	}
	jars, _ := filepath.Glob(filepath.Join(dir, "*.jar"))
	for _, j := range jars {
		if n := path.Base(j); strings.HasPrefix(n, "forge-") || strings.HasPrefix(n, "minecraftforge-") || strings.HasPrefix(n, "neoforge-") {
			return []string{"-jar", n}, nil
		}
	}
	return nil, errors.New("Diese alte Forge-Version kann nicht automatisch installiert werden")
}
