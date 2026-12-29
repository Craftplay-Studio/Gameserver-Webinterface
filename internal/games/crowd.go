package games

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Crowd is how the players of a game are listed, removed and told something
// through its console. {ID}, {STEAM} and {NAME} are the player, {TEXT} is the
// message.
// Several commands stand on lines of their own. What is empty, the game cannot do.
type Crowd struct {
	List  string // "" where the server tells without a command
	Kick  string
	Ban   string
	Unban string
	Say   string
	// Quiet says that the server may name all players without the command List.
	Quiet bool
	// Track goes through the remote control of Trackmania instead.
	Track bool

	parse func(lines []string) []proto.Player
	name  *regexp.Regexp // names that can go into a command, nil: only the ID does
}

var (
	plainName  = regexp.MustCompile(`^[\w.\-]{1,40}$`)
	quotedName = regexp.MustCompile("^[^\"\\\\;`$\\pC]{1,64}$")
	lineName   = regexp.MustCompile(`^[^\pC]{1,64}$`)
	playerID   = regexp.MustCompile(`^[\w:\[\]\-]{1,64}$`)
)

// Crowd returns nothing useful for games that cannot do any of it.
func (t Template) Crowd() Crowd {
	switch t.RCON {
	case "source":
		c := Crowd{List: "status", Kick: "kickid {ID}", Ban: "banid 0 \"{STEAM}\"\nwriteid\nkickid {ID}", Unban: "removeid \"{STEAM}\"\nwriteid", Say: "say {TEXT}", parse: sourcePlayers}
		if t.AppID == 730 {
			// Counter-Strike 2 shows no Steam ID here, so a ban cannot be found again.
			c.Ban, c.Unban = "", ""
		}
		if strings.Contains(t.Command, "hlds_run") || strings.Contains(t.Command, "svends_run") {
			c.Kick, c.Ban, c.Unban = "kick # {ID}", "banid 0 {STEAM} kick\nwriteid", "removeid {STEAM}\nwriteid"
		}
		return c
	case "ark":
		return Crowd{List: "ListPlayers", Kick: "KickPlayer {ID}", Ban: "BanPlayer {ID}", Unban: "UnbanPlayer {ID}", Say: "ServerChat {TEXT}", parse: arkPlayers}
	case "palworld":
		return Crowd{List: "ShowPlayers", Kick: "KickPlayer {ID}", Ban: "BanPlayer {ID}", Unban: "UnBanPlayer {ID}", Say: "Broadcast {TEXT_}", parse: palPlayers}
	case "rust":
		return Crowd{List: "playerlist", Kick: "kick {ID}", Ban: "banid {ID}\nserver.writecfg", Unban: "unban {ID}\nserver.writecfg", Say: "say {TEXT}", parse: rustPlayers}
	case "zomboid":
		return Crowd{List: "players", Kick: `kickuser "{NAME}"`, Ban: `banuser "{NAME}"`, Unban: `unbanuser "{NAME}"`, Say: `servermsg "{TEXT}"`, parse: dashPlayers, name: quotedName}
	case "bf2":
		return Crowd{List: "admin.listPlayers", Kick: "admin.kickPlayer {ID}", Ban: "admin.addKeyToBanList {STEAM} perm\nadmin.kickPlayer {ID}", Unban: "admin.removeKeyFromBanList {STEAM}", Say: `game.sayAll "{TEXT}"`, parse: bf2Players}
	case "trackmania":
		return Crowd{Kick: "kick", Ban: "ban", Unban: "unban", Say: "say", Track: true}
	}
	switch t.ID {
	case "minecraft", "paper":
		return Crowd{List: "list", Kick: "kick {NAME}", Ban: "ban {NAME}", Unban: "pardon {NAME}", Say: "say {TEXT}", Quiet: true, parse: minecraftPlayers, name: plainName}
	case "bedrock":
		return Crowd{Kick: `kick "{NAME}"`, Say: "say {TEXT}", name: quotedName}
	case "factorio":
		return Crowd{List: "/players online", Kick: "/kick {NAME}", Ban: "/ban {NAME}", Unban: "/unban {NAME}", Say: "{TEXT}", parse: factorioPlayers, name: plainName}
	case "terraria", "tmodloader":
		return Crowd{List: "playing", Kick: "kick {NAME}", Ban: "ban {NAME}", Say: "say {TEXT}", parse: terrariaPlayers, name: lineName}
	case "vintage":
		return Crowd{List: "/list clients", Kick: "/kick {NAME}", Say: "/announce {TEXT}", parse: vintagePlayers, name: plainName}
	case "cod4":
		return Crowd{List: "status", Kick: "clientkick {ID}", Ban: "banClient {ID}", Unban: "unban {STEAM}", Say: "say {TEXT}", parse: cod4Players}
	case "codwaw":
		return Crowd{List: "status", Kick: "clientkick {ID}", Say: "say {TEXT}", parse: wawPlayers}
	case "fivem", "redm":
		return Crowd{Kick: "clientkick {ID} Kick", Say: "say {TEXT}"}
	}
	return Crowd{}
}

