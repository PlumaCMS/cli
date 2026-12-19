package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tokens "golang.org/x/net/html"

	"github.com/PlumaCMS/cli/internal/jsonfile"
	"github.com/PlumaCMS/cli/internal/scaffold"
)

// SiteOptions describes the site a migration creates. Empty values are worked
// out from the old site where that is possible without reading its configuration.
type SiteOptions struct {
	Name, Description, URL, Language, Timezone string
	Engine                                     string // "php" adds composer.json and an entry point
}

// Site builds a new Pluma CMS site in output from the PHP site in from. The old site
// is only read. No PHP is executed, config.php is never opened, and PHP found in
// pages is removed, not copied, because it may hold secrets. Output must be
// missing or empty, and stays that way if the migration fails.
func Site(from, output string, o SiteOptions) (*Report, error) {
	source, err := resolved(from)
	if err != nil {
		return nil, err
	}
	target, err := filepath.Abs(output)
	if err != nil {
		return nil, err
	}
	parent, err := resolved(filepath.Dir(target))
	if err != nil {
		return nil, fmt.Errorf("the directory above the output must exist: %w", err)
	}
	target = filepath.Join(parent, filepath.Base(target))
	if within(source, target) || within(target, source) {
		return nil, errors.New("the output must be separate from the old site")
	}
	if entries, err := os.ReadDir(target); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s is not empty", output)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	old, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer old.Close()
	if info, err := old.Stat("public"); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s has no public directory", from)
	}

	work, err := os.MkdirTemp(parent, ".pluma-migrate-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	m := &siteMigration{old: old, work: work, report: &Report{}, pages: map[string]*page{}}
	if err := m.run(filepath.Base(source), o); err != nil {
		return nil, err
	}
	if err := os.Chmod(work, 0o755); err != nil {
		return nil, err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Rename(work, target); err != nil {
		return nil, err
	}
	err = filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(target, p)
			m.report.Written = append(m.report.Written, filepath.ToSlash(rel))
		}
		return err
	})
	return m.report, err
}

func resolved(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && filepath.IsLocal(rel)
}

type page struct {
	Title    string   `json:"title"`
	Source   string   `json:"source"`
	Hero     string   `json:"hero,omitempty"`
	Subtitle string   `json:"subtitle,omitempty"`
	Desc     string   `json:"description,omitempty"`
	Styles   []string `json:"styles,omitempty"`
	Scripts  []string `json:"scripts,omitempty"`
	Body     string   `json:"bodyClass,omitempty"`

	headStyle string // css the old header wrote for this page
}

type siteMigration struct {
	headSheet string            // the stylesheet made from what the old header wrote
	ownBorder bool              // the old styles define --border
	renamed   []string          // old classes renamed because the standard uses their names
	analytics map[string]string // provider => ID, from the old tracking snippets
	image     map[string]string // default share image, from the old meta tags
	theme     string            // theme-color, from the old meta tags
	siteName  string
	oldBlog   bool           // the old site had the blog component, so its CSS names the old blog classes
	tailNames []string       // partials pages include after their content, which belong to the layout
	tail      []byte         // the buttons among them, for the footer
	vars      map[string]any // the plain variables of the page being read
	metaURL   string         // the origin named by a page's $meta_url, when there is no sitemap
	old       *os.Root
	work      string
	report    *Report
	pages     map[string]*page // by URL
	order     []string

	styles, scripts []string // used by every page
}

func (m *siteMigration) save(rel string, data []byte) error {
	full := filepath.Join(m.work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, data, 0o644)
}

