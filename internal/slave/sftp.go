package slave

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// The SFTP server. Its users exist only here and not in Linux: there is no
// shell, no forwarding, and nothing except the folders of their own servers.

const (
	sftpTries     = 10 // wrong passwords per address
	sftpBlock     = 15 * time.Minute
	sftpHandshake = 20 * time.Second
	sftpIdle      = 30 * time.Minute
	sftpPending   = 40 // connections without login
	sftpPerUser   = 20 // FileZilla opens several
)

type sftpServer struct {
	mu       sync.Mutex
	users    []proto.SFTPUser
	port     int // 0 = off
	listener net.Listener
	conns    map[*sftpConn]bool
	fails    map[netip.Prefix][]time.Time
	apply    sync.Mutex // one change at a time
	pending  chan struct{}
}

type sftpConn struct {
	conn net.Conn
	user string
}

func (a *Agent) sftpFile() string { return filepath.Join(a.cfg.State, "sftp.json") }

// sftpKey is the key by which clients recognise this slave.
func (a *Agent) sftpKey() (ssh.Signer, error) {
	file := filepath.Join(a.cfg.State, "sftp_key")
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		block, err := ssh.MarshalPrivateKey(k, "")
		if err != nil {
			return nil, err
		}
		b = pem.EncodeToMemory(block)
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(b)
}

// ResumeSFTP starts the server again with what the master said last.
func (a *Agent) ResumeSFTP() {
	var c proto.SFTP
	b, err := os.ReadFile(a.sftpFile())
	if err != nil {
		return
	}
	if err = json.Unmarshal(b, &c); err == nil {
		err = a.applySFTP(c)
	}
	if err != nil {
		log.Printf("SFTP: %v", err)
	}
}

func (a *Agent) setSFTP(w http.ResponseWriter, r *http.Request) {
	var c proto.SFTP
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&c); err != nil || c.Port < 0 || c.Port > 65535 {
		fail(w, http.StatusBadRequest, "ungültige Anfrage")
		return
	}
	k, err := a.sftpKey()
	if err == nil {
		err = a.applySFTP(c)
	}
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	reply(w, proto.SFTPState{Fingerprint: ssh.FingerprintSHA256(k.PublicKey()), Own: true})
}

func (a *Agent) applySFTP(c proto.SFTP) error {
	s := &a.sftp
	s.apply.Lock()
	defer s.apply.Unlock()

	// First the rights, so that they count even if the port does not work.
	s.mu.Lock()
	old := s.users
	s.users = c.Users
	for conn := range s.conns {
		if c.Port == 0 || lostAccess(findUser(old, conn.user), findUser(c.Users, conn.user)) {
			conn.conn.Close()
		}
	}
	port := s.port
	s.mu.Unlock()
	b, _ := json.Marshal(c)
	if err := os.WriteFile(a.sftpFile(), b, 0o600); err != nil {
		return err
	}
	if c.Port == port {
		return nil
	}

	var l net.Listener
	if c.Port != 0 {
		signer, err := a.sftpKey()
		if err != nil {
			return err
		}
		if l, err = net.Listen("tcp", ":"+strconv.Itoa(c.Port)); err != nil {
			if c.Port < 1024 {
				return fmt.Errorf("Port %d ist belegt oder für den Slave nicht erlaubt. Nimm bitte einen ab 1024, zum Beispiel 2022", c.Port)
			}
			return fmt.Errorf("Port %d ist auf diesem Slave schon belegt", c.Port)
		}
		go a.serveSFTP(l, signer)
		log.Printf("SFTP läuft auf Port %d", c.Port)
	}
	s.mu.Lock()
	before := s.listener
	s.listener, s.port = l, c.Port
	s.mu.Unlock()
	if before != nil {
		before.Close()
	}
	return nil
}

func findUser(users []proto.SFTPUser, name string) *proto.SFTPUser {
	for i := range users {
		if strings.EqualFold(users[i].Name, name) {
			return &users[i]
		}
	}
	return nil
}

// lostAccess reports whether open connections must end. New servers are no
// reason for that.
func lostAccess(before, now *proto.SFTPUser) bool {
	if now == nil || before == nil || before.Hash != now.Hash {
		return true
	}
	return slices.ContainsFunc(before.Servers, func(s proto.SFTPServer) bool { return !hasServer(now, s.ID) })
}

func hasServer(u *proto.SFTPUser, id int64) bool {
	return slices.ContainsFunc(u.Servers, func(s proto.SFTPServer) bool { return s.ID == id })
}

// servers are the servers of a user at this moment.
func (s *sftpServer) servers(user string) []proto.SFTPServer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u := findUser(s.users, user); u != nil {
		return u.Servers
	}
	return nil
}

// source is the address that is blocked. One customer has a whole /64 in IPv6.
func source(addr net.Addr) netip.Prefix {
	p, err := netip.ParseAddrPort(addr.String())
	if err != nil {
		return netip.Prefix{}
	}
	ip := p.Addr().Unmap().WithZone("")
	bits := 32
	if ip.Is6() {
		bits = 64
	}
	out, _ := ip.Prefix(bits)
	return out
}

