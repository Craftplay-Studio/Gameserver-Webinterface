package slave

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func zipOf(kv ...string) string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(kv); i += 2 {
		f, _ := z.Create(kv[i])
		_, _ = f.Write([]byte(kv[i+1]))
	}
	_ = z.Close()
	return b.String()
}

func TestModpacks(t *testing.T) {
	s1 := func(s string) string { h := sha1.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	// The fake Java does what the installers of the mod loaders do.
	java := `#!/bin/sh
case "$*" in
*installServer*) mkdir -p libraries/net/neoforged/neoforge/9.9; echo args > libraries/net/neoforged/neoforge/9.9/unix_args.txt; echo x > run.sh;;
*) exit 3;; esac
`
	ftb := `#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = -dir ] && d=$2; shift; done
mkdir -p "$d/mods"; echo ftb > "$d/mods/ftb.jar"
`
	files := map[string]string{}
	seenKey := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if k := r.Header.Get("x-api-key"); k != "" {
			seenKey = k
		}
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(b))
	}))
	defer ts.Close()
	u := ts.URL
	mod := func(p, content, env string) string {
		files["/"+p] = content
		return `{"path":"` + p + `","hashes":{"sha1":"` + s1(content) + `"},"env":{"server":"` + env + `"},"downloads":["` + u + "/" + p + `"],"fileSize":3}`
	}
	pack := func(loader string, mods ...string) string {
		return `{"files":[` + strings.Join(mods, ",") + `],"dependencies":{"minecraft":"2.0",` + loader + `}}`
	}
	neo := zipOf("modrinth.index.json", pack(`"neoforge":"9.9"`, mod("mods/a.jar", "aaa", "required"), mod("mods/client.jar", "ccc", "unsupported")),
		"overrides/config/a.toml", "client", "server-overrides/config/a.toml", "server",
		"overrides/server.properties", "level-type=skylands\nserver-port=1\nmotd=Pack\n", "overrides/java/bin/java", "evil", "overrides/eula.txt", "eula=false")
	for k, v := range map[string]string{
		"/versions":   `{"latest":{"release":"2.0"},"versions":[{"id":"2.0","url":"` + u + `/v2"}]}`,
		"/v2":         `{"javaVersion":{"component":"java-new"},"downloads":{"server":{"url":"` + u + `/jar","size":3,"sha1":"` + s1("jar") + `"}}}`,
		"/jar":        "jar",
		"/java":       `{"linux":{"java-new":[{"manifest":{"url":"` + u + `/man"},"version":{"name":"25"}}]}}`,
		"/man":        `{"files":{"bin":{"type":"directory"},"bin/java":{"type":"file","executable":true,"downloads":{"raw":{"url":"` + u + `/bin","size":3,"sha1":"` + s1(java) + `"}}}}}`,
		"/bin":        java,
		"/ftb":        ftb,
		"/neo.mrpack": neo,
		"/neoforge/9.9/neoforge-9.9-installer.jar":   "installer",
		"/v2/versions/installer":                     `[{"version":"1.1","stable":true}]`,
		"/v2/versions/loader/2.0/0.5/1.1/server/jar": "fabric-jar",
		"/bad.mrpack":   zipOf("modrinth.index.json", pack(`"fabric-loader":"0.5"`, strings.Replace(mod("x.jar", "x", "required"), `"path":"x.jar"`, `"path":"../../x.jar"`, 1))),
		"/slip.mrpack":  zipOf("modrinth.index.json", pack(`"fabric-loader":"0.5"`), "overrides/../../x", "x"),
		"/other.mrpack": zipOf("modrinth.index.json", strings.ReplaceAll(pack(`"fabric-loader":"0.5"`, mod("mods/o.jar", "ooo", "required")), u+"/mods", "http://10.0.0.1/mods")),
		"/client.zip":   zipOf("manifest.json", `{"minecraft":{"version":"2.0","modLoaders":[{"id":"fabric-0.5","primary":true}]}}`),
		"/server.zip":   zipOf("Pack-1/mods/c.jar", "ccc", "Pack-1/start.sh", "x"),
		"/technic.zip":  zipOf("Tekkit.jar", "tekkit", "mods/t.zip", "t", "minecraft_server.jar", "x"),
	} {
		files[k] = v
	}
	o := []string{mojangVersions, mojangJava, neoForgeMaven, fabricMeta, ftbInstaller}
	hosts := packHosts
	defer func() {
		mojangVersions, mojangJava, neoForgeMaven, fabricMeta, ftbInstaller = o[0], o[1], o[2], o[3], o[4]
		packHosts, allowPrivate = hosts, false
	}()
	mojangVersions, mojangJava, neoForgeMaven, fabricMeta, ftbInstaller = u+"/versions", u+"/java", u, u, u+"/ftb"
	packHosts, allowPrivate = []string{strings.TrimPrefix(u, "http://")}, true

	a := testAgent(t)
	dir := a.serverDir(5)
	if err := errors.Join(os.MkdirAll(dir, 0o755), os.MkdirAll(a.logDir(5), 0o755)); err != nil {
		t.Fatal(err)
	}
	vanilla := proto.InstallRequest{Source: proto.SourceMinecraft}
	if err := a.installMinecraft(5, vanilla, &job{}); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(dir, p)); return string(b) }
	write := func(p, c string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("server.properties", "server-port=42565\nmotd=Meiner\nlevel-type=normal\n")
	write("eula.txt", "eula=true")
	write("world/level.dat", "old")
	write("mods/byhand.jar", "x")
	logf, err := openLog(filepath.Join(a.logDir(5), "install.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logf.Close()
	put := func(r proto.ModpackRequest) error { return a.putModpack(5, r, &job{}, logf) }
	argv := func() string {
		return strings.Join(minecraftArgs(dir, []string{"./java/bin/java", "-Xmx1M", "-jar", "server.jar", "nogui"}), " ")
	}
	if argv() != "./java/bin/java -Xmx1M -jar server.jar nogui" {
		t.Fatal(argv())
	}

	// Broken packs change nothing.
	for _, bad := range []string{"bad", "slip", "other", "missing"} {
		err := put(proto.ModpackRequest{Source: proto.PackModrinth, URL: u + "/" + bad + ".mrpack", SHA1: s1(files["/"+bad+".mrpack"])})
		if err == nil || read("mods/byhand.jar") != "x" || loadMinecraft(dir).Pack != nil {
			t.Fatal(bad, "accepted", err)
		}
	}
	if err := put(proto.ModpackRequest{Source: proto.PackModrinth, URL: u + "/neo.mrpack", SHA1: s1("x")}); err == nil {
		t.Fatal("wrong hash accepted")
	}

	err = put(proto.ModpackRequest{Source: proto.PackModrinth, URL: u + "/neo.mrpack", SHA1: s1(neo), Name: "Neo", Backup: true, NewWorld: true})
	if err != nil {
		t.Fatal(err)
	}
	if read("mods/a.jar") != "aaa" || read("config/a.toml") != "server" || read("mods/client.jar") != "" || read("mods/byhand.jar") != "" {
		t.Fatal("files are wrong")
	}
	if p := read("server.properties"); !strings.Contains(p, "server-port=42565") || !strings.Contains(p, "motd=Meiner") || !strings.Contains(p, "level-type=skylands") {
		t.Fatal(p)
	}
	if read("java/bin/java") != java || read("eula.txt") != "eula=true" || read("run.sh") != "" || read("world/level.dat") != "" {
		t.Fatal("own files changed")
	}
	if w, _ := filepath.Glob(filepath.Join(dir, "world_alt_*", "level.dat")); len(w) != 1 {
		t.Fatal("old world is gone")
	}
	if argv() != "./java/bin/java -Xmx1M @libraries/net/neoforged/neoforge/9.9/unix_args.txt nogui" {
		t.Fatal(argv())
	}
	if b, _ := filepath.Glob(filepath.Join(a.cfg.Home, "backups", "5", "*")); len(b) != 1 {
		t.Fatal("no backup", b)
	}

	// The next pack replaces the first one and keeps the world.
	write("world/level.dat", "new")
	err = put(proto.ModpackRequest{Source: proto.PackCurseForge, URL: u + "/server.zip", Manifest: u + "/client.zip", Key: "geheim"})
	if err != nil {
		t.Fatal(err)
	}
	if read("mods/a.jar") != "" || read("config/a.toml") != "" || read("mods/c.jar") != "ccc" || read("server.jar") != "fabric-jar" || read("world/level.dat") != "new" {
		t.Fatal("second pack is wrong")
	}
	if seenKey != "" {
		t.Fatal("API key sent to a foreign host")
	}
	if argv() != "./java/bin/java -Xmx1M -jar server.jar nogui" {
		t.Fatal(argv())
	}

	if err := put(proto.ModpackRequest{Source: proto.PackTechnic, URL: u + "/technic.zip", Minecraft: "2.0"}); err != nil || !strings.Contains(argv(), "-jar Tekkit.jar") {
		t.Fatal("technic", err, argv())
	}
	if err := put(proto.ModpackRequest{Source: proto.PackFTB, Project: "1", Version: "2", Minecraft: "2.0", Loader: "fabric", LoaderVersion: "0.5"}); err != nil || read("mods/ftb.jar") == "" || read("Tekkit.jar") != "" {
		t.Fatal("ftb", err)
	}
	if err := put(proto.ModpackRequest{Source: proto.PackFTB, Project: "1", Version: "2 -x", Minecraft: "2.0"}); err == nil {
		t.Fatal("bad ID accepted")
	}

	if err := a.removeModpack(5, proto.ModpackRequest{Remove: &vanilla}, &job{}); err != nil {
		t.Fatal(err)
	}
	if read("mods/ftb.jar") != "" || read("server.jar") != "jar" || loadMinecraft(dir).Pack != nil || read("world/level.dat") != "new" {
		t.Fatal("pack is not removed")
	}
	if left, _ := filepath.Glob(filepath.Join(a.serverRoot(), ".modpack*")); len(left) != 0 {
		t.Fatal("left behind", left)
	}
}

func TestClientMods(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ids") != `["Aa1","Bb2"]` {
			t.Error(r.URL)
		}
		_, _ = w.Write([]byte(`[{"id":"Aa1","title":"Sodium","server_side":"unsupported"},{"id":"Bb2","title":"JEI","server_side":"optional"}]`))
	}))
	defer ts.Close()
	old := modrinthAPI
	defer func() { modrinthAPI, allowPrivate = old, false }()
	modrinthAPI, allowPrivate = ts.URL, true
	var index modrinthIndex
	if err := json.Unmarshal([]byte(`{"files":[{"path":"mods/a.jar","downloads":["https://cdn.modrinth.com/data/Aa1/x"]},{"path":"mods/b.jar","downloads":["https://cdn.modrinth.com/data/Bb2/x"]},
		{"path":"resourcepacks/c.zip","downloads":["https://cdn.modrinth.com/data/Cc3/x"]},{"path":"mods/d.jar","downloads":["https://github.com/x"]}]}`), &index); err != nil {
		t.Fatal(err)
	}
	if m, err := clientMods(context.Background(), index); err != nil || len(m) != 1 || m["mods/a.jar"] != "Sodium" {
		t.Fatal(m, err)
	}
}

