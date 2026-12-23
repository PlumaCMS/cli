// Package scaffold creates Pluma CMS sites, pages and articles.
package scaffold

import (
	"bytes"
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
	"slices"
	"strings"
	"time"

	"github.com/PlumaCMS/cli/internal/jsonfile"
	"github.com/PlumaCMS/cli/internal/spec"
	"github.com/PlumaCMS/cli/internal/terms"
	"github.com/PlumaCMS/cli/internal/validate"
)

// starter holds the spec's example assets, copied in by `make schemas`.
//
//go:embed all:starter
var starter embed.FS

// StarterFile returns a file of the base theme, such as "theme/menu.js".
func StarterFile(name string) ([]byte, error) {
	return starter.ReadFile("starter/" + name)
}

var segment = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// SiteOptions describes a new site.
type SiteOptions struct {
	Name, Description, URL, Language, Author, Timezone string
	// Engine names the engine the site is deployed with ("php"), or is empty for
	// content only. It adds the language's package manifest and entry point (DST-2).
	Engine string
}

type link struct {
	Href string `json:"href"`
}

type person struct {
	Name string `json:"name"`
}

type collection struct {
	Path       string   `json:"path"`
	Title      string   `json:"title"`
	Index      string   `json:"index"`
	Taxonomies []string `json:"taxonomies,omitempty"`
	Layout     string   `json:"layout,omitempty"`
}

type taxonomy struct {
	Title string            `json:"title"`
	Terms map[string]string `json:"terms"`
}

type entry struct {
	Title       string  `json:"title"`
	Subtitle    string  `json:"subtitle,omitempty"`
	Source      string  `json:"source"`
	Hero        string  `json:"hero,omitempty"`
	Order       *int    `json:"order,omitempty"`
	Description string  `json:"description,omitempty"`
	Summary     string  `json:"summary,omitempty"`
	Author      *person `json:"author,omitempty"`
	Published   string  `json:"published,omitempty"`
	Draft       bool    `json:"draft,omitempty"`

	Terms map[string][]string `json:"terms,omitempty"`
}

type newFile struct {
	rel  string
	data []byte
}

// ignored keeps secrets (SEC-4) and leftovers out of version control.
const ignored = "# Secrets stay out of the repository.\n.env\n.env.*\n!.env.example\n\n# Installed dependencies are not committed; the lock file is.\n/vendor/\n/node_modules/\n\n*.tmp\n.DS_Store\n"