func (s *sftpServer) blocked(from netip.Prefix) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := time.Now().Add(-sftpBlock)
	s.fails[from] = slices.DeleteFunc(s.fails[from], func(t time.Time) bool { return t.Before(old) })
	n := len(s.fails[from])
	if n == 0 {
		delete(s.fails, from)
	}
	return n >= sftpTries
}

func (s *sftpServer) failed(from netip.Prefix) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.fails) > 10000 { // forget the old ones
		old := time.Now().Add(-sftpBlock)
		for k, v := range s.fails {
			if v[len(v)-1].Before(old) {
				delete(s.fails, k)
			}
		}
	}
	s.fails[from] = append(s.fails[from], time.Now())
	if len(s.fails[from]) == sftpTries {
		log.Printf("SFTP: %s ist nach %d falschen Passwörtern gesperrt", from.Addr(), sftpTries)
	}
}

// noSFTPUser keeps the time of a login the same for unknown names.
var noSFTPUser = proto.HashSFTP("dummy-password")

// sftpChecks limits how much of the CPU wrong passwords can use.
var sftpChecks = make(chan struct{}, 2)

func (s *sftpServer) login(user, password string) (string, bool) {
	s.mu.Lock()
	name, hash := "", noSFTPUser
	if u := findUser(s.users, user); u != nil {
		name, hash = u.Name, u.Hash
	}
	s.mu.Unlock()
	sftpChecks <- struct{}{}
	defer func() { <-sftpChecks }()
	return name, proto.CheckSFTP(hash, password) && name != ""
}

func (a *Agent) serveSFTP(l net.Listener, signer ssh.Signer) {
	s := &a.sftp
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		from := source(c.RemoteAddr())
		if s.blocked(from) {
			c.Close()
			continue
		}
		select {
		case s.pending <- struct{}{}:
			go a.handleSFTP(c, from, signer)
		default:
			c.Close()
		}
	}
}

// idleConn ends connections nobody uses.
type idleConn struct{ net.Conn }

func (c idleConn) Read(b []byte) (int, error) {
	_ = c.SetDeadline(time.Now().Add(sftpIdle))
	return c.Conn.Read(b)
}

func (c idleConn) Write(b []byte) (int, error) {
	_ = c.SetDeadline(time.Now().Add(sftpIdle))
	return c.Conn.Write(b)
}

func (a *Agent) handleSFTP(raw net.Conn, from netip.Prefix, signer ssh.Signer) {
	s := &a.sftp
	defer raw.Close()
	late := time.AfterFunc(sftpHandshake, func() { raw.Close() })
	cfg := &ssh.ServerConfig{MaxAuthTries: 4, ServerVersion: "SSH-2.0-gsw",
		PasswordCallback: func(m ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if s.blocked(from) {
				return nil, errors.New("blocked")
			}
			name, ok := s.login(m.User(), string(pw))
			if !ok {
				s.failed(from)
				return nil, errors.New("wrong password")
			}
			return &ssh.Permissions{Extensions: map[string]string{"user": name}}, nil
		}}
	cfg.AddHostKey(signer)
	sc, chans, reqs, err := ssh.NewServerConn(idleConn{raw}, cfg)
	late.Stop()
	<-s.pending
	if err != nil {
		return
	}
	conn := &sftpConn{raw, sc.Permissions.Extensions["user"]}
	if !s.register(conn) {
		return
	}
	defer func() {
		s.mu.Lock()
		delete(s.conns, conn)
		s.mu.Unlock()
	}()
	log.Printf("SFTP: %s von %s angemeldet", conn.user, from.Addr())
	go ssh.DiscardRequests(reqs)
	open := make(chan struct{}, 10)
	for n := range chans {
		if n.ChannelType() != "session" {
			_ = n.Reject(ssh.Prohibited, "only SFTP")
			continue
		}
		select {
		case open <- struct{}{}:
		default:
			_ = n.Reject(ssh.ResourceShortage, "too many channels")
			continue
		}
		ch, requests, err := n.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { <-open }()
			a.sftpSession(ch, requests, conn.user)
		}()
	}
}

// register keeps a connection, unless the access ended during the login.
func (s *sftpServer) register(c *sftpConn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for other := range s.conns {
		if other.user == c.user {
			n++
		}
	}
	if n >= sftpPerUser || findUser(s.users, c.user) == nil || s.listener == nil {
		return false
	}
	s.conns[c] = true
	return true
}

func (a *Agent) sftpSession(ch ssh.Channel, requests <-chan *ssh.Request, user string) {
	defer ch.Close()
	for r := range requests {
		var sub struct{ Name string }
		ok := r.Type == "subsystem" && ssh.Unmarshal(r.Payload, &sub) == nil && sub.Name == "sftp"
		_ = r.Reply(ok, nil)
		if !ok {
			continue // no shell and no commands
		}
		go ssh.DiscardRequests(requests)
		fs := &sftpFS{a, user}
		srv := sftp.NewRequestServer(ch, sftp.Handlers{FileGet: fs, FilePut: fs, FileCmd: fs, FileList: fs})
		_ = srv.Serve()
		_ = srv.Close()
		return
	}
}
