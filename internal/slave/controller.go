package slave

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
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

	"github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq" // PostgreSQL

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/settings"
)

// Controllers for Trackmania: Trakman, XAseco and PyPlanet. Each runs beside
// the game in its sandbox, with a database that listens only on a socket. Its
// data lies in the folder of the server, so backups and moves contain it.

const (
	controllerDir   = "controller"
	controllerNow   = controllerDir + "/aktiv"
	databaseKey     = controllerDir + "/passwort"
	databaseUser    = "gsw"
	controllerLog   = "controller.log"
	databaseLog     = "datenbank.log"
	noAdmin         = "kein-admin" // XAseco does not start without one
	postgresFolder  = controllerDir + "/postgresql"
	mariaFolder     = controllerDir + "/mariadb"
	postgresSocket  = ".s.PGSQL.5432"
	mariaSocket     = "mariadb.sock"
	maxSocketLength = 104
)

type controller struct {
	name, label string
	source      string // the game it is for
	postgres    bool   // or MariaDB
	program     *tool
	tools       []*tool
	copied      bool           // every server has its own copy
	own         *regexp.Regexp // files that an update must not replace
	switches    []proto.TrackSwitch
	configure   func(a *Agent, id int64, c controllerConfig, x proto.TrackExtras) error
	run         func(a *Agent, id int64) (argv, env []string)
	query       recordNames
}

type controllerConfig struct {
	port               int
	password, database string // passwords
	login, united      string // of the game
	sockets            string
	switches           []proto.TrackSwitch
}

var controllers = map[string]*controller{
	"trakman": {
		name: "trakman", label: "Trakman", source: proto.SourceForever, postgres: true, program: toolTrakman, tools: []*tool{toolPostgres, toolNode, toolTrakman}, copied: true,
		own: regexp.MustCompile(`(?i)config[^/]*\.js$|/config/|^built/config/|SongList\.js$|^\.env$|/temp/`),
		switches: []proto.TrackSwitch{
			{ID: "dedimania", Label: "Dedimania, weltweite Rekorde (braucht den Code unten)", On: true}, {ID: "maniakarma", Label: "ManiaKarma, weltweite Bewertung der Maps", On: true},
			{ID: "sector_records", Label: "Sektorrekorde", On: true}, {ID: "tmx", Label: "Angaben von Trackmania Exchange", On: true},
			{ID: "dynamic_time_limit", Label: "Zeitlimit passend zur Länge der Map", On: true}, {ID: "live_checkpoints", Label: "Live-Checkpoints", On: false},
			{ID: "betting", Label: "Wetten um Coppers (nur United)", On: false}, {ID: "ultimania", Label: "Ultimania, Rekorde für Stunts", On: false},
			{ID: "skip_endscreen", Label: "Podium überspringen", On: false}, {ID: "info_messages", Label: "Hinweise von Trakman im Chat (englisch)", On: false},
		},
		configure: configureTrakman, run: runTrakman,
		query: recordNames{maps: "maps", mapID: "id", mapName: "name", records: "records", recordMap: "map_id", recordPlayer: "player_id", time: "time", date: "date",
			players: "players", nick: "nickname", wins: "wins", played: "time_played", seen: "last_online"},
	},
	"xaseco": {
		name: "xaseco", label: "XAseco", source: proto.SourceForever, program: toolXaseco, tools: []*tool{toolMariaDB, toolPHP, toolXaseco}, copied: true,
		own: regexp.MustCompile(`^[^/]*\.(xml|txt|tpl)$|^includes/(rasp\.settings|votes\.config|jfreu\.config)\.php$`),
		switches: []proto.TrackSwitch{
			{ID: "dedimania", Label: "Dedimania, weltweite Rekorde (braucht den Code unten)", On: true},
			{ID: "plugin.rasp_jukebox.php", Label: "Jukebox, Maps wünschen", On: true}, {ID: "plugin.rasp_karma.php", Label: "Karma, Maps bewerten", On: true},
			{ID: "plugin.rasp_votes.php", Label: "Abstimmungen im Chat", On: true}, {ID: "plugin.checkpoints.php", Label: "Checkpoint-Vergleich", On: true},
			{ID: "plugin.tmxinfo.php", Label: "Angaben von Trackmania Exchange", On: true}, {ID: "plugin.panels.php", Label: "Anzeigen am Bildschirmrand", On: true},
			{ID: "jfreu.plugin.php", Label: "Jfreu, Verwaltung und Rangbeschränkung", On: true}, {ID: "mistral.idlekick.php", Label: "Untätige Spieler entfernen", On: true},
			{ID: "plugin.muting.php", Label: "Spieler stummschalten", On: false}, {ID: "plugin.donate.php", Label: "Coppers spenden (nur United)", On: false},
			{ID: "plugin.rpoints.php", Label: "Eigene Punkte im Modus Runden", On: false}, {ID: "plugin.autotime.php", Label: "Zeitlimit passend zur Länge der Map", On: false},
			{ID: "plugin.msglog.php", Label: "Meldungen in einem Fenster", On: false},
		},
		configure: configureXaseco, run: runXaseco,
		query: recordNames{maps: "challenges", mapID: "Id", mapName: "Name", records: "records", recordMap: "ChallengeId", recordPlayer: "PlayerId", time: "Score", date: "Date",
			players: "players", nick: "NickName", wins: "Wins", played: "TimePlayed", seen: "UpdatedAt"},
	},
	"pyplanet": {
		name: "pyplanet", label: "PyPlanet", source: proto.SourceTrackmania, program: toolPyplanet, tools: []*tool{toolMariaDB, toolPyplanet},
		switches: []proto.TrackSwitch{
			{ID: "local_records", Label: "Rekorde", On: true}, {ID: "jukebox", Label: "Jukebox, Maps wünschen", On: true}, {ID: "karma", Label: "Karma, Maps bewerten", On: true},
			{ID: "live_rankings", Label: "Live-Platzierung", On: true}, {ID: "best_cps", Label: "Beste Checkpoint-Zeiten", On: true}, {ID: "currentcps", Label: "Checkpoints der anderen Fahrer", On: false},
			{ID: "sector_times", Label: "Sektorzeiten", On: true}, {ID: "rankings", Label: "Rangliste des Servers", On: true}, {ID: "voting", Label: "Abstimmungen im Chat", On: true},
			{ID: "mx", Label: "Maps von Trackmania Exchange im Spiel hinzufügen", On: true}, {ID: "info", Label: "Informationen zu Map und Server", On: true}, {ID: "clock", Label: "Uhr", On: true},
			{ID: "funcmd", Label: "Spaßbefehle im Chat", On: true}, {ID: "dynatime", Label: "Zeitlimit passend zur Länge der Map", On: false}, {ID: "queue", Label: "Warteschlange, wenn der Server voll ist", On: false},
			{ID: "ads", Label: "Discord- und PayPal-Logo", On: false},
		},
		configure: configurePyplanet, run: runPyplanet,
		query: recordNames{maps: "map", mapID: "id", mapName: "name", records: "localrecord", recordMap: "map_id", recordPlayer: "player_id", time: "score", date: "updated_at",
			players: "player", nick: "nickname", wins: "0", played: "total_playtime", seen: "last_seen"},
	},
}

