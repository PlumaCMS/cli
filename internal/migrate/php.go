package migrate

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// A small subset of PHP, enough to settle the partials that a page fills in with
// its own variables: a hero that shows a page's title, or a different layout when
// $has_full_hero is set. Anything outside the subset is left alone, so the PHP
// removal that follows still reports it. Nothing here runs PHP.

var errUnsupported = errors.New("not in the supported PHP subset")

// assignment finds a variable given a plain value: a string, true, false or null.
var assignment = regexp.MustCompile(`\$([A-Za-z_]\w*)\s*=\s*(?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\$]|\\.)*)"|(true|false|null))\s*;`)

// pageVariables lists the plain values a page gives its variables. The first
// assignment of a name wins.
func pageVariables(src []byte) map[string]any {
	vars := map[string]any{}
	for _, f := range assignment.FindAllSubmatch(src, -1) {
		name := string(f[1])
		if _, seen := vars[name]; seen {
			continue
		}
		switch {
		case f[4] != nil:
			vars[name] = map[string]any{"true": true, "false": false, "null": nil}[string(f[4])]
		case f[2] != nil || f[3] == nil:
			vars[name] = unescape(string(f[2]))
		default:
			vars[name] = unescape(string(f[3]))
		}
	}
	return vars
}

func unescape(s string) string {
	return strings.NewReplacer(`\'`, `'`, `\"`, `"`, `\\`, `\`).Replace(s)
}

var (
	templateBlock = regexp.MustCompile(`(?s)<\?(php\b|=)(.*?)(?:\?>\n?|\z)`)
	ifOpen        = regexp.MustCompile(`(?s)^\s*(if|elseif)\s*\((.*)\)\s*:\s*$`)
	elseOnly      = regexp.MustCompile(`^\s*else\s*:\s*$`)
	endIf         = regexp.MustCompile(`^\s*endif\s*;?\s*$`)
	echoOnly      = regexp.MustCompile(`(?s)^\s*echo\s+(.*?);?\s*$`)
)

// settle evaluates the conditions and echoes of a partial against vars. It returns
// the partial unchanged when any of them is outside the subset.
func settle(src []byte, vars map[string]any) []byte {
	type frame struct{ taken, active, parent bool }
	var out bytes.Buffer
	var stack []frame
	live := func() bool { return len(stack) == 0 || stack[len(stack)-1].active }
	last := 0
	for _, at := range templateBlock.FindAllSubmatchIndex(src, -1) {
		if live() {
			out.Write(src[last:at[0]])
		}
		last = at[1]
		kind, code := string(src[at[2]:at[3]]), string(src[at[4]:at[5]])
		if kind == "=" {
			code = "echo " + code
		}
		code = strings.TrimSpace(code)
		switch {
		case ifOpen.MatchString(code):
			m := ifOpen.FindStringSubmatch(code)
			value, err := evaluate(m[2], vars)
			if err != nil {
				return src
			}
			if m[1] == "if" {
				parent := live()
				stack = append(stack, frame{taken: parent && truthy(value), active: parent && truthy(value), parent: parent})
				continue
			}
			if len(stack) == 0 {
				return src
			}
			top := &stack[len(stack)-1]
			top.active = top.parent && !top.taken && truthy(value)
			top.taken = top.taken || top.active
		case elseOnly.MatchString(code):
			if len(stack) == 0 {
				return src
			}
			top := &stack[len(stack)-1]
			top.active = top.parent && !top.taken
			top.taken = true
		case endIf.MatchString(code):
			if len(stack) == 0 {
				return src
			}
			stack = stack[:len(stack)-1]
		case echoOnly.MatchString(code):
			if !live() {
				continue
			}
			value, err := evaluate(echoOnly.FindStringSubmatch(code)[1], vars)
			if err != nil {
				return src
			}
			out.WriteString(text(value))
		default:
			if live() {
				out.Write(src[at[0]:at[1]]) // left for the removal that follows
			}
		}
	}
	if len(stack) != 0 {
		return src
	}
	out.Write(src[last:])
	return out.Bytes()
}

func truthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != "" && v != "0"
	}
	return true
}

func text(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case bool:
		if v {
			return "1"
		}
		return ""
	}
	return fmt.Sprint(v)
}

// evaluate computes an expression of variables, strings, true, false, null,
// isset, empty, htmlspecialchars, !, && and ||, comparisons, ?: and . joining.
func evaluate(expr string, vars map[string]any) (any, error) {
	p := &parser{src: expr, vars: vars}
	value, err := p.ternary()
	if err == nil {
		p.space()
		if p.at < len(p.src) {
			err = errUnsupported
		}
	}
	return value, err
}

type parser struct {
	src  string
	at   int
	vars map[string]any
}

func (p *parser) space() {
	for p.at < len(p.src) && strings.ContainsRune(" \t\r\n", rune(p.src[p.at])) {
		p.at++
	}
}

func (p *parser) eat(token string) bool {
	p.space()
	if strings.HasPrefix(p.src[p.at:], token) {
		p.at += len(token)
		return true
	}
	return false
}

func (p *parser) ternary() (any, error) {
	cond, err := p.or()
	for err == nil && p.eat("??") {
		var right any
		right, err = p.or()
		if cond == nil {
			cond = right
		}
	}
	if err != nil || !p.eat("?") {
		return cond, err
	}
	yes, err := p.ternary()
	if err != nil || !p.eat(":") {
		return nil, errUnsupported
	}
	no, err := p.ternary()
	if truthy(cond) {
		return yes, err
	}
	return no, err
}

func (p *parser) or() (any, error) {
	left, err := p.and()
	for err == nil && p.eat("||") {
		var right any
		right, err = p.and()
		left = truthy(left) || truthy(right)
	}
	return left, err
}

func (p *parser) and() (any, error) {
	left, err := p.compare()
	for err == nil && p.eat("&&") {
		var right any
		right, err = p.compare()
		left = truthy(left) && truthy(right)
	}
	return left, err
}

func (p *parser) compare() (any, error) {
	left, err := p.join()
	if err != nil {
		return nil, err
	}
	for _, op := range []string{"===", "!==", "==", "!="} {
		if p.eat(op) {
			right, err := p.join()
			same := text(left) == text(right) && (left == nil) == (right == nil)
			if strings.HasPrefix(op, "!") {
				same = !same
			}
			return same, err
		}
	}
	return left, nil
}

func (p *parser) join() (any, error) {
	left, err := p.unary()
	for err == nil && p.eat(".") {
		var right any
		right, err = p.unary()
		left = text(left) + text(right)
	}
	return left, err
}

func (p *parser) unary() (any, error) {
	if p.eat("!") {
		value, err := p.unary()
		return !truthy(value), err
	}
	return p.primary()
}

var (
	variableName = regexp.MustCompile(`^\$([A-Za-z_]\w*)`)
	wordName     = regexp.MustCompile(`^[A-Za-z_]\w*`)
	quoted       = regexp.MustCompile(`^(?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\$]|\\.)*)")`)
)

