package validate

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

func (c *checker) checkHTML(rel string, raw []byte, use string) {
	issues, refs := checkBody(raw, use)
	// Only a page served over https has mixed content (OUT-4). An http site loads what it likes. Without an address, assume https.
	secure := c.address == "" || strings.HasPrefix(c.address, "https://")
	for _, i := range issues {
		if i.rule == "OUT-4" && !secure {
			continue
		}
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

// How a fragment is used decides its rules.
const (
	heroUse    = "a hero"
	widgetUse  = "a widget"
	brandUse   = "the header brand"
	extraUse   = "the header extra"
	articleUse = "an article fragment"
	bodyUse    = "a body"
	siteUse    = "a site hook"
)

// fragment checks a hero, widget, header or article fragment file. Unlike a body it may be used more than once.
func (c *checker) fragment(file, at, rel, use string) {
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
		if use != heroUse && use != articleUse && bytes.Contains(raw, []byte("<pluma-form")) {
			c.fail(rel, "CMP-1", "a form goes in a page body, hero or article fragment, not in %s", use)
		}
		c.checkHTML(rel, raw, use)
		if use == brandUse || use == extraUse {
			c.checkHeaderHTML(rel, raw, use == brandUse)
		}
	}
}

// checkHeaderHTML applies LAY-7 and LAY-8.
func (c *checker) checkHeaderHTML(rel string, raw []byte, brand bool) {
	z := html.NewTokenizer(bytes.NewReader(raw))
	for line := 1; ; {
		tt := z.Next()
		if tt == html.ErrorToken {
			return
		}
		at := line
		line += bytes.Count(z.Raw(), []byte("\n"))
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, _ := z.TagName()
		switch tag := string(name); tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
			c.add(Error, rel, at, "LAY-7", "the header cannot contain headings")
		case "a", "button", "input", "select", "textarea":
			if brand {
				c.add(Error, rel, at, "LAY-8", "<%s> cannot be used in the brand, which is already a link", tag)
			}
		}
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
	inherited, set := c.site["formats"]
	if v, own := obj(obj(c.site, "collections"), e.collection)["formats"]; own {
		inherited, set = v, true
	}
	if v, own := e.data["formats"]; own && set && sameSet(v, inherited) {
		c.fail(e.file, "SOT-3", "%s/formats repeats what it inherits; remove it", e.at)
	}
	for _, key := range siteHookKeys {
		if v, ok := e.data[key]; ok {
			if shared, set := c.site[key]; set && slices.Equal(fragments(v), fragments(shared)) {
				c.fail(e.file, "SOT-3", "%s/%s repeats the site's %s; remove it", e.at, key, key)
			}
			for _, rel := range fragments(v) {
				c.fragment(e.file, e.at+"/"+key, rel, siteUse)
			}
		}
	}
	if e.collection != "" {
		for _, f := range []string{"banner", "sidebar"} {
			if _, ok := e.data[f]; ok {
				c.fail(e.file, "LAY-5", "%s: articles cannot set %s", e.at, f)
			}
		}
		if hero := str(e.data, "hero"); hero != "" {
			if hero == str(obj(obj(c.site, "collections"), e.collection), "articleHero") {
				c.fail(e.file, "SOT-3", "%s/hero repeats the collection's articleHero; remove it", e.at)
			}
			c.fragment(e.file, e.at+"/hero", hero, heroUse)
		}
		col := obj(obj(c.site, "collections"), e.collection)
		for _, key := range hookKeys {
			if v, ok := e.data[key]; ok {
				if shared, set := col[key]; set && slices.Equal(fragments(v), fragments(shared)) {
					c.fail(e.file, "SOT-3", "%s/%s repeats the collection's %s; remove it", e.at, key, key)
				}
				c.articleFragments(e.file, e.at+"/"+key, v)
			}
		}
		return
	}
	for _, key := range hookKeys {
		if _, ok := e.data[key]; ok {
			c.fail(e.file, "LAY-21", "%s: only articles have %s", e.at, key)
		}
	}
	c.sidebar(e.file, e.at+"/sidebar", str(e.data, "sidebar"))
	if hero := str(e.data, "hero"); hero != "" {
		if _, ok := e.data["banner"]; ok {
			c.fail(e.file, "HERO-3", "%s: a page has a hero or a banner, not both", e.at)
		}
		c.fragment(e.file, e.at+"/hero", hero, heroUse)
	}
}

// hookKeys name the fragments shown at the start and end of articles (LAY-19).
var hookKeys = []string{"beforeArticle", "afterArticle"}

// siteHookKeys name the hooks around every page (LAY-22).
var siteHookKeys = []string{"beforeNavBar", "afterNavBar", "startMainContent", "endMainContent", "startFooter", "endFooter"}

// sameSet reports whether two lists hold the same strings, in any order.
func sameSet(a, b any) bool {
	x, y := fragments(a), fragments(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// fragments reads one fragment path, or a list of them.
func fragments(v any) []string {
	items, ok := v.([]any)
	if !ok {
		items = []any{v}
	}
	var found []string
	for _, item := range items {
		if s, ok := item.(string); ok && s != "" {
			found = append(found, s)
		}
	}
	return found
}

func (c *checker) articleFragments(file, at string, v any) {
	for _, rel := range fragments(v) {
		c.fragment(file, at, rel, articleUse)
	}
}

// settings lists what each widget type takes besides type and title: true if required.
var settings = map[string]map[string]bool{
	"html":   {"source": true},
	"recent": {"collection": true, "count": false, "dateFormat": false},
	"terms":  {"collection": true, "taxonomy": true, "showCounts": false},
}

func (c *checker) checkWidgets() {
	for _, key := range siteHookKeys {
		for _, rel := range fragments(c.site[key]) {
			c.fragment("site.json", "/"+key, rel, siteUse)
		}
	}
	if source := str(obj(c.site, "footerOptions"), "extra"); source != "" {
		c.fragment("site.json", "/footerOptions/extra", source, widgetUse)
	}
	for key, use := range map[string]string{"brand": brandUse, "extra": extraUse} {
		if source := str(obj(c.site, "header"), key); source != "" {
			c.fragment("site.json", "/header/"+key, source, use)
		}
	}
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		col := obj(collections, id)
		if v, own := col["formats"]; own {
			if shared, set := c.site["formats"]; set && sameSet(v, shared) {
				c.fail("site.json", "SOT-3", "/collections/%s/formats repeats the site's formats; remove it", id)
			}
		}
		if hero := str(col, "articleHero"); hero != "" {
			c.fragment("site.json", "/collections/"+id+"/articleHero", hero, heroUse)
		}
		for _, key := range hookKeys {
			if v, ok := col[key]; ok {
				c.articleFragments("site.json", "/collections/"+id+"/"+key, v)
			}
		}
		for i, v := range list(col, "areas") {
			placement, _ := v.(object)
			c.sidebar("site.json", fmt.Sprintf("/collections/%s/areas/%d/area", id, i), str(placement, "area"))
			if str(col, "layout") == "docs" && str(placement, "position") == "below" {
				c.fail("site.json", "WID-6", "collection %s: a docs collection shows its areas beside the content", id)
			}
		}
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
					c.fail("site.json", "WID-4", "%s: a %s widget does not take %s", at, kind, k)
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
				c.fragment("site.json", at+"/source", source, widgetUse)
			}
		}
	}
}
