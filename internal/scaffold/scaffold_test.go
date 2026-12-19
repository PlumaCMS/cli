package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PlumaCMS/cli/internal/validate"
)

var day = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

func valid(t *testing.T, dir string) {
	t.Helper()
	f, err := validate.Site(dir, day)
	if err != nil || len(f) != 0 {
		t.Fatalf("not valid: %v %+v", err, f)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newSite(t *testing.T, o SiteOptions) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	if _, err := Site(dir, o); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Everything the commands generate must pass validation.
func TestCreatedSiteIsValid(t *testing.T) {
	for _, author := range []string{"", "A"} {
		dir := newSite(t, SiteOptions{Name: "N <&>", Description: "D <script>", URL: "https://example.com/sub", Author: author})
		valid(t, dir)
		if _, err := Page(dir, PageOptions{URL: "about", Title: "About", Nav: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := Page(dir, PageOptions{URL: "/docs/install/", Title: "Install", Description: "How", Draft: true}); err != nil {
			t.Fatal(err)
		}
		for _, title := range []string{"Hello World", "What's Next?"} {
			if _, err := Post(dir, PostOptions{Title: title, Collection: "blog", Date: day}); err != nil {
				t.Fatal(err)
			}
		}
		valid(t, dir)
		index := read(t, dir, "content/blog/index.json")
		if !strings.Contains(index, `"whats-next"`) || strings.Index(index, "hello-world") > strings.Index(index, "whats-next") {
			t.Errorf("unexpected index:\n%s", index)
		}
	}
}

func TestRefusals(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D"})
	if _, err := Post(dir, PostOptions{Title: "One", Collection: "blog", Date: day}); err != nil {
		t.Fatal(err)
	}
	before := read(t, dir, "site.json")
	for _, url := range []string{"/", "/blog/", "/blog/one", "../x", "/A/", "/a//b/", "/a/../b/"} {
		if _, err := Page(dir, PageOptions{URL: url, Title: "T"}); err == nil {
			t.Errorf("page %q should be refused", url)
		}
	}
	for _, o := range []PostOptions{{Title: "One"}, {Title: "???"}, {Title: "T", Slug: "../x"}, {Title: "T", Collection: "no"}} {
		if o.Collection == "" {
			o.Collection = "blog"
		}
		o.Date = day
		if _, err := Post(dir, o); err == nil {
			t.Errorf("post %+v should be refused", o)
		}
	}
	if read(t, dir, "site.json") != before {
		t.Error("a refused command changed site.json")
	}
	if _, err := Site(dir, SiteOptions{Name: "N", Description: "D"}); err == nil {
		t.Error("a non-empty directory must be refused")
	}
}

func TestExistingBodyIsKept(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D"})
	stray := filepath.Join(dir, "content/pages/about.html")
	if err := os.WriteFile(stray, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := read(t, dir, "site.json")
	if _, err := Page(dir, PageOptions{URL: "/about/", Title: "About"}); err == nil {
		t.Fatal("must not overwrite")
	}
	if read(t, dir, "content/pages/about.html") != "mine" || read(t, dir, "site.json") != before {
		t.Error("files changed")
	}
}

func TestEditKeepsOrderAndIndent(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D"})
	custom := "{\n\t\"pages\": {},\n\t\"name\": \"N <b>\",\n\t\"zeta\": 1.50\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Page(dir, PageOptions{URL: "/a/", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	got := read(t, dir, "site.json")
	if !strings.HasPrefix(got, "{\n\t\"pages\": {\n\t\t\"/a/\"") || !strings.Contains(got, "\"N <b>\",\n\t\"zeta\": 1.50") {
		t.Errorf("order or formatting lost:\n%s", got)
	}
}

func TestPostTerms(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D"})
	post := func(title string, create bool, terms ...Term) error {
		_, err := Post(dir, PostOptions{Title: title, Collection: "blog", Date: day, Terms: terms, NewTerms: create})
		return err
	}
	before := read(t, dir, "site.json")
	if err := post("A", false, Term{"tag", "Git"}); err == nil {
		t.Fatal("an undeclared term needs --new-terms")
	}
	if err := post("A", true, Term{"colour", "red"}); err == nil {
		t.Fatal("an unknown taxonomy must be refused")
	}
	if read(t, dir, "site.json") != before {
		t.Fatal("a refused post changed site.json")
	}
	if err := post("A", true, Term{"tag", "DevOps"}, Term{"category", "Product News"}); err != nil {
		t.Fatal(err)
	}
	// Later posts reuse the term however it is typed.
	if err := post("B", false, Term{"tag", "devops"}, Term{"tag", "DEVOPS"}); err != nil {
		t.Fatal(err)
	}
	if err := post("C", true, Term{"tag", "devops!"}); err == nil {
		t.Fatal("a second term with the same slug must be refused")
	}
	valid(t, dir)
	site := read(t, dir, "site.json")
	if strings.Count(site, "DevOps") != 1 || !strings.Contains(site, `"product-news": "Product News"`) {
		t.Errorf("unexpected terms:\n%s", site)
	}
	if _, err := Page(dir, PageOptions{URL: "/blog/tag/devops/", Title: "T"}); err == nil {
		t.Error("a term page URL is taken")
	}
}

func TestDocsEntries(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D"})
	site := strings.Replace(read(t, dir, "site.json"), `"blog": {`, `"docs": {"path": "/docs/", "title": "Docs", "layout": "docs", "index": "content/docs/index.json"},
    "blog": {`, 1)
	for name, data := range map[string]string{"site.json": site, "content/docs/index.json": "{}"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	five := 5
	for _, o := range []PostOptions{{Title: "Install"}, {Title: "Use"}, {Title: "Intro", Order: &five}} {
		o.Collection, o.Date = "docs", day
		if _, err := Post(dir, o); err != nil {
			t.Fatal(err)
		}
	}
	valid(t, dir)
	index := read(t, dir, "content/docs/index.json")
	for _, want := range []string{`"order": 10`, `"order": 20`, `"order": 5`, `"source": "install.html"`} {
		if !strings.Contains(index, want) {
			t.Errorf("missing %s:\n%s", want, index)
		}
	}
	if strings.Contains(index, "published") {
		t.Errorf("docs need no date:\n%s", index)
	}
	if _, err := Post(dir, PostOptions{Title: "X", Collection: "blog", Date: day, Order: &five}); err == nil {
		t.Error("a blog has no order")
	}
}

func TestEngineSite(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "My Site!", Description: "D", Engine: "php"})
	manifest := read(t, dir, "composer.json")
	for _, want := range []string{`"pluma-site/my-site"`, `"plumacms/engine-php": "*"`, "git@github.com:PlumaCMS/PHP.git"} {
		if !strings.Contains(manifest, want) {
			t.Errorf("composer.json lacks %q:\n%s", want, manifest)
		}
	}
	entry := read(t, dir, "public/index.php")
	if !strings.Contains(entry, "vendor/autoload.php") || !strings.Contains(entry, "Entry::run(dirname(__DIR__))") || strings.Contains(entry, "/Users/") {
		t.Errorf("entry point:\n%s", entry)
	}
	if ignore := read(t, dir, ".gitignore"); !strings.Contains(ignore, "/vendor/") {
		t.Errorf("vendor is not ignored:\n%s", ignore)
	}
	// Only the missing lock file is reported, until composer install has run.
	found, err := validate.Site(dir, day)
	if err != nil || len(found) != 1 || found[0].Rule != "DST-3" {
		t.Errorf("findings: %+v %v", found, err)
	}
	if _, err := Site(filepath.Join(t.TempDir(), "x"), SiteOptions{Name: "N", Description: "D", Engine: "cobol"}); err == nil {
		t.Error("an engine without a template must be refused")
	}
}

func TestEngineRulesMatchTheEngine(t *testing.T) {
	ours, err := engines.ReadFile("engines/php/htaccess")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := os.ReadFile("../../../PlumaPHP/templates/htaccess")
	if err != nil {
		t.Skip("the PHP engine is not next to this repository")
	}
	if string(ours) != string(theirs) {
		t.Error("engines/php/htaccess differs from PlumaPHP/templates/htaccess; copy the engine's file here")
	}
	dir := newSite(t, SiteOptions{Name: "N", Description: "D", Engine: "php"})
	if rules := read(t, dir, "public/.htaccess"); !strings.Contains(rules, "RewriteRule ^ index.php [L]") {
		t.Errorf("public/.htaccess:\n%s", rules)
	}
	if rules := read(t, dir, ".htaccess"); !strings.Contains(rules, "RewriteRule !^public(/|$) - [F]") {
		t.Errorf(".htaccess:\n%s", rules)
	}
}

func TestSiteInNewRepository(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, ".git"), 0o755)
	os.WriteFile(filepath.Join(dir, ".DS_Store"), nil, 0o644)
	o := SiteOptions{Name: "N", Description: "D"}
	if _, err := Site(dir, o); err != nil {
		t.Fatal(err)
	}
	if _, err := Site(dir, o); err == nil || !strings.Contains(err.Error(), "is not empty") {
		t.Errorf("a folder with a site in it was accepted: %v", err)
	}
}
