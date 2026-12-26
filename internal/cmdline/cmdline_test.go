package cmdline

import (
	"slices"
	"testing"
)

func TestSplitAndExpand(t *testing.T) {
	got, err := Split(`./srv -name "{NAME}" -empty "" 'a b' x;y`)
	want := []string{"./srv", "-name", "{NAME}", "-empty", "", "a b", "x;y"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	if _, err := Split(`a "b`); err == nil {
		t.Fatal("open quote accepted")
	}
	if _, err := Expand("{NOPE}", nil); err == nil {
		t.Fatal("unknown placeholder accepted")
	}
}

func TestSetArg(t *testing.T) {
	cmd := `./srv -name "My Server" -maxplayers 16 +map de_dust2`
	for _, c := range [][3]string{
		{"-name", "Neu und lang", `./srv -name "Neu und lang" -maxplayers 16 +map de_dust2`},
		{"-maxplayers", "32", `./srv -name "My Server" -maxplayers 32 +map de_dust2`},
		{"-password", "x", cmd + " -password x"},
	} {
		got, err := SetArg(cmd, c[0], c[1])
		if err != nil || got != c[2] {
			t.Errorf("SetArg(%s) = %q, %v", c[0], got, err)
		}
		if v, ok := Arg(got, c[0]); !ok || v != c[1] {
			t.Errorf("Arg(%s) = %q, %v", c[0], v, ok)
		}
	}
	for _, bad := range []string{"+quit", "-x", `a" +quit "`, "{SECRET}", "a\nb"} {
		if _, err := SetArg(cmd, "-name", bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
