package migrate

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
)

var (
	scriptElement = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	scriptType    = regexp.MustCompile(`(?i)\btype\s*=\s*["']([^"']*)["']`)
)

// pageScripts keeps the scripts of a page's body, in their order. The engine loads
// them deferred, so they still run after the page's markup is there.
func (m *siteMigration) pageScripts(p *page, body []byte, slug, address string) error {
	files := 0
	for _, s := range scriptElement.FindAllSubmatch(commentOnly.ReplaceAll(body, nil), -1) {
		kind := ""
		if found := scriptType.FindSubmatch(s[1]); found != nil {
			kind = strings.ToLower(string(found[1]))
		}
		if strings.Contains(kind, "json") {
			continue // data, which the engine writes itself
		}
		if kind != "" && kind != "text/javascript" {
			m.report.note("%s: a script of type %s was removed", address, kind)
			continue
		}
		if found := sourceAttr.FindSubmatch(s[1]); found != nil {
			ref := html.UnescapeString(string(found[1]))
			if strings.HasPrefix(ref, "assets/") {
				ref = "/" + ref
			}
			switch {
			case external.MatchString(ref):
				m.report.note("%s loads a script from another site; it can do anything on that page: %s", address, ref)
			case !strings.HasPrefix(ref, "/assets/") || strings.Contains(ref, "<?"):
				m.report.note("%s: a script was not migrated: %s", address, ref)
				continue
			}
			if !slices.Contains(p.Scripts, ref) {
				p.Scripts = append(p.Scripts, ref)
			}
			continue
		}
		code := bytes.TrimSpace(s[2])
		if len(code) == 0 {
			continue
		}
		if bytes.Contains(code, []byte("PHP removed")) || bytes.Contains(code, []byte("<?")) {
			m.report.note("%s: a script that PHP wrote into was removed", address)
			continue
		}
		files++
		to := "/assets/pages/" + slug + ".js"
		if files > 1 {
			to = fmt.Sprintf("/assets/pages/%s-%d.js", slug, files)
		}
		if err := m.save("public"+to, append(code, '\n')); err != nil {
			return err
		}
		p.Scripts = append(p.Scripts, to)
	}
	return nil
}
