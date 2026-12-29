package master

import (
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

	_, _, b = user.post("/password/sftp", "old", "falsch")
	want(t, b, "Das bisherige Passwort ist falsch.")
	password := func(b *browser, path string) string {
		_, _, body := b.post(path, "old", "correct-horse-1")
		m := regexp.MustCompile(`value="([A-Z2-7]{26})"`).FindStringSubmatch(body)
		if m == nil {
			t.Fatal(body)
		}
		return m[1]
	}
	pw := password(user, "/password/sftp")
	chef := password(admin, "/admin/password/sftp")
	web.syncSFTP()
	_, _, b = user.get("/password")
	for _, s := range []string{"panel.example.de</dd>", free, "SHA256:", "Valguero"} { // the slave is 127.0.0.1
		want(t, b, s)
	}
	if strings.Contains(b, pw) || strings.Contains(b, "The Island") {
		t.Error("shows the password again or a server without the right")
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