func (m *siteMigration) run(folder string, o SiteOptions) error {
	if o.Name == "" {
		o.Name = folder
		m.report.note("the site name is the folder name %q; set name in site.json", folder)
	}
	hasBlog := false
	if _, err := m.old.Stat("public/blog/articles/index.json"); err == nil {
		hasBlog = true
		m.oldBlog = true
	}
	m.siteName = o.Name
	if err := m.findPages(o.Name); err != nil {
		return err
	}
	if err := m.headStyles(); err != nil {
		return err
	}
	if o.URL == "" {
		o.URL = m.publicURL()
	}
	if o.URL == "" {
		m.report.note("no public URL was found; set url in site.json")
	}
	if o.Description == "" {
		if home := m.pages["/"]; home != nil {
			o.Description = home.Desc
		}
	}
	if o.Description == "" {
		o.Description = "Describe this site."
		m.report.note("no description was found; set description in site.json")
	}

	empty := filepath.Join(m.work, "new")
	if _, err := scaffold.Site(empty, scaffold.SiteOptions{Name: o.Name, Description: o.Description,
		URL: o.URL, Language: o.Language, Timezone: o.Timezone, Engine: o.Engine}); err != nil {
		return err
	}
	// Keep the scaffold's theme and settings; its sample content is not wanted.
	err := fs.WalkDir(os.DirFS(empty), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(p, "content/") || p == "public/assets/theme/scheme.js" {
			return err
		}
		data, err := os.ReadFile(filepath.Join(empty, filepath.FromSlash(p)))
		if err != nil {
			return err
		}
		if p == "public/assets/theme/tokens.css" {
			// The old styles are light only. Dark values would darken form controls on them.
			data, _, _ = bytes.Cut(data, []byte("\n/* Dark values."))
		}
		return m.save(p, data)
	})
	if err := errors.Join(err, os.RemoveAll(empty)); err != nil {
		return err
	}
	if err := m.copyAssets(); err != nil {
		return err
	}

	raw, err := os.ReadFile(filepath.Join(m.work, "site.json"))
	if err != nil {
		return err
	}
	config, err := jsonfile.Parse(raw)
	if err != nil {
		return err
	}
	if hasBlog {
		collections, err := config.Child("collections")
		if err != nil {
			return err
		}
		blog, err := collections.Child("blog")
		if err != nil {
			return err
		}
		if err := errors.Join(blog.Put("redirectQuery", "article"), m.blogBanner(blog), m.blogPageSize(blog), blog.Put("areas", []map[string]any{{"area": "blog-sidebar", "location": []string{"index"}}, {"area": "blog-after", "position": "below", "location": []string{"single"}}}), collections.Put("blog", blog), config.Put("collections", collections)); err != nil {
			return err
		}
	} else {
		config.Delete("collections")
		config.Delete("taxonomies")
	}

	var styles []string
	if err := json.Unmarshal(config.Values["styles"], &styles); err != nil {
		return err
	}
	var scripts []string
	if err := json.Unmarshal(config.Values["scripts"], &scripts); err != nil {
		return err
	}
	// The old styles have no dark values for the base theme's tokens, so the starter's
	// color scheme button and script do not apply. A toggle the old site had is kept.
	config.Delete("colorScheme")
	scripts = slices.DeleteFunc(scripts, func(s string) bool { return strings.HasSuffix(s, "/scheme.js") })
	// The theme's own scripts come first, then the old ones, then the owner's custom.js.
	own := slices.IndexFunc(scripts, func(s string) bool { return strings.HasSuffix(s, "/custom.js") })
	if err := config.Put("scripts", slices.Concat(scripts[:own], m.scripts, scripts[own:])); err != nil {
		return err
	}
	fixed := m.fixedHeader()
	header, err := m.headerParts(o.Name)
	if err != nil {
		return err
	}
	if fixed {
		header["fixed"] = true
	}
	m.ownHooks(header)
	end, err := m.footerParts()
	if err != nil {
		return err
	}
	if len(header) > 0 {
		if err := config.Put("header", header); err != nil {
			return err
		}
	}
	// Only what the old footer had; the starter's own settings do not apply.
	config.Delete("footerOptions")
	if len(end) > 0 {
		if err := config.Put("footerOptions", end); err != nil {
			return err
		}
	}
	// One icon font: the old blog used Material Icons next to the Symbols the pages use.
	hasSymbols := slices.ContainsFunc(m.styles, func(s string) bool { return strings.Contains(s, "Material+Symbols+Outlined") })
	if hasSymbols && !m.contentMentions("material-icons") {
		before := len(m.styles)
		m.styles = slices.DeleteFunc(m.styles, func(s string) bool { return strings.Contains(s, "family=Material+Icons") })
		if len(m.styles) < before {
			m.report.note("the Material Icons stylesheet was dropped: nothing uses it, and the blog's icons now come from Material Symbols")
		}
	}
	// The old styles come after the base theme and before the owner's custom.css. They
	// carry the site's look, so a layout file without colors takes the base theme's
	// place. It has its own name so that a theme update leaves it alone.
	if slices.ContainsFunc(m.styles, func(s string) bool { return strings.HasPrefix(s, "/") }) {
		border := "var(--color-border, currentColor)"
		if m.ownBorder {
			border = "var(--border)" // the old styles define their own; the base theme's token would win otherwise
		}
		layout := structure + docsLayout + strings.ReplaceAll(menu, "BORDER", border)
		switch {
		case hasSymbols:
			layout += strings.ReplaceAll(symbols, "FONT", "Material Symbols Outlined")
		case m.oldBlog && slices.ContainsFunc(m.styles, func(s string) bool { return strings.Contains(s, "family=Material+Icons") }):
			layout += strings.ReplaceAll(symbols, "FONT", "Material Icons")
		}
		if m.oldBlog {
			layout = strings.Replace(layout, recentOneLine, "", 1) + blogLayout
			if class, _ := header["class"].(string); slices.Contains(strings.Fields(class), "fixed-top") {
				layout += ".single-post .site-main { padding-top: 6.25rem; }\n"
			}
		}
		switch {
		case header["class"] != nil && m.navWrapper() == "container":
			// The old menu already had the engine's own structure: a container inside the bar.
			layout += ownBar
		case header["class"] != nil:
			layout += ownHeader
		case fixed:
			layout += overlay
		}
		if fixed {
			layout += clearance
		}
		for _, banner := range m.heroBanners() {
			layout += banner + " { text-align: center; }\n"
		}
		if class, _ := header["class"].(string); slices.Contains(strings.Fields(class), "fixed-top") && !m.hasHero() {
			layout += ".not-found .site-main, .collection-index .site-main, .term-index .site-main { padding-top: 6.25rem; }\n"
		}
		if end["class"] != nil {
			layout += ".site-footer > .container { width: auto; }\n"
		}
		const name = "/assets/theme/layout.css"
		if _, err := os.Stat(filepath.Join(m.work, "public", filepath.FromSlash(name))); err == nil {
			return fmt.Errorf("the old site already has %s", name)
		}
		if err := m.save("public"+name, []byte(layout)); err != nil {
			return err
		}
		styles[slices.Index(styles, "/assets/theme/theme.css")] = name
		if err := os.Remove(filepath.Join(m.work, "public", "assets", "theme", "theme.css")); err != nil {
			return err
		}
	}
	styles = slices.Insert(styles, len(styles)-1, m.styles...)
	if m.headSheet != "" {
		styles = slices.Insert(styles, len(styles)-1, m.headSheet) // after the old stylesheets it overrides
	}
	if err := config.Put("styles", styles); err != nil {
		return err
	}
	// A file the whole site loads is not listed again on a page.
	for _, u := range m.order {
		m.pages[u].Scripts = slices.DeleteFunc(m.pages[u].Scripts, func(s string) bool { return slices.Contains(m.scripts, s) })
	}
	pages := jsonfile.New()
	for _, u := range m.order {
		p := m.pages[u]
		if p.Desc == o.Description {
			p.Desc = ""
		}
		if err := pages.Put(u, p); err != nil {
			return err
		}
	}
	if err := config.Put("pages", pages); err != nil {
		return err
	}
	if err := config.Put("navigation", m.navigation(hasBlog)); err != nil {
		return err
	}
	footer, err := m.footer()
	if err != nil {
		return err
	}
	widgets := map[string]any{}
	if footer {
		widgets["footer"] = []map[string]string{{"type": "html", "source": "content/widgets/footer.html"}}
	}
	if hasBlog {
		// The old blog had a sidebar on its index and a row of widgets below each post.
		widgets["blog-sidebar"] = []map[string]any{
			{"type": "recent", "title": "Recent Posts", "collection": "blog", "count": 5},
			{"type": "terms", "title": "Categories", "collection": "blog", "taxonomy": "category", "showCounts": true},
			{"type": "terms", "title": "Tags", "collection": "blog", "taxonomy": "tag"},
		}
		widgets["blog-after"] = []map[string]any{
			{"type": "recent", "title": "Recent Posts", "collection": "blog", "count": 5},
			{"type": "terms", "title": "Categories", "collection": "blog", "taxonomy": "category", "showCounts": true},
			{"type": "terms", "title": "Tags", "collection": "blog", "taxonomy": "tag"},
		}
	}
	if m.analytics != nil {
		if err := config.Put("analytics", m.analytics); err != nil {
			return err
		}
	}
	if m.image != nil {
		if err := config.Put("image", m.image); err != nil {
			return err
		}
	}
	if m.theme != "" {
		if err := config.Put("themeColor", m.theme); err != nil {
			return err
		}
	}
	if len(widgets) > 0 {
		if err := config.Put("widgets", widgets); err != nil {
			return err
		}
	}
	data, err := config.Format(raw)
	if err != nil {
		return err
	}
	if err := m.save("site.json", data); err != nil {
		return err
	}
	if hasBlog {
		report, err := Blog(filepath.Join(m.old.Name(), "public", "blog"), m.work, "blog", false)
		if err != nil {
			return fmt.Errorf("blog: %w", err)
		}
		m.report.Notes = append(m.report.Notes, report.Notes...)
	}
	if m.oldBlog {
		if err := m.renameInContent(); err != nil {
			return err
		}
	}
	if err := errors.Join(m.heroOnBanners(), m.currentLinks()); err != nil {
		return err
	}
	return m.styleAttributes()
}

var (
	googleID  = regexp.MustCompile(`(?:gtag/js\?id=|gtag\(\s*['"]config['"]\s*,\s*['"])(G-[A-Z0-9]{4,20})`)
	clarityID = regexp.MustCompile(`(?:clarity\.ms/tag/|['"]clarity['"]\s*,\s*['"]script['"]\s*,\s*['"])([a-z0-9]{5,20})['"]`)
	otherID   = regexp.MustCompile(`\b(GTM-[A-Z0-9]{4,}|UA-[0-9]{4,}-[0-9]+)\b`)
)

var (
	themeColor = regexp.MustCompile(`<meta\s+name="theme-color"\s+content="(#[0-9a-fA-F]{6})"`)
	// The image a page without its own is shared with.
	shareImage = regexp.MustCompile(`\$meta_image_url\s*=\s*\$site_url\s*\.\s*'([^']+)'`)
	shareAlt   = regexp.MustCompile(`\$image_alt\s*=\s*'([^'\\]*)'`)
)

// findAnalytics reads the IDs from the old layout's tracking snippets.
func (m *siteMigration) findAnalytics(layout []byte) {
	for name, pattern := range map[string]*regexp.Regexp{"google": googleID, "clarity": clarityID} {
		if found := pattern.FindSubmatch(layout); found != nil {
			if m.analytics == nil {
				m.analytics = map[string]string{}
			}
			m.analytics[name] = string(found[1])
		}
	}
	if m.analytics != nil {
		m.report.note("analytics IDs were moved to analytics in site.json; these services set cookies, and no consent notice is shown")
	}
	if found := otherID.Find(layout); found != nil {
		m.report.note("the old layout uses %s, which has no standard provider and was not migrated", found)
	}
}

var location = regexp.MustCompile(`<loc>\s*(https?://[^/<\s]+)`)

// publicURL takes the origin from the old sitemap.
func (m *siteMigration) publicURL() string {
	if data, err := m.old.ReadFile("public/sitemap.xml"); err == nil {
		if found := location.FindSubmatch(data); found != nil {
			return string(found[1]) + "/"
		}
	}
	return m.metaURL
}

