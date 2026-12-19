package theme

import (
	"regexp"
	"strings"
)

var comments = regexp.MustCompile(`(?s)/\*.*?\*/`)

type rule struct{ prelude, body string }

// rules splits a style sheet into its top-level rules.
func rules(css string) []rule {
	css = comments.ReplaceAllString(css, "")
	var found []rule
	depth, start, open := 0, 0, 0
	var quote byte
	for i := 0; i < len(css); i++ {
		switch c := css[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			if depth == 0 {
				open = i
			}
			depth++
		case c == '}' && depth > 0:
			depth--
			if depth == 0 {
				found = append(found, rule{strings.Join(strings.Fields(css[start:open]), " "), css[open+1 : i]})
				start = i + 1
			}
		}
	}
	return found
}

// selectors lists what a sheet styles, including inside at-rules such as @media.
func selectors(css, within string, into map[string]bool) {
	for _, r := range rules(css) {
		if strings.HasPrefix(r.prelude, "@") {
			selectors(r.body, within+r.prelude+" ", into)
			continue
		}
		into[within+r.prelude] = true
	}
}

// topUp appends the rules of want whose selectors have nothing in have.
func topUp(have []byte, want string) ([]byte, int) {
	present := map[string]bool{}
	selectors(string(have), "", present)
	var add strings.Builder
	count := 0
	for _, r := range rules(want) {
		if !strings.HasPrefix(r.prelude, "@") {
			if !present[r.prelude] {
				add.WriteString(r.prelude + " {" + r.body + "}\n")
				count++
			}
			continue
		}
		var inner strings.Builder
		for _, in := range rules(r.body) {
			if !present[r.prelude+" "+in.prelude] {
				inner.WriteString(in.prelude + " {" + in.body + "}\n")
				count++
			}
		}
		if inner.Len() > 0 {
			add.WriteString(r.prelude + " {\n" + inner.String() + "}\n")
		}
	}
	if count == 0 {
		return have, 0
	}
	out := strings.TrimRight(string(have), "\n") + "\n\n/* Added by pluma theme update. */\n" + add.String()
	return []byte(out), count
}
