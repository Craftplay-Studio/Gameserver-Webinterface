package slave

import "testing"

func TestMergeListKeepsEntriesAddedByHand(t *testing.T) {
	got := mergeList("A=1\nMods=eigene;alt\nB=2\n", "Mods", []string{"neu"}, []string{"alt"})
	if got != "A=1\nMods=eigene;neu\nB=2\n" {
		t.Fatalf("%q", got)
	}
}
