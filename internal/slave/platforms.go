package slave

import (
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ulikunitz/xz"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Servers that come neither from Steam nor from Mojang's Java downloads. Each
// maker offers one archive, which is unpacked over the server folder.

var (
	bedrockLinks  = "https://net-secondary.web.minecraft-services.net/api/v1.0/download/links"
	bedrockFile   = "https://www.minecraft.net/bedrockdedicatedserver/bin-linux/bedrock-server-%s.zip"
	teamspeakList = "https://www.teamspeak.com/versions/server.json"
	teamspeak6    = "https://github.com/teamspeak/teamspeak6-server/releases/"
	fivemList     = "https://changelogs-live.fivem.net/api/changelog/versions/linux/server"
	fivemData     = "https://codeload.github.com/citizenfx/cfx-server-data/zip/refs/heads/master"
)

// platform describes how one server is installed.
type platform struct {
	find   func(ctx context.Context, version string) (name string, d download, err error)
	kind   string   // zip, tar.xz, tar.bz2 or makeself
	strip  bool     // everything is in one folder
	keep   []string // files of the customer that an update must not replace
	clear  string   // folder that belongs only to the program
	binary string   // zip archives lose the mode
	space  int64    // free disk that the archive and its content need, 0 for 2 GB
	finish func(ctx context.Context, a *Agent, root *os.Root, say func(string, ...any)) error
}

var platforms = map[string]platform{
	proto.SourceBedrock: {find: findBedrock, kind: "zip", binary: "bedrock_server",
		keep: []string{"server.properties", "permissions.json", "allowlist.json"}},
	proto.SourceTeamSpeak:  {find: findTeamSpeak, kind: "tar.bz2", strip: true},
	proto.SourceTeamSpeak6: {find: findTeamSpeak6, kind: "tar.xz"},
	proto.SourceFiveM:      {find: findFiveM, kind: "tar.xz", clear: "alpine", finish: addFiveMData},
	proto.SourceBeamMP:     {find: findBeamMP, kind: "file", binary: "BeamMP-Server"},
	proto.SourceFactorio:   {find: findFactorio, kind: "tar.xz", strip: true, clear: "data", finish: addFactorioStart},
	proto.SourceVintage:    {find: findVintageStory, kind: "tar.gz", clear: "assets", finish: addVintageStart},
	proto.SourceGiants:     {}, // see installGiants
	proto.SourceTrackmania: {find: findTrackmania, kind: "zip", binary: "TrackmaniaServer", finish: addTrackmaniaStart},
	proto.SourceForever:    {find: findForever, kind: "zip", binary: "TrackmaniaServer", finish: addForeverStart},
	proto.SourceTModLoader: {find: findTModLoader, kind: "zip", finish: addTModLoader},
	proto.SourceOpenMP:     {find: findOpenMP, kind: "tar.gz", strip: true, keep: []string{"config.json", "bans.json"}},
	proto.SourceLuanti:     {find: findLuanti, kind: "tar.gz", strip: true, clear: "builtin", finish: addLuantiGame},
	proto.SourceMTA:        {find: findMTA, kind: "tar.gz", strip: true, finish: addMTAData},
	proto.SourceCoD4:       {find: findLinuxGSM("CallOfDuty4", 3<<30), kind: "tar.xz", space: 7 << 30},
	proto.SourceCoDWaW:     {find: findLinuxGSM("CallOfDutyWorldAtWar", 6200<<20), kind: "tar.xz", space: 16 << 30},
	proto.SourceBF1942: {find: findLinuxGSM("BattleField1942", 79<<20), kind: "tar.xz", finish: addBattlefield("bf1942"),
		keep: []string{"mods/bf1942/settings/maplist.con", "mods/bf1942/settings/adminsettings.con"}},
	proto.SourceBF2: {find: findBF2, kind: "makeself", finish: finishBF2, keep: []string{"mods/bf2/settings/serversettings.con", "mods/bf2/settings/maplist.con", "admin/default.cfg"}},
	proto.SourceBFV: {find: findLinuxGSM("BattlefieldVietnam", 137<<20), kind: "tar.xz", finish: addBattlefield("bfvietnam"),
		keep: []string{"mods/bfvietnam/settings/maplist.con", "mods/bfvietnam/settings/adminsettings.con"}},
	proto.SourceTitans: {find: findTitans, kind: "file", binary: "AlderonGamesCmd-Linux", finish: addTitansStart},
	proto.SourceHytale: {find: findHytale, kind: "file", binary: "HytaleServer.jar", finish: addHytaleStart},
}

func findBedrock(ctx context.Context, version string) (string, download, error) {
	if version != "" {
		return version, download{URL: fmt.Sprintf(bedrockFile, version), unchecked: true}, nil
	}
	var list struct {
		Result struct {
			Links []struct{ DownloadType, DownloadURL string }
		}
	}
	if err := getJSON(ctx, bedrockLinks, &list); err != nil {
		return "", download{}, err
	}
	for _, l := range list.Result.Links {
		if l.DownloadType == "serverBedrockLinux" {
			name := strings.TrimSuffix(strings.TrimPrefix(path.Base(l.DownloadURL), "bedrock-server-"), ".zip")
			return name, download{URL: l.DownloadURL, unchecked: true}, nil
		}
	}
	return "", download{}, errors.New("Microsoft nennt keinen Bedrock-Server für Linux")
}

func findTeamSpeak(ctx context.Context, version string) (string, download, error) {
	var list struct {
		Linux map[string]struct {
			Version  string
			Checksum string
			Mirrors  map[string]string
		}
	}
	if err := getJSON(ctx, teamspeakList, &list); err != nil {
		return "", download{}, err
	}
	l := list.Linux["x86_64"]
	if version != "" && version != l.Version {
		return "", download{}, errors.New("Von TeamSpeak 3 gibt es nur die neueste Version, " + l.Version)
	}
	for _, u := range l.Mirrors {
		return l.Version, download{URL: u, sha2: l.Checksum}, nil
	}
	return "", download{}, errors.New("TeamSpeak nennt keinen Download für Linux")
}

// findTeamSpeak6 needs no list, the file always has the same name.
func findTeamSpeak6(_ context.Context, version string) (string, download, error) {
	where, name := "latest/download", "neueste"
	if version != "" {
		name = strings.TrimPrefix(version, "v")
		where = "download/v" + name
	}
	return name, download{URL: teamspeak6 + where + "/teamspeak6-server-linux-amd64.tar.xz", unchecked: true}, nil
}

func findFiveM(ctx context.Context, version string) (string, download, error) {
	var list struct {
		Recommended string
		Latest      string
		File        string `json:"recommended_download"`
		LatestFile  string `json:"latest_download"`
	}
	if err := getJSON(ctx, fivemList, &list); err != nil {
		return "", download{}, err
	}
	switch {
	case list.File == "":
	case version == "" || version == list.Recommended:
		return list.Recommended, download{URL: list.File, unchecked: true}, nil
	case version == "latest" || version == list.Latest:
		return list.Latest, download{URL: list.LatestFile, unchecked: true}, nil
	default:
		return "", download{}, fmt.Errorf("Möglich sind die empfohlene Version %s (leer lassen) und die neueste, %s", list.Recommended, list.Latest)
	}
	return "", download{}, errors.New("FiveM nennt keinen Download für Linux")
}

// addFiveMData adds the basic resources, but never replaces them.
func addFiveMData(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
	if _, err := root.Lstat("resources"); err == nil {
		return nil
	}
	say("Grundausstattung (cfx-server-data)")
	return addZip(ctx, root, fivemData, "cfx-server-data-master/resources/", "resources")
}

func (a *Agent) installPlatform(id int64, req proto.InstallRequest, j *job) error {
	p := platforms[req.Source]
	if req.Version != "" && !mcVersion.MatchString(req.Version) {
		return errors.New("ungültige Version")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	logf, err := openLog(filepath.Join(a.logDir(id), "install.log"))
	if err != nil {
		return err
	}
	defer logf.Close()
	say := func(f string, v ...any) { fmt.Fprintf(logf, f+"\n", v...) }
	if req.Source == proto.SourceGiants {
		err = a.installGiants(id, j, say)
	} else {
		err = a.unpackPlatform(ctx, id, p, req, j, say)
	}
	if err != nil {
		say("Fehler: %v", err)
		return err
	}
	say("Fertig installiert.")
	return nil
}

func (a *Agent) unpackPlatform(ctx context.Context, id int64, p platform, req proto.InstallRequest, j *job, say func(string, ...any)) error {
	a.report(j, "Version wird gesucht", 0)
	version, d, err := p.find(ctx, req.Version)
	if err != nil {
		return err
	}
	dir := a.serverDir(id)
	if err := checkSpace(dir, max(p.space, 2<<30)); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	say("Version %s", version)
	const name = ".download"
	defer root.Remove(name)
	var done int64
	err = fetch(ctx, root, d, name, 0o640, func(n int64) {
		done += n
		if d.Size > 0 {
			a.report(j, "Version "+version+" wird geladen", int(min(100, done*100/d.Size)))
		} else {
			a.report(j, fmt.Sprintf("Version %s wird geladen (%d MB)", version, done>>20), 0)
		}
	})
	if err != nil {
		return err
	}
	a.report(j, "Wird entpackt", 0)
	if p.clear != "" {
		if err := root.RemoveAll(p.clear); err != nil {
			return err
		}
	}
	fresh := true
	for _, k := range p.keep {
		if _, err := root.Lstat(k); err == nil {
			fresh = false
		}
	}
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	var saved []string // the files of the customer, a tar archive replaces them
	if p.kind != "zip" {
		for _, k := range p.keep {
			if root.Rename(k, k+".behalten") == nil {
				saved = append(saved, k)
			}
		}
	}
	err = p.unpack(f, dir, root)
	for _, k := range saved {
		err = errors.Join(err, root.Rename(k+".behalten", k))
	}
	if err != nil {
		return fmt.Errorf("das Archiv ist beschädigt: %w", err)
	}
	if fresh && len(p.keep) > 0 { // the maker's defaults with our changes
		if err := mergeInit(dir, req.Init); err != nil {
			return err
		}
	}
	if p.finish != nil {
		return p.finish(ctx, a, root, say)
	}
	return nil
}

func (p platform) unpack(f *os.File, dir string, root *os.Root) error {
	switch p.kind {
	case "file":
		_ = root.Remove(p.binary) // it may be a link
		out, err := root.OpenFile(p.binary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o750)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return errors.Join(err, out.Close())
	case "tar.gz":
		z, err := gzip.NewReader(bufio.NewReader(f))
		if err != nil {
			return err
		}
		return extract(z, dir, p.strip)
	case "zip":
		st, err := f.Stat()
		if err != nil {
			return err
		}
		z, err := zip.NewReader(f, st.Size())
		if err != nil {
			return err
		}
		for _, e := range z.File {
			if !e.Mode().IsRegular() || strings.HasSuffix(e.Name, "/") {
				continue
			}
			if _, err := root.Lstat(e.Name); err == nil && slices.Contains(p.keep, e.Name) {
				continue
			}
			if err := unzipFile(e, root, e.Name); err != nil {
				return err
			}
		}
		if p.binary == "" {
			return nil
		}
		return root.Chmod(p.binary, 0o750)
	case "makeself":
		return extractMakeself(f, dir)
	case "tar.bz2":
		return extract(bzip2.NewReader(bufio.NewReader(f)), dir, p.strip)
	}
	return extractXZ(f, dir, p.strip)
}

// mergeInit puts the values of the template into files the archive brought.
func mergeInit(dir string, files []proto.InitFile) error {
	var set []proto.Setting
	for _, f := range files {
		for _, i := range settings.List(settings.Ini, f.Content) {
			set = append(set, proto.Setting{Path: f.Path, Format: settings.Ini, Key: i.Key, Value: i.Value})
		}
	}
	return applySettings(dir, set)
}

// --- players ---

// playerLog follows the log of Minecraft Bedrock, which answers no queries.
type playerLog struct {
	offset int64
	online map[string]bool
}

var bedrockPlayer = regexp.MustCompile(`INFO\] Player (connected|disconnected): .*xuid: (\d+)`)

// follow reads what is new in the log. A new start truncates the file.
func (p *playerLog) follow(file string) int {
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return 0
	}
	if st.Size() < p.offset || p.online == nil {
		p.offset, p.online = 0, map[string]bool{}
	}
	if _, err := f.Seek(p.offset, io.SeekStart); err != nil {
		return 0
	}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return len(p.online) // the last line may be incomplete
		}
		p.offset += int64(len(line))
		if strings.Contains(line, "INFO] Starting Server") {
			clear(p.online)
		}
		if m := bedrockPlayer.FindStringSubmatch(line); m != nil {
			if m[1] == "connected" {
				p.online[m[2]] = true
			} else {
				delete(p.online, m[2])
			}
		}
	}
}

