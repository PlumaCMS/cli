package validate

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

const (
	site  = `{"specVersion":"0.1","name":"S","description":"D","url":"https://example.com/","language":"en","author":{"name":"A"},"navigation":[{"href":"/"}],"collections":{"blog":{"path":"/blog/","title":"Blog","index":"content/blog/index.json"}},"pages":{"/":{"title":"Home","source":"content/home.html"}}}`
	index = `{"post":{"title":"Post","source":"2026/01/post.html","published":"2026-01-01"}}`
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	// The address lives in .env, never in site.json.
	if name == "site.json" {
		if m := regexp.MustCompile(`,"url":"(https?://[^"]*)"`).FindStringSubmatch(body); m != nil {
			body = strings.Replace(body, m[0], "", 1)
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("PLUMA_SITE_URL="+m[1]+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	dir := t.TempDir()
	write(t, dir, "site.json", site)
	write(t, dir, "content/home.html", "<p>Hi</p>")
	write(t, dir, "content/blog/index.json", index)
	write(t, dir, "public/assets/a.png", "x")
	write(t, dir, "content/blog/2026/01/post.html", `<h2>T</h2><img src="/assets/a.png" alt=""><a href="mailto:a@example.com">m</a>`)
	return dir
}

func check(t *testing.T, dir string) []Finding {
	t.Helper()
	f, err := Site(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestValidSite(t *testing.T) {
	if f := check(t, fixture(t)); len(f) != 0 {
		t.Fatalf("unexpected findings: %+v", f)
	}
}

// ORG-1: a dated article's body is in a folder for its year and month.
func TestArticleFolders(t *testing.T) {
	for _, c := range []struct {
		source, published string
		warns             bool
	}{
		{"post.html", "2026-03-05", true},
		{"2026/03/post.html", "2026-03-05", false},
		{"2026/04/post.html", "2026-03-05", true},
	} {
		dir := fixture(t)
		write(t, dir, "content/blog/index.json", `{"post":{"title":"P","source":"`+c.source+`","published":"`+c.published+`"}}`)
		write(t, dir, "content/blog/"+c.source, "<p>x</p>")
		warned := false
		for _, f := range check(t, dir) {
			warned = warned || f.Rule == "ORG-1"
		}
		if warned != c.warns {
			t.Errorf("%s published %s: warned %v, want %v", c.source, c.published, warned, c.warns)
		}
	}
}

func TestSpecExample(t *testing.T) {
	root := os.Getenv("PLUMA_SPEC")
	if root == "" {
		t.Skip("PLUMA_SPEC not set")
	}
	// The example has no .env of its own: its address comes from the environment.
	t.Setenv("PLUMA_SITE_URL", "https://example.com/")
	if f := check(t, filepath.Join(root, "examples/basic")); len(f) != 0 {
		t.Fatalf("unexpected findings: %+v", f)
	}
}

func TestViolations(t *testing.T) {
	sub := func(s, old, new string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("fixture lacks %q", old)
		}
		return strings.Replace(s, old, new, 1)
	}
	cases := []struct{ name, file, body, rule, want string }{
		{"duplicate key", "site.json", sub(site, `"name":"S"`, `"name":"S","name":"T"`), "SOT-1", "defined twice"},
		{"unknown field", "site.json", sub(site, `"name":"S"`, `"name":"S","API_KEY":"x"`), "schema", "API_KEY"},
		{"bad date", "content/blog/index.json", sub(index, "2026-01-01", "01/01/2026"), "schema", "date"},
		{"script link", "site.json", sub(site, `{"href":"/"}`, `{"label":"x","href":"javascript:x"}`), "schema", "pattern"},
		{"protocol relative", "site.json", sub(site, `{"href":"/"}`, `{"label":"x","href":"//evil.example"}`), "schema", "pattern"},
		{"repeated author", "content/blog/index.json", sub(index, `"title"`, `"author":{"name":"A"},"title"`), "SOT-3", "author"},
		{"repeated type", "content/blog/index.json", sub(index, `"title"`, `"type":"BlogPosting","title"`), "SOT-3", "type"},
		{"repeated label", "site.json", sub(site, `{"href":"/"}`, `{"label":"Home","href":"/"}`), "SOT-3", "label"},
		{"url twice", "site.json", sub(site, `"pages":{`, `"pages":{"/blog":{"title":"B","source":"content/b.html"},`), "SOT-4", "already defined"},
		{"dead link", "site.json", sub(site, `{"href":"/"}`, `{"href":"/nope/"}`), "SOT-5", "not defined"},
		{"link to future post", "site.json", sub(site, `{"href":"/"}`, `{"href":"/blog/later"}`), "SOT-5", "not"},
		{"missing body", "content/blog/index.json", sub(index, "post.html", "gone.html"), "content", "gone.html"},
		{"escaping source", "content/blog/index.json", sub(index, "2026/01/post.html", "../../x.html"), "FS-1", "inside"},
		{"unlisted file", "content/stray.html", "<p></p>", "content", "nothing uses this file"},
		{"script", "content/home.html", "<script>x()</script>", "content", "<script>"},
		{"handler", "content/home.html", `<p onclick="x()">a</p>`, "content", "onclick"},
		{"php", "content/home.html", `<a href="<?php echo X ?>">a</a>`, "content", "server code"},
		{"no alt", "content/home.html", `<img src="/a.png">`, "content", "alt"},
		{"h1", "content/home.html", "<h1>x</h1>", "content", "h1"},
		{"skipped level", "content/home.html", "<h3>x</h3>", "content", "must be h2"},
		{"missing asset", "content/home.html", `<img src="/assets/no.png" alt="">`, "AST-2", "not found"},
		{"missing download", "content/home.html", `<a href="/assets/no.pdf">p</a>`, "AST-2", "not found"},
		{"asset escape", "content/home.html", `<img src="/assets/../../site.json" alt="">`, "AST-2", "public"},
		{"media outside assets", "content/home.html", `<img src="/blog/a.png" alt="">`, "AST-3", "/assets/"},
		{"relative media", "content/home.html", `<img src="a.png" alt="">`, "AST-3", "relative"},
		{"missing icon", "site.json", sub(site, `"name":"S"`, `"icons":[{"src":"/assets/f.svg"}],"name":"S"`), "AST-2", "icons"},
		{"missing theme", "site.json", sub(site, `"name":"S"`, `"styles":["/assets/theme/theme.css"],"name":"S"`), "AST-2", "styles"},
		{"redirect over a page", "site.json", sub(site, `"name":"S"`, `"redirects":{"/blog":"/"},"name":"S"`), "SOT-4", "already defined"},
		{"redirect to nowhere", "site.json", sub(site, `"name":"S"`, `"redirects":{"/old":"/gone"},"name":"S"`), "SOT-5", "not defined"},
		{"redirect chain", "site.json", sub(site, `"name":"S"`, `"redirects":{"/a":"/b","/b":"/"},"name":"S"`), "RED-3", "another redirect"},
		{"redirect off scheme", "site.json", sub(site, `"name":"S"`, `"redirects":{"/a":"//evil.example"},"name":"S"`), "schema", "pattern"},
		{"undeclared term", "content/blog/index.json", sub(index, `"title"`, `"terms":{"tag":["nope"]},"title"`), "TAX-3", "does not use"},
		{"unknown taxonomy", "site.json", sub(site, `"title":"Blog"`, `"taxonomies":["tag"],"title":"Blog"`), "TAX-2", "not defined"},
		{"repeated label", "site.json", sub(site, `"name":"S"`, `"taxonomies":{"tag":{"title":"T","terms":{"a":"Go","b":"go"}}},"name":"S"`), "TAX-1", "twice"},
		{"terms on a page", "site.json", sub(site, `"title":"Home"`, `"terms":{"tag":["a"]},"title":"Home"`), "TAX-4", "pages"},
		{"old category field", "content/blog/index.json", sub(index, `"title"`, `"category":"X","title"`), "schema", "category"},
		{"docs without order", "site.json", sub(site, `"title":"Blog"`, `"layout":"docs","title":"Blog"`), "COL-1", "order"},
		{"order on a blog", "content/blog/index.json", sub(index, `"title"`, `"order":1,"title"`), "COL-2", "only docs"},
		{"group on a blog", "site.json", sub(site, `"title":"Blog"`, `"groupBy":"tag","title":"Blog"`), "COL-3", "groupBy"},
		{"topics without groups", "site.json", sub(site, `"title":"Blog"`, `"layout":"docs","listing":"topics","title":"Blog"`), "COL-9", "groupBy"},
		{"page slug", "content/blog/index.json", strings.Replace(index, `"post"`, `"page"`, 1), "COL-8", "page numbers"},
		{"page taxonomy", "site.json", sub(site, `"name":"S"`, `"taxonomies":{"page":{"title":"P","terms":{}}},"name":"S"`), "COL-8", "page numbers"},
		{"paged docs", "site.json", sub(site, `"title":"Blog"`, `"layout":"docs","pageSize":2,"title":"Blog"`), "COL-7", "pageSize"},
		{"secret by name", "site.json", sub(site, `"name":"S"`, `"extensions":{"smtpPassword":"x"},"name":"S"`), "SEC-1", "smtpPassword"},
		{"secret by shape", "site.json", sub(site, `"name":"S"`, `"extensions":{"mail":"sk_live_abc123"},"name":"S"`), "SEC-1", "mail"},
		{"public secrets", "public/.env", "A=1", "SEC-3", "public"},
		{"public site.json", "public/site.json", "{}", "SEC-3", "public"},
		{"bad env file", ".env", "A=1\nsecretvalue", "ENV-10", "NAME=value"},
		{"insecure stylesheet", "site.json", sub(site, `"name":"S"`, `"styles":["http://fonts.example/x.css"],"name":"S"`), "schema", "styles"},
		{"unknown element", "content/home.html", "<pluma-nope></pluma-nope>", "content", "pluma-nope"},
		{"reserved class", "content/home.html", `<p class="a pluma-b">x</p>`, "content", "pluma-b"},
		{"bad date format", "site.json", sub(site, `"name":"S"`, `"dateFormat":"dddd","name":"S"`), "schema", "dateFormat"},
		{"http image", "content/home.html", `<img src="http://example.com/a.png" alt="a">`, "OUT-4", "https"},
		{"http srcset", "content/home.html", `<img src="/a.png" srcset="/a.png 1x, http://example.com/b.png 2x" alt="a">`, "OUT-4", "srcset"},
		{"javascript body link", "content/home.html", `<a href=" JaVa&#9;script:x()">a</a>`, "OUT-3", "scheme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fixture(t)
			write(t, dir, tc.file, tc.body)
			got := check(t, dir)
			for _, f := range got {
				if f.Severity == Error && f.Rule == tc.rule && strings.Contains(f.Message, tc.want) {
					return
				}
			}
			t.Fatalf("want %s containing %q, got %+v", tc.rule, tc.want, got)
		})
	}
}

func TestSymlinkOutsideSite(t *testing.T) {
	dir, outside := fixture(t), t.TempDir()
	write(t, outside, "secret.html", "<p>s</p>")
	target := filepath.Join(dir, "content/home.html")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.html"), target); err != nil {
		t.Skip(err)
	}
	for _, f := range check(t, dir) {
		if f.Rule == "FS-1" {
			return
		}
	}
	t.Fatal("symlink escape not reported")
}

func TestTermPages(t *testing.T) {
	dir := fixture(t)
	tagged := strings.Replace(site, `"name":"S"`, `"taxonomies":{"tag":{"title":"Tags","terms":{"git":"Git","unused":"Unused"}}},"name":"S"`, 1)
	tagged = strings.Replace(tagged, `"title":"Blog"`, `"taxonomies":["tag"],"title":"Blog"`, 1)
	tagged = strings.Replace(tagged, `{"href":"/"}`, `{"href":"/blog/tag/git/"}`, 1)
	write(t, dir, "site.json", tagged)
	write(t, dir, "content/blog/index.json", strings.Replace(index, `"title"`, `"terms":{"tag":["git"]},"title"`, 1))
	if f := check(t, dir); len(f) != 0 {
		t.Fatalf("unexpected findings: %+v", f)
	}
	l, _, err := Public(dir, now)
	if err != nil || l == nil {
		t.Fatal(err)
	}
	var got []string
	for _, u := range l.URLs {
		got = append(got, u.Path+" "+u.Modified)
	}
	all := strings.Join(got, "|")
	if !strings.Contains(all, "/blog/tag/git/ 2026-01-01") || strings.Contains(all, "unused") {
		t.Errorf("unexpected URLs: %s", all)
	}
	write(t, dir, "site.json", strings.Replace(tagged, "/blog/tag/git/", "/blog/tag/unused/", 1))
	for _, f := range check(t, dir) {
		if f.Rule == "SOT-5" {
			return
		}
	}
	t.Error("linking a term with no articles must fail")
}

func TestOneGroupPerArticle(t *testing.T) {
	dir := fixture(t)
	docs := strings.Replace(site, `"title":"Blog"`, `"layout":"docs","taxonomies":["tag"],"groupBy":"tag","title":"Blog"`, 1)
	docs = strings.Replace(docs, `"name":"S"`, `"taxonomies":{"tag":{"title":"T","terms":{"a":"A","b":"B"}}},"name":"S"`, 1)
	write(t, dir, "site.json", docs)
	write(t, dir, "content/blog/index.json", strings.Replace(index, `"title"`, `"order":1,"terms":{"tag":["a","b"]},"title"`, 1))
	got := check(t, dir)
	if len(got) != 1 || got[0].Rule != "COL-4" {
		t.Fatalf("want only COL-4, got %+v", got)
	}
}

func TestSecretsInGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := fixture(t)
	write(t, dir, ".env", "A=1\nPLUMA_SITE_URL=https://example.com/")
	write(t, dir, ".env.example", "A=")
	git := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	git("init", "-q")
	git("add", "site.json", ".env.example")
	if f := check(t, dir); len(f) != 0 {
		t.Fatalf("an untracked .env and tracked site.json and .env.example are fine: %+v", f)
	}
	git("add", "-f", ".env") // -f: the machine may ignore .env globally
	if f := check(t, dir); len(f) != 1 || f[0].Rule != "SEC-4" {
		t.Fatalf("want SEC-4, got %+v", f)
	}
}

func TestLayout(t *testing.T) {
	home := func(extra string) string { return strings.Replace(site, `"title":"Home"`, extra+`"title":"Home"`, 1) }
	area := func(widgets string) string {
		return strings.Replace(site, `"name":"S"`, `"widgets":`+widgets+`,"name":"S"`, 1)
	}
	for _, c := range []struct{ name, site, file, data, rule string }{
		{"hero", home(`"hero":"content/heroes/h.html",`), "content/heroes/h.html", `<div><h1>Hi</h1></div>`, ""},
		{"hero without h1", home(`"hero":"content/heroes/h.html",`), "content/heroes/h.html", `<h2>Hi</h2>`, "HERO-3"},
		{"hero and banner", home(`"banner":{"label":"x"},"hero":"content/heroes/h.html",`), "content/heroes/h.html", `<h1>Hi</h1>`, "HERO-3"},
		{"hero script", home(`"hero":"content/heroes/h.html",`), "content/heroes/h.html", `<h1>Hi</h1><script></script>`, "content"},
		{"missing hero", home(`"hero":"content/heroes/none.html",`), "content/heroes/h.txt", ``, "SOT-5"},
		{"unknown sidebar", home(`"sidebar":"nope",`), "x", ``, "SOT-5"},
		{"areas", strings.Replace(area(`{"a":[{"type":"html","source":"content/w.html"}]}`), `"title":"Blog"`, `"areas":[{"area":"a","location":["index"]},{"area":"a","position":"below","location":["single"]}],"title":"Blog"`, 1), "content/w.html", `<p>w</p>`, ""},
		{"unknown area", strings.Replace(area(`{"a":[]}`), `"title":"Blog"`, `"areas":[{"area":"nope"}],"title":"Blog"`, 1), "x", ``, "SOT-5"},
		{"footer area", strings.Replace(area(`{"a":[]}`), `"title":"Blog"`, `"areas":[{"area":"footer"}],"title":"Blog"`, 1), "x", ``, "WID-2"},
		{"bad location", strings.Replace(area(`{"a":[]}`), `"title":"Blog"`, `"areas":[{"area":"a","location":["page"]}],"title":"Blog"`, 1), "x", ``, "schema"},
		{"docs below", strings.Replace(area(`{"a":[]}`), `"title":"Blog"`, `"layout":"docs","areas":[{"area":"a","position":"below"}],"title":"Blog"`, 1), "x", ``, "WID-6"},
		{"footer as sidebar", strings.Replace(area(`{"footer":[]}`), `"title":"Home"`, `"sidebar":"footer","title":"Home"`, 1), "x", ``, "WID-2"},
		{"widgets", area(`{"footer":[{"type":"html","source":"content/w.html"},{"type":"recent","collection":"blog"}],"b":[{"type":"html","source":"content/w.html"}]}`), "content/w.html", `<p>w</p>`, ""},
		{"widget setting", area(`{"footer":[{"type":"recent","collection":"blog","taxonomy":"tag"}]}`), "x", ``, "WID-4"},
		{"recent date format", area(`{"footer":[{"type":"recent","collection":"blog","dateFormat":"MM/DD/YYYY"}]}`), "x", ``, ""},
		{"date format only for recent", area(`{"footer":[{"type":"terms","collection":"blog","taxonomy":"tag","dateFormat":"MM/DD/YYYY"}]}`), "x", ``, "WID-4"},
		{"widget missing", area(`{"footer":[{"type":"html"}]}`), "x", ``, "WID-4"},
		{"widget collection", area(`{"footer":[{"type":"recent","collection":"nope"}]}`), "x", ``, "SOT-5"},
	} {
		dir := fixture(t)
		write(t, dir, "site.json", c.site)
		write(t, dir, c.file, c.data)
		if c.file == "x" || c.file == "content/heroes/h.txt" {
			os.Remove(filepath.Join(dir, c.file))
		}
		got := check(t, dir)
		found := false
		for _, f := range got {
			found = found || f.Rule == c.rule
		}
		if c.rule == "" && len(got) != 0 || c.rule != "" && !found {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	for body, want := range map[string]bool{
		"<section></section>\n<!-- c --><section><p>x</p></section>": false,
		"<p>x</p><div><section></section></div>":                     false,
		"<section></section><p>x</p>":                                true,
		"text<section></section>":                                    true,
	} {
		if mixedSections([]byte(body)) != want {
			t.Errorf("mixedSections(%q) != %v", body, want)
		}
	}
}

func TestHeaderAndScripts(t *testing.T) {
	with := func(extra string) string { return strings.Replace(site, `"name":"S"`, extra+`"name":"S"`, 1) }
	for _, c := range []struct{ name, site, html, rule string }{
		{"brand", with(`"header":{"brand":"content/h.html","fixed":true},"scripts":["https://cdn.example/x.js"],`), `<span>S</span>`, ""},
		{"link in brand", with(`"header":{"brand":"content/h.html"},`), `<a href="/">S</a>`, "LAY-8"},
		{"link in extra", with(`"header":{"extra":"content/h.html"},`), `<a href="/">S</a>`, ""},
		{"heading", with(`"header":{"extra":"content/h.html"},`), `<h2>S</h2>`, "LAY-7"},
		{"missing script", with(`"scripts":["/assets/none.js"],`), "", "AST-2"},
		{"insecure script", with(`"scripts":["http://cdn.example/x.js"],`), "", "schema"},
		{"repeated script", strings.Replace(with(`"scripts":["https://cdn.example/x.js"],`), `"title":"Home"`, `"scripts":["https://cdn.example/x.js"],"title":"Home"`, 1), "", "SOT-3"},
	} {
		dir := fixture(t)
		write(t, dir, "site.json", c.site)
		if c.html != "" {
			write(t, dir, "content/h.html", c.html)
		}
		got := check(t, dir)
		found := false
		for _, f := range got {
			found = found || f.Rule == c.rule
		}
		if c.rule == "" && len(got) != 0 || c.rule != "" && !found {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestYearAndFooter(t *testing.T) {
	for html, ok := range map[string]bool{`<p><pluma-year></pluma-year></p>`: true, `<pluma-year/>`: false, `<pluma-year x="1"></pluma-year>`: false} {
		dir := fixture(t)
		write(t, dir, "site.json", strings.Replace(site, `"name":"S"`, `"footerOptions":{"extra":"content/end.html","class":"footer"},"name":"S"`, 1))
		write(t, dir, "content/end.html", html)
		if got := check(t, dir); (len(got) == 0) != ok {
			t.Errorf("%s: %+v", html, got)
		}
	}
}

func TestDistribution(t *testing.T) {
	for _, c := range []struct{ name, file, data, rule string }{
		{"composer without a lock", "composer.json", `{}`, "DST-3"},
		{"entry point by path", "public/index.php", "<?php require '/Users/me/engine/src/autoload.php';", "DST-2"},
		{"entry point by autoloader", "public/index.php", "<?php require dirname(__DIR__) . '/vendor/autoload.php';", ""},
		{"development entry point", "public/index.php", "<?php\n// Generated by Pluma CMS for this machine.\nrequire '/Users/me/engine/src/autoload.php';", ""},
		{"vendor in public", "public/vendor/x.txt", "x", "DST-3"},
	} {
		dir := fixture(t)
		write(t, dir, c.file, c.data)
		if c.name == "composer without a lock" {
			// A lock file is the only thing that makes the warning go away.
			write(t, dir, "composer.lock", "{}")
			if got := check(t, dir); len(got) != 0 {
				t.Errorf("with a lock: %+v", got)
			}
			if err := os.Remove(filepath.Join(dir, "composer.lock")); err != nil {
				t.Fatal(err)
			}
		}
		got := check(t, dir)
		found := false
		for _, f := range got {
			found = found || f.Rule == c.rule
		}
		if c.rule == "" && len(got) != 0 || c.rule != "" && !found {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestColorSchemeNeedsItsScript(t *testing.T) {
	for _, c := range []struct {
		name, edit, rule string
	}{
		{"no script", `"colorScheme":{"toggle":true},`, "THM-14"},
		{"with script", `"colorScheme":{"toggle":true},"scripts":["/assets/theme/scheme.js"],`, ""},
		{"no toggle", `"colorScheme":{"default":"dark"},`, ""},
		{"bad default", `"colorScheme":{"default":"blue"},`, "schema"},
	} {
		dir := fixture(t)
		write(t, dir, "site.json", strings.Replace(site, `{"specVersion"`, `{`+c.edit+`"specVersion"`, 1))
		write(t, dir, "public/assets/theme/scheme.js", "//")
		found := false
		for _, f := range check(t, dir) {
			found = found || f.Rule == c.rule
		}
		if (c.rule != "") != found {
			t.Errorf("%s: %+v", c.name, check(t, dir))
		}
	}
}

func TestForms(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &checker{root: root}
	write(t, c.root, "content/a.html", `<pluma-form name="contact"></pluma-form><pluma-form name="contact"></pluma-form><pluma-form name="gone"></pluma-form>`)
	c.site = object{"components": object{"form": object{"contact": object{"fields": []any{object{"name": "a"}, object{"name": "a"}}}}}}
	c.entries = []entry{{dir: ".", url: "/", data: object{"source": "content/a.html"}}}
	c.checkComponents()
	if len(c.findings) != 3 {
		t.Errorf("want a repeated field, a repeated form and an unknown form; got %v", c.findings)
	}
	issues, _ := checkBody([]byte(`<pluma-form name="contact"></pluma-form>`), bodyUse)
	if len(issues) != 0 {
		t.Error(issues)
	}
}

func TestHeroTemplatesTermsAndNotFound(t *testing.T) {
	dir := fixture(t)
	extra := `"taxonomies":{"tag":{"title":"Tags","terms":{"git":{"label":"Git","description":"About Git"}}}},` +
		`"notFound":{"title":"Lost","source":"content/404.html"},"organization":{"logo":"/assets/a.png"},`
	with := strings.Replace(site, `"name":"S",`, `"name":"S",`+extra, 1)
	with = strings.Replace(with, `"index":"content/blog/index.json"`, `"index":"content/blog/index.json","taxonomies":["tag"],"articleHero":"content/hero.html"`, 1)
	write(t, dir, "site.json", with)
	write(t, dir, "content/404.html", "<p>Gone</p>")
	write(t, dir, "content/hero.html", "<h1><pluma-title></pluma-title></h1><pluma-byline></pluma-byline>")
	write(t, dir, "content/blog/index.json", strings.Replace(index, `"title":"Post",`, `"title":"Post","terms":{"tag":["git"]},`, 1))
	if got := check(t, dir); len(got) != 0 {
		t.Fatalf("unexpected findings: %+v", got)
	}
	listing, _, err := Public(dir, now)
	if err != nil || listing == nil {
		t.Fatal(err)
	}
	for _, u := range listing.URLs {
		if u.Path == "" || u.Path == "/404" {
			t.Errorf("the 404 page is in the sitemap: %+v", listing.URLs)
		}
	}
	// Elements that are filled from a page mean nothing outside a hero.
	write(t, dir, "content/404.html", "<pluma-title></pluma-title>")
	if got := check(t, dir); len(got) != 1 || !strings.Contains(got[0].Message, "only works in a hero") {
		t.Errorf("outside a hero: %+v", got)
	}
}

func TestArticleFragments(t *testing.T) {
	dir := fixture(t)
	shared := strings.Replace(site, `"index":"content/blog/index.json"`, `"index":"content/blog/index.json","afterArticle":["content/blocks/author.html"]`, 1)
	write(t, dir, "site.json", shared)
	write(t, dir, "content/blocks/author.html", "<p>By <pluma-author></pluma-author></p>")
	write(t, dir, "content/blocks/cta.html", "<p>Hire us</p>")
	write(t, dir, "content/blog/index.json", strings.Replace(index, `"title":"Post",`, `"title":"Post","beforeArticle":"content/blocks/cta.html","afterArticle":[],`, 1))
	if got := check(t, dir); len(got) != 0 {
		t.Fatalf("unexpected findings: %+v", got)
	}
	write(t, dir, "content/blog/index.json", strings.Replace(index, `"title":"Post",`, `"title":"Post","afterArticle":["content/blocks/author.html"],`, 1))
	write(t, dir, "site.json", strings.Replace(shared, `"title":"Home",`, `"title":"Home","afterArticle":"content/blocks/cta.html",`, 1))
	got := check(t, dir)
	for _, rule := range []string{"SOT-3", "LAY-21"} {
		if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == rule }) {
			t.Errorf("want %s, got %+v", rule, got)
		}
	}
	if issues, _ := checkBody([]byte(`<pluma-author></pluma-author>`), bodyUse); len(issues) != 1 {
		t.Error("pluma-author belongs only in an article fragment", issues)
	}
}

func TestSiteHooks(t *testing.T) {
	dir := fixture(t)
	shared := strings.Replace(site, `"name":"S",`, `"name":"S","endFooter":"content/blocks/copy.html",`, 1)
	write(t, dir, "site.json", strings.Replace(shared, `"title":"Home",`, `"title":"Home","endFooter":[],`, 1))
	write(t, dir, "content/blocks/copy.html", "<p><pluma-year></pluma-year></p>")
	if got := check(t, dir); len(got) != 0 {
		t.Fatalf("unexpected findings: %+v", got)
	}
	write(t, dir, "site.json", strings.Replace(shared, `"title":"Home",`, `"title":"Home","endFooter":"content/blocks/copy.html",`, 1))
	write(t, dir, "content/blocks/copy.html", `<pluma-form name="contact"></pluma-form>`)
	got := check(t, dir)
	for _, rule := range []string{"SOT-3", "CMP-1"} {
		if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == rule }) {
			t.Errorf("want %s, got %+v", rule, got)
		}
	}
}

func TestFormats(t *testing.T) {
	dir := fixture(t)
	shared := strings.Replace(site, `"name":"S",`, `"name":"S","formats":["md","json"],`, 1)
	write(t, dir, "site.json", strings.Replace(shared, `"title":"Home",`, `"title":"Home","formats":[],`, 1))
	if got := check(t, dir); len(got) != 0 {
		t.Fatalf("unexpected findings: %+v", got)
	}
	write(t, dir, "site.json", strings.Replace(shared, `"title":"Home",`, `"title":"Home","formats":["json","md"],`, 1))
	if got := check(t, dir); !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == "SOT-3" }) {
		t.Errorf("want SOT-3, got %+v", got)
	}
}

// OUT-4: an http site follows its own protocol, so its http images are not mixed content.
func TestHTTPSiteMayLoadHTTP(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "site.json", strings.Replace(site, `"url":"https://example.com/"`, `"url":"http://example.com/"`, 1))
	write(t, dir, "content/home.html", `<img src="http://example.com/a.png" alt="a">`)
	for _, f := range check(t, dir) {
		if f.Rule == "OUT-4" {
			t.Fatalf("an http site was held to https: %+v", f)
		}
	}
}

func TestSiteAddress(t *testing.T) {
	dir := fixture(t)
	write(t, dir, "site.json", strings.Replace(site, `"name":"S"`, `"name":"S","url":"https://example.com/"`, 1))
	if err := os.Remove(filepath.Join(dir, ".env")); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range check(t, dir) {
		got = append(got, f.Severity+" "+f.Rule+" "+f.File)
	}
	// One error for the url, one warning for the missing address: not also a schema error.
	if !slices.Equal(got, []string{"warning ENV-12 .env", "error ENV-12 site.json"}) && !slices.Equal(got, []string{"error ENV-12 site.json", "warning ENV-12 .env"}) {
		t.Fatalf("%v", got)
	}
}
