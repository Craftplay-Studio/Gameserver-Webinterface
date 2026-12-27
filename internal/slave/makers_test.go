package slave

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ulikunitz/xz"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func tarOf(w io.WriteCloser, files map[string]string) {
	t := tar.NewWriter(w)
	for n, c := range files {
		_ = t.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(c)), Typeflag: tar.TypeReg})
		_, _ = io.WriteString(t, c)
	}
	t.Close()
	w.Close()
}

func TestMakers(t *testing.T) {
	var factorio, vintage, dotnet bytes.Buffer
	x, _ := xz.NewWriter(&factorio)
	tarOf(x, map[string]string{"factorio/bin/x64/factorio": "f", "factorio/data/base/info.json": "{}"})
	tarOf(gzip.NewWriter(&vintage), map[string]string{"VintagestoryServer.dll": "v", "assets/a": "a",
		"VintagestoryServer.runtimeconfig.json": `{"runtimeOptions":{"framework":{"name":"Microsoft.NETCore.App","version":"10.0.0"}}}`})
	tarOf(gzip.NewWriter(&dotnet), map[string]string{"./dotnet": "d", "./shared/x": "x"})
	sum := sha256.Sum256(factorio.Bytes())
	runtimes := 0

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	text := func(path, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) })
	}
	text("/latest/download/BeamMP-Server.ubuntu.24.04.x86_64", "new")
	text("/download/v3.9.0/BeamMP-Server.ubuntu.24.04.x86_64", "old")
	text("/api/latest-releases", `{"experimental":{"headless":"2.2.0"},"stable":{"headless":"2.1.28"}}`)
	text("/download/sha256sums/", fmt.Sprintf("%s  factorio-headless_linux_2.1.28.tar.xz\n%064d  factorio-headless_linux_2.2.0.tar.xz\n", hex.EncodeToString(sum[:]), 0))
	text("/get-download/2.1.28/headless/linux64", factorio.String())
	text("/get-download/2.2.0/headless/linux64", factorio.String())
	text("/vintage", `{"1.22.8":{"windows":{"latest":1},"linuxserver":{"latest":1,"urls":{"cdn":"`+srv.URL+`/vs"}}},"1.22.7":{"linuxserver":{"urls":{"cdn":"`+srv.URL+`/none"}}}}`)
	text("/vs", vintage.String())
	text("/dotnet/10.0/releases.json", `{"latest-runtime":"10.0.16","releases":[{"runtime":{"version":"10.0.15","files":[{"name":"dotnet-runtime-linux-x64.tar.gz","url":"`+srv.URL+`/none"}]}},
		{"runtime":{"version":"10.0.16","files":[{"name":"dotnet-runtime-linux-x64.tar.gz","rid":"linux-x64","url":"`+srv.URL+`/net"}]}}]}`)
	mux.HandleFunc("/net", func(w http.ResponseWriter, _ *http.Request) {
		runtimes++
		_, _ = w.Write(dotnet.Bytes())
	})
	text("/hytale/maven-metadata.xml", `<metadata><versioning><latest>0.9.0</latest><release>0.8.3</release></versioning></metadata>`)

	allowPrivate = true
	old := []string{beamReleases, factorioSite, vintageStable, dotnetIndex, hytaleMaven}
	defer func() {
		allowPrivate = false
		beamReleases, factorioSite, vintageStable, dotnetIndex, hytaleMaven = old[0], old[1], old[2], old[3], old[4]
	}()
	beamReleases, factorioSite, vintageStable, dotnetIndex, hytaleMaven = srv.URL+"/", srv.URL, srv.URL+"/vintage", srv.URL+"/dotnet/", srv.URL+"/hytale/"

	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	check := func(id int64, name, want string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(a.serverDir(id), name))
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	install := func(id int64, source, version string, update bool) error {
		return a.doInstall(id, proto.InstallRequest{Source: source, Version: version, Update: update}, &job{})
	}

	if err := install(1, proto.SourceBeamMP, "3.9.0", false); err != nil {
		t.Fatal(err)
	}
	check(1, "BeamMP-Server", "old")
	if err := install(1, proto.SourceBeamMP, "", true); err != nil {
		t.Fatal(err)
	}
	check(1, "BeamMP-Server", "new")
	if st, err := os.Stat(filepath.Join(a.serverDir(1), "BeamMP-Server")); err != nil || st.Mode()&0o100 == 0 {
		t.Error("the program cannot be started", err)
	}

	if err := install(2, proto.SourceFactorio, "", false); err != nil {
		t.Fatal(err)
	}
	check(2, "bin/x64/factorio", "f")
	check(2, "gsw-start.sh", "--start-server-load-latest")
	for _, version := range []string{"2.2.0", "1.0"} { // wrong hash, unknown
		if err := install(3, proto.SourceFactorio, version, false); err == nil {
			t.Error("accepted", version)
		}
	}

	if err := install(4, proto.SourceVintage, "", false); err != nil {
		t.Fatal(err)
	}
	world := filepath.Join(a.serverDir(4), "data", "Saves")
	if err := os.MkdirAll(world, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := install(4, proto.SourceVintage, "", true); err != nil {
		t.Fatal(err)
	}
	check(4, "dotnet/dotnet", "d")
	check(4, "assets/a", "a")
	check(4, "gsw-start.sh", "WhitelistMode")
	if _, err := os.Stat(world); err != nil {
		t.Error("the update removed the world")
	}
	if runtimes != 1 {
		t.Errorf(".NET was loaded %d times", runtimes)
	}

	version, d, err := findHytale(t.Context(), "")
	if err != nil || version != "0.8.3" || d.URL != srv.URL+"/hytale/0.8.3/Server-0.8.3.jar" {
		t.Error(version, d.URL, err)
	}
}