var (
	literal      = regexp.MustCompile(`\$(page_title|page_subtitle|page_description|meta_description|meta_title|meta_url)\s*=\s*(?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\$]|\\.)*)")\s*;`)
	include      = regexp.MustCompile(`(?:include|require)(?:_once)?\b[^;]*?['"]/?partials/([A-Za-z0-9_/-]+)\.php['"]\s*\)?\s*;`)
	mainElement  = regexp.MustCompile(`(?is)<main\b[^>]*>(.*)</main>`)
	pageEnd      = regexp.MustCompile(`(?i)</(body|html)\s*>`)
	styleElement = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>\n?`)
	scriptTag    = regexp.MustCompile(`(?is)<script\b([^>]*)>.*?</script>\n?`)
	sourceAttr   = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']([^"']+)["']`)
	stylesheet   = regexp.MustCompile(`(?is)<link\b[^>]*\brel\s*=\s*["']stylesheet["'][^>]*>`)
	hrefAttr     = regexp.MustCompile(`(?i)\bhref\s*=\s*["']([^"']+)["']`)
	anchor       = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*["']([^"']*)["'][^>]*>(.*?)</a>`)
	anyTag       = regexp.MustCompile(`(?s)<[^>]*>`)
	commentOnly  = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// structure lays out the standard classes that older styles know nothing about. It
// sets no colors or type. It loads first, so an older rule for the same class wins,
// while its class selectors still hold against an older element reset.
const structure = `/* Layout only: this site's look comes from its earlier stylesheets. */
.container { width: min(100% - 2 * clamp(1.5rem, 6vw, 8rem), 120rem); margin-inline: auto; }
.skip-link { position: absolute; left: -999rem; }
.header-extra { display: flex; align-items: center; gap: 0.5rem; }
.skip-link:focus { left: var(--space); top: var(--space); }
` + features + `.site-header .container { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--space); padding-block: var(--space); }
.site-brand { text-decoration: none; }
.site-brand > span[class] { display: inline-block; }
:where(.site-nav ul, .pagination ul) { display: flex; flex-wrap: wrap; gap: var(--space); margin: 0; padding: 0; list-style: none; }
` + currentBold + `.article, .banner, .collection-item { padding-block: var(--space); }
.with-sidebar { display: grid; gap: var(--space); }
.pager { display: flex; justify-content: space-between; gap: var(--space); }
/* The footer stays at the bottom of the window on a short page. */
.site { display: flex; flex-direction: column; min-height: 100vh; }
.site-main { flex: 1 0 auto; padding-bottom: var(--space); }
.container > .section { padding-inline: 0; }
.with-sidebar .section { padding-block: 0; }
` + recentOneLine + `@media (min-width: 48rem) {
.with-sidebar { grid-template-columns: 14rem minmax(0, 1fr); }
.with-sidebar.trailing { grid-template-columns: minmax(0, 1fr) 16rem; }
}
`

// features styles what the engine generates, which an older site's own styles cannot
// have known about.
const features = `.form { display: flex; flex-wrap: wrap; gap: 1rem; }
.field { flex: 1 1 100%; }
.field.half { flex: 1 1 calc(50% - 1rem); min-width: 14rem; }
.field label { display: block; }
.field.checkbox label { display: inline; margin-inline-start: 0.35em; }
.field .hidden-label { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
.field-error { margin: 0.25rem 0 0; font-weight: 700; }
.form-status.error { font-weight: 700; }
.page-hero p:empty, .page-hero h2:empty { display: none; }
.widget .meta { display: block; flex-basis: 100%; font-size: 0.85rem; }
.widget.recent li:has(> .meta) { flex-wrap: wrap; }
`

// LayoutRules are the rules `pluma theme update` may add to a migrated site's layout.css.
// General page shaping is left out, because it could change how the site looks.
func LayoutRules() string {
	return features + docsLayout
}

// overlay fixes the header the way the old one was, over the page, because the older
// styles already leave room for it. It borrows the page's background.
const overlay = `.site-header.fixed { position: fixed; top: 0; left: 0; right: 0; z-index: 100; background-color: inherit; }
`

// docsLayout lays out a docs collection, which an older site had no styles for.
const docsLayout = `nav.sidebar > p { margin: 0 0 0.25rem; font-weight: 700; }
nav.sidebar > ul { margin: 0 0 1rem; padding: 0; list-style: none; }
nav.sidebar > ul a { color: inherit; text-decoration: none; }
nav.sidebar > ul a:hover { text-decoration: underline; }
nav.sidebar > ul a[aria-current="page"] { font-weight: 700; }
.docs .with-sidebar > .side, .docs nav.sidebar, .pager { font-size: 0.875rem; }
.docs .side .widget h2 { font-size: 1rem; }
.docs .with-sidebar > .article { margin: 0 0 2rem; min-width: 0; }
.pager { margin-top: 1.5rem; }
.pager a { max-width: 45%; text-decoration: none; }
.pager a:hover { text-decoration: underline; }
@media (min-width: 48rem) { .docs .container.with-sidebar:not(.trailing) { grid-template-columns: 16rem minmax(0, 1fr); } }
@media (max-width: 47.99rem) { .docs .with-sidebar:not(.trailing) > :is(.article, .section) { order: -1; } }
.filter { box-sizing: border-box; width: 100%; margin-bottom: 1rem; padding: 0.375rem 0.75rem; font: inherit; color: var(--bs-body-color, #212529); background-color: var(--bs-body-bg, #fff); border: 1px solid var(--bs-border-color, #dee2e6); border-radius: var(--bs-border-radius, 0.375rem); }
.collection-home { display: block; margin-bottom: 1rem; color: inherit; font-weight: 700; text-decoration: none; }
.topics { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 18rem), 1fr)); gap: 1.5rem; }
.topic { padding: 1.5rem; border: 1px solid rgba(0, 0, 0, 0.1); border-radius: 0.75rem; }
.topic h2 { margin: 0 0 0.75rem; font-size: 1.2rem; }
.topic h2 a { color: inherit; text-decoration: none; }
.topic ul { margin: 0; padding: 0; list-style: none; }
.topic li a { display: block; padding-block: 0.25rem; text-decoration: none; }
.topic .more { margin: 0.75rem 0 0; }
.docs .site-main > .container:not(.with-sidebar) { padding-top: 2rem; }
.docs .container.with-sidebar { padding-top: 2rem; }
.docs.term-index .banner .meta, .docs.term-index .banner .meta a { color: inherit; }
`

// clearance keeps content and link targets out from under a fixed header.
const clearance = `html:has(.site-header.fixed) { scroll-padding-top: 6rem; }
.site-header.fixed ~ .site-main > .article, .site-header.fixed ~ .site-main > .banner, .site-header.fixed ~ .site-main > .container { padding-top: 6rem; }
`

// currentBold marks the current link where the old styles had no way of their own.
const currentBold = "[aria-current=\"page\"] { font-weight: 700; }\n"

// recentOneLine is the base layout's one-line recent list, which the old blog did not have.
const recentOneLine = ".widget.recent li a { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }\n"

// blogLayout restores what the old blog's markup did without a rule of its own.
const blogLayout = `.container.with-sidebar.trailing { margin-inline: auto; }
.widget.term-list[data-taxonomy] ul { margin: 0; padding: 0; list-style: none; }
.terms p[data-taxonomy] { font-size: 0; }
.terms p[data-taxonomy] a, .terms p[data-taxonomy]::before { font-size: 0.875rem; }
.terms p[data-taxonomy] a { text-decoration: none; }
.terms p[data-taxonomy="category"] a { color: inherit; }
.meta:has(> time ~ span, > span ~ span) { font-size: 0; gap: 1rem; }
.meta > time, .meta > span { font-size: 0.9rem; }
.pagination ul { margin: 0; padding: 0; }
.single-post .after > .container { padding-inline: 0; }
`

// ownBar is for an old menu that held a container inside its bar, as the engine's header
// does: the old styles lay it out, so only the engine's own spacing is taken away.
const ownBar = `.site-header > .container { padding-block: 0; gap: 0; }
.site-header .site-nav { flex: 1 1 auto; }
/* Wide screens only: this rank would otherwise keep the narrow-screen menu open. */
@media (min-width: 769px) { .site-header .site-nav { display: flex; } }
.site-header .site-nav ul { flex-wrap: nowrap; gap: 0; }
`

// ownHeader lets the old classes lay out the header. Old menus hid themselves on
// narrow screens behind a button that is not migrated, so there the links scroll.
const ownHeader = `.site-header > .container { display: contents; }
.site-header .site-nav { flex: 1 1 auto; }
.site-header .site-nav ul { flex-wrap: nowrap; gap: 0; }
@media (max-width: 768px) {
header.site-header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; height: auto; row-gap: 0.5rem; padding-block: 0.75rem; background-color: inherit; }
.site-header .site-brand { order: 1; }
.site-header .header-extra { order: 2; margin-left: auto; }
.site-header .header-extra { display: flex; align-items: center; gap: 0.5rem; }
.site-header .menu-button { order: 3; }
.site-header .site-nav { order: 4; width: 100%; }
.site-header .site-nav ul { display: flex; flex-direction: column; gap: 0.75rem; padding-block: 0.5rem; }
}
`

// symbols puts the icons the old blog had in its markup back, in the site's own
// icon font, so only one icon font is loaded.
const symbols = `.meta time::before, .meta span::before, .back a::before, .more a::after, .terms p::before { font-family: "FONT"; font-weight: normal; font-style: normal; font-size: 1.2em; line-height: 1; letter-spacing: normal; text-transform: none; white-space: nowrap; vertical-align: -0.2em; margin-inline: 0 0.35em; }
.meta time::before { content: "calendar_today"; }
.meta span::before { content: "person"; }
.meta span.updated::before { content: "update"; }
.meta .updated time::before { content: none; }
.widget .meta time::before { content: none; }
.meta .updated time { margin-inline-start: 0.3em; }
.back a::before { content: "arrow_back"; }
.more a::after { content: "arrow_forward"; margin-inline: 0.35em 0; }
.terms p[data-taxonomy="category"]::before { content: "label"; }
.terms p[data-taxonomy="tag"]::before { content: "local_offer"; }
`

// menu is the button for narrow screens; the script is the base theme's.
const menu = `/* button.menu-button: Bootstrap and other resets set an appearance on [type=button] that a lone class cannot outrank. */
button.menu-button { appearance: none; -webkit-appearance: none; box-shadow: none; margin: 0; display: none; padding: 0.4rem 0.8rem; border: 1px solid BORDER; border-radius: 4px; background: none; color: inherit; font: inherit; cursor: pointer; }
@media (max-width: 768px) {
.has-menu .menu-button { display: inline-flex; }
.has-menu .site-nav { display: none; }
.has-menu .site-nav.open { display: block; flex-basis: 100%; order: 4; }
.has-menu .site-nav.open ul { display: flex; flex-direction: column; gap: 0.75rem; padding-block: 0.5rem; }
/* !important: the old header was sized by an id selector, which a class cannot outrank. */
.has-menu .site-header { height: auto !important; min-height: var(--nav-height, 0); }
.has-menu .site-header > .container { height: auto; padding-block: 0.75rem; row-gap: 0.5rem; }
.has-menu .site-header .header-extra { order: 2; margin-left: auto; }
.has-menu .site-header .menu-button { order: 3; }
.has-menu .site-header > .container { width: 100%; padding-inline: 1rem; column-gap: 0.75rem; }
.has-menu .site-header .site-brand { flex: 1 1 0; min-width: 0; margin: 0; }
.has-menu .site-header .site-brand img { max-width: 100%; height: auto; }
@media (max-width: 480px) {
.has-menu .site-header > .container { column-gap: 0.5rem; padding-inline: 0.75rem; }
.has-menu .site-header .header-extra > * { margin: 0; }
.has-menu .site-header .header-extra a, .has-menu .site-header .menu-button { padding: 0.35rem 0.7rem; font-size: 0.875rem; }
}
}
`

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

var navElement = regexp.MustCompile(`(?is)<(?:nav|header)\b[^>]*\bclass\s*=\s*["']([^"']+)["']`)

// fixedHeader reports whether the old menu was fixed in place: the first nav or
// header of the layout has a class that an old stylesheet gives position: fixed.
func (m *siteMigration) fixedHeader() bool {
	var found []byte
	for _, name := range []string{"header", "nav"} {
		data, err := m.old.ReadFile("partials/" + name + ".php")
		if err != nil {
			continue
		}
		if e := navElement.FindSubmatch(commentOnly.ReplaceAll(data, nil)); e != nil {
			found = e[1]
			break
		}
	}
	for _, class := range strings.Fields(string(found)) {
		rule := regexp.MustCompile(`(?m)(?:^|[},])\s*(?:nav|header)?\.` + regexp.QuoteMeta(class) + `\s*(?:,[^{}]*)?\{[^}]*\bposition\s*:\s*fixed`)
		for _, style := range m.styles {
			data, err := os.ReadFile(filepath.Join(m.work, "public", filepath.FromSlash(style)))
			if err == nil && rule.Match(cssComment.ReplaceAll(data, nil)) {
				return true
			}
		}
	}
	return false
}

// layoutPartials are replaced by the engine's own layout.
var layoutPartials = []string{"header", "nav", "meta", "head", "footer", "banner", "blog-header"}

// expand resolves URL constants, inlines content partials and removes all other PHP.
// It reports how many blocks of working PHP were removed.
func (m *siteMigration) expand(src []byte, depth int) ([]byte, int) {
	src = yearEcho.ReplaceAll(src, []byte("<pluma-year></pluma-year>"))
	src = urlEcho.ReplaceAll(src, []byte("${1}/"))
	removed := 0
	out := phpBlock.ReplaceAllFunc(src, func(block []byte) []byte {
		inner := comments.ReplaceAll(phpBlock.FindSubmatch(block)[1], nil)
		if found := include.FindAllSubmatch(inner, -1); found != nil && depth < 4 {
			var b bytes.Buffer
			for _, f := range found {
				name := string(f[1])
				if slices.Contains(layoutPartials, path.Base(name)) {
					continue
				}
				data, err := m.old.ReadFile("partials/" + name + ".php")
				if err != nil {
					removed++
					continue
				}
				if m.vars != nil {
					data = settle(data, m.vars) // what this page's own variables decide
				}
				if depth == 0 && m.pageTail(name, data) {
					continue // it belongs to the layout, not to this page's body
				}
				part, n := m.expand(data, depth+1)
				removed += n
				b.Write(part)
			}
			return b.Bytes()
		}
		if len(bytes.TrimSpace(inner)) == 0 {
			return nil
		}
		removed++
		return []byte("<!-- PHP removed by pluma migrate -->\n")
	})
	return out, removed
}

func (m *siteMigration) findPages(siteName string) error {
	return fs.WalkDir(m.old.FS(), "public", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p == "public/blog" || p == "public/assets" || strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if path.Ext(p) != ".php" {
			return nil
		}
		rel := strings.TrimPrefix(p, "public/")
		slug := strings.TrimSuffix(rel, ".php")
		url := "/" + slug
		if path.Base(slug) == "index" {
			slug = strings.TrimSuffix(strings.TrimSuffix(slug, "index"), "/")
			url = "/" + slug + "/"
			if slug == "" {
				slug, url = "home", "/"
			}
		} else {
			m.report.note("%s: the page is now at %s; add a redirect from /%s", p, url, rel)
		}
		return m.page(p, url, slug, siteName)
	})
}

func (m *siteMigration) page(file, address, slug, siteName string) error {
	src, err := m.old.ReadFile(file)
	if err != nil {
		return err
	}
	vars := map[string]string{}
	for _, f := range literal.FindAllSubmatch(src, -1) {
		if _, seen := vars[string(f[1])]; !seen {
			v := strings.NewReplacer(`\'`, `'`, `\"`, `"`, `\\`, `\`).Replace(string(f[2]) + string(f[3]))
			vars[string(f[1])] = html.UnescapeString(v)
		}
	}
	given := pageVariables(src)
	m.vars = given
	full, removed := m.expand(src, 0)
	m.vars = nil
	body, before := full, []byte(nil)
	if at := mainElement.FindSubmatchIndex(full); at != nil {
		before, body = full[:at[0]], full[at[2]:at[3]]
		// Calls to action and the like are often included after </main>.
		if after := bytes.TrimSpace(pageEnd.ReplaceAll(full[at[1]:], nil)); len(after) > 0 {
			body = slices.Concat(body, []byte("\n"), after, []byte("\n"))
		}
	}
	if len(bytes.TrimSpace(commentOnly.ReplaceAll(body, nil))) == 0 {
		m.report.note("%s: no HTML content; not migrated", file)
		return nil
	}
	p := &page{Title: vars["page_title"], Source: "content/pages/" + slug + ".html",
		Subtitle: vars["page_subtitle"], Desc: vars["meta_description"]}
	if p.Desc == "" {
		p.Desc = vars["page_description"]
	}
	// What the old header wrote for this page: styles that depend on its variables, and
	// the class it gave the body.
	if header, err := m.old.ReadFile("partials/header.php"); err == nil {
		settled := settle(header, given)
		p.headStyle = inlineStyles(settled)
		p.Body = bodyClass(settled)
	}
	if p.Title == "" {
		p.Title = vars["meta_title"]
	}
	if found := location.FindSubmatch([]byte("<loc>" + vars["meta_url"])); found != nil && m.metaURL == "" {
		m.metaURL = string(found[1]) + "/"
	}
	if p.Title == "" {
		p.Title = strings.ToUpper(path.Base(slug)[:1]) + strings.ReplaceAll(path.Base(slug)[1:], "-", " ")
		m.report.note("%s: no title found; using %q", address, p.Title)
	}
	if removed > 0 {
		m.report.note("%s: %d block(s) of PHP were removed; search the new files for \"PHP removed\"", address, removed)
	}

	// Inline styles and scripts move to files of the page's own.
	var css bytes.Buffer
	for _, s := range styleElement.FindAllSubmatch(full, -1) {
		css.Write(bytes.TrimSpace(s[1]))
		css.WriteString("\n")
	}
	if css.Len() > 0 {
		to := "/assets/pages/" + slug + ".css"
		if err := m.save("public"+to, css.Bytes()); err != nil {
			return err
		}
		p.Styles = []string{to}
	}
	if bytes.Contains(commentOnly.ReplaceAll(body, nil), []byte("<form")) {
		m.report.note("%s has a form, which will send nothing; define it in components.form and write <pluma-form name=\"...\"></pluma-form> in its place", address)
	}
	if err := m.pageScripts(p, body, slug, address); err != nil {
		return err
	}

	// Whatever came before <main> with a heading of its own is the page's hero.
	before = clean(before)
	if i := bytes.Index(before, []byte("<body")); i >= 0 {
		before = nil
	}
	if bytes.Contains(commentOnly.ReplaceAll(before, nil), []byte("<h1")) {
		p.Hero = "content/heroes/" + slug + ".html"
		if err := m.save(p.Hero, before); err != nil {
			return err
		}
	}
	body = clean(body)
	// Without a <main>, a first section that holds the page's h1 is its hero.
	if p.Hero == "" {
		if first, rest := firstSection(body); first != nil && bytes.Contains(first, []byte("<h1")) {
			p.Hero = "content/heroes/" + slug + ".html"
			if err := m.save(p.Hero, first); err != nil {
				return err
			}
			body = rest
		}
	}
	if bytes.Contains(commentOnly.ReplaceAll(body, nil), []byte("<h1")) {
		m.report.note("%s: the body has an h1; the page already gets one, so remove it or move it into a hero", address)
	}
	if err := m.save(p.Source, wrapLoose(body)); err != nil {
		return err
	}
	if siteName != "" {
		for _, sep := range []string{" - ", " — ", " | "} {
			p.Title = strings.TrimPrefix(strings.TrimSuffix(p.Title, sep+siteName), siteName+sep)
		}
	}
	for other, q := range m.pages {
		if q.Title == p.Title {
			m.report.note("%s and %s have the same title %q", other, address, p.Title)
			break
		}
	}
	m.pages[address] = p
	m.order = append(m.order, address)
	if address == "/" {
		m.order = append([]string{"/"}, m.order[:len(m.order)-1]...)
	}
	return nil
}

func clean(b []byte) []byte {
	b = styleElement.ReplaceAll(b, nil)
	b = scriptTag.ReplaceAll(b, nil)
	return append(bytes.TrimSpace(b), '\n')
}

var void = []string{"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "source", "track", "wbr"}

// wrapLoose puts content that sits between top-level sections into sections of its
// own, because a body must not mix the two. A body without sections is left alone.
func wrapLoose(src []byte) []byte {
	type span struct {
		start, end int
		section    bool
	}
	var spans []span
	z := tokens.NewTokenizer(bytes.NewReader(src))
	at, depth, sections := 0, 0, 0
	for {
		tt := z.Next()
		if tt == tokens.ErrorToken {
			break
		}
		start := at
		at += len(z.Raw())
		name, _ := z.TagName()
		tag := string(name)
		switch {
		case depth > 0:
			spans[len(spans)-1].end = at
		case tt == tokens.StartTagToken || tt == tokens.SelfClosingTagToken:
			spans = append(spans, span{start, at, tag == "section"})
			if tag == "section" {
				sections++
			}
		case tt == tokens.TextToken && len(bytes.TrimSpace(src[start:at])) > 0:
			spans = append(spans, span{start, at, false})
		}
		switch {
		case tt == tokens.StartTagToken && !slices.Contains(void, tag):
			depth++
		case tt == tokens.EndTagToken && depth > 0:
			depth--
		}
	}
	if sections == 0 || depth != 0 {
		return src
	}
	var out bytes.Buffer
	last := 0
	for i := 0; i < len(spans); i++ {
		if spans[i].section {
			continue
		}
		j := i
		for j+1 < len(spans) && !spans[j+1].section {
			j++
		}
		out.Write(src[last:spans[i].start])
		out.WriteString("<section>\n")
		out.Write(src[spans[i].start:spans[j].end])
		out.WriteString("\n</section>")
		last, i = spans[j].end, j
	}
	out.Write(src[last:])
	return out.Bytes()
}

var external = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]+)?/[^\s"'<>]*$`)

