package master

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/release"
)

func TestUpdates(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer github_pat_ok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"tag_name":"v1.1.0","body":"<b>Neues</b>","published_at":"2026-01-02T03:04:05Z","assets":[{"name":"gsw-1.1.0-linux-amd64.tar.gz","url":"%s/x","size":1}]}`, release.API)
	}))
	defer api.Close()
	defer func(old string) { release.API = old }(release.API)
	release.API = api.URL

	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	web, err := NewWeb(store, "https://x")
	if err != nil {
		t.Fatal(err)
	}
	web.updates.version, web.updates.place = "1.0.0", release.NewPlace("gsw-master", store.dir)
	ts := httptest.NewTLSServer(web.Handler())
	defer ts.Close()
	a := adminBrowser(t, store, ts)

	_, _, b := a.post("/admin/updates/token", "token", "falsch")
	want(t, b, "Nicht gespeichert: GitHub lehnt")
	_, _, b = a.post("/admin/updates/token", "token", "github_pat_ok")
	want(t, b, "Neu: 1.1.0")
	want(t, b, "&lt;b&gt;Neues")
	want(t, b, "kann sich nicht selbst aktualisieren")
	if strings.Contains(b, "github_pat_ok") {
		t.Error("the token must not be shown again")
	}
	_, _, b = a.post("/admin/updates")
	want(t, b, "kann sich nicht selbst aktualisieren.</div>")
	if _, _, b = a.get("/admin/updates/state"); !strings.Contains(b, `"busy":false`) {
		t.Error(b)
	}

	rows := []slaveRow{
		{Slave: Slave{ID: 1}, Up: true, Info: proto.Info{Version: "1.0.0", SelfUpdate: true, Update: &proto.Update{Error: "voll"}}},
		{Slave: Slave{ID: 2}, Up: true, Info: proto.Info{Version: "0.21.0"}},
		{Slave: Slave{ID: 3}, Up: true, Info: proto.Info{Version: "1.1.0", SelfUpdate: true}},
		{Slave: Slave{ID: 4}},
	}
	if v := web.slaveVersions(rows)["Rows"].([]versionRow); v[0].CanUpdate || v[0].New != "1.1.0" {
		t.Error("the master comes first", v[0])
	}
	web.updates.version = "1.1.0"
	v := web.slaveVersions(rows)["Rows"].([]versionRow)
	if !v[0].CanUpdate || v[0].Failed != "voll" || !v[1].Manual || v[1].CanUpdate || v[2].New != "" || v[2].CanUpdate || v[3].New != "" {
		t.Error(v)
	}
	_, _, b = a.post("/admin/updates")
	want(t, b, "schon die neueste Version")
}

func TestSlaveBusy(t *testing.T) {
	var u updates
	running, done := &proto.Update{Running: true}, &proto.Update{Version: "1.1.0", Time: time.Now().Unix()}
	step := func(name string, up bool, s *proto.Update, want bool) {
		t.Helper()
		if got := u.slaveBusy(1, up, s); got != want {
			t.Errorf("%s: busy = %v", name, got)
		}
	}
	step("away without an update", false, nil, false)
	u.note(1)
	step("just asked", true, nil, true)
	step("downloading", true, running, true)
	step("restarting", false, nil, true) // also after the page saw it running
	step("back, being checked", true, running, true)
	u.asked[1] = time.Now().Add(-time.Minute)
	step("done", true, done, false)
	step("away later", false, nil, false)
	if !justDone(done, "1.1.0") || justDone(done, "1.2.0") || justDone(running, "") || justDone(nil, "") {
		t.Error("justDone")
	}
}
