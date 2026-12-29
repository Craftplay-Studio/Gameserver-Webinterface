package games

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestCrowdAnswers(t *testing.T) {
	for _, c := range []struct {
		game, answer string
		want         []proto.Player
	}{
		{"css", `status
hostname: x
# userid name uniqueid connected ping loss state adr
# 3 "Anna "the" 1st" STEAM_1:0:123 1:05:12 50 0 active 1.2.3.4:27005
# 4 "Bot" BOT active`, []proto.Player{{ID: "3", Steam: "STEAM_1:0:123", Name: `Anna "the" 1st`, Ping: 50, Seconds: 3912}, {ID: "4", Name: "Bot"}}},
		{"csgo", `# 2 1 "Ben" STEAM_1:1:9 05:12 40 0 active 196608 1.2.3.4:27005`, []proto.Player{{ID: "2", Steam: "STEAM_1:1:9", Name: "Ben", Ping: 40, Seconds: 312}}},
		{"cs", `#      name userid uniqueid frag time ping loss adr
# 1 "Cleo" 7 STEAM_0:0:5   3 01:23   20    0 1.2.3.4:27005
1 users`, []proto.Player{{ID: "7", Steam: "STEAM_0:0:5", Name: "Cleo", Ping: 20, Seconds: 83}}},
		{"cs2", `  id     time ping loss      state   rate adr name
65535 [NoChan]    0    0 challenging      0unknown ''
    2    00:20   16    0     active 786432 1.2.3.4:5000 'Dora'`, []proto.Player{{ID: "2", Name: "Dora", Ping: 16, Seconds: 20}}},
		{"ark", "0. Ed, the 2nd, 76561198000000001 \n1. Flo, 0002aabbccddeeff0011223344556677", []proto.Player{{ID: "76561198000000001", Name: "Ed, the 2nd"}, {ID: "0002aabbccddeeff0011223344556677", Name: "Flo"}}},
		{"ark", "No Players Connected", nil},
		{"palworld", "name,playeruid,steamid\nGi, x,123,steam_7656", []proto.Player{{ID: "steam_7656", Name: "Gi, x"}}},
		{"rust", "[Info] hallo\n[\n {\"SteamID\":\"7656\",\"DisplayName\":\"Hu\",\"Ping\":20,\"ConnectedSeconds\":60}\n]\nmore", []proto.Player{{ID: "7656", Name: "Hu", Ping: 20, Seconds: 60}}},
		{"zomboid", "LOG  : General > Players connected (2): \n-Ida\n-Jo K\n\nLOG", []proto.Player{{Name: "Ida"}, {Name: "Jo K"}}},
		{"paper", "[12:00:00 INFO]: There are 2 of a max of 20 players online: [Admin] Kim, .Leo", []proto.Player{{Name: ".Leo"}, {Name: "Kim"}}},
		{"minecraft", "[12:00:00] [Server thread/INFO]: There are 1/20 players online:\n[12:00:00] [Server thread/INFO]: Mia", []proto.Player{{Name: "Mia"}}},
		{"minecraft", "[12:00:00] [Server thread/INFO]: There are 0 of a max of 20 players online: ", nil},
		{"factorio", "/players online\nOnline players (1):\n  Nico (online)", []proto.Player{{Name: "Nico"}}},
		{"terraria", ": Olga P (1.2.3.4:5555)\n1 player connected.", []proto.Player{{Name: "Olga P"}}},
		{"cod4", `status
num score ping playerid            steamid           name                             lastmsg address                                              qport rate
--- ----- ---- ------------------- ----------------- -------------------------------- ------- ---------------------------------------------------- ----- -----
  0     0    0 0                   0                 bot0^7                                   0 bot                                                  48881 100000
  1    15   48 2310346613000000001 76561198000000001 ^1Anna 7^7                              50 1.2.3.4:28960                                        38711 25000`, []proto.Player{{ID: "1", Steam: "2310346613000000001", Name: "Anna 7", Ping: 48}, {ID: "0", Name: "bot0"}}},
		{"codwaw", `map: mp_airfield
num score ping guid   name            lastmsg address               qport rate
--- ----- ---- ---------- --------------- ------- --------------------- ------ -----
  2     5   45 1234567890 Ben 3^7                 0 1.2.3.4:28960         12345 25000`, []proto.Player{{ID: "2", Steam: "1234567890", Name: "Ben 3", Ping: 45}}},
		{"bf2", "Id:  1 - Anna is remote ip: 1.2.3.4:5000 ->\n         CD-key hash: 0123456789abcdef0123456789abcdef\nId:255 - D. Aberin is remote  is an AI bot.", []proto.Player{{ID: "1", Steam: "0123456789abcdef0123456789abcdef", Name: "Anna"}}},
		{"vintage", "[Server Notification] List of online Players\n[1] Paul [::ffff:1.2.3.4]:5555", []proto.Player{{Name: "Paul"}}},
	} {
		g, _ := ByID(c.game)
		if got := g.Crowd().Parse(strings.Split(c.answer, "\n")); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.game, got, c.want)
		}
	}
}

func TestCrowdRefusesNames(t *testing.T) {
	for game, name := range map[string]string{"minecraft": "a\nstop", "paper": "a b", "zomboid": `x" -r "`, "terraria": "a\nexit", "factorio": "a;b"} {
		g, _ := ByID(game)
		if out, err := g.Crowd().Commands(g.Crowd().Kick, proto.Player{Name: name}); err == nil {
			t.Error(game, out)
		}
	}
	g, _ := ByID("css")
	if out, err := g.Crowd().Commands(g.Crowd().Ban, proto.Player{ID: "4", Name: "Bot"}); err == nil {
		t.Error(out)
	}
	if m := g.Crowd().Message("a\"; quit\nb"); m != "say a', quit b" {
		t.Error(m)
	}
}
