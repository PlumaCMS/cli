package validate

import (
	"regexp"
	"strings"
)

var dated = regexp.MustCompile(`(?:^|/)(\d{4})/(\d{2})/[^/]+$`)

// checkOrganized warns about a dated article whose body is not in a folder for its year and month (ORG-1).
func (c *checker) checkOrganized(e entry) {
	published := str(e.data, "published")
	if e.collection == "" || published == "" || str(obj(obj(c.site, "collections"), e.collection), "layout") == "docs" {
		return
	}
	source := str(e.data, "source")
	m := dated.FindStringSubmatch(source)
	switch {
	case m == nil:
		c.add(Warning, e.file, 0, "ORG-1", "%s/source %q is not in a year and month folder; put it in content/%s/YYYY/MM/ (pluma create post does)", e.at, source, e.collection)
	case !strings.HasPrefix(published, m[1]+"-"+m[2]):
		c.add(Warning, e.file, 0, "ORG-1", "%s/source is in %s/%s but the article was published %s", e.at, m[1], m[2], published)
	}
}
