package slave

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Programs that the controllers of Trackmania need: databases, PHP, Node.js
// and Python. They are loaded once per slave into its own folder, without root
// and without touching the system.

var (
	ubuntuArchive = "http://archive.ubuntu.com/ubuntu" // apt checks its signature
	ubuntuKeys    = "/usr/share/keyrings/ubuntu-archive-keyring.gpg"

	nodeVersion = "22.24.0"
	nodeFile    = download{URL: "https://nodejs.org/dist/v" + nodeVersion + "/node-v" + nodeVersion + "-linux-x64.tar.gz",
		sha2: "041b90ba23e6cdf953295aa9eb437e4eba1e161eb492d52b63c1860ae428a463"}
	// uv loads Python, because PyPlanet needs an old version.
	uvFile = download{URL: "https://github.com/astral-sh/uv/releases/download/0.14.0/uv-x86_64-unknown-linux-gnu.tar.gz",
		sha2: "5ef099434875a9c9178db4c6d058b829f9b0619aaf9258ee38dec848acc216b9"}

	trakmanCommit = "90efc81f9fe2012ba150a9a0671d646d07b79067" // 1.6.2
	trakmanFile   = download{URL: "https://codeload.github.com/lythx/trakman/tar.gz/" + trakmanCommit, unchecked: true}
	xasecoCommit  = "d34ee2938dad775ce552ff235d0a5d3c2ba89214" // 1.16 for PHP 8
	xasecoFile    = download{URL: "https://codeload.github.com/esfomeado/xaseco-php8/tar.gz/" + xasecoCommit, unchecked: true}
)

const pyplanetVersion = "0.11.12"

// tool is one folder below tools. Its name contains the version.
type tool struct {
	name, label string
	needs       []*tool
	space       int64
	build       func(ctx context.Context, a *Agent, dir string, logf io.Writer) error
}

var (
	toolPostgres = &tool{name: "postgresql-16", label: "Datenbank (PostgreSQL)", space: 600 << 20, build: ubuntuPackages("postgresql-16")}
	toolMariaDB  = &tool{name: "mariadb-10.11", label: "Datenbank (MariaDB)", space: 500 << 20, build: ubuntuPackages("mariadb-server-core")}
	toolPHP      = &tool{name: "php-8.3", label: "PHP", space: 400 << 20, build: ubuntuPackages("php8.3-cli", "php8.3-mysql", "php8.3-xml", "php8.3-mbstring", "php8.3-curl")}
	toolNode     = &tool{name: "node-" + nodeVersion, label: "Node.js", space: 400 << 20, build: buildNode}
	toolTrakman  = &tool{name: "trakman-" + trakmanCommit[:7], label: "Trakman", space: 400 << 20, needs: []*tool{toolNode}, build: buildTrakman}
	toolXaseco   = &tool{name: "xaseco-" + xasecoCommit[:7], label: "XAseco", space: 50 << 20, build: buildXaseco}
	toolPyplanet = &tool{name: "pyplanet-" + pyplanetVersion, label: "PyPlanet", space: 700 << 20, build: buildPyplanet}
)

func (a *Agent) toolDir(t *tool) string { return filepath.Join(a.cfg.State, "tools", t.name) }

func (a *Agent) hasTool(t *tool) bool {
	_, err := os.Stat(a.toolDir(t))
	return err == nil
}

// ensureTools loads what is missing.
func (a *Agent) ensureTools(ctx context.Context, tools []*tool, say func(string)) error {
	a.wine.Lock() // one download of programs at a time
	defer a.wine.Unlock()
	return a.ensureLocked(ctx, tools, say)
}

func (a *Agent) ensureLocked(ctx context.Context, tools []*tool, say func(string)) error {
	base := filepath.Join(a.cfg.State, "tools")
	if err := os.MkdirAll(base, 0o750); err != nil {
		return err
	}
	for _, t := range tools {
		if a.hasTool(t) {
			continue
		}
		if err := a.ensureLocked(ctx, t.needs, say); err != nil {
			return err
		}
		say(t.label + " wird geladen")
		if err := checkSpace(base, t.space); err != nil {
			return err
		}
		tmp := filepath.Join(base, "neu-"+t.name)
		if err := os.RemoveAll(tmp); err != nil {
			return err
		}
		if err := os.Mkdir(tmp, 0o750); err != nil {
			return err
		}
		var out bytes.Buffer
		err := t.build(ctx, a, tmp, &out)
		if err == nil {
			err = os.Rename(tmp, a.toolDir(t))
		}
		if err != nil {
			_ = os.RemoveAll(tmp)
			lines := strings.Split(strings.TrimSpace(clean(out.String())), "\n")
			return fmt.Errorf("%s konnte nicht geladen werden: %w %s", t.label, err, strings.Join(lines[max(0, len(lines)-4):], " "))
		}
	}
	return nil
}

