package slave

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// fakeForever answers like Trackmania Forever and notes what it was asked.
func fakeForever(t *testing.T, answers map[string]string) (port int, calls *[]string) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	calls = &[]string{}
	method := regexp.MustCompile(`<methodName>(\w+)</methodName>`)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_ = binary.Write(c, binary.LittleEndian, uint32(11))
				_, _ = io.WriteString(c, "GBXRemote 2")
				r := bufio.NewReader(c)
				send := func(handle uint32, body string) {
					_ = binary.Write(c, binary.LittleEndian, []uint32{uint32(len(body)), handle})
					_, _ = io.WriteString(c, body)
				}
				for {
					var head [2]uint32
					if binary.Read(r, binary.LittleEndian, &head) != nil {
						break
					}
					b := make([]byte, head[0])
					_, _ = io.ReadFull(r, b)
					name := method.FindStringSubmatch(string(b))[1]
					*calls = append(*calls, string(b))
					send(1, "<methodCall><methodName>TrackMania.PlayerChat</methodName></methodCall>") // may come at any time
					if a, ok := answers[name]; ok {
						send(head[1], "<methodResponse><params><param><value>"+a+"</value></param></params></methodResponse>")
					} else {
						send(head[1], "<methodResponse><fault><value><struct><member><name>faultCode</name><value><int>-1</int></value></member><member><name>faultString</name><value><string>no "+name+"</string></value></member></struct></value></fault></methodResponse>")
					}
				}
				c.Close()
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, calls
}

