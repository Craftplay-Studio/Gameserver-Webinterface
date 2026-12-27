// Package settings reads and writes single values in the configuration files of
// game servers, and leaves the rest of the file as it is.
package settings

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// File formats.
const (
	Cfg   = "cfg"   // Source and Quake engines: key "value", set key "value"
	Ini   = "ini"   // key=value, optionally below a [Section]
	XML   = "xml"   // <property name="key" value="value"/>
	Attr  = "attr"  // key="value" as attribute of the first XML element
	Elem  = "elem"  // <a><b>value</b></a>, the key is a path like a>b, b#2 is the second b
	SQM   = "sqm"   // Arma and DayZ: key = "value";
	Lua   = "lua"   // key = value,
	Colon = "colon" // key: value
	Tuple = "tuple" // Palworld: OptionSettings=(Key="value",Other=1)
	JSON  = "json"  // the key is a path like game.name
)

func pattern(format, key string) *regexp.Regexp {
	k := regexp.QuoteMeta(key)
	switch format {
	case Cfg:
		return regexp.MustCompile(`(?m)^([ \t]*(?:set[asu]?[ \t]+)?` + k + `[ \t]+)("[^"\r\n]*"|[^ \t\r\n"]+)`)
	case Ini:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*=[ \t]*)([^\r\n]*)`)
	case XML:
		return regexp.MustCompile(`(<property[ \t]+name="` + k + `"[ \t]+value=")([^"]*)`)
	case Attr:
		return regexp.MustCompile(`(\s` + k + `=")([^"]*)`)
	case SQM:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*=[ \t]*)("[^"\r\n]*"|[^;\r\n]*)`)
	case Lua:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*=[ \t]*)("[^"\r\n]*"|[^,\r\n]*)`)
	case Colon:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*:[ \t]*)("[^"\r\n]*"|[^\r\n]*)`)
	case Tuple:
		return regexp.MustCompile(`([(,]` + k + `=)("[^"]*"|\([^()]*\)|[^,()]*)`)
	}
	return nil
}

var (
	xmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	xmlRoot    = regexp.MustCompile(`(?s)<[A-Za-z][^<>]*>`)
	header     = regexp.MustCompile(`(?m)^[ \t]*\[([^\]\r\n]+)\][ \t]*\r?$`)
)

// scope is the part of the file that belongs to a section: the text between its
// header and the next one. Without a section it is the whole file.
func scope(format, content, section string) (from, to int, ok bool) {
	switch {
	case format == Attr:
		for _, m := range xmlRoot.FindAllStringIndex(content, -1) {
			return m[0], m[1], true
		}
		return 0, 0, false
	case format != Ini || section == "":
		return 0, len(content), true
	}
	all := header.FindAllStringSubmatchIndex(content, -1)
	for i, m := range all {
		if !strings.EqualFold(content[m[2]:m[3]], section) {
			continue
		}
		to = len(content)
		if i+1 < len(all) {
			to = all[i+1][0]
		}
		return m[1], to, true
	}
	return 0, 0, false
}

// locate returns the byte range of a value.
func locate(format, content, section, key string) (from, to int, ok bool) {
	if format == JSON {
		for _, v := range scanJSON(content) {
			if v.path == key {
				return v.from, v.to, true
			}
		}
		return 0, 0, false
	}
	if format == Elem {
		return locateElem(content, key)
	}
	re := pattern(format, key)
	if re == nil {
		return 0, 0, false
	}
	a, b, ok := scope(format, content, section)
	if !ok {
		return 0, 0, false
	}
	var comments [][]int
	if format == XML {
		comments = xmlComment.FindAllStringIndex(content, -1)
	}
next:
	for _, m := range re.FindAllStringSubmatchIndex(content[a:b], -1) {
		for _, c := range comments {
			if a+m[0] >= c[0] && a+m[0] < c[1] {
				continue next
			}
		}
		return a + m[4], a + m[5], true
	}
	return 0, 0, false
}

