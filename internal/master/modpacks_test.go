package master

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func fakePacks(t *testing.T, key *string) packAPI {
	pages := map[string]string{
		"/mr/v2/search":              `{"hits":[{"project_id":"AbC","slug":"neo","title":"Neo Pack","description":"<b>x</b>","downloads":5}]}`,
		"/mr/v2/project/AbC":         `{"title":"Neo Pack","project_type":"modpack"}`,
		"/mr/v2/project/mod":         `{"title":"Mod","project_type":"mod"}`,
		"/mr/v2/project/AbC/version": `[{"id":"v1","version_number":"1.0","game_versions":["1.21","1.21.1"],"loaders":["mrpack","neoforge"],"version_type":"release"}]`,
		"/mr/v2/version/v1":          `{"id":"v1","project_id":"AbC","files":[{"url":"https://cdn/x.zip","filename":"x.zip"},{"url":"https://cdn/x.mrpack","filename":"x.mrpack","hashes":{"sha1":"abc"}}]}`,
		"/ftb/modpack/search/20":     `{"packs":[7,8]}`,
		"/ftb/modpack/7":             `{"id":7,"name":"FTB Test","synopsis":"s","status":"success","versions":[{"id":70,"name":"1.0","type":"release","targets":[{"type":"game","name":"minecraft","version":"1.20.1"},{"type":"modloader","name":"forge","version":"47.1"}]},{"id":71,"name":"1.1","type":"Beta"}]}`,
		"/ftb/modpack/8":             `{"id":8,"name":"Geheim","private":true}`,
		"/ftb/modpack/7/70":          `{"id":70,"targets":[{"type":"game","name":"minecraft","version":"1.20.1"},{"type":"modloader","name":"forge","version":"47.1"}]}`,
		"/tc/search":                 `{"modpacks":[{"slug":"tekkit"},{"slug":"client"},{"slug":"../x"}]}`,
		"/tc/modpack/tekkit":         `{"name":"tekkit","displayName":"Tekkit","version":"3","minecraft":"1.2.5","serverPackUrl":"http://s/x.zip"}`,
		"/tc/modpack/client":         `{"name":"client","minecraft":"1.2.5"}`,
		"/cf/v1/mods/search":         `{"data":[{"id":9,"name":"ATM","downloadCount":1.5,"links":{"websiteUrl":"javascript:x"}}]}`,
		"/cf/v1/mods/9":              `{"data":{"id":9,"name":"ATM","classId":4471}}`,
		"/cf/v1/mods/9/files":        `{"data":[{"id":90,"displayName":"ATM 1","releaseType":1,"serverPackFileId":91,"gameVersions":["1.21.1","NeoForge"]},{"id":92,"displayName":"nur Client"}]}`,
		"/cf/v1/mods/9/files/90":     `{"data":{"id":90,"downloadUrl":"https://edge/c.zip","serverPackFileId":91,"hashes":[{"value":"m","algo":2},{"value":"c1","algo":1}]}}`,
		"/cf/v1/mods/9/files/91":     `{"data":{"id":91,"downloadUrl":"https://edge/s.zip","hashes":[{"value":"s1","algo":1}]}}`,
	}
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		curse := strings.HasPrefix(r.URL.Path, "/cf/")
		if curse && r.Header.Get("x-api-key") != "richtig" {
			http.Error(rw, "no", http.StatusForbidden)
			return
		}
		if !curse && r.Header.Get("x-api-key") != "" {
			t.Error("API key sent to", r.URL.Path)
		}
		b, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(b))
	}))
	t.Cleanup(ts.Close)
	return packAPI{ts.URL + "/mr", ts.URL + "/cf", ts.URL + "/ftb", ts.URL + "/tc", func() string { return *key }}
}

