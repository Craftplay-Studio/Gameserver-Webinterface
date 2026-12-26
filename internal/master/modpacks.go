package master

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Craftplay-Studio/Gameserver-Webinterface/internal/proto"
)

// Modpacks for Minecraft. The master searches and picks the files, the slave
// loads them. Addresses never come from the browser, only IDs.

type packHit struct {
	ID, Name, Summary, Link string
	Downloads               int64
}

type packVersion struct {
	ID, Title, Minecraft, Loader string
	Date                         time.Time
	Beta                         bool
}

type packSource struct {
	ID, Name string
	search   func(q string) ([]packHit, error)
	// versions also returns the name of the pack. Only versions that run on a
	// server are listed.
	versions func(project string) (string, []packVersion, error)
	request  func(project, version string) (proto.ModpackRequest, error)
}

// packAPI holds the addresses, which are replaced in tests.
type packAPI struct {
	modrinth, curse, ftb, technic string
	key                           func() string // CurseForge
}

var packClient = &http.Client{Timeout: 15 * time.Second}

const packAgent = "gsw-master (self-hosted game server panel)"

var errNoPack = errors.New("Dieses Modpack wurde nicht gefunden.")

func (a packAPI) get(name, address string, out any) error {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", packAgent)
	req.Header.Set("Accept", "application/json")
	if strings.HasPrefix(address, a.curse+"/") {
		req.Header.Set("x-api-key", a.key())
	}
	resp, err := packClient.Do(req)
	if err != nil {
		return errors.New(name + " ist gerade nicht erreichbar.")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errNoPack
	case resp.StatusCode == http.StatusForbidden && name == "CurseForge":
		return errors.New("CurseForge lehnt den hinterlegten API-Key ab.")
	case resp.StatusCode != http.StatusOK:
		return errors.New(name + " antwortet mit " + resp.Status + ".")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out); err != nil {
		return errors.New(name + " hat unverständlich geantwortet.")
	}
	return nil
}

func (a packAPI) sources() []packSource {
	out := []packSource{
		{proto.PackModrinth, "Modrinth", a.modrinthSearch, a.modrinthVersions, a.modrinthRequest},
		{proto.PackFTB, "Feed the Beast", a.ftbSearch, a.ftbVersions, a.ftbRequest},
		{proto.PackTechnic, "Technic", a.technicSearch, a.technicVersions, a.technicRequest},
	}
	if a.key() != "" {
		out = append(out, packSource{proto.PackCurseForge, "CurseForge", a.curseSearch, a.curseVersions, a.curseRequest})
	}
	return out
}

