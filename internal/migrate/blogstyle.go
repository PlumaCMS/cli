package migrate

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/DevShedLabs/lwcms-cli/internal/jsonfile"
)

var (
	clashing  = regexp.MustCompile(`\.(article-header|article-body|article|collection-item|collection|terms)([^A-Za-z0-9_-]|$)`)
	classList = regexp.MustCompile(`(\sclass\s*=\s*)(?:"([^"]*)"|'([^']*)')`)
)

// selectors applies a rewrite to every selector list of a stylesheet.
func selectors(css []byte, rewrite func(string) string) []byte {
	return selectorPrelude.ReplaceAllFunc(css, func(prelude []byte) []byte {
		// Comments before a rule are part of the match and stay as they are.
		start := 0
		if end := bytes.LastIndex(prelude, []byte("*/")); end >= 0 {
			start = end + 2
		}
		text := string(prelude[start : len(prelude)-1]) // without the brace
		if strings.HasPrefix(strings.TrimSpace(text), "@") {
			return prelude
		}
		return append(append(slices.Clone(prelude[:start]), rewrite(text)...), '{')
	})
}

// renameClashes renames old classes that share a name with a standard article class.
func (m *siteMigration) renameClashes(css []byte) []byte {
	return selectors(css, func(list string) string {
		for _, found := range clashing.FindAllStringSubmatch(list, -1) {
			if !slices.Contains(m.renamed, found[1]) {
				m.renamed = append(m.renamed, found[1])
				m.report.note("the old styles used the class %s for something else than a blog post; it is now page-%s", found[1], found[1])
			}
		}
		// Twice, because neighbors such as .article.collection share their boundary.
		return clashing.ReplaceAllString(clashing.ReplaceAllString(list, ".page-${1}${2}"), ".page-${1}${2}")
	})
}

// renameInContent gives the migrated pages the same new names. Posts are not touched.
func (m *siteMigration) renameInContent() error {
	if len(m.renamed) == 0 {
		return nil
	}
	root := filepath.Join(m.work, "content")
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p == filepath.Join(root, "blog") {
			return filepath.SkipDir
		}
		if d.IsDir() || filepath.Ext(p) != ".html" {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		changed := classList.ReplaceAllFunc(data, func(attr []byte) []byte {
			found := classList.FindSubmatch(attr)
			names := strings.Fields(string(found[2]) + string(found[3]))
			renamed := false
			for i, name := range names {
				if slices.Contains(m.renamed, name) {
					names[i], renamed = "page-"+name, true
				}
			}
			if !renamed {
				return attr
			}
			return []byte(string(found[1]) + `"` + strings.Join(names, " ") + `"`)
		})
		if bytes.Equal(changed, data) {
			return nil
		}
		return os.WriteFile(p, changed, 0o644)
	})
}

// blogHasHero reports whether the old blog showed the pages' hero above its listing.
func (m *siteMigration) blogHasHero() bool {
	data, err := m.old.ReadFile("public/blog/index.php")
	if err != nil {
		return false
	}
	for _, found := range include.FindAllSubmatch(data, -1) {
		if string(found[1]) == "hero" {
			return true
		}
	}
	return false
}

var heroStart = regexp.MustCompile(`^(\s*)(?:section)?\.hero(\.small-hero)?([\s:>]|$)`)

// listingSelectors adds, next to each hero selector, the one for the same part of the
// listing's banner. The small hero keeps its higher rank.
func listingSelectors(list string) string {
	parts := strings.Split(list, ",")
	var added []string
	for _, part := range parts {
		found := heroStart.FindStringSubmatch(part)
		if found == nil {
			continue
		}
		banner := ".blog.collection-index .banner"
		if found[2] != "" {
			banner += ".banner"
		}
		rest := strings.TrimRight(part[len(found[0])-len(found[3]):], " \t\r\n")
		rest = strings.NewReplacer(".hero-title", "h1", ".hero-text", ".subtitle").Replace(rest)
		added = append(added, found[1]+banner+rest)
	}
	if added == nil {
		return list
	}
	last := parts[len(parts)-1]
	space := last[len(strings.TrimRight(last, " \t\r\n")):]
	return strings.TrimRight(list, " \t\r\n") + "," + strings.Join(added, ",") + space
}

// heroOnListing gives the blog's banner the look of the old hero.
func (m *siteMigration) heroOnListing() error {
	if !m.blogHasHero() {
		return nil
	}
	for _, style := range append([]string{m.headSheet}, m.styles...) {
		if !strings.HasPrefix(style, "/") {
			continue
		}
		file := filepath.Join(m.work, "public", filepath.FromSlash(style))
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if changed := selectors(data, listingSelectors); !bytes.Equal(changed, data) {
			if err := os.WriteFile(file, changed, 0o644); err != nil {
				return err
			}
		}
	}
	m.report.note("the old blog listing had a hero; its styles now also apply to the listing's banner (set collections.blog.banner for its text). Posts show their title inside the article")
	return nil
}

var indexLimit = regexp.MustCompile(`->\s*setIndexLimit\(\s*(\d+)\s*\)`)

// blogPageSize keeps the number of posts the old listing showed.
func (m *siteMigration) blogPageSize(blog *jsonfile.Object) error {
	data, err := m.old.ReadFile("public/blog/index.php")
	if err != nil {
		return nil
	}
	found := indexLimit.FindSubmatch(data)
	if found == nil {
		return nil
	}
	if size, err := strconv.Atoi(string(found[1])); err == nil && size > 0 {
		return blog.Put("pageSize", size)
	}
	return nil
}
