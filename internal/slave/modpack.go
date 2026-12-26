package slave

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Modpacks are put together beside the server folder, where neither the server
// nor the file manager reaches them: programs run from there without the
// sandbox. When everything has arrived the files move into the server folder.
// Until then the server stays as it was.

const (
	stageDir     = ".modpack" // in the server folder, only while moving
	maxUnpacked  = 20 << 30
	maxPackFiles = 100_000
)

var (
	ftbInstaller = "https://api.feed-the-beast.com/v1/modpacks/public/modpack/0/0/server/linux"
	modrinthAPI  = "https://api.modrinth.com/v2"
)

// packHosts are the places Modrinth allows for files of a pack.
var packHosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

func (a *Agent) modpack(w http.ResponseWriter, _ *http.Request, id int64) {
	p := loadMinecraft(a.serverDir(id)).Pack
	if p == nil {
		p = &proto.Modpack{}
	}
	reply(w, p)
}

func (a *Agent) installModpack(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.ModpackRequest
	if !decode(w, r, &req) {
		return
	}
	if _, err := os.Stat(a.marker(id)); err != nil {
		fail(w, http.StatusConflict, "Der Server ist noch nicht fertig installiert")
		return
	}
	accepted(w, a.startJob(id, proto.StateBusy, "Modpack wird vorbereitet", true, func(j *job) error {
		logf, err := openLog(filepath.Join(a.logDir(id), "install.log"))
		if err != nil {
			return err
		}
		defer logf.Close()
		if req.Remove != nil {
			err = a.removeModpack(id, req, j)
		} else {
			err = a.putModpack(id, req, j, logf)
		}
		if err != nil {
			fmt.Fprintln(logf, "Fehler:", err)
			return err
		}
		fmt.Fprintln(logf, "Fertig.")
		return nil
	}))
}

func (a *Agent) packBackup(id int64, req proto.ModpackRequest, j *job) error {
	if !req.Backup {
		return nil
	}
	file, err := a.createBackup(id, beforeUpdate, keptUpdates, func(p int) { a.report(j, "Backup vor der Änderung", p) })
	if err == nil {
		a.copyLater(j, id, file, proto.BackupRequest{Offsite: req.Offsite})
	}
	return err
}