func (a *Agent) bedrockPlayers(id int64) (players, slots int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.playerLogs[id]
	if p == nil {
		p = &playerLog{}
		a.playerLogs[id] = p
	}
	content, _ := readConfig(a.serverDir(id), "server.properties")
	value, _ := settings.Get(settings.Ini, content, "max-players")
	slots, _ = strconv.Atoi(value)
	return p.follow(filepath.Join(a.logDir(id), "server.log")), slots
}

// localWeb never uses a proxy.
var localWeb = &http.Client{Transport: &http.Transport{}}

func pingFiveM(port int, timeout time.Duration) (players, slots int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:"+strconv.Itoa(port)+"/dynamic.json", nil)
	if err != nil {
		return 0, 0, err
	}
	resp, err := localWeb.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	var s struct {
		Clients int
		Max     json.RawMessage `json:"sv_maxclients"` // number or text
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&s); err != nil {
		return 0, 0, err
	}
	slots, _ = strconv.Atoi(strings.Trim(string(s.Max), `"`))
	return s.Clients, slots, nil
}

// extractXZ uses the program xz where there is one. It is much faster than the
// library, which matters for the games of several GB.
func extractXZ(f io.Reader, dir string, strip bool) error {
	bin, err := exec.LookPath("xz")
	if err != nil {
		r, err := xz.NewReader(bufio.NewReader(f))
		if err != nil {
			return err
		}
		return extract(r, dir, strip)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-dc", "-T0")
	cmd.Stdin = f
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = extract(out, dir, strip)
	if err == nil {
		_, err = io.Copy(io.Discard, out) // what follows the last file
	} else {
		cancel()
	}
	return errors.Join(err, cmd.Wait())
}