const example = "# Copy to .env and fill in. Never commit .env.\n# The address of the site, with a trailing slash. Required. Every machine has its own:\n# http://localhost:8000/ while writing, the public address on the server.\nPLUMA_SITE_URL=http://localhost:8000/\n\n# Mail, for forms. smtp or server.\n# PLUMA_MAIL_PROVIDER=smtp\n# PLUMA_MAIL_FROM=\"Site Name <website@example.com>\"\n# PLUMA_MAIL_HOST=smtp.example.com\n# PLUMA_MAIL_PORT=587\n# PLUMA_MAIL_SECURE=tls\n# PLUMA_MAIL_USER=\n# PLUMA_MAIL_PASSWORD=\n"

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
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		// A fresh repository and Finder's metadata are not site content.
		if e.Name() != ".git" && e.Name() != ".DS_Store" {
			return nil, fmt.Errorf("%s is not empty: it holds %s", dir, e.Name())
		}
	}

	site := jsonfile.New()
	fields := []struct {
		key   string
		value any
	}{
		{"specVersion", spec.Version},
		{"name", o.Name},
		{"description", o.Description},
		{"language", o.Language},
		{"timezone", o.Timezone},
		{"author", person{o.Author}},
		{"icons", []map[string]string{{"src": "/assets/favicon.svg"}}},
		{"styles", []string{"/assets/theme/tokens.css", "/assets/theme/theme.css", "/assets/theme/custom.css"}},
		{"scripts", []string{"/assets/theme/scheme.js", "/assets/theme/menu.js", "/assets/js/custom.js"}},
		{"colorScheme", map[string]any{"toggle": true}},
		{"footerOptions", map[string]any{"scrollTop": true}},
		{"navigation", []link{{"/"}, {"/blog/"}}},
		{"taxonomies", map[string]taxonomy{"category": {"Categories", map[string]string{}}, "tag": {"Tags", map[string]string{}}}},
		{"collections", map[string]collection{"blog": {"/blog/", "Blog", "content/blog/index.json", []string{"category", "tag"}, ""}}},
		{"pages", map[string]entry{"/": {Title: "Home", Source: "content/pages/home.html", Hero: "content/heroes/home.html"}}},
	}
	for _, f := range fields {
		if f.key == "author" && o.Author == "" {
			continue
		}
		if err := site.Put(f.key, f.value); err != nil {
			return nil, err
		}
	}
	config, err := site.Format(nil)
	if err != nil {
		return nil, err
	}
	files := []newFile{
		{"site.json", config},
		{"content/pages/home.html", []byte("<section class=\"section\">\n  <div class=\"container\">\n    <h2>About</h2>\n    <p>" + html.EscapeString(o.Description) + "</p>\n  </div>\n</section>\n")},
		{"content/heroes/home.html", []byte("<div class=\"container\">\n  <h1>Welcome</h1>\n  <p class=\"lead\">Write your hero here.</p>\n</div>\n")},
		{"content/blog/index.json", []byte("{}\n")},
		{".gitignore", []byte(ignored)},
		{".env.example", []byte(example)},
		{".env", []byte("PLUMA_SITE_URL=" + o.URL + "\n")},
	}
	if o.Engine != "" {
		extra, err := engineFiles(o)
		if err != nil {
			return nil, err
		}
		files = append(files, extra...)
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
	pages, err := s.site.Child("pages")
	if err != nil {
		return nil, err
	}
	source := "content/pages/" + trimmed + ".html"
	if err := pages.Put(url, entry{Title: o.Title, Source: source, Description: o.Description, Draft: o.Draft}); err != nil {
		return nil, err
	}
	if err := s.site.Put("pages", pages); err != nil {
		return nil, err
	}
	if o.Nav {
		if err := s.addNav(url); err != nil {
			return nil, err
		}
	}
	return s.add(newFile{source, []byte("<p>Write this page here.</p>\n")}, "site.json", s.site, s.raw)
}

// Term names a taxonomy term, by slug or label.
type Term struct {
	Taxonomy, Value string
}

// PostOptions describes a new article.
type PostOptions struct {
	Title, Slug, Collection string
	Author                  string // omitted when it is the site's
	Subtitle, Summary       string
	Draft                   bool
	Date                    time.Time
	Terms                   []Term
	NewTerms                bool // declare terms that site.json lacks
	Order                   *int // docs only; the end of the list if nil
}

