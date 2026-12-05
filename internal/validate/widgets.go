package validate

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func (c *checker) checkHTML(rel string, raw []byte, hero bool) {
	issues, refs := checkBody(raw, hero)
	for _, i := range issues {
		severity := Error
		if i.warning {
			severity = Warning
		}
		c.add(severity, rel, i.line, i.rule, "%s", i.message)
	}
	for _, r := range refs {
		c.checkRef(rel, r.line, "", r.url, r.embedded)
	}
}

// fragment checks a hero or widget file. Unlike a body it may be used more than once.
func (c *checker) fragment(file, at, rel string, hero bool) {
	use := "a widget"
	if hero {
		use = "a hero"
	}
	if !filepath.IsLocal(filepath.FromSlash(rel)) || !strings.HasPrefix(rel, "content/") {
		return // reported by the schema
	}
	if prev, ok := c.sources[rel]; ok {
		if prev != use {
			c.fail(file, "content", "%s: %s is already used as %s", at, rel, prev)
		}
		return
	}
	c.sources[rel] = use
	raw, err := c.read(rel)
	switch {
	case errors.Is(err, errOutside):
		c.fail(file, "FS-1", "%s %v", at, err)
	case err != nil:
		c.fail(file, "SOT-5", "%s: %s: %v", at, rel, cause(err))
	default:
		c.checkHTML(rel, raw, hero)
	}
}

// sidebar checks a reference to a widget area.
func (c *checker) sidebar(file, at, name string) {
	switch _, ok := obj(c.site, "widgets")[name]; {
	case name == "":
	case name == "footer":
		c.fail(file, "WID-2", "%s: the footer cannot be used as a sidebar", at)
	case !ok:
		c.fail(file, "SOT-5", "%s names the widget area %q, which is not defined", at, name)
	}
}

// checkHeader checks the parts of LAYOUT-SPEC.md that belong to one entry.
func (c *checker) checkHeader(e entry) {
	if e.collection != "" {
		for _, f := range []string{"hero", "banner", "sidebar"} {
			if _, ok := e.data[f]; ok {
				c.fail(e.file, "LAY-5", "%s: articles cannot set %s", e.at, f)
			}
		}
		return
	}
	c.sidebar(e.file, e.at+"/sidebar", str(e.data, "sidebar"))
	if hero := str(e.data, "hero"); hero != "" {
		if _, ok := e.data["banner"]; ok {
			c.fail(e.file, "HERO-3", "%s: a page has a hero or a banner, not both", e.at)
		}
		c.fragment(e.file, e.at+"/hero", hero, true)
	}
}

// settings lists what each widget type takes besides type and title: true if required.
var settings = map[string]map[string]bool{
	"html":   {"source": true},
	"recent": {"collection": true, "count": false},
	"terms":  {"collection": true, "taxonomy": true},
}

func (c *checker) checkWidgets() {
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		c.sidebar("site.json", "/collections/"+id+"/sidebar", str(obj(collections, id), "sidebar"))
	}
	areas := obj(c.site, "widgets")
	for _, area := range keys(areas) {
		for i, v := range list(areas, area) {
			w, _ := v.(object)
			at := fmt.Sprintf("/widgets/%s/%d", area, i)
			kind := str(w, "type")
			want, known := settings[kind]
			if !known {
				continue // reported by the schema
			}
			for _, k := range keys(w) {
				if _, ok := want[k]; !ok && k != "type" && k != "title" {
					c.fail("site.json", "WID-4", "%s: a %s widget has no %s", at, kind, k)
				}
			}
			for k, required := range want {
				if _, ok := w[k]; !ok && required {
					c.fail("site.json", "WID-4", "%s: a %s widget needs %s", at, kind, k)
				}
			}
			if name := str(w, "collection"); name != "" {
				col, ok := collections[name].(object)
				switch t := str(w, "taxonomy"); {
				case !ok:
					c.fail("site.json", "SOT-5", "%s names the collection %q, which is not defined", at, name)
				case t != "" && !slices.Contains(list(col, "taxonomies"), any(t)):
					c.fail("site.json", "SOT-5", "%s: collection %s does not use the taxonomy %q", at, name, t)
				}
			}
			if source := str(w, "source"); source != "" {
				c.fragment("site.json", at+"/source", source, false)
			}
		}
	}
}
