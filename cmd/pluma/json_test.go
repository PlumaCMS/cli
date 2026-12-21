package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// plumaSplit keeps standard output and standard error apart, as a program reading --json does.
func plumaSplit(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func jsonSite(t *testing.T) string {
	t.Helper()
	site := filepath.Join(t.TempDir(), "site")
	if code, out := pluma("create", "site", site, "--name", "N", "--description", "D", "--url", "https://example.com/"); code != 0 {
		t.Fatal(out)
	}
	return site
}

func decode(t *testing.T, out string) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("standard output is not one JSON value: %v\n%s", err, out)
	}
	return got
}

func TestJSONResults(t *testing.T) {
	site := jsonSite(t)

	code, out, errOut := plumaSplit("create", "page", "/team/", "--title", "Team", "--site", site, "--json")
	got := decode(t, out)
	if code != 0 || errOut != "" || got["ok"] != true || got["command"] != "create page" || len(got["files"].([]any)) == 0 {
		t.Fatal(code, out, errOut)
	}

	// An error is JSON on standard output too, and nothing goes to standard error.
	code, out, errOut = plumaSplit("create", "page", "/team/", "--title", "Team", "--site", site, "--json")
	got = decode(t, out)
	if code != 2 || errOut != "" || got["ok"] != false || !strings.Contains(got["error"].(string), "already") {
		t.Fatal(code, out, errOut)
	}

	code, out, _ = plumaSplit("theme", "update", "--check", "--site", site, "--json")
	if got = decode(t, out); code != 0 || got["ok"] != true || got["command"] != "theme update" {
		t.Fatal(code, out)
	}

	code, out, _ = plumaSplit("generate", "sitemap", "--site", site, "--json")
	got = decode(t, out)
	if code != 0 || got["counts"].(map[string]any)["urls"].(float64) < 1 {
		t.Fatal(code, out)
	}

	// Commands that keep running cannot be wrapped.
	t.Setenv("PLUMA_CONFIG_DIR", t.TempDir())
	if code, out, _ = plumaSplit("serve", site, "--json"); code != 2 || decode(t, out)["ok"] != false {
		t.Fatal(code, out)
	}
}

func TestJSONBuild(t *testing.T) {
	t.Setenv("PLUMA_CONFIG_DIR", t.TempDir())
	site := jsonSite(t)
	if code, out := pluma("engine", "add", fakeEngine(t, "php")); code != 0 {
		t.Fatal(out)
	}
	// The engine's words become notes and warnings, and --json is not passed on to it.
	code, out, _ := plumaSplit("build", site, "o", "--json")
	got := decode(t, out)
	if code != 0 || got["ok"] != true || strings.Contains(out, "--json") && !strings.Contains(got["notes"].([]any)[0].(string), "built") {
		t.Fatal(code, out)
	}
	if err := os.WriteFile(filepath.Join(site, "content/stray.html"), []byte("<p></p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = plumaSplit("build", site, "o", "--json")
	got = decode(t, out)
	if code != 1 || got["ok"] != false || len(got["findings"].([]any)) == 0 {
		t.Fatal("an invalid site must report its findings", code, out)
	}
}

func TestInfo(t *testing.T) {
	site := jsonSite(t)
	for _, args := range [][]string{
		{"create", "post", "Out now", "--site", site},
		{"create", "post", "Not yet", "--site", site, "--draft"},
		{"create", "post", "Later", "--site", site, "--date", "2999-01-01"},
	} {
		if code, out := pluma(args...); code != 0 {
			t.Fatal(out)
		}
	}
	if err := os.WriteFile(filepath.Join(site, ".env"), []byte("MAIL_PASSWORD=secret\nPLUMA_SITE_URL=http://localhost:8000/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := plumaSplit("info", "--json", site)
	if code != 0 || errOut != "" {
		t.Fatal(code, out, errOut)
	}
	if strings.Contains(out, "secret") || strings.Contains(out, "MAIL_PASSWORD") {
		t.Fatal("info must read only PLUMA_SITE_URL from .env")
	}
	var s struct {
		URL         string
		LocalURL    string
		Collections []struct {
			ID       string
			Counts   struct{ Published, Scheduled, Draft int }
			Articles []struct{ URL, Status, Source string }
		}
		Pages []struct{ URL, Status string }
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatal(err)
	}
	if s.URL != "https://example.com/" || s.LocalURL != "http://localhost:8000/" {
		t.Fatalf("%+v", s)
	}
	blog := s.Collections[0]
	if blog.ID != "blog" || blog.Counts.Published != 1 || blog.Counts.Draft != 1 || blog.Counts.Scheduled != 1 || len(blog.Articles) != 3 {
		t.Fatalf("%+v", blog)
	}
	for _, a := range blog.Articles {
		if _, err := os.Stat(filepath.Join(site, a.Source)); err != nil {
			t.Fatalf("source %q is not a file from the site's root: %v", a.Source, err)
		}
	}
	if len(s.Pages) == 0 || s.Pages[0].Status != "published" {
		t.Fatalf("%+v", s.Pages)
	}
	if code, out := pluma("info", filepath.Join(t.TempDir(), "none")); code != 2 || !strings.Contains(out, "no site.json") {
		t.Fatal(code, out)
	}
}
