// Package scaffold creates LW CMS sites, pages and articles.
package scaffold

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/DevShedLabs/lwcli/internal/spec"
	"github.com/DevShedLabs/lwcli/internal/validate"
)

// starter holds the spec's example assets, copied in by `make schemas`.
//
//go:embed all:starter
var starter embed.FS

var segment = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SiteOptions describes a new site.
type SiteOptions struct {
	Name, Description, URL, Language, Author, Timezone string
}

type link struct {
	Href string `json:"href"`
}

type person struct {
	Name string `json:"name"`
}

type collection struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Index string `json:"index"`
}

type entry struct {
	Title       string `json:"title"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
	Published   string `json:"published,omitempty"`
	Draft       bool   `json:"draft,omitempty"`
}

type newFile struct {
	rel  string
	data []byte
}

// Site creates a site in dir, which must be missing or empty. It returns the
// files written.
func Site(dir string, o SiteOptions) ([]string, error) {
	if strings.TrimSpace(o.Name) == "" || strings.TrimSpace(o.Description) == "" {
		return nil, errors.New("a site needs a name and a description")
	}
	if o.URL == "" {
		o.URL = "http://localhost:8000/"
	}
	if !regexp.MustCompile(`^https?://[^?#\s]+$`).MatchString(o.URL) {
		return nil, fmt.Errorf("url %q must start with http:// or https:// and have no query", o.URL)
	}
	o.URL = strings.TrimRight(o.URL, "/") + "/"
	if o.Language == "" {
		o.Language = "en-US"
	}
	if !regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`).MatchString(o.Language) {
		return nil, fmt.Errorf("language %q is not a language tag such as en-US", o.Language)
	}
	if o.Timezone == "" {
		o.Timezone = "UTC"
	}
	if _, err := validate.Location(o.Timezone); err != nil {
		return nil, err
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s is not empty", dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	site := newObject()
	fields := []struct {
		key   string
		value any
	}{
		{"specVersion", spec.Version},
		{"name", o.Name},
		{"description", o.Description},
		{"url", o.URL},
		{"language", o.Language},
		{"timezone", o.Timezone},
		{"author", person{o.Author}},
		{"icons", []map[string]string{{"src": "/assets/favicon.svg"}}},
		{"styles", []string{"/assets/theme/tokens.css", "/assets/theme/theme.css"}},
		{"navigation", []link{{"/"}, {"/blog/"}}},
		{"collections", map[string]collection{"blog": {"/blog/", "Blog", "content/blog/index.json"}}},
		{"pages", map[string]entry{"/": {Title: "Home", Source: "content/pages/home.html"}}},
	}
	for _, f := range fields {
		if f.key == "author" && o.Author == "" {
			continue
		}
		if err := site.put(f.key, f.value); err != nil {
			return nil, err
		}
	}
	config, err := site.format(nil)
	if err != nil {
		return nil, err
	}
	files := []newFile{
		{"site.json", config},
		{"content/pages/home.html", []byte("<p>" + html.EscapeString(o.Description) + "</p>\n")},
		{"content/blog/index.json", []byte("{}\n")},
	}
	err = fs.WalkDir(starter, "starter", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := starter.ReadFile(p)
		files = append(files, newFile{path.Join("public/assets", strings.TrimPrefix(p, "starter/")), data})
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var written []string
	for _, f := range files {
		if err := create(root, f); err != nil {
			return written, err
		}
		written = append(written, f.rel)
	}
	return written, nil
}

// PageOptions describes a new page.
type PageOptions struct {
	URL, Title, Description string
	Nav, Draft              bool
}

// Page adds a page to the site in dir.
func Page(dir string, o PageOptions) ([]string, error) {
	if strings.TrimSpace(o.Title) == "" {
		return nil, errors.New("a page needs a title")
	}
	trimmed := strings.Trim(o.URL, "/")
	if trimmed == "" {
		return nil, errors.New("give the page a URL path such as /about/")
	}
	for _, s := range strings.Split(trimmed, "/") {
		if !segment.MatchString(s) {
			return nil, fmt.Errorf("URL part %q must be lower-case words joined by hyphens", s)
		}
	}
	url := "/" + trimmed + "/"

	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	if err := s.free(url); err != nil {
		return nil, err
	}
	pages, err := s.site.child("pages")
	if err != nil {
		return nil, err
	}
	source := "content/pages/" + trimmed + ".html"
	if err := pages.put(url, entry{Title: o.Title, Source: source, Description: o.Description, Draft: o.Draft}); err != nil {
		return nil, err
	}
	if err := s.site.put("pages", pages); err != nil {
		return nil, err
	}
	if o.Nav {
		var nav []json.RawMessage
		if raw, ok := s.site.values["navigation"]; ok {
			if err := json.Unmarshal(raw, &nav); err != nil {
				return nil, fmt.Errorf("navigation: %w", err)
			}
		}
		item, err := marshal(link{url})
		if err != nil {
			return nil, err
		}
		if err := s.site.put("navigation", append(nav, item)); err != nil {
			return nil, err
		}
	}
	return s.add(newFile{source, []byte("<p>Write this page here.</p>\n")}, "site.json", s.site, s.raw)
}

// PostOptions describes a new article.
type PostOptions struct {
	Title, Slug, Collection string
	Draft                   bool
	Date                    time.Time
}

// Post adds an article to a collection of the site in dir.
func Post(dir string, o PostOptions) ([]string, error) {
	if strings.TrimSpace(o.Title) == "" {
		return nil, errors.New("a post needs a title")
	}
	if o.Slug == "" {
		o.Slug = Slug(o.Title)
	}
	if !segment.MatchString(o.Slug) {
		return nil, fmt.Errorf("slug %q must be lower-case words joined by hyphens; set one with --slug", o.Slug)
	}
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	col, ok := s.collections[o.Collection]
	if !ok {
		return nil, fmt.Errorf("site.json has no collection %q", o.Collection)
	}
	if !filepath.IsLocal(filepath.FromSlash(col.Index)) {
		return nil, fmt.Errorf("collection %s: index must be inside the site", o.Collection)
	}
	if err := s.free(strings.TrimRight(col.Path, "/") + "/" + o.Slug); err != nil {
		return nil, err
	}
	raw, err := s.root.ReadFile(col.Index)
	if err != nil {
		return nil, err
	}
	index, err := parseObject(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", col.Index, err)
	}
	if o.Date.IsZero() {
		var name string
		if raw, ok := s.site.values["timezone"]; ok {
			if err := json.Unmarshal(raw, &name); err != nil {
				return nil, fmt.Errorf("timezone: %w", err)
			}
		}
		loc, err := validate.Location(name)
		if err != nil {
			return nil, err
		}
		o.Date = time.Now().In(loc)
	}
	source := o.Date.Format("2006/01/") + o.Slug + ".html"
	if err := index.put(o.Slug, entry{Title: o.Title, Source: source, Published: o.Date.Format("2006-01-02"), Draft: o.Draft}); err != nil {
		return nil, err
	}
	body := newFile{path.Join(path.Dir(col.Index), source), []byte("<p>Write this post here.</p>\n")}
	return s.add(body, col.Index, index, raw)
}

// Slug turns a title into a URL slug. Characters outside a-z and 0-9 separate words.
func Slug(title string) string {
	title = strings.NewReplacer("'", "", "’", "").Replace(strings.ToLower(title))
	return strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(title, "-"), "-")
}

type existing struct {
	root        *os.Root
	raw         []byte
	site        *object
	collections map[string]collection
}

func open(dir string) (*existing, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &existing{root: root}
	if s.raw, err = root.ReadFile("site.json"); err == nil {
		s.site, err = parseObject(s.raw)
	}
	if err == nil {
		if raw, ok := s.site.values["collections"]; ok {
			err = json.Unmarshal(raw, &s.collections)
		}
	}
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("site.json: %w", err)
	}
	return s, nil
}

// free fails if the URL is already defined by a page, collection or article.
func (s *existing) free(url string) error {
	want := strings.TrimRight(url, "/")
	taken := func(u string) bool { return strings.TrimRight(u, "/") == want }
	pages, err := s.site.child("pages")
	if err != nil {
		return err
	}
	for _, u := range pages.keys {
		if taken(u) {
			return fmt.Errorf("%s is already a page", url)
		}
	}
	for id, c := range s.collections {
		if taken(c.Path) {
			return fmt.Errorf("%s is already the %s collection", url, id)
		}
		raw, err := s.root.ReadFile(c.Index)
		if err != nil {
			return fmt.Errorf("collection %s: %w", id, err)
		}
		index, err := parseObject(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Index, err)
		}
		for _, slug := range index.keys {
			if taken(strings.TrimRight(c.Path, "/") + "/" + slug) {
				return fmt.Errorf("%s is already an article in %s", url, id)
			}
		}
	}
	return nil
}

// add writes a new body and then lists it, so one is never left without the other.
func (s *existing) add(body newFile, listing string, o *object, previous []byte) ([]string, error) {
	data, err := o.format(previous)
	if err != nil {
		return nil, err
	}
	if err := create(s.root, body); err != nil {
		return nil, err
	}
	temp := listing + ".tmp"
	err = create(s.root, newFile{temp, data})
	if err == nil {
		if err = s.root.Rename(temp, listing); err != nil {
			s.root.Remove(temp)
		}
	}
	if err != nil {
		s.root.Remove(body.rel)
		return nil, err
	}
	return []string{body.rel, listing}, nil
}

// create writes a file that must not exist yet.
func create(root *os.Root, f newFile) error {
	if err := root.MkdirAll(path.Dir(f.rel), 0o755); err != nil {
		return err
	}
	h, err := root.OpenFile(f.rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", f.rel)
	}
	if err != nil {
		return err
	}
	_, err = h.Write(f.data)
	return errors.Join(err, h.Close())
}
