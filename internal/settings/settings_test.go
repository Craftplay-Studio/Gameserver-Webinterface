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
