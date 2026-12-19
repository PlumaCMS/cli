package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PlumaCMS/cli/internal/validate"
)

func TestSite(t *testing.T) {
	root := t.TempDir()
	old, out := filepath.Join(root, "old"), filepath.Join(root, "new")
	files := map[string]string{
		"config.php":                      "<?php define('KEY', 'TOPSECRET');",
		"partials/header.php":             `<html><head><script src="/assets/js/old.js"></script><link href="https://fonts.googleapis.com/css2?family=A&amp;display=swap" rel="stylesheet"><link rel="stylesheet" href="<?php echo BASE_URL; ?>assets/css/style.css?v=1"><script src="https://other.example/x.js"></script></head><body>`,
		"partials/nav.php":                `<nav class="nav top" id="nav"><a class="nav-logo" href="<?= BASE_URL ?>">Logo</a><ul class="links"><li><a class="l" href="<?= BASE_URL ?>">Home</a><a class="l" href="<?= BASE_URL ?>about/">Who</a><a class="l" href="<?= BASE_URL ?>gone/">Gone</a><a class="l x" href="<?= BASE_URL ?>#team">Team</a></ul><a class="mobile" href="<?= BASE_URL ?>about/">M</a><a class="nav-cta" href="<?= BASE_URL ?>about/" aria-current="page">Join</a></nav>`,
		"partials/hero.php":               `<section class="hero"><h1>Big</h1></section>`,
		"partials/cta.php":                `<section><h2>Call</h2></section>`,
		"partials/outro.php":              `<section><h2>Last word</h2></section>`,
		"partials/footer.php":             `<footer class="foot"><p>&copy; <?php echo date('Y'); ?></p></footer><button id="up">Up</button><script src="/assets/js/old.js"></script></body></html>`,
		"partials/meta.php":               "<meta name=\"theme-color\" content=\"#efefef\" />\n<?php $meta_image_url = $site_url . 'assets/img/meta.jpg'; $image_alt = 'Share me'; ?>",
		"public/assets/img/meta.jpg":      "x",
		"public/index.php":                "<?php\nrequire '../config.php';\n$page_title = 'Home';\n$meta_description = 'It\\'s mine';\ninclude BASE_PATH . '/partials/header.php';\ninclude BASE_PATH . '/partials/hero.php';\n?>\n<main><div>ticker<br></div>\n<section><h2>A</h2></section>\n<?php include BASE_PATH . '/partials/cta.php'; ?>\n</main>\n<?php include BASE_PATH . '/partials/outro.php';\ninclude BASE_PATH . '/partials/footer.php';",
		"public/about/index.php":          "<?php $page_title = \"About\"; ?>\n<main><style>.a{}</style><h2>Us</h2><?php $k = 'TOPSECRET'; echo $k; ?></main>",
		"public/assets/css/style.css":     "body{}\n/* x */\n.nav {\n\tz-index: 2;\n\tposition: fixed;\n}\n.post-content p, .post-link:hover { color: red; }\n.blog-pagination .page-item.active .page-link { x: 1 }\n.banner-bg { y: 1 }\n.banner-title { z: 1 }",
		"public/assets/js/old.js":         "//",
		"public/blog/articles/index.json": "{}",
		"public/assets/index.php":         "<?php",
		"public/.env":                     "TOPSECRET",
	}
	for name, data := range files {
		p := filepath.Join(old, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Site(old, filepath.Join(old, "inside"), SiteOptions{}); err == nil {
		t.Fatal("output inside the old site must be refused")
	}
	if _, err := Site(old, out, SiteOptions{Name: "S", URL: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	findings, err := validate.Site(out, time.Now())
	if err != nil || len(findings) != 0 {
		t.Fatalf("findings: %+v %v", findings, err)
	}
	all := ""
	filepath.Walk(out, func(p string, info os.FileInfo, err error) error {
		if !info.IsDir() {
			data, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(out, p)
			all += "\n== " + filepath.ToSlash(rel) + "\n" + string(data)
		}
		return nil
	})
	for _, want := range []string{"== content/heroes/home.html", "== content/widgets/footer.html", "== public/assets/pages/about.css",
		`"/assets/css/style.css"`, `"It's mine"`, `"label": "Who"`, "<section>\n<div>ticker<br></div>\n</section>", "<h2>Call</h2>", "Layout only", `"fixed": true`, `"id": "nav"`, `"class": "nav top"`, `"/#team"`, `"linkClass": "l"`, `"menuClass": "links"`, "display: contents", "== content/header/brand.html\n<span class=\"nav-logo\">Logo</span>", "<a class=\"nav-cta\" href=\"/about/\">Join</a>", "== public/assets/theme/layout.css", "\"/assets/js/old.js\",\n    \"/assets/js/custom.js\"", "> .article", ".article-body p, .collection-item h2 a:hover { color: red; }", ".pagination a[aria-current] { x: 1 }", ".banner::before { y: 1 }", ".banner h1 { z: 1 }", "isolation: isolate", "<pluma-year></pluma-year>", `"class": "foot"`, `"extra": "content/footer/extra.html"`, `<button id="up">`, ".site-footer > .container", "<h2>Last word</h2>", `"https://fonts.googleapis.com/css2?family=A&display=swap"`, `"themeColor": "#efefef"`, `"/assets/img/meta.jpg"`, `"Share me"`} {
		if !strings.Contains(all, want) || strings.Contains(all, "== public/assets/theme/theme.css") {
			t.Errorf("missing %q in:%s", want, all)
		}
	}
	for _, bad := range []string{"TOPSECRET", "<?php", "/gone/", "assets/index.php"} {
		if strings.Contains(all, bad) {
			t.Errorf("must not contain %q", bad)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(root, ".pluma-migrate-*")); len(left) != 0 {
		t.Errorf("work directory left behind: %v", left)
	}
	if _, err := Site(old, out, SiteOptions{}); err == nil {
		t.Error("an existing site must not be written over")
	}
}

func TestSiteWithEngine(t *testing.T) {
	root := t.TempDir()
	old, out := filepath.Join(root, "old"), filepath.Join(root, "new")
	if err := os.MkdirAll(filepath.Join(old, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "public/index.php"), []byte("<?php $page_title = 'Home'; ?><main><h1>Hi</h1></main>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(old, "public/assets/css"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "public/assets/css/s.css"), []byte(".blog-grid { display: grid; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Site(old, out, SiteOptions{Name: "N", Description: "D", URL: "https://example.com/", Language: "en", Timezone: "UTC", Engine: "php"}); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{"composer.json": "plumacms/engine-php", "public/index.php": "vendor/autoload.php"} {
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil || !strings.Contains(string(data), want) {
			t.Errorf("%s: %v\n%s", file, err, data)
		}
	}
	if css, err := os.ReadFile(filepath.Join(out, "public/assets/css/s.css")); err != nil || !strings.Contains(string(css), ".blog-grid") {
		t.Errorf("a site without the old blog keeps its own blog classes: %v\n%s", err, css)
	}
}

func TestShellSelectors(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "partials"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "partials/nav.php"), []byte(`<nav id="n"><div class="nav-inner"><a href="/">x</a></div></nav>`), 0o644)
	os.WriteFile(filepath.Join(root, "partials/footer.php"), []byte(`<footer id="mainFooter"></footer>`), 0o644)
	old, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	m := &siteMigration{old: old}
	got := string(m.shellSelectors([]byte(".nav-inner { a: 1 }\n.nav-inner-x, #mainFooter a { b: 1 }\n@media (x) { .nav-inner { c: 1 } }")))
	for _, want := range []string{".site-header > .container { a: 1 }", ".nav-inner-x, .site-footer a", "{ .site-header > .container { c: 1 }"} {
		if !strings.Contains(got, want) && !strings.Contains(strings.ReplaceAll(got, "\n", " "), want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestOldSchemeButtonIsKept(t *testing.T) {
	root := t.TempDir()
	old, out := filepath.Join(root, "old"), filepath.Join(root, "new")
	if err := os.MkdirAll(filepath.Join(old, "partials"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(old, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(old, "partials/nav.php"), []byte(`<nav><ul><li><a href="/">Home</a></li></ul><button id="themeToggle" aria-label="Toggle"><span>x</span></button><a class="nav-cta" href="#c">Go</a></nav>`), 0o644)
	os.WriteFile(filepath.Join(old, "public/index.php"), []byte("<?php $page_title = 'Home'; ?><main><h1>Hi</h1></main>"), 0o644)
	if _, err := Site(old, out, SiteOptions{Name: "N", Description: "D", URL: "https://example.com/", Language: "en", Timezone: "UTC"}); err != nil {
		t.Fatal(err)
	}
	extra, err := os.ReadFile(filepath.Join(out, "content/header/extra.html"))
	if err != nil || !strings.HasPrefix(string(extra), `<button id="themeToggle"`) || !strings.Contains(string(extra), "nav-cta") {
		t.Errorf("header extra: %v\n%s", err, extra)
	}
	config, _ := os.ReadFile(filepath.Join(out, "site.json"))
	if strings.Contains(string(config), "colorScheme") || strings.Contains(string(config), "scheme.js") {
		t.Errorf("the starter's scheme toggle must not be kept:\n%s", config)
	}
}

func TestFirstSectionIsHero(t *testing.T) {
	first, rest := firstSection([]byte("<!-- a -->\n<section id=\"h\"><section><h1>Hi</h1></section></section>\n<section><h2>B</h2></section>"))
	if !strings.Contains(string(first), "<h1>Hi</h1></section></section>") || !strings.Contains(string(rest), "<h2>B</h2>") || strings.Contains(string(rest), "<h1") {
		t.Errorf("first %q rest %q", first, rest)
	}
	if first, _ := firstSection([]byte("<p>x</p><section><h1>Hi</h1></section>")); first != nil {
		t.Error("a section after other content is not a hero")
	}
}
