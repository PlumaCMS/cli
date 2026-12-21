// Package info reads a site's contents for tools that show or edit it, such as an app or an agent.
// It only reads. A site that does not pass validation can still be described.
package info

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/PlumaCMS/cli/internal/env"
)

// Entry is a page or an article.
type Entry struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Source    string `json:"source,omitempty"` // the body file, from the site's root
	Status    string `json:"status"`           // published, scheduled or draft
	Published string `json:"published,omitempty"`
}

// Collection is a blog, docs or other collection and its articles.
type Collection struct {
	ID       string  `json:"id"`
	Path     string  `json:"path"`
	Title    string  `json:"title"`
	Layout   string  `json:"layout"`
	Index    string  `json:"index"` // the file that lists the articles
	Counts   Counts  `json:"counts"`
	Articles []Entry `json:"articles"`
}

// Counts is how many articles are in each state.
type Counts struct {
	Published int `json:"published"`
	Scheduled int `json:"scheduled"`
	Draft     int `json:"draft"`
}

// Taxonomy is a way of grouping articles, with its terms.
type Taxonomy struct {
	ID    string            `json:"id"`
	Title string            `json:"title"`
	Terms map[string]string `json:"terms"`
}

// Site describes a site.
type Site struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	URL         string          `json:"url"`                // the public address, from site.json
	LocalURL    string          `json:"localUrl,omitempty"` // this machine's own, from PLUMA_SITE_URL in .env
	Language    string          `json:"language"`
	Timezone    string          `json:"timezone"`
	SpecVersion string          `json:"specVersion"`
	Today       string          `json:"today"` // the date in the site's time zone, which decides what is scheduled
	Navigation  json.RawMessage `json:"navigation,omitempty"`
	Pages       []Entry         `json:"pages"`
	Collections []Collection    `json:"collections"`
	Taxonomies  []Taxonomy      `json:"taxonomies"`
	Components  []string        `json:"components"`
}

type object = map[string]any

// Read describes the site in dir.
func Read(dir string, now time.Time) (*Site, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "site.json"))
	if err != nil {
		return nil, fmt.Errorf("%s has no site.json", dir)
	}
	var data object
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("site.json is not valid JSON: %w", err)
	}
	s := &Site{
		Name: str(data, "name"), Description: str(data, "description"), URL: str(data, "url"),
		Language: str(data, "language"), Timezone: str(data, "timezone"), SpecVersion: str(data, "specVersion"),
		Pages: []Entry{}, Collections: []Collection{}, Taxonomies: []Taxonomy{}, Components: []string{},
	}
	zone := time.UTC
	if loc, err := time.LoadLocation(s.Timezone); err == nil && s.Timezone != "" {
		zone = loc
	}
	s.Today = now.In(zone).Format("2006-01-02")
	if nav, ok := data["navigation"]; ok {
		s.Navigation, _ = json.Marshal(nav)
	}
	// Only this one value is read from .env: the rest is secrets, and is not this tool's to see.
	if raw, err := os.ReadFile(filepath.Join(dir, ".env")); err == nil {
		if values, err := env.Parse(raw); err == nil {
			s.LocalURL = values["PLUMA_SITE_URL"]
		}
	}
	s.Components = append(s.Components, sortedKeys(obj(data, "components"))...)

	pages := obj(data, "pages")
	for _, url := range sortedKeys(pages) {
		s.Pages = append(s.Pages, entry(url, obj(pages, url), ".", s.Today))
	}
	collections := obj(data, "collections")
	for _, id := range sortedKeys(collections) {
		c := obj(collections, id)
		col := Collection{ID: id, Path: str(c, "path"), Title: str(c, "title"), Layout: str(c, "layout"), Index: str(c, "index"), Articles: []Entry{}}
		if col.Layout == "" {
			col.Layout = "blog"
		}
		if col.Index != "" {
			if err := readArticles(dir, &col, s.Today); err != nil {
				return nil, err
			}
		}
		s.Collections = append(s.Collections, col)
	}
	taxonomies := obj(data, "taxonomies")
	for _, id := range sortedKeys(taxonomies) {
		t := obj(taxonomies, id)
		terms := map[string]string{}
		for slug, v := range obj(t, "terms") {
			switch label := v.(type) {
			case string:
				terms[slug] = label
			case object:
				terms[slug] = str(label, "label")
			}
		}
		s.Taxonomies = append(s.Taxonomies, Taxonomy{ID: id, Title: str(t, "title"), Terms: terms})
	}
	return s, nil
}

func readArticles(dir string, col *Collection, today string) error {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(col.Index)))
	if err != nil {
		return fmt.Errorf("%s: %w", col.Index, err)
	}
	var index object
	if err := json.Unmarshal(raw, &index); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", col.Index, err)
	}
	base := strings.TrimRight(col.Path, "/")
	for _, slug := range sortedKeys(index) {
		e := entry(base+"/"+slug, obj(index, slug), path.Dir(col.Index), today)
		col.Articles = append(col.Articles, e)
		switch e.Status {
		case "draft":
			col.Counts.Draft++
		case "scheduled":
			col.Counts.Scheduled++
		default:
			col.Counts.Published++
		}
	}
	// Newest first, as a blog lists them; the slug settles a tie.
	sort.SliceStable(col.Articles, func(i, j int) bool { return col.Articles[i].Published > col.Articles[j].Published })
	return nil
}

func entry(url string, data object, dir, today string) Entry {
	e := Entry{URL: url, Title: str(data, "title"), Published: str(data, "published"), Status: "published"}
	if src := str(data, "source"); src != "" {
		e.Source = path.Join(dir, src)
	}
	if d, _ := data["draft"].(bool); d {
		e.Status = "draft"
	} else if e.Published > today {
		e.Status = "scheduled"
	}
	return e
}

func obj(o object, key string) object { v, _ := o[key].(object); return v }
func str(o object, key string) string { v, _ := o[key].(string); return v }

func sortedKeys(o object) []string {
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
