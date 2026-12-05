package validate

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

type issue struct {
	line    int
	rule    string
	message string
}

// reference is a URL found in a body.
type reference struct {
	line     int
	url      string
	embedded bool
}

// checkBody applies CONTENT-SPEC.md to one HTML body and collects its URLs.
func checkBody(src []byte) ([]issue, []reference) {
	var issues []issue
	var refs []reference
	z := html.NewTokenizer(bytes.NewReader(src))
	line, headed := 1, false
	for {
		tt := z.Next()
		raw := string(z.Raw())
		at := line
		line += strings.Count(raw, "\n")
		add := func(rule, msg string) { issues = append(issues, issue{at, rule, msg}) }
		if strings.Contains(raw, "<?") || strings.Contains(raw, "<%") {
			add("content", "server code is not allowed in a body")
		}
		switch tt {
		case html.ErrorToken:
			return issues, refs
		case html.DoctypeToken:
			add("content", "a body is a fragment and cannot declare a doctype")
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "html", "head", "body", "main":
				add("content", "<"+t.Data+"> belongs to the layout")
			case "script", "style":
				add("content", "<"+t.Data+"> is not allowed; list the file in scripts or styles")
			case "h1":
				add("content", "the layout renders the h1; start headings at h2")
				headed = true
			case "h2", "h3", "h4", "h5", "h6":
				if !headed && t.Data != "h2" {
					add("content", "the first heading must be h2, found "+t.Data)
				}
				headed = true
			}
			if strings.HasPrefix(t.Data, "lw-") {
				add("content", "unknown element <"+t.Data+">: no contract is defined for it")
			}
			hasAlt := false
			for _, a := range t.Attr {
				switch {
				case a.Key == "alt":
					hasAlt = true
				case strings.HasPrefix(a.Key, "on"):
					add("content", "event handler attribute "+a.Key+" is not allowed")
				case a.Key == "class":
					for _, c := range strings.Fields(a.Val) {
						if strings.HasPrefix(c, "lw-") {
							add("content", "class "+c+" uses the reserved lw- prefix")
						}
					}
					if t.Data == "header" && strings.Contains(" "+a.Val+" ", " site-header ") {
						add("content", "header.site-header belongs to the layout")
					}
				case a.Key == "href" || a.Key == "src" || a.Key == "poster" || a.Key == "action" || a.Key == "formaction":
					if !safeURL(a.Val) {
						add("OUT-3", "URL scheme is not allowed in "+a.Key)
					} else if a.Key == "href" || a.Key == "src" || a.Key == "poster" {
						refs = append(refs, reference{at, a.Val, a.Key != "href"})
					}
				}
			}
			if t.Data == "img" && !hasAlt {
				add("content", "img needs an alt attribute")
			}
		}
	}
}

// safeURL allows relative URLs and the schemes listed in SECURITY-SPEC.md OUT-3.
func safeURL(u string) bool {
	// Browsers ignore control characters and surrounding space inside schemes.
	u = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, u))
	i := strings.IndexAny(u, ":/?#")
	if i < 0 || u[i] != ':' {
		return true
	}
	switch strings.ToLower(u[:i]) {
	case "http", "https", "mailto", "tel":
		return true
	}
	return false
}
