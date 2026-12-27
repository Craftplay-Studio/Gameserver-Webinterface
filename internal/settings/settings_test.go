package settings

import (
	"strings"
	"testing"
)

func TestGetSet(t *testing.T) {
	for _, c := range []struct{ format, content, key, value, want string }{
		{Cfg, "// x\nhostname \"Alt\"\nsv_password \"\"\n", "hostname", "Neu er", "hostname \"Neu er\"\nsv_password"},
		{Cfg, "", "sv_password", "geheim", "sv_password \"geheim\"\n"},
		{Ini, "Password=\nMaxPlayers=32\n", "Password", "x y", "Password=x y\nMaxPlayers=32"},
		{XML, "<ServerSettings>\n<!-- <property name=\"ServerName\" value=\"c\"/> -->\n<property name=\"ServerName\"\tvalue=\"Alt\"/>\n</ServerSettings>", "ServerName", "A & B", `value="A &amp; B"`},
		{SQM, "hostname = \"Alt\";\nmaxPlayers = 60;\n", "maxPlayers", "20", "maxPlayers = 20;"},
		{Tuple, `OptionSettings=(ExpRate=1.000000,ServerName="Alt, (x)",ServerPassword="")`, "ServerName", "Neu", `ServerName="Neu",ServerPassword=""`},
		{Tuple, `OptionSettings=(ExpRate=1.000000,ServerName="Alt")`, "ExpRate", "2", `(ExpRate=2,`},
	} {
		got, err := Set(c.format, c.content, "", c.key, c.value)
		if err != nil || !strings.Contains(got, c.want) {
			t.Errorf("%s %s: %q, %v", c.format, c.key, got, err)
			continue
		}
		if v, ok := Get(c.format, got, c.key); !ok || v != c.value {
			t.Errorf("%s %s: read back %q %v", c.format, c.key, v, ok)
		}
	}
	got, _ := Set(Ini, "[ServerSettings]\nA=1\n[Other]\n", "ServerSettings", "B", "2")
	if got != "[ServerSettings]\nB=2\nA=1\n[Other]\n" {
		t.Errorf("section: %q", got)
	}
	if _, err := Set(Cfg, "", "", "hostname", "a\"\nquit"); err == nil {
		t.Error("injection accepted")
	}
}

func TestMoreFormats(t *testing.T) {
	for _, c := range []struct{ format, content, section, key, value, want string }{
		{Cfg, "set sv_x \"1\" // y\n", "", "sv_x", "2", "set sv_x \"2\" // y\n"},
		{Ini, "[A]\nPort=1\n[B]\nPort=2\n", "B", "Port", "9", "[A]\nPort=1\n[B]\nPort=9\n"},
		{Ini, "[A]\nX=1\n", "B", "Port", "9", "[A]\nX=1\n[B]\nPort=9\n"},
		{Attr, "<?xml version=\"1.0\"?>\n<s name=\"a\" port=\"1\"/>", "", "port", "5", "<?xml version=\"1.0\"?>\n<s name=\"a\" port=\"5\"/>"},
		{Elem, "<a><!-- <b>0</b> --><l><b>1</b></l><l><b></b></l></a>", "", "a>l#2>b", "x&y", "<a><!-- <b>0</b> --><l><b>1</b></l><l><b>x&amp;y</b></l></a>"},
		{Lua, "  Max = 10,\n", "", "Max", "20", "  Max = 20,\n"},
		{Colon, "name : \"x\" // hi\n", "", "name", "y", "name : \"y\" // hi\n"},
		{JSON, `{"game":{"name":"a","max":3,"on":true}}`, "", "game.max", "12", `{"game":{"name":"a","max":12,"on":true}}`},
		{JSON, `{"Password": null}`, "", "Password", "x", `{"Password": "x"}`},
		{JSON, `{"game":{"name":"a <b>"}}`, "", "game.name", `<c>`, `{"game":{"name":"<c>"}}`},
	} {
		got, err := Set(c.format, c.content, c.section, c.key, c.value)
		if err != nil || got != c.want {
			t.Errorf("%s %s: %q, %v", c.format, c.key, got, err)
		}
	}
	if _, err := Set(JSON, `{"max":3}`, "", "max", "viel"); err == nil {
		t.Error("text accepted for a number")
	}
	if _, err := Set(Colon, "a: 1\n", "", "b", "2"); err == nil {
		t.Error("unknown key accepted")
	}
}

func TestRemoveAndList(t *testing.T) {
	ini := "; Text\n[A]\n# Anzahl\nMax=5\nMod=1\nMod=2\nS=(a,b)\n[B]\nMax=7\n"
	got, err := Remove(Ini, ini, "B", "Max")
	if err != nil || got != "; Text\n[A]\n# Anzahl\nMax=5\nMod=1\nMod=2\nS=(a,b)\n[B]\n" {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := Remove(JSON, `{"a":1}`, "", "a"); err == nil {
		t.Fatal("removed from JSON")
	}
	l := List(Ini, ini)
	if len(l) != 2 || l[0] != (Item{"A", "Max", "5", "Anzahl"}) || l[1].Section != "B" {
		t.Fatalf("%+v", l)
	}
}
