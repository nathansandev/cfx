package query

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type Span struct{ Start, End, Line, Column int }
type Error struct {
	Kind    string
	Message string
	Span    Span
}

func (e *Error) Error() string {
	return fmt.Sprintf("cfxq: %s at byte %d (line %d, column %d): %s", e.Kind, e.Span.Start, e.Span.Line, e.Span.Column, e.Message)
}

type Limits struct {
	InputBytes, QueryBytes, ASTNodes, CallDepth, PathSteps int64
	Results, VisitedElements, StringBytes, OutputBytes     int64
}

func CheckInputBytes(size int64, limits Limits) error {
	if size < 0 {
		return fmt.Errorf("cfxq: input size cannot be negative")
	}
	if size > limits.normalized().InputBytes {
		return fmt.Errorf("cfxq: input byte limit exceeded")
	}
	return nil
}

var DefaultLimits = Limits{16 << 20, 1 << 20, 100000, 128, 256, 100000, 1000000, 16 << 20, 64 << 20}
var HardLimits = Limits{64 << 20, 4 << 20, 400000, 256, 1024, 400000, 4000000, 64 << 20, 256 << 20}

func (l Limits) normalized() Limits {
	d := DefaultLimits
	if l.InputBytes > 0 {
		d.InputBytes = l.InputBytes
	}
	if l.QueryBytes > 0 {
		d.QueryBytes = l.QueryBytes
	}
	if l.ASTNodes > 0 {
		d.ASTNodes = l.ASTNodes
	}
	if l.CallDepth > 0 {
		d.CallDepth = l.CallDepth
	}
	if l.PathSteps > 0 {
		d.PathSteps = l.PathSteps
	}
	if l.Results > 0 {
		d.Results = l.Results
	}
	if l.VisitedElements > 0 {
		d.VisitedElements = l.VisitedElements
	}
	if l.StringBytes > 0 {
		d.StringBytes = l.StringBytes
	}
	if l.OutputBytes > 0 {
		d.OutputBytes = l.OutputBytes
	}
	return d
}

var limitNames = []string{"input-bytes", "query-bytes", "ast-nodes", "call-depth", "path-steps", "results", "visited-elements", "string-bytes", "output-bytes"}

func ParseLimitOverrides(items []string) (Limits, error) {
	l, seen := DefaultLimits, map[string]bool{}
	for _, item := range items {
		parts := strings.Split(item, "=")
		if len(parts) != 2 {
			return Limits{}, fmt.Errorf("invalid limit %q: expected NAME=VALUE", item)
		}
		name := parts[0]
		found := false
		for _, n := range limitNames {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			return Limits{}, fmt.Errorf("unknown limit %q", name)
		}
		if seen[name] {
			return Limits{}, fmt.Errorf("duplicate limit %q", name)
		}
		seen[name] = true
		if parts[1] == "" {
			return Limits{}, fmt.Errorf("invalid limit value %q", parts[1])
		}
		for _, c := range parts[1] {
			if c < '0' || c > '9' {
				return Limits{}, fmt.Errorf("limit %q must be a positive base-10 integer", name)
			}
		}
		v, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || v <= 0 {
			return Limits{}, fmt.Errorf("limit %q must be a positive base-10 integer", name)
		}
		var hard int64
		switch name {
		case "input-bytes":
			hard = HardLimits.InputBytes
		case "query-bytes":
			hard = HardLimits.QueryBytes
		case "ast-nodes":
			hard = HardLimits.ASTNodes
		case "call-depth":
			hard = HardLimits.CallDepth
		case "path-steps":
			hard = HardLimits.PathSteps
		case "results":
			hard = HardLimits.Results
		case "visited-elements":
			hard = HardLimits.VisitedElements
		case "string-bytes":
			hard = HardLimits.StringBytes
		case "output-bytes":
			hard = HardLimits.OutputBytes
		}
		if v > hard {
			return Limits{}, fmt.Errorf("limit %q exceeds hard ceiling %d", name, hard)
		}
		switch name {
		case "input-bytes":
			l.InputBytes = v
		case "query-bytes":
			l.QueryBytes = v
		case "ast-nodes":
			l.ASTNodes = v
		case "call-depth":
			l.CallDepth = v
		case "path-steps":
			l.PathSteps = v
		case "results":
			l.Results = v
		case "visited-elements":
			l.VisitedElements = v
		case "string-bytes":
			l.StringBytes = v
		case "output-bytes":
			l.OutputBytes = v
		}
	}
	return l, nil
}

type nodeKind uint8

