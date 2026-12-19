package validate

import (
	"fmt"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // time zones work on machines without a zone database
)

// Location resolves site.timezone. An empty name means UTC.
func Location(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	if name == "Local" {
		return nil, fmt.Errorf("%q is not an IANA time zone", name)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%q is not an IANA time zone", name)
	}
	return loc, nil
}

// URL is a public address of a site, relative to site.url.
type URL struct {
	Path     string
	Modified string // YYYY-MM-DD, empty if unknown
}

// Listing is what a valid site publishes on a given day.
type Listing struct {
	SiteURL string
	URLs    []URL // indexable public URLs, sorted by path
}

// Public validates the site and lists the URLs that belong in a sitemap. The
// listing is nil when the site has errors.
func Public(dir string, now time.Time) (*Listing, []Finding, error) {
	c, err := inspect(dir, now)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range c.findings {
		if f.Severity == Error {
			return nil, c.findings, nil
		}
	}
	site := strings.TrimRight(str(c.site, "url"), "/")
	l := &Listing{SiteURL: site + "/"}
	latest := map[string]string{} // collection index file -> latest article date
	for _, e := range c.entries {
		if e.url == notFoundEntry || c.hidden[norm(e.url)] {
			continue
		}
		date := str(e.data, "modified")
		if date == "" {
			date = str(e.data, "published")
		}
		if e.file != "site.json" && date > latest[e.file] {
			latest[e.file] = date
		}
		index, set := e.data["index"].(bool)
		canonical := str(e.data, "canonical")
		if (set && !index) || (canonical != "" && canonical != site+e.url) {
			continue
		}
		l.URLs = append(l.URLs, URL{e.url, date})
	}
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		col := obj(collections, id)
		l.URLs = append(l.URLs, URL{str(col, "path"), latest[str(col, "index")]})
	}
	l.URLs = append(l.URLs, c.termURLs...)
	sort.Slice(l.URLs, func(i, j int) bool { return l.URLs[i].Path < l.URLs[j].Path })
	return l, c.findings, nil
}
