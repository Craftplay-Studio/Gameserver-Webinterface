package master

import (
	"os"
	"slices"
	"testing"
)

func TestEntryIDs(t *testing.T) {
	for page, want := range map[string][]uint64{
		`{\"results\":[{\"publishedfileid\":\"7\",\"creator\":\"1\",\"text\":\"filedetails/?id=9\"},{\"publishedfileid\":\"8\",\"creator\":\"1\",\"children\":[{\"publishedfileid\":\"5\",\"sortorder\":1}]}],[\"workshop_browse\"`: {7, 8},
		`{\"results\":[]},[\"workshop_browse\" <a href="filedetails/?id=9">`:                                {},
		`<a href="https://steamcommunity.com/sharedfiles/filedetails/?id=3">x <a href="filedetails/?id=3">`: {3},
	} {
		if got := entryIDs(page); !slices.Equal(got, want) {
			t.Error(got, want)
		}
	}
	if s := summary("[h1]Titel[/h1] Text [url=https://x.de]Link[/url] [img]https://a.b/c.png[/img]\n\n[*]mehr"); s != "Titel Text Link mehr" {
		t.Errorf("%q", s)
	}
	if thumbnail("https://evil.example/ugc/1") != "" || thumbnail("https://images.steamusercontent.com/ugc/1/2/") == "" {
		t.Error("thumbnail")
	}
}

// With GSW_LIVE=1 this asks the real Steam Workshop.
func TestWorkshopLive(t *testing.T) {
	if os.Getenv("GSW_LIVE") == "" {
		t.Skip()
	}
	ids, err := workshopBrowse(346110, "structures plus", "textsearch", 1)
	if err != nil || !slices.Contains(ids, 731604991) {
		t.Fatal(ids, err)
	}
	items, err := workshopDetails(ids)
	if err != nil || len(items) < len(ids)-2 || items[731604991].AppID != 346110 || items[731604991].Size == 0 {
		t.Fatal(len(ids), len(items), items[731604991], err)
	}
	sets, err := workshopBrowse(4000, "", "totaluniquesubscribers", 2)
	if err != nil || len(sets) != workshopPage {
		t.Fatal(sets, err)
	}
	c, err := workshopCollections([]uint64{3862736950, 731604991})
	if err != nil || len(c) != 1 || len(c[3862736950]) == 0 {
		t.Fatal(c, err)
	}
	t.Log(len(ids), items[731604991], c)
}
