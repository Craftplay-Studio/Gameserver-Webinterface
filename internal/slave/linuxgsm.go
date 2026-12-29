package slave

import (
	"context"
	"errors"
	"io"
	"regexp"
)

// The older Call of Duty have no server on Steam. LinuxGSM keeps packages of
// them. Their names hold the day they were made, so the address and the hash
// are read from the installer of LinuxGSM.
var (
	linuxGSMScript = "https://raw.githubusercontent.com/GameServerManagers/LinuxGSM/master/lgsm/modules/install_server_files.sh"
	linuxGSMFiles  = "https://linuxgsm.download/"
)

func findLinuxGSM(folder string, size int64) func(context.Context, string) (string, download, error) {
	return func(ctx context.Context, version string) (string, download, error) {
		if version != "" {
			return "", download{}, errors.New("Von diesem Spiel gibt es nur eine Version. Bitte das Feld leer lassen")
		}
		resp, err := get(ctx, linuxGSMScript)
		if err != nil {
			return "", download{}, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		if err != nil {
			return "", download{}, err
		}
		entry := regexp.MustCompile(`remote_fileurl="(` + regexp.QuoteMeta(linuxGSMFiles+folder) + `/[a-z0-9]+-([\w.]+)-[\w.-]+\.tar\.xz)"[^;]*?\smd5="([0-9a-f]{32})"`)
		m := entry.FindSubmatch(b)
		if m == nil {
			return "", download{}, errors.New("LinuxGSM nennt die Dateien dieses Spiels nicht mehr")
		}
		return string(m[2]), download{URL: string(m[1]), md5: string(m[3]), Size: size}, nil
	}
}
