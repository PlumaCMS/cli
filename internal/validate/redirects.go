package validate

import (
	"fmt"
	"strings"
)

// checkRedirects applies RED-2 and RED-3 of ROUTING-SPEC.md.
func (c *checker) checkRedirects() {
	redirects := obj(c.site, "redirects")
	from := map[string]bool{}
	for _, old := range keys(redirects) {
		if from[norm(old)] {
			c.fail("site.json", "SOT-4", "redirect %s is defined twice", old)
		}
		from[norm(old)] = true
	}
	for _, old := range keys(redirects) {
		at := fmt.Sprintf("/redirects/%s", old)
		if where := c.urls[norm(old)]; where != "" {
			c.fail("site.json", "SOT-4", "%s: %s is already defined by %s", at, old, where)
		}
		target := str(redirects, old)
		if !strings.HasPrefix(target, "/") {
			continue
		}
		path, _, _ := strings.Cut(target, "#")
		path, _, _ = strings.Cut(path, "?")
		if from[norm(path)] {
			c.fail("site.json", "RED-3", "%s points to another redirect, %s", at, target)
			continue
		}
		c.resolve("site.json", at, target)
		c.checkRef("site.json", 0, at, target, false)
	}
}