// Parse reads the answer to List.
func (c Crowd) Parse(lines []string) []proto.Player {
	if c.parse == nil {
		return nil
	}
	out := c.parse(lines)
	slices.SortStableFunc(out, func(a, b proto.Player) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

// Commands fills in a player. Names come from strangers, so a name with
// characters that mean something to the console is refused.
func (c Crowd) Commands(what string, p proto.Player) ([]string, error) {
	if what == "" {
		return nil, errors.New("Das kann dieses Spiel nicht.")
	}
	if strings.Contains(what, "{ID}") && !playerID.MatchString(p.ID) {
		return nil, errors.New("Dieser Spieler hat noch keine Kennung. Bitte gleich noch einmal versuchen.")
	}
	if strings.Contains(what, "{STEAM}") && !playerID.MatchString(p.Steam) {
		return nil, errors.New("Dieser Spieler hat keine Steam-ID, zum Beispiel weil er ein Bot ist.")
	}
	if strings.Contains(what, "{NAME}") && (c.name == nil || !c.name.MatchString(p.Name)) {
		return nil, errors.New("Der Name dieses Spielers enthält Zeichen, die hier nicht gehen.")
	}
	return strings.Split(strings.NewReplacer("{ID}", p.ID, "{STEAM}", p.Steam, "{NAME}", p.Name).Replace(what), "\n"), nil
}

// Message is the command that shows a text to everybody.
func (c Crowd) Message(text string) string {
	text = strings.NewReplacer(`"`, "'", ";", ",", "\n", " ", "\r", " ").Replace(text)
	return strings.NewReplacer("{TEXT}", text, "{TEXT_}", strings.ReplaceAll(text, " ", "_")).Replace(c.Say)
}

var (
	// # 12 "Name" STEAM_1:0:123 05:12 50 0 active, CS:GO has a second number
	sourceLine = regexp.MustCompile(`^#\s*(\d+)\s+(?:\d+\s+)?"(.*)"\s+(\S+)\s+(?:([\d:]+)\s+(\d+)\s)?`)
	// # 1 "Name" 12 STEAM_0:0:123 0 05:12 50 0, the first Half-Life engine
	goldLine = regexp.MustCompile(`^#\s*\d+\s+"(.*)"\s+(\d+)\s+(\S+)\s+-?\d+\s+([\d:]+)\s+(\d+)\s`)
	// 2 00:20 16 0 active 786432 1.2.3.4:5000 'Name'
	cs2Line = regexp.MustCompile(`^\s*(\d+)\s+([\d:]+)\s+(\d+)\s+\d+\s+active\s+\d+\s*\S+\s+'(.*)'$`)
)

func seconds(s string) int {
	n := 0
	for _, x := range strings.Split(s, ":") {
		v, _ := strconv.Atoi(x)
		n = n*60 + v
	}
	return n
}

func sourcePlayers(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		var p proto.Player
		var id string
		if m := goldLine.FindStringSubmatch(l); m != nil {
			p, id = proto.Player{ID: m[2], Name: m[1], Seconds: seconds(m[4])}, m[3]
			p.Ping, _ = strconv.Atoi(m[5])
		} else if m := sourceLine.FindStringSubmatch(l); m != nil {
			p, id = proto.Player{ID: m[1], Name: m[2], Seconds: seconds(m[4])}, m[3]
			p.Ping, _ = strconv.Atoi(m[5])
		} else if m := cs2Line.FindStringSubmatch(l); m != nil {
			p = proto.Player{ID: m[1], Name: m[4], Seconds: seconds(m[2])}
			p.Ping, _ = strconv.Atoi(m[3])
		} else {
			continue
		}
		if strings.HasPrefix(id, "STEAM_") || strings.HasPrefix(id, "[U:") {
			p.Steam = id
		}
		out = append(out, p)
	}
	return out
}

var arkLine = regexp.MustCompile(`^\s*\d+\.\s+(.*), ([0-9a-f]{16,40})\s*$`)

func arkPlayers(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		if m := arkLine.FindStringSubmatch(l); m != nil {
			out = append(out, proto.Player{ID: m[2], Name: m[1]})
		}
	}
	return out
}

// palPlayers reads name,playeruid,steamid. The name can hold commas.
func palPlayers(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		f := strings.Split(strings.TrimSpace(l), ",")
		if len(f) < 3 || f[0] == "name" && f[1] == "playeruid" {
			continue
		}
		out = append(out, proto.Player{ID: f[len(f)-1], Name: strings.Join(f[:len(f)-2], ",")})
	}
	return out
}