func (a *Agent) removeModpack(id int64, req proto.ModpackRequest, j *job) error {
	if err := a.packBackup(id, req, j); err != nil {
		return err
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := a.installMinecraft(id, *req.Remove, j); err != nil { // also removes the files of the pack
		return err
	}
	if req.NewWorld {
		return a.setWorldAside(root, id)
	}
	return nil
}

// packTree is what a pack brings along.
type packTree struct{ minecraft, loader, version string }

func (a *Agent) putModpack(id int64, req proto.ModpackRequest, j *job, logf *os.File) error {
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), curseKey{}, req.Key), 2*time.Hour)
	defer cancel()
	dir := a.serverDir(id)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkSpace(dir, 4<<30); err != nil {
		return err
	}
	work := filepath.Join(a.serverRoot(), fmt.Sprintf(".modpack-%d", id))
	if err := errors.Join(os.RemoveAll(work), os.Mkdir(work, 0o700)); err != nil {
		return err
	}
	defer os.RemoveAll(work)
	stage, err := os.OpenRoot(work)
	if err != nil {
		return err
	}
	defer stage.Close()
	if err := errors.Join(stage.Mkdir("files", 0o750), stage.Mkdir("loader", 0o750)); err != nil {
		return err
	}
	say := func(f string, v ...any) { fmt.Fprintf(logf, f+"\n", v...) }
	say("%s %s (%s)", req.Name, req.Title, req.Source)
	step := func(msg string, size int64) func(int64) {
		var mu sync.Mutex
		var done int64
		a.report(j, msg, 0)
		return func(n int64) {
			mu.Lock()
			defer mu.Unlock()
			done += n
			a.report(j, msg, int(min(100, done*100/max(size, 1))))
		}
	}

	var tree packTree
	var launch []string
	switch req.Source {
	case proto.PackModrinth:
		tree, err = unpackModrinth(ctx, stage, req, step, say)
	case proto.PackCurseForge:
		tree, err = unpackCurseForge(ctx, stage, req, step)
	case proto.PackTechnic:
		if err = unpackServerPack(ctx, stage, req, step); err == nil {
			launch, tree, err = packLaunch(filepath.Join(work, "files"), packTree{minecraft: req.Minecraft})
		}
	case proto.PackFTB:
		tree = packTree{req.Minecraft, req.Loader, req.LoaderVersion}
		err = a.unpackFTB(ctx, stage, work, req, step, logf)
	default:
		err = errors.New("unbekannte Quelle")
	}
	if err != nil {
		return err
	}
	say("Minecraft %s, %s %s", tree.minecraft, tree.loader, tree.version)

	rel, err := mojangVersion(ctx, tree.minecraft)
	if err != nil {
		return err
	}
	if err := a.installJava(ctx, stage, rel.JavaVersion.Component, say, func(p int) { a.report(j, "Java wird geladen", p) }); err != nil {
		return err
	}
	state := minecraftState{Pack: &proto.Modpack{Source: req.Source, Project: req.Project, Version: req.Version, Name: req.Name, Title: req.Title,
		Minecraft: tree.minecraft, Loader: strings.TrimSpace(tree.loader + " " + tree.version)}}
	loaderDir := filepath.Join(work, "loader")
	if req.Source == proto.PackTechnic && (launch != nil || tree.loader == "") {
		state.Launch = launch
	} else {
		a.report(j, "Mod-Loader wird installiert", 50)
		state.Launch, err = installLoader(ctx, loaderDir, filepath.Join(work, "java/bin/java"), tree.minecraft, tree.loader, tree.version, logf)
	}
	if err != nil {
		return err
	}
	loader, err := stage.OpenRoot("loader")
	if err != nil {
		return err
	}
	defer loader.Close()
	if state.Java, err = log4jFix(ctx, loader, tree.minecraft); err != nil {
		return err
	}

	// Everything is there, now the server folder changes.
	if err := a.packBackup(id, req, j); err != nil {
		return err
	}
	a.report(j, "Modpack wird eingespielt", 90)
	if err := errors.Join(root.RemoveAll(stageDir), os.Rename(work, filepath.Join(dir, stageDir))); err != nil {
		return err
	}
	defer root.RemoveAll(stageDir)
	if err := packProperties(root); err != nil {
		return err
	}
	if err := clearPack(root, loadMinecraft(dir)); err != nil {
		return err
	}
	if err := root.RemoveAll("java"); err != nil {
		return err
	}
	if err := root.Rename(stageDir+"/java", "java"); err != nil {
		return err
	}
	for _, from := range []string{"files", "loader"} {
		moved, err := moveInto(root, stageDir+"/"+from)
		if err != nil {
			return err
		}
		state.Files = append(state.Files, moved...)
	}
	if req.NewWorld {
		if err := a.setWorldAside(root, id); err != nil {
			return err
		}
	}
	return saveMinecraft(root, state)
}

// clearPack removes the files of the previous pack and all mods. Worlds and
// server settings stay.
func clearPack(root *os.Root, old minecraftState) error {
	for _, f := range old.Files {
		if f = path.Clean(f); filepath.IsLocal(f) && f != "." && f != "server.jar" {
			_ = root.Remove(f)
		}
	}
	for _, d := range []string{"mods", "libraries"} {
		if err := root.RemoveAll(d); err != nil {
			return err
		}
	}
	return nil
}

// ownFiles are never taken from a pack.
func ownFile(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	switch strings.ToLower(first) {
	case "eula.txt", "server.properties", "java", "logs", stageDir, minecraftFile, "ops.json", "whitelist.json", "banned-players.json", "banned-ips.json":
		return true
	}
	return false
}

