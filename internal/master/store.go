// Package master is the web interface and control centre.
package master

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

const schema = `
CREATE TABLE IF NOT EXISTS users(
  id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  email TEXT NOT NULL COLLATE NOCASE, pwhash TEXT NOT NULL, role TEXT NOT NULL,
  must_change INTEGER NOT NULL, totp BLOB, totp_step INTEGER NOT NULL DEFAULT 0,
  last_login INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS sessions(
  token BLOB PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  area TEXT NOT NULL, expires INTEGER NOT NULL);
-- phones that stay signed in with the app
CREATE TABLE IF NOT EXISTS devices(
  id INTEGER PRIMARY KEY AUTOINCREMENT, token BLOB NOT NULL UNIQUE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, created INTEGER NOT NULL, used INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS resets(
  token BLOB PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS slaves(
  id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  host TEXT NOT NULL, port INTEGER NOT NULL, key BLOB NOT NULL, max_ram INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS servers(
  id INTEGER PRIMARY KEY AUTOINCREMENT, slave_id INTEGER NOT NULL REFERENCES slaves(id),
  owner_id INTEGER NOT NULL REFERENCES users(id), name TEXT NOT NULL, game TEXT NOT NULL,
  ram INTEGER NOT NULL, command TEXT NOT NULL, ports TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS clusters(
  id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL,
  slave_id INTEGER NOT NULL REFERENCES slaves(id) ON DELETE CASCADE,
  game TEXT NOT NULL, key TEXT NOT NULL UNIQUE);
CREATE TABLE IF NOT EXISTS perms(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  server_id INTEGER NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  start INTEGER NOT NULL, console INTEGER NOT NULL, startcmd INTEGER NOT NULL,
  PRIMARY KEY(user_id, server_id));
CREATE TABLE IF NOT EXISTS steam_accounts(
  id INTEGER PRIMARY KEY AUTOINCREMENT, label TEXT NOT NULL UNIQUE COLLATE NOCASE,
  username TEXT NOT NULL, password BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS schedules(
  id INTEGER PRIMARY KEY AUTOINCREMENT, server_id INTEGER NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  action TEXT NOT NULL, minute INTEGER NOT NULL, days INTEGER NOT NULL, keep INTEGER NOT NULL,
  last_day TEXT NOT NULL DEFAULT '', last_result TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS restarts(
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  at INTEGER NOT NULL, by TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS bans(
  server_id INTEGER NOT NULL REFERENCES servers(id) ON DELETE CASCADE, key TEXT NOT NULL,
  player TEXT NOT NULL, steam TEXT NOT NULL, name TEXT NOT NULL, at INTEGER NOT NULL, by TEXT NOT NULL,
  PRIMARY KEY(server_id, key));
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS audit(ts INTEGER NOT NULL, who TEXT NOT NULL, what TEXT NOT NULL);
-- server IDs start at 1001 and are never reused
INSERT INTO sqlite_sequence(name, seq) SELECT 'servers', 1000
  WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='servers');
`

type User struct {
	ID         int64
	Name       string
	Email      string
	PwHash     string
	Role       string
	MustChange bool
	TOTP       []byte // encrypted, nil until set up
	TOTPStep   int64
	LastLogin  int64
	SFTP       string // hash of the password for SFTP, "" = off
}

type Slave struct {
	ID    int64
	Name  string
	Host  string
	Port  int
	Key   string
	MaxMB int
	// SFTPPort is where users reach their files, 0 = off.
	SFTPPort int
}

type SteamAccount struct {
	ID       int64
	Label    string
	User     string
	Password string
}

type Server struct {
	ID      int64
	SlaveID int64
	OwnerID int64
	Name    string
	Game    string
	RAMMB   int
	Command string
	Ports   map[string]int // placeholder name -> port number
	AppID   int            // only for servers without a template
	Account int64          // Steam account, 0 = anonymous
	Slots   int            // maximum players, 0 = as the game has it
	Version string         // Minecraft version, "" = newest
	// GameName is {NAME} in start commands and first configuration files. Name
	// is only shown in this interface.
	GameName   string
	ClusterID  int64  // 0 = none
	ClusterKey string // read only
}

// Perm is what a user may do with one assigned server.
type Perm struct{ Start, Console, StartCmd, Settings, Files, Mods, Backups, Update, Manager bool }

// ownerPerm is what the owner of a new server gets.
var ownerPerm = Perm{Start: true, Console: true, Settings: true, Mods: true}

