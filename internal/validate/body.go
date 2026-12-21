package validate

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type issue struct {
	line    int
	rule    string
	message string
	warning bool
}

// heroElements are filled from the entry that shows a hero (HERO-4).
var heroElements = []string{"pluma-title", "pluma-subtitle", "pluma-summary", "pluma-byline"}

// articleElements are filled from the article that shows a fragment (LAY-20).
var articleElements = []string{"pluma-author"}

// reference is a URL found in a body.
type reference struct {
	line     int
	url      string
	embedded bool
}

// checkBody applies CONTENT-SPEC.md to one HTML body and collects its URLs.
func checkBody(src []byte, use string) ([]issue, []reference) {
	hero := use == heroUse
	// The elements the engine fills in this kind of file.
	var fills []string
	switch use {
	case heroUse:
		fills = heroElements
	case articleUse:
		fills = articleElements
	}
	var issues []issue
	var refs []reference
	for _, name := range slices.Concat([]string{"pluma-year"}, heroElements, articleElements) {
		if bytes.Count(src, []byte("<"+name)) != bytes.Count(src, []byte("<"+name+"></"+name+">")) {
			issues = append(issues, issue{1, "content", "write the element exactly as <" + name + "></" + name + ">", false})
		}
	}
	z := html.NewTokenizer(bytes.NewReader(src))
	line, headed, titles := 1, false, 0
	for {
		tt := z.Next()
		raw := string(z.Raw())
		at := line
		line += strings.Count(raw, "\n")
		add := func(rule, msg string) { issues = append(issues, issue{at, rule, msg, false}) }
		if strings.Contains(raw, "<?") || strings.Contains(raw, "<%") {
			add("content", "server code is not allowed in a body")
		}
		switch tt {
		case html.ErrorToken:
			if hero && titles != 1 {
				issues = append(issues, issue{1, "HERO-3", fmt.Sprintf("a hero needs exactly one h1, found %d", titles), false})
			}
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
				titles++
				if !hero {
					add("content", "the layout renders the h1; start headings at h2")
				}
				headed = true
			case "h2", "h3", "h4", "h5", "h6":
				if !hero && !headed && t.Data != "h2" {
					add("content", "the first heading must be h2, found "+t.Data)
				}
				headed = true
			}
			form := t.Data == "pluma-form" && len(t.Attr) == 1 && t.Attr[0].Key == "name"
			known := slices.Contains(heroElements, t.Data) || slices.Contains(articleElements, t.Data)
			filled := known && len(t.Attr) == 0
			switch {
			case filled && !slices.Contains(fills, t.Data):
				where := heroUse
				if slices.Contains(articleElements, t.Data) {
					where = articleUse
				}
				add("content", "<"+t.Data+"> is filled from the page, and only works in "+where)
			case strings.HasPrefix(t.Data, "pluma-") && !form && !filled && (t.Data != "pluma-year" || len(t.Attr) > 0):
				add("content", "unknown element <"+t.Data+">: no contract is defined for it")
			}
			hasAlt := false
			for _, a := range t.Attr {
				switch {
				case a.Key == "alt":
					hasAlt = true
				case a.Key == "style":
					issues = append(issues, issue{at, "content", "the security policy blocks style attributes; use the theme", true})
				case strings.HasPrefix(a.Key, "on"):
					add("content", "event handler attribute "+a.Key+" is not allowed")
				case a.Key == "class":
					for _, c := range strings.Fields(a.Val) {
						if strings.HasPrefix(c, "pluma-") {
							add("content", "class "+c+" uses the reserved pluma- prefix")
						}
					}
					if t.Data == "header" && strings.Contains(" "+a.Val+" ", " site-header ") {
						add("content", "header.site-header belongs to the layout")
					}
				case a.Key == "srcset":
					if plainHTTP(a.Val) {
						add("OUT-4", "srcset loads an image over http; use https")
					}
				case a.Key == "href" || a.Key == "src" || a.Key == "poster" || a.Key == "action" || a.Key == "formaction":
					if !safeURL(a.Val) {
						add("OUT-3", "URL scheme is not allowed in "+a.Key)
					} else if (a.Key == "src" || a.Key == "poster") && plainHTTP(a.Val) {
						add("OUT-4", a.Key+" loads a resource over http; use https")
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

// mixedSections reports a body with both top-level sections and content outside them.
func mixedSections(src []byte) bool {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(bytes.NewReader(src), body)
	if err != nil {
		return false
	}
	var sections, loose bool
	for _, n := range nodes {
		switch {
		case n.Type == html.ElementNode && n.Data == "section":
			sections = true
		case n.Type == html.ElementNode || n.Type == html.TextNode && strings.TrimSpace(n.Data) != "":
			loose = true
		}
	}
	return sections && loose
}

// plainHTTP reports whether a resource address, or a srcset list of them, uses http.
func plainHTTP(v string) bool {
	for _, part := range strings.Split(v, ",") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(part)), "http://") {
			return true
		}
	}
	return false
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