// command runs a program with a clean environment.
func command(ctx context.Context, dir string, env []string, logf io.Writer, name string, args ...string) error {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir, c.Stdout, c.Stderr = dir, logf, logf
	c.Env = append(append([]string{"LANG=C.UTF-8", "PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + dir}, proxyEnv()...), env...)
	c.WaitDelay = 5 * time.Second
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return nil
}

// unwanted are packages that the programs run without. The C library must be
// that of the system.
var unwanted = regexp.MustCompile(`^(libc6|libc-bin|locales|libllvm|perl|libperl|dpkg|debconf|libsystemd|passwd|adduser|sysvinit|init-system|ucf|sensible|openssl|ssl-cert|postgresql-common|postgresql-client-common|tar|libpam|libaudit|libsem|libsepol|psmisc|media-types|readline-common|libjson-perl|netbase|tzdata|libdb5|libgdbm|gcc-)`)

var aptLine = regexp.MustCompile(`^'(\S+)' (\S+) \d+ SHA256:([0-9a-f]{64})$`)

// ubuntuPackages unpacks packages of Ubuntu 24.04 with their libraries. apt
// works in a folder of its own, so it needs no root and changes nothing.
func ubuntuPackages(names ...string) func(context.Context, *Agent, string, io.Writer) error {
	return func(ctx context.Context, _ *Agent, dir string, logf io.Writer) error {
		if !newLibc() {
			return errors.New("Dafür braucht der Slave Ubuntu 24.04, Debian 13 oder neuer")
		}
		if _, err := os.Stat(ubuntuKeys); err != nil {
			return errors.New("Auf dem Slave fehlt ein Paket. Einmalig als root: apt install ubuntu-keyring")
		}
		apt := filepath.Join(dir, "apt")
		for _, d := range []string{"lists/partial", "cache/archives/partial", "debs"} {
			if err := os.MkdirAll(filepath.Join(apt, d), 0o750); err != nil {
				return err
			}
		}
		sources := ""
		for _, suite := range []string{"noble", "noble-updates", "noble-security"} {
			sources += "deb [arch=amd64 signed-by=" + ubuntuKeys + "] " + ubuntuArchive + " " + suite + " main universe\n"
		}
		if err := errors.Join(os.WriteFile(apt+"/sources.list", []byte(sources), 0o600), os.WriteFile(apt+"/status", nil, 0o600)); err != nil {
			return err
		}
		var opts []string
		for _, o := range []string{"Dir::Etc::sourcelist=" + apt + "/sources.list", "Dir::Etc::sourceparts=/dev/null", "Dir::State::lists=" + apt + "/lists",
			"Dir::Cache=" + apt + "/cache", "Dir::State::status=" + apt + "/status", "APT::Architecture=amd64", "APT::Architectures=amd64",
			"APT::Install-Recommends=0", "Acquire::ForceHash=SHA256", "Acquire::Languages=none", "APT::Update::Post-Invoke::=", "APT::Update::Error-Mode=any"} {
			opts = append(opts, "-o", o)
		}
		if err := command(ctx, dir, nil, logf, "apt-get", append(opts, "-qq", "update")...); err != nil {
			return err
		}
		var list bytes.Buffer
		if err := command(ctx, dir, nil, io.MultiWriter(&list, logf), "apt-get", append(append(opts, "-y", "--print-uris", "install"), names...)...); err != nil {
			return err
		}
		root, err := os.OpenRoot(filepath.Join(apt, "debs"))
		if err != nil {
			return err
		}
		defer root.Close()
		found := 0
		for line := range strings.Lines(list.String()) {
			m := aptLine.FindStringSubmatch(strings.TrimSpace(line))
			if m == nil || unwanted.MatchString(m[2]) {
				continue
			}
			file := fmt.Sprintf("%d.deb", found)
			if err := fetch(ctx, root, download{URL: m[1], sha2: m[3]}, file, 0o600, func(int64) {}); err != nil {
				return err
			}
			if err := command(ctx, dir, nil, logf, "dpkg-deb", "-x", filepath.Join(apt, "debs", file), dir); err != nil {
				return err
			}
			found++
		}
		if found < len(names) {
			return errors.New("Ubuntu bietet die Pakete nicht an")
		}
		return errors.Join(os.RemoveAll(apt), os.RemoveAll(filepath.Join(dir, "usr/share/doc")), os.RemoveAll(filepath.Join(dir, "usr/share/man")))
	}
}

// newLibc reports whether the system can run programs of Ubuntu 24.04.
func newLibc() bool {
	out, err := exec.Command("ldd", "--version").Output()
	m := regexp.MustCompile(`(\d+)\.(\d+)\s*\n`).FindSubmatch(out)
	if err != nil || m == nil {
		return false
	}
	var major, minor int
	_, _ = fmt.Sscan(string(m[1]), &major)
	_, _ = fmt.Sscan(string(m[2]), &minor)
	return major > 2 || major == 2 && minor >= 39
}

// libraries is the environment for programs of ubuntuPackages.
func (a *Agent) libraries(tools ...*tool) string {
	var dirs []string
	for _, t := range tools {
		dirs = append(dirs, a.toolDir(t)+"/usr/lib/x86_64-linux-gnu", a.toolDir(t)+"/lib/x86_64-linux-gnu")
	}
	return "LD_LIBRARY_PATH=" + strings.Join(dirs, ":")
}

// loadArchive unpacks a tar.gz without its outer folder.
func loadArchive(ctx context.Context, d download, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	const name = "geladen.tar.gz"
	if err := fetch(ctx, root, d, name, 0o600, func(int64) {}); err != nil {
		return err
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	if err := extract(gz, dir, true); err != nil {
		return err
	}
	return root.Remove(name)
}

func buildNode(ctx context.Context, _ *Agent, dir string, _ io.Writer) error {
	return loadArchive(ctx, nodeFile, dir)
}

// buildTrakman compiles Trakman and leaves out what only developers need.
func buildTrakman(ctx context.Context, a *Agent, dir string, logf io.Writer) error {
	if err := loadArchive(ctx, trakmanFile, dir); err != nil {
		return err
	}
	bin := filepath.Join(a.toolDir(toolNode), "bin")
	env := []string{"PATH=" + bin + ":/usr/bin:/bin", "npm_config_cache=" + dir + "/.npm", "npm_config_ignore_scripts=true", "npm_config_audit=false",
		"npm_config_fund=false", "npm_config_update_notifier=false"}
	for _, args := range [][]string{{bin + "/npm", "ci"}, {bin + "/node", "node_modules/typescript/bin/tsc"},
		{bin + "/npm", "uninstall", "pm2", "typescript"}, {bin + "/npm", "prune", "--omit=dev"}} {
		if err := command(ctx, dir, env, logf, args[0], args[1:]...); err != nil {
			return err
		}
	}
	// Mods come from the web interface. Without this Trakman removes them.
	ui := filepath.Join(dir, "built/plugins/ui/UI.js")
	b, err := os.ReadFile(ui)
	if err != nil {
		return err
	}
	const head = "const loadMod = () => {"
	if !bytes.Contains(b, []byte(head)) {
		return errors.New("der Aufbau von Trakman hat sich geändert")
	}
	return errors.Join(os.WriteFile(ui, bytes.Replace(b, []byte(head), []byte(head+"\n    return;"), 1), 0o640),
		os.RemoveAll(dir+"/.npm"), os.RemoveAll(dir+"/.github"))
}

func buildXaseco(ctx context.Context, _ *Agent, dir string, _ io.Writer) error {
	if err := loadArchive(ctx, xasecoFile, dir); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(dir, "newinstall/*"))
	if err != nil {
		return err
	}
	for _, f := range files {
		to := filepath.Join(dir, filepath.Base(f))
		if strings.HasSuffix(f, ".php") {
			to = filepath.Join(dir, "includes", filepath.Base(f))
		}
		if err := os.Rename(f, to); err != nil {
			return err
		}
	}
	return errors.Join(os.RemoveAll(filepath.Join(dir, "newinstall")), os.RemoveAll(filepath.Join(dir, "tests")))
}

// buildPyplanet installs PyPlanet. The folder is moved afterwards, so nothing
// in it may know its place: the packages go into a plain folder.
func buildPyplanet(ctx context.Context, _ *Agent, dir string, logf io.Writer) error {
	uv := filepath.Join(dir, "uv")
	if err := os.Mkdir(uv, 0o750); err != nil {
		return err
	}
	if err := loadArchive(ctx, uvFile, uv); err != nil {
		return err
	}
	env := []string{"UV_PYTHON_INSTALL_DIR=" + dir + "/python", "UV_CACHE_DIR=" + dir + "/cache", "UV_PYTHON_PREFERENCE=only-managed", "UV_NO_CONFIG=1", "UV_LINK_MODE=copy"}
	for _, args := range [][]string{{"python", "install", "--no-bin", "3.8"},
		{"pip", "install", "--python", "3.8", "--target", dir + "/packages", "pyplanet==" + pyplanetVersion, "setuptools<58"}} {
		if err := command(ctx, dir, env, logf, uv+"/uv", args...); err != nil {
			return err
		}
	}
	homes, _ := filepath.Glob(filepath.Join(dir, "python/cpython-3.8.*"))
	homes = slices.DeleteFunc(homes, func(p string) bool { _, err := os.Stat(p + "/bin/python3.8"); return err != nil })
	if len(homes) == 0 {
		return errors.New("Python fehlt")
	}
	return errors.Join(os.Symlink("python/"+filepath.Base(homes[0]), filepath.Join(dir, "home")), os.RemoveAll(uv), os.RemoveAll(filepath.Join(dir, "cache")))
}