type Store struct {
	dir  string
	db   *sql.DB
	aead cipher.AEAD
	key  []byte
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	keyFile := filepath.Join(dir, "secret.key")
	k, err := os.ReadFile(keyFile)
	if errors.Is(err, os.ErrNotExist) {
		k = make([]byte, 32)
		rand.Read(k)
		err = os.WriteFile(keyFile, k, 0o600)
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "gsw.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer, small installation
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	// actor is the administrator who views the user area of another account.
	if err := addColumn(db, "sessions", "actor", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "servers", "slots", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "servers", "version", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "servers", "cluster_id", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "perms", "manager", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "users", "sftp", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "slaves", "sftp_port", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addColumn(db, "schedules", "warn", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return nil, err
	}
	if err := addGameName(db); err != nil {
		return nil, err
	}
	return &Store{dir, db, aead, k}, os.Chmod(path, 0o600)
}

var arkSession = regexp.MustCompile(`\?SessionName=([^?"']*)`)

// addGameName separates the name in the game from the one in the interface.
// Existing servers keep the name that players know. ARK takes it from its
// configuration file from now on.
func addGameName(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('servers') WHERE name='game_name'").Scan(&n); err != nil || n > 0 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("ALTER TABLE servers ADD COLUMN game_name TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE servers SET game_name=name"); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT id,name,command FROM servers WHERE game IN ('ark','asa')")
	if err != nil {
		return err
	}
	type row struct {
		id            int64
		name, command string
	}
	var ark []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.command); err != nil {
			rows.Close()
			return err
		}
		ark = append(ark, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range ark {
		if m := arkSession.FindStringSubmatch(r.command); m != nil && m[1] != "" && m[1] != "{NAME}" {
			r.name = m[1]
		}
		if _, err := tx.Exec("UPDATE servers SET game_name=?,command=? WHERE id=?", r.name, arkSession.ReplaceAllString(r.command, ""), r.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func addColumn(db *sql.DB, table, column, def string) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?", table, column).Scan(&n); err != nil || n > 0 {
		return err
	}
	_, err := db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + def)
	return err
}

// migrate adds the columns of the second stage to an existing database.
func migrate(db *sql.DB) error {
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('perms') WHERE name='settings'").Scan(&n); err != nil || n > 0 {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		"ALTER TABLE servers ADD COLUMN app_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE servers ADD COLUMN account_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE perms ADD COLUMN settings INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE perms ADD COLUMN files INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE perms ADD COLUMN mods INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE perms ADD COLUMN backups INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE perms ADD COLUMN upd INTEGER NOT NULL DEFAULT 0",
		"UPDATE perms SET settings=1, mods=1 WHERE user_id=(SELECT owner_id FROM servers WHERE id=server_id)",
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

// derive returns a secret for one purpose.
func (s *Store) derive(purpose string) []byte {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose))
	return m.Sum(nil)
}

func (s *Store) SetSlots(serverID int64, slots int) error {
	_, err := s.db.Exec("UPDATE servers SET slots=? WHERE id=?", slots, serverID)
	return err
}

func (s *Store) SetVersion(serverID int64, version string) error {
	_, err := s.db.Exec("UPDATE servers SET version=? WHERE id=?", version, serverID)
	return err
}

// Seal and Open encrypt values that must be readable again (keys, passwords).
func (s *Store) Seal(v string) []byte { return s.aead.Seal(nil, nil, []byte(v), nil) }

func (s *Store) Open(b []byte) (string, error) {
	p, err := s.aead.Open(nil, nil, b, nil)
	return string(p), err
}

const userCols = "id,name,email,pwhash,role,must_change,totp,totp_step,last_login,sftp"

func scanUser(r interface{ Scan(...any) error }) (User, error) {
	var u User
	err := r.Scan(&u.ID, &u.Name, &u.Email, &u.PwHash, &u.Role, &u.MustChange, &u.TOTP, &u.TOTPStep, &u.LastLogin, &u.SFTP)
	return u, err
}

func (s *Store) UserByID(id int64) (User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE id=?", id))
}

func (s *Store) UserByName(name string) (User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE name=?", name))
}