var packID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,80}$`)

func (a packAPI) source(id string) (packSource, error) {
	for _, s := range a.sources() {
		if s.ID == id {
			return s, nil
		}
	}
	return packSource{}, errors.New("Diese Quelle ist nicht verfügbar.")
}

func lastOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}

// --- Modrinth ---

func (a packAPI) modrinthSearch(q string) ([]packHit, error) {
	v := url.Values{"query": {q}, "limit": {"20"}, "facets": {`[["project_type:modpack"],["server_side:required","server_side:optional"]]`}}
	if q == "" {
		v.Set("index", "downloads")
	}
	var res struct {
		Hits []struct {
			ID          string `json:"project_id"`
			Slug        string
			Title       string
			Description string
			Downloads   int64
		}
	}
	if err := a.get("Modrinth", a.modrinth+"/v2/search?"+v.Encode(), &res); err != nil {
		return nil, err
	}
	var out []packHit
	for _, h := range res.Hits {
		out = append(out, packHit{h.ID, h.Title, h.Description, "https://modrinth.com/modpack/" + url.PathEscape(h.Slug), h.Downloads})
	}
	return out, nil
}

type modrinthVersion struct {
	ID           string
	ProjectID    string `json:"project_id"`
	Name         string
	Number       string   `json:"version_number"`
	GameVersions []string `json:"game_versions"`
	Loaders      []string
	Published    time.Time `json:"date_published"`
	Type         string    `json:"version_type"`
	Files        []struct {
		URL      string
		Filename string
		Primary  bool
		Hashes   struct{ SHA1 string }
	}
}

func (a packAPI) modrinthVersions(project string) (string, []packVersion, error) {
	var p struct {
		Title string
		Type  string `json:"project_type"`
	}
	if err := a.get("Modrinth", a.modrinth+"/v2/project/"+project, &p); err != nil {
		return "", nil, err
	}
	if p.Type != "modpack" {
		return "", nil, errNoPack
	}
	var list []modrinthVersion
	if err := a.get("Modrinth", a.modrinth+"/v2/project/"+project+"/version", &list); err != nil {
		return "", nil, err
	}
	var out []packVersion
	for _, v := range list {
		loaders := slices.DeleteFunc(v.Loaders, func(l string) bool { return l == "mrpack" })
		out = append(out, packVersion{v.ID, cmp.Or(v.Number, v.Name), lastOf(v.GameVersions), strings.Join(loaders, ", "), v.Published, v.Type != "release"})
	}
	return p.Title, out, nil
}

func (a packAPI) modrinthRequest(project, version string) (proto.ModpackRequest, error) {
	var r proto.ModpackRequest
	var v modrinthVersion
	if err := a.get("Modrinth", a.modrinth+"/v2/version/"+version, &v); err != nil {
		return r, err
	}
	if v.ProjectID != project {
		return r, errNoPack
	}
	for _, f := range v.Files {
		if strings.HasSuffix(f.Filename, ".mrpack") && (r.URL == "" || f.Primary) {
			r.URL, r.SHA1 = f.URL, f.Hashes.SHA1
		}
	}
	if r.URL == "" {
		return r, errors.New("Diese Version enthält kein Modpack.")
	}
	return r, nil
}

// --- Feed the Beast ---

type ftbTarget struct{ Type, Name, Version string }

func ftbTargets(list []ftbTarget) (minecraft, loader, version string) {
	for _, t := range list {
		switch t.Type {
		case "game":
			minecraft = t.Version
		case "modloader":
			loader, version = strings.ToLower(t.Name), t.Version
		}
	}
	return
}

type ftbPack struct {
	ID       int64
	Name     string
	Synopsis string
	Status   string
	Installs int64
	Private  bool
	Versions []ftbVersion
}

type ftbVersion struct {
	ID      int64
	Name    string
	Type    string
	Updated int64
	Private bool
	Targets []ftbTarget
}

func (a packAPI) ftbPack(id string) (ftbPack, error) {
	var p ftbPack
	if _, err := strconv.ParseUint(id, 10, 32); err != nil {
		return p, errNoPack
	}
	err := a.get("Feed the Beast", a.ftb+"/modpack/"+id, &p)
	if err == nil && (p.Name == "" || p.Private || p.Status == "error") {
		err = errNoPack
	}
	return p, err
}

func (a packAPI) ftbSearch(q string) ([]packHit, error) {
	address := a.ftb + "/modpack/popular/installs/20"
	if q != "" {
		address = a.ftb + "/modpack/search/20?term=" + url.QueryEscape(q)
	}
	var res struct{ Packs []int64 }
	if err := a.get("Feed the Beast", address, &res); err != nil && err != errNoPack {
		return nil, err
	}
	ids := res.Packs[:min(20, len(res.Packs))]
	hits := make([]packHit, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			if p, err := a.ftbPack(strconv.FormatInt(id, 10)); err == nil {
				hits[i] = packHit{ID: strconv.FormatInt(p.ID, 10), Name: p.Name, Summary: p.Synopsis, Downloads: p.Installs,
					Link: "https://www.feed-the-beast.com/modpacks/" + strconv.FormatInt(p.ID, 10)}
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(hits, func(h packHit) bool { return h.ID == "" }), nil
}

func (a packAPI) ftbVersions(project string) (string, []packVersion, error) {
	p, err := a.ftbPack(project)
	if err != nil {
		return "", nil, err
	}
	slices.SortFunc(p.Versions, func(x, y ftbVersion) int { return cmp.Compare(y.ID, x.ID) })
	var out []packVersion
	for _, v := range p.Versions {
		if v.Private || strings.EqualFold(v.Type, "archived") {
			continue
		}
		mc, loader, _ := ftbTargets(v.Targets)
		out = append(out, packVersion{strconv.FormatInt(v.ID, 10), v.Name, mc, loader, time.Unix(v.Updated, 0), !strings.EqualFold(v.Type, "release")})
	}
	return p.Name, out, nil
}

func (a packAPI) ftbRequest(project, version string) (proto.ModpackRequest, error) {
	var r proto.ModpackRequest
	var v struct {
		ID      int64
		Targets []ftbTarget
	}
	if err := a.get("Feed the Beast", a.ftb+"/modpack/"+project+"/"+version, &v); err != nil {
		return r, err
	}
	r.Minecraft, r.Loader, r.LoaderVersion = ftbTargets(v.Targets)
	if strconv.FormatInt(v.ID, 10) != version || r.Minecraft == "" {
		return r, errNoPack
	}
	return r, nil
}

// --- CurseForge ---

type curseFile struct {
	ID           int64
	DisplayName  string
	FileDate     time.Time
	ReleaseType  int
	DownloadURL  string
	GameVersions []string
	ServerPack   int64 `json:"serverPackFileId"`
	Hashes       []struct {
		Value string
		Algo  int
	}
}

func (f curseFile) sha1() string {
	for _, h := range f.Hashes {
		if h.Algo == 1 {
			return h.Value
		}
	}
	return ""
}

type curseMod struct {
	ID        int64
	Name      string
	Summary   string
	Downloads float64 `json:"downloadCount"`
	ClassID   int
	Links     struct{ WebsiteURL string }
}

func (a packAPI) curseSearch(q string) ([]packHit, error) {
	v := url.Values{"gameId": {"432"}, "classId": {"4471"}, "searchFilter": {q}, "sortField": {"2"}, "sortOrder": {"desc"}, "pageSize": {"20"}}
	var res struct{ Data []curseMod }
	if err := a.get("CurseForge", a.curse+"/v1/mods/search?"+v.Encode(), &res); err != nil {
		return nil, err
	}
	var out []packHit
	for _, m := range res.Data {
		link := m.Links.WebsiteURL
		if !strings.HasPrefix(link, "https://www.curseforge.com/") {
			link = ""
		}
		out = append(out, packHit{strconv.FormatInt(m.ID, 10), m.Name, m.Summary, link, int64(m.Downloads)})
	}
	return out, nil
}

func (a packAPI) curseVersions(project string) (string, []packVersion, error) {
	if _, err := strconv.ParseUint(project, 10, 32); err != nil {
		return "", nil, errNoPack
	}
	var m struct{ Data curseMod }
	if err := a.get("CurseForge", a.curse+"/v1/mods/"+project, &m); err != nil {
		return "", nil, err
	}
	if m.Data.ClassID != 4471 {
		return "", nil, errNoPack
	}
	var res struct{ Data []curseFile }
	if err := a.get("CurseForge", a.curse+"/v1/mods/"+project+"/files?pageSize=50", &res); err != nil {
		return "", nil, err
	}
	var out []packVersion
	for _, f := range res.Data {
		if f.ServerPack == 0 {
			continue
		}
		pv := packVersion{ID: strconv.FormatInt(f.ID, 10), Title: f.DisplayName, Date: f.FileDate, Beta: f.ReleaseType != 1}
		for _, g := range f.GameVersions {
			if g != "" && g[0] >= '0' && g[0] <= '9' {
				pv.Minecraft = g
			} else if !strings.EqualFold(g, "client") && !strings.EqualFold(g, "server") {
				pv.Loader = g
			}
		}
		out = append(out, pv)
	}
	return m.Data.Name, out, nil
}

func (a packAPI) curseRequest(project, version string) (proto.ModpackRequest, error) {
	r := proto.ModpackRequest{Key: a.key()}
	load := func(id string) (curseFile, error) {
		var f struct{ Data curseFile }
		err := a.get("CurseForge", a.curse+"/v1/mods/"+project+"/files/"+id, &f)
		if err == nil && f.Data.DownloadURL == "" {
			err = errors.New("Der Autor erlaubt keinen Download außerhalb von CurseForge.")
		}
		return f.Data, err
	}
	client, err := load(version)
	if err != nil {
		return r, err
	}
	if client.ServerPack == 0 {
		return r, errors.New("Für diese Version gibt es kein Serverpaket.")
	}
	server, err := load(strconv.FormatInt(client.ServerPack, 10))
	if err != nil {
		return r, err
	}
	r.URL, r.SHA1 = server.DownloadURL, server.sha1()
	r.Manifest, r.ManifestSHA1 = client.DownloadURL, client.sha1()
	return r, nil
}

// --- Technic ---

// technicBuild is the launcher version Technic wants to be told.
const technicBuild = "999"

type technicPack struct {
	Name        string
	DisplayName string
	Version     string
	Minecraft   string
	Description string
	Server      string `json:"serverPackUrl"`
	Installs    int64
	PlatformURL string `json:"platformUrl"`
}

func (a packAPI) technicPack(slug string) (technicPack, error) {
	var p technicPack
	err := a.get("Technic", a.technic+"/modpack/"+slug+"?build="+technicBuild, &p)
	if err == nil && p.Name == "" {
		err = errNoPack
	}
	return p, err
}

func (a packAPI) technicSearch(q string) ([]packHit, error) {
	var slugs []string
	if q == "" {
		slugs = []string{"tekkitmain", "tekkit-2", "tekkit-legends", "tekkit", "hexxit", "attack-of-the-bteam", "blightfall"}
	} else {
		var res struct{ Modpacks []struct{ Slug string } }
		if err := a.get("Technic", a.technic+"/search?build="+technicBuild+"&q="+url.QueryEscape(q), &res); err != nil && err != errNoPack {
			return nil, err
		}
		for _, m := range res.Modpacks {
			if packID.MatchString(m.Slug) && len(slugs) < 20 {
				slugs = append(slugs, m.Slug)
			}
		}
	}
	hits := make([]packHit, len(slugs))
	var wg sync.WaitGroup
	for i, slug := range slugs {
		wg.Go(func() {
			// Only packs with files for servers.
			if p, err := a.technicPack(slug); err == nil && p.Server != "" {
				hits[i] = packHit{ID: slug, Name: cmp.Or(p.DisplayName, p.Name), Summary: p.Description, Downloads: p.Installs}
				if strings.HasPrefix(p.PlatformURL, "https://www.technicpack.net/") {
					hits[i].Link = p.PlatformURL
				}
			}
		})
	}
	wg.Wait()
	return slices.DeleteFunc(hits, func(h packHit) bool { return h.ID == "" }), nil
}

func (a packAPI) technicVersions(project string) (string, []packVersion, error) {
	p, err := a.technicPack(project)
	if err != nil {
		return "", nil, err
	}
	if p.Server == "" {
		return "", nil, errors.New("Für dieses Modpack bietet Technic kein Serverpaket an.")
	}
	return cmp.Or(p.DisplayName, p.Name), []packVersion{{ID: "current", Title: cmp.Or(p.Version, "aktuell"), Minecraft: p.Minecraft, Loader: "forge"}}, nil
}

func (a packAPI) technicRequest(project, _ string) (proto.ModpackRequest, error) {
	p, err := a.technicPack(project)
	if err != nil {
		return proto.ModpackRequest{}, err
	}
	if p.Server == "" || p.Minecraft == "" {
		return proto.ModpackRequest{}, errors.New("Für dieses Modpack bietet Technic kein Serverpaket an.")
	}
	return proto.ModpackRequest{URL: strings.Replace(p.Server, "http://", "https://", 1), Minecraft: p.Minecraft}, nil
}

// --- the page ---

type packView struct {
	Sources []packSource
	Source  packSource
	Query   string
	Hits    []packHit

	Project     string // chosen pack
	ProjectName string
	Versions    []packVersion

	Installed proto.Modpack
	NoCurse   bool
}

func (w *Web) modpackPage(v serverRow, q url.Values) (packView, error) {
	d := packView{Sources: w.packs.sources(), Query: strings.TrimSpace(q.Get("q")), NoCurse: w.packs.key() == ""}
	d.Source = d.Sources[0]
	if s, err := w.packs.source(q.Get("source")); err == nil {
		d.Source = s
	}
	var failed error
	if v.Status.State != stateUnknown {
		failed = slaveCall(v.Slave, 10*time.Second, "GET", apiPath(v)+"/modpack", nil, &d.Installed)
	}
	var err error
	switch d.Project = q.Get("project"); {
	case d.Project != "" && !packID.MatchString(d.Project):
		d.Project, err = "", errNoPack
	case d.Project != "":
		if d.ProjectName, d.Versions, err = d.Source.versions(d.Project); err != nil {
			d.Project = ""
		}
	case q.Has("source"):
		d.Hits, err = d.Source.search(d.Query)
	}
	return d, cmp.Or(err, failed)
}

func (w *Web) installModpack(r *http.Request, v serverRow) error {
	project, version := r.PostFormValue("project"), r.PostFormValue("version")
	src, err := w.packs.source(r.PostFormValue("source"))
	if err != nil {
		return err
	}
	if !packID.MatchString(project) || !packID.MatchString(version) {
		return errNoPack
	}
	name, versions, err := src.versions(project)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(versions, func(x packVersion) bool { return x.ID == version })
	if i < 0 {
		return errors.New("Diese Version gibt es nicht mehr, bitte neu auswählen.")
	}
	req, err := src.request(project, version)
	if err != nil {
		return err
	}
	req.Source, req.Project, req.Version, req.Name, req.Title = src.ID, project, version, name, versions[i].Title
	req.AllMods = src.ID == proto.PackModrinth && r.PostFormValue("servermods") == ""
	return w.sendModpack(r, v, req)
}

func (w *Web) removeModpack(r *http.Request, v serverRow) error {
	return w.sendModpack(r, v, proto.ModpackRequest{Remove: &proto.InstallRequest{Source: v.Game.Source, Version: v.Version, MemoryMB: v.RAMMB, Init: initFiles(v)}})
}

func (w *Web) sendModpack(r *http.Request, v serverRow, req proto.ModpackRequest) error {
	req.Backup, req.NewWorld = r.PostFormValue("backup") != "", r.PostFormValue("newworld") != ""
	if req.Backup {
		req.Offsite = w.offsite()
	}
	return slaveCall(v.Slave, 30*time.Second, "POST", apiPath(v)+"/modpack", req, nil)
}

func (w *Web) saveCurseForge(rw http.ResponseWriter, r *http.Request, s *session) {
	msg := "Gespeichert, CurseForge steht jetzt unter „Modpacks“ zur Auswahl."
	err := func() error {
		if r.PostFormValue("off") != "" {
			msg = "CurseForge ist abgeschaltet."
			return w.store.SetSetting("curseforge", w.store.Seal(""))
		}
		key := strings.TrimSpace(r.PostFormValue("key"))
		if key == "" || len(key) > 200 || strings.ContainsAny(key, " \r\n") {
			return errors.New("Bitte den API-Key von CurseForge einfügen.")
		}
		test := w.packs
		test.key = func() string { return key }
		if _, err := test.curseSearch(""); err != nil {
			return fmt.Errorf("Nicht gespeichert: %w", err)
		}
		return w.store.SetSetting("curseforge", w.store.Seal(key))
	}()
	if err == nil {
		w.store.Audit(s.who(), "CurseForge-Zugang geändert")
	}
	w.redirect(rw, r, s, "/admin/extras", msg, err)
}