// assetTypes are the files that may be served as they are.
var assetTypes = append([]string{".css", ".js", ".ico", ".woff", ".woff2", ".ttf", ".otf", ".webmanifest", ".json"}, media...)

// copyAssets keeps public/assets at the same paths, so references keep working,
// and finds the stylesheets and scripts the old layout loaded.
func (m *siteMigration) copyAssets() error {
	err := fs.WalkDir(m.old.FS(), "public/assets", func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == "public/assets" {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") ||
			!slices.Contains(assetTypes, strings.ToLower(path.Ext(p))) {
			return nil
		}
		if _, err := os.Stat(filepath.Join(m.work, filepath.FromSlash(p))); err == nil {
			m.report.note("%s has the same name as a new theme file and was not copied", p)
			return nil
		}
		data, err := m.old.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.EqualFold(path.Ext(p), ".css") {
			m.ownBorder = m.ownBorder || regexp.MustCompile(`--border\s*:`).Match(data)
			if mapped := m.shellSelectors(data); !bytes.Equal(mapped, data) {
				m.report.note("%s styled the old header's inner wrapper or footer id; those selectors now name the standard header container and footer", p)
				data = mapped
			}
			// With the old blog component, a standard article class in the old styles
			// belonged to something else, and would now restyle every post.
			if m.oldBlog {
				data = m.renameClashes(data)
			}
			// Only a site that had the old blog component styled its classes.
			if mapped := bloggerClasses(data); m.oldBlog && !bytes.Equal(mapped, data) {
				m.report.note("%s styled the old blog's classes; its selectors were rewritten to the standard ones", p)
				data = mapped
			}
		}
		return m.save(p, data)
	})
	if err != nil {
		return err
	}
	if data, err := m.old.ReadFile("public/favicon.svg"); err == nil {
		if err := m.save("public/assets/favicon.svg", data); err != nil {
			return err
		}
	}
	var layout []byte
	for _, name := range append([]string{"header", "meta", "footer"}, m.tailNames...) {
		if data, err := m.old.ReadFile("partials/" + name + ".php"); err == nil {
			layout = append(layout, urlEcho.ReplaceAll(data, []byte("${1}/"))...)
		}
	}
	local := func(ref string) string {
		u, err := url.Parse(strings.TrimSpace(ref))
		if err != nil || u.Scheme != "" || u.Host != "" || strings.Contains(ref, "<?") {
			return ""
		}
		p := "/" + strings.TrimPrefix(u.Path, "/")
		if _, err := os.Stat(filepath.Join(m.work, "public", filepath.FromSlash(p))); err != nil || !strings.HasPrefix(p, "/assets/") {
			return ""
		}
		return p
	}
	add := func(list *[]string, kind, ref string) {
		if p := local(ref); p != "" {
			if !slices.Contains(*list, p) {
				*list = append(*list, p)
			}
		} else {
			m.report.note("the old layout loads a %s that was not migrated: %s", kind, strings.SplitN(ref, "?", 2)[0])
		}
	}
	layout = commentOnly.ReplaceAll(layout, nil)
	m.findAnalytics(layout)
	if found := themeColor.FindSubmatch(layout); found != nil {
		m.theme = string(found[1])
	}
	if found := shareImage.FindSubmatch(layout); found != nil {
		if src := local(string(found[1])); src != "" {
			alt := m.siteName
			if a := shareAlt.FindSubmatch(layout); a != nil {
				alt = string(a[1])
			}
			m.image = map[string]string{"src": src, "alt": alt}
		}
	}
	for _, link := range stylesheet.FindAll(layout, -1) {
		if h := hrefAttr.FindSubmatch(link); h != nil {
			ref := html.UnescapeString(string(h[1]))
			if !external.MatchString(ref) {
				add(&m.styles, "stylesheet", ref)
			} else if !slices.Contains(m.styles, ref) {
				m.styles = append(m.styles, ref)
				u, _ := url.Parse(ref)
				note := "the site loads stylesheets from " + u.Host + "; visitors' browsers will contact it"
				if !slices.Contains(m.report.Notes, note) {
					m.report.note("%s", note)
				}
			}
		}
	}
	for _, s := range scriptTag.FindAllSubmatch(layout, -1) {
		if src := sourceAttr.FindSubmatch(s[1]); src != nil {
			if !googleID.Match(src[1]) {
				add(&m.scripts, "script", string(src[1]))
			}
		}
	}
	return nil
}

