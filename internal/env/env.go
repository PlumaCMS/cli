// Package env reads .env files as defined by ENV-SPEC.md.
package env

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Error locates a bad line. It never quotes it, because the line may hold a secret.
type Error struct {
	Line   int
	Reason string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Reason) }

var name = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

// Parse returns the settings in data. It never changes the process environment.
func Parse(data []byte) (map[string]string, error) {
	values := map[string]string{}
	text := strings.TrimPrefix(string(data), "\ufeff")
	for i, line := range strings.Split(text, "\n") {
		fail := func(reason string) (map[string]string, error) { return nil, &Error{i + 1, reason} }
		if !utf8.ValidString(line) {
			return fail("not UTF-8")
		}
		line = strings.Trim(line, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		key = strings.TrimRight(key, " \t")
		if !ok || !name.MatchString(key) {
			return fail("expected NAME=value, with a name of capital letters, digits and underscores")
		}
		if _, dup := values[key]; dup {
			return fail("the name appears twice")
		}
		value, reason := parseValue(strings.TrimLeft(raw, " \t"))
		if reason != "" {
			return fail(reason)
		}
		values[key] = value
	}
	return values, nil
}

var comment = regexp.MustCompile(`[ \t]#`)

func parseValue(raw string) (value, reason string) {
	if raw == "" || raw[0] != '"' && raw[0] != '\'' {
		if comment.MatchString(raw) {
			return "", "quote a value that contains a # after a space"
		}
		return raw, ""
	}
	quote := raw[0]
	var b strings.Builder
	for i := 1; i < len(raw); i++ {
		switch {
		case raw[i] == quote:
			rest := raw[i+1:]
			if t := strings.TrimLeft(rest, " \t"); t != "" && (t == rest || t[0] != '#') {
				return "", "only a comment may follow a closing quote"
			}
			return b.String(), ""
		case raw[i] == '\\' && quote == '"':
			i++
			if i == len(raw) {
				return "", "unfinished escape"
			}
			c, ok := map[byte]byte{'\\': '\\', '"': '"', 'n': '\n', 't': '\t'}[raw[i]]
			if !ok {
				return "", "unknown escape"
			}
			b.WriteByte(c)
		default:
			b.WriteByte(raw[i])
		}
	}
	return "", "missing closing quote"
}

// SiteURL returns PLUMA_SITE_URL: from the environment, which wins as ENV-8 says, else from the
// .env in dir, else "". It reads only this one value: the rest of the file is secrets, and not
// this tool's to see.
func SiteURL(dir string) string {
	if v := os.Getenv("PLUMA_SITE_URL"); v != "" {
		return v
	}
	data, err := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil {
		return ""
	}
	values, err := Parse(data)
	if err != nil {
		return ""
	}
	return values["PLUMA_SITE_URL"]
}
