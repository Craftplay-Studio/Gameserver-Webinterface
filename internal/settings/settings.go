// Package settings reads and writes single values in the configuration files of
// game servers, and leaves the rest of the file as it is.
package settings

import (
	"encoding/xml"
	"errors"
	"html"
	"regexp"
	"strings"
)

// File formats.
const (
	Cfg   = "cfg"   // Source engine: key "value"
	Ini   = "ini"   // key=value, optionally below a [Section]
	XML   = "xml"   // <property name="key" value="value"/>
	SQM   = "sqm"   // Arma and DayZ: key = "value";
	Tuple = "tuple" // Palworld: OptionSettings=(Key="value",Other=1)
)

func pattern(format, key string) *regexp.Regexp {
	k := regexp.QuoteMeta(key)
	switch format {
	case Cfg:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]+)("[^"\r\n]*"|[^ \t\r\n"]+)`)
	case Ini:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*=)([^\r\n]*)`)
	case XML:
		return regexp.MustCompile(`(<property[ \t]+name="` + k + `"[ \t]+value=")([^"]*)`)
	case SQM:
		return regexp.MustCompile(`(?m)^([ \t]*` + k + `[ \t]*=[ \t]*)("[^"\r\n]*"|[^;\r\n]*)`)
	case Tuple:
		return regexp.MustCompile(`([(,]` + k + `=)("[^"]*"|\([^()]*\)|[^,()]*)`)
	}
	return nil
}

// Get returns the value of key, and whether the file has it.
func Get(format, content, key string) (string, bool) {
	re := pattern(format, key)
	if re == nil {
		return "", false
	}
	if format == XML { // ignore commented out properties
		content = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(content, "")
	}
	m := re.FindStringSubmatch(content)
	if m == nil {
		return "", false
	}
	v := strings.TrimSpace(m[2])
	if format == XML {
		return html.UnescapeString(v), true
	}
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		v = v[1 : len(v)-1]
	}
	return v, true
}

var number = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// Set writes value and returns the new content.
func Set(format, content, section, key, value string) (string, error) {
	if len(value) > 500 || strings.ContainsAny(value, "\r\n\x00\"") {
		return "", errors.New("der Wert darf keine Anführungszeichen oder Zeilenumbrüche enthalten und höchstens 500 Zeichen haben")
	}
	re := pattern(format, key)
	if re == nil {
		return "", errors.New("unbekanntes Format")
	}
	encoded := value
	switch format {
	case Cfg:
		encoded = `"` + value + `"`
	case SQM:
		if !number.MatchString(value) {
			encoded = `"` + value + `"`
		}
	case XML:
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(value))
		encoded = b.String()
	}
	loc := re.FindStringSubmatchIndex(content)
	if format == XML { // skip matches inside comments
		comments := regexp.MustCompile(`(?s)<!--.*?-->`).FindAllStringIndex(content, -1)
		loc = nil
	next:
		for _, m := range re.FindAllStringSubmatchIndex(content, -1) {
			for _, c := range comments {
				if m[0] >= c[0] && m[0] < c[1] {
					continue next
				}
			}
			loc = m
			break
		}
	}
	if format == Tuple && loc != nil && strings.HasPrefix(content[loc[4]:loc[5]], `"`) {
		encoded = `"` + value + `"`
	} else if format == Tuple && strings.ContainsAny(value, ",()") {
		return "", errors.New("Komma und Klammern sind hier nicht möglich")
	}
	if loc != nil {
		return content[:loc[4]] + encoded + content[loc[5]:], nil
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
		header := "[" + section + "]"
		if at := strings.Index(content, header+"\n"); at >= 0 {
			at += len(header) + 1
			return content[:at] + line + content[at:], nil
		}
		return content + header + "\n" + line, nil
	case XML:
		if at := strings.LastIndex(content, "</ServerSettings>"); at >= 0 {
			return content[:at] + `	<property name="` + key + `" value="` + encoded + `"/>` + "\n" + content[at:], nil
		}
	}
	return "", errors.New(key + " fehlt in der Datei, bitte im Config-Editor ergänzen")
}
