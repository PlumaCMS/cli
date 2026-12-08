package migrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	activeClass = regexp.MustCompile(`\.active([^A-Za-z0-9_-]|$)`)
	blankLines  = regexp.MustCompile(`\n\s*\n`)
)

// currentSelectors adds, next to each menu selector for the old "active" class, one for
// the mark the engine puts on the current link. The old selector stays: tabs and other
// parts of a page may use the same classes.
func currentSelectors(linkClasses []string) func(string) string {
	link := `a`
	for _, class := range linkClasses {
		link += `|\.` + regexp.QuoteMeta(class)
	}
	// The class sits on the link itself, either named by its class or as an a in a menu.
	onLink := regexp.MustCompile(`(?:^|[\s>])(?:` + link + `)(?:[.:][A-Za-z0-9_-]+)*\.active(?:[^A-Za-z0-9_-]|$)`)
	inMenu := regexp.MustCompile(`(?:^|[\s>])(?:nav|header)\b|\.[A-Za-z0-9_-]*(?:nav|menu)[A-Za-z0-9_-]*`)
	return func(list string) string {
		parts := strings.Split(list, ",")
		var added []string
		for _, part := range parts {
			if onLink.MatchString(part) && inMenu.MatchString(part) {
				part = blankLines.ReplaceAllString(strings.TrimRight(part, " \t\r\n"), "\n")
				added = append(added, activeClass.ReplaceAllString(part, `[aria-current="page"]${1}`))
			}
		}
		if added == nil {
			return list
		}
		trimmed := strings.TrimRight(list, " \t\r\n")
		return trimmed + "," + strings.Join(added, ",") + list[len(trimmed):]
	}
}

// currentLinks keeps the old look of the current menu link.
func (m *siteMigration) currentLinks() error {
	raw, err := os.ReadFile(filepath.Join(m.work, "site.json"))
	if err != nil {
		return err
	}
	var config struct {
		Header struct{ LinkClass string }
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return err
	}
	rewrite := currentSelectors(strings.Fields(config.Header.LinkClass))
	found := false
	for _, style := range append([]string{m.headSheet}, m.styles...) {
		if !strings.HasPrefix(style, "/") {
			continue
		}
		file := filepath.Join(m.work, "public", filepath.FromSlash(style))
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if changed := selectors(data, rewrite); !bytes.Equal(changed, data) {
			found = true
			if err := os.WriteFile(file, changed, 0o644); err != nil {
				return err
			}
		}
	}
	if !found {
		return nil
	}
	m.report.note("the old styles marked the current menu link with the class active; those rules now also match aria-current, which the engine sets")
	// The old look replaces the starter's bold.
	layout := filepath.Join(m.work, "public", "assets", "theme", "layout.css")
	data, err := os.ReadFile(layout)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(layout, bytes.Replace(data, []byte(currentBold), nil, 1), 0o644)
}
