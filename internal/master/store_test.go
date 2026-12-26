package master

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A database of version 0.2 must keep its servers and rights.
func TestMigrateFromFirstStage(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "gsw.db"))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE, email TEXT NOT NULL COLLATE NOCASE,
		 pwhash TEXT NOT NULL, role TEXT NOT NULL, must_change INTEGER NOT NULL, totp BLOB, totp_step INTEGER NOT NULL DEFAULT 0, last_login INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE slaves(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, host TEXT, port INTEGER, key BLOB, max_ram INTEGER)`,
		`CREATE TABLE servers(id INTEGER PRIMARY KEY AUTOINCREMENT, slave_id INTEGER NOT NULL REFERENCES slaves(id),
		 owner_id INTEGER NOT NULL REFERENCES users(id), name TEXT NOT NULL, game TEXT NOT NULL, ram INTEGER NOT NULL, command TEXT NOT NULL, ports TEXT NOT NULL)`,
		`CREATE TABLE perms(user_id INTEGER NOT NULL, server_id INTEGER NOT NULL, start INTEGER NOT NULL, console INTEGER NOT NULL,
		 startcmd INTEGER NOT NULL, PRIMARY KEY(user_id, server_id))`,
		`INSERT INTO users(name,email,pwhash,role,must_change) VALUES('a','a@b.de','x','user',0),('b','b@b.de','x','user',0)`,
		`INSERT INTO slaves(name) VALUES('s')`,
		`INSERT INTO servers VALUES(1001,1,1,'CS','cs2',4096,'./cs2','{"PORT":27015}')`,
		`INSERT INTO perms VALUES(1,1001,1,1,0),(2,1001,1,0,0)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	for range 2 { // the second start must not migrate again
		s, err := OpenStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.Server(1001)
		if err != nil || v.Command != "./cs2" || v.Account != 0 {
			t.Fatal(v, err)
		}
		if p, ok := s.Perm(1, 1001); !ok || !p.Settings || !p.Mods || p.Files || !p.Start {
			t.Fatal("owner", p)
		}
		if p, ok := s.Perm(2, 1001); !ok || p.Settings || p.Mods {
			t.Fatal("other user", p)
		}
		s.Close()
	}
}
