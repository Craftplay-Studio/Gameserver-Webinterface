package slave

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// --- who is online ---

// players lists the players as far as the server tells without a command.
func (a *Agent) players(w http.ResponseWriter, _ *http.Request, id int64) {
	if a.busy(id) || a.runner.State(id) != proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft nicht")
		return
	}
	port, kind, password := a.query(id)
	if port <= 0 {
		reply(w, proto.PlayerList{})
		return
	}
	var out proto.PlayerList
	var err error
	switch kind {
	case "minecraft":
		var s minecraftStatus
		if s, err = askMinecraft(port, 2*time.Second); err == nil {
			out.Online = s.Players.Online
			for _, p := range s.Players.Sample {
				out.Players = append(out.Players, proto.Player{Name: p.Name})
			}
		}
	case "bedrock":
		out.Online, _ = a.bedrockPlayers(id)
		a.mu.Lock()
		for name := range a.playerLogs[id].online {
			out.Players = append(out.Players, proto.Player{Name: name})
		}
		a.mu.Unlock()
	case "fivem":
		out.Players, err = listFiveM(port, 2*time.Second)
		out.Online = len(out.Players)
	case "gamespy":
		var ok bool
		if out.Online, _, out.Players, ok = gamespyPlayers(port, time.Second); !ok {
			err = errors.New("keine Antwort")
		}
	case "trackmania":
		var t *trackServer
		if t, err = dialTrack(a.trackPort(id, port), password, true); err == nil {
			defer t.Close()
			out.Players, err = t.racers()
			out.Online = len(out.Players)
		}
	default:
		for _, host := range localAddresses() {
			if out.Players, err = a2sPlayers(net.JoinHostPort(host, strconv.Itoa(port)), time.Second); err == nil {
				out.Online = len(out.Players)
				break
			}
		}
	}
	if err != nil {
		fail(w, http.StatusConflict, "Der Server nennt seine Spieler gerade nicht")
		return
	}
	reply(w, out)
}

// racers lists the players with the login that Kick needs.
func (t *trackServer) racers() ([]proto.Player, error) {
	r, err := t.call("GetPlayerList", 250, 0)
	if err != nil {
		return nil, err
	}
	var out []proto.Player
	list, _ := r.([]any)
	for _, x := range list {
		p := asMap(x)
		// The new game lists the server itself with a flag for servers.
		if flags, _ := p["Flags"].(int); flags/100000%10 == 1 {
			continue
		}
		out = append(out, proto.Player{ID: text(p["Login"]), Name: trackName(text(p["NickName"]))})
	}
	return out, nil
}

// a2sPlayers asks for names and times with the Steam query A2S_PLAYER.
func a2sPlayers(addr string, timeout time.Duration) ([]proto.Player, error) {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	number := []byte("\xff\xff\xff\xff")
	buf := make([]byte, 64<<10)
	for range 3 {
		if _, err := c.Write(append([]byte("\xff\xff\xff\xffU"), number...)); err != nil {
			return nil, err
		}
		n, err := c.Read(buf)
		if err != nil {
			return nil, err
		}
		r := buf[:n]
		switch {
		case len(r) >= 9 && r[4] == 'A': // the server wants its number back first
			number = append([]byte{}, r[5:9]...)
		case len(r) >= 6 && r[4] == 'D':
			return parsePlayers(r[6:]), nil
		default:
			return nil, errors.New("unbekannte Antwort")
		}
	}
	return nil, errors.New("keine Antwort")
}

func parsePlayers(b []byte) []proto.Player {
	var out []proto.Player
	for len(b) > 1 {
		b = b[1:] // number of the player, always 0 in many games
		i := bytes.IndexByte(b, 0)
		if i < 0 || len(b) < i+9 {
			break
		}
		p := proto.Player{Name: clean(string(b[:i]))}
		if s := math.Float32frombits(binary.LittleEndian.Uint32(b[i+5:])); s > 0 && s < 1e8 {
			p.Seconds = int(s)
		}
		if p.Name != "" { // still connecting
			out = append(out, p)
		}
		b = b[i+9:]
	}
	return out
}

func listFiveM(port int, timeout time.Duration) ([]proto.Player, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/players.json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := localWeb.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var list []struct {
		ID, Ping int
		Name     string
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&list); err != nil {
		return nil, err
	}
	var out []proto.Player
	for _, p := range list {
		out = append(out, proto.Player{ID: strconv.Itoa(p.ID), Name: p.Name, Ping: p.Ping})
	}
	return out, nil
}

// --- commands with an answer ---

const maxAnswer = 256 << 10

// ask runs a command on the console and returns what the server printed.
func (a *Agent) ask(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.Console
	if !decode(w, r, &req) {
		return
	}
	if req.Line == "" || len(req.Line) > 500 || strings.ContainsAny(req.Line, "\r\n\x00") {
		fail(w, http.StatusBadRequest, "ungültiger Befehl")
		return
	}
	if a.busy(id) || a.runner.State(id) != proto.StateRunning {
		fail(w, http.StatusConflict, "Der Server läuft nicht")
		return
	}
	var answer string
	var err error
	if req.RCON != nil {
		answer, err = rconCommand(*req.RCON, req.Line)
	} else {
		answer, err = askTerminal(filepath.Join(a.logDir(id), "stdin"), filepath.Join(a.logDir(id), "server.log"), req.Line)
	}
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	reply(w, proto.Log{Lines: strings.Split(strings.TrimRight(clean(answer), "\n"), "\n")})
}

// askTerminal types a line and returns what appears in the log after it.
func askTerminal(stdin, logFile, line string) (string, error) {
	f, err := os.OpenFile(logFile, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", errors.New("Der Server hat noch keine Ausgabe")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("Der Server hat noch keine Ausgabe")
	}
	start := st.Size()
	if err := writeStdin(stdin, line); err != nil {
		return "", err
	}
	// Ready when nothing new came for a moment.
	size, quiet := start, 0
	for range 30 {
		time.Sleep(100 * time.Millisecond)
		if st, err = f.Stat(); err != nil {
			return "", err
		}
		if st.Size() != size {
			size, quiet = st.Size(), 0
		} else if quiet++; size > start && quiet >= 5 {
			break
		}
	}
	b := make([]byte, min(max(size-start, 0), maxAnswer))
	n, err := f.ReadAt(b, start)
	if err != nil && err != io.EOF {
		return "", err
	}
	return string(b[:n]), nil
}
