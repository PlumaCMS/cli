// Package migrate converts existing sites to the Pluma CMS formats.
package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/jsonfile"
	"github.com/DevShedLabs/lwcms-cli/internal/terms"
)

type person struct {
	Name string `json:"name"`
}

// image deliberately has no way to invent alt text: a person has to write it,
// and validation fails until they do.
type image struct {
	Src string `json:"src"`
}

type article struct {
	Title     string  `json:"title"`
	Source    string  `json:"source"`
	Subtitle  string  `json:"subtitle,omitempty"`
	Summary   string  `json:"summary,omitempty"`
	Author    *person `json:"author,omitempty"`
	Published string  `json:"published,omitempty"`
	Image     *image  `json:"image,omitempty"`

	Terms map[string][]string `json:"terms,omitempty"`
}

// Report describes what a migration did and what is left for a person.
type Report struct {
	Written []string // files, relative to the site
	Notes   []string // things to review or finish by hand
}

func (r *Report) note(format string, args ...any) {
	r.Notes = append(r.Notes, fmt.Sprintf(format, args...))
}

type output struct {
	rel  string
	data []byte
}

// Blog converts the Blogger blog in from (the directory holding articles/) into a
// collection of the Pluma CMS site in site. Nothing in from is changed, and nothing
// is written if any article cannot be read or any output file already exists.
func Blog(from, site, collection string, dryRun bool) (*Report, error) {
	var cfg struct {
		Author      *struct{ Name string } `json:"author"`
		Collections map[string]struct {
			Path          string `json:"path"`
			Index         string `json:"index"`
			RedirectQuery string `json:"redirectQuery"`
		} `json:"collections"`
	}
	raw, err := os.ReadFile(filepath.Join(site, "site.json"))
	if err != nil {
		return nil, fmt.Errorf("the destination needs a site.json: %w", err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("site.json: %w", err)
	}
	siteRaw := raw
	config, err := jsonfile.Parse(siteRaw)
	if err != nil {
		return nil, fmt.Errorf("site.json: %w", err)
	}
	original, err := config.Format(siteRaw)
	if err != nil {
		return nil, err
	}
	col, ok := cfg.Collections[collection]
	if !ok || col.Path == "" || !filepath.IsLocal(filepath.FromSlash(col.Index)) {
		return nil, fmt.Errorf("site.json needs collections.%s with a path and an index", collection)
	}

	src, err := os.OpenRoot(from)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	raw, err = src.ReadFile("articles/index.json")
	if err != nil {
		return nil, err
	}
	slugs, entries, err := readIndex(raw)
	if err != nil {
		return nil, fmt.Errorf("articles/index.json: %w", err)
	}

	report := &Report{}
	if col.RedirectQuery == "" {
		report.note("set collections.%s.redirectQuery to \"article\" in site.json so old ?article= links redirect", collection)
	}
	var outputs []output
	var index bytes.Buffer
	listed := map[string]bool{}
	abs, err := filepath.Abs(from)
	if err != nil {
		return nil, err
	}
	assets := &mover{report: report, src: src, prefix: "/" + filepath.Base(abs) + "/", collection: collection,
		moved: map[string]string{}, taken: map[string]bool{}}
	dir := path.Dir(col.Index)
	validSlug := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

	for n, slug := range slugs {
		e := entries[slug]
		if !validSlug.MatchString(slug) {
			return nil, fmt.Errorf("%s: slug must be lower-case words joined by hyphens", slug)
		}
		file := path.Clean(e.text("path"))
		rest, ok := strings.CutPrefix(file, "articles/")
		if !ok || path.Ext(file) != ".php" {
			return nil, fmt.Errorf("%s: path %q is not a .php file under articles/", slug, file)
		}
		body, err := src.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", slug, err)
		}
		listed[file] = true
		target := strings.TrimSuffix(rest, ".php") + ".html"

		a := article{
			Title: e.text("title"), Source: target, Subtitle: e.text("subtitle"),
			Summary: e.text("summary"),
		}
		if name := e.text("author"); name != "" && (cfg.Author == nil || cfg.Author.Name != name) {
			a.Author = &person{name}
		}
		if date := e.text("date"); date != "" {
			t, err := time.Parse("01/02/2006", date)
			if err != nil {
				return nil, fmt.Errorf("%s: date %q is not MM/DD/YYYY", slug, date)
			}
			a.Published = t.Format("2006-01-02")
			if !strings.HasPrefix(rest, t.Format("2006/01/")) {
				report.note("%s: published %s but the file is in articles/%s; location kept", slug, a.Published, path.Dir(rest))
			}
		}
		for _, t := range append([][2]string{{"category", e.text("category")}}, pairs("tag", e.list("tags"))...) {
			name, value := t[0], strings.TrimSpace(t[1])
			if value == "" {
				continue
			}
			term, label, _, err := terms.Use(config, name, value, true)
			if err == nil {
				err = terms.Allow(config, collection, name)
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", slug, err)
			}
			if label != value {
				report.note("%s: %s %q uses the existing term %q", slug, name, value, label)
			}
			if a.Terms == nil {
				a.Terms = map[string][]string{}
			}
			if !slices.Contains(a.Terms[name], term) {
				a.Terms[name] = append(a.Terms[name], term)
			}
		}
		if img := e.text("org_image"); img != "" {
			a.Image = &image{"/" + strings.TrimLeft(img, "/")}
			a.Image.Src = assets.move(slug, path.Dir(rest), a.Image.Src)
			report.note("%s: write alt text for image %s", slug, a.Image.Src)
		}
		want := strings.TrimRight(col.Path, "/") + "/" + slug
		if old := e.text("url"); old != "" && "/"+strings.Trim(old, "/") != want {
			report.note("%s: URL changes from %s to %s; add a redirect", slug, old, want)
		}
		if s := e.text("slug"); s != "" && s != slug {
			report.note("%s: slug field %q differs from the entry key; the key is used", slug, s)
		}
		for _, k := range e.unknown() {
			report.note("%s: field %q was not migrated", slug, k)
		}

		converted, remaining := convertBody(body)
		for _, line := range remaining {
			report.note("%s: %s line %d has PHP that needs converting by hand", slug, target, line)
		}
		converted = assetRef.ReplaceAllFunc(converted, func(attr []byte) []byte {
			m := assetRef.FindSubmatch(attr)
			return []byte(string(m[1]) + assets.move(slug, path.Dir(rest), string(m[2])) + string(m[3]))
		})
		outputs = append(outputs, output{path.Join(dir, target), converted})

		value, err := encode(a, "  ")
		if err != nil {
			return nil, err
		}
		if n > 0 {
			index.WriteString(",\n")
		}
		fmt.Fprintf(&index, "  %q: %s", slug, value)
	}
	outputs = append(outputs, output{col.Index, []byte("{\n" + index.String() + "\n}\n")})

	err = fs.WalkDir(src.FS(), "articles", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Ext(p) == ".php" && path.Base(p) != "index.php" && !listed[p] {
			report.note("%s is not in index.json and was not migrated", p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}

	if assets.err != nil {
		return nil, assets.err
	}
	outputs = append(outputs, assets.files...)

	seen := map[string]bool{}
	for _, o := range outputs {
		if seen[o.rel] {
			return nil, fmt.Errorf("two articles would write %s", o.rel)
		}
		seen[o.rel] = true
	}
	updated, err := config.Format(siteRaw)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(updated, original) {
		updated = nil // no new terms
	}
	if err := write(site, outputs, updated, dryRun); err != nil {
		return nil, err
	}
	for _, o := range outputs {
		report.Written = append(report.Written, o.rel)
	}
	if updated != nil {
		report.Written = append(report.Written, "site.json")
	}
	sort.Strings(report.Written)
	return report, nil
}

// write creates the new files, after replacing site.json if config is given. Terms
// go first: an unused term is harmless, an undeclared one is not.
func write(site string, outputs []output, config []byte, dryRun bool) error {
	dst, err := os.OpenRoot(site)
	if err != nil {
		return err
	}
	defer dst.Close()
	for _, o := range outputs {
		if _, err := dst.Lstat(o.rel); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return fmt.Errorf("%s already exists; nothing was written", o.rel)
		}
	}
	if dryRun {
		return nil
	}
	if config != nil {
		if err := dst.WriteFile("site.json.tmp", config, 0o644); err != nil {
			return err
		}
		if err := dst.Rename("site.json.tmp", "site.json"); err != nil {
			dst.Remove("site.json.tmp")
			return err
		}
	}
	for _, o := range outputs {
		if err := dst.MkdirAll(path.Dir(o.rel), 0o755); err != nil {
			return err
		}
		if err := dst.WriteFile(o.rel, o.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

var (
	// A URL constant at the start of a quoted attribute, with any slash after it.
	urlEcho  = regexp.MustCompile(`(=\s*["'])<\?(?:php\s+echo|=)\s*(?:SITE_URL|BASE_URL|\$(?:site|base)_url|isset\(\s*\$\w+\s*\)\s*\?\s*\$\w+\s*:\s*(?:''|""))\s*;?\s*\?>/?`)
	phpBlock = regexp.MustCompile(`(?s)<\?(?:php\b|=)?(.*?)(?:\?>\n?|\z)`)
	comments = regexp.MustCompile(`(?s)/\*.*?\*/|(?m)(?://|#)[^\n]*$`)
	assetRef = regexp.MustCompile(`(\s(?:src|href|poster)\s*=\s*["'])(/[^"'?#<]+\.[A-Za-z0-9]+)([?#"'])`)
)

// convertBody turns URL constants into root-relative links and drops PHP blocks
// holding only comments. Other PHP is left in place and its line numbers returned.
// PHP is never executed.
func convertBody(src []byte) ([]byte, []int) {
	out := urlEcho.ReplaceAll(src, []byte("${1}/"))
	out = phpBlock.ReplaceAllFunc(out, func(block []byte) []byte {
		inner := phpBlock.FindSubmatch(block)[1]
		if len(bytes.TrimSpace(comments.ReplaceAll(inner, nil))) == 0 {
			return nil
		}
		return block
	})
	out = append(bytes.TrimSpace(out), '\n')
	var lines []int
	for _, at := range phpBlock.FindAllIndex(out, -1) {
		lines = append(lines, 1+bytes.Count(out[:at[0]], []byte("\n")))
	}
	return out, lines
}

// media lists the file types copied into public/. Anything else, PHP above all,
// stays out of the web root.
var media = []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".svg", ".mp4", ".webm", ".mp3", ".pdf", ".zip"}

// mover relocates files referenced under the old blog URL into public/assets/.
type mover struct {
	report     *Report
	src        *os.Root
	prefix     string // old URL prefix, such as "/blog/"
	collection string
	moved      map[string]string // old URL -> new URL, so each file is copied once
	taken      map[string]bool
	files      []output
	err        error
}

// move returns the new URL for a reference, or the old one if it stays.
func (m *mover) move(slug, dir, old string) string {
	rel, ok := strings.CutPrefix(old, m.prefix)
	if !ok || !slices.Contains(media, strings.ToLower(path.Ext(old))) {
		return old
	}
	if to, ok := m.moved[old]; ok {
		return to
	}
	name, err := url.PathUnescape(rel)
	if err != nil {
		name = rel
	}
	data, err := m.src.ReadFile(name)
	if err != nil {
		m.report.note("%s: referenced file %s was not found; the link is unchanged", slug, old)
		return old
	}
	target := path.Join("public/assets", m.collection, dir, path.Base(name))
	if m.taken[target] {
		m.err = fmt.Errorf("two different files would both become %s", target)
		return old
	}
	m.taken[target] = true
	m.files = append(m.files, output{target, data})
	to := (&url.URL{Path: strings.TrimPrefix(target, "public")}).EscapedPath()
	m.moved[old] = to
	return to
}

func encode(v any, prefix string) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent(prefix, "  ")
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func pairs(taxonomy string, values []string) [][2]string {
	var out [][2]string
	for _, v := range values {
		out = append(out, [2]string{taxonomy, v})
	}
	return out
}

type legacy map[string]any

func (l legacy) text(k string) string { s, _ := l[k].(string); return s }

func (l legacy) list(k string) []string {
	var out []string
	items, _ := l[k].([]any)
	for _, i := range items {
		if s, ok := i.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (l legacy) unknown() []string {
	known := []string{"title", "subtitle", "slug", "date", "author", "summary", "url", "path", "category", "tags", "org_image"}
	var out []string
	for k := range l {
		if !slices.Contains(known, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// readIndex decodes a Blogger index, keeping the entries in file order and
// rejecting repeated slugs.
func readIndex(raw []byte) ([]string, map[string]legacy, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, nil, errors.New("expected a JSON object")
	}
	var slugs []string
	entries := map[string]legacy{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		slug, _ := tok.(string)
		var e legacy
		if err := dec.Decode(&e); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", slug, err)
		}
		if _, dup := entries[slug]; dup {
			return nil, nil, fmt.Errorf("%s is listed twice", slug)
		}
		slugs, entries[slug] = append(slugs, slug), e
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	return slugs, entries, nil
}
