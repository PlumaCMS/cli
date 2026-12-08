package validate

import (
	"path"
	"strings"
)

// checkLayouts applies COLLECTION-SPEC.md.
func (c *checker) checkLayouts() {
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		col := obj(collections, id)
		docs := str(col, "layout") == "docs"
		if group := str(col, "groupBy"); group != "" && (!docs || !uses(col, group)) {
			c.fail("site.json", "COL-3", "collection %s: groupBy needs the docs layout and a taxonomy the collection uses", id)
		}
		topics := str(col, "listing") == "topics"
		if _, set := col["listing"]; set && !docs {
			c.fail("site.json", "COL-9", "collection %s: listing is for the docs layout", id)
		} else if topics && str(col, "groupBy") == "" {
			c.fail("site.json", "COL-9", "collection %s: a topics listing needs groupBy", id)
		}
		if _, set := col["perTopic"]; set && !topics {
			c.fail("site.json", "COL-9", "collection %s: perTopic is only for a topics listing", id)
		}
		if _, set := col["pageSize"]; set && docs {
			c.fail("site.json", "COL-7", "collection %s: a docs collection is not paginated; remove pageSize", id)
		}
	}
	for _, e := range c.entries {
		if path.Base(strings.TrimRight(e.url, "/")) == "page" {
			c.fail(e.file, "COL-8", "%s: the slug page is reserved for page numbers", e.at)
		}
		col := obj(collections, e.collection)
		docs := str(col, "layout") == "docs"
		_, ordered := e.data["order"]
		switch {
		case docs && !ordered:
			c.fail(e.file, "COL-1", "%s: a docs article needs order", e.at)
		case !docs && ordered:
			c.fail(e.file, "COL-2", "%s: only docs articles have order", e.at)
		}
		if group := str(col, "groupBy"); group != "" && len(list(obj(e.data, "terms"), group)) > 1 {
			c.fail(e.file, "COL-4", "%s: only one %s is allowed, because it groups the sidebar", e.at, group)
		}
	}
}
