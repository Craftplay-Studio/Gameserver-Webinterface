package slave

import (
	"context"
	"errors"
	"io"
	"os"
	"regexp"
)

// The older Call of Duty and Battlefield have no server on Steam. LinuxGSM keeps packages of
// them. Their names hold the day they were made, so the address and the hash
// are read from the installer of LinuxGSM.
var (
	linuxGSMScript = "https://raw.githubusercontent.com/GameServerManagers/LinuxGSM/master/lgsm/modules/install_server_files.sh"
	linuxGSMFiles  = "https://linuxgsm.download/"
)

// The old servers need libncurses 5, which Ubuntu and Debian no longer have.
var linuxGSMFix = "https://raw.githubusercontent.com/GameServerManagers/LinuxGSM/master/lgsm/modules/fix_bf1942.sh"

func pageText(ctx context.Context, address string) (string, error) {
	resp, err := get(ctx, address)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return string(b), err
}

func addBattlefield(mod string) func(context.Context, *Agent, *os.Root, func(string, ...any)) error {
	return func(ctx context.Context, _ *Agent, root *os.Root, say func(string, ...any)) error {
		dir := "mods/" + mod + "/settings/"
		if _, err := root.Lstat(dir + "serversettings.con"); mod == "bf1942" && err != nil {
			_ = root.Remove(dir + "maplist.con") // holds one map, ours follows
		}
		if _, err := root.Lstat("libncurses.so.5"); err == nil {
			return nil
		}
		say("Bibliothek libncurses5")
		text, err := pageText(ctx, linuxGSMFix)
		if err != nil {
			return err
		}
		m := regexp.MustCompile(`"(` + regexp.QuoteMeta(linuxGSMFiles) + `libraries/libncurses5-i386-[\w.-]+\.tar\.xz)"[^\n]*"([0-9a-f]{32})"`).FindStringSubmatch(text)
		if m == nil {
			return errors.New("LinuxGSM nennt die Bibliothek libncurses5 nicht mehr")
		}
		const name = ".ncurses.tar.xz"
		defer root.Remove(name)
		if err := fetch(ctx, root, download{URL: m[1], md5: m[2]}, name, 0o640, func(int64) {}); err != nil {
			return err
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		return extractXZ(f, root.Name(), false)
	}
}

func findLinuxGSM(folder string, size int64) func(context.Context, string) (string, download, error) {
	return func(ctx context.Context, version string) (string, download, error) {
		if version != "" {
			return "", download{}, errors.New("Von diesem Spiel gibt es nur eine Version. Bitte das Feld leer lassen")
		}
		text, err := pageText(ctx, linuxGSMScript)
		if err != nil {
			return "", download{}, err
		}
		entry := regexp.MustCompile(`remote_fileurl="(` + regexp.QuoteMeta(linuxGSMFiles+folder) + `/[a-z0-9]+-([\w.]+)-[\w.-]+\.tar\.xz)"[^;]*?\smd5="([0-9a-f]{32})"`)
		m := entry.FindStringSubmatch(text)
		if m == nil {
			return "", download{}, errors.New("LinuxGSM nennt die Dateien dieses Spiels nicht mehr")
		}
		return m[2], download{URL: m[1], md5: m[3], Size: size}, nil
	}
}