var (
	actionClass = regexp.MustCompile(`(?i)class\s*=\s*["'][^"']*(?:cta|\bbtn\b)`)
	classValue  = regexp.MustCompile(`(?i)class\s*=\s*["']([^"']*)["']`)
	currentAttr = regexp.MustCompile(`\s+aria-current\s*=\s*["'][^"']*["']`)
)

// headerParts keeps the old logo and action link as fragments of the header.
func (m *siteMigration) headerParts(siteName string) (map[string]any, error) {
	parts := map[string]any{}
	data, err := m.old.ReadFile("partials/nav.php")
	if err != nil {
		return parts, nil
	}
	data = plainMarkup(data)
	for _, a := range anchor.FindAllSubmatch(data, -1) {
		opening := a[0][:bytes.IndexByte(a[0], '>')+1]
		key, fragment := "", []byte(nil)
		switch {
		case brandClass.Match(opening):
			inner := bytes.TrimSpace(a[2])
			if bytes.Contains(inner, []byte("<?")) || string(inner) == siteName || len(inner) == 0 {
				continue
			}
			// The old class goes along, so the old logo styles still apply.
			class := ""
			if c := classValue.FindSubmatch(opening); c != nil {
				class = fmt.Sprintf(" class=%q", c[1])
			}
			key, fragment = "brand", fmt.Appendf(nil, "<span%s>%s</span>\n", class, inner)
		case actionClass.Match(opening) && !bytes.Contains(a[0], []byte("<?")):
			key, fragment = "extra", append(currentAttr.ReplaceAll(bytes.Clone(a[0]), nil), '\n')
		default:
			continue
		}
		if _, done := parts[key]; done {
			continue
		}
		name := "content/header/" + key + ".html"
		if err := m.save(name, fragment); err != nil {
			return nil, err
		}
		parts[key] = name
	}
	// A button that switches the old site's light and dark styles. Its own script
	// finds it by id, so it is kept as it was, before the other header extras.
	if button := schemeButton.Find(data); button != nil && !bytes.Contains(button, []byte("<?")) {
		const name = "content/header/extra.html"
		fragment := append(bytes.Clone(button), '\n')
		if old, done := parts["extra"]; done {
			previous, err := os.ReadFile(filepath.Join(m.work, old.(string)))
			if err != nil {
				return nil, err
			}
			fragment = append(fragment, previous...)
		}
		parts["extra"] = name
		if err := m.save(name, fragment); err != nil {
			return nil, err
		}
		m.report.note("the old site's own light and dark button was kept in the header; its script still switches the styles. A new site uses colorScheme in site.json instead")
	}
	return parts, nil
}