func (a *Agent) controllerOf(id int64) *controller {
	s, err := readText(a.serverDir(id), controllerNow)
	if err != nil {
		return nil
	}
	c := controllers[strings.TrimSpace(s)]
	if c == nil || (c.source == proto.SourceForever) != a.isForever(id) {
		return nil
	}
	return c
}

func (a *Agent) hasTools(c *controller) bool {
	return !slices.ContainsFunc(c.tools, func(t *tool) bool { return !a.hasTool(t) })
}

func (a *Agent) controllerState(id int64, st *proto.TrackExtrasState) {
	c := a.controllerOf(id)
	if c == nil {
		return
	}
	st.Controller, st.Missing = c.name, !a.hasTools(c)
	for _, s := range a.pluginsOf(id, c) {
		if on, ok := st.Switches[s.ID]; ok {
			s.On = on
		}
		st.Plugins = append(st.Plugins, s)
	}
	st.Log = tail(filepath.Join(a.logDir(id), controllerLog), 60)
}

var ownPlugin = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.php$`)

// pluginsOf adds the plugins that the owner uploaded.
func (a *Agent) pluginsOf(id int64, c *controller) []proto.TrackSwitch {
	out := slices.Clone(c.switches)
	if c.name != "xaseco" {
		return out
	}
	original, _ := fs.ReadDir(os.DirFS(a.toolDir(toolXaseco)), "plugins")
	known := map[string]bool{}
	for _, e := range original {
		known[e.Name()] = true
	}
	if len(known) == 0 {
		return out
	}
	have, _ := fs.ReadDir(os.DirFS(a.serverDir(id)), controllerDir+"/xaseco/plugins")
	for _, e := range have {
		if e.Type().IsRegular() && !known[e.Name()] && ownPlugin.MatchString(e.Name()) {
			out = append(out, proto.TrackSwitch{ID: e.Name(), Label: "Eigenes Plugin: " + e.Name()})
		}
	}
	return out
}

func (a *Agent) setController(w http.ResponseWriter, r *http.Request, id int64) {
	var req proto.TrackController
	if !decode(w, r, &req) {
		return
	}
	c := controllers[req.Name]
	if _, err := os.Stat(a.marker(id)); err != nil {
		fail(w, http.StatusConflict, "Der Server ist noch nicht fertig installiert")
		return
	}
	if req.Name != "" && (c == nil || (c.source == proto.SourceForever) != a.isForever(id)) {
		fail(w, http.StatusBadRequest, "Diesen Controller gibt es für das Spiel nicht")
		return
	}
	message := "Der Controller wird entfernt"
	if c != nil {
		message = c.label + " wird installiert"
	}
	accepted(w, a.startJob(id, proto.StateBusy, message, true, func(j *job) error {
		root, err := os.OpenRoot(a.serverDir(id))
		if err != nil {
			return err
		}
		defer root.Close()
		if c == nil {
			// The records stay for a later installation.
			if err := root.Remove(controllerNow); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		}
		return a.installController(root, id, c, func(s string) { a.report(j, s, 0) })
	}))
}

func (a *Agent) installController(root *os.Root, id int64, c *controller, say func(string)) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := a.ensureTools(ctx, c.tools, say); err != nil {
		return err
	}
	if _, ok := a.loadExtras(id); !ok { // the slave has to connect for the records
		if err := a.saveExtras(id, proto.TrackExtras{}); err != nil {
			return err
		}
	}
	if err := root.MkdirAll(controllerDir, 0o750); err != nil {
		return err
	}
	if _, err := root.Stat(databaseKey); err != nil {
		if err := root.WriteFile(databaseKey, []byte(rand.Text()), 0o600); err != nil {
			return err
		}
	}
	if c.copied {
		say(c.label + " wird eingerichtet")
		if err := copyProgram(root, a.toolDir(c.program), controllerDir+"/"+c.name, c.own); err != nil {
			return err
		}
	}
	say("Die Datenbank wird angelegt")
	if err := a.createDatabase(ctx, id, root, c); err != nil {
		return err
	}
	return root.WriteFile(controllerNow, []byte(c.name), 0o640)
}

// copyProgram copies a program into the server folder. Files of the owner stay.
func copyProgram(root *os.Root, from, to string, own *regexp.Regexp) error {
	return fs.WalkDir(os.DirFS(from), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := path.Join(to, p)
		if d.IsDir() {
			return root.MkdirAll(target, 0o750)
		}
		if d.Type()&fs.ModeSymlink != 0 { // .bin of npm, not needed to run
			return nil
		}
		if _, err := root.Lstat(target); err == nil && own.MatchString(p) {
			return nil
		}
		f, err := os.Open(filepath.Join(from, p))
		if err != nil {
			return err
		}
		defer f.Close()
		_ = root.Remove(target)
		out, err := root.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return errors.Join(err, out.Close())
	})
}

// --- databases ---

func (a *Agent) databasePassword(id int64) (string, error) {
	s, err := readText(a.serverDir(id), databaseKey)
	if err != nil || !regexp.MustCompile(`^[A-Za-z0-9]{20,64}$`).MatchString(s) {
		return "", errors.New("das Passwort der Datenbank fehlt")
	}
	return s, nil
}

func (a *Agent) postgresArgs(id int64) (argv, env []string) {
	bin := a.toolDir(toolPostgres) + "/usr/lib/postgresql/16/bin/"
	argv = []string{bin + "postgres", "-D", filepath.Join(a.serverDir(id), postgresFolder), "-c", "listen_addresses=", "-c", "unix_socket_directories=" + a.logDir(id),
		"-c", "unix_socket_permissions=0700", "-c", "jit=off", "-c", "shared_buffers=16MB", "-c", "max_connections=30", "-c", "huge_pages=off"}
	return argv, []string{a.libraries(toolPostgres), "HOME=" + a.serverDir(id), "PATH=/usr/bin:/bin", "LANG=C.UTF-8", "TZ=UTC"}
}

func (a *Agent) mariaArgs(id int64) (argv, env []string) {
	t := a.toolDir(toolMariaDB)
	share := t + "/usr/share/mysql"
	argv = []string{t + "/usr/sbin/mariadbd", "--no-defaults", "--datadir=" + filepath.Join(a.serverDir(id), mariaFolder), "--lc-messages-dir=" + share,
		"--plugin-dir=" + t + "/usr/lib/mysql/plugin", "--character-sets-dir=" + share + "/charsets", "--socket=" + filepath.Join(a.logDir(id), mariaSocket),
		"--pid-file=" + filepath.Join(a.logDir(id), "mariadb.pid"), "--skip-networking", "--skip-log-bin", "--local-infile=0", "--innodb-log-file-size=8M", "--innodb-buffer-pool-size=16M",
		"--key-buffer-size=4M", "--aria-pagecache-buffer-size=8M", "--performance-schema=off", "--max-connections=30", "--sql-mode=NO_ENGINE_SUBSTITUTION",
		"--character-set-server=utf8mb4", "--collation-server=utf8mb4_unicode_ci"}
	return argv, []string{a.libraries(toolMariaDB), "HOME=" + a.serverDir(id), "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
}

func (a *Agent) createDatabase(ctx context.Context, id int64, root *os.Root, c *controller) error {
	folder, ready := mariaFolder, mariaFolder+"/gsw-fertig"
	if c.postgres {
		folder, ready = postgresFolder, postgresFolder+"/gsw-fertig"
	}
	if _, err := root.Stat(ready); err == nil {
		return nil
	}
	password, err := a.databasePassword(id)
	if err != nil {
		return err
	}
	if err := root.RemoveAll(folder); err != nil { // incomplete
		return err
	}
	if err := errors.Join(root.MkdirAll(folder, 0o700), os.MkdirAll(a.logDir(id), 0o700)); err != nil {
		return err
	}
	logf, err := openLog(filepath.Join(a.logDir(id), databaseLog))
	if err != nil {
		return err
	}
	defer logf.Close()
	if c.postgres {
		argv, env := a.postgresArgs(id)
		// Not in a folder of the game server: it could lay a link there and make
		// the slave overwrite its own key.
		key, err := os.CreateTemp(a.cfg.State, "db-*.key")
		if err != nil {
			return err
		}
		defer os.Remove(key.Name())
		if _, err := key.WriteString(password + "\n"); errors.Join(err, key.Close()) != nil {
			return errors.New("das Passwort der Datenbank ließ sich nicht schreiben")
		}
		if err := command(ctx, a.serverDir(id), env, logf, filepath.Dir(argv[0])+"/initdb", "-D", argv[2], "-U", databaseUser, "--pwfile="+key.Name(),
			"-A", "scram-sha-256", "-E", "UTF8", "--locale=C", "--no-instructions"); err != nil {
			return err
		}
		if err := a.feed(ctx, id, append([]string{argv[0], "--single", "-j"}, append(argv[1:3:3], "postgres")...), env, logf, strings.NewReader("CREATE DATABASE "+databaseUser+";\n\n")); err != nil {
			return err
		}
	} else {
		argv, env := a.mariaArgs(id)
		share := a.toolDir(toolMariaDB) + "/usr/share/mysql/"
		parts := []io.Reader{strings.NewReader("create database mysql;\nuse mysql;\n")}
		for _, n := range []string{"mysql_system_tables.sql", "mysql_performance_tables.sql", "mysql_system_tables_data.sql", "fill_help_tables.sql"} {
			f, err := os.Open(share + n)
			if err != nil {
				return err
			}
			defer f.Close()
			parts = append(parts, f, strings.NewReader("\n"))
		}
		parts = append(parts, strings.NewReader("flush privileges;\ncreate user '"+databaseUser+"'@'localhost' identified by '"+password+"';\ncreate database "+databaseUser+
			" character set utf8mb4 collate utf8mb4_unicode_ci;\ngrant all on "+databaseUser+".* to '"+databaseUser+"'@'localhost';\nflush privileges;\n"))
		if err := a.feed(ctx, id, append(argv, "--bootstrap"), env, logf, io.MultiReader(parts...)); err != nil {
			return err
		}
	}
	return root.WriteFile(ready, nil, 0o600)
}

// feed runs a program with input.
func (a *Agent) feed(ctx context.Context, id int64, argv, env []string, logf io.Writer, in io.Reader) error {
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Dir, c.Env, c.Stdout, c.Stderr, c.WaitDelay = a.serverDir(id), env, logf, logf, 5*time.Second
	c.Stdin = in
	if err := c.Run(); err != nil {
		return fmt.Errorf("die Datenbank ließ sich nicht anlegen (%w), siehe Protokoll", err)
	}
	return nil
}

// --- start ---

// controllerSides writes the settings of the controller and describes the
// programs that run beside the game.
func (a *Agent) controllerSides(id int64, req proto.StartRequest) ([]Side, error) {
	c := a.controllerOf(id)
	if c == nil {
		return nil, nil
	}
	if !a.hasTools(c) {
		return nil, errors.New("auf diesem Slave fehlen die Programme für " + c.label)
	}
	logs := a.logDir(id)
	if len(filepath.Join(logs, postgresSocket)) > maxSocketLength {
		return nil, errors.New("der Pfad des Slaves ist zu lang für die Datenbank")
	}
	if err := os.MkdirAll(logs, 0o700); err != nil {
		return nil, err
	}
	conf := controllerConfig{port: req.QueryPort, password: req.QueryPassword, sockets: logs, switches: a.pluginsOf(id, c)}
	var err error
	if conf.database, err = a.databasePassword(id); err != nil {
		return nil, err
	}
	if c.source == proto.SourceForever {
		if s, err := readText(a.serverDir(id), "GameData/Config/gsw.txt"); err == nil {
			conf.login, _ = settings.Get(settings.Elem, s, "masterserver_account>login")
			conf.united, _ = settings.Get(settings.Elem, s, "system_config>packmask")
		}
	}
	x, _ := a.loadExtras(id)
	if err := checkExtras(&x); err != nil {
		return nil, err
	}
	if err := c.configure(a, id, conf, x); err != nil {
		return nil, err
	}
	// Left behind after a crash. The server does not run now.
	for _, f := range []string{postgresSocket, postgresSocket + ".lock", mariaSocket, "mariadb.pid"} {
		_ = os.Remove(filepath.Join(logs, f))
	}
	if root, err := os.OpenRoot(a.serverDir(id)); err == nil {
		_ = root.Remove(postgresFolder + "/postmaster.pid")
		root.Close()
	}
	db := Side{Name: "MariaDB", Dir: a.serverDir(id), Log: filepath.Join(logs, databaseLog), Ready: filepath.Join(logs, mariaSocket)}
	db.Argv, db.Env = a.mariaArgs(id)
	if c.postgres {
		db.Name, db.Ready = "PostgreSQL", filepath.Join(logs, postgresSocket)
		db.Argv, db.Env = a.postgresArgs(id)
	}
	main := Side{Name: c.label, Dir: filepath.Join(a.serverDir(id), controllerDir, c.name), Log: filepath.Join(logs, controllerLog)}
	main.Argv, main.Env = c.run(a, id)
	main.Env = append(main.Env, "HOME="+a.serverDir(id), "LANG=C.UTF-8")
	main.Env = append(main.Env, proxyEnv()...)
	return []Side{db, main}, nil
}

// editFile changes a file of the server.
func (a *Agent) editFile(id int64, name string, edit func(string) string) error {
	name = controllerDir + "/" + name
	s, err := readText(a.serverDir(id), name)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if n := edit(s); n != s {
		return a.putFile(id, name, n)
	}
	return nil
}

func (a *Agent) putFile(id int64, name, content string) error {
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
		return err
	}
	_ = root.Remove(name + ".neu")
	if err := root.WriteFile(name+".neu", []byte(content), 0o600); err != nil {
		return err
	}
	return root.Rename(name+".neu", name)
}

func switchOn(x proto.TrackExtras, s proto.TrackSwitch) bool {
	if on, ok := x.Switches[s.ID]; ok {
		return on
	}
	return s.On
}

var trakmanEnabled = regexp.MustCompile(`(?m)^(\s*isEnabled:\s*)(true|false)`)

func configureTrakman(a *Agent, id int64, c controllerConfig, x proto.TrackExtras) error {
	mask := "nations"
	if c.united == "united" {
		mask = "united"
	}
	var env strings.Builder
	set := func(k, v string) { fmt.Fprintf(&env, "%s='%s'\n", k, strings.ReplaceAll(v, "'", "")) }
	set("SERVER_IP", "127.0.0.1")
	set("SERVER_PORT", strconv.Itoa(c.port))
	set("SUPER_ADMIN_NAME", "SuperAdmin")
	set("SUPER_ADMIN_PASSWORD", c.password)
	set("SERVER_PACKMASK", mask)
	set("DB_USER", databaseUser)
	set("DB_PASSWORD", c.database)
	set("DB_NAME", databaseUser)
	set("DB_IP", c.sockets)
	set("DB_PORT", "5432")
	if len(x.Admins) > 0 {
		set("OWNER_LOGIN", x.Admins[0])
	}
	if x.Dedimania != "" {
		set("DEDIMANIA_PASSWORD", x.Dedimania)
	}
	set("LOG_LEVEL", "2")
	set("CONSOLE_LOG_DISABLED", "NO")
	set("DISCORD_LOG_ENABLED", "NO")
	if err := a.putFile(id, controllerDir+"/trakman/.env", env.String()); err != nil {
		return err
	}
	for _, s := range c.switches {
		on := switchOn(x, s) && (s.ID != "dedimania" || x.Dedimania != "")
		if err := a.editFile(id, "trakman/built/plugins/"+s.ID+"/Config.js", func(t string) string {
			return trakmanEnabled.ReplaceAllString(t, "${1}"+strconv.FormatBool(on))
		}); err != nil {
			return err
		}
	}
	return nil
}

func runTrakman(a *Agent, _ int64) (argv, env []string) {
	return []string{a.toolDir(toolNode) + "/bin/node", "--max-old-space-size=300", "built/src/Main.js"}, []string{"PATH=" + a.toolDir(toolNode) + "/bin:/usr/bin:/bin", "NO_COLOR=1"}
}

// tag replaces the content of an element, the first one after another element.
func tag(s, after, name, value string) string {
	from := 0
	if after != "" {
		if from = strings.Index(s, "<"+after+">"); from < 0 {
			return s
		}
	}
	i := strings.Index(s[from:], "<"+name+">")
	if i < 0 {
		return s
	}
	i += from + len(name) + 2
	j := strings.Index(s[i:], "</"+name+">")
	if j < 0 {
		return s
	}
	return s[:i] + value + s[i+j:]
}

var xasecoBase = []string{"plugin.localdatabase.php", "plugin.rounds.php", "chat.admin.php", "chat.help.php", "chat.records.php", "chat.records2.php", "chat.recrels.php",
	"chat.dedimania.php", "chat.players.php", "chat.players2.php", "chat.wins.php", "chat.laston.php", "chat.lastwin.php", "chat.stats.php", "chat.server.php", "chat.songmod.php",
	"chat.me.php", "plugin.muting.php", "plugin.tmxinfo.php", "plugin.track.php", "plugin.checkpoints.php", "plugin.dedimania.php", "plugin.rasp.php", "plugin.rasp_jukebox.php",
	"plugin.rasp_chat.php", "plugin.rasp_karma.php", "plugin.rasp_nextmap.php", "plugin.rasp_nextrank.php", "plugin.rasp_votes.php", "plugin.chatlog.php", "plugin.msglog.php",
	"plugin.style.php", "plugin.panels.php", "plugin.donate.php", "plugin.rpoints.php", "plugin.autotime.php", "jfreu.plugin.php", "mistral.idlekick.php"}

func configureXaseco(a *Agent, id int64, c controllerConfig, x proto.TrackExtras) error {
	admins := x.Admins
	if len(admins) == 0 {
		admins = []string{noAdmin}
	}
	list := "\n"
	for _, l := range admins {
		list += "      <tmlogin>" + attr(l) + "</tmlogin> <ipaddress></ipaddress>\n"
	}
	dedi := x.Dedimania != "" && c.login != "" && switchOn(x, c.switches[0])
	off := map[string]bool{"chat.dedimania.php": !dedi, "plugin.dedimania.php": !dedi}
	plugins := slices.Clone(xasecoBase)
	for _, s := range c.switches[1:] {
		off[s.ID] = !switchOn(x, s)
		if !slices.Contains(plugins, s.ID) {
			plugins = append(plugins, s.ID)
		}
	}
	xml := "<?xml version=\"1.0\" encoding=\"utf-8\" ?>\n<!-- Diese Datei schreibt das Webinterface bei jedem Start. -->\n<aseco_plugins>\n"
	for _, p := range plugins {
		if !off[p] {
			xml += "\t<plugin>" + attr(p) + "</plugin>\n"
		}
	}
	return errors.Join(
		a.editFile(id, "xaseco/config.xml", func(s string) string {
			s = tag(s, "", "masteradmins", list+"    ")
			s = tag(s, "tmserver", "password", c.password)
			return tag(s, "tmserver", "port", strconv.Itoa(c.port))
		}),
		a.editFile(id, "xaseco/localdatabase.xml", func(s string) string {
			s = tag(s, "", "mysql_login", databaseUser)
			s = tag(s, "", "mysql_password", c.database)
			s = tag(s, "", "mysql_charset", "utf8mb4")
			return tag(s, "", "mysql_database", databaseUser)
		}),
		a.editFile(id, "xaseco/dedimania.xml", func(s string) string {
			s = tag(s, "masterserver_account", "login", attr(c.login))
			s = tag(s, "masterserver_account", "password", attr(x.Dedimania))
			return tag(s, "masterserver_account", "nation", "GER")
		}),
		a.putFile(id, controllerDir+"/xaseco/plugins.xml", xml+"</aseco_plugins>\n"))
}

func runXaseco(a *Agent, id int64) (argv, env []string) {
	php := a.toolDir(toolPHP)
	argv = []string{php + "/usr/bin/php8.3", "-n", "-d", "extension_dir=" + php + "/usr/lib/php/20230831"}
	for _, e := range []string{"mysqlnd", "mysqli", "xml", "dom", "simplexml", "mbstring", "curl", "iconv", "ctype", "posix", "fileinfo", "tokenizer", "exif", "sockets"} {
		argv = append(argv, "-d", "extension="+e)
	}
	argv = append(argv, "-d", "mysqli.default_socket="+filepath.Join(a.logDir(id), mariaSocket), "-d", "memory_limit=256M", "-d", "date.timezone="+localZone(), "aseco.php", "TMF")
	return argv, []string{a.libraries(toolPHP), "PATH=/usr/bin:/bin"}
}

// localZone is the name of the time zone of the machine.
func localZone() string {
	if p, err := os.Readlink("/etc/localtime"); err == nil {
		if _, zone, ok := strings.Cut(p, "zoneinfo/"); ok && regexp.MustCompile(`^[A-Za-z0-9_+/-]+$`).MatchString(zone) {
			return zone
		}
	}
	return "UTC"
}

const pyplanetSettings = `# Diese Datei schreibt das Webinterface bei jedem Start. Eigene Werte gehören in eigene.py.
import json, os
ROOT_PATH = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TMP_PATH = os.path.join(ROOT_PATH, 'tmp')
os.makedirs(TMP_PATH, exist_ok=True)
with open(os.path.join(ROOT_PATH, 'gsw.json')) as f:
	_g = json.load(f)
