package scaffold

import (
	"strings"
	"testing"
	"time"

	"github.com/DevShedLabs/lwcms-cli/internal/validate"
)

func TestCollectionAndTerm(t *testing.T) {
	dir := newSite(t, SiteOptions{Name: "N", Description: "D", URL: "https://example.com/"})
	if _, err := Collection(dir, CollectionOptions{ID: "knowledge-base", Layout: "docs", GroupBy: "topic", Nav: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewTerm(dir, TermOptions{Taxonomy: "topic", Label: "API & Integrations"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Post(dir, PostOptions{Title: "Start here", Collection: "knowledge-base",
		Terms: []Term{{Taxonomy: "topic", Value: "api-integrations"}}}); err != nil {
		t.Fatal(err)
	}
	findings, err := validate.Site(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.Severity == validate.Error {
			t.Error(f)
		}
	}
	config := read(t, dir, "site.json")
	for _, want := range []string{`"/knowledge-base/"`, `"title": "Knowledge Base"`, `"groupBy": "topic"`, `"api-integrations": "API & Integrations"`} {
		if !strings.Contains(config, want) {
			t.Errorf("site.json lacks %s", want)
		}
	}
	for name, err := range map[string]error{
		"same id":       second(Collection(dir, CollectionOptions{ID: "blog"})),
		"taken path":    second(Collection(dir, CollectionOptions{ID: "news", Path: "/blog/"})),
		"grouped blog":  second(Collection(dir, CollectionOptions{ID: "news", GroupBy: "topic"})),
		"same label":    second(NewTerm(dir, TermOptions{Taxonomy: "topic", Label: "api & integrations"})),
		"no taxonomy":   second(NewTerm(dir, TermOptions{Taxonomy: "nope", Label: "A"})),
		"page taxonomy": second(Collection(dir, CollectionOptions{ID: "news", Taxonomies: []string{"page"}})),
	} {
		if err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func second(_ []string, err error) error { return err }
