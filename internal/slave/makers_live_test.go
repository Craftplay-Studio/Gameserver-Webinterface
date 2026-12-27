package slave

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/games"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// TestMakersLive installs and starts the real servers. GSW_LIVE names the
// templates, for example "factorio vintage".
func TestMakersLive(t *testing.T) {
	want := strings.Fields(os.Getenv("GSW_LIVE"))
	if len(want) == 0 || want[0] == "1" {
		t.Skip("needs the internet")
	}
	for n, game := range want {
		t.Run(game, func(t *testing.T) {
			t.Parallel()
			g, ok := games.ByID(game)
			if !ok {
				t.Fatal("no template")
			}
			home := t.TempDir()
			a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
			if err != nil {
				t.Fatal(err)
			}
			id := int64(1000 + n)
			var init []proto.InitFile
			for _, f := range g.Init {
				f.Content = strings.ReplaceAll(f.Content, "{NAME}", "Test")
				init = append(init, f)
			}
			if err := a.doInstall(id, proto.InstallRequest{Source: g.Source, Init: init}, &job{}); err != nil {
				t.Fatal(err)
			}
			t.Log(a.doInstall(id, proto.InstallRequest{Source: g.Source, Init: init}, &job{}))
			port := strconv.Itoa(41000 + 10*n)
			req := proto.StartRequest{Command: g.Command, Env: g.Env, Stop: g.Stop, Init: init,
				Vars: map[string]string{"PORT": port, "HEAP": "1500"}}
			for _, s := range []*games.PortSetting{g.SlotSetting} {
				req.Set = append(req.Set, proto.Setting{Path: s.File, Format: s.Format, Key: s.Key, Value: "7"})
			}
			for _, p := range g.PortSettings {
				req.Set = append(req.Set, proto.Setting{Path: p.File, Format: p.Format, Key: p.Key, Value: port})
			}
			for run := range 2 {
				l, err := a.prepare(id, req)
				if err != nil {
					t.Fatal(err)
				}
				if err := a.saveLaunch(id, req, l); err != nil {
					t.Fatal(err)
				}
				if err := a.runner.Start(id, a.launchFile(id), 0); err != nil {
					t.Fatal(err)
				}
				time.Sleep(20 * time.Second)
				state := a.runner.State(id)
				if err := a.runner.Stop(id); err != nil {
					t.Error(err)
				}
				t.Logf("run %d: %s\n%s", run, state, strings.Join(tail(filepath.Join(a.logDir(id), "server.log"), 45), "\n"))
			}
			for _, f := range g.Files {
				b, err := os.ReadFile(filepath.Join(a.serverDir(id), f))
				t.Logf("%s: %v\n%.9000s", f, err, b)
			}
			entries, _ := os.ReadDir(a.serverDir(id))
			t.Log(entries)
		})
	}
}
