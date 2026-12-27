package slave

import (
	"os"
	"os/exec"
	"slices"
	"strings"

	"errors"
)

// Farming Simulator. GIANTS gives the game only to its buyers, so the owner of
// the server uploads the installer and enters the product key on the screen of
// the server. scripts/landwirtschaft.sh does the rest at the first starts.

const (
	giantsGame  = "ls-spiel"
	giantsSetup = "ls-installer"
	giantsDLC   = "ls-dlc"
)

// giantsFolders hold up to 100 GB that the owner can get again. Backups leave
// them out.
var giantsFolders = []string{giantsGame, giantsSetup, giantsDLC}

func skipBackup(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return skipWine(p) || slices.Contains(giantsFolders, top)
}

func (a *Agent) installGiants(id int64, j *job, say func(string, ...any)) error {
	missing := errors.New("Auf dem Slave fehlen Programme. Einmalig als root: apt install xvfb 7zip libfontconfig1")
	for _, tool := range []string{"Xvfb", "7z"} {
		if _, err := exec.LookPath(tool); err != nil {
			return missing
		}
	}
	if !hasLibrary(wineFonts) {
		return missing
	}
	if err := a.ensureWine(wineStable, func(msg string, p int) { a.report(j, msg, p) }); err != nil {
		return err
	}
	root, err := os.OpenRoot(a.serverDir(id))
	if err != nil {
		return err
	}
	defer root.Close()
	for _, d := range []string{giantsSetup, giantsDLC} {
		if err := root.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	say("Lade jetzt den Installer des Spiels in den Ordner %s und starte den Server.", giantsSetup)
	return writeStart(root, "scripts/landwirtschaft.sh")
}

// screenLaunch prepares a start with a screen. The script gets Wine through
// its environment.
func (a *Agent) screenLaunch(id int64, l Launch) Launch {
	l.Screen = a.screenSocket(id)
	l.Env = append(l.Env, "WINE="+a.wineBinary(wineStable), "WINEPREFIX="+a.serverDir(id)+"/"+winePrefix)
	l.Env = append(l.Env, wineEnv...)
	return l
}
