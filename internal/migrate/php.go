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

var templateBlock = regexp.MustCompile(`(?s)<\?(php\b|=)(.*?)(?:\?>\n?|\z)`)

// unit is one construct inside a PHP block.
type unit struct {
	kind string // if, elseif, else, end, assign, echo, other
	cond string // the condition of an if or elseif
	name string // the variable of an assignment
	expr string // the expression of an assignment or echo
	text string // the source, to leave behind when it cannot be settled
}

var (
	ifHead  = regexp.MustCompile(`^(?:\}\s*)?(else\s*if|elseif|if)\s*\(`)
	elseTop = regexp.MustCompile(`^(?:\}\s*)?else\s*[{:]`)
	endTop  = regexp.MustCompile(`^(?:\}|endif\s*;?)`)
	echoTop = regexp.MustCompile(`^echo\s+`)
	setTop  = regexp.MustCompile(`^\$([A-Za-z_]\w*)\s*=[^=]`)
	loopTop = regexp.MustCompile(`^(?:\}\s*)?(?:for|foreach|while|switch|do|try|function)\b`)
)

// balanced returns the text up to the parenthesis that closes the one before from.
func balanced(code string, from int) (string, int, bool) {
	depth, quote := 1, byte(0)
	for i := from; i < len(code); i++ {
		c := code[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth == 0 {
				return code[from:i], i + 1, true
			}
		}
	}
	return "", 0, false
}

// statementEnd finds the ; that ends a statement, outside quotes and brackets.
func statementEnd(code string) int {
	depth, quote := 0, byte(0)
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == ';' && depth == 0:
			return i
		}
	}
	return len(code)
}

// units splits a block. It reports false for loops and other structures it cannot follow.
func units(code string) ([]unit, bool) {
	var out []unit
	for {
		code = strings.TrimLeft(code, " \t\r\n;")
		if code == "" {
			return out, true
		}
		switch {
		case loopTop.MatchString(code):
			return nil, false
		case ifHead.MatchString(code):
			head := ifHead.FindStringSubmatchIndex(code)
			cond, next, ok := balanced(code, head[1])
			rest := strings.TrimLeft(code[next:], " \t\r\n")
			if !ok || rest == "" || (rest[0] != '{' && rest[0] != ':') {
				return nil, false
			}
			kind := "if"
			if keyword := code[head[2]:head[3]]; keyword != "if" {
				kind = "elseif"
			}
			out = append(out, unit{kind: kind, cond: cond, text: strings.TrimSpace(code[:len(code)-len(rest)+1])})
			code = rest[1:]
		case elseTop.MatchString(code):
			at := elseTop.FindStringIndex(code)
			out = append(out, unit{kind: "else", text: strings.TrimSpace(code[:at[1]])})
			code = code[at[1]:]
		case endTop.MatchString(code):
			at := endTop.FindStringIndex(code)
			out = append(out, unit{kind: "end", text: strings.TrimSpace(code[:at[1]])})
			code = code[at[1]:]
		default:
			end := statementEnd(code)
			statement := strings.TrimSpace(code[:end])
			if strings.ContainsAny(statement, "{}") && !echoTop.MatchString(statement) && !setTop.MatchString(statement) {
				return nil, false
			}
			switch {
			case echoTop.MatchString(statement):
				out = append(out, unit{kind: "echo", expr: statement[len(echoTop.FindString(statement)):], text: statement + ";"})
			case setTop.MatchString(statement):
				m := setTop.FindStringSubmatch(statement)
				out = append(out, unit{kind: "assign", name: m[1], expr: strings.TrimSpace(statement[strings.Index(statement, "=")+1:]), text: statement + ";"})
			default:
				out = append(out, unit{kind: "other", text: statement + ";"})
			}
			if end >= len(code) {
				return out, true
			}
			code = code[end+1:]
		}
	}
}

// settle evaluates the conditions, assignments and echoes of a partial against vars. A
// condition that needs something else, such as a constant, is kept as PHP with what is
// inside it settled. It returns the partial unchanged when it holds a loop or other
// structure it cannot follow.
func settle(src []byte, given map[string]any) []byte {
	vars := make(map[string]any, len(given))
	for k, v := range given {
		vars[k] = v
	}
	type frame struct{ taken, active, parent, opaque bool }
	var out bytes.Buffer
	var stack []frame
	live := func() bool { return len(stack) == 0 || stack[len(stack)-1].active }
	keep := func(u unit) {
		out.WriteString("<?php " + u.text + " ?>")
	}
	last := 0
	for _, at := range templateBlock.FindAllSubmatchIndex(src, -1) {
		if live() {
			out.Write(src[last:at[0]])
		}
		last = at[1]
		kind, code := string(src[at[2]:at[3]]), comments.ReplaceAllString(string(src[at[4]:at[5]]), "")
		if kind == "=" {
			code = "echo " + code
		}
		parts, ok := units(code)
		if !ok {
			return src
		}
		for _, u := range parts {
			switch u.kind {
			case "if":
				parent := live()
				value, err := evaluate(u.cond, vars)
				switch {
				case err != nil:
					if parent {
						keep(u)
					}
					stack = append(stack, frame{taken: true, active: parent, parent: parent, opaque: true})
				default:
					stack = append(stack, frame{taken: parent && truthy(value), active: parent && truthy(value), parent: parent})
				}
			case "elseif", "else":
				if len(stack) == 0 {
					return src
				}
				top := &stack[len(stack)-1]
				if top.opaque {
					if top.parent {
						keep(u)
					}
					continue
				}
				value := any(true)
				if u.kind == "elseif" {
					var err error
					if value, err = evaluate(u.cond, vars); err != nil {
						return src
					}
				}
				top.active = top.parent && !top.taken && truthy(value)
				top.taken = top.taken || top.active
			case "end":
				if len(stack) == 0 {
					return src
				}
				if top := stack[len(stack)-1]; top.opaque && top.parent {
					keep(u)
				}
				stack = stack[:len(stack)-1]
			case "assign":
				if !live() {
					continue
				}
				value, err := evaluate(u.expr, vars)
				if err != nil {
					delete(vars, u.name)
					keep(u)
					continue
				}
				vars[u.name] = value
			case "echo":
				if !live() {
					continue
				}
				value, err := evaluate(u.expr, vars)
				if err != nil {
					keep(u)
					continue
				}
				out.WriteString(text(value))
			default:
				if live() {
					keep(u)
				}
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
	quoted       = regexp.MustCompile(`^(?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\]|\\.)*)")`)
	interpolated = regexp.MustCompile(`\{\$([A-Za-z_]\w*)\}|\$([A-Za-z_]\w*)`)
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
		if rest[0] == '\'' {
			return unescape(m[1]), nil
		}
		// Double quotes read their variables.
		return unescape(interpolated.ReplaceAllStringFunc(m[2], func(ref string) string {
			name := strings.Trim(ref, "{}$")
			return text(p.vars[name])
		})), nil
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
