package generate

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, dir, name, body string) {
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
	put(t, dir, "site.json", `{"specVersion":"0.1","name":"S","description":"D","url":"https://example.com/sub/","language":"en","timezone":"America/Chicago","collections":{"blog":{"path":"/blog/","title":"Blog","index":"content/blog/index.json"}},"pages":{"/":{"title":"H","source":"content/h.html"},"/hidden/":{"title":"N","source":"content/n.html","index":false},"/copy/":{"title":"C","source":"content/c.html","canonical":"https://other.example/c"}}}`)
	put(t, dir, "content/blog/index.json", `{"old":{"title":"O","source":"o.html","published":"2026-01-01","modified":"2026-03-01"},"today":{"title":"T","source":"t.html","published":"2026-12-05"},"draft":{"title":"D","source":"d.html","draft":true}}`)
	for _, f := range []string{"h", "n", "c", "blog/o", "blog/t", "blog/d"} {
		put(t, dir, "content/"+f+".html", "<p>x</p>")
	}
	return dir
}

func sitemap(t *testing.T, dir string, now time.Time) string {
	t.Helper()
	if _, f, err := Sitemap(dir, now, false); err != nil {
		t.Fatal(err, f)
	}
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(b, new(urlset)); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSitemap(t *testing.T) {
	dir := fixture(t)
	got := sitemap(t, dir, time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	for _, want := range []string{"<loc>https://example.com/sub/</loc>", "<loc>https://example.com/sub/blog/old</loc>\n    <lastmod>2026-03-01</lastmod>", "<loc>https://example.com/sub/blog/</loc>\n    <lastmod>2026-12-05</lastmod>", "/blog/today<"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"draft", "hidden", "copy", "other.example"} {
		if strings.Contains(got, gone) {
			t.Errorf("should not list %q", gone)
		}
	}
	// 03:00 UTC on the 5th is still the 4th in Chicago, whatever this machine uses.
	early := sitemap(t, dir, time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC))
	if strings.Contains(early, "/blog/today<") {
		t.Errorf("the site time zone was ignored:\n%s", early)
	}
}

func TestRefusals(t *testing.T) {
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	dir := fixture(t)
	put(t, dir, file, "hand written")
	if _, _, err := Sitemap(dir, now, false); err == nil {
		t.Fatal("must not replace a hand-written sitemap")
	}
	if _, _, err := Sitemap(dir, now, true); err != nil {
		t.Fatal(err)
	}
	put(t, dir, "content/stray.html", "<p>x</p>")
	if _, _, err := Sitemap(dir, now, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("want ErrInvalid, got %v", err)
	}
}

func TestRobots(t *testing.T) {
	dir := fixture(t)
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	for range 2 { // its own output may be replaced
		if _, f, err := Robots(dir, now, false); err != nil {
			t.Fatal(err, f)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "public/robots.txt"))
	if err != nil || !strings.Contains(string(b), "Sitemap: https://example.com/sub/sitemap.xml\n") {
		t.Fatalf("%v %s", err, b)
	}
	put(t, dir, "public/robots.txt", "User-agent: *")
	if _, _, err := Robots(dir, now, false); err == nil {
		t.Fatal("must not replace a hand-written robots.txt")
	}
}
