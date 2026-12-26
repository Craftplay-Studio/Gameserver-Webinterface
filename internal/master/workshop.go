package master

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type workshopItem struct {
	Title   string
	AppID   int
	Updated int64
	Image   string
	Size    int64
	Users   int
	Text    string
}

const steamAPI = "https://api.steampowered.com/ISteamRemoteStorage/"

// workshopDetails asks Steam for title and date of Workshop items. This web
// method works without an API key.
func workshopDetails(ids []uint64) (map[uint64]workshopItem, error) {
	var res struct {
		Response struct {
			Files []struct {
				ID      string `json:"publishedfileid"`
				Result  int    `json:"result"`
				Title   string `json:"title"`
				AppID   int    `json:"consumer_app_id"`
				Updated int64  `json:"time_updated"`
				Image   string `json:"preview_url"`
				Size    int64  `json:"file_size,string"`
				Users   int    `json:"lifetime_subscriptions"`
				Text    string `json:"description"`
			} `json:"publishedfiledetails"`
		} `json:"response"`
	}
	if err := askSteam("GetPublishedFileDetails", "itemcount", ids, &res); err != nil {
		return nil, err
	}
	out := map[uint64]workshopItem{}
	for _, f := range res.Response.Files {
		if id, err := strconv.ParseUint(f.ID, 10, 64); err == nil && f.Result == 1 {
			out[id] = workshopItem{f.Title, f.AppID, f.Updated, thumbnail(f.Image), f.Size, f.Users, summary(f.Text)}
		}
	}
	return out, nil
}

func askSteam(method, count string, ids []uint64, out any) error {
	v := url.Values{count: {strconv.Itoa(len(ids))}}
	for i, id := range ids {
		v.Set("publishedfileids["+strconv.Itoa(i)+"]", strconv.FormatUint(id, 10))
	}
	c := &http.Client{Timeout: 8 * time.Second}
	resp, err := c.PostForm(steamAPI+method+"/v1/", v)
	if err != nil {
		return errors.New("Der Steam Workshop ist nicht erreichbar.")
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return errors.New("Der Steam Workshop hat unverständlich geantwortet.")
	}
	return nil
}

// workshopCollections returns the content of those IDs that are collections.
func workshopCollections(ids []uint64) (map[uint64][]uint64, error) {
	var res struct {
		Response struct {
			Details []struct {
				ID       string `json:"publishedfileid"`
				Result   int    `json:"result"`
				Children []struct {
					ID string `json:"publishedfileid"`
				} `json:"children"`
			} `json:"collectiondetails"`
		} `json:"response"`
	}
	if err := askSteam("GetCollectionDetails", "collectioncount", ids, &res); err != nil {
		return nil, err
	}
	out := map[uint64][]uint64{}
	for _, d := range res.Response.Details {
		id, err := strconv.ParseUint(d.ID, 10, 64)
		if err != nil || d.Result != 1 {
			continue
		}
		out[id] = []uint64{}
		for _, c := range d.Children {
			if child, err := strconv.ParseUint(c.ID, 10, 64); err == nil {
				out[id] = append(out[id], child)
			}
		}
	}
	return out, nil
}

const maxMods = 200

// expandMods replaces collections by their content. Collections may contain
// others.
func (w *Web) expandMods(ids []uint64) ([]uint64, error) {
	for range 3 {
		sets, err := w.collections(ids)
		if err != nil || len(sets) == 0 {
			return ids, nil // the download works without Steam's web service
		}
		var out []uint64
		for _, id := range ids {
			add, ok := sets[id]
			if !ok {
				add = []uint64{id}
			}
			for _, x := range add {
				if !slices.Contains(out, x) {
					out = append(out, x)
				}
			}
		}
		if len(out) == 0 {
			return nil, errors.New("Die Sammlung ist leer.")
		}
		if len(out) > maxMods {
			return nil, errors.New("Mehr als 200 Mods auf einmal sind nicht möglich.")
		}
		ids = out
	}
	return ids, nil
}

// thumbnail lets through images from Steam only, in a small size.
func thumbnail(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host != workshopImages {
		return ""
	}
	return "https://" + workshopImages + u.EscapedPath() + "?imw=160&imh=160&ima=fit&impolicy=Letterbox"
}

const workshopImages = "images.steamusercontent.com"

var bbCode = regexp.MustCompile(`(?s)\[(?:img|previewyoutube)[^\]]*\].*?\[/(?:img|previewyoutube)\]|\[/?[a-zA-Z*][^\]]*\]|https?://\S+`)

