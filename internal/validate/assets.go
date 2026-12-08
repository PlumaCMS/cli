package validate

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// checkRef applies the asset rules of CONTENT-SPEC.md to one reference. Embedded
// references, such as an image source, must be assets when they are local.
func (c *checker) checkRef(file string, line int, at, ref string, embedded bool) {
	if !strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "//") {
		if embedded && ref != "" && !strings.Contains(ref, ":") && !strings.HasPrefix(ref, "//") {
			c.add(Error, file, line, "AST-3", "%s is a relative path; use an /assets/ URL", label(at, ref))
		}
		return
	}
	u, err := url.Parse(ref)
	if err != nil {
		c.add(Error, file, line, "AST-2", "%s is not a valid URL", label(at, ref))
		return
	}
	if !strings.HasPrefix(u.Path, "/assets/") {
		if embedded {
			c.add(Error, file, line, "AST-3", "%s must be under /assets/", label(at, ref))
		}
		return
	}
	if err := c.asset(strings.TrimPrefix(u.Path, "/")); err != nil {
		c.add(Error, file, line, "AST-2", "%s: %v", label(at, ref), err)
	}
}

func label(at, ref string) string {
	if at == "" {
		return ref
	}
	return at + " " + ref
}

// asset confirms that a file exists inside public/.
func (c *checker) asset(rel string) error {
	public, err := os.OpenRoot(filepath.Join(c.root, "public"))
	if err != nil {
		return fmt.Errorf("file not found; the site has no public directory")
	}
	defer public.Close()
	info, err := public.Stat(rel)
	if err != nil {
		return fmt.Errorf("file not found under public/: %v", cause(err))
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("is not a file")
	}
	return nil
}

// checkAssets covers the asset references held in metadata.
func (c *checker) checkAssets() {
	image := func(file, at string, o object) {
		if src := str(obj(o, "image"), "src"); src != "" {
			c.checkRef(file, 0, at+"/image/src", src, true)
		}
	}
	image("site.json", "", c.site)
	for i, v := range list(c.site, "icons") {
		icon, _ := v.(object)
		c.checkRef("site.json", 0, fmt.Sprintf("/icons/%d/src", i), str(icon, "src"), true)
	}
	if scheme := obj(c.site, "colorScheme"); scheme["toggle"] == true && !slices.ContainsFunc(list(c.site, "scripts"), func(v any) bool {
		s, _ := v.(string)
		return strings.HasSuffix(s, "/scheme.js")
	}) {
		c.add(Warning, "site.json", 0, "THM-14", "colorScheme.toggle needs a script that switches the scheme; add /assets/theme/scheme.js to scripts, or the button stays hidden")
	}
	for _, field := range []string{"styles", "scripts"} {
		for i, v := range list(c.site, field) {
			s, _ := v.(string)
			if strings.HasPrefix(s, "https://") {
				continue // AST-6 and AST-7; the schema checks its form
			}
			c.checkRef("site.json", 0, fmt.Sprintf("/%s/%d", field, i), s, true)
		}
	}
	for _, e := range c.entries {
		image(e.file, e.at, e.data)
		for _, field := range []string{"styles", "scripts"} {
			for i, v := range list(e.data, field) {
				s, _ := v.(string)
				if slices.Contains(list(c.site, field), v) {
					c.fail(e.file, "SOT-3", "%s/%s/%d repeats a site-wide file; remove it", e.at, field, i)
				}
				if field == "scripts" && strings.HasPrefix(s, "https://") {
					continue // AST-7
				}
				c.checkRef(e.file, 0, fmt.Sprintf("%s/%s/%d", e.at, field, i), s, true)
			}
		}
	}
}
