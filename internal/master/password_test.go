package master

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChangePassword(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config.json")
	b, _ := json.Marshal(Config{DataDir: dir})
	if err := os.WriteFile(config, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	run := func(name string, reset bool, in string) error {
		out.Reset()
		return ChangePassword(config, name, reset, strings.NewReader(in), &out)
	}
	if err := run("chef", false, ""); err == nil {
		t.Error("there is no database yet")
	}
	store, err := OpenStore(dir) // stays open like in the running master
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	id, err := store.CreateUser("Chef", "c@example.com", "altes-passwort", RoleAdmin, false)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.CreateUser("lena", "l@example.com", "altes-passwort", RoleUser, false)
	if _, err := store.db.Exec("UPDATE users SET totp='x' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	check := func(pw string, totp bool) {
		t.Helper()
		if u, _ := store.UserByID(id); !CheckPassword(u.PwHash, pw) || (u.TOTP != nil) != totp {
			t.Errorf("password %q or second factor %v: %s", pw, u.TOTP != nil, out.String())
		}
	}
	if err := run("", false, "\nneues-passwort\nneues-passwort\n"); err != nil || !strings.Contains(out.String(), "Administratoren: Chef\n") {
		t.Error(err, out.String())
	}
	check("neues-passwort", true)
	if err := run("lena", false, "neues-passwort\nneues-passwort\n"); err == nil {
		t.Error("a user is no administrator")
	}
	if err := run("Chef", false, "kurz\nkurz\n"); err == nil {
		t.Error("a short password was taken")
	}
	check("neues-passwort", true)
	if err := run("chef", true, "drittes-passwort\ndrittes-passwort\n"); err != nil {
		t.Error(err)
	}
	check("drittes-passwort", false)
}