// summary is the beginning of a description without its markup.
func summary(s string) string {
	r := []rune(strings.Join(strings.Fields(bbCode.ReplaceAllString(s, " ")), " "))
	if len(r) > 140 {
		return strings.TrimSpace(string(r[:140])) + "…"
	}
	return string(r)
}

type modHit struct {
	ID uint64
	workshopItem
	Installed bool
}

type modSearch struct {
	Query, Sort      string
	Sorts            []option
	Hits             []modHit
	Page, Prev, Next int
	Failed           string
}

var workshopSorts = []option{{Value: "trend", Label: "Beliebt diese Woche"}, {Value: "totaluniquesubscribers", Label: "Meiste Abonnenten"},
	{Value: "mostrecent", Label: "Neueste"}, {Value: "lastupdated", Label: "Zuletzt aktualisiert"}}

// The search page contains its result as JSON inside of a JavaScript string. The
// links are the second choice, because descriptions contain some as well.
var (
	workshopResult = regexp.MustCompile(`publishedfileid\\*":\\*"(\d+)\\*",\\*"creator\\*"`)
	workshopEntry  = regexp.MustCompile(`filedetails/\?id=(\d+)`)
)

const workshopPage = 30

// workshopBrowse reads the IDs from the search page of the Workshop. Steam's
// search interface would need an API key.
func workshopBrowse(app int, query, sort string, page int) ([]uint64, error) {
	v := url.Values{"appid": {strconv.Itoa(app)}, "browsesort": {sort}, "section": {"readytouseitems"},
		"actualsort": {sort}, "p": {strconv.Itoa(page)}, "numperpage": {strconv.Itoa(workshopPage)}}
	if sort == "trend" {
		v.Set("days", "7")
	}
	if query != "" {
		v.Set("searchtext", query)
	}
	c := &http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get("https://steamcommunity.com/workshop/browse/?" + v.Encode())
	if err != nil {
		return nil, errors.New("Der Steam Workshop ist nicht erreichbar.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("Der Steam Workshop nimmt gerade keine Suche an (" + resp.Status + ").")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, errors.New("Der Steam Workshop ist nicht erreichbar.")
	}
	return entryIDs(string(b)), nil
}

func entryIDs(page string) (out []uint64) {
	found := workshopResult.FindAllStringSubmatch(page, -1)
	if len(found) == 0 && !strings.Contains(page, "workshop_browse") {
		found = workshopEntry.FindAllStringSubmatch(page, -1)
	}
	for _, m := range found {
		if id, err := strconv.ParseUint(m[1], 10, 64); err == nil && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (w *Web) searchMods(v serverRow, q url.Values, installed []uint64) modSearch {
	s := modSearch{Query: strings.TrimSpace(q.Get("q")), Sorts: workshopSorts, Page: 1}
	if len(s.Query) > 100 {
		s.Query = ""
	}
	for _, o := range workshopSorts {
		if o.Value == q.Get("sort") {
			s.Sort = o.Value
		}
	}
	if n, err := strconv.Atoi(q.Get("p")); err == nil && n > 0 && n <= 1000 {
		s.Page = n
	}
	sort := s.Sort
	switch {
	case sort != "":
	case s.Query == "":
		sort = "trend"
	default:
		sort = "textsearch"
	}
	ids, err := w.browse(v.Game.WorkshopApp, s.Query, sort, s.Page)
	if err == nil && len(ids) > 0 {
		var items map[uint64]workshopItem
		items, err = w.workshop(ids)
		for _, id := range ids {
			if item := items[id]; item.AppID == v.Game.WorkshopApp {
				s.Hits = append(s.Hits, modHit{id, item, slices.Contains(installed, id)})
			}
		}
	}
	if err != nil {
		s.Failed = err.Error()
	}
	s.Prev = s.Page - 1
	if len(ids) >= workshopPage {
		s.Next = s.Page + 1
	}
	return s
}

var workshopURL = regexp.MustCompile(`[?&]id=(\d+)`)

// parseModIDs reads IDs or Workshop links, separated by space, comma or newline.
func parseModIDs(s string) ([]uint64, error) {
	var out []uint64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\n' || r == '\r' || r == '\t' }) {
		if m := workshopURL.FindStringSubmatch(f); m != nil {
			f = m[1]
		}
		id, err := strconv.ParseUint(f, 10, 64)
		if err != nil || id == 0 {
			return nil, errors.New("„" + f + "“ ist keine Mod-ID und kein Workshop-Link.")
		}
		out = append(out, id)
	}
	if len(out) == 0 || len(out) > 50 {
		return nil, errors.New("Bitte 1 bis 50 Mod-IDs oder Workshop-Links angeben.")
	}
	return out, nil
}
