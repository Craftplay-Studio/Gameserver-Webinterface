package slave

import (
	"bufio"
	"bytes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// localAddresses are where a game server on this machine may listen. Some bind
// only to the public address and not to 127.0.0.1.
func localAddresses() []string {
	out := []string{"127.0.0.1"}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && len(out) < 4 {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// --- Steam server query (A2S_INFO) ---

var a2sInfo = []byte("\xff\xff\xff\xffTSource Engine Query\x00")

// queryPlayers asks a game server how full it is.
func queryPlayers(port int, timeout time.Duration) (players, slots int, ok bool) {
	for _, host := range localAddresses() {
		if p, m, err := a2s(net.JoinHostPort(host, strconv.Itoa(port)), timeout); err == nil {
			return p, m, true
		}
	}
	return 0, 0, false
}

func a2s(addr string, timeout time.Duration) (int, int, error) {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return 0, 0, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	req := a2sInfo
	buf := make([]byte, 4096)
	for range 3 {
		if _, err := c.Write(req); err != nil {
			return 0, 0, err
		}
		n, err := c.Read(buf)
		if err != nil {
			return 0, 0, err
		}
		r := buf[:n]
		switch {
		case len(r) >= 9 && r[4] == 'A': // the server wants its number back first
			req = append(append([]byte{}, a2sInfo...), r[5:9]...)
		case len(r) > 6 && r[4] == 'I':
			return parseInfo(r[6:])
		default:
			return 0, 0, errors.New("unbekannte Antwort")
		}
	}
	return 0, 0, errors.New("keine Antwort")
}

// --- Quake 3 and its relatives, like the older Call of Duty ---

func quakePlayers(port int, timeout time.Duration) (players, slots int, ok bool) {
	for _, host := range localAddresses() {
		c, err := net.DialTimeout("udp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
		if err != nil {
			continue
		}
		_ = c.SetDeadline(time.Now().Add(timeout))
		buf, n := make([]byte, 16384), 0
		if _, err = c.Write([]byte("\xff\xff\xff\xffgetstatus")); err == nil {
			n, err = c.Read(buf)
		}
		c.Close()
		if err == nil {
			if p, m, good := parseQuake(string(buf[:n])); good {
				return p, m, true
			}
		}
	}
	return 0, 0, false
}

// parseQuake reads \key\value pairs and behind them a line for each player.
func parseQuake(s string) (players, slots int, ok bool) {
	head, rest, _ := strings.Cut(s, "\n")
	if head != "\xff\xff\xff\xffstatusResponse" {
		return 0, 0, false
	}
	info, list, _ := strings.Cut(rest, "\n")
	f := strings.Split(strings.TrimPrefix(info, "\\"), "\\")
	for i := 0; i+1 < len(f); i += 2 {
		if strings.EqualFold(f[i], "sv_maxclients") {
			slots, _ = strconv.Atoi(f[i+1])
		}
	}
	return strings.Count(strings.TrimRight(list, "\n\x00")+"\n", "\"\n"), slots, true
}

// --- GameSpy, like the older Battlefield ---

func gamespyPlayers(port int, timeout time.Duration) (players, slots int, names []proto.Player, ok bool) {
	for _, host := range localAddresses() {
		// The first version of the protocol, then the one of Battlefield 2.
		for _, ask := range []string{"\\status\\", "\xfe\xfd\x00\x01\x02\x03\x04\xff\xff\xff\x01"} {
			if players, slots, names, ok = parseGameSpy(askGameSpy(net.JoinHostPort(host, strconv.Itoa(port)), ask, timeout)); ok {
				return
			}
		}
	}
	return
}

// askGameSpy returns all packets of an answer.
func askGameSpy(addr, ask string, timeout time.Duration) string {
	c, err := net.DialTimeout("udp", addr, timeout)
	if err != nil {
		return ""
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	if _, err := c.Write([]byte(ask)); err != nil {
		return ""
	}
	var all strings.Builder
	buf := make([]byte, 16384)
	for all.Len() < 1<<18 {
		n, err := c.Read(buf)
		if err != nil {
			break
		}
		all.Write(buf[:n])
		_ = c.SetDeadline(time.Now().Add(50 * time.Millisecond))
	}
	return all.String()
}

var gamespyName = regexp.MustCompile(`\\player(?:name)?_\d+\\([^\\]*)`)

// parseGameSpy reads \key\value pairs, or the same with zero bytes.
func parseGameSpy(s string) (players, slots int, names []proto.Player, ok bool) {
	value := func(key string) (int, bool) {
		for _, sep := range []string{"\\", "\x00"} {
			if _, rest, ok := strings.Cut(s, sep+key+sep); ok {
				v, _, _ := strings.Cut(rest, sep)
				n, err := strconv.Atoi(v)
				return n, err == nil
			}
		}
		return 0, false
	}
	players, ok = value("numplayers")
	slots, _ = value("maxplayers")
	for _, m := range gamespyName.FindAllStringSubmatch(s, -1) {
		names = append(names, proto.Player{Name: clean(m[1])})
	}
	return
}

// parseInfo reads players and slots behind name, map, folder, game and app ID.
func parseInfo(b []byte) (int, int, error) {
	for range 4 {
		i := bytes.IndexByte(b, 0)
		if i < 0 {
			return 0, 0, errors.New("unvollständige Antwort")
		}
		b = b[i+1:]
	}
	if len(b) < 4 {
		return 0, 0, errors.New("unvollständige Antwort")
	}
	return int(b[2]), int(b[3]), nil
}

// --- Source RCON ---

const (
	rconAuth    = 3
	rconExec    = 2
	rconAuthOK  = 2
	rconValue   = 0
	rconMaxSize = 1 << 16
)

func rconWrite(w io.Writer, id, kind int32, body string) error {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(body)+10))
	b = binary.LittleEndian.AppendUint32(b, uint32(id))
	b = binary.LittleEndian.AppendUint32(b, uint32(kind))
	_, err := w.Write(append(append(b, body...), 0, 0))
	return err
}

func rconRead(r io.Reader) (id, kind int32, body string, err error) {
	var size int32
	if err = binary.Read(r, binary.LittleEndian, &size); err != nil {
		return
	}
	if size < 10 || size > rconMaxSize {
		err = errors.New("unbekannte Antwort")
		return
	}
	b := make([]byte, size)
	if _, err = io.ReadFull(r, b); err != nil {
		return
	}
	id = int32(binary.LittleEndian.Uint32(b))
	kind = int32(binary.LittleEndian.Uint32(b[4:]))
	return id, kind, string(bytes.TrimRight(b[8:], "\x00")), nil
}

// rconCommand runs one command on a server on this machine and returns its
// answer.
func rconCommand(r proto.RCON, line string) (string, error) {
	var c net.Conn
	var err error
	for _, host := range localAddresses() {
		if c, err = net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(r.Port)), 2*time.Second); err == nil {
			break
		}
	}
	if err != nil {
		return "", errors.New("Die Server-Konsole (RCON) antwortet noch nicht. Läuft der Server schon vollständig? Sonst einmal neu starten")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(6 * time.Second))
	if r.Kind == "bf2" {
		return rconBF2(c, r.Password, line)
	}
	if err := rconWrite(c, 1, rconAuth, r.Password); err != nil {
		return "", err
	}
	for {
		id, kind, _, err := rconRead(c)
		if err != nil {
			return "", errors.New("RCON-Anmeldung ohne Antwort")
		}
		if kind == rconAuthOK {
			if id == -1 {
				return "", errors.New("Der Server lehnt das RCON-Passwort ab, bitte einmal neu starten")
			}
			break
		}
	}
	if err := rconWrite(c, 2, rconExec, line); err != nil {
		return "", err
	}
	var out bytes.Buffer
	for out.Len() < rconMaxSize {
		id, kind, body, err := rconRead(c)
		if err != nil {
			break // no more packets
		}
		if id == 2 && kind == rconValue {
			out.WriteString(body)
			// Long answers come in several packets; wait briefly for the next.
			_ = c.SetDeadline(time.Now().Add(400 * time.Millisecond))
		}
	}
	return out.String(), nil
}

// rconBF2 talks to the remote console of Battlefield 2. A \x02 before a command
// makes the answer end with \x04.
func rconBF2(c net.Conn, password, line string) (string, error) {
	in := bufio.NewReader(io.LimitReader(c, rconMaxSize))
	var seed string
	for {
		l, err := in.ReadString('\n')
		if err != nil {
			return "", errors.New("RCON-Anmeldung ohne Antwort")
		}
		if l == "\n" {
			break
		}
		if _, s, ok := strings.Cut(l, "seed: "); ok {
			seed = strings.TrimSpace(s)
		}
	}
	ask := func(line string) (string, error) {
		if _, err := io.WriteString(c, "\x02"+line+"\n"); err != nil {
			return "", err
		}
		answer, err := in.ReadString('\x04')
		return strings.TrimRight(answer, "\x04\n"), err
	}
	answer, err := ask(fmt.Sprintf("login %x", md5.Sum([]byte(seed+password))))
	if err != nil || !strings.Contains(answer, "successful") {
		return "", errors.New("Der Server lehnt das RCON-Passwort ab, bitte einmal neu starten")
	}
	return ask("exec " + line)
}