func (p *parser) primary() (any, error) {
	p.space()
	rest := p.src[p.at:]
	switch {
	case p.eat("("):
		value, err := p.ternary()
		if err != nil || !p.eat(")") {
			return nil, errUnsupported
		}
		return value, nil
	case quoted.MatchString(rest):
		m := quoted.FindStringSubmatch(rest)
		p.at += len(m[0])
		return unescape(m[1] + m[2]), nil
	case variableName.MatchString(rest):
		m := variableName.FindStringSubmatch(rest)
		p.at += len(m[0])
		value, known := p.vars[m[1]]
		if !known {
			return nil, nil // an unset variable reads as null
		}
		return value, nil
	case wordName.MatchString(rest):
		word := wordName.FindString(rest)
		p.at += len(word)
		switch strings.ToLower(word) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		case "null":
			return nil, nil
		case "isset", "empty", "htmlspecialchars":
			return p.call(strings.ToLower(word))
		}
	}
	return nil, errUnsupported
}

func (p *parser) call(name string) (any, error) {
	if !p.eat("(") {
		return nil, errUnsupported
	}
	value, err := p.ternary()
	if err != nil || !p.eat(")") {
		return nil, errUnsupported
	}
	switch name {
	case "isset":
		return value != nil, nil
	case "empty":
		return !truthy(value), nil
	}
	return text(value), nil // htmlspecialchars: the page's own text is already HTML
}