DEBUG = False
POOLS = ['default']
OWNERS = {'default': _g['owners']}
SELF_UPGRADE = False
ALLOW_SLOTS_CHANGE = False
DATABASES = {'default': {'ENGINE': 'peewee_async.MySQLDatabase', 'NAME': _g['user'], 'OPTIONS': {
	'unix_socket': _g['socket'], 'user': _g['user'], 'password': _g['database'], 'charset': 'utf8mb4'}}}
DEDICATED = {'default': {'HOST': '127.0.0.1', 'PORT': str(_g['port']), 'USER': 'SuperAdmin', 'PASSWORD': _g['password']}}
MAP_MATCHSETTINGS = {'default': 'gsw.txt'}
BLACKLIST_FILE = {'default': 'blacklist.txt'}
GUESTLIST_FILE = {'default': 'guestlist.txt'}
STORAGE = {'default': {'DRIVER': 'pyplanet.core.storage.drivers.local.LocalDriver', 'OPTIONS': {}}}
SONGS = {'default': []}
APPS = {'default': ['pyplanet.apps.contrib.' + a for a in _g['apps']]}
try:
	from .eigene import *
except ImportError:
	pass
`

const pyplanetStart = `import os, sys
os.environ['PYPLANET_SETTINGS_METHOD'] = 'python'
os.environ['PYPLANET_SETTINGS_MODULE'] = 'settings'
if __name__ == '__main__':
	sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
	from pyplanet.core.management import execute_from_command_line
	execute_from_command_line(sys.argv)