// Post adds an article to a collection of the site in dir.
func Post(dir string, o PostOptions) ([]string, error) {
	if strings.TrimSpace(o.Title) == "" {
		return nil, errors.New("a post needs a title")
	}
	if o.Slug == "" {
		o.Slug = terms.Slug(o.Title)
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
	index, err := jsonfile.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", col.Index, err)
	}
	if o.Date.IsZero() {
		var name string
		if raw, ok := s.site.Values["timezone"]; ok {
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
	docs := col.Layout == "docs"
	if !docs && o.Order != nil {
		return nil, fmt.Errorf("collection %s is not a docs collection; it has no order", o.Collection)
	}
	source := o.Date.Format("2006/01/") + o.Slug + ".html"
	if docs {
		source = o.Slug + ".html"
	}
	used := map[string][]string{}
	declared := false
	for _, t := range o.Terms {
		if !slices.Contains(col.Taxonomies, t.Taxonomy) {
			return nil, fmt.Errorf("collection %s does not use the taxonomy %q", o.Collection, t.Taxonomy)
		}
		slug, _, added, err := terms.Use(s.site, t.Taxonomy, t.Value, o.NewTerms)
		if err != nil {
			return nil, err
		}
		declared = declared || added
		if !slices.Contains(used[t.Taxonomy], slug) {
			used[t.Taxonomy] = append(used[t.Taxonomy], slug)
		}
	}
	item := entry{Title: o.Title, Subtitle: o.Subtitle, Summary: o.Summary, Source: source, Published: o.Date.Format("2006-01-02"), Draft: o.Draft, Terms: used}
	if docs {
		item.Published = ""
		if item.Order = o.Order; item.Order == nil {
			next, err := nextOrder(index)
			if err != nil {
				return nil, err
			}
			item.Order = &next
		}
	}
	if o.Author != "" {
		var site person
		if raw, ok := s.site.Values["author"]; ok {
			if err := json.Unmarshal(raw, &site); err != nil {
				return nil, fmt.Errorf("author: %w", err)
			}
		}
		if o.Author != site.Name {
			item.Author = &person{o.Author}
		}
	}
	if err := index.Put(o.Slug, item); err != nil {
		return nil, err
	}
	body := newFile{path.Join(path.Dir(col.Index), source), []byte("<p>Write this post here.</p>\n")}
	if _, err := s.root.Lstat(body.rel); !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s already exists", body.rel)
	}
	// Terms are declared first: an unused term is harmless, an undeclared one is not.
	if declared {
		data, err := s.site.Format(s.raw)
		if err != nil {
			return nil, err
		}
		if err := s.rewrite("site.json", data); err != nil {
			return nil, err
		}
	}
	files, err := s.add(body, col.Index, index, raw)
	if err == nil && declared {
		files = append(files, "site.json")
	}
	return files, err
}

// nextOrder leaves gaps, so an article can be placed between two others.
func nextOrder(index *jsonfile.Object) (int, error) {
	last := 0
	for _, slug := range index.Keys {
		var e struct {
			Order int `json:"order"`
		}
		if err := json.Unmarshal(index.Values[slug], &e); err != nil {
			return 0, fmt.Errorf("%s: %w", slug, err)
		}
		last = max(last, e.Order)
	}
	return last + 10, nil
}

type existing struct {
	root        *os.Root
	raw         []byte
	site        *jsonfile.Object
	collections map[string]collection
}

func open(dir string) (*existing, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	s := &existing{root: root}
	if s.raw, err = root.ReadFile("site.json"); err == nil {
		s.site, err = jsonfile.Parse(s.raw)
	}
	if err == nil {
		if raw, ok := s.site.Values["collections"]; ok {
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
	pages, err := s.site.Child("pages")
	if err != nil {
		return err
	}
	for _, u := range pages.Keys {
		if taken(u) {
			return fmt.Errorf("%s is already a page", url)
		}
	}
	taxonomies, err := s.site.Child("taxonomies")
	if err != nil {
		return err
	}
	for id, c := range s.collections {
		for _, name := range c.Taxonomies {
			t, err := taxonomies.Child(name)
			if err != nil {
				return err
			}
			declared, err := t.Child("terms")
			if err != nil {
				return err
			}
			for _, term := range declared.Keys {
				if taken(strings.TrimRight(c.Path, "/") + "/" + name + "/" + term) {
					return fmt.Errorf("%s is a term page of the %s collection", url, id)
				}
			}
		}
		if taken(c.Path) {
			return fmt.Errorf("%s is already the %s collection", url, id)
		}
		raw, err := s.root.ReadFile(c.Index)
		if err != nil {
			return fmt.Errorf("collection %s: %w", id, err)
		}
		index, err := jsonfile.Parse(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Index, err)
		}
		for _, slug := range index.Keys {
			if taken(strings.TrimRight(c.Path, "/") + "/" + slug) {
				return fmt.Errorf("%s is already an article in %s", url, id)
			}
		}
	}
	return nil
}

// add writes a new body and then lists it, so one is never left without the other.
func (s *existing) add(body newFile, listing string, o *jsonfile.Object, previous []byte) ([]string, error) {
	data, err := o.Format(previous)
	if err != nil {
		return nil, err
	}
	if err := create(s.root, body); err != nil {
		return nil, err
	}
	if err := s.rewrite(listing, data); err != nil {
		s.root.Remove(body.rel)
		return nil, err
	}
	return []string{body.rel, listing}, nil
}

// rewrite replaces an existing file in one step.
func (s *existing) rewrite(name string, data []byte) error {
	temp := name + ".tmp"
	if err := create(s.root, newFile{temp, data}); err != nil {
		return err
	}
	if err := s.root.Rename(temp, name); err != nil {
		s.root.Remove(temp)
		return err
	}
	return nil
}

// create writes a file that must not exist yet.
func create(root *os.Root, f newFile) error {
	if err := root.MkdirAll(path.Dir(f.rel), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if f.rel == ".env" {
		mode = 0o600
	}
	h, err := root.OpenFile(f.rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists", f.rel)
	}
	if err != nil {
		return err
	}
	_, err = h.Write(f.data)
	return errors.Join(err, h.Close())
}

// engines holds the files that deploy a site with an engine and that no package supplies:
// the Apache rules that send every URL that is not a file to the entry point. A test keeps
// the PHP copy equal to the engine's own template.
//
//go:embed all:engines
var engines embed.FS

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// generated marks files pluma link wrote, which may be replaced.
const generated = "Generated by Pluma CMS"

// oldGenerated is the marker from before the rename, still recognized.
const oldGenerated = "Generated by LWCMS"

// planEngine checks what adding an engine would write, and writes nothing.
func (s *existing) planEngine(lang string) ([]newFile, error) {
	var name string
	if raw, ok := s.site.Values["name"]; ok {
		if err := json.Unmarshal(raw, &name); err != nil {
			return nil, fmt.Errorf("name: %w", err)
		}
	}
	files, err := engineFiles(SiteOptions{Name: name, Engine: lang})
	if err != nil {
		return nil, err
	}
	if _, err := s.root.Lstat("composer.json"); !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the site already has a composer.json; run composer install, or add plumacms/engine-php to it")
	}
	// Check everything before writing anything.
	var write []newFile
	for _, f := range files {
		old, err := s.root.ReadFile(f.rel)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return nil, err
		case bytes.Equal(old, f.data):
			continue
		case !bytes.Contains(old, []byte(generated)) && !bytes.Contains(old, []byte(oldGenerated)):
			return nil, fmt.Errorf("%s exists and pluma did not write it; nothing was changed", f.rel)
		}
		write = append(write, f)
	}

	return write, nil
}

// Engine makes an existing site deployable with an engine's package: the manifest, an
// entry point and the access rules. It replaces files pluma link wrote, and no others.
func Engine(dir, lang string) ([]string, error) {
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	write, err := s.planEngine(lang)
	if err != nil {
		return nil, err
	}
	var written []string
	for _, f := range write {
		if _, err := s.root.Lstat(f.rel); err == nil {
			err = s.rewrite(f.rel, f.data)
		} else {
			err = create(s.root, f)
		}
		if err != nil {
			return written, err
		}
		written = append(written, f.rel)
	}
	// Installed packages and secrets stay out of the repository.
	old, err := s.root.ReadFile(".gitignore")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return written, err
	}
	lines := strings.Split(strings.ReplaceAll(string(old), "\r\n", "\n"), "\n")
	added := ""
	for _, line := range []string{".env", "/vendor/"} {
		if !slices.Contains(lines, line) {
			added += line + "\n"
		}
	}
	if added == "" {
		return written, nil
	}
	if len(old) > 0 && !bytes.HasSuffix(old, []byte("\n")) {
		added = "\n" + added
	}
	data := append(old, added...)
	if old == nil {
		err = create(s.root, newFile{".gitignore", data})
	} else {
		err = s.rewrite(".gitignore", data)
	}
	return append(written, ".gitignore"), err
}

