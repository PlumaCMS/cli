package docs

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/scaffold"
	"github.com/DevShedLabs/lwcms-cli/internal/validate"
)

func put(t *testing.T, name, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSync(t *testing.T) {
	site, md := filepath.Join(t.TempDir(), "site"), t.TempDir()
	if _, err := scaffold.Site(site, scaffold.SiteOptions{Name: "S", Description: "D"}); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffold.Collection(site, scaffold.CollectionOptions{ID: "docs", Layout: "docs", GroupBy: "section"}); err != nil {
		t.Fatal(err)
	}
	put(t, md+"/README.md", "# Start\n\nRead [install](guides/01-install.md#on-linux) or [usage](guides/02-use.md).\n")
	put(t, md+"/guides/01-install.md", "# Install\n\nHow to install.\n\n## On Mac\n\nBrew.\n\n## On Linux\n\n| a |\n|:-:|\n| b |\n\n![Shot](shot.png) [back](#on-mac) [top](../README.md)\n")
	put(t, md+"/guides/shot.png", "png")
	put(t, md+"/guides/02-use.md", "---\nslug: using\n---\n# Usage\n\n### Deep\n\nText.\n")

	sync := func(o Options) Report {
		t.Helper()
		o.Collection = "docs"
		r, err := Sync(site, md, o)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	valid := func() {
		t.Helper()
		findings, err := validate.Site(site, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range findings {
			t.Errorf("%s: %s", f.File, f.Message)
		}
	}
	has := func(name string, want ...string) {
		t.Helper()
		body := get(t, site+"/content/docs/"+name)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s lacks %q:\n%s", name, w, body)
			}
		}
	}

	if r := sync(Options{}); len(r.Added) != 3 || len(r.Notes) != 0 {
		t.Fatalf("first run: %+v", r)
	}
	valid()
	has("overview.html", `href="/docs/install#on-linux"`, `href="/docs/using"`)
	has("install.html", `<h2 id="on-mac">`, `<th align="center">`, `src="/assets/docs/guides/shot.png"`, `href="#on-mac"`, `href="/docs/overview"`)
	has("using.html", `<h2 id="deep">`)
	if r := sync(Options{}); r.Changed() || r.Unchanged != 3 {
		t.Fatalf("second run: %+v", r)
	}

	// Splitting moves sections to their own pages, and links follow them.
	if r := sync(Options{Split: 2, Check: true}); len(r.Added) != 2 {
		t.Fatalf("check: %+v", r)
	}
	if _, err := os.Stat(site + "/content/docs/on-linux.html"); err == nil {
		t.Fatal("check wrote a file")
	}
	sync(Options{Split: 2})
	valid()
	has("overview.html", `href="/docs/on-linux"`)
	has("on-linux.html", `href="/docs/on-mac"`)

	// Only generated articles are removed.
	if _, err := scaffold.Post(site, scaffold.PostOptions{Title: "By hand", Collection: "docs"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(md + "/guides/02-use.md"); err != nil {
		t.Fatal(err)
	}
	r := sync(Options{})
	slices.Sort(r.Removed)
	if strings.Join(r.Removed, " ") != "on-linux on-mac using" {
		t.Fatalf("removed: %+v", r)
	}
	has("by-hand.html", "Write this post")
	if _, err := os.Stat(site + "/content/docs/using.html"); err == nil {
		t.Fatal("removed article left its body")
	}

	put(t, md+"/by-hand.md", "# By hand\n\nMine.\n")
	if r := sync(Options{}); strings.Join(r.Added, " ") != "by-hand-by-hand" {
		t.Fatalf("clash: %+v", r)
	}
	has("by-hand.html", "Write this post")
}
