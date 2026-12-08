package migrate

import (
	"strings"
	"testing"
)

func TestListingSelectors(t *testing.T) {
	got := string(selectors([]byte("/* .hero */\n.hero.small-hero .hero-title {a:1}\n@media (x) {\n.hero::before, .card {b:2}\n}\n.heroic {c:3}\n"), bannerSelectors([]string{".blog.collection-index .banner"})))
	want := "/* .hero */\n.hero.small-hero .hero-title,\n.blog.collection-index .banner.banner h1 {a:1}\n@media (x) {\n.hero::before, .card,\n.blog.collection-index .banner::before {b:2}\n}\n.heroic {c:3}\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRenameClashes(t *testing.T) {
	m := &siteMigration{report: &Report{}}
	got := string(m.renameClashes([]byte(".article-header, .article.collection > a {x:1}\n.article-meta {y:2}\n")))
	if want := ".page-article-header, .page-article.page-collection > a {x:1}\n.article-meta {y:2}\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestOldBlogParts(t *testing.T) {
	for old, want := range map[string]string{
		".post-footer .post-tags {":                `.terms [data-taxonomy="tag"] {`,
		".pagination .page-link {":                 ".pagination a {",
		".read-more-link:hover {":                  ".more a:hover {",
		".widget-list-item + .widget-list-item {":  `:is(.widget.recent, .widget.term-list[data-taxonomy="category"]) li + li {`,
		".widget-categories .widget-list-item a {": `.widget.term-list[data-taxonomy="category"] li a {`,
		".blog-article {":                          ":is(.article > .container, .with-sidebar > .article) {",
	} {
		if got := string(bloggerClasses([]byte(old))); got != want {
			t.Errorf("%s: got %q, want %q", old, got, want)
		}
	}
}

func TestInlineStyles(t *testing.T) {
	rules := &inlineRules{}
	got := string(rules.apply([]byte(`<p title="a>b" style="color: red;">x</p><i class="icon" style="color: red"></i><img style="background: url('/assets/img/a.png')"/><b style="x:url(a.png)">y</b>`)))
	want := `<p class="inline-1" title="a>b">x</p><i class="icon inline-1"></i><img class="inline-2"/><b style="x:url(a.png)">y</b>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if css := string(rules.css()); !strings.Contains(css, ".inline-1:not(#_) { color: red; }") || !strings.Contains(css, "url('../img/a.png')") {
		t.Error(css)
	}
}

func TestFindAnalytics(t *testing.T) {
	m := &siteMigration{report: &Report{}}
	m.findAnalytics([]byte(`<script>(function(c,l,a,r,i){t.src="https://www.clarity.ms/tag/"+i;})(window, document, "clarity", "script", "tu14vakare");</script>
<script async src="https://www.googletagmanager.com/gtag/js?id=G-KLJ9TB9V9B"></script>`))
	if m.analytics["google"] != "G-KLJ9TB9V9B" || m.analytics["clarity"] != "tu14vakare" {
		t.Error(m.analytics)
	}
}

func TestCurrentSelectors(t *testing.T) {
	rewrite := currentSelectors([]string{"nav-link"})
	for old, want := range map[string]string{
		".navbar-nav .nav-link.active ": `.navbar-nav .nav-link.active,.navbar-nav .nav-link[aria-current="page"] `,
		"nav a.active:hover":            `nav a.active:hover,nav a[aria-current="page"]:hover`,
		".breadcrumb-item.active":       ".breadcrumb-item.active",
		".nav-tabs .tab.active":         ".nav-tabs .tab.active",
	} {
		if got := rewrite(old); got != want {
			t.Errorf("%q: got %q, want %q", old, got, want)
		}
	}
}
