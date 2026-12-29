package settings

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Forms for files whose content nobody knows beforehand: the settings of the
// controllers for Trackmania and of their plugins. Only single values that are
// plainly written there can be changed, everything else stays as it is.

const (
	FormXML = "formxml" // elements without elements inside
	FormPHP = "php"     // $name = value;
	FormJS  = "js"      // key: value in objects, also JSON
)

// Kinds of values.
const (
	KindText   = "text"
	KindNumber = "number"
	KindBool   = "bool"
)

// FormItem is one value of a file.
type FormItem struct {
	ID       string
	Section  string
	Key      string
	Value    string
	Hint     string // the comment of the author
	Kind     string
	from, to int
	quote    byte // of the text, or 0
}

const maxFormItems = 3000

// Form lists the values of a file.
func Form(format, content string) ([]FormItem, error) {
	var out []FormItem
	var err error
	switch format {
	case FormXML:
		out, err = formXML(content)
	case FormPHP, FormJS:
		p := &codeParser{s: content, php: format == FormPHP}
		if err = p.scan(); err == nil {
			if p.php {
				p.statements()
			} else {
				p.objects()
			}
			out = p.out
		}
	default:
		return nil, errors.New("unbekanntes Format")
	}
	if err != nil {
		return nil, err
	}
	if len(out) > maxFormItems {
		return nil, errors.New("die Datei hat zu viele Werte")
	}
	seen := map[string]int{}
	for i := range out {
		id := out[i].Key
		if out[i].Section != "" {
			id = out[i].Section + " > " + id
		}
		seen[id]++
		if n := seen[id]; n > 1 {
			id += " #" + strconv.Itoa(n)
			out[i].Key += " (" + strconv.Itoa(n) + ")"
		}
		out[i].ID = id
	}
	return out, nil
}