// engineFiles are the files that deploy a site with an engine: the package manifest
// naming it, and an entry point that loads it through the package manager.
func engineFiles(o SiteOptions) ([]newFile, error) {
	if o.Engine != "php" {
		return nil, fmt.Errorf("there is no site template for the engine %q yet; only php", o.Engine)
	}
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(o.Name), "-"), "-")
	if slug == "" {
		slug = "site"
	}
	composer := fmt.Sprintf(`{
  "name": "pluma-site/%s",
  "description": %q,
  "type": "project",
  "license": "proprietary",
  "require": {
    "php": "^8.3",
    "plumacms/engine-php": "^0.3"
  },
  "config": {
    "optimize-autoloader": true,
    "sort-packages": true
  }
}
`, slug, o.Name)
	index := "<?php\n\ndeclare(strict_types=1);\n\nrequire_once dirname(__DIR__) . '/vendor/autoload.php';\n\nPlumaCMS\\Engine\\Entry::run(dirname(__DIR__));\n"
	rules, err := engines.ReadFile("engines/php/htaccess")
	if err != nil {
		return nil, err
	}
	// Keeps .env, site.json and vendor/ unreachable when the web root is above public/.
	deny, err := engines.ReadFile("engines/php/root.htaccess")
	if err != nil {
		return nil, err
	}

	return []newFile{{"composer.json", []byte(composer)}, {"public/index.php", []byte(index)}, {"public/.htaccess", rules}, {".htaccess", deny}}, nil
}
