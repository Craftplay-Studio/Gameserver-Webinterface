// Package cmdline reads and edits start commands.
package cmdline

import (
	"errors"
	"regexp"
	"strings"
)

var placeholder = regexp.MustCompile(`\{([A-Z]+)\}`)

type token struct {
	value      string
	start, end int // byte range in the command, including quotes
}

func tokens(s string) ([]token, error) {
	var out []token
	var cur strings.Builder
	var quote rune
	start := -1
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			if start < 0 {
				start = i
			}
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if start >= 0 {
				out = append(out, token{cur.String(), start, i})
				cur.Reset()
				start = -1
			}
		default:
			cur.WriteRune(r)
			if start < 0 {
				start = i
			}
		}
	}
	if quote != 0 {
		return nil, errors.New("im Startbefehl fehlt ein schließendes Anführungszeichen")
	}
	if start >= 0 {
		out = append(out, token{cur.String(), start, len(s)})
	}
	return out, nil
}

// Split splits a start command into arguments. Quotes group words. There is no
// shell: ;, |, &, $ and backslashes have no special meaning.
func Split(s string) ([]string, error) {
	t, err := tokens(s)
	if err != nil {
		return nil, err
	}
	if len(t) == 0 {
		return nil, errors.New("der Startbefehl ist leer")
	}
	args := make([]string, len(t))
	for i := range t {
		args[i] = t[i].value
	}
	return args, nil
}

// find returns the index of the first token after flag, or -1. A flag may have
// two words, for example "-modifier combat".
func find(t []token, flag string) int {
	words := strings.Fields(flag)
next:
	for i := 1; i+len(words) <= len(t); i++ {
		for k, w := range words {
			if t[i+k].value != w {
				continue next
			}
		}
		return i + len(words)
	}
	return -1
}

// Arg returns the value following flag, for example the "16" of "-maxplayers 16".
func Arg(cmd, flag string) (string, bool) {
	t, err := tokens(cmd)
	if err != nil {
		return "", false
	}
	if i := find(t, flag); i > 0 && i < len(t) {
		return t[i].value, true
	}
	return "", false
}

// SetArg sets the value following flag and appends the pair if it is missing.
// The value must pass CheckValue.
func SetArg(cmd, flag, value string) (string, error) {
	if err := CheckValue(value); err != nil {
		return "", err
	}
	t, err := tokens(cmd)
	if err != nil {
		return "", err
	}
	quoted := value
	if value == "" || strings.ContainsAny(value, " \t'") {
		quoted = `"` + value + `"`
	}
	switch i := find(t, flag); {
	case i > 0 && i < len(t):
		return cmd[:t[i].start] + quoted + cmd[t[i].end:], nil
	case i > 0:
		return strings.TrimRight(cmd, " \r\n") + " " + quoted, nil
	}
	return strings.TrimRight(cmd, " \r\n") + " " + flag + " " + quoted, nil
}

// RemoveArg removes flag and its value.
func RemoveArg(cmd, flag string) string {
	t, _ := tokens(cmd)
	i := find(t, flag)
	if i < 0 || i >= len(t) {
		return cmd
	}
	first := t[i-len(strings.Fields(flag))]
	return strings.TrimRight(cmd[:first.start], " ") + cmd[t[i].end:]
}

// CheckValue refuses setting values that could become more than a value: game
// servers read arguments starting with + or - as further commands.
func CheckValue(v string) error {
	if len(v) > 200 || strings.ContainsAny(v, "\"{}\r\n\x00") || strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		return errors.New("der Wert darf höchstens 200 Zeichen haben, nicht mit + oder - beginnen und keine Anführungszeichen oder geschweiften Klammern enthalten")
	}
	return nil
}

// Expand replaces {NAME} placeholders. It runs after splitting, so a value with
// spaces or quotes stays inside its argument.
func Expand(s string, vars map[string]string) (string, error) {
	var missing string
	out := placeholder.ReplaceAllStringFunc(s, func(m string) string {
		v, ok := vars[m[1:len(m)-1]]
		if !ok {
			missing = m
		}
		return v
	})
	if missing != "" {
		return "", errors.New("unbekannter Platzhalter " + missing)
	}
	return out, nil
}

// Prefix returns the rest of the argument that starts with prefix, for example
// the "x" of -name=x.
func Prefix(cmd, prefix string) (string, bool) {
	t, err := tokens(cmd)
	if err != nil {
		return "", false
	}
	for _, a := range t[min(1, len(t)):] {
		if strings.HasPrefix(a.value, prefix) {
			return a.value[len(prefix):], true
		}
	}
	return "", false
}

// SetPrefix sets the rest of the argument that starts with prefix. An empty
// value removes the argument.
func SetPrefix(cmd, prefix, value string) (string, error) {
	if err := CheckValue(value); err != nil {
		return "", err
	}
	t, err := tokens(cmd)
	if err != nil {
		return "", err
	}
	quoted := prefix + value
	if strings.ContainsAny(quoted, " \t'") {
		quoted = `"` + quoted + `"`
	}
	for _, a := range t[min(1, len(t)):] {
		if !strings.HasPrefix(a.value, prefix) {
			continue
		}
		if value == "" {
			return strings.TrimRight(cmd[:a.start], " ") + cmd[a.end:], nil
		}
		return cmd[:a.start] + quoted + cmd[a.end:], nil
	}
	if value == "" {
		return cmd, nil
	}
	return strings.TrimRight(cmd, " \r\n") + " " + quoted, nil
}

// HasFlag reports whether an argument is there.
func HasFlag(cmd, flag string) bool {
	t, _ := tokens(cmd)
	for _, a := range t[min(1, len(t)):] {
		if a.value == flag {
			return true
		}
	}
	return false
}

// SetFlag adds or removes an argument without a value.
func SetFlag(cmd, flag string, on bool) string {
	if on == HasFlag(cmd, flag) {
		return cmd
	}
	if on {
		return strings.TrimRight(cmd, " \r\n") + " " + flag
	}
	t, _ := tokens(cmd)
	for i := len(t) - 1; i > 0; i-- {
		if t[i].value == flag {
			cmd = strings.TrimRight(cmd[:t[i].start], " ") + cmd[t[i].end:]
		}
	}
	return cmd
}

var mapName = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,120}$`)

// Map returns the map of an Unreal server: the text before the first ? of the
// first argument that has one.
func Map(cmd string) (string, bool) {
	t, _ := tokens(cmd)
	for _, a := range t[min(1, len(t)):] {
		if m, _, ok := strings.Cut(a.value, "?"); ok {
			return m, true
		}
	}
	return "", false
}

// SetMap replaces the map.
func SetMap(cmd, name string) (string, error) {
	if !mapName.MatchString(name) || strings.HasPrefix(name, "-") {
		return "", errors.New("der Kartenname enthält unzulässige Zeichen")
	}
	t, err := tokens(cmd)
	if err != nil {
		return "", err
	}
	for _, a := range t[min(1, len(t)):] {
		_, rest, ok := strings.Cut(a.value, "?")
		if !ok {
			continue
		}
		return cmd[:a.start] + `"` + name + "?" + rest + `"` + cmd[a.end:], nil
	}
	return "", errors.New("im Startbefehl steht keine Karte")
}
