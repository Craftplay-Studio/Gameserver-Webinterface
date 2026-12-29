package slave

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Minecraft comes from Mojang or PaperMC instead of Steam. The fitting Java is
// the one Mojang ships with its launcher. It is placed into the server folder,
// so nothing has to be installed on the machine.

var (
	mojangVersions = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	mojangJava     = "https://piston-meta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"
	paperAPI       = "https://fill.papermc.io/v3/projects/paper"
)

type curseKey struct{} // context key of the CurseForge API key

const downloadAgent = "gsw-slave (self-hosted game server panel)"

var (
	appMod      = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	mcVersion   = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,40}$`)
	mcComponent = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)
	downloads   = &http.Client{Timeout: 15 * time.Minute, Transport: publicTransport()}
	// bigDownloads end with their context.
	bigDownloads = &http.Client{Transport: publicTransport()}
)

type download struct {
	URL  string `json:"url"`
	Size int64  `json:"size"`
	SHA1 string `json:"sha1"`
	sha2 string
	md5  string // where the maker publishes nothing better
	// unchecked is for official sources that publish no hash.
	unchecked bool
}

// publicTransport refuses addresses inside the own network, because modpacks
// name download addresses themselves.
func publicTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
		return t // the proxy decides
	}
	d := &net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		if !allowPrivate && !isPublic(ip) {
			return errors.New("Adressen im eigenen Netz sind nicht erlaubt")
		}
		return nil
	}}
	t.DialContext = d.DialContext
	return t
}

var allowPrivate bool // for tests

// innerNets are not covered by IsPrivate: networks of providers and VPNs, and
// IPv6 addresses that stand for an IPv4 address.
var innerNets = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16")}

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !slices.ContainsFunc(innerNets, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func get(ctx context.Context, address string) (*http.Response, error) {
	return getWith(ctx, downloads, address)
}

func getWith(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", downloadAgent)
	if key, _ := ctx.Value(curseKey{}).(string); key != "" && (req.URL.Host == "edge.forgecdn.net" || req.URL.Host == "api.curseforge.com") {
		req.Header.Set("x-api-key", key)
	}
	host := address
	if u, err := url.Parse(address); err == nil {
		host = u.Host
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s ist nicht erreichbar: %w", host, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s antwortet mit %s", host, resp.Status)
	}
	return resp, nil
}

func getJSON(ctx context.Context, address string, out any) error {
	resp, err := get(ctx, address)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

// fetch stores a download inside root and checks its hash. The old file stays
// until the new one is complete.
func fetch(ctx context.Context, root *os.Root, d download, name string, mode os.FileMode, progress func(int64)) error {
	resp, err := get(ctx, d.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var sum hash.Hash = sha1.New()
	want := d.SHA1
	if d.sha2 != "" {
		sum, want = sha256.New(), d.sha2
	} else if d.md5 != "" {
		sum, want = md5.New(), d.md5
	}
	if want == "" && !d.unchecked {
		return errors.New("für " + name + " fehlt die Prüfsumme")
	}
	tmp := name + ".neu"
	_ = root.Remove(tmp)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.MultiWriter(f, sum), io.TeeReader(resp.Body, tick(progress)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && want != "" && !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), want) {
		err = errors.New("die Prüfsumme von " + name + " stimmt nicht")
	}
	if err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return root.Rename(tmp, name)
}

type tick func(int64)

func (t tick) Write(b []byte) (int, error) { t(int64(len(b))); return len(b), nil }

type mojangRelease struct {
	ID          string
	JavaVersion struct {
		Component string `json:"component"`
	} `json:"javaVersion"`
	Downloads struct {
		Server *download `json:"server"`
	} `json:"downloads"`
}

// mojangVersion reads the description of a version, "" is the latest release.
func mojangVersion(ctx context.Context, version string) (mojangRelease, error) {
	var out mojangRelease
	var list struct {
		Latest   struct{ Release string }
		Versions []struct{ ID, URL string }
	}
	if err := getJSON(ctx, mojangVersions, &list); err != nil {
		return out, err
	}
	if version == "" {
		version = list.Latest.Release
	}
	for _, v := range list.Versions {
		if v.ID == version {
			if err := getJSON(ctx, v.URL, &out); err != nil {
				return out, err
			}
			out.ID = version
			if out.JavaVersion.Component == "" {
				out.JavaVersion.Component = "jre-legacy"
			}
			return out, nil
		}
	}
	return out, errors.New("Die Minecraft-Version " + version + " gibt es nicht")
}

type paperBuild struct {
	ID        int
	Channel   string
	Downloads map[string]struct {
		URL       string
		Size      int64
		Checksums struct{ SHA256 string }
	}
}

// paperDownload returns the newest stable build. Without a version it is the
// newest Minecraft version that has one.
func paperDownload(ctx context.Context, version string) (string, download, error) {
	versions := []string{version}
	if version == "" {
		var p struct{ Versions json.RawMessage }
		if err := getJSON(ctx, paperAPI, &p); err != nil {
			return "", download{}, err
		}
		var err error
		if versions, err = orderedVersions(p.Versions); err != nil {
			return "", download{}, err
		}
	}
	for i, v := range versions {
		if i == 15 {
			break
		}
		var builds []paperBuild
		if err := getJSON(ctx, paperAPI+"/versions/"+url.PathEscape(v)+"/builds", &builds); err != nil {
			if version != "" {
				return "", download{}, fmt.Errorf("Paper für Minecraft %s wurde nicht gefunden: %w", v, err)
			}
			return "", download{}, err
		}
		for _, b := range builds {
			if d, ok := b.Downloads["server:default"]; ok && b.Channel == "STABLE" {
				return v, download{URL: d.URL, Size: d.Size, sha2: d.Checksums.SHA256}, nil
			}
		}
	}
	if version != "" {
		return "", download{}, errors.New("Für Minecraft " + version + " gibt es noch kein stabiles Paper")
	}
	return "", download{}, errors.New("Es wurde kein stabiles Paper gefunden")
}

// orderedVersions flattens {"1.21":["1.21.8",…],…} and keeps the order, newest
// first, which a Go map would lose.
func orderedVersions(raw json.RawMessage) ([]string, error) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	var out []string
	depth := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch x := t.(type) {
		case json.Delim:
			if x == '[' {
				depth++
			} else if x == ']' {
				depth--
			}
		case string:
			if depth > 0 {
				out = append(out, x)
			}
		}
	}
}

func (a *Agent) installMinecraft(id int64, req proto.InstallRequest, j *job) error {
	if req.Version != "" && !mcVersion.MatchString(req.Version) {
		return errors.New("ungültige Minecraft-Version")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	logf, err := openLog(filepath.Join(a.logDir(id), "install.log"))
	if err != nil {
		return err
	}
	defer logf.Close()
	say := func(f string, v ...any) { fmt.Fprintf(logf, f+"\n", v...) }
	fail := func(err error) error { say("Fehler: %v", err); return err }

	a.report(j, "Version wird gesucht", 0)
	version := req.Version
	var jar download
	if req.Source == proto.SourcePaper {
		if version, jar, err = paperDownload(ctx, version); err != nil {
			return fail(err)
		}
	}
	rel, err := mojangVersion(ctx, version)
	if err != nil {
		return fail(err)
	}
	if req.Source != proto.SourcePaper {
		if rel.Downloads.Server == nil {
			return fail(errors.New("Für Minecraft " + rel.ID + " gibt es keinen Server"))
		}
		jar = *rel.Downloads.Server
	}
	dir := a.serverDir(id)
	if err := checkSpace(dir, 1<<30); err != nil {
		return fail(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	say("Minecraft %s (%s)", rel.ID, req.Source)
	if err := a.installJava(ctx, root, rel.JavaVersion.Component, say, func(p int) { a.report(j, "Java wird geladen", p) }); err != nil {
		return fail(err)
	}
	var done int64
	err = fetch(ctx, root, jar, "server.jar", 0o640, func(n int64) {
		done += n
		a.report(j, "Minecraft "+rel.ID+" wird geladen", int(min(100, done*100/max(jar.Size, 1))))
	})
	if err != nil {
		return fail(err)
	}
	if old := loadMinecraft(dir); old.Pack != nil {
		if err := clearPack(root, old); err != nil {
			return fail(err)
		}
	}
	java, err := log4jFix(ctx, root, rel.ID)
	if err == nil {
		err = saveMinecraft(root, minecraftState{Java: java})
	}
	if err != nil {
		return fail(err)
	}
	say("Fertig installiert.")
	return nil
}

// installJava loads Mojang's Java runtime into the folder java.
func (a *Agent) installJava(ctx context.Context, root *os.Root, component string, say func(string, ...any), progress func(int)) error {
	if !mcComponent.MatchString(component) {
		return errors.New("unbekannte Java-Version")
	}
	var all map[string]map[string][]struct {
		Manifest download
		Version  struct{ Name string }
	}
	if err := getJSON(ctx, mojangJava, &all); err != nil {
		return err
	}
	found := all["linux"][component]
	if len(found) == 0 {
		return errors.New("Java (" + component + ") gibt es nicht für Linux")
	}
	want := component + " " + found[0].Version.Name
	if have, err := root.ReadFile("java/.version"); err == nil && string(have) == want {
		return nil
	}
	say("Java %s", found[0].Version.Name)
	var man struct {
		Files map[string]struct {
			Type       string
			Target     string
			Executable bool
			Downloads  struct{ Raw download }
		}
	}
	if err := getJSON(ctx, found[0].Manifest.URL, &man); err != nil {
		return err
	}
	if err := errors.Join(root.RemoveAll("java.neu"), root.Mkdir("java.neu", 0o750)); err != nil {
		return err
	}
	java, err := root.OpenRoot("java.neu") // refuses paths that lead outside
	if err != nil {
		return err
	}
	defer java.Close()
	names := make([]string, 0, len(man.Files))
	var total int64
	for n, f := range man.Files {
		names = append(names, n)
		total += f.Downloads.Raw.Size
	}
	slices.Sort(names)
	for _, n := range names {
		p := filepath.Dir(n)
		if man.Files[n].Type == "directory" {
			p = n
		}
		if err := java.MkdirAll(p, 0o750); err != nil {
			return err
		}
	}
	var mu sync.Mutex
	var done int64
	var first error
	count := func(n int64) {
		mu.Lock()
		defer mu.Unlock()
		done += n
		progress(int(min(100, done*100/max(total, 1))))
	}
	limit := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, n := range names {
		f := man.Files[n]
		switch f.Type {
		case "link":
			if err := java.Symlink(f.Target, n); err != nil {
				return err
			}
		case "file":
			mode := os.FileMode(0o640)
			if f.Executable {
				mode = 0o750
			}
			limit <- struct{}{}
			wg.Go(func() {
				defer func() { <-limit }()
				err := fetch(ctx, java, f.Downloads.Raw, n, mode, count)
				mu.Lock()
				defer mu.Unlock()
				if err != nil && first == nil {
					first = err
				}
			})
		}
	}
	wg.Wait()
	if first != nil {
		return first
	}
	if err := java.WriteFile(".version", []byte(want), 0o640); err != nil {
		return err
	}
	if err := root.RemoveAll("java"); err != nil {
		return err
	}
	return root.Rename("java.neu", "java")
}

// --- server list ping ---

func varint(n int) []byte { return binary.AppendUvarint(nil, uint64(uint32(n))) }

func packet(body []byte) []byte { return append(varint(len(body)), body...) }

type byteReader struct{ io.Reader }

func (r byteReader) ReadByte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(r.Reader, b[:])
	return b[0], err
}

type minecraftStatus struct {
	Players struct {
		Online, Max int
		Sample      []struct{ Name string } // up to twelve
	}
}

func pingMinecraft(port int, timeout time.Duration) (players, slots int, err error) {
	s, err := askMinecraft(port, timeout)
	return s.Players.Online, s.Players.Max, err
}

// askMinecraft asks like the server list of the game does.
func askMinecraft(port int, timeout time.Duration) (s minecraftStatus, err error) {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), timeout)
	if err != nil {
		return s, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	hello := append([]byte{0}, varint(-1)...) // handshake, any protocol version
	hello = append(append(hello, varint(9)...), "127.0.0.1"...)
	hello = append(binary.BigEndian.AppendUint16(hello, uint16(port)), 1) // status
	if _, err := c.Write(append(packet(hello), packet([]byte{0})...)); err != nil {
		return s, err
	}
	r := byteReader{io.LimitReader(c, 1<<20)}
	for range 2 { // packet length, packet ID
		if _, err := binary.ReadUvarint(r); err != nil {
			return s, err
		}
	}
	n, err := binary.ReadUvarint(r)
	if err != nil || n > 1<<20 {
		return s, errors.New("unerwartete Antwort")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}