// locateElem finds the text inside an XML element. Attributes and elements of
// the same name inside each other are not supported, configuration files of
// games have neither.
func locateElem(content, key string) (from, to int, ok bool) {
	// Comments are blanked, so that the positions stay the same.
	content = xmlComment.ReplaceAllStringFunc(content, func(c string) string { return strings.Repeat(" ", len(c)) })
	to = len(content)
	for _, name := range strings.Split(key, ">") {
		name, nth, _ := strings.Cut(name, "#")
		n, _ := strconv.Atoi(nth)
		start, end := "<"+name+">", "</"+name+">"
		for i := max(n, 1); i > 0; i-- {
			at := strings.Index(content[from:to], start)
			if at < 0 {
				return 0, 0, false
			}
			from += at + len(start)
		}
		at := strings.Index(content[from:to], end)
		if at < 0 {
			return 0, 0, false
		}
		to = from + at
	}
	return from, to, true
}

func quoted(v string) bool { return len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' }

// plain turns the text in the file into the value.
func plain(format, raw string) string {
	switch format {
	case XML, Attr, Elem:
		return html.UnescapeString(raw)
	case JSON:
		var s string
		if json.Unmarshal([]byte(raw), &s) == nil && raw != "null" {
			return s
		}
		if raw == "null" {
			return ""
		}
		return raw
	}
	v := strings.TrimSpace(raw)
	if format == Lua || format == Colon {
		if i := strings.Index(v, "//"); i >= 0 && !quoted(v) {
			v = strings.TrimSpace(v[:i])
		}
	}
	if quoted(v) {
		return v[1 : len(v)-1]
	}
	return v
}

// GetIn returns the value of key in a section, and whether the file has it.
func GetIn(format, content, section, key string) (string, bool) {
	from, to, ok := locate(format, content, section, key)
	if !ok {
		return "", false
	}
	return plain(format, content[from:to]), true
}

// Get is GetIn for a key in any section.
func Get(format, content, key string) (string, bool) { return GetIn(format, content, "", key) }

var number = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func encode(format, old, value string) (string, error) {
	switch format {
	case Cfg:
		return `"` + value + `"`, nil
	case XML, Attr, Elem:
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(value))
		return b.String(), nil
	case JSON:
		switch {
		case old == "true" || old == "false":
			if value != "true" && value != "false" {
				return "", errors.New("bitte true oder false angeben")
			}
			return value, nil
		case number.MatchString(old):
			if !number.MatchString(value) {
				return "", errors.New("bitte eine Zahl angeben")
			}
			return value, nil
		}
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		err := e.Encode(value)
		return strings.TrimSpace(b.String()), err
	case SQM:
		if number.MatchString(value) && !quoted(old) {
			return value, nil
		}
		return `"` + value + `"`, nil
	case Tuple:
		if quoted(old) {
			return `"` + value + `"`, nil
		}
		if strings.ContainsAny(value, ",()") {
			return "", errors.New("Komma und Klammern sind hier nicht möglich")
		}
		return value, nil
	case Lua:
		if !quoted(old) && strings.ContainsAny(value, ",{}") {
			return "", errors.New("Komma und Klammern sind hier nicht möglich")
		}
	}
	if quoted(strings.TrimSpace(old)) { // keep the quotes of ini, lua and colon files
		return `"` + value + `"`, nil
	}
	return value, nil
}

