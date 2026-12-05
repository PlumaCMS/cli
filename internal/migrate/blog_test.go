package migrate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestConvertBody(t *testing.T) {
	cases := []struct {
		in, want string
		left     int
	}{
		{`<a href="<?php echo BASE_URL; ?>projects/">p</a>`, `<a href="/projects/">p</a>`, 0},
		{`<img src="<?php echo BASE_URL; ?>/blog/a.png">`, `<img src="/blog/a.png">`, 0},
		{`<a href='<?= SITE_URL ?>x'>p</a>`, `<a href='/x'>p</a>`, 0},
		{"<?php\n/** Note */\n// more\n?>\n<p>a</p>", `<p>a</p>`, 0},
		{`<p>Visit <?php echo SITE_URL; ?></p>`, `<p>Visit <?php echo SITE_URL; ?></p>`, 1},
		{`<p><?php echo date('Y'); ?></p>`, `<p><?php echo date('Y'); ?></p>`, 1},
	}
	for _, c := range cases {
		got, left := convertBody([]byte(c.in))
		if string(got) != c.want+"\n" || len(left) != c.left {
			t.Errorf("%q: got %q with %d left", c.in, got, len(left))
		}
	}
}

func setup(t *testing.T) (string, string) {
	from, site := filepath.Join(t.TempDir(), "blog"), t.TempDir()
	put(t, from, "articles/index.json", `{"b":{"title":"B <2>","slug":"b","date":"07/13/2026","author":"A","subtitle":"","url":"blog/b","path":"articles/2026/07/b.php","org_image":"blog/articles/media/x.png","tags":["t","T"],"category":"Big News","extra":1}}`)
	put(t, from, "articles/2026/07/b.php", `<h2>B</h2><img src="<?php echo SITE_URL; ?>blog/articles/media/y.png"><a href="/blog/articles/2026/07/b.php">self</a>`)
	put(t, from, "articles/media/y.png", "png")
	put(t, site, "site.json", `{"author":{"name":"A"},"collections":{"blog":{"path":"/blog/","index":"content/blog/index.json"}}}`)
	return from, site
}

func TestBlog(t *testing.T) {
	from, site := setup(t)
	r, err := Blog(from, site, "blog", false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(site, "content/blog/index.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"B <2>"`, `"published": "2026-07-13"`, `"source": "2026/07/b.html"`, `"/blog/articles/media/x.png"`} { // missing, so unchanged
		if !strings.Contains(string(got), want) {
			t.Errorf("index lacks %s:\n%s", want, got)
		}
	}
	if b, err := os.ReadFile(filepath.Join(site, "public/assets/blog/2026/07/y.png")); err != nil || string(b) != "png" {
		t.Errorf("media not copied: %v", err)
	}
	body, err := os.ReadFile(filepath.Join(site, "content/blog/2026/07/b.html"))
	if err != nil || !strings.Contains(string(body), `src="/assets/blog/2026/07/y.png"`) {
		t.Errorf("link not rewritten: %s %v", body, err)
	}
	if !strings.Contains(string(body), `href="/blog/articles/2026/07/b.php"`) {
		t.Errorf("PHP files must not be moved: %s", body)
	}
	for _, gone := range []string{"author", "subtitle", "slug", "url", "alt"} {
		if strings.Contains(string(got), `"`+gone+`"`) {
			t.Errorf("index should not contain %s:\n%s", gone, got)
		}
	}
	config, err := os.ReadFile(filepath.Join(site, "site.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"big-news": "Big News"`, `"t": "t"`, `"title": "Categories"`} {
		if !strings.Contains(string(config), want) {
			t.Errorf("site.json lacks %s:\n%s", want, config)
		}
	}
	notes := strings.Join(r.Notes, "\n")
	for _, want := range []string{"alt text", "was not found", `"extra"`} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %s:\n%s", want, notes)
		}
	}
	if _, err := Blog(from, site, "blog", false); err == nil {
		t.Error("a second run must not overwrite")
	}
}

func TestBlogDryRunAndEscape(t *testing.T) {
	from, site := setup(t)
	if _, err := Blog(from, site, "blog", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(site, "content")); !os.IsNotExist(err) {
		t.Error("dry run wrote files")
	}
	put(t, from, "articles/index.json", `{"b":{"title":"B","path":"articles/../../secret.php"}}`)
	if _, err := Blog(from, site, "blog", false); err == nil {
		t.Error("a path leaving the blog must fail")
	}
}
