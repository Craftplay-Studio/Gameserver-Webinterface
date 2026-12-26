package slave

import (
	"errors"
	"regexp"
	"strings"
)

var placeholder = regexp.MustCompile(`\{([A-Z]+)\}`)

// SplitCommand splits a start command into arguments. Quotes group words.
// There is no shell: ;, |, &, $ and backslashes have no special meaning.
func SplitCommand(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("im Startbefehl fehlt ein schließendes Anführungszeichen")
	}
	if started {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, errors.New("der Startbefehl ist leer")
	}
	return args, nil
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
