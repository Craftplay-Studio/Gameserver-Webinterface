package slave

import (
	"net"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func TestQueryPlayersWithChallenge(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		b := make([]byte, 2000)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if n == len(a2sInfo) { // first ask for the challenge
				_, _ = c.WriteTo([]byte("\xff\xff\xff\xffA1234"), from)
				continue
			}
			_, _ = c.WriteTo([]byte("\xff\xff\xff\xffI\x11Name\x00Map\x00ark\x00ARK\x00\x00\x00\x03\x46\x00"), from)
		}
	}()
	p, m, ok := queryPlayers(c.LocalAddr().(*net.UDPAddr).Port, time.Second)
	if !ok || p != 3 || m != 70 {
		t.Fatal(p, m, ok)
	}
}

func TestRCON(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _, pw, _ := rconRead(c)
			if pw != "geheim" {
				_ = rconWrite(c, -1, rconAuthOK, "")
				c.Close()
				continue
			}
			_ = rconWrite(c, 1, rconValue, "")
			_ = rconWrite(c, 1, rconAuthOK, "")
			_, _, cmd, _ := rconRead(c)
			_ = rconWrite(c, 2, rconValue, "Antwort auf "+cmd+"\n")
			_ = rconWrite(c, 2, rconValue, "zweites Paket")
			c.Close()
		}
	}()
	port := l.Addr().(*net.TCPAddr).Port
	got, err := rconCommand(proto.RCON{Port: port, Password: "geheim"}, "ListPlayers")
	if err != nil || got != "Antwort auf ListPlayers\nzweites Paket" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := rconCommand(proto.RCON{Port: port, Password: "falsch"}, "x"); err == nil {
		t.Fatal("wrong password accepted")
	}
}

func TestCleanTerminalOutput(t *testing.T) {
	if got := clean("\x1b]0;title\x07\x1b[31mrot\x1b[0m\r\nzwei\rdrei\x1b[2K"); got != "rot\nzwei\ndrei" {
		t.Fatalf("%q", got)
	}
}