var schemeButton = regexp.MustCompile(`(?is)<button\b[^>]*\bid\s*=\s*["'][^"']*(?:theme|scheme|dark)[^"']*["'][^>]*>.*?</button>`)

var yearEcho = regexp.MustCompile(`<\?(?:php\s+echo|=)\s*date\(\s*["']Y["']\s*\)\s*;?\s*\?>`)

var (
	menuList  = regexp.MustCompile(`(?is)<ul\b[^>]*>`)
	menuOpen  = regexp.MustCompile(`(?is)<(?:nav|header)\b[^>]*>`)
	footerTag = regexp.MustCompile(`(?is)<footer\b[^>]*>`)
	idValue   = regexp.MustCompile(`(?i)\sid\s*=\s*["']([A-Za-z][A-Za-z0-9_-]*)["']`)
	className = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
)

// classesOf lists the usable class names of an opening tag.
func classesOf(tag []byte) []string {
	found := classValue.FindSubmatch(tag)
	if found == nil {
		return nil
	}
	return slices.DeleteFunc(strings.Fields(string(found[1])), func(c string) bool { return !className.MatchString(c) })
}

// ownHooks keeps the classes and id of the old menu, so that the old styles and
// scripts still find it.
func (m *siteMigration) ownHooks(header map[string]any) {
	data, err := m.old.ReadFile("partials/nav.php")
	if err != nil {
		return
	}
	data = plainMarkup(data)
	set := func(key string, classes []string) {
		if len(classes) > 0 {
			header[key] = strings.Join(classes, " ")
		}
	}
	if tag := menuOpen.Find(data); tag != nil {
		set("class", classesOf(tag))
		if id := idValue.FindSubmatch(tag); id != nil && string(id[1]) != "main" {
			header["id"] = string(id[1])
		}
	}
	set("menuClass", classesOf(menuList.Find(data)))
	// Only classes that every menu link has.
	var common []string
	first := true
	// The links of the menu list; a mobile menu beside it styles its own.
	menu := data
	if at := menuList.FindIndex(data); at != nil {
		menu, _, _ = bytes.Cut(data[at[1]:], []byte("</ul>"))
	}
	for _, a := range anchor.FindAllSubmatch(menu, -1) {
		opening := a[0][:bytes.IndexByte(a[0], '>')+1]
		if brandClass.Match(opening) || actionClass.Match(opening) {
			continue
		}
		classes := classesOf(opening)
		if first {
			common, first = classes, false
			continue
		}
		common = slices.DeleteFunc(common, func(c string) bool { return !slices.Contains(classes, c) })
	}
	set("linkClass", common)
}

// footerParts keeps the old footer's classes and what followed it, such as a
// button back to the top.
func (m *siteMigration) footerParts() (map[string]any, error) {
	parts := map[string]any{}
	var rest []byte
	if data, err := m.old.ReadFile("partials/footer.php"); err == nil {
		out, _ := m.expand(data, 1)
		if classes := classesOf(footerTag.Find(out)); len(classes) > 0 {
			parts["class"] = strings.Join(classes, " ")
		}
		if end := bytes.LastIndex(bytes.ToLower(out), []byte("</footer>")); end >= 0 {
			rest = clean(commentOnly.ReplaceAll(pageEnd.ReplaceAll(out[end+len("</footer>"):], nil), nil))
			rest = bytes.TrimSpace(bytes.ReplaceAll(rest, []byte("<!-- PHP removed by pluma migrate -->"), nil))
		}
	}
	// Buttons that pages included after their content, such as one back to the top.
	rest = bytes.TrimSpace(append(rest, m.tail...))
	if len(rest) == 0 {
		return parts, nil
	}
	const name = "content/footer/extra.html"
	parts["extra"] = name
	return parts, m.save(name, append(rest, '\n'))
}

var brandClass = regexp.MustCompile(`(?i)class\s*=\s*["'][^"']*(logo|brand)`)