// Set writes value and returns the new content.
func Set(format, content, section, key, value string) (string, error) {
	if len(value) > 500 || strings.ContainsAny(value, "\r\n\x00\"") {
		return "", errors.New("der Wert darf keine Anführungszeichen oder Zeilenumbrüche enthalten und höchstens 500 Zeichen haben")
	}
	if from, to, ok := locate(format, content, section, key); ok {
		old := content[from:to]
		tail := ""
		if format == Lua || format == Colon { // a comment behind the value stays
			if i := strings.Index(old, "//"); i >= 0 && !quoted(strings.TrimSpace(old)) {
				old, tail = old[:i], " "+old[i:]
			}
		}
		if format != JSON {
			old = strings.TrimSpace(old)
		}
		encoded, err := encode(format, old, value)
		if err != nil {
			return "", err
		}
		return content[:from] + encoded + tail + content[to:], nil
	}
	encoded, err := encode(format, "", value)
	if err != nil {
		return "", err
	}
	// The key is missing: add it.
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	switch format {
	case Cfg:
		return content + key + " " + encoded + "\n", nil
	case SQM:
		return content + key + " = " + encoded + ";\n", nil
	case Ini:
		line := key + "=" + encoded + "\n"
		if section == "" {
			return content + line, nil
		}
		if at, _, ok := scope(Ini, content, section); ok {
			if at < len(content) && content[at] == '\n' {
				at++
			}
			return content[:at] + line + content[at:], nil
		}
		return content + "[" + section + "]\n" + line, nil
	case XML:
		if at := strings.LastIndex(content, "</ServerSettings>"); at >= 0 {
			return content[:at] + `	<property name="` + key + `" value="` + encoded + `"/>` + "\n" + content[at:], nil
		}
	}
	return "", errors.New(key + " fehlt in der Datei, bitte im Config-Editor ergänzen")
}

// Remove deletes the line of a key, so that the game uses its default again.
func Remove(format, content, section, key string) (string, error) {
	from, to, ok := locate(format, content, section, key)
	if !ok {
		return content, nil
	}
	if format != Cfg && format != Ini && format != SQM {
		return "", errors.New("dieser Wert darf nicht leer sein")
	}
	start := strings.LastIndex(content[:from], "\n") + 1
	end := len(content)
	if i := strings.Index(content[to:], "\n"); i >= 0 {
		end = to + i + 1
	}
	return content[:start] + content[end:], nil
}

// --- listing ---

// Item is one value found in a file.
type Item struct {
	Section, Key, Value string
	Hint                string // comment next to it
}

var (
	cfgLine    = regexp.MustCompile(`^[ \t]*(?:set[asu]?[ \t]+)?([A-Za-z_][\w.]*)[ \t]+("[^"]*"|[^\s"/]+)[ \t]*(?://[ \t]*(.*))?$`)
	iniLine    = regexp.MustCompile(`^[ \t]*([A-Za-z_][\w.\- ]*?)[ \t]*=(.*)$`)
	sqmLine    = regexp.MustCompile(`^([A-Za-z_]\w*)[ \t]*=[ \t]*("[^"]*"|[^;"{]*);[ \t]*(?://[ \t]*(.*))?$`)
	luaLine    = regexp.MustCompile(`^[ \t]*([A-Za-z_]\w*)[ \t]*=[ \t]*("[^"]*"|[^,"{]*),?[ \t]*(?://[ \t]*(.*))?$`)
	colonLine  = regexp.MustCompile(`^[ \t]*([A-Za-z_]\w*)[ \t]*:[ \t]*("[^"]*"|[^"\[{]+?|)[ \t]*(?://[ \t]*(.*))?$`)
	xmlItem    = regexp.MustCompile(`(?m)<property[ \t]+name="([^"]+)"[ \t]+value="([^"]*)"[^>]*>(?:[ \t]*<!--(.*?)-->)?`)
	attrItem   = regexp.MustCompile(`\s([A-Za-z_][\w.\-]*)="([^"]*)"`)
	tupleItem  = regexp.MustCompile(`[(,](\w+)=("[^"]*"|\([^()]*\)|[^,()]*)`)
	cfgCommand = regexp.MustCompile(`^(exec|execifexists|alias|bind|log|writeid|writeip|heartbeat|say|echo|map|changelevel|add_vote|addip|banid|logaddress_add|vstr|wait|seta?|sets|setu)$`)
)