func rustPlayers(lines []string) []proto.Player {
	all := strings.Join(lines, "\n")
	var out []proto.Player
	// Other output can stand before the list.
	for i := 0; i < len(all); i++ {
		if all[i] != '[' {
			continue
		}
		var list []struct {
			SteamID, DisplayName   string
			Ping, ConnectedSeconds int
		}
		if json.NewDecoder(strings.NewReader(all[i:])).Decode(&list) != nil {
			continue
		}
		for _, p := range list {
			out = append(out, proto.Player{ID: p.SteamID, Name: p.DisplayName, Ping: p.Ping, Seconds: p.ConnectedSeconds})
		}
		return out
	}
	return nil
}

// dashPlayers reads a list of "-name" behind a line that ends with a colon.
func dashPlayers(lines []string) []proto.Player {
	var out []proto.Player
	on := false
	for _, l := range lines {
		if strings.Contains(l, "Players connected") {
			on, out = true, nil
		} else if n, ok := strings.CutPrefix(strings.TrimSpace(l), "-"); on && ok && n != "" {
			out = append(out, proto.Player{Name: n})
		} else if on && len(out) > 0 {
			break
		}
	}
	return out
}

var minecraftList = regexp.MustCompile(`There are \d+(?: of a max(?: of)? |/)\d+ players online:(.*)$`)

func minecraftPlayers(lines []string) []proto.Player {
	for i, l := range lines {
		m := minecraftList.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		names := m[1]
		if strings.TrimSpace(names) == "" && i+1 < len(lines) { // before 1.13 on the next line
			if _, names, _ = strings.Cut(lines[i+1], "]: "); names == "" {
				return nil
			}
		}
		var out []proto.Player
		for n := range strings.SplitSeq(names, ",") {
			// Plugins write a rank before the name.
			f := strings.Fields(n)
			if len(f) > 0 && plainName.MatchString(f[len(f)-1]) {
				out = append(out, proto.Player{Name: f[len(f)-1]})
			}
		}
		return out
	}
	return nil
}

var factorioLine = regexp.MustCompile(`^\s+([\w.\-]+)(?: \(online\))?\s*$`)

func factorioPlayers(lines []string) []proto.Player {
	var out []proto.Player
	on := false
	for _, l := range lines {
		if strings.Contains(l, "layers (") {
			on = true
		} else if m := factorioLine.FindStringSubmatch(l); on && m != nil {
			out = append(out, proto.Player{Name: m[1]})
		}
	}
	return out
}

var terrariaLine = regexp.MustCompile(`^(?:: )?(.+) \([\d.:\[\]a-fA-F]+:\d+\)\s*$`)

func terrariaPlayers(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		if m := terrariaLine.FindStringSubmatch(l); m != nil {
			out = append(out, proto.Player{Name: m[1]})
		}
	}
	return out
}

var vintageLine = regexp.MustCompile(`\[\d+\] ([\w.\-]+) \S*:\d+`)

func vintagePlayers(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		if m := vintageLine.FindStringSubmatch(l); m != nil {
			out = append(out, proto.Player{Name: m[1]})
		}
	}
	return out
}

// num score ping guid name lastmsg address qport rate. CoD4x writes a player ID
// and a Steam ID instead of the guid. A ^7 ends the name and its colors.
var (
	cod4Line = regexp.MustCompile(`^\s*(\d+)\s+-?\d+\s+(\d+|[A-Z]{4})\s+(\S+)\s+\S+\s+(\S.*)\^7\s+-?\d+\s+\S+\s+-?\d+\s+\d+\s*$`)
	wawLine  = regexp.MustCompile(`^\s*(\d+)\s+-?\d+\s+(\d+|[A-Z]{4})\s+(\S+)\s+(\S.*)\^7(?:\s+-?\d+){1,2}\s+\S+\s+-?\d+\s+\d+\s*$`)
)

var quakeColor = regexp.MustCompile(`\^\d`)

func cod4Players(lines []string) []proto.Player { return codPlayers(cod4Line, lines) }
func wawPlayers(lines []string) []proto.Player  { return codPlayers(wawLine, lines) }

func codPlayers(line *regexp.Regexp, lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		if m := line.FindStringSubmatch(l); m != nil {
			p := proto.Player{ID: m[1], Name: quakeColor.ReplaceAllString(m[4], "")}
			p.Ping, _ = strconv.Atoi(m[2])
			if len(m[3]) > 1 {
				p.Steam = m[3]
			}
			out = append(out, p)
		}
	}
	return out
}

var (
	bf2Line = regexp.MustCompile(`^Id:\s*(\d+) - (.*) is remote ip: `)
	bf2Hash = regexp.MustCompile(`^\s+CD-key hash: ([0-9a-fA-F]{8,64})\s*$`)
)

// bf2Players leaves out the bots, which cannot be kicked.
func bf2Players(lines []string) []proto.Player {
	var out []proto.Player
	for _, l := range lines {
		if m := bf2Line.FindStringSubmatch(l); m != nil {
			out = append(out, proto.Player{ID: m[1], Name: m[2]})
		} else if m := bf2Hash.FindStringSubmatch(l); m != nil && len(out) > 0 {
			out[len(out)-1].Steam = m[1]
		}
	}
	return out
}
