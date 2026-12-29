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

func TestPackagesForDebian(t *testing.T) {
	g := Template{Packages: "sudo apt install libcurl4t64 libicu74"}
	for system, want := range map[string]string{"": g.Packages, "Ubuntu 24.04.3 LTS": g.Packages,
		"Debian GNU/Linux 12 (bookworm)": "sudo apt install libcurl4 libicu72", "Debian GNU/Linux 13 (trixie)": "sudo apt install libcurl4t64 libicu76"} {
		if got := g.PackagesFor(system); got != want {
			t.Error(system, got)
		}
	}
}
