package master

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// folders logs in by SFTP and lists what the user sees.
func folders(addr, user, pw string) ([]string, error) {
	c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.Password(pw)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	s, err := sftp.NewClient(c)
	if err != nil {
		return nil, err
	}
	l, err := s.ReadDir("/")
	var out []string
	for _, i := range l {
		out = append(out, i.Name())
	}
	slices.Sort(out)
	return out, err
}

func TestSFTPAccess(t *testing.T) {
	host, port, slaveKey, home := startSlave(t)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	web, err := NewWeb(store, "https://panel.example.de:8443")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	admin := adminBrowser(t, store, ts)
	l, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	free := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	form := []string{"name", "Wien-1", "host", host, "port", port, "max", "16", "key", slaveKey}
	_, _, b := admin.post("/admin/slaves", append(form, "sftp", free)...)
	want(t, b, "SFTP läuft dort nicht: Port "+free+" ist auf diesem Slave schon belegt")
	l.Close()
	_, _, b = admin.get("/admin/password")
	want(t, b, "SFTP-Zugang")
	_, _, b = admin.post("/admin/slaves", append(form, "id", "1", "sftp", "99999")...)
	want(t, b, "Der Port für SFTP ist ungültig.")
	_, _, b = admin.post("/admin/slaves", append(form, "id", "1", "sftp", free)...)
	want(t, b, "Der Slave ist gespeichert.")
	if strings.Contains(b, "läuft dort nicht") {
		t.Fatal("SFTP must run")
	}

	lena, err := store.CreateUser("lena", "lena@example.de", "correct-horse-1", RoleUser, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"Valguero", "The Island", "Fremd"} {
		id, err := store.CreateServer(Server{SlaveID: 1, OwnerID: map[bool]int64{true: 1, false: lena}[n == "Fremd"], Name: n, Game: "valheim", RAMMB: 1024, Ports: map[string]int{}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(home, "server", strconv.FormatInt(id, 10)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	user := newBrowser(t, ts)
	_, _, b = user.post("/login", "name", "lena", "password", "correct-horse-1")
	_, _, b = user.get("/password")
	if strings.Contains(b, "SFTP") {
		t.Error("without the right there is nothing to show")
	}
	_ = store.SetPerm(lena, 1001, &Perm{Manager: true})
	_ = store.SetPerm(lena, 1002, &Perm{Files: true}) // only the editor for settings

	pw, chef := "lena-sftp-pw", "chef-sftp-pw"
	for _, c := range [][3]string{
		{"kurz", "correct-horse-1", "mindestens 10 Zeichen"},
		{pw, "falsch", "Das Passwort für das Webinterface ist falsch."},
		{"correct-horse-1", "correct-horse-1", "ein anderes Passwort als für das Webinterface"},
	} {
		_, _, b = user.post("/password/sftp", "new", c[0], "repeat", c[0], "old", c[1])
		_, box, _ := strings.Cut(b, `id="sftp"`)
		want(t, box, c[2])
		want(t, box, "SFTP-Zugang einschalten")
	}
	_, _, b = user.post("/password/sftp", "new", pw, "repeat", pw, "old", "correct-horse-1")
	want(t, b, "Dein SFTP-Zugang ist eingeschaltet.")
	_, _, b = admin.post("/admin/password/sftp", "new", chef, "repeat", chef, "old", "correct-horse-1")
	want(t, b, "Dein SFTP-Zugang ist eingeschaltet.")
	web.syncSFTP()
	_, _, b = user.get("/password")
	for _, s := range []string{"panel.example.de</dd>", free, "SHA256:", "Valguero (1001)"} { // the slave is 127.0.0.1
		want(t, b, s)
	}
	if strings.Contains(b, pw) || strings.Contains(b, "The Island") {
		t.Error("shows the password or a server without the right")
	}
	const old = "braucht erst ein Update"
	web.sftp.mu.Lock()
	sent := web.sftp.sent[1]
	sent.state.Own = false
	web.sftp.sent[1] = sent
	web.sftp.mu.Unlock()
	_, _, b = user.get("/password")
	want(t, b, old)
	web.syncSFTP() // the slave was updated
	if _, _, b = user.get("/password"); strings.Contains(b, old) {
		t.Error("still asks for the update")
	}
	addr := net.JoinHostPort(host, free)
	check := func(user, pw, want string) {
		t.Helper()
		got, err := folders(addr, user, pw)
		if s := strings.Join(got, "|"); s != want || (err != nil) != (want == "") {
			t.Errorf("%s sees %q, %v, want %q", user, s, err, want)
		}
	}
	check("lena", pw, "Valguero (1001)")
	check("lena", "correct-horse-1", "")
	check("chef", chef, "Fremd (1003)|The Island (1002)|Valguero (1001)")

	// The random passwords of 0.23.0 still work.
	sum := sha256.Sum256([]byte("ALT"))
	_ = store.SetSFTP(lena, hex.EncodeToString(sum[:]))
	web.syncSFTP()
	check("lena", "ALT", "Valguero (1001)")
	_ = store.SetSFTP(lena, proto.HashSFTP(pw))

	_ = store.SetPerm(lena, 1001, nil)
	web.syncSFTP()
	check("lena", pw, "")
	_ = store.SetPerm(lena, 1001, &Perm{Manager: true})
	web.syncSFTP()
	check("lena", pw, "Valguero (1001)")
	_, _, b = admin.get("/admin/accounts/" + strconv.FormatInt(lena, 10))
	want(t, b, "SFTP-Zugang abschalten")
	admin.post("/admin/accounts/" + strconv.FormatInt(lena, 10) + "/sftp-off")
	web.syncSFTP()
	check("lena", pw, "")
	_, _, b = admin.post("/admin/slaves", append(form, "id", "1", "sftp", "")...)
	want(t, b, "Der Slave ist gespeichert.")
	check("chef", chef, "")
}