type navLink struct {
	Href  string `json:"href"`
	Label string `json:"label,omitempty"`
}

// navigation keeps the old menu's links to things that now exist.
func (m *siteMigration) navigation(hasBlog bool) []navLink {
	var links []navLink
	seen := map[string]bool{}
	data, _ := m.old.ReadFile("partials/nav.php")
	data = plainMarkup(data)
	for _, a := range anchor.FindAllSubmatch(data, -1) {
		target, part, _ := strings.Cut(string(a[1]), "#")
		href := "/" + strings.Trim(target, "/") + "/"
		if href == "//" {
			href = "/"
		}
		if opening := a[0][:bytes.IndexByte(a[0], '>')+1]; brandClass.Match(opening) || actionClass.Match(opening) {
			continue // these become header fragments
		}
		p := m.pages[href]
		blog := hasBlog && href == "/blog/"
		full := href
		if part != "" {
			full += "#" + part
		}
		local := strings.HasPrefix(string(a[1]), "/") || strings.HasPrefix(string(a[1]), "#") && part != ""
		if !local || seen[full] || p == nil && !blog {
			continue
		}
		seen[full] = true
		label := strings.Join(strings.Fields(html.UnescapeString(string(anyTag.ReplaceAll(a[2], nil)))), " ")
		if blog && label == "Blog" || p != nil && label == p.Title {
			label = ""
		}
		if part != "" {
			// A link to part of a page has no title to inherit.
			label = strings.Join(strings.Fields(html.UnescapeString(string(anyTag.ReplaceAll(a[2], nil)))), " ")
		}
		links = append(links, navLink{full, label})
	}
	if len(links) > 0 {
		return links
	}
	for _, u := range m.order {
		links = append(links, navLink{Href: u})
	}
	if hasBlog {
		links = append(links, navLink{Href: "/blog/"})
	}
	m.report.note("no menu was found; the navigation lists every page")
	return links
}

var footerElement = regexp.MustCompile(`(?is)<footer\b[^>]*>(.*)</footer>`)

// footer turns the old footer into a footer widget.
func (m *siteMigration) footer() (bool, error) {
	data, err := m.old.ReadFile("partials/footer.php")
	if err != nil {
		return false, nil
	}
	out, removed := m.expand(data, 1)
	found := footerElement.FindSubmatch(out)
	if found == nil {
		m.report.note("partials/footer.php has no footer element; the footer was not migrated")
		return false, nil
	}
	if removed > 0 {
		m.report.note("footer: PHP was removed; check content/widgets/footer.html")
	}
	return true, m.save("content/widgets/footer.html", clean(found[1]))
}

// bloggerClass pairs a class of the old Blogger component with the standard
// selector that matches the same part of the engine's markup. Longer ones first.
var bloggerPairs = []struct{ old, now string }{
	{".post-footer .post-category", `.terms [data-taxonomy="category"]`},
	{".post-footer .post-tags", `.terms [data-taxonomy="tag"]`},
	{".post-footer .category-link", `.terms [data-taxonomy="category"] a`},
	{".post-footer .post-tag", `.terms [data-taxonomy="tag"] a`},
	{".post-footer > .back-link", ".back a"},
	{".post-footer .back-link", ".back a"},
	{".widget-categories .widget-list-item", `.widget.term-list[data-taxonomy="category"] li`},
	{".widget-recent-posts .widget-list-item", ".widget.recent li"},
	{".widget-recent-posts .widget-meta", ".widget.recent .meta"},
	{".widget-meta", ".widget .meta"},
	{".widget-list-item + .widget-list-item", `:is(.widget.recent, .widget.term-list[data-taxonomy="category"]) li + li`},
	{".pagination .active .page-link", ".pagination a[aria-current]"},
	{".pagination .disabled .page-link", ".pagination a.disabled"},
	{".pagination .page-link", ".pagination a"},
	{".blog-pagination .page-item.active .page-link", ".pagination a[aria-current]"},
	{".blog-pagination .page-item.disabled .page-link", ".pagination a.disabled"},
	{".page-item.active .page-link", ".pagination a[aria-current]"},
	{".page-item.disabled .page-link", ".pagination a.disabled"},
	{".blog-pagination .pagination", ".pagination ul"},
	{".blog-pagination .page-item", ".pagination li"},
	{".blog-pagination .page-link", ".pagination a"},
	{".post-header h2", ":is(.article-header h1, .collection-item h2)"},
	{".blog-pagination", ".pagination"},
	{".excerpt-post-title", ".collection-item h2"},
	{".excerpt-post-inner", ".collection-item"},
	{".excerpt-post", ".collection-item"},
	{".post-header", ".article-header"},
	{".post-subtitle", ".subtitle"},
	{".post-title", ".article-header h1"},
	{".post-link", ".collection-item h2 a"},
	{".post-meta-item", ".meta span"},
	{".post-meta", ".meta"},
	{".post-excerpt", ".collection-item > p:not(.meta, .subtitle)"},
	{".post-content", ".article-body"},
	{".post-footer", ".terms"},
	{".post-category", `.terms [data-taxonomy="category"]`},
	{".post-tags", `.terms [data-taxonomy="tag"]`},
	{".category-link", `.terms [data-taxonomy="category"] a`},
	{".post-tag", `.terms [data-taxonomy="tag"] a`},
	{".read-more-link", ".more a"},
	{".back-link", ".back a"},
	// The old card held the article. The engine's article spans the page, so the card is
	// its container, or the article itself where widgets sit beside it.
	{".blog-article", ":is(.article > .container, .with-sidebar > .article)"},
	{".blog-layout", ".with-sidebar.trailing"},
	{".blog-wrap", ".with-sidebar.trailing"},
	{".blog-grid", ".with-sidebar.trailing"},
	{".blog-content", ".collection"},
	{".blog-posts", ".collection"},
	{".blog-sidebar", ".sidebar"},
	{".widget-list-item", `:is(.widget.recent, .widget.term-list[data-taxonomy="category"]) li`},
	{".widget-list", `:is(.widget.recent, .widget.term-list[data-taxonomy="category"]) ul`},
	{".widget-title", ".widget h2"},
	{".widget-count", ".widget .count"},
	{".widget-categories", `.widget.term-list[data-taxonomy="category"]`},
	{".widget-tag-cloud", `.widget.term-list[data-taxonomy="tag"]`},
	{".widget-recent-posts", ".widget.recent"},
	{".widget-tags", `.widget.term-list[data-taxonomy="tag"] ul`},
	{".widget-tag", `.widget.term-list[data-taxonomy="tag"] li a`},
	{".banner-title", ".banner h1"},
	{".banner-subtitle", ".banner .subtitle"},
	{".banner-bg", ".banner::before"},
	{".banner-grid", ".banner::before"},
	{".blog-widgets-grid", ".after .widgets"},
	{".blog-widgets-row", ".after"},
	{".page-item", ".pagination li"},
	{".page-link", ".pagination a"},
}

var (
	selectorPrelude = regexp.MustCompile(`[^{}]+\{`)
	bloggerRules    = func() []*regexp.Regexp {
		var rules []*regexp.Regexp
		for _, c := range bloggerPairs {
			rules = append(rules, regexp.MustCompile(regexp.QuoteMeta(c.old)+`([^A-Za-z0-9_-]|$)`))
		}
		return rules
	}()
)

// bloggerClasses rewrites the selectors that name the old blog's classes. The
// engine's markup has its own class names (CLASS-SPEC.md), so without this the
// old blog styles would match nothing.
func bloggerClasses(css []byte) []byte {
	out := selectorPrelude.ReplaceAllFunc(css, func(prelude []byte) []byte {
		text := string(prelude)
		if strings.HasPrefix(strings.TrimSpace(text), "@") {
			return prelude
		}
		for i, rule := range bloggerRules {
			text = rule.ReplaceAllString(text, strings.ReplaceAll(bloggerPairs[i].now, "$", "$$")+"${1}")
		}
		return []byte(text)
	})
	if bytes.Contains(css, []byte(".banner-bg")) || bytes.Contains(css, []byte(".banner-grid")) {
		// The old banner's decoration was two empty elements. It is now the banner's
		// ::before, kept behind the heading.
		out = append(out, "\n.banner { isolation: isolate; }\n.banner::before { content: \"\"; z-index: -1; }\n"...)
	}
	return out
}