`

func configurePyplanet(a *Agent, id int64, c controllerConfig, x proto.TrackExtras) error {
	apps := []string{"admin", "players"}
	for _, s := range c.switches {
		if switchOn(x, s) {
			apps = append(apps, s.ID)
		}
	}
	b, _ := json.Marshal(map[string]any{"owners": append([]string{}, x.Admins...), "user": databaseUser, "database": c.database, "password": c.password, "port": c.port,
		"socket": filepath.Join(c.sockets, mariaSocket), "apps": apps})
	const dir = controllerDir + "/pyplanet/"
	return errors.Join(a.putFile(id, dir+"gsw.json", string(b)), a.putFile(id, dir+"settings/__init__.py", pyplanetSettings), a.putFile(id, dir+"manage.py", pyplanetStart))
}

func runPyplanet(a *Agent, _ int64) (argv, env []string) {
	t := a.toolDir(toolPyplanet)
	return []string{t + "/home/bin/python3.8", "manage.py", "start", "--pool=default"},
		[]string{"PYTHONPATH=" + t + "/packages", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1", "PATH=/usr/bin:/bin"}
}

// --- records ---

// recordNames are the names of tables and columns. They never come from outside.
type recordNames struct {
	maps, mapID, mapName                         string
	records, recordMap, recordPlayer, time, date string
	players, nick, wins, played, seen            string
}

type recordCache struct {
	at   time.Time
	want int64
	r    proto.TrackRecords
}

func (a *Agent) openDatabase(id int64, c *controller) (*sql.DB, error) {
	password, err := a.databasePassword(id)
	if err != nil {
		return nil, err
	}
	if c.postgres {
		q := url.Values{"host": {a.logDir(id)}, "user": {databaseUser}, "password": {password}, "dbname": {databaseUser}, "sslmode": {"disable"}, "connect_timeout": {"5"}}
		return sql.Open("postgres", "postgres:///?"+q.Encode())
	}
	conf := mysql.NewConfig()
	conf.User, conf.Passwd, conf.DBName, conf.Net, conf.Addr = databaseUser, password, databaseUser, "unix", filepath.Join(a.logDir(id), mariaSocket)
	conf.Timeout, conf.ReadTimeout = 5*time.Second, 15*time.Second
	conn, err := mysql.NewConnector(conf)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(conn), nil
}

func (a *Agent) readRecords(ctx context.Context, id int64, c *controller, want int64) (r proto.TrackRecords, err error) {
	db, err := a.openDatabase(id, c)
	if err != nil {
		return r, err
	}
	defer db.Close()
	n := c.query
	wins, epoch := "p."+n.wins, "COALESCE(UNIX_TIMESTAMP(%s),0)"
	if n.wins == "0" {
		wins = "0"
	}
	if c.postgres {
		epoch = "COALESCE(EXTRACT(EPOCH FROM %s)::bigint,0)"
	}
	fill := strings.NewReplacer("{maps}", n.maps, "{mapID}", n.mapID, "{mapName}", n.mapName, "{records}", n.records, "{rm}", n.recordMap, "{rp}", n.recordPlayer,
		"{time}", n.time, "{date}", n.date, "{players}", n.players, "{nick}", n.nick, "{wins}", wins, "{played}", n.played, "{seen}", n.seen,
		"{dateE}", fmt.Sprintf(epoch, "r."+n.date), "{seenE}", fmt.Sprintf(epoch, "p."+n.seen))
	query := func(q string, scan func(*sql.Rows) error, args ...any) error {
		rows, err := db.QueryContext(ctx, fill.Replace(q), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	err = query(`SELECT m.{mapID}, m.{mapName}, COUNT(r.{time}), COALESCE(MIN(r.{time}),0),
		COALESCE((SELECT p.{nick} FROM {records} x JOIN {players} p ON p.id=x.{rp} WHERE x.{rm}=m.{mapID} ORDER BY x.{time}, x.{date} LIMIT 1),'')
		FROM {maps} m LEFT JOIN {records} r ON r.{rm}=m.{mapID} GROUP BY m.{mapID}, m.{mapName} ORDER BY 3 DESC, 2 LIMIT 1000`, func(rows *sql.Rows) error {
		var m proto.TrackRecordMap
		err := rows.Scan(&m.ID, &m.Name, &m.Records, &m.Best, &m.Holder)
		m.Name, m.Holder = trackName(m.Name), trackName(m.Holder)
		r.Maps = append(r.Maps, m)
		return err
	})
	if err != nil {
		return r, err
	}
	if len(r.Maps) > 0 {
		r.Map = r.Maps[0].ID
		current := ""
		if s := a.trackSession(id); s != nil {
			s.mu.Lock()
			current = trackName(s.mapName)
			s.mu.Unlock()
		}
		for _, m := range r.Maps {
			if m.ID == want {
				r.Map = want
				break
			}
			if m.Name == current {
				r.Map = m.ID
			}
		}
	}
	err = query(`SELECT p.{nick}, r.{time}, {dateE} FROM {records} r JOIN {players} p ON p.id=r.{rp} WHERE r.{rm}=`+strconv.FormatInt(r.Map, 10)+` ORDER BY r.{time}, r.{date} LIMIT 100`, func(rows *sql.Rows) error {
		x := proto.TrackRecord{Rank: len(r.Records) + 1}
		err := rows.Scan(&x.Name, &x.Time, &x.Date)
		x.Name = trackName(x.Name)
		r.Records = append(r.Records, x)
		return err
	})
	if err != nil {
		return r, err
	}
	err = query(`SELECT p.{nick}, COUNT(r.{time}), COALESCE(SUM(CASE WHEN r.{time}=b.best THEN 1 ELSE 0 END),0), {wins}, p.{played}, {seenE}
		FROM {players} p LEFT JOIN {records} r ON r.{rp}=p.id LEFT JOIN (SELECT {rm} AS bm, MIN({time}) AS best FROM {records} GROUP BY {rm}) b ON b.bm=r.{rm}
		GROUP BY p.id, p.{nick}, p.{played}, p.{seen}`+map[bool]string{true: "", false: ", {wins}"}[wins == "0"]+` ORDER BY 2 DESC, 5 DESC LIMIT 100`, func(rows *sql.Rows) error {
		var p proto.TrackVisitor
		err := rows.Scan(&p.Name, &p.Records, &p.Firsts, &p.Wins, &p.Played, &p.Seen)
		p.Name = trackName(p.Name)
		r.Players = append(r.Players, p)
		return err
	})
	return r, err
}

// cachedRecords keeps the answer for a moment, because anybody can open the public page.
func (a *Agent) cachedRecords(id, want int64) (proto.TrackRecords, error) {
	c := a.controllerOf(id)
	if c == nil {
		return proto.TrackRecords{}, errors.New("Rekorde sammelt der Server erst mit einem Controller")
	}
	if a.runner.State(id) != proto.StateRunning {
		return proto.TrackRecords{}, errors.New("Die Rekorde lassen sich lesen, solange der Server läuft")
	}
	a.recordMu.Lock() // one query at a time
	defer a.recordMu.Unlock()
	a.mu.Lock()
	have := a.records[id]
	a.mu.Unlock()
	if have.want == want && time.Since(have.at) < 15*time.Second {
		return have.r, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	r, err := a.readRecords(ctx, id, c, want)
	if err != nil {
		var netErr *net.OpError
		if errors.As(err, &netErr) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			err = errors.New("Die Datenbank startet gerade noch oder läuft nicht")
		}
		return r, err
	}
	a.mu.Lock()
	a.records[id] = recordCache{at: time.Now(), want: want, r: r}
	a.mu.Unlock()
	return r, nil
}

func (a *Agent) getRecords(w http.ResponseWriter, r *http.Request, id int64) {
	want, _ := strconv.ParseInt(cmp.Or(r.URL.Query().Get("map"), "0"), 10, 64)
	res, err := a.cachedRecords(id, want)
	if err != nil {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	reply(w, res)
}
