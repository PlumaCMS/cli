package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tokens "golang.org/x/net/html"

	"github.com/DevShedLabs/lwcms-cli/internal/jsonfile"
)

const inlineSheet = "/assets/css/inline.css"

var (
	styleValue = regexp.MustCompile(`(?i)\s+style\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	classAttr  = regexp.MustCompile(`(?i)(\sclass\s*=\s*)(?:"([^"]*)"|'([^']*)')`)
	tagName    = regexp.MustCompile(`^<[A-Za-z][A-Za-z0-9-]*`)
	cssURL     = regexp.MustCompile(`(?i)url\(\s*['"]?([^'")]*)`)
)

// inlineRules collects one class for each distinct style attribute.
type inlineRules struct {
	values []string
}

// rule returns the declarations as they work from the stylesheet, or false when
// they cannot be moved there.
func (r *inlineRules) rule(value string) (string, bool) {
	value = strings.TrimRight(strings.TrimSpace(html.UnescapeString(value)), "; ")
	if value == "" || strings.ContainsAny(value, "{}<") || strings.Contains(value, "/*") ||
		strings.Count(value, `"`)%2 != 0 || strings.Count(value, "'")%2 != 0 {
		return "", false
	}
	movable := true
	value = cssURL.ReplaceAllStringFunc(value, func(found string) string {
		ref := cssURL.FindStringSubmatch(found)[1]
		// The stylesheet is in /assets/css/, and a site may be served from a folder.
		for _, prefix := range []string{"/assets/", "../assets/", "assets/"} {
			if rest, ok := strings.CutPrefix(ref, prefix); ok {
				return strings.Replace(found, ref, "../"+rest, 1)
			}
		}
		movable = movable && (strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "data:"))
		return found
	})
	return value, movable
}

// apply replaces the style attributes of a fragment with classes.
func (r *inlineRules) apply(src []byte) []byte {
	var out bytes.Buffer
	z := tokens.NewTokenizer(bytes.NewReader(src))
	for {
		kind := z.Next()
		raw := slices.Clone(z.Raw())
		if kind == tokens.ErrorToken {
			out.Write(raw)
			if errors.Is(z.Err(), io.EOF) {
				return out.Bytes()
			}
			return src
		}
		if kind == tokens.StartTagToken || kind == tokens.SelfClosingTagToken {
			raw = r.tag(raw)
		}
		out.Write(raw)
	}
}

func (r *inlineRules) tag(raw []byte) []byte {
	found := styleValue.FindSubmatch(raw)
	if found == nil {
		return raw
	}
	value, ok := r.rule(string(found[1]) + string(found[2]))
	if !ok {
		return raw
	}
	i := slices.Index(r.values, value)
	if i < 0 {
		i = len(r.values)
		r.values = append(r.values, value)
	}
	name := fmt.Sprintf("inline-%d", i+1)
	raw = bytes.Replace(raw, found[0], nil, 1)
	if c := classAttr.FindSubmatch(raw); c != nil {
		classes := strings.TrimSpace(string(c[2])+string(c[3])) + " " + name
		return bytes.Replace(raw, c[0], []byte(string(c[1])+`"`+strings.TrimSpace(classes)+`"`), 1)
	}
	start := tagName.Find(raw)
	return slices.Concat(start, []byte(` class="`+name+`"`), raw[len(start):])
}

// css ranks each rule above class selectors, as the attribute did, while a script
// can still override it.
func (r *inlineRules) css() []byte {
	var out bytes.Buffer
	out.WriteString("/* Style attributes of the old pages. The security policy does not allow them in the markup. */\n")
	for i, value := range r.values {
		fmt.Fprintf(&out, ".inline-%d:not(#_) { %s; }\n", i+1, value)
	}
	return out.Bytes()
}

// styleAttributes moves the style attributes of all content into one stylesheet.
func (m *siteMigration) styleAttributes() error {
	rules := &inlineRules{}
	err := filepath.WalkDir(filepath.Join(m.work, "content"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".html" {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if changed := rules.apply(data); !bytes.Equal(changed, data) {
			return os.WriteFile(p, changed, 0o644)
		}
		return nil
	})
	if err != nil || len(rules.values) == 0 {
		return err
	}
	if err := m.save("public"+inlineSheet, rules.css()); err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(m.work, "site.json"))
	if err != nil {
		return err
	}
	config, err := jsonfile.Parse(raw)
	if err != nil {
		return err
	}
	var styles []string
	if err := json.Unmarshal(config.Values["styles"], &styles); err != nil {
		return err
	}
	// Before the owner's own file, which stays last.
	at := slices.IndexFunc(styles, func(s string) bool { return strings.HasSuffix(s, "/custom.css") })
	if at < 0 {
		at = len(styles)
	}
	if err := config.Put("styles", slices.Insert(styles, at, inlineSheet)); err != nil {
		return err
	}
	data, err := config.Format(raw)
	if err != nil {
		return err
	}
	m.report.note("style attributes were moved into %s, because the security policy blocks them in the markup", inlineSheet)
	return m.save("site.json", data)
}
