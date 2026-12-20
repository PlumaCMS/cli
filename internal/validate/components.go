package validate

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
)

// formElement is the only way a form is written in a body or hero (COMPONENT-SPEC.md).
var formElement = regexp.MustCompile(`<pluma-form name="([a-z][a-z0-9-]*)"></pluma-form>`)

// checkComponents checks that every placed component exists, once on its page.
func (c *checker) checkComponents() {
	forms := obj(obj(c.site, "components"), "form")
	for name := range forms {
		var seen []string
		for _, v := range list(obj(forms, name), "fields") {
			field, _ := v.(object)
			if slices.Contains(seen, str(field, "name")) {
				c.fail("site.json", "CMP-1", "/components/form/%s: the field name %q appears twice", name, str(field, "name"))
			}
			seen = append(seen, str(field, "name"))
		}
	}
	for _, e := range c.entries {
		var placed []string
		rels := []string{path.Join(e.dir, str(e.data, "source")), str(e.data, "hero")}
		if e.collection != "" {
			col := obj(obj(c.site, "collections"), e.collection)
			for _, key := range hookKeys {
				v, ok := e.data[key]
				if !ok {
					v = col[key]
				}
				rels = append(rels, fragments(v)...)
			}
		}
		for _, rel := range rels {
			if rel == "" {
				continue
			}
			raw, err := c.read(rel)
			if err != nil {
				continue // reported where the file is checked
			}
			if bytes.Count(raw, []byte("<pluma-form")) != len(formElement.FindAll(raw, -1)) {
				c.fail(rel, "CMP-1", `write a form exactly as <pluma-form name="..."></pluma-form>`)
			}
			for _, found := range formElement.FindAllSubmatch(raw, -1) {
				name := string(found[1])
				if e.url == notFoundEntry {
					c.fail(rel, "CMP-1", "a form posts to its page, and the 404 page has no URL")
				}
				if _, ok := forms[name]; !ok {
					c.fail(rel, "CMP-2", "site.json has no form named %q in components.form", name)
				}
				if slices.Contains(placed, name) {
					c.fail(rel, "CMP-2", "the form %q is placed twice on %s", name, e.url)
				}
				placed = append(placed, name)
			}
		}
	}
}

// Components lists the components a site configures.
func Components(dir string) []string {
	raw, err := os.ReadFile(filepath.Join(dir, "site.json"))
	var site struct{ Components map[string]any }
	if err != nil || json.Unmarshal(raw, &site) != nil {
		return nil
	}
	return slices.Sorted(maps.Keys(site.Components))
}