func (s *Store) users(where string, args ...any) ([]User, error) {
	rows, err := s.db.Query("SELECT "+userCols+" FROM users "+where+" ORDER BY name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) Users() ([]User, error) { return s.users("") }

func (s *Store) CreateUser(name, email, password, role string, mustChange bool) (int64, error) {
	res, err := s.db.Exec("INSERT INTO users(name,email,pwhash,role,must_change) VALUES(?,?,?,?,?)",
		name, email, HashPassword(password), role, mustChange)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) adminCount() (n int, err error) {
	err = s.db.QueryRow("SELECT COUNT(*) FROM users WHERE role=?", RoleAdmin).Scan(&n)
	return
}

var ErrLastAdmin = errors.New("Der letzte Administrator kann weder gelöscht noch herabgestuft werden")

func (s *Store) UpdateUser(id int64, name, email, role string) error {
	u, err := s.UserByID(id)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin && role != RoleAdmin {
		if n, err := s.adminCount(); err != nil || n <= 1 {
			return errors.Join(ErrLastAdmin, err)
		}
	}
	if _, err := s.db.Exec("UPDATE users SET name=?,email=?,role=? WHERE id=?", name, email, role, id); err != nil {
		return err
	}
	if u.Role != role {
		_, err = s.db.Exec("DELETE FROM sessions WHERE user_id=?", id)
		if err == nil {
			_, err = s.db.Exec("DELETE FROM devices WHERE user_id=?", id)
		}
	}
	return err
}

// SetPassword changes a password and signs the user out everywhere.
func (s *Store) SetPassword(id int64, password string, mustChange bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE users SET pwhash=?,must_change=? WHERE id=?", []any{HashPassword(password), mustChange, id}},
		{"DELETE FROM sessions WHERE user_id=? OR actor=?", []any{id, id}},
		{"DELETE FROM devices WHERE user_id=?", []any{id}},
		{"DELETE FROM resets WHERE user_id=?", []any{id}},
	} {
		if _, err := tx.Exec(q.sql, q.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteUser removes an account. Its game servers move to heir.
func (s *Store) DeleteUser(id, heir int64) error {
	u, err := s.UserByID(id)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin {
		if n, err := s.adminCount(); err != nil || n <= 1 {
			return errors.Join(ErrLastAdmin, err)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE servers SET owner_id=? WHERE owner_id=?", heir, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM users WHERE id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Slaves() ([]Slave, error) {
	rows, err := s.db.Query("SELECT id,name,host,port,key,max_ram,sftp_port FROM slaves ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Slave
	for rows.Next() {
		var sl Slave
		var k []byte
		if err := rows.Scan(&sl.ID, &sl.Name, &sl.Host, &sl.Port, &k, &sl.MaxMB, &sl.SFTPPort); err != nil {
			return nil, err
		}
		if sl.Key, err = s.Open(k); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

func (s *Store) Slave(id int64) (Slave, error) {
	all, err := s.Slaves()
	for _, sl := range all {
		if sl.ID == id {
			return sl, nil
		}
	}
	return Slave{}, errors.Join(sql.ErrNoRows, err)
}

func (s *Store) SaveSlave(sl Slave) error {
	if sl.ID == 0 {
		_, err := s.db.Exec("INSERT INTO slaves(name,host,port,key,max_ram,sftp_port) VALUES(?,?,?,?,?,?)",
			sl.Name, sl.Host, sl.Port, s.Seal(sl.Key), sl.MaxMB, sl.SFTPPort)
		return err
	}
	_, err := s.db.Exec("UPDATE slaves SET name=?,host=?,port=?,key=?,max_ram=?,sftp_port=? WHERE id=?",
		sl.Name, sl.Host, sl.Port, s.Seal(sl.Key), sl.MaxMB, sl.SFTPPort, sl.ID)
	return err
}

func (s *Store) DeleteSlave(id int64) error {
	_, err := s.db.Exec("DELETE FROM slaves WHERE id=?", id)
	return err
}

func (s *Store) Servers() ([]Server, error) {
	rows, err := s.db.Query(`SELECT id,slave_id,owner_id,name,game,ram,command,ports,app_id,account_id,slots,version,game_name,cluster_id,
		COALESCE((SELECT key FROM clusters WHERE id=cluster_id),'') FROM servers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Server
	for rows.Next() {
		var v Server
		var ports string
		if err := rows.Scan(&v.ID, &v.SlaveID, &v.OwnerID, &v.Name, &v.Game, &v.RAMMB, &v.Command, &ports, &v.AppID, &v.Account, &v.Slots, &v.Version, &v.GameName, &v.ClusterID, &v.ClusterKey); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ports), &v.Ports); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Server(id int64) (Server, error) {
	all, err := s.Servers()
	for _, v := range all {
		if v.ID == id {
			return v, nil
		}
	}
	return Server{}, errors.Join(sql.ErrNoRows, err)
}

func (s *Store) CreateServer(v Server) (int64, error) {
	ports, _ := json.Marshal(v.Ports)
	res, err := s.db.Exec("INSERT INTO servers(slave_id,owner_id,name,game,ram,command,ports,app_id,account_id,slots,version) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
		v.SlaveID, v.OwnerID, v.Name, v.Game, v.RAMMB, v.Command, string(ports), v.AppID, v.Account, v.Slots, v.Version)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	// The interface name is private, so the game gets a neutral one.
	if _, err := s.db.Exec("UPDATE servers SET game_name=? WHERE id=?", strings.TrimSpace(fmt.Sprintf("%s %d", v.GameName, id)), id); err != nil {
		return 0, err
	}
	p := ownerPerm
	return id, s.SetPerm(v.OwnerID, id, &p)
}

func (s *Store) SetNames(id int64, name, gameName string) error {
	_, err := s.db.Exec("UPDATE servers SET name=?,game_name=? WHERE id=?", name, gameName, id)
	return err
}

func (s *Store) SetCommand(id int64, command string) error {
	_, err := s.db.Exec("UPDATE servers SET command=? WHERE id=?", command, id)
	return err
}

// MoveServer puts a server on another slave.
func (s *Store) MoveServer(id, slaveID int64, ports map[string]int) error {
	b, _ := json.Marshal(ports)
	_, err := s.db.Exec("UPDATE servers SET slave_id=?,ports=? WHERE id=?", slaveID, string(b), id)
	return err
}

func (s *Store) DeleteServer(id int64) error {
	_, err := s.db.Exec("DELETE FROM servers WHERE id=?", id)
	return err
}

func (s *Store) Perm(userID, serverID int64) (Perm, bool) {
	var p Perm
	err := s.db.QueryRow("SELECT start,console,startcmd,settings,files,mods,backups,upd,manager FROM perms WHERE user_id=? AND server_id=?", userID, serverID).
		Scan(&p.Start, &p.Console, &p.StartCmd, &p.Settings, &p.Files, &p.Mods, &p.Backups, &p.Update, &p.Manager)
	return p, err == nil
}

// SetPerm assigns a server to a user; nil removes the assignment.
func (s *Store) SetPerm(userID, serverID int64, p *Perm) error {
	if p == nil {
		_, err := s.db.Exec("DELETE FROM perms WHERE user_id=? AND server_id=?", userID, serverID)
		return err
	}
	_, err := s.db.Exec("INSERT OR REPLACE INTO perms(user_id,server_id,start,console,startcmd,settings,files,mods,backups,upd,manager) VALUES(?,?,?,?,?,?,?,?,?,?,?)",
		userID, serverID, p.Start, p.Console, p.StartCmd, p.Settings, p.Files, p.Mods, p.Backups, p.Update, p.Manager)
	return err
}

func (s *Store) SteamAccounts() ([]SteamAccount, error) {
	rows, err := s.db.Query("SELECT id,label,username,password FROM steam_accounts ORDER BY label")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SteamAccount
	for rows.Next() {
		var a SteamAccount
		var pw []byte
		if err := rows.Scan(&a.ID, &a.Label, &a.User, &pw); err != nil {
			return nil, err
		}
		if a.Password, err = s.Open(pw); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SteamAccount(id int64) (SteamAccount, error) {
	all, err := s.SteamAccounts()
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return SteamAccount{}, errors.Join(sql.ErrNoRows, err)
}

func (s *Store) SaveSteamAccount(a SteamAccount) error {
	if a.ID == 0 {
		_, err := s.db.Exec("INSERT INTO steam_accounts(label,username,password) VALUES(?,?,?)", a.Label, a.User, s.Seal(a.Password))
		return err
	}
	_, err := s.db.Exec("UPDATE steam_accounts SET label=?,username=?,password=? WHERE id=?", a.Label, a.User, s.Seal(a.Password), a.ID)
	return err
}

func (s *Store) DeleteSteamAccount(id int64) error {
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM servers WHERE account_id=?", id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return errors.New("Der Zugang wird noch von Servern benutzt.")
	}
	_, err := s.db.Exec("DELETE FROM steam_accounts WHERE id=?", id)
	return err
}

func (s *Store) SetAccount(serverID, accountID int64) error {
	_, err := s.db.Exec("UPDATE servers SET account_id=? WHERE id=?", accountID, serverID)
	return err
}

func (s *Store) Setting(k string) []byte {
	var v []byte
	_ = s.db.QueryRow("SELECT v FROM settings WHERE k=?", k).Scan(&v)
	return v
}

func (s *Store) SetSetting(k string, v []byte) error {
	_, err := s.db.Exec("INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT DO UPDATE SET v=excluded.v", k, v)
	return err
}

type AuditEntry struct {
	Time time.Time
	Who  string
	What string
}

func (s *Store) Audit(who, what string) {
	_, _ = s.db.Exec("INSERT INTO audit(ts,who,what) VALUES(?,?,?)", time.Now().Unix(), who, what)
}

func (s *Store) AuditLog(limit int) ([]AuditEntry, error) {
	rows, err := s.db.Query("SELECT ts,who,what FROM audit ORDER BY rowid DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var ts int64
		var e AuditEntry
		if err := rows.Scan(&ts, &e.Who, &e.What); err != nil {
			return nil, err
		}
		e.Time = time.Unix(ts, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}