// List returns every single value of a file. Keys that occur more than once are
// lists and left out, they belong into the editor.
func List(format, content string) []Item {
	var out []Item
	content = strings.TrimPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "\ufeff")
	switch format {
	case JSON:
		for _, v := range scanJSON(content) {
			if v.inArray { // the form shows no lists
				continue
			}
			out = append(out, Item{Key: v.path, Value: plain(JSON, content[v.from:v.to])})
		}
	case XML:
		for _, m := range xmlItem.FindAllStringSubmatchIndex(content, -1) {
			hint := ""
			if m[6] >= 0 {
				hint = strings.TrimSpace(content[m[6]:m[7]])
			}
			inside := false
			for _, c := range xmlComment.FindAllStringIndex(content, -1) {
				inside = inside || (m[0] > c[0] && m[0] < c[1])
			}
			if !inside {
				out = append(out, Item{Key: content[m[2]:m[3]], Value: html.UnescapeString(content[m[4]:m[5]]), Hint: hint})
			}
		}
	case Attr:
		if a, b, ok := scope(Attr, content, ""); ok {
			for _, m := range attrItem.FindAllStringSubmatch(content[a:b], -1) {
				out = append(out, Item{Key: m[1], Value: html.UnescapeString(m[2])})
			}
		}
	case Tuple:
		for _, m := range tupleItem.FindAllStringSubmatch(content, -1) {
			if m[1] != "OptionSettings" && !strings.HasPrefix(m[2], "(") {
				out = append(out, Item{Key: m[1], Value: plain(Tuple, m[2])})
			}
		}
	default:
		out = listLines(format, content)
	}
	count := map[string]int{}
	for _, v := range out {
		count[v.Section+"\x00"+v.Key]++
	}
	var single []Item
	for _, v := range out {
		if r := []rune(v.Hint); len(r) > 200 {
			v.Hint = string(r[:200]) + " …"
		}
		if count[v.Section+"\x00"+v.Key] == 1 {
			single = append(single, v)
		}
	}
	return single
}

func listLines(format, content string) []Item {
	re := map[string]*regexp.Regexp{Cfg: cfgLine, Ini: iniLine, SQM: sqmLine, Lua: luaLine, Colon: colonLine}[format]
	if re == nil {
		return nil
	}
	var out []Item
	section := ""
	var above []string // comment lines directly above
	for _, line := range strings.Split(content, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			above = nil
			continue
		}
		if c := strings.TrimLeft(t, "/#;-"); c != t {
			if c = strings.TrimSpace(c); strings.Trim(c, "*-=# ") != "" {
				above = append(above, c)
			} else {
				above = nil
			}
			continue
		}
		if format == Ini {
			if m := header.FindStringSubmatch(line); m != nil {
				section, above = m[1], nil
				continue
			}
		}
		m := re.FindStringSubmatch(line)
		if m == nil || (format == Cfg && cfgCommand.MatchString(m[1])) {
			above = nil
			continue
		}
		v := Item{Section: section, Key: m[1], Value: plain(format, m[2])}
		if len(m) > 3 && m[3] != "" {
			v.Hint = m[3]
		} else {
			v.Hint = strings.Join(above, " ")
		}
		above = nil
		if format == Ini && strings.HasPrefix(v.Value, "(") {
			continue // structures belong into the editor
		}
		out = append(out, v)
	}
	return out
}

type jsonValue struct {
	path     string
	from, to int
	inArray  bool
}

// scanJSON finds all single values with their position.
func scanJSON(content string) []jsonValue {
	d := json.NewDecoder(strings.NewReader(content))
	d.UseNumber()
	var out []jsonValue
	var walk func(path string, inArray bool) error
	walk = func(path string, inArray bool) error {
		before := int(d.InputOffset())
		t, err := d.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'):
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				p, _ := k.(string)
				if path != "" {
					p = path + "." + p
				}
				if err := walk(p, inArray); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case json.Delim('['):
			for i := 0; d.More(); i++ {
				if err := walk(path+"["+strconv.Itoa(i)+"]", true); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
		to := int(d.InputOffset())
		from := before + len(content[before:to]) - len(strings.TrimLeft(content[before:to], " \t\r\n:,"))
		out = append(out, jsonValue{path, from, to, inArray})
		return nil
	}
	if walk("", false) != nil {
		return nil // not valid JSON, leave it to the editor
	}
	return out
}