var (
	blogHeading  = regexp.MustCompile(`(?is)<header\b[^>]*>\s*<h1[^>]*>([^<?]*)</h1>\s*(?:<p[^>]*>([^<?]*)</p>)?`)
	collapseText = regexp.MustCompile(`\s+`)
)

// blogBanner keeps the heading and lead of the old blog index, when they were plain text.
func (m *siteMigration) blogBanner(blog *jsonfile.Object) error {
	data, err := m.old.ReadFile("partials/blog-index.php")
	if err != nil {
		return nil
	}
	found := blogHeading.FindSubmatch(data)
	if found == nil {
		return nil
	}
	text := func(b []byte) string {
		return strings.TrimSpace(collapseText.ReplaceAllString(html.UnescapeString(string(b)), " "))
	}
	banner := map[string]string{}
	if title := text(found[1]); title != "" && title != "Blog" {
		banner["title"] = title
	}
	if lead := text(found[2]); lead != "" {
		banner["subtitle"] = lead
	}
	if len(banner) == 0 {
		return nil
	}
	return blog.Put("banner", banner)
}

// contentMentions reports whether any migrated page or fragment contains the text.
func (m *siteMigration) contentMentions(text string) bool {
	found := false
	filepath.WalkDir(filepath.Join(m.work, "content"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !found {
			if data, err := os.ReadFile(p); err == nil && bytes.Contains(data, []byte(text)) {
				found = true
			}
		}
		return nil
	})
	return found
}

var sectionTag = regexp.MustCompile(`(?i)<(/?)section\b[^>]*>`)

// firstSection splits off the section a body starts with, counting nested sections.
// It returns nil when the body does not start with one.
func firstSection(body []byte) (first, rest []byte) {
	depth := 0
	start := -1
	for _, tag := range sectionTag.FindAllSubmatchIndex(body, -1) {
		if start < 0 {
			if len(bytes.TrimSpace(commentOnly.ReplaceAll(body[:tag[0]], nil))) > 0 || tag[2] != tag[3] {
				return nil, body
			}
			start = tag[0]
		}
		if tag[2] == tag[3] {
			depth++
		} else if depth--; depth == 0 {
			return bytes.TrimSpace(body[start:tag[1]]), bytes.TrimSpace(append(append([]byte{}, body[:start]...), body[tag[1]:]...))
		}
	}
	return nil, body
}

var (
	navWrapper = regexp.MustCompile(`(?is)<nav\b[^>]*>\s*(?:<!--.*?-->\s*)*<div\b[^>]*\sclass\s*=\s*["']([A-Za-z][A-Za-z0-9_-]*)`)
	footerID   = regexp.MustCompile(`(?is)<footer\b[^>]*\sid\s*=\s*["']([A-Za-z][A-Za-z0-9_-]*)`)
)

// shellSelectors points the old styles of the header's inner wrapper and of the
// footer's id at the elements the engine renders in their place: the header's
// container and the site footer. The old markup's own wrapper does not exist now.
func (m *siteMigration) shellSelectors(css []byte) []byte {
	now := map[string]string{}
	if nav, err := m.old.ReadFile("partials/nav.php"); err == nil {
		if found := navWrapper.FindSubmatch(nav); found != nil && !strings.HasPrefix(string(found[1]), "container") {
			now["."+string(found[1])] = ".site-header > .container"
		}
	}
	if footer, err := m.old.ReadFile("partials/footer.php"); err == nil {
		if found := footerID.FindSubmatch(footer); found != nil {
			now["#"+string(found[1])] = ".site-footer"
		}
	}
	if len(now) == 0 {
		return css
	}
	return selectorPrelude.ReplaceAllFunc(css, func(prelude []byte) []byte {
		text := string(prelude)
		if strings.HasPrefix(strings.TrimSpace(text), "@") {
			return prelude
		}
		for old, replacement := range now {
			text = regexp.MustCompile(regexp.QuoteMeta(old)+`([^A-Za-z0-9_-]|$)`).ReplaceAllString(text, replacement+"${1}")
		}
		return []byte(text)
	})
}

// plainMarkup reads a partial for the tags it holds: addresses the site is rooted at are
// settled, and other PHP, such as a class chosen at run time, is dropped so that it cannot
// end a tag early.
func plainMarkup(data []byte) []byte {
	data = commentOnly.ReplaceAll(urlEcho.ReplaceAll(data, []byte("${1}/")), nil)
	return phpBlock.ReplaceAll(data, nil)
}

var (
	styleBlock    = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	relativeAsset = regexp.MustCompile(`url\(\s*(['"]?)(?:\./)?assets/`)
	bodyTag       = regexp.MustCompile(`(?is)<body\b[^>]*\sclass\s*=\s*["']([^"']*)["']`)
)

// inlineStyles collects the style elements of a settled header as one stylesheet.
func inlineStyles(header []byte) string {
	var css []string
	for _, s := range styleBlock.FindAllSubmatch(header, -1) {
		if text := strings.TrimSpace(string(s[1])); text != "" && !strings.Contains(text, "<?") {
			// Relative to the stylesheet, which sits in /assets/css/ or /assets/pages/, so the
			// images are found wherever the site is served from.
			css = append(css, relativeAsset.ReplaceAllString(text, "url(${1}../"))
		}
	}
	return strings.Join(css, "\n")
}

// bodyClass is the class the settled header gave the body, if any.
func bodyClass(header []byte) string {
	found := bodyTag.FindSubmatch(header)
	if found == nil {
		return ""
	}
	classes := slices.DeleteFunc(strings.Fields(string(found[1])), func(c string) bool { return !className.MatchString(c) })
	return strings.Join(classes, " ")
}

// headStyles gives the styles the old header wrote to the pages. Most pages share one
// version; it becomes a stylesheet for the whole site. A page that differs gets its own,
// which loads after it.
func (m *siteMigration) headStyles() error {
	count := map[string]int{}
	shared := ""
	for _, u := range m.order {
		if css := m.pages[u].headStyle; css != "" {
			if count[css]++; count[css] > count[shared] {
				shared = css
			}
		}
	}
	if shared == "" {
		return nil
	}
	const name = "/assets/css/header-styles.css"
	if err := m.save("public"+name, []byte(shared+"\n")); err != nil {
		return err
	}
	m.headSheet = name
	m.report.note("the old header wrote styles that depend on each page's variables; they are in %s, with a stylesheet of its own for each page that differs", name)
	for _, u := range m.order {
		p := m.pages[u]
		if p.headStyle == "" || p.headStyle == shared {
			continue
		}
		own := "/assets/pages/" + strings.TrimSuffix(path.Base(p.Source), ".html") + "-header.css"
		if err := m.save("public"+own, []byte(p.headStyle+"\n")); err != nil {
			return err
		}
		p.Styles = append(p.Styles, own)
	}
	return nil
}

// navWrapper is the class of the element the old menu held inside its nav, if any.
func (m *siteMigration) navWrapper() string {
	if nav, err := m.old.ReadFile("partials/nav.php"); err == nil {
		if found := navWrapper.FindSubmatch(nav); found != nil {
			return string(found[1])
		}
	}
	return ""
}

var lonelyButton = regexp.MustCompile(`(?is)^\s*<button\b.*</button>\s*$`)

// pageTail takes a partial that closes the page, or is only a button, out of the pages'
// bodies. The first holds the page's scripts and </body></html>; its scripts are read with
// the rest of the layout. The button, such as one back to the top, goes to the footer.
func (m *siteMigration) pageTail(name string, data []byte) bool {
	text := plainMarkup(data)
	switch {
	case bytes.Contains(bytes.ToLower(text), []byte("</body>")) || bytes.Contains(bytes.ToLower(text), []byte("</html>")):
		if !slices.Contains(m.tailNames, name) {
			m.tailNames = append(m.tailNames, name)
		}
		return true
	case lonelyButton.Match(bytes.TrimSpace(text)):
		if !bytes.Contains(m.tail, bytes.TrimSpace(text)) {
			m.tail = append(append(m.tail, '\n'), bytes.TrimSpace(text)...)
		}
		return true
	}
	return false
}
