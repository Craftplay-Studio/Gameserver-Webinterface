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
	st, err := s.state()
	if err != nil || st.Current != "Eigene/A.Challenge.Gbx" || st.Maps[0].Name != "A & B" || st.Players[0].Name != "E$va" || st.Mode != "1" || st.Values[0].Value != "300" {
		t.Errorf("state %+v %v", st, err)
	}
	if o := otherTracks(tracks, st.Maps); fmt.Sprint(o) != "[B.Challenge.Gbx]" {
		t.Error("others", o)
	}
	*calls = nil
	if err := s.change(a, 1, proto.TrackAction{Action: "values", Values: map[string]string{"TimeAttackLimit": "90"}}); err != nil {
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
		if s.change(a, 1, bad) == nil {
			t.Error("accepted", bad)
		}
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
