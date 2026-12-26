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

// Arg returns the value following flag, for example the "16" of "-maxplayers 16".
func Arg(cmd, flag string) (string, bool) {
	t, err := tokens(cmd)
	if err != nil {
		return "", false
	}
	for i := 1; i+1 < len(t); i++ {
		if t[i].value == flag {
			return t[i+1].value, true
		}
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
	for i := 1; i < len(t); i++ {
		if t[i].value != flag {
			continue
		}
		if i+1 < len(t) {
			return cmd[:t[i+1].start] + quoted + cmd[t[i+1].end:], nil
		}
		return cmd + " " + quoted, nil
	}
	return strings.TrimRight(cmd, " \r\n") + " " + flag + " " + quoted, nil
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