var formNumber = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// SetForm writes values, by the ID of the item. Unknown ones are an error,
// because the file has changed then.
func SetForm(format, content string, values map[string]string) (string, error) {
	items, err := Form(format, content)
	if err != nil {
		return "", err
	}
	found := 0
	slices.Reverse(items) // so that the places in front stay the same
	out := content
	for _, it := range items {
		v, ok := values[it.ID]
		if !ok {
			continue
		}
		found++
		if v == it.Value {
			continue
		}
		if len(v) > 2000 || strings.ContainsAny(v, "\r\n\x00") {
			return "", fmt.Errorf("%s: höchstens 2000 Zeichen in einer Zeile sind möglich", it.Key)
		}
		var raw string
		switch {
		case it.Kind == KindBool:
			if !strings.EqualFold(v, "true") && !strings.EqualFold(v, "false") {
				return "", fmt.Errorf("%s: bitte an oder aus wählen", it.Key)
			}
			raw = boolLike(it.Value, strings.EqualFold(v, "true"))
		case format == FormXML:
			var b strings.Builder
			_ = xml.EscapeText(&b, []byte(v))
			raw = strings.NewReplacer("&#39;", "'", "&#34;", `"`, "&#x9;", "\t").Replace(b.String())
		case it.Kind == KindNumber:
			if v = strings.TrimSpace(strings.Replace(v, ",", ".", 1)); !formNumber.MatchString(v) {
				return "", fmt.Errorf("%s: bitte eine Zahl angeben", it.Key)
			}
			raw = v
		case it.quote == '`':
			// Placeholders are code. New ones must already be in the file.
			for _, m := range jsPlaceholder.FindAllString(v, -1) {
				if !strings.Contains(content, m) {
					return "", fmt.Errorf("%s: den Platzhalter %s gibt es in dieser Datei nicht", it.Key, m)
				}
			}
			if rest := jsPlaceholder.ReplaceAllString(v, ""); strings.Contains(rest, "${") || strings.ContainsAny(v, "`\\") {
				return "", fmt.Errorf("%s: umgekehrte Schrägstriche und das Zeichen ` sind hier nicht möglich", it.Key)
			}
			raw = "`" + v + "`"
		default:
			q := it.quote
			if format == FormPHP {
				q = '\'' // there $ has no meaning
			}
			raw = string(q) + strings.NewReplacer(`\`, `\\`, string(q), `\`+string(q)).Replace(v) + string(q)
		}
		out = out[:it.from] + raw + out[it.to:]
	}
	if found != len(values) {
		return "", errors.New("die Datei hat sich inzwischen geändert, bitte die Seite neu laden")
	}
	after, err := Form(format, out)
	if err != nil || len(after) != len(items) {
		return "", errors.New("so wäre die Datei nicht mehr lesbar")
	}
	return out, nil
}

// boolLike writes a yes or no the way the file does.
func boolLike(old string, on bool) string {
	v := strconv.FormatBool(on)
	switch {
	case old == strings.ToUpper(old):
		return strings.ToUpper(v)
	case old[0] == 'T' || old[0] == 'F':
		return strings.ToUpper(v[:1]) + v[1:]
	}
	return v
}

func kindOf(v string) string {
	switch {
	case strings.EqualFold(v, "true"), strings.EqualFold(v, "false"):
		return KindBool
	case formNumber.MatchString(v):
		return KindNumber
	}
	return KindText
}

var (
	jsPlaceholder = regexp.MustCompile(`\$\{[^{}` + "`" + `]*\}`)
	rulers        = regexp.MustCompile(`[#=*_/-]{3,}`)
	spaces        = regexp.MustCompile(`\s+`)
)

// comment turns comments into one line.
func comment(parts ...string) string {
	var out []string
	for _, c := range parts {
		c = strings.TrimSpace(c)
		c = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c, "/**"), "/*"), "*/")
		for l := range strings.Lines(c) {
			l = strings.TrimSpace(rulers.ReplaceAllString(l, " "))
			l = strings.Trim(l, "/#* \t")
			if l != "" {
				out = append(out, l)
			}
		}
	}
	r := []rune(spaces.ReplaceAllString(strings.Join(out, " "), " "))
	if len(r) > 400 {
		return string(r[:400]) + " …"
	}
	return string(r)
}

// --- XML ---

func formXML(content string) ([]FormItem, error) {
	d := xml.NewDecoder(strings.NewReader(content))
	// Files in another encoding never get here, the caller reads only UTF-8.
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	type level struct {
		name  string
		start int  // of the content
		plain bool // no element inside so far
	}
	var stack []level
	var out []FormItem
	hint, last := "", -1 // last is the item that ended on this line
	for {
		before := int(d.InputOffset())
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("die Datei ist kein gültiges XML")
		}
		switch t := t.(type) {
		case xml.StartElement:
			if len(stack) > 0 {
				stack[len(stack)-1].plain = false
			}
			stack = append(stack, level{t.Name.Local, int(d.InputOffset()), true})
			last = -1
		case xml.EndElement:
			l := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			// An element without a closing tag of its own has no place for a value.
			if l.plain && len(stack) > 0 && strings.HasPrefix(content[before:], "</") && before >= l.start {
				raw := content[l.start:before]
				if !strings.ContainsAny(raw, "<\r\n") {
					var names []string
					for _, s := range stack[1:] {
						names = append(names, s.name)
					}
					v := unescapeXML(raw)
					out = append(out, FormItem{Section: strings.Join(names, " > "), Key: l.name, Value: v, Hint: hint, Kind: kindOf(v), from: l.start, to: before})
					last = len(out) - 1
				}
			} else {
				last = -1
			}
			hint = ""
		case xml.Comment:
			c := comment(string(t))
			if last >= 0 {
				if out[last].Hint == "" {
					out[last].Hint = c
				}
				continue
			}
			hint = strings.TrimSpace(hint + " " + c)
		case xml.CharData:
			if strings.Count(string(t), "\n") > 1 {
				hint = "" // the comment belongs to something else
			}
			if strings.Contains(string(t), "\n") {
				last = -1
			}
		}
	}
	return out, nil
}

func unescapeXML(s string) string {
	var v string
	if xml.Unmarshal([]byte("<a>"+s+"</a>"), &v) != nil {
		return s
	}
	return v
}

// --- PHP and JavaScript ---

type codeToken struct {
	kind     byte // 'i' name, 'n' number, 's' text, 'c' comment, or the character itself
	from, to int
}

type codeParser struct {
	s   string
	php bool
	all []codeToken
	out []FormItem
}

func (p *codeParser) text(t codeToken) string { return p.s[t.from:t.to] }

func isName(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func (p *codeParser) scan() error {
	s, i := p.s, 0
	if p.php {
		at := strings.Index(s, "<?php")
		if at < 0 {
			return errors.New("die Datei ist kein PHP")
		}
		i = at + 5
	}
	add := func(kind byte, to int) {
		p.all = append(p.all, codeToken{kind, i, to})
		i = to
	}
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case p.php && strings.HasPrefix(s[i:], "?>"):
			return nil
		case strings.HasPrefix(s[i:], "//") || p.php && c == '#':
			end := len(s)
			if n := strings.IndexByte(s[i:], '\n'); n >= 0 {
				end = i + n
			}
			add('c', end)
		case strings.HasPrefix(s[i:], "/*"):
			n := strings.Index(s[i+2:], "*/")
			if n < 0 {
				return errors.New("ein Kommentar hat kein Ende")
			}
			add('c', i+n+4)
		case c == '"' || c == '\'' || c == '`':
			j := i + 1
			for j < len(s) && s[j] != c {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) {
				return errors.New("ein Text hat kein Ende")
			}
			add('s', j+1)
		case c >= '0' && c <= '9':
			j := i
			for j < len(s) && (isName(s[j]) || s[j] == '.') {
				j++
			}
			add('n', j)
		case isName(c):
			j := i
			for j < len(s) && isName(s[j]) {
				j++
			}
			add('i', j)
		default:
			add(c, i+1)
		}
	}
	return nil
}