func TestTrackmania(t *testing.T) {
	const yes = "<boolean>1</boolean>"
	infos := `<struct><member><name>GameMode</name><value><int>1</int></value></member><member><name>TimeAttackLimit</name><value><int>300000</int></value></member><member><name>ChatTime</name><value><int>10000</int></value></member></struct>`
	port, calls := fakeForever(t, map[string]string{"Authenticate": yes, "SaveMatchSettings": "<int>2</int>", "SetGameInfos": yes, "AddChallenge": yes,
		"GetCurrentGameInfo": infos, "GetNextGameInfo": infos, "GetPlayerList": "<array><data><value><struct><member><name>Login</name><value><string>eva</string></value></member><member><name>NickName</name><value><string>$f00E$$va</string></value></member></struct></value></data></array>",
		"GetMaxPlayers":           "<struct><member><name>CurrentValue</name><value><int>20</int></value></member></struct>",
		"GetCurrentChallengeInfo": `<struct><member><name>FileName</name><value><string>Eigene\A.Challenge.Gbx</string></value></member></struct>`,
		"GetChallengeList":        `<array><data><value><struct><member><name>FileName</name><value><string>Eigene\A.Challenge.Gbx</string></value></member><member><name>Name</name><value><string>$oA &amp; B</string></value></member></struct></value></data></array>`})
	home := t.TempDir()
	a, err := NewAgent(Config{Home: home, State: filepath.Join(home, "state")}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	tracks := filepath.Join(a.serverDir(1), "GameData/Tracks")
	list := filepath.Join(tracks, "MatchSettings/gsw.txt")
	if err := os.MkdirAll(filepath.Dir(list), 0o750); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(list, []byte("<playlist><gameinfos><game_mode>0</game_mode><timeattack_limit>5</timeattack_limit></gameinfos></playlist>"), 0o600)
	_ = os.WriteFile(tracks+"/B.Challenge.Gbx", nil, 0o600)

	s, err := dialTrack(port, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	folder, err := os.OpenRoot(tracks)
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	st, err := s.state(folder)
	if err != nil || st.Current != "Eigene/A.Challenge.Gbx" || st.Maps[0].Name != "A & B" || st.Players[0].Name != "E$va" || st.Mode != "1" || st.Values[0].Value != "300" {
		t.Errorf("state %+v %v", st, err)
	}
	if o := st.Others; fmt.Sprint(o) != "[B.Challenge.Gbx]" {
		t.Error("others", o)
	}
	*calls = nil
	if _, err := s.change(a, 1, proto.TrackAction{Action: "values", Values: map[string]string{"TimeAttackLimit": "90"}}); err != nil {
		t.Error(err)
	}
	if all := strings.Join(*calls, ""); !strings.Contains(all, "90000") || !strings.Contains(all, "MatchSettings/gsw.txt") {
		t.Error("calls", all)
	}
	if b, _ := os.ReadFile(list); !strings.Contains(string(b), "<game_mode>1<") || !strings.Contains(string(b), "<timeattack_limit>300000<") {
		t.Errorf("list %s", b) // the substitute does not take the new limit
	}
	for _, bad := range []proto.TrackAction{{Action: "add", Files: []string{"../../x.Gbx"}}, {Action: "add", Files: []string{"x.txt"}}, {Action: "mode", Mode: "9"},
		{Action: "values", Values: map[string]string{"TimeAttackLimit": "-1"}}, {Action: "remove", Files: []string{"Eigene/A.Challenge.Gbx"}}, {Action: "restart"}, {Action: "x"}} {
		if _, err := s.change(a, 1, bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	// A refused map does not stop the others.
	fail, calls2 := fakeForever(t, map[string]string{"Authenticate": yes, "SaveMatchSettings": "<int>2</int>", "GetNextGameInfo": infos})
	s2, err := dialTrack(fail, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if skipped, err := s2.change(a, 1, proto.TrackAction{Action: "add", Files: []string{"x.Challenge.Gbx", "y.Challenge.Gbx"}}); len(skipped) != 2 || err != nil || !strings.Contains(strings.Join(*calls2, ""), "SaveMatch") {
		t.Error("skipped", skipped, err)
	}
	if players, slots, err := a.trackPlayers(1, port, "secret"); players != 1 || slots != 20 || err != nil {
		t.Error("players", players, slots, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/5" {
			w.Header().Set("Content-Disposition", `attachment; filename="../C.Challenge.Gbx"`)
			_, _ = io.WriteString(w, "GBX map")
			return
		}
		_ = json.NewEncoder(w).Encode("no map")
	}))
	defer srv.Close()
	old := foreverExchange
	allowPrivate, foreverExchange = true, srv.URL+"/"
	defer func() { allowPrivate, foreverExchange = false, old }()
	name, err := a.loadTrack(t.Context(), 1, proto.SourceForever, 5)
	if err != nil || name != "Eigene/5 C.Challenge.Gbx" {
		t.Error("exchange", name, err)
	}
	if b, _ := os.ReadFile(filepath.Join(tracks, name)); string(b) != "GBX map" {
		t.Errorf("map %q", b)
	}
	if _, err := a.loadTrack(t.Context(), 1, proto.SourceForever, 6); err == nil {
		t.Error("a page was taken for a map")
	}
}

func TestTrackPlaylist(t *testing.T) {
	a, err := NewAgent(Config{Home: t.TempDir(), State: t.TempDir()}, "x", NewProcess(), "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ source, element, info, rule string }{
		{proto.SourceForever, "challenge", "<game_mode>1</game_mode><timeattack_limit>300000</timeattack_limit>", "TimeAttackLimit"},
		{proto.SourceTrackmania, "map", "<script_name>Trackmania/TM_TimeAttack_Online.Script.txt</script_name>", "S_TimeLimit"},
	} {
		id := int64(len(c.element))
		tracks := filepath.Join(a.serverDir(id), proto.TrackMaps(c.source))
		_ = os.MkdirAll(tracks+"/MatchSettings", 0o750)
		_ = os.MkdirAll(tracks+"/Eigene", 0o750)
		mapFile := func(name, uid string) {
			_ = os.WriteFile(tracks+"/Eigene/"+name, []byte("GBX\x06\x00<header type=\""+c.element+"\"><ident uid=\""+uid+"\" name=\"$f00N "+uid+"\" author=\"eva\"/><times gold=\"5\"/></header>\x00"), 0o600)
		}
		mapFile("a & b.Gbx", "u1")
		mapFile("copy.Gbx", "u0")
		mapFile("c.Gbx", "u2")
		_ = os.WriteFile(tracks+"/Eigene/bad.Gbx", []byte("x"), 0o600)
		_ = os.WriteFile(tracks+"/"+trackList, []byte("<playlist>\n\t<gameinfos>"+c.info+"</gameinfos>\n\t<mode_script_settings>\n\t\t<!-- Default : <setting name=\"S_TimeLimit\" type=\"integer\" value=\"300\"/> -->\n\t</mode_script_settings>\n\t<"+
			c.element+">\n\t\t<file>Old\\o.Gbx</file>\n\t\t<ident>u0</ident>\n\t</"+c.element+">\n</playlist>\n"), 0o600)
		do := func(action proto.TrackAction) (proto.TrackState, []string, error) {
			p, err := a.openPlaylist(id, c.source)
			if err != nil || p.ready() != nil {
				t.Fatal(err)
			}
			defer p.root.Close()
			skipped, err := p.change(action)
			return p.state(), skipped, err
		}
		s, _, err := do(proto.TrackAction{})
		if err != nil || len(s.Maps) != 1 || s.Maps[0].File != "Old/o.Gbx" || len(s.Values) != 1 || s.Values[0].Value != "300" || len(s.Others) != 3 {
			t.Errorf("%s %+v %v", c.source, s, err)
		}
		s, skipped, err := do(proto.TrackAction{Action: "add", Files: []string{"Eigene/bad.Gbx", "Eigene/copy.Gbx", "Eigene/a & b.Gbx", "Eigene/c.Gbx", "Eigene/c.Gbx"}})
		if err != nil || len(skipped) != 3 || len(s.Maps) != 3 || s.Maps[1].File != "Eigene/a & b.Gbx" || s.Maps[1].Name != "N u1" || s.Maps[1].Gold != 5 {
			t.Errorf("%s add %+v %v %v", c.source, s, skipped, err)
		}
		if s, _, err = do(proto.TrackAction{Action: "remove", Files: []string{"Old/o.Gbx", "Eigene/a & b.Gbx"}}); err != nil || len(s.Maps) != 1 {
			t.Errorf("%s remove %+v %v", c.source, s, err)
		}
		if _, _, err = do(proto.TrackAction{Action: "remove", Files: []string{"Eigene/c.Gbx"}}); err == nil {
			t.Error("the last map was removed")
		}
		if s, _, err = do(proto.TrackAction{Action: "values", Values: map[string]string{c.rule: "90"}}); err != nil || s.Values[0].Value != "90" {
			t.Errorf("%s values %+v %v", c.source, s, err)
		}
		if _, _, err = do(proto.TrackAction{Action: "values", Values: map[string]string{c.rule: "x"}}); err == nil {
			t.Error("accepted x")
		}
		if s, _, err = do(proto.TrackAction{Action: "mode", Mode: s.Modes[2].ID}); err != nil || s.Mode != s.Modes[2].ID {
			t.Errorf("%s mode %+v %v", c.source, s, err)
		}
		if _, _, err = do(proto.TrackAction{Action: "kick", Login: "eva"}); err == nil {
			t.Error("kick without a game")
		}
	}
}

func TestTrackRules(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	head := func(kind, title, envir string) string {
		return "GBX\x06\x00<header type=\"" + kind + "\" title=\"" + title + "\"><ident uid=\"u\" name=\"n\" author=\"a\"/><desc envir=\"" + envir + "\"/></header>\x00"
	}
	stadium := head("challenge", "", "Stadium")
	nations, united, modern := trackRules{forever: true}, trackRules{forever: true, united: true}, trackRules{}
	for _, c := range []struct {
		r       trackRules
		content string
		want    string // part of the reason, nothing if the map fits
	}{
		{nations, stadium, ""},
		{united, stadium, ""},
		{modern, stadium, "Nations Forever oder United Forever"},
		{nations, head("challenge", "", "Island"), "United Forever (Umgebung Island)"},
		{united, head("challenge", "", "Island"), ""},
		{nations, head("map", "TMStadium", "Stadium"), "(2020)"},
		{nations, head("map", "TMCanyon@nadeo", "Canyon"), "ManiaPlanet"},
		{modern, head("map", "TMStadium", "Stadium"), ""},
		{modern, head("map", "TMCanyon@nadeo", "Canyon"), "ManiaPlanet"},
		{nations, head("replay", "", ""), "keine Map"},
		{nations, "x", "Map"},
		{nations, stadium + strings.Repeat("x", maxForeverTrack-len(stadium)-1), ""},
		{nations, stadium + strings.Repeat("x", maxForeverTrack-len(stadium)), "256 KB"},
		{modern, head("map", "TMStadium", "Stadium") + strings.Repeat("x", maxForeverTrack), ""},
	} {
		_ = root.WriteFile("a.Gbx", []byte(c.content), 0o600)
		err := c.r.check(root, "a.Gbx")
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v %.90q: %v, want %q", c.r, c.content, err, c.want)
		}
	}
}
