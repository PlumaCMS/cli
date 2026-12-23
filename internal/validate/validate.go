// Package validate checks a Pluma CMS site against the specification.
package validate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"

	"github.com/PlumaCMS/cli/internal/env"
	"github.com/PlumaCMS/cli/internal/spec"
)

const (
	Error   = "error"
	Warning = "warning"
)

// Finding is one problem found in a site.
type Finding struct {
	Severity string `json:"severity"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
}

type object = map[string]any

// notFoundEntry stands for the 404 page where an entry has a URL.
const notFoundEntry = ""

// entry is one page or article, with where it was defined.
type entry struct {
	file, at, url, dir, defaultType string
	collection                      string
	data                            object
}

type checker struct {
	root     string
	findings []Finding
	site     object
	entries  []entry
	urls     map[string]string // normalized URL -> where it is defined
	titles   map[string]string
	hidden   map[string]bool
	sources  map[string]string // body file -> entry that lists it
	today    string
	termURLs []URL  // term pages that have public articles
	address  string // PLUMA_SITE_URL from .env, without its trailing slash; empty if not set
}

// Site validates the site rooted at dir. The error is for failures to run at all.
func Site(dir string, now time.Time) ([]Finding, error) {
	c, err := inspect(dir, now)
	if err != nil {
		return nil, err
	}
	return c.findings, nil
}

func inspect(dir string, now time.Time) (*checker, error) {
	schemas, err := spec.Load()
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	c := &checker{root: root, urls: map[string]string{}, titles: map[string]string{},
		hidden: map[string]bool{}, sources: map[string]string{}}

	c.site = c.load("site.json", schemas.Site)
	if c.site != nil {
		c.address = strings.TrimRight(env.SiteURL(root), "/")
		c.checkAddress()
		loc, err := Location(str(c.site, "timezone"))
		if err != nil {
			c.fail("site.json", "schema", "/timezone: %v", err)
			loc = time.UTC
		}
		c.today = now.In(loc).Format("2006-01-02")
		c.collect(schemas.Index)
		c.defineTerms()
		c.checkTaxonomies()
		c.checkLayouts()
		c.checkEntries()
		c.checkWidgets()
		c.checkComponents()
		c.checkReferences()
		c.checkAssets()
		c.checkRedirects()
		c.checkUnlisted()
		c.checkSecrets()
		c.checkDistribution()
		c.checkDiscovery()
		c.checkEnv()
	}
	sort.SliceStable(c.findings, func(i, j int) bool {
		a, b := c.findings[i], c.findings[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	return c, nil
}

func (c *checker) add(sev, file string, line int, rule, format string, args ...any) {
	c.findings = append(c.findings, Finding{sev, file, line, rule, fmt.Sprintf(format, args...)})
}

func (c *checker) fail(file, rule, format string, args ...any) {
	c.add(Error, file, 0, rule, format, args...)
}

// read returns a file inside the site, refusing paths that resolve outside it.
func (c *checker) read(rel string) ([]byte, error) {
	full, err := filepath.EvalSymlinks(filepath.Join(c.root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	if r, err := filepath.Rel(c.root, full); err != nil || !filepath.IsLocal(r) {
		return nil, errOutside
	}
	return os.ReadFile(full)
}

var errOutside = errors.New("resolves outside the site directory")

func (c *checker) load(rel string, schema *jsonschema.Schema) object {
	raw, err := c.read(rel)
	if err != nil {
		rule := "schema"
		if errors.Is(err, errOutside) {
			rule = "FS-1"
		}
		c.fail(rel, rule, "cannot read: %v", cause(err))
		return nil
	}
	dups, err := duplicateKeys(raw)
	if err != nil {
		c.fail(rel, "schema", "invalid JSON: %v", err)
		return nil
	}
	for _, d := range dups {
		c.fail(rel, "SOT-1", "%s is defined twice", d)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		c.fail(rel, "schema", "invalid JSON: %v", err)
		return nil
	}
	if m, ok := doc.(map[string]any); ok && rel == "site.json" {
		if _, has := m["url"]; has {
			delete(m, "url") // reported once, below, rather than also as an unknown field
			c.fail(rel, "ENV-12", "url does not belong here: remove it and set PLUMA_SITE_URL in .env")
		}
	}
	if err := schema.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			c.schemaErrors(rel, ve)
		} else {
			c.fail(rel, "schema", "%v", err)
		}
	}
	obj, ok := doc.(object)
	if !ok {
		return nil
	}
	return obj
}

var wrongType = regexp.MustCompile(`^got (object|array|string|number|boolean|null), want (object|array|string|number|boolean|integer)$`)

var shapes = map[string]string{"object": "an object {...}", "array": "a list [...]", "string": "text in quotes",
	"number": "a number", "integer": "a whole number", "boolean": "true or false", "null": "null"}

func (c *checker) schemaErrors(file string, e *jsonschema.ValidationError) {
	if len(e.Causes) == 0 {
		at := "/" + strings.Join(e.InstanceLocation, "/")
		text := e.ErrorKind.LocalizedString(message.NewPrinter(language.English))
		// "got object, want array" reads as a riddle.
		if found := wrongType.FindStringSubmatch(text); found != nil {
			text = fmt.Sprintf("must be %s, not %s", shapes[found[2]], shapes[found[1]])
		}
		if file == "site.json" && at == "/footer" {
			text += "; footer holds groups of links, while extra, class and scrollTop go in footerOptions"
		}
		c.fail(file, "schema", "%s: %s", at, text)
		return
	}
	for _, cause := range e.Causes {
		c.schemaErrors(file, cause)
	}
}

func cause(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func str(o object, key string) string { s, _ := o[key].(string); return s }
func obj(o object, key string) object { m, _ := o[key].(object); return m }
func list(o object, key string) []any { l, _ := o[key].([]any); return l }

func keys(o object) []string {
	k := make([]string, 0, len(o))
	for key := range o {
		k = append(k, key)
	}
	sort.Strings(k)
	return k
}

// norm makes "/about" and "/about/" the same URL.
func norm(u string) string {
	if t := strings.TrimRight(u, "/"); t != "" {
		return t
	}
	return "/"
}

func (c *checker) define(url, where, file, title string) bool {
	n := norm(url)
	if prev, ok := c.urls[n]; ok {
		c.fail(file, "SOT-4", "URL %s is already defined by %s", url, prev)
		return false
	}
	c.urls[n], c.titles[n] = where, title
	return true
}

// collect gathers every page and article and the URL each one defines.
func (c *checker) collect(index *jsonschema.Schema) {
	pages := obj(c.site, "pages")
	for _, url := range keys(pages) {
		data := obj(pages, url)
		c.define(url, "page "+url, "site.json", str(data, "title"))
		c.entries = append(c.entries, entry{"site.json", "/pages/" + url, url, ".", "WebPage", "", data})
	}
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		col := obj(collections, id)
		base := str(col, "path")
		c.define(base, "collection "+id, "site.json", str(col, "title"))
		file := str(col, "index")
		if !filepath.IsLocal(file) {
			continue // reported by the schema
		}
		articles := c.load(file, index)
		kind := str(col, "type")
		if kind == "" {
			kind = "BlogPosting"
			if str(col, "layout") == "docs" {
				kind = "Article"
			}
		}
		for _, slug := range keys(articles) {
			data := obj(articles, slug)
			url := strings.TrimRight(base, "/") + "/" + slug
			c.define(url, "article "+slug, file, str(data, "title"))
			c.entries = append(c.entries, entry{file, "/" + slug, url, filepath.ToSlash(filepath.Dir(file)), kind, id, data})
		}
	}
	if missing := obj(c.site, "notFound"); missing != nil {
		// Checked like a page, but it defines no URL.
		c.entries = append(c.entries, entry{"site.json", "/notFound", notFoundEntry, ".", "WebPage", "", missing})
	}
	for _, e := range c.entries {
		draft, _ := e.data["draft"].(bool)
		if e.url != notFoundEntry && (draft || str(e.data, "published") > c.today) {
			c.hidden[norm(e.url)] = true
		}
	}
}

func (c *checker) checkEntries() {
	if name := str(obj(c.site, "organization"), "name"); name != "" && name == str(c.site, "name") {
		c.fail("site.json", "SOT-3", "/organization/name repeats the site name; remove it")
	}
	for _, e := range c.entries {
		repeat := func(field, from string) {
			c.fail(e.file, "SOT-3", "%s/%s repeats %s; remove it", e.at, field, from)
		}
		for _, f := range []string{"author", "language", "description", "image"} {
			if v, ok := e.data[f]; ok && reflect.DeepEqual(v, c.site[f]) {
				repeat(f, "the site value")
			}
		}
		if str(e.data, "type") == e.defaultType {
			repeat("type", "the default")
		}
		if t := str(obj(e.data, "banner"), "title"); t != "" && t == str(e.data, "title") {
			repeat("banner/title", "the title")
		}
		if v := str(e.data, "canonical"); v != "" && v == c.address+e.url {
			repeat("canonical", "the derived URL")
		}
		c.checkSource(e)
		c.checkOrganized(e)
		c.checkHeader(e)
	}
}

func (c *checker) checkSource(e entry) {
	source := str(e.data, "source")
	if source == "" {
		return // reported by the schema
	}
	if !filepath.IsLocal(filepath.FromSlash(source)) {
		c.fail(e.file, "FS-1", "%s/source must stay inside its directory", e.at)
		return
	}
	rel := filepath.ToSlash(filepath.Join(e.dir, source))
	if prev, ok := c.sources[rel]; ok {
		c.fail(e.file, "content", "%s is listed by both %s and %s", rel, prev, e.file+e.at)
		return
	}
	c.sources[rel] = e.file + e.at
	if !strings.HasPrefix(rel, "content/") {
		c.fail(e.file, "content", "%s/source must be under content/", e.at)
	}
	raw, err := c.read(rel)
	switch {
	case errors.Is(err, errOutside):
		c.fail(e.file, "FS-1", "%s/source %v", e.at, err)
	case err != nil:
		c.fail(e.file, "content", "%s/source %s: %v", e.at, rel, cause(err))
	case strings.HasSuffix(rel, ".md"):
		c.add(Warning, rel, 0, "content", "Markdown bodies are not checked yet")
	default:
		c.checkHTML(rel, raw, bodyUse)
		if e.collection == "" && mixedSections(raw) {
			c.fail(rel, "LAY-3", "put all of the body in top-level sections, or none of it")
		}
	}
}

// resolve checks that a reference points at something the site defines.
func (c *checker) resolve(file, at, href string) {
	if !strings.HasPrefix(href, "/") {
		return // external link or fragment
	}
	path := href
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	n := norm(path)
	switch {
	case c.hidden[n]:
		c.fail(file, "SOT-5", "%s points to %s, which is not public", at, href)
	case c.urls[n] != "":
	case strings.HasPrefix(path, "/assets/"): // checked with the other assets
	case filepath.Ext(path) != "":
		c.add(Warning, file, 0, "SOT-5", "%s: cannot verify file %s", at, href)
	default:
		c.fail(file, "SOT-5", "%s points to %s, which is not defined", at, href)
	}
}

func (c *checker) link(at string, v any) {
	l, _ := v.(object)
	href, label := str(l, "href"), str(l, "label")
	c.resolve("site.json", at, href)
	c.checkRef("site.json", 0, at, href, false)
	if label != "" && label == c.titles[norm(href)] {
		c.fail("site.json", "SOT-3", "%s/label repeats the target's title; remove it", at)
	}
}

func (c *checker) checkReferences() {
	for i, l := range list(c.site, "navigation") {
		item, _ := l.(object)
		children := list(item, "children")
		if len(children) == 0 {
			c.link(fmt.Sprintf("/navigation/%d", i), l)
		}
		for j, child := range children {
			c.link(fmt.Sprintf("/navigation/%d/children/%d", i, j), child)
		}
	}
	for i, g := range list(c.site, "footer") {
		group, _ := g.(object)
		for j, l := range list(group, "links") {
			c.link(fmt.Sprintf("/footer/%d/links/%d", i, j), l)
		}
	}
	for _, e := range c.entries {
		for i, r := range list(e.data, "related") {
			s, _ := r.(string)
			c.resolve(e.file, fmt.Sprintf("%s/related/%d", e.at, i), s)
		}
	}
}

// listing names the JSON file an unused content file would be listed in.
func (c *checker) listing(rel string) string {
	collections := obj(c.site, "collections")
	for _, id := range keys(collections) {
		index := str(obj(collections, id), "index")
		if dir := path.Dir(index); index != "" && strings.HasPrefix(rel, dir+"/") {
			return index + ` as a "source"`
		}
	}
	return "site.json"
}

// checkUnlisted finds content files that no entry refers to.
func (c *checker) checkUnlisted() {
	content := filepath.Join(c.root, "content")
	err := filepath.WalkDir(content, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if ext := filepath.Ext(p); ext != ".html" && ext != ".md" && ext != ".php" {
			return nil
		}
		rel, err := filepath.Rel(c.root, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); c.sources[rel] == "" {
			c.fail(rel, "content", "nothing uses this file: list it in %s, or delete it", c.listing(rel))
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.fail("content", "content", "cannot read: %v", cause(err))
	}
}

// MarshalFindings renders findings as JSON, using an empty list when there are none.
func MarshalFindings(f []Finding) ([]byte, error) {
	if f == nil {
		f = []Finding{}
	}
	return json.MarshalIndent(f, "", "  ")
}
