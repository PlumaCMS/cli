package scaffold

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/DevShedLabs/lwcms-cli/internal/jsonfile"
	"github.com/DevShedLabs/lwcms-cli/internal/terms"
)

// CollectionOptions describes a new collection.
type CollectionOptions struct {
	ID, Title, Description string
	Path                   string   // default /<id>/
	Layout                 string   // blog (default) or docs
	Taxonomies             []string // id, or id=Title for one that is not declared yet
	GroupBy                string   // docs only; added to Taxonomies if missing
	Listing                string   // docs only: list (default) or topics
	Nav                    bool
}

type newCollection struct {
	Path        string   `json:"path"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Layout      string   `json:"layout,omitempty"`
	Index       string   `json:"index"`
	Taxonomies  []string `json:"taxonomies,omitempty"`
	GroupBy     string   `json:"groupBy,omitempty"`
	Listing     string   `json:"listing,omitempty"`
}

// Collection adds an empty collection to the site in dir.
func Collection(dir string, o CollectionOptions) ([]string, error) {
	if !segment.MatchString(o.ID) {
		return nil, fmt.Errorf("collection id %q must be lower-case words joined by hyphens", o.ID)
	}
	if o.Title == "" {
		o.Title = heading(o.ID)
	}
	switch o.Layout {
	case "blog":
		o.Layout = "" // the default is not written
	case "", "docs":
	default:
		return nil, fmt.Errorf("layout %q must be blog or docs", o.Layout)
	}
	if o.GroupBy != "" && o.Layout != "docs" {
		return nil, errors.New("only a docs collection can group its navigation")
	}
	switch o.Listing {
	case "list":
		o.Listing = ""
	case "":
	case "topics":
		if o.GroupBy == "" {
			return nil, errors.New("a topics listing needs --group-by")
		}
	default:
		return nil, fmt.Errorf("listing %q must be list or topics", o.Listing)
	}
	if o.Path == "" {
		o.Path = o.ID
	}
	trimmed := strings.Trim(o.Path, "/")
	if trimmed == "" {
		return nil, errors.New("a collection needs a path below the home page, such as /docs/")
	}
	for _, part := range strings.Split(trimmed, "/") {
		if !segment.MatchString(part) {
			return nil, fmt.Errorf("path part %q must be lower-case words joined by hyphens", part)
		}
	}
	o.Path = "/" + trimmed + "/"

	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	if _, ok := s.collections[o.ID]; ok {
		return nil, fmt.Errorf("site.json already has the collection %q", o.ID)
	}
	if err := s.free(o.Path); err != nil {
		return nil, err
	}
	index := "content/" + o.ID + "/index.json"
	if _, err := s.root.Lstat(index); !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s already exists", index)
	}

	wanted := o.Taxonomies
	if o.GroupBy != "" && !slices.ContainsFunc(wanted, func(v string) bool { return v == o.GroupBy || strings.HasPrefix(v, o.GroupBy+"=") }) {
		wanted = append(wanted, o.GroupBy)
	}
	var used []string
	for _, value := range wanted {
		id, title, _ := strings.Cut(value, "=")
		if !segment.MatchString(id) || id == "page" {
			return nil, fmt.Errorf("taxonomy id %q must be lower-case words joined by hyphens, and not \"page\"", id)
		}
		if err := s.declareTaxonomy(id, title); err != nil {
			return nil, err
		}
		if !slices.Contains(used, id) {
			used = append(used, id)
		}
	}

	collections, err := s.site.Child("collections")
	if err != nil {
		return nil, err
	}
	if err := collections.Put(o.ID, newCollection{o.Path, o.Title, o.Description, o.Layout, index, used, o.GroupBy, o.Listing}); err != nil {
		return nil, err
	}
	if err := s.site.Put("collections", collections); err != nil {
		return nil, err
	}
	if o.Nav {
		if err := s.addNav(o.Path); err != nil {
			return nil, err
		}
	}
	return s.add(newFile{index, []byte("{}\n")}, "site.json", s.site, s.raw)
}

// TermOptions describes a new taxonomy term.
type TermOptions struct {
	Taxonomy, Label string
	Slug            string // default from the label
	Description     string
}

// NewTerm declares a term in a taxonomy of the site in dir.
func NewTerm(dir string, o TermOptions) ([]string, error) {
	o.Label = strings.TrimSpace(o.Label)
	if o.Label == "" {
		return nil, errors.New("a term needs a label")
	}
	if o.Slug == "" {
		o.Slug = terms.Slug(o.Label)
	}
	if !segment.MatchString(o.Slug) {
		return nil, fmt.Errorf("slug %q must be lower-case words joined by hyphens; set one with --slug", o.Slug)
	}
	s, err := open(dir)
	if err != nil {
		return nil, err
	}
	defer s.root.Close()
	all, err := s.site.Child("taxonomies")
	if err != nil {
		return nil, err
	}
	if _, ok := all.Values[o.Taxonomy]; !ok {
		return nil, fmt.Errorf("site.json has no taxonomy %q; lw create collection --taxonomy declares one", o.Taxonomy)
	}
	t, err := all.Child(o.Taxonomy)
	if err != nil {
		return nil, err
	}
	declared, err := t.Child("terms")
	if err != nil {
		return nil, err
	}
	for _, slug := range declared.Keys {
		label, err := terms.Label(declared.Values[slug])
		if err != nil {
			return nil, fmt.Errorf("term %s: %w", slug, err)
		}
		if slug == o.Slug || strings.EqualFold(label, o.Label) {
			return nil, fmt.Errorf("%s already has %q (%s)", o.Taxonomy, label, slug)
		}
	}
	// TAX-7: nothing else may be at the term's page.
	for _, c := range s.collections {
		if slices.Contains(c.Taxonomies, o.Taxonomy) {
			if err := s.free(strings.TrimRight(c.Path, "/") + "/" + o.Taxonomy + "/" + o.Slug); err != nil {
				return nil, err
			}
		}
	}
	var value any = o.Label
	if o.Description != "" {
		value = terms.Described{Label: o.Label, Description: o.Description}
	}
	if err := declared.Put(o.Slug, value); err != nil {
		return nil, err
	}
	if err := t.Put("terms", declared); err != nil {
		return nil, err
	}
	if err := all.Put(o.Taxonomy, t); err != nil {
		return nil, err
	}
	if err := s.site.Put("taxonomies", all); err != nil {
		return nil, err
	}
	data, err := s.site.Format(s.raw)
	if err != nil {
		return nil, err
	}
	return []string{"site.json"}, s.rewrite("site.json", data)
}

// declareTaxonomy adds an empty taxonomy unless the site already has it.
func (s *existing) declareTaxonomy(id, title string) error {
	all, err := s.site.Child("taxonomies")
	if err != nil {
		return err
	}
	if _, ok := all.Values[id]; ok {
		return nil
	}
	if title == "" {
		title = map[string]string{"category": "Categories", "tag": "Tags"}[id]
	}
	if title == "" {
		title = heading(id)
	}
	t := jsonfile.New()
	if err := errors.Join(t.Put("title", title), t.Put("terms", jsonfile.New()), all.Put(id, t)); err != nil {
		return err
	}
	return s.site.Put("taxonomies", all)
}

func (s *existing) addNav(url string) error {
	var nav []json.RawMessage
	if raw, ok := s.site.Values["navigation"]; ok {
		if err := json.Unmarshal(raw, &nav); err != nil {
			return fmt.Errorf("navigation: %w", err)
		}
	}
	item, err := jsonfile.Marshal(link{url})
	if err != nil {
		return err
	}
	return s.site.Put("navigation", append(nav, item))
}

// heading makes a title from an id: knowledge-base becomes Knowledge Base.
func heading(id string) string {
	words := strings.Split(id, "-")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
