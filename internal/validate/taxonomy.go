package validate

import (
	"slices"
	"strings"
)

func uses(col object, taxonomy string) bool {
	return slices.Contains(list(col, "taxonomies"), any(taxonomy))
}

func hasTerm(e entry, taxonomy, term string) bool {
	return slices.Contains(list(obj(e.data, "terms"), taxonomy), any(term))
}

// termLabel reads a term written as a label, or as a label with a description.
func termLabel(declared object, term string) string {
	if described := obj(declared, term); described != nil {
		return str(described, "label")
	}
	return str(declared, term)
}

// defineTerms claims the URL of every term page, and notes which ones exist.
func (c *checker) defineTerms() {
	collections, taxonomies := obj(c.site, "collections"), obj(c.site, "taxonomies")
	for _, id := range keys(collections) {
		col := obj(collections, id)
		for _, name := range keys(taxonomies) {
			if !uses(col, name) {
				continue
			}
			declared := obj(obj(taxonomies, name), "terms")
			for _, term := range keys(declared) {
				url := strings.TrimRight(str(col, "path"), "/") + "/" + name + "/" + term + "/"
				if !c.define(url, "term "+name+"/"+term, "site.json", termLabel(declared, term)) {
					continue
				}
				exists, latest := false, ""
				for _, e := range c.entries {
					if e.collection != id || c.hidden[norm(e.url)] || !hasTerm(e, name, term) {
						continue
					}
					date := str(e.data, "modified")
					if date == "" {
						date = str(e.data, "published")
					}
					exists, latest = true, max(latest, date)
				}
				if exists {
					c.termURLs = append(c.termURLs, URL{url, latest})
				} else {
					c.hidden[norm(url)] = true
				}
			}
		}
	}
}

// checkTaxonomies applies TAXONOMY-SPEC.md.
func (c *checker) checkTaxonomies() {
	collections, taxonomies := obj(c.site, "collections"), obj(c.site, "taxonomies")
	for _, name := range keys(taxonomies) {
		if name == "page" {
			c.fail("site.json", "COL-8", "taxonomy page: the id page is reserved for page numbers")
		}
		declared := obj(obj(taxonomies, name), "terms")
		var seen []string
		for _, term := range keys(declared) {
			label := termLabel(declared, term)
			if slices.ContainsFunc(seen, func(s string) bool { return strings.EqualFold(s, label) }) {
				c.fail("site.json", "TAX-1", "taxonomy %s has the label %q twice", name, label)
			}
			seen = append(seen, label)
		}
	}
	for _, id := range keys(collections) {
		col := obj(collections, id)
		for _, v := range list(col, "taxonomies") {
			name, _ := v.(string)
			if _, ok := taxonomies[name]; !ok {
				c.fail("site.json", "TAX-2", "collection %s uses the taxonomy %q, which is not defined", id, name)
			}
			if name == str(col, "redirectQuery") {
				c.fail("site.json", "TAX-8", "collection %s: redirectQuery cannot be the taxonomy name %q", id, name)
			}
		}
	}
	for _, e := range c.entries {
		used := obj(e.data, "terms")
		if len(used) > 0 && e.collection == "" {
			c.fail(e.file, "TAX-4", "%s: pages cannot have terms", e.at)
			continue
		}
		for _, name := range keys(used) {
			if !uses(obj(collections, e.collection), name) {
				c.fail(e.file, "TAX-3", "%s/terms: collection %s does not use the taxonomy %q", e.at, e.collection, name)
				continue
			}
			declared := obj(obj(taxonomies, name), "terms")
			for _, v := range list(used, name) {
				term, _ := v.(string)
				if _, ok := declared[term]; !ok {
					c.fail(e.file, "TAX-3", "%s/terms: %s %q is not declared in site.json, which holds each term's label once; declare it with: pluma create term %q --taxonomy %s", e.at, name, term, labelFor(term), name)
				}
			}
		}
	}
}

// labelFor guesses a label that gives back the slug.
func labelFor(slug string) string {
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w != "" {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
