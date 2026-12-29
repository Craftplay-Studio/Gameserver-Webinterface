package master

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// brand is what the administrator chose under "Aussehen".
type brand struct {
	Name  string `json:"name"`
	Color string `json:"color"`
	Logo  int64  `json:"logo"` // when it was uploaded, 0 = the symbol of this program
}

const (
	brandName  = "Gameserver"
	brandColor = "#ff7a5c"
	maxLogo    = 1 << 20
)

var (
	brandColors = []string{brandColor, "#4fb3ff", "#6fdb9f", "#b79bff", "#ffc561", "#ff7fb0"}
	hexColor    = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

func (w *Web) brand() brand {
	var b brand
	_ = json.Unmarshal(w.store.Setting("brand"), &b)
	if b.Name == "" {
		b.Name = brandName
	}
	if !hexColor.MatchString(b.Color) {
		b.Color = brandColor
	}
	return b
}

// Symbol is the address of the logo. It changes with the logo and the color.
func (b brand) Symbol() string {
	return fmt.Sprintf("/brand/logo?v=%d%s", b.Logo, b.Color[1:])
}

func (b brand) Sheet() string { return "/brand/style.css?v=" + b.Color[1:] }

// luminance as WCAG defines it.
func luminance(hex string) float64 {
	var l float64
	for i, f := range []float64{0.2126, 0.7152, 0.0722} {
		n, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c := float64(n) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l += f * c
	}
	return l
}

func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func (w *Web) brandSheet(rw http.ResponseWriter, _ *http.Request) {
	c := w.brand().Color
	on := "#0d1416"
	if contrast(c, "#ffffff") > contrast(c, on) {
		on = "#ffffff"
	}
	rw.Header().Set("Content-Type", "text/css; charset=utf-8")
	rw.Header().Set("Cache-Control", "max-age=86400")
	fmt.Fprintf(rw, ":root{--accent:%s;--on:%s}\n", c, on)
}

const symbol = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="3" width="20" height="8" rx="2"/><rect x="2" y="13" width="20" height="8" rx="2"/><path d="M6 7h.01M6 17h.01"/></svg>`

func (w *Web) brandLogo(rw http.ResponseWriter, _ *http.Request) {
	rw.Header().Set("Cache-Control", "max-age=86400")
	rw.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	b := w.brand()
	if b.Logo != 0 {
		if logo := w.store.Setting("logo"); logoType(logo) != "" {
			rw.Header().Set("Content-Type", logoType(logo))
			_, _ = rw.Write(logo)
			return
		}
	}
	rw.Header().Set("Content-Type", "image/svg+xml")
	fmt.Fprintf(rw, symbol, b.Color)
}

// logoType recognises the pictures that every browser shows. SVG is not among
// them, because it can hold scripts.
func logoType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/webp":
		return t
	}
	return ""
}

func (w *Web) lookPage(rw http.ResponseWriter, _ *http.Request, s *session) {
	w.render(rw, s, "look", page{Title: "Aussehen", Active: "look", D: map[string]any{"Colors": brandColors, "Default": brandName}})
}

func (w *Web) saveLook(rw http.ResponseWriter, r *http.Request, s *session) {
	b := w.brand()
	msg := "Gespeichert."
	err := func() error {
		// FormFile reads the whole form, too large ones end here.
		f, h, err := r.FormFile("logo")
		if err != nil && !errors.Is(err, http.ErrMissingFile) && !errors.Is(err, http.ErrNotMultipart) {
			return errors.New("Das Logo ist zu groß, erlaubt ist 1 MB.")
		}
		if r.FormValue("remove") != "" {
			b.Logo, msg = 0, "Das Logo ist entfernt."
			return w.store.SetSetting("logo", []byte{})
		}
		name := strings.TrimSpace(r.FormValue("name"))
		if len([]rune(name)) > 40 || strings.ContainsFunc(name, func(c rune) bool { return c < ' ' || c == ':' }) {
			return errors.New("Der Name darf höchstens 40 Zeichen lang sein und keinen Doppelpunkt enthalten.")
		}
		color := strings.ToLower(strings.TrimSpace(r.FormValue("color")))
		if color != "" && color[0] != '#' {
			color = "#" + color
		}
		if color == "" {
			color = brandColor
		}
		if !hexColor.MatchString(color) {
			return errors.New("Die Farbe bitte so angeben: #4FB3FF")
		}
		if contrast(color, "#1a2629") < 2 {
			return errors.New("Diese Farbe ist auf dem dunklen Hintergrund kaum zu sehen. Bitte eine hellere wählen.")
		}
		b.Name, b.Color = name, color
		if h == nil {
			return nil
		}
		defer f.Close()
		logo, err := io.ReadAll(io.LimitReader(f, maxLogo+1))
		if err != nil || len(logo) > maxLogo {
			return errors.New("Das Logo ist zu groß, erlaubt ist 1 MB.")
		}
		kind := logoType(logo)
		if kind == "" {
			return errors.New("Das Logo muss ein Bild vom Typ PNG, JPG oder WebP sein.")
		}
		if kind != "image/webp" {
			if err := checkImage(logo); err != nil {
				return err
			}
		}
		b.Logo = time.Now().Unix()
		return w.store.SetSetting("logo", bytes.Clone(logo))
	}()
	if err == nil {
		text, _ := json.Marshal(b)
		if err = w.store.SetSetting("brand", text); err == nil {
			w.store.Audit(s.who(), "Aussehen geändert")
		}
	}
	w.redirect(rw, r, s, "/admin/look", msg, err)
}

// subject puts the name before the subject of an e-mail.
func (w *Web) subject(s string) string { return w.brand().Name + ": " + s }
