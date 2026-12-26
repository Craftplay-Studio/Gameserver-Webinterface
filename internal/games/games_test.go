package games

import "testing"

func TestCatalogAndTemplates(t *testing.T) {
	c := Catalog()
	if len(c) < 100 {
		t.Fatal("catalog too short", len(c))
	}
	for _, tpl := range Templates {
		if len(tpl.Ports) == 0 || tpl.Ports[0].Var != "PORT" {
			t.Fatal(tpl.ID, "needs PORT first")
		}
	}
}