// moveInto moves the content of a folder into the server folder and returns the
// names of the files.
func moveInto(root *os.Root, from string) ([]string, error) {
	var files []string
	err := fs.WalkDir(root.FS(), from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if name := strings.TrimPrefix(p, from+"/"); d.Type().IsRegular() && !ownFile(name) {
			files = append(files, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if err := root.MkdirAll(path.Dir(f), 0o750); err != nil {
			return nil, err
		}
		if st, err := root.Lstat(f); err == nil && st.IsDir() {
			if err := root.RemoveAll(f); err != nil {
				return nil, err
			}
		}
		if err := root.Rename(from+"/"+f, f); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// packProperties takes over the settings a pack recommends, but not those that
// belong to this server.
var ownProperties = regexp.MustCompile(`port|^server-ip$|rcon|query|^management-|^max-players$|^motd$|^online-mode$|white-?list|^level-name$|^op-permission-level$|^resource-pack`)

func packProperties(root *os.Root) error {
	b, err := root.ReadFile(stageDir + "/files/server.properties")
	if err != nil || len(b) > proto.MaxFileSize {
		return nil
	}
	cur, err := root.ReadFile("server.properties")
	if err != nil {
		return nil
	}
	content := string(cur)
	for _, v := range settings.List(settings.Ini, string(b)) {
		if v.Value == "" || ownProperties.MatchString(v.Key) {
			continue
		}
		if c, err := settings.Set(settings.Ini, content, "", v.Key, v.Value); err == nil {
			content = c
		}
	}
	return root.WriteFile("server.properties", []byte(content), 0o640)
}

// setWorldAside renames the current world, so that the next start makes a new one.
func (a *Agent) setWorldAside(root *os.Root, id int64) error {
	name := "world"
	if c, err := readConfig(a.serverDir(id), "server.properties"); err == nil {
		if v, ok := settings.Get(settings.Ini, c, "level-name"); ok && v != "" {
			name = path.Clean(v)
		}
	}
	if !filepath.IsLocal(name) || name == "." {
		return errors.New("Der Name der Welt ist ungültig")
	}
	suffix := "_alt_" + time.Now().Format("2006-01-02_150405")
	for _, w := range []string{name, name + "_nether", name + "_the_end"} { // Paper splits the world
		if err := root.Rename(w, w+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// --- the formats ---

type stepFunc func(msg string, size int64) func(int64)

func openZip(root *os.Root, name string) (*zip.Reader, *os.File, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	z, err := zip.NewReader(f, st.Size())
	if err != nil {
		f.Close()
		return nil, nil, errors.New("Das Modpack ist kein gültiges Archiv")
	}
	return z, f, nil
}

func zipJSON(z *zip.Reader, name string, out any) error {
	f, err := z.Open(name)
	if err != nil {
		return errors.New("Im Modpack fehlt " + name)
	}
	defer f.Close()
	return json.NewDecoder(io.LimitReader(f, 64<<20)).Decode(out)
}

// unzip extracts everything below prefix into the folder to.
func unzip(z *zip.Reader, prefix string, root *os.Root, to string) error {
	var total uint64
	for n, f := range z.File {
		if total += f.UncompressedSize64; total > maxUnpacked || n > maxPackFiles {
			return errors.New("Das Modpack ist zu groß")
		}
	}
	for _, f := range z.File {
		name, ok := strings.CutPrefix(strings.ReplaceAll(f.Name, `\`, "/"), prefix)
		if !ok || name == "" || strings.HasSuffix(name, "/") || !f.Mode().IsRegular() {
			continue
		}
		if name = path.Clean(name); !filepath.IsLocal(name) {
			return errors.New("Das Modpack enthält einen unzulässigen Pfad")
		}
		if ownFile(name) && name != "server.properties" {
			continue
		}
		if err := unzipFile(f, root, path.Join(to, name)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func unzipFile(f *zip.File, root *os.Root, name string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
		return err
	}
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, io.LimitReader(in, int64(f.UncompressedSize64)))
	return errors.Join(err, out.Close())
}

type modrinthIndex struct {
	Files []struct {
		Path      string
		Hashes    struct{ SHA1 string }
		Env       *struct{ Server string }
		Downloads []string
		FileSize  int64
	}
	Dependencies map[string]string
}

func unpackModrinth(ctx context.Context, stage *os.Root, req proto.ModpackRequest, step stepFunc, say func(string, ...any)) (packTree, error) {
	var t packTree
	if err := fetch(ctx, stage, download{URL: req.URL, SHA1: req.SHA1}, "pack.zip", 0o640, step("Modpack wird geladen", 0)); err != nil {
		return t, err
	}
	z, f, err := openZip(stage, "pack.zip")
	if err != nil {
		return t, err
	}
	defer f.Close()
	var index modrinthIndex
	if err := zipJSON(z, "modrinth.index.json", &index); err != nil {
		return t, err
	}
	for id, v := range index.Dependencies {
		switch id {
		case "minecraft":
			t.minecraft = v
		case "fabric-loader", "quilt-loader":
			t.loader, t.version = strings.TrimSuffix(id, "-loader"), v
		case "forge", "neoforge":
			t.loader, t.version = id, v
		}
	}
	client := map[string]string{} // mods for players, path to title
	var load []packFile
	for _, x := range index.Files {
		p := path.Clean(x.Path)
		if x.Env != nil && x.Env.Server == "unsupported" {
			if !strings.HasPrefix(p, "mods/") {
				continue
			}
			client[p] = path.Base(p)
		}
		if !filepath.IsLocal(p) || strings.Contains(p, `\`) || len(x.Downloads) == 0 {
			return t, errors.New("Das Modpack enthält einen unzulässigen Pfad")
		}
		u, err := url.Parse(x.Downloads[0])
		if err != nil || u.Scheme != "https" && !allowPrivate || !slices.Contains(packHosts, u.Host) {
			return t, fmt.Errorf("Das Modpack lädt %s von einer nicht erlaubten Adresse", path.Base(p))
		}
		load = append(load, packFile{"files/" + p, download{URL: x.Downloads[0], Size: x.FileSize, SHA1: x.Hashes.SHA1}})
	}
	if err := fetchAll(ctx, stage, load, step); err != nil {
		return t, err
	}
	if err := errors.Join(unzip(z, "overrides/", stage, "files"), unzip(z, "server-overrides/", stage, "files")); err != nil {
		return t, err
	}
	if !req.AllMods {
		more, err := clientMods(ctx, index)
		if err != nil {
			return t, err
		}
		maps.Copy(client, more)
	}
	return t, dropClientMods(stage, client, say)
}

type packFile struct {
	path string
	download
}

func fetchAll(ctx context.Context, root *os.Root, files []packFile, step stepFunc) error {
	var total int64
	for _, f := range files {
		total += f.Size
		if err := root.MkdirAll(path.Dir(f.path), 0o750); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	progress := step(fmt.Sprintf("%d Mods und Dateien werden geladen", len(files)), total)
	limit := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for _, f := range files {
		limit <- struct{}{}
		wg.Go(func() {
			defer func() { <-limit }()
			if ctx.Err() != nil {
				return
			}
			if err := fetch(ctx, root, f.download, f.path, 0o640, progress); err != nil {
				cancel(fmt.Errorf("%s: %w", path.Base(f.path), err))
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

// unpackServerPack loads an archive that is meant for servers.
func unpackServerPack(ctx context.Context, stage *os.Root, req proto.ModpackRequest, step stepFunc) error {
	if !strings.HasPrefix(req.URL, "https://") && !allowPrivate {
		return errors.New("Dieses Modpack hat keine sichere Download-Adresse")
	}
	d := download{URL: req.URL, SHA1: req.SHA1, unchecked: req.SHA1 == ""}
	if err := fetch(ctx, stage, d, "server.zip", 0o640, step("Serverpaket wird geladen", 0)); err != nil {
		return err
	}
	z, f, err := openZip(stage, "server.zip")
	if err != nil {
		return err
	}
	defer f.Close()
	return unzip(z, commonFolder(z), stage, "files")
}

// commonFolder is the single folder some archives wrap everything into.
func commonFolder(z *zip.Reader) string {
	top := ""
	for _, f := range z.File {
		first, _, nested := strings.Cut(strings.ReplaceAll(f.Name, `\`, "/"), "/")
		if !nested || (top != "" && top != first) || first == "mods" || first == "config" {
			return ""
		}
		top = first
	}
	return top + "/"
}

func unpackCurseForge(ctx context.Context, stage *os.Root, req proto.ModpackRequest, step stepFunc) (packTree, error) {
	var t packTree
	d := download{URL: req.Manifest, SHA1: req.ManifestSHA1, unchecked: req.ManifestSHA1 == ""}
	if err := fetch(ctx, stage, d, "client.zip", 0o640, step("Modpack wird geladen", 0)); err != nil {
		return t, err
	}
	z, f, err := openZip(stage, "client.zip")
	if err != nil {
		return t, err
	}
	defer f.Close()
	var m struct {
		Minecraft struct {
			Version    string
			ModLoaders []struct {
				ID      string
				Primary bool
			}
		}
	}
	if err := zipJSON(z, "manifest.json", &m); err != nil {
		return t, err
	}
	t.minecraft = m.Minecraft.Version
	for _, l := range m.Minecraft.ModLoaders {
		if name, v, ok := strings.Cut(l.ID, "-"); ok && (l.Primary || t.loader == "") {
			t.loader, t.version = name, strings.TrimPrefix(v, t.minecraft+"-")
		}
	}
	return t, unpackServerPack(ctx, stage, req, step)
}

var plainNumber = regexp.MustCompile(`^\d{1,12}$`)

// unpackFTB runs the server installer Feed the Beast provides. It only loads
// files, Java and the mod loader are installed the same way as everywhere.
func (a *Agent) unpackFTB(ctx context.Context, stage *os.Root, dir string, req proto.ModpackRequest, step stepFunc, logf *os.File) error {
	if !plainNumber.MatchString(req.Project) || !plainNumber.MatchString(req.Version) {
		return errors.New("ungültiges Modpack")
	}
	if err := fetch(ctx, stage, download{URL: ftbInstaller, unchecked: true}, "ftb", 0o750, step("Installer wird geladen", 0)); err != nil {
		return err
	}
	step("Feed the Beast lädt das Modpack", 0)
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "ftb"), "-pack", req.Project, "-version", req.Version, "-dir", filepath.Join(dir, "files"),
		"-auto", "-force", "-no-java", "-skip-modloader", "-no-colours")
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, logf, logf
	cmd.Env = append(proxyEnv(), "HOME="+dir, "PATH=/usr/bin:/bin", "LANG=C.UTF-8", "SSL_CERT_FILE="+os.Getenv("SSL_CERT_FILE"))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Der Installer von Feed the Beast ist fehlgeschlagen: %w", err)
	}
	if entries, err := fs.ReadDir(stage.FS(), "files"); err != nil || len(entries) == 0 {
		return errors.New("Der Installer von Feed the Beast hat nichts geladen")
	}
	return nil
}

var (
	vanillaJar     = regexp.MustCompile(`^minecraft_server[.-](\d+(?:\.\d+)+)\.jar$`)
	forgeInstaller = regexp.MustCompile(`^forge-(\d+(?:\.\d+)+)-([0-9.]+)(?:-[0-9.]+)?-installer\.jar$`)
)

// packLaunch finds out how a server pack that brings its own mod loader is
// started. Some only contain the installer of Forge, which is then returned as
// loader of the tree.
func packLaunch(dir string, tree packTree) ([]string, packTree, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, tree, err
	}
	best := ""
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(n, ".jar") {
			continue
		}
		if m := vanillaJar.FindStringSubmatch(n); m != nil {
			tree.minecraft = m[1] // Technic itself often names a wrong version
		} else if m := forgeInstaller.FindStringSubmatch(n); m != nil {
			tree = packTree{m[1], "forge", m[2]}
		} else if !strings.HasPrefix(n, "minecraft_server") && !strings.Contains(n, "installer") &&
			(best == "" || strings.HasPrefix(strings.ToLower(n), "forge")) {
			best = n
		}
	}
	if launch, err := forgeLaunch(dir); err == nil && strings.HasPrefix(launch[0], "@") {
		return launch, tree, nil
	}
	if best != "" && best != "server.jar" {
		return []string{"-jar", best}, tree, nil
	}
	if tree.loader == "" && best == "" {
		return nil, tree, errors.New("Im Serverpaket wurde kein Startprogramm gefunden")
	}
	return nil, tree, nil
}