func (p *codeParser) sameLine(a, b codeToken) bool { return !strings.Contains(p.s[a.to:b.from], "\n") }

// at returns the kind of a token, 0 behind the end.
func (p *codeParser) at(i int) byte {
	if i < len(p.all) {
		return p.all[i].kind
	}
	return 0
}

func (p *codeParser) skipComments(i int) int {
	for p.at(i) == 'c' {
		i++
	}
	return i
}

// hintFor collects the comment right above token i.
func (p *codeParser) hintFor(i int) string {
	var parts []string
	below := p.all[i]
	for j := i - 1; j >= 0 && p.all[j].kind == 'c'; j-- {
		c := p.all[j]
		if strings.Count(p.s[c.to:below.from], "\n") > 1 {
			break
		}
		if j > 0 && p.all[j-1].kind != 'c' && p.sameLine(p.all[j-1], c) {
			break // it belongs to the line before
		}
		parts = append(parts, p.text(c))
		below = c
	}
	slices.Reverse(parts)
	return comment(parts...)
}

// value reads a single value at i. next is the token behind it, or -1.
func (p *codeParser) value(i int) (it FormItem, next int) {
	if i >= len(p.all) {
		return it, -1
	}
	t := p.all[i]
	it.from, it.to = t.from, t.to
	raw := p.text(t)
	switch {
	case t.kind == '-' && p.at(i+1) == 'n':
		it.to = p.all[i+1].to
		raw = p.s[it.from:it.to]
		i++
		fallthrough
	case t.kind == 'n':
		if !formNumber.MatchString(raw) {
			return it, -1
		}
		it.Value, it.Kind = raw, KindNumber
	case t.kind == 'i' && kindOf(raw) == KindBool:
		it.Value, it.Kind = raw, KindBool
	case t.kind == 's':
		it.quote, it.Kind = raw[0], KindText
		raw = raw[1 : len(raw)-1]
		if strings.ContainsAny(raw, "\r\n") {
			return it, -1
		}
		switch {
		case it.quote == '`':
			if strings.Contains(raw, `\`) || strings.Contains(jsPlaceholder.ReplaceAllString(raw, ""), "${") {
				return it, -1
			}
		case p.php && it.quote == '"' && strings.ContainsAny(raw, `$\{`):
			return it, -1 // names of variables inside
		default:
			// Only the backslash and the quote itself.
			rest := strings.NewReplacer(`\\`, "", `\`+string(it.quote), "").Replace(raw)
			if strings.Contains(rest, `\`) && !(p.php && it.quote == '\'') {
				return it, -1
			}
			raw = strings.NewReplacer(`\\`, `\`, `\`+string(it.quote), string(it.quote)).Replace(raw)
		}
		it.Value = raw
	default:
		return it, -1
	}
	return it, i + 1
}

func (p *codeParser) add(it FormItem, section []string, key, hint string) {
	it.Section, it.Key, it.Hint = strings.Join(section, " > "), key, hint
	p.out = append(p.out, it)
}

// trailing uses the comment behind a value on the same line.
func (p *codeParser) trailing(i int) {
	if i > 0 && p.at(i) == 'c' && p.sameLine(p.all[i-1], p.all[i]) {
		if last := &p.out[len(p.out)-1]; last.Hint == "" {
			last.Hint = comment(p.text(p.all[i]))
		}
	}
}

// skipTo goes over anything to the next comma or closing bracket.
func (p *codeParser) skipTo(i int) int {
	depth := 0
	for ; i < len(p.all); i++ {
		switch p.all[i].kind {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return i
			}
			depth--
		case ',':
			if depth == 0 {
				return i
			}
		}
	}
	return i
}

// keyText is the name of a key without quotes.
func (p *codeParser) keyText(i int) string { return strings.Trim(p.text(p.all[i]), `'"`) }

// objects reads all objects at the outer level of a JavaScript file.
func (p *codeParser) objects() {
	for i := 0; i < len(p.all); i++ {
		if p.all[i].kind != '{' {
			continue
		}
		name := []string(nil)
		j := i - 1
		for j >= 0 && p.all[j].kind == 'c' {
			j--
		}
		switch {
		case j < 0: // JSON
		case p.text(p.all[j]) == "default":
		case p.all[j].kind == '=' && j > 0 && p.all[j-1].kind == 'i':
			name = []string{p.text(p.all[j-1])}
		default:
			i = p.close(i)
			continue
		}
		i = p.object(i+1, name)
	}
}

// close returns the bracket that closes the one at i.
func (p *codeParser) close(i int) int {
	for i++; i < len(p.all); i++ {
		i = p.skipTo(i)
		if p.at(i) != ',' {
			return i
		}
	}
	return i
}

// object reads the pairs behind a {. It returns the place of the }.
func (p *codeParser) object(i int, path []string) int {
	for {
		i = p.skipComments(i)
		if k := p.at(i); k == 0 || k == '}' {
			return i
		}
		k := i
		if kind := p.all[k].kind; (kind != 'i' && kind != 's' && kind != 'n') || p.at(k+1) != ':' {
			i = p.skipTo(i)
		} else {
			i = p.element(p.skipComments(k+2), path, p.keyText(k), k)
		}
		if p.at(i) != ',' {
			return i
		}
		i++
	}
}

// element reads what stands behind a key.
func (p *codeParser) element(v int, path []string, key string, k int) int {
	inside := append(slices.Clone(path), key)
	switch p.at(v) {
	case '{':
		return p.skipTo(p.object(v+1, inside) + 1)
	case '[':
		i := v + 1
		for n := 1; ; n++ {
			i = p.skipComments(i)
			if p.at(i) == '{' {
				i = p.object(i+1, append(slices.Clone(path), key+" "+strconv.Itoa(n))) + 1
			}
			if i = p.skipTo(i); p.at(i) != ',' {
				break
			}
			i++
		}
		return p.skipTo(i + 1)
	}
	it, next := p.value(v)
	if next >= 0 {
		end := p.skipComments(next)
		if c := p.at(end); c == ',' || c == '}' {
			p.add(it, path, key, p.hintFor(k))
			if c == ',' {
				p.trailing(end + 1)
			}
			return end
		}
	}
	return p.skipTo(v)
}

// statements reads the assignments of a PHP file, but not those of functions.
func (p *codeParser) statements() {
	start := true // of a statement
	for i := 0; i < len(p.all); i++ {
		t := p.all[i]
		switch {
		case t.kind == 'c':
			continue
		case t.kind == 'i' && (p.text(t) == "function" || p.text(t) == "class"):
			for i < len(p.all) && p.all[i].kind != '{' && p.all[i].kind != ';' {
				i++
			}
			if p.at(i) == '{' {
				i = p.closeBlock(i)
			}
			start = true
			continue
		case start && t.kind == 'i' && t.to-t.from > 1 && p.s[t.from] == '$' && p.at(i+1) == '=':
			name := p.text(t)[1:]
			v := p.skipComments(i + 2)
			if p.at(v) == '[' || p.at(v) == 'i' && strings.EqualFold(p.text(p.all[v]), "array") && p.at(v+1) == '(' {
				if p.at(v) != '[' {
					v++
				}
				i = p.array(v+1, []string{name})
				start = false
				continue
			}
			if it, next := p.value(v); next >= 0 && p.at(next) == ';' {
				p.add(it, nil, name, p.hintFor(i))
				p.trailing(next + 1)
				i = next
				continue
			}
		}
		start = t.kind == ';' || t.kind == '{' || t.kind == '}'
	}
}

func (p *codeParser) closeBlock(i int) int {
	depth := 0
	for ; i < len(p.all); i++ {
		switch p.all[i].kind {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return i
}

// array reads key => value of a PHP array and returns its end.
func (p *codeParser) array(i int, path []string) int {
	for {
		i = p.skipComments(i)
		if k := p.at(i); k == 0 || k == ')' || k == ']' {
			return i
		}
		k := i
		if kind := p.all[k].kind; (kind == 's' || kind == 'n') && p.at(k+1) == '=' && p.at(k+2) == '>' {
			v := p.skipComments(k + 3)
			key := p.keyText(k)
			if p.at(v) == '[' || p.at(v) == 'i' && strings.EqualFold(p.text(p.all[v]), "array") && p.at(v+1) == '(' {
				if p.at(v) != '[' {
					v++
				}
				i = p.array(v+1, append(slices.Clone(path), key)) + 1
			} else if it, next := p.value(v); next >= 0 {
				if c := p.at(p.skipComments(next)); c == ',' || c == ')' || c == ']' {
					p.add(it, path, key, p.hintFor(k))
					i = p.skipComments(next)
					if c == ',' {
						p.trailing(i + 1)
					} else {
						p.trailing(next)
					}
				}
			}
		}
		if i = p.skipTo(i); p.at(i) != ',' {
			return i
		}
		i++
	}
}
