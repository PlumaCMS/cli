// Package terms declares taxonomy terms in site.json.
package terms

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/DevShedLabs/lwcms-cli/internal/jsonfile"
)

var separators = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns text into a URL slug. Characters outside a-z and 0-9 separate words.
func Slug(text string) string {
	text = strings.NewReplacer("'", "", "’", "").Replace(strings.ToLower(text))
	return strings.Trim(separators.ReplaceAllString(text, "-"), "-")
}

// titles names the taxonomies that can be created without being asked for a title.
var titles = map[string]string{"category": "Categories", "tag": "Tags"}

// Described is a term written with a description; other terms are just their label.
type Described struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Label reads the label of a term in either form.
func Label(raw json.RawMessage) (string, error) {
	var label string
	if err := json.Unmarshal(raw, &label); err == nil {
		return label, nil
	}
	var described Described
	err := json.Unmarshal(raw, &described)
	return described.Label, err
}

// Use returns the slug of the term in taxonomy matching value, which may be a slug
// or a label. With create, a missing term (and a standard taxonomy) is declared in
// site; otherwise it is an error. The returned label is the declared one.
func Use(site *jsonfile.Object, taxonomy, value string, create bool) (slug, label string, added bool, err error) {
	value = strings.TrimSpace(value)
	all, err := site.Child("taxonomies")
	if err != nil {
		return "", "", false, err
	}
	if _, ok := all.Values[taxonomy]; !ok && (!create || titles[taxonomy] == "") {
		return "", "", false, fmt.Errorf("site.json has no taxonomy %q", taxonomy)
	}
	t, err := all.Child(taxonomy)
	if err != nil {
		return "", "", false, err
	}
	if _, ok := t.Values["title"]; !ok {
		if err := t.Put("title", titles[taxonomy]); err != nil {
			return "", "", false, err
		}
	}
	declared, err := t.Child("terms")
	if err != nil {
		return "", "", false, err
	}
	for _, s := range declared.Keys {
		l, err := Label(declared.Values[s])
		if err != nil {
			return "", "", false, fmt.Errorf("term %s: %w", s, err)
		}
		if s == value || strings.EqualFold(l, value) {
			return s, l, false, nil
		}
	}
	slug = Slug(value)
	if slug == "" {
		return "", "", false, fmt.Errorf("cannot make a slug from the %s %q; declare it in site.json", taxonomy, value)
	}
	if _, clash := declared.Values[slug]; clash {
		return "", "", false, fmt.Errorf("%s %q would share the slug %q with a different term", taxonomy, value, slug)
	}
	if !create {
		return "", "", false, fmt.Errorf("%s %q is not declared in site.json; use --new-terms to add it", taxonomy, value)
	}
	if err := declared.Put(slug, value); err != nil {
		return "", "", false, err
	}
	if err := t.Put("terms", declared); err != nil {
		return "", "", false, err
	}
	if err := all.Put(taxonomy, t); err != nil {
		return "", "", false, err
	}
	return slug, value, true, site.Put("taxonomies", all)
}

// Allow adds taxonomy to the ones a collection uses.
func Allow(site *jsonfile.Object, collection, taxonomy string) error {
	all, err := site.Child("collections")
	if err != nil {
		return err
	}
	c, err := all.Child(collection)
	if err != nil {
		return err
	}
	var used []string
	if raw, ok := c.Values["taxonomies"]; ok {
		if err := json.Unmarshal(raw, &used); err != nil {
			return fmt.Errorf("collection %s: %w", collection, err)
		}
	}
	if slices.Contains(used, taxonomy) {
		return nil
	}
	if err := c.Put("taxonomies", append(used, taxonomy)); err != nil {
		return err
	}
	if err := all.Put(collection, c); err != nil {
		return err
	}
	return site.Put("collections", all)
}
