package games

import (
	"strings"
	"testing"
)

func TestEveryTemplateAppliesSlots(t *testing.T) {
	for _, g := range Templates {
		if g.DefaultSlots > 0 && !g.HasSlots() {
			t.Error(g.ID, "has a default but no way to apply it")
		}
		if strings.HasPrefix(g.SlotFlag, "?") && !strings.Contains(g.Command, "?Port=") && !strings.Contains(g.Command, "?MaxPlayers=") {
			t.Error(g.ID, "has no place for the option")
		}
	}
}