const (
	nIdentity nodeKind = iota
	nPath
	nLiteral
	nCall
	nBuiltin
	nArray
	nObject
	nComma
	nPipe
	nCompare
	nAdd
	nGroup
)

type pathStep struct {
	kind  byte
	key   string
	index int
}
type member struct {
	key  string
	expr *node
}
type node struct {
	kind     nodeKind
	span     Span
	value    Value
	name, op string
	steps    []pathStep
	children []*node
	members  []member
}
type token struct {
	text, kind string
	start, end int
}

type parser struct {
	src               string
	tokens            []token
	pos, nodes, depth int
	limits            Limits
}

func Parse(src string, limits Limits) (*Program, error) {
	l := limits.normalized()
	if int64(len(src)) > l.QueryBytes {
		return nil, &Error{Kind: "parse", Message: "query byte limit exceeded", Span: positionSpan(src, 0, len(src))}
	}
	ts, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{src: src, tokens: ts, limits: l}
	root, err := p.parseComma()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != "eof" {
		return nil, p.fail(p.peek(), "trailing input")
	}
	return &Program{source: src, root: root, limits: l}, nil
}

func lex(src string) ([]token, error) {
	out := []token{}
	for i := 0; i < len(src); {
		if src[i] == ' ' || src[i] == '\t' || src[i] == '\r' || src[i] == '\n' {
			i++
			continue
		}
		start := i
		c := src[i]
		if c == '"' {
			i++
			escaped := false
			for i < len(src) {
				x := src[i]
				i++
				if escaped {
					escaped = false
					continue
				}
				if x == '\\' {
					escaped = true
					continue
				}
				if x == '"' {
					break
				}
			}
			if i > len(src) || src[i-1] != '"' {
				return nil, &Error{Kind: "parse", Message: "unterminated string", Span: positionSpan(src, start, len(src))}
			}
			var value string
			if err := json.Unmarshal([]byte(src[start:i]), &value); err != nil {
				return nil, &Error{Kind: "parse", Message: "malformed string literal", Span: positionSpan(src, start, i)}
			}
			out = append(out, token{src[start:i], "string", start, i})
			continue
		}
		if isDigit(c) || c == '-' {
			if src[i] == '-' {
				i++
			}
			for i < len(src) && isDigit(src[i]) {
				i++
			}
			if i < len(src) && src[i] == '.' {
				i++
				for i < len(src) && isDigit(src[i]) {
					i++
				}
			}
			if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
				i++
				if i < len(src) && (src[i] == '+' || src[i] == '-') {
					i++
				}
				for i < len(src) && isDigit(src[i]) {
					i++
				}
			}
			out = append(out, token{src[start:i], "number", start, i})
			continue
		}
		if isIdentStart(c) {
			i++
			for i < len(src) && isIdent(src[i]) {
				i++
			}
			out = append(out, token{src[start:i], "ident", start, i})
			continue
		}
		if i+1 < len(src) && strings.Contains(" == != <= >= ", " "+src[i:i+2]+" ") {
			i += 2
			out = append(out, token{src[start:i], "op", start, i})
			continue
		}
		if strings.ContainsRune(".|,+()[]{}:", rune(c)) {
			i++
			out = append(out, token{src[start:i], string(c), start, i})
			continue
		}
		if strings.ContainsRune("<>", rune(c)) {
			i++
			out = append(out, token{src[start:i], "op", start, i})
			continue
		}
		return nil, &Error{Kind: "parse", Message: fmt.Sprintf("unexpected character %q", c), Span: positionSpan(src, i, i+1)}
	}
	out = append(out, token{"", "eof", len(src), len(src)})
	return out, nil
}
func isDigit(c byte) bool      { return c >= '0' && c <= '9' }
func isIdentStart(c byte) bool { return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
func isIdent(c byte) bool      { return isIdentStart(c) || isDigit(c) }
func positionSpan(s string, start, end int) Span {
	line, col := 1, 1
	for i := 0; i < start && i < len(s); i++ {
		if s[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return Span{start, end, line, col}
}

func (p *parser) peek() token { return p.tokens[p.pos] }
func (p *parser) take() token {
	t := p.peek()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return t
}
func (p *parser) accept(text string) (token, bool) {
	if p.peek().text == text {
		return p.take(), true
	}
	return token{}, false
}
func (p *parser) fail(t token, msg string) error {
	return &Error{Kind: "parse", Message: msg, Span: positionSpan(p.src, t.start, t.end)}
}
func (p *parser) make(n node) (*node, error) {
	p.nodes++
	if int64(p.nodes) > p.limits.ASTNodes {
		return nil, &Error{Kind: "parse", Message: "AST node limit exceeded", Span: n.span}
	}
	return &n, nil
}
func (p *parser) parseComma() (*node, error) {
	first, e := p.parsePipe()
	if e != nil {
		return nil, e
	}
	xs := []*node{first}
	for {
		t, ok := p.accept(",")
		if !ok {
			break
		}
		next, e := p.parsePipe()
		if e != nil {
			return nil, e
		}
		xs = append(xs, next)
		if len(xs) == 1 {
			return nil, p.fail(t, "expected expression after comma")
		}
	}
	if len(xs) == 1 {
		return first, nil
	}
	return p.make(node{kind: nComma, span: Span{first.span.Start, xs[len(xs)-1].span.End, first.span.Line, first.span.Column}, children: xs})
}
func (p *parser) parsePipe() (*node, error) {
	n, e := p.parseCompare()
	if e != nil {
		return nil, e
	}
	for {
		if _, ok := p.accept("|"); !ok {
			break
		}
		r, e := p.parseCompare()
		if e != nil {
			return nil, e
		}
		n, e = p.make(node{kind: nPipe, span: Span{n.span.Start, r.span.End, n.span.Line, n.span.Column}, children: []*node{n, r}})
		if e != nil {
			return nil, e
		}
	}
	return n, nil
}
func (p *parser) parseCompare() (*node, error) {
	n, e := p.parseAdd()
	if e != nil {
		return nil, e
	}
	if p.peek().kind == "op" {
		op := p.take()
		r, e := p.parseAdd()
		if e != nil {
			return nil, e
		}
		n, e = p.make(node{kind: nCompare, op: op.text, span: Span{n.span.Start, r.span.End, n.span.Line, n.span.Column}, children: []*node{n, r}})
	}
	return n, e
}
func (p *parser) parseAdd() (*node, error) {
	n, e := p.parsePrimary()
	if e != nil {
		return nil, e
	}
	for {
		if _, ok := p.accept("+"); !ok {
			break
		}
		r, e := p.parsePrimary()
		if e != nil {
			return nil, e
		}
		n, e = p.make(node{kind: nAdd, span: Span{n.span.Start, r.span.End, n.span.Line, n.span.Column}, children: []*node{n, r}})
		if e != nil {
			return nil, e
		}
	}
	return n, nil
}

func (p *parser) parsePrimary() (*node, error) {
	p.depth++
	defer func() { p.depth-- }()
	if int64(p.depth) > p.limits.CallDepth {
		return nil, &Error{Kind: "parse", Message: "call depth limit exceeded", Span: positionSpan(p.src, p.peek().start, p.peek().end)}
	}
	t := p.take()
	if t.text == "." {
		n := node{kind: nPath, span: positionSpan(p.src, t.start, t.end)}
		for {
			if len(n.steps) == 0 && p.peek().kind == "ident" {
				id := p.take()
				n.steps = append(n.steps, pathStep{kind: 'k', key: id.text})
				n.span.End = id.end
				continue
			}
			if x, ok := p.accept("."); ok {
				id := p.take()
				if id.kind != "ident" {
					return nil, p.fail(id, "expected path identifier")
				}
				n.steps = append(n.steps, pathStep{kind: 'k', key: id.text})
				n.span.End = id.end
				_ = x
				continue
			}
			if _, ok := p.accept("["); ok {
				step := pathStep{}
				if _, ok := p.accept("]"); ok {
					step.kind = '*'
					n.span.End = p.tokens[p.pos-1].end
				} else if p.peek().kind == "number" {
					ix := p.take()
					if strings.ContainsAny(ix.text, ".-+eE") {
						return nil, p.fail(ix, "array index must be a nonnegative integer")
					}
					i, e := strconv.Atoi(ix.text)
					if e != nil {
						return nil, p.fail(ix, "array index out of range")
					}
					if _, ok := p.accept("]"); !ok {
						return nil, p.fail(p.peek(), "expected ]")
					}
					step = pathStep{kind: 'i', index: i}
					n.span.End = p.tokens[p.pos-1].end
				} else if p.peek().kind == "string" {
					st := p.take()
					var key string
					_ = json.Unmarshal([]byte(st.text), &key)
					if _, ok := p.accept("]"); !ok {
						return nil, p.fail(p.peek(), "expected ]")
					}
					step = pathStep{kind: 'k', key: key}
					n.span.End = p.tokens[p.pos-1].end
				} else {
					return nil, p.fail(p.peek(), "expected index, string key, or ]")
				}
				n.steps = append(n.steps, step)
				continue
			}
			break
		}
		return p.make(n)
	}
	if t.text == "(" {
		inner, e := p.parseComma()
		if e != nil {
			return nil, e
		}
		end, ok := p.accept(")")
		if !ok {
			return nil, p.fail(p.peek(), "expected )")
		}
		return p.make(node{kind: nGroup, span: positionSpan(p.src, t.start, end.end), children: []*node{inner}})
	}
	if t.text == "[" {
		n := node{kind: nArray, span: positionSpan(p.src, t.start, t.end)}
		if _, ok := p.accept("]"); !ok {
			for {
				child, e := p.parsePipe()
				if e != nil {
					return nil, e
				}
				n.children = append(n.children, child)
				if _, ok := p.accept(","); !ok {
					break
				}
			}
			end, ok := p.accept("]")
			if !ok {
				return nil, p.fail(p.peek(), "expected ]")
			}
			n.span.End = end.end
		}
		return p.make(n)
	}
	if t.text == "{" {
		n := node{kind: nObject, span: positionSpan(p.src, t.start, t.end)}
		if _, ok := p.accept("}"); !ok {
			for {
				key := p.take()
				if key.kind != "ident" && key.kind != "string" {
					return nil, p.fail(key, "expected object member name")
				}
				name := key.text
				if key.kind == "string" {
					_ = json.Unmarshal([]byte(name), &name)
				}
				var expr *node
				if _, ok := p.accept(":"); ok {
					var e error
					expr, e = p.parsePipe()
					if e != nil {
						return nil, e
					}
				} else {
					if key.kind != "ident" {
						return nil, p.fail(key, "string object member requires a value")
					}
					expr, e := p.make(node{kind: nPath, span: positionSpan(p.src, key.start, key.end), steps: []pathStep{{kind: 'k', key: name}}})
					if e != nil {
						return nil, e
					}
					n.members = append(n.members, member{name, expr})
					goto memberDone
				}
				n.members = append(n.members, member{name, expr})
			memberDone:
				if _, ok := p.accept(","); !ok {
					break
				}
			}
			end, ok := p.accept("}")
			if !ok {
				return nil, p.fail(p.peek(), "expected }")
			}
			n.span.End = end.end
		}
		return p.make(n)
	}
	if t.kind == "number" {
		v, e := ParseNumber(t.text)
		if e != nil {
			return nil, p.fail(t, e.Error())
		}
		return p.make(node{kind: nLiteral, value: v, span: positionSpan(p.src, t.start, t.end)})
	}
	if t.kind == "string" {
		var s string
		_ = json.Unmarshal([]byte(t.text), &s)
		return p.make(node{kind: nLiteral, value: String(s), span: positionSpan(p.src, t.start, t.end)})
	}
	if t.kind == "ident" {
		switch t.text {
		case "null":
			return p.make(node{kind: nLiteral, value: Null(), span: positionSpan(p.src, t.start, t.end)})
		case "true":
			return p.make(node{kind: nLiteral, value: Boolean(true), span: positionSpan(p.src, t.start, t.end)})
		case "false":
			return p.make(node{kind: nLiteral, value: Boolean(false), span: positionSpan(p.src, t.start, t.end)})
		}
		if t.text == "keys" || t.text == "length" || t.text == "type" || t.text == "tostring" || t.text == "tonumber" || t.text == "sort" || t.text == "unique" || t.text == "add" || t.text == "reverse" || t.text == "empty" {
			if p.peek().text == "(" {
				return nil, p.fail(p.peek(), "zero-arity builtin must not use parentheses")
			}
			return p.make(node{kind: nBuiltin, name: t.text, span: positionSpan(p.src, t.start, t.end)})
		}
		if _, ok := p.accept("("); ok {
			if t.text != "select" && t.text != "map" && t.text != "has" && t.text != "sort_by" {
				return nil, p.fail(t, "unsupported function "+t.text)
			}
			n := node{kind: nCall, name: t.text, span: positionSpan(p.src, t.start, t.end)}
			if _, ok := p.accept(")"); !ok {
				for {
					arg, e := p.parsePipe()
					if e != nil {
						return nil, e
					}
					n.children = append(n.children, arg)
					if _, ok := p.accept(","); !ok {
						break
					}
				}
				end, ok := p.accept(")")
				if !ok {
					return nil, p.fail(p.peek(), "expected )")
				}
				n.span.End = end.end
			}
			if len(n.children) != 1 {
				return nil, p.fail(t, t.text+" requires exactly one argument")
			}
			return p.make(n)
		}
		return nil, p.fail(t, "bare identifier is not an expression")
	}
	return nil, p.fail(t, "expected expression")
}