func TestPackSources(t *testing.T) {
	key := ""
	a := fakePacks(t, &key)
	if _, err := a.source("curseforge"); err == nil {
		t.Fatal("CurseForge without a key")
	}
	key = "richtig"
	for _, c := range []struct{ source, project, name, version, title, mc, loader, url, sha string }{
		{"modrinth", "AbC", "Neo Pack", "v1", "1.0", "1.21.1", "neoforge", "https://cdn/x.mrpack", "abc"},
		{"ftb", "7", "FTB Test", "70", "1.0", "1.20.1", "forge", "", ""},
		{"technic", "tekkit", "Tekkit", "current", "3", "1.2.5", "forge", "https://s/x.zip", ""},
		{"curseforge", "9", "ATM", "90", "ATM 1", "1.21.1", "NeoForge", "https://edge/s.zip", "s1"},
	} {
		s, err := a.source(c.source)
		if err != nil {
			t.Fatal(err)
		}
		hits, err := s.search("x")
		if err != nil || len(hits) != 1 || hits[0].ID != c.project || strings.HasPrefix(hits[0].Link, "java") {
			t.Fatalf("%s: %+v %v", c.source, hits, err)
		}
		name, versions, err := s.versions(c.project)
		if err != nil || name != c.name {
			t.Fatal(c.source, name, err)
		}
		v := versions[len(versions)-1]
		if v.ID != c.version || v.Title != c.title || v.Minecraft != c.mc || v.Loader != c.loader || v.Beta {
			t.Fatalf("%s: %+v", c.source, v)
		}
		r, err := s.request(c.project, c.version)
		if err != nil || r.URL != c.url || r.SHA1 != c.sha {
			t.Fatalf("%s: %+v %v", c.source, r, err)
		}
		if (r.Key != "") != (c.source == "curseforge") {
			t.Fatal("key in the wrong request")
		}
	}
	if _, _, err := a.modrinthVersions("mod"); err == nil {
		t.Fatal("a mod is not a pack")
	}
	if _, _, err := a.ftbVersions("8"); err == nil {
		t.Fatal("private pack shown")
	}
}

// stage5 opens the modpack page of the Minecraft server and changes the key.
func stage5(t *testing.T, admin, user *browser, web *Web, sid, lid string) {
	t.Helper()
	slave, _ := strconv.ParseInt(sid, 10, 64)
	owner, _ := strconv.ParseInt(lid, 10, 64)
	id, err := web.store.CreateServer(Server{SlaveID: slave, OwnerID: owner, Name: "MC", Game: "minecraft", RAMMB: 1024, Command: "x", Ports: map[string]int{"PORT": 42565}})
	if err != nil {
		t.Fatal(err)
	}
	own := fmt.Sprintf("/server/%d", id)
	mc := "/admin" + own
	old := web.packs
	key := ""
	web.packs = fakePacks(t, &key)
	web.packs.key = old.key
	defer func() { web.packs = old }()

	_, _, body := admin.get(mc + "?tab=modpacks")
	want(t, body, "Feed the Beast")
	want(t, body, "braucht einen API-Key")
	_, _, body = admin.get(mc + "?tab=modpacks&source=modrinth&q=neo")
	want(t, body, "Neo Pack")
	want(t, body, "&lt;b&gt;x")
	_, _, body = admin.get(mc + "?tab=modpacks&source=modrinth&project=AbC")
	want(t, body, "Minecraft 1.21.1")
	_, _, body = admin.post(mc+"/modpack", "source", "modrinth", "project", "AbC", "version", "v9")
	want(t, body, "gibt es nicht mehr")
	_, _, body = admin.post(mc+"/modpack", "source", "modrinth", "project", "../x", "version", "v1")
	want(t, body, "nicht gefunden")

	_, _, body = admin.post("/admin/extras/curseforge", "key", "falsch")
	want(t, body, "lehnt den hinterlegten API-Key ab")
	_, _, body = admin.post("/admin/extras/curseforge", "key", "richtig")
	want(t, body, "Gespeichert, CurseForge")
	if strings.Contains(body, "richtig") {
		t.Fatal("API key sent to the browser")
	}
	_, _, body = admin.get(mc + "?tab=modpacks&source=curseforge&project=9")
	want(t, body, "ATM 1")
	if strings.Contains(body, "nur Client") || strings.Contains(body, "richtig") {
		t.Fatal("wrong content")
	}
	// The owner may do this without an administrator, the slave gets the request.
	_, _, body = user.get(own + "?tab=modpacks&source=ftb&project=7")
	want(t, body, "FTB Test")
	_, _, body = user.post(own+"/modpack", "source", "modrinth", "project", "AbC", "version", "v1")
	want(t, body, "noch nicht fertig installiert")
	perm := ownerPerm
	perm.Mods = false
	if err := web.store.SetPerm(owner, id, &perm); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := user.post(own+"/modpack", "source", "modrinth", "project", "AbC", "version", "v1"); code != http.StatusForbidden {
		t.Fatal("installed without the permission", code)
	}
}