func TestDropClientMods(t *testing.T) {
	dir := t.TempDir()
	jar := func(name, toml string) {
		_ = os.MkdirAll(filepath.Join(dir, "files/mods"), 0o755)
		if err := os.WriteFile(filepath.Join(dir, "files/mods", name), []byte(zipOf("META-INF/mods.toml", toml)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	jar("world.jar", "[[mods]]\nmodId=\"world\" # x\n[[dependencies.world]]\n  modId = 'lib'\n  mandatory=true\n  side=\"BOTH\"\n[[dependencies.world]]\nmodId=\"look\"\nmandatory=true\nside=\"CLIENT\"\n[[dependencies.world]]\nmodId=\"nice\"\nmandatory=false\n")
	jar("lib.jar", "[[mods]]\nmodId=\"lib\"\n[[dependencies.lib]]\nmodId=\"deep\"\ntype=\"required\"\n")
	jar("deep.jar", "[[mods]]\nmodId=\"deep\"\n")
	jar("look.jar", "[[mods]]\nmodId=\"look\"\n")
	jar("nice.jar", "[[mods]]\nmodId=\"nice\"\n")
	fabric := func(name, meta string) {
		if err := os.WriteFile(filepath.Join(dir, "files/mods", name), []byte(zipOf("fabric.mod.json", meta)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fabric("f1.jar", `{"id":"f1","depends":{"alias":"*"}}`)
	fabric("f2.jar", `{"id":"f2","provides":["alias"]}`)
	fabric("f3.jar", `{"id":"f3","environment":"client","depends":{"look":"*"}}`)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	client := map[string]string{"mods/lib.jar": "Lib", "mods/deep.jar": "Deep", "mods/look.jar": "Look", "mods/nice.jar": "Nice", "mods/gone.jar": "Gone", "mods/f2.jar": "F2"}
	if err := dropClientMods(root, client, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "files/mods/*"))
	for i := range left {
		left[i] = filepath.Base(left[i])
	}
	if !slices.Equal(left, []string{"deep.jar", "f1.jar", "f2.jar", "f3.jar", "lib.jar", "world.jar"}) {
		t.Fatal(left)
	}
}

func TestPrivateAddressesAreRefused(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("https_proxy", "")
	c := &http.Client{Transport: publicTransport()}
	for _, a := range []string{"http://127.0.0.1:1/", "http://192.168.1.1/", "http://169.254.169.254/", "http://[::ffff:10.0.0.1]/"} {
		if _, err := c.Get(a); err == nil || !strings.Contains(err.Error(), "eigenen Netz") {
			t.Error(a, err)
		}
	}
}

func TestVersions(t *testing.T) {
	if !versionBetween("1.16.5", "1.12", "1.16.5") || versionBetween("1.18.1", "1.17", "1.18") || !versionBetween("1.7.10", "1.7", "1.11.2") || versionBetween("26.1", "1.7", "1.18") {
		t.Fatal("wrong comparison")
	}
	if j, err := log4jFix(context.Background(), nil, "1.18"); err != nil || !slices.Equal(j, []string{"-Dlog4j2.formatMsgNoLookups=true"}) {
		t.Fatal(j, err)
	}
}
