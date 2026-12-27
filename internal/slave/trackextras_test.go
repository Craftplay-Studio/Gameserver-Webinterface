package slave

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestTrackSession(t *testing.T) {
	port, calls := fakeForever(t, map[string]string{
		"Authenticate":  `<boolean>1</boolean>`,
		"GetPlayerInfo": `<struct><member><name>NickName</name><value><string>$f00Anna</string></value></member></struct>`,
		"GetPlayerList": `<array><data></data></array>`,
	})
	srv, err := dialTrack(port, "x", true)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.keep = true
	s := &trackSession{t: srv, id: 7, base: "http://h:1/7", players: map[string]string{}, points: map[string]int{}, server: "S & T"}
	s.x = proto.TrackExtras{Welcome: "Hallo {spieler} auf {server}", Join: "{spieler} ist da", Commands: []proto.TrackPair{{Key: "regeln", Value: "Eins\nZwei"}},
		Buttons: []proto.TrackButton{{Label: "TS <3", Link: "ts3server://x"}, {Label: "Regeln", Window: "Fair fahren"}}}
	// did runs f and returns what the server was asked to do.
	did := func(f func() error) string {
		t.Helper()
		*calls = nil
		if err := f(); err != nil {
			t.Fatal(err)
		}
		return strings.Join(*calls, "\n")
	}
	event := func(name string, args ...any) func() error {
		return func() error { return s.event(gbxEvent{name, args}) }
	}
	want := func(got string, all ...string) {
		t.Helper()
		for _, w := range all {
			if !strings.Contains(got, w) {
				t.Errorf("missing %q in %s", w, got)
			}
		}
	}
	want(did(event("PlayerConnect", "anna", false)), "Hallo $f00Anna$z$s auf S &amp; T", "$f00Anna$z$s ist da", "http://h:1/7/go/0", "TS &amp;lt;3", "SendDisplayManialinkPageToLogin")
	want(did(event("PlayerChat", 1, "anna", "/Regeln", true)), "Eins", "Zwei")
	if got := did(event("PlayerChat", 0, "", "/regeln", false)); got != "" {
		t.Errorf("the server talks to itself: %s", got)
	}
	want(did(event("PlayerManialinkPageAnswer", 1, "anna", trackWindow+1)), "Fair fahren", "gswwindow")
	if got := did(event("PlayerManialinkPageAnswer", 1, "anna", 5)); got != "" {
		t.Errorf("answered a page of the controller: %s", got)
	}

	s.x.Quiz, s.x.QuizEvery = []proto.TrackPair{{Key: "1+1?", Value: "2"}}, 1
	want(did(func() error { return s.tick(time.Now()) }), "1+1?")
	want(did(event("PlayerChat", 1, "anna", "2", false)), "hat die richtige Antwort und jetzt 1 Punkt.")

	s.players = map[string]string{"anna": "Anna", "bert": "Bert", "carl": "Carl"}
	s.cupAlive = map[string]bool{"anna": true, "bert": true, "carl": true}
	round := func(times map[string]int) any {
		var out []any
		for l, n := range times {
			out = append(out, map[string]any{"Login": l, "BestTime": n})
		}
		return out
	}
	want(did(func() error { return s.cupRound(round(map[string]int{"anna": 9, "bert": 8, "carl": 12})) }), "Carl$z$s$g ist ausgeschieden", "ForceSpectator", "Noch 2 Spieler")
	want(did(func() error { return s.cupRound(round(map[string]int{"anna": 9, "bert": -1})) }), "Bert$z$s$g ist ausgeschieden", "Anna$z$s$g gewinnt")
	if s.cupAlive != nil || s.cupText != "" {
		t.Error("the cup goes on")
	}
}

func TestCheckExtras(t *testing.T) {
	for name, x := range map[string]proto.TrackExtras{
		"script":  {Buttons: []proto.TrackButton{{Label: "a", Link: "javascript:alert(1)"}}},
		"path":    {Banner: "../geheim.png"},
		"kind":    {Music: []string{"a.exe"}},
		"command": {Commands: []proto.TrackPair{{Key: "a b", Value: "x"}}},
		"admin":   {Admins: []string{"a</tmlogin>"}},
		"host":    {Host: "a/b"},
		"dedi":    {Dedimania: "a\nb"},
	} {
		if checkExtras(&x) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	x := proto.TrackExtras{Banner: "https://example.org/a.png", Music: []string{"Lied 1.ogg"}, Buttons: []proto.TrackButton{{Label: "a", Link: "ts3server://x?port=1", Color: "#ff0000"}}, Every: 99999}
	if err := checkExtras(&x); err != nil || x.Every != 1440 {
		t.Error(err, x.Every)
	}
}

func TestSides(t *testing.T) {
	dir := t.TempDir()
	side := func(name, script string) Side {
		return Side{Name: name, Argv: []string{"/bin/sh", "-c", script}, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir, Log: filepath.Join(dir, name+".log")}
	}
	db := side("db", "trap 'echo db >> ende; exit' TERM; sleep 0.3; touch bereit; while :; do sleep 0.05; done")
	db.Ready = filepath.Join(dir, "bereit")
	stop := startSides([]Side{db, side("main", "test -e bereit && echo gut; trap 'echo main >> ende; exit' TERM; touch da; while :; do sleep 0.05; done")})
	for range 100 {
		if _, err := os.Stat(filepath.Join(dir, "da")); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	stop()
	if b, _ := os.ReadFile(filepath.Join(dir, "ende")); string(b) != "main\ndb\n" {
		t.Errorf("order at the end: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "main.log")); !strings.HasPrefix(string(b), "gut\n") {
		t.Errorf("started before the database: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, "bereit")); errors.Is(err, fs.ErrNotExist) {
		t.Error("no database")
	}
}

func TestTag(t *testing.T) {
	const s = "<a><password>1</password></a><b><password>2</password></b>"
	if got := tag(s, "b", "password", "x"); got != "<a><password>1</password></a><b><password>x</password></b>" {
		t.Error(got)
	}
	if got := tag(s, "c", "password", "x"); got != s {
		t.Error(got)
	}
}
