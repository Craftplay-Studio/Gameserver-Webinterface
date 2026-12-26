package master

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type workshopItem struct {
	Title   string
	AppID   int
	Updated int64
}

// workshopDetails asks Steam for title and date of Workshop items. This web
// method works without an API key.
func workshopDetails(ids []uint64) (map[uint64]workshopItem, error) {
	v := url.Values{"itemcount": {strconv.Itoa(len(ids))}}
	for i, id := range ids {
		v.Set("publishedfileids["+strconv.Itoa(i)+"]", strconv.FormatUint(id, 10))
	}
	c := &http.Client{Timeout: 5 * time.Second}
	resp, err := c.PostForm("https://api.steampowered.com/ISteamRemoteStorage/GetPublishedFileDetails/v1/", v)
	if err != nil {
		return nil, errors.New("der Steam Workshop ist nicht erreichbar")
	}
	defer resp.Body.Close()
	var res struct {
		Response struct {
			Files []struct {
				ID      string `json:"publishedfileid"`
				Result  int    `json:"result"`
				Title   string `json:"title"`
				AppID   int    `json:"consumer_app_id"`
				Updated int64  `json:"time_updated"`
			} `json:"publishedfiledetails"`
		} `json:"response"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&res); err != nil {
		return nil, errors.New("der Steam Workshop hat unverständlich geantwortet")
	}
	out := map[uint64]workshopItem{}
	for _, f := range res.Response.Files {
		if id, err := strconv.ParseUint(f.ID, 10, 64); err == nil && f.Result == 1 {
			out[id] = workshopItem{f.Title, f.AppID, f.Updated}
		}
	}
	return out, nil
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
