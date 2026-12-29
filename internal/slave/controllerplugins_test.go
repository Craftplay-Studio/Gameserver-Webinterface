package slave

import (
	"archive/zip"
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

func packed(t *testing.T, files map[string]string) map[string][]byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(s))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := unzipPlugin(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func keyNames[V any](m map[string]V) string { return strings.Join(slices.Sorted(maps.Keys(m)), " ") }

func TestXasecoPlugin(t *testing.T) {
	const hook = "<?php Aseco::registerEvent('onSync', 'x');"
	mine := func(p string) bool { return p == "plugins/plugin.rasp.php" || p == "aseco.php" }
	set, err := xasecoPlugin(packed(t, map[string]string{"eyes-1.0/xaseco/plugins/plugin.eyes.php": hook, "eyes-1.0/xaseco/plugins/eyes/lib.php": "<?php", "eyes-1.0/xaseco/eyes.xml": "<a/>",
		"eyes-1.0/xaseco/plugins/plugin.rasp.php": hook, "eyes-1.0/README.txt": "x", "eyes-1.0/xaseco/run.sh": "x", "__MACOSX/a.php": "x"}), mine)
	if err != nil || keyNames(set.files) != "eyes.xml plugins/eyes/lib.php plugins/plugin.eyes.php" || keyNames(set.plugins) != "plugin.eyes.php" || len(set.skipped) != 1 {
		t.Error(keyNames(set.files), keyNames(set.plugins), set.skipped, err)
	}
	set, err = xasecoPlugin(map[string][]byte{"plugin.a.php": []byte(hook)}, mine)
	if err != nil || keyNames(set.files) != "plugins/plugin.a.php" {
		t.Error(keyNames(set.files), err)
	}
	if _, err := xasecoPlugin(map[string][]byte{"aseco.php": []byte(hook), "lies.sh": nil}, mine); err == nil {
		t.Error("XAseco selbst ließ sich ersetzen")
	}
}

func TestTrakmanPlugin(t *testing.T) {
	have := map[string]bool{"tmx": true}
	set, err := trakmanPlugin(packed(t, map[string]string{"hello_world-main/HelloWorld.ts": "x", "hello_world-main/Config.js": "x", "hello_world-main/ui/A.component.ts": "x",
		"hello_world-main/types.d.ts": "x", "hello_world-main/package.json": "{}", "hello_world-main/README.md": "x"}), "hello_world-main", have)
	want := "built/plugins/hello_world/Config.js built/plugins/hello_world/HelloWorld.js built/plugins/hello_world/ui/A.component.js"
	if err != nil || keyNames(set.files) != want || trakmanMain("hello_world", set.files) != "HelloWorld.js" {
		t.Error(keyNames(set.files), err)
	}
	set, err = trakmanPlugin(packed(t, map[string]string{"x/plugins/tmx/Tmx.js": "x", "x/plugins/neu/index.js": "x"}), "x", have)
	if err != nil || keyNames(set.plugins) != "neu" || len(set.skipped) != 1 {
		t.Error(keyNames(set.plugins), set.skipped, err)
	}
	if _, err := trakmanPlugin(map[string][]byte{"Tmx.js": nil}, "tmx", have); err == nil {
		t.Error("ein vorhandenes Plugin ließ sich ersetzen")
	}
}

func TestPyplanetPlugin(t *testing.T) {
	const app = "from pyplanet.apps.config import AppConfig\nclass CupApp(AppConfig):\n\tpass\n"
	set, err := pyplanetPlugin(packed(t, map[string]string{"cup-main/skybaks/cup/__init__.py": app, "cup-main/skybaks/cup/app.py": "from . import CupApp", "cup-main/settings/cup.json": "{}",
		"cup-main/settings/local.py": "x", "cup-main/setup.py": "x", "cup-main/skybaks/cup/templates/a.xml": "x"}), "cup-main")
	if err != nil || keyNames(set.files) != "plugins/skybaks/cup/__init__.py plugins/skybaks/cup/app.py plugins/skybaks/cup/templates/a.xml settings/cup.json" || set.plugins["cup"].Entry != "skybaks.cup" {
		t.Error(keyNames(set.files), set.plugins, err)
	}
	set, err = pyplanetPlugin(packed(t, map[string]string{"pyplanet-Hello-master/__init__.py": app}), "x")
	if err != nil || set.plugins["hello"].Entry != "apps.hello" {
		t.Error(set.plugins, err)
	}
	set, err = pyplanetPlugin(packed(t, map[string]string{"apps/old/__init__.py": "", "apps/old/app.py": app, "apps/readme.md": ""}), "x")
	if err != nil || set.plugins["old"].Entry != "apps.old.app.CupApp" {
		t.Error(set.plugins, err)
	}
	if _, err := pyplanetPlugin(packed(t, map[string]string{"a/pyplanet/__init__.py": app, "a/x": ""}), "x"); err == nil {
		t.Error("PyPlanet selbst ließ sich ersetzen")
	}
}

func TestUnzipPlugin(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	_, _ = z.Create("../../böse.php")
	_ = z.Close()
	if _, err := unzipPlugin(b.Bytes()); err == nil {
		t.Error("ein Pfad nach außen ging durch")
	}
}

func TestMapText(t *testing.T) {
	m := func(uid, name string) any { return map[string]any{"UId": uid, "Name": name, "Author": "nadeo"} }
	list := []any{m("a", "A1"), m("b", "B1"), m("c", "C1")}
	for _, c := range []struct{ now, next, first string }{{"a", "c", "C1"}, {"a", "", "B1"}, {"c", "", "A1"}, {"", "", "A1"}} {
		if got := strings.SplitN(mapText(list, c.now, c.next), "\n", 2)[0]; !strings.Contains(got, c.first) {
			t.Errorf("%+v: %s", c, got)
		}
	}
	if mapText(nil, "a", "b") == "" {
		t.Error("leer")
	}
}

func TestActionButton(t *testing.T) {
	x := proto.TrackExtras{Buttons: []proto.TrackButton{{Label: "Rekorde", Action: "records"}}}
	if err := checkExtras(&x); err != nil {
		t.Fatal(err)
	}
	s := &trackSession{t: &trackServer{forever: true}, x: x, players: map[string]string{}}
	if b := s.buttons(); !strings.Contains(b, `action="71900001"`) {
		t.Error(b)
	}
	x.Buttons[0].Action = "rm"
	if checkExtras(&x) == nil {
		t.Error("eine unbekannte Aktion ging durch")
	}
}
