package master

import "testing"

func TestWithSlots(t *testing.T) {
	const sf = "-ini:Game:[/Script/Engine.GameSession]:MaxPlayers="
	for _, c := range [][3]string{
		{"./cs2 -maxplayers 16 +map x", "-maxplayers", "./cs2 -maxplayers 12 +map x"},
		{"./cs2 +map x", "-maxplayers", "./cs2 +map x -maxplayers 12"},
		{`./ark "TheIsland?listen?Port=7777" -log`, "?MaxPlayers=", `./ark "TheIsland?listen?MaxPlayers=12?Port=7777" -log`},
		{`./ark "TheIsland?MaxPlayers=99?Port=7777"`, "?MaxPlayers=", `./ark "TheIsland?MaxPlayers=12?Port=7777"`},
		{"./sf", sf, "./sf " + sf + "12"},
		{"./sf " + sf + "4 -log", sf, "./sf " + sf + "12 -log"},
	} {
		if got := withSlots(c[0], c[1], 12); got != c[2] {
			t.Errorf("%q: %q", c[0], got)
		}
	}
}
