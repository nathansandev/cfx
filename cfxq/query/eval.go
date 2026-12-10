package query

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Program struct {
	source string
	root   *node
	limits Limits
}
type evaluator struct {
	src                           string
	limits                        Limits
	results, visited, stringBytes int64
	depth                         int
}

func Evaluate(src string, input Value, limits Limits) ([]Value, error) {
	p, err := Parse(src, limits)
	if err != nil {
		return nil, err
	}
	return p.Evaluate(input)
}

func (p *Program) Evaluate(input Value) ([]Value, error) {
	if p == nil || p.root == nil {
		return nil, fmt.Errorf("cfxq: query is not initialized")
	}
	e := &evaluator{src: p.source, limits: p.limits.normalized()}
	out, err := e.eval(p.root, input)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CheckNestedPaths enforces the mode query contract for multi-step paths such
// as .section.key. When allowed is false, any path with more than one step is
// rejected before evaluation. Single-step paths (., .key, .["key"]) remain valid.
func (p *Program) CheckNestedPaths(allowed bool) error {
	if p == nil || p.root == nil {
		return fmt.Errorf("cfxq: query is not initialized")
	}
	if allowed {
		return nil
	}
	return rejectNestedPaths(p.root)
}

func rejectNestedPaths(n *node) error {
	if n == nil {
		return nil
	}
	if n.kind == nPath && len(n.steps) > 1 {
		return &Error{
			Kind:    "evaluation",
			Message: "nested path lookup is not allowed",
			Span:    n.span,
		}
	}
	for _, child := range n.children {
		if err := rejectNestedPaths(child); err != nil {
			return err
		}
	}
	for _, m := range n.members {
		if err := rejectNestedPaths(m.expr); err != nil {
			return err
		}
	}
	return nil
}

func (p *Program) CheckOutput(values []Value) error {
	if p == nil {
		return fmt.Errorf("cfxq: query is not initialized")
	}
	limit := p.limits.normalized().OutputBytes
	var used int64
	for _, v := range values {
		remaining := limit - used
		size := compactSize(v, remaining)
		used += size + 1
		if used > limit {
			return &Error{Kind: "output", Message: "output byte limit exceeded", Span: positionSpan(p.source, len(p.source), len(p.source))}
		}
	}
	return nil
}

func compactSize(v Value, limit int64) int64 {
	var size int64
	add := func(n int64) bool {
		if n > limit-size {
			size = limit + 1
			return false
		}
		size += n
		return true
	}
	switch v.Kind {
	case NullKind:
		add(4)
	case BoolKind:
		if v.Bool {
			add(4)
		} else {
			add(5)
		}
	case NumberKind:
		add(int64(len(numberString(v.Number))))
	case StringKind:
		add(quotedSize(v.String, limit))
	case ArrayKind:
		if !add(2) {
			break
		}
		for i, x := range v.Array {
			if i > 0 && !add(1) {
				break
			}
			if !add(compactSize(x, limit-size)) {
				break
			}
		}
	case ObjectKind:
		if !add(2) {
			break
		}
		i := 0
		for key := range v.Object {
			if i > 0 && !add(1) {
				break
			}
			if !add(quotedSize(key, limit-size)) || !add(1) || !add(compactSize(v.Object[key], limit-size)) {
				break
			}
			i++
		}
	}
	return size
}

func quotedSize(s string, limit int64) int64 {
	var size int64 = 2
	for _, r := range s {
		add := int64(utf8.RuneLen(r))
		switch r {
		case '"', '\\', '\b', '\f', '\n', '\r', '\t':
			add = 2
		default:
			if r < 0x20 || r == 0x2028 || r == 0x2029 {
				add = 6
			}
		}
		if add > limit-size {
			return limit + 1
		}
		size += add
	}
	return size
}

func (e *evaluator) failure(n *node, kind, message string) error {
	return &Error{Kind: kind, Message: message, Span: n.span}
}
func (e *evaluator) tickResult(n *node, v Value) error {
	e.results++
	if e.results > e.limits.Results {
		return e.failure(n, "evaluation", "generated result limit exceeded")
	}
	if v.Kind == StringKind {
		e.stringBytes += int64(len(v.String))
		if e.stringBytes > e.limits.StringBytes {
			return e.failure(n, "evaluation", "string byte limit exceeded")
		}
	}
	return nil
}
func (e *evaluator) visit(n *node, count int) error {
	e.visited += int64(count)
	if e.visited > e.limits.VisitedElements {
		return e.failure(n, "evaluation", "visited element limit exceeded")
	}
	return nil
}
func (e *evaluator) eval(n *node, input Value) ([]Value, error) {
	if n == nil {
		return nil, nil
	}
	switch n.kind {
	case nIdentity:
		if err := e.tickResult(n, input); err != nil {
			return nil, err
		}
		return []Value{input}, nil
	case nLiteral:
		if err := e.tickResult(n, n.value); err != nil {
			return nil, err
		}
		return []Value{n.value}, nil
	case nGroup:
		return e.eval(n.children[0], input)
	case nComma:
		var out []Value
		for _, c := range n.children {
			vs, err := e.eval(c, input)
			if err != nil {
				return nil, err
			}
			out = append(out, vs...)
		}
		return out, nil
	case nPipe:
		left, err := e.eval(n.children[0], input)
		if err != nil {
			return nil, err
		}
		var out []Value
		for _, v := range left {
			vs, err := e.eval(n.children[1], v)
			if err != nil {
				return nil, err
			}
			out = append(out, vs...)
		}
		return out, nil
	case nPath:
		return e.path(n, input)
	case nArray:
		values := []Value{}
		for _, c := range n.children {
			xs, err := e.eval(c, input)
			if err != nil {
				return nil, err
			}
			values = append(values, xs...)
		}
		v := Value{Kind: ArrayKind, Array: values}
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	case nObject:
		obj := make(map[string]Value, len(n.members))
		for _, m := range n.members {
			xs, err := e.eval(m.expr, input)
			if err != nil {
				return nil, err
			}
			if len(xs) != 1 {
				return nil, e.failure(m.expr, "evaluation", "object member expression must produce exactly one value")
			}
			obj[m.key] = xs[0]
		}
		v := Object(obj)
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	case nAdd, nCompare:
		a, err := e.eval(n.children[0], input)
		if err != nil {
			return nil, err
		}
		b, err := e.eval(n.children[1], input)
		if err != nil {
			return nil, err
		}
		if len(a) != 1 || len(b) != 1 {
			return nil, e.failure(n, "evaluation", "operator operands must each produce exactly one value")
		}
		var v Value
		if n.kind == nCompare {
			c := Compare(a[0], b[0])
			var ok bool
			switch n.op {
			case "==":
				ok = c == 0
			case "!=":
				ok = c != 0
			case "<":
				ok = c < 0
			case "<=":
				ok = c <= 0
			case ">":
				ok = c > 0
			case ">=":
				ok = c >= 0
			}
			v = Boolean(ok)
		} else {
			v, err = e.add(n, a[0], b[0])
			if err != nil {
				return nil, err
			}
		}
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	case nBuiltin:
		return e.builtin(n, input)
	case nCall:
		return e.call(n, input)
	}
	return nil, e.failure(n, "evaluation", "unsupported expression")
}

func (e *evaluator) path(n *node, input Value) ([]Value, error) {
	values := []Value{input}
	if len(n.steps) == 0 {
		if err := e.tickResult(n, input); err != nil {
			return nil, err
		}
	}
	for _, step := range n.steps {
		if int64(len(n.steps)) > e.limits.PathSteps {
			return nil, e.failure(n, "evaluation", "path step limit exceeded")
		}
		next := []Value{}
		for _, v := range values {
			switch step.kind {
			case 'k':
				if v.Kind != ObjectKind {
					return nil, e.failure(n, "evaluation", "object key access on non-object")
				}
				x, ok := v.Object[step.key]
				if !ok {
					x = Null()
				}
				if err := e.tickResult(n, x); err != nil {
					return nil, err
				}
				next = append(next, x)
			case 'i':
				if v.Kind != ArrayKind {
					return nil, e.failure(n, "evaluation", "array index access on non-array")
				}
				if step.index >= len(v.Array) {
					x := Null()
					if err := e.tickResult(n, x); err != nil {
						return nil, err
					}
					next = append(next, x)
				} else {
					x := v.Array[step.index]
					if err := e.tickResult(n, x); err != nil {
						return nil, err
					}
					next = append(next, x)
				}
			case '*':
				if v.Kind != ArrayKind {
					return nil, e.failure(n, "evaluation", "array iteration on non-array")
				}
				if err := e.visit(n, len(v.Array)); err != nil {
					return nil, err
				}
				for _, x := range v.Array {
					if err := e.tickResult(n, x); err != nil {
						return nil, err
					}
					next = append(next, x)
				}
			}
		}
		values = next
	}
	return values, nil
}

func (e *evaluator) add(n *node, a, b Value) (Value, error) {
	if a.Kind != b.Kind {
		return Value{}, e.failure(n, "evaluation", "addition requires values of the same kind")
	}
	switch a.Kind {
	case NumberKind:
		x, y := a.Number, b.Number
		if x.Integer && y.Integer {
			if (y.Int > 0 && x.Int > math.MaxInt64-y.Int) || (y.Int < 0 && x.Int < math.MinInt64-y.Int) {
				return Value{}, e.failure(n, "evaluation", "integer addition overflow")
			}
			return Integer(x.Int + y.Int), nil
		}
		if x.Integer && !exactFloatInteger(x.Int) || y.Integer && !exactFloatInteger(y.Int) {
			return Value{}, e.failure(n, "evaluation", "integer cannot be represented exactly as binary64")
		}
		fx, fy := x.Float, y.Float
		if x.Integer {
			fx = float64(x.Int)
		}
		if y.Integer {
			fy = float64(y.Int)
		}
		sum := fx + fy
		if math.IsInf(sum, 0) || math.IsNaN(sum) {
			return Value{}, e.failure(n, "evaluation", "non-finite floating-point result")
		}
		return Float(sum), nil
	case StringKind:
		if int64(len(a.String))+int64(len(b.String)) > e.limits.StringBytes {
			return Value{}, e.failure(n, "evaluation", "string byte limit exceeded")
		}
		return String(a.String + b.String), nil
	case ArrayKind:
		if err := e.visit(n, len(a.Array)+len(b.Array)); err != nil {
			return Value{}, err
		}
		return Value{Kind: ArrayKind, Array: append(append([]Value{}, a.Array...), b.Array...)}, nil
	case ObjectKind:
		out := make(map[string]Value, len(a.Object)+len(b.Object))
		for k, v := range a.Object {
			out[k] = v
		}
		for k, v := range b.Object {
			out[k] = v
		}
		return Object(out), nil
	}
	return Value{}, e.failure(n, "evaluation", "addition is not defined for this kind")
}
func exactFloatInteger(n int64) bool {
	f := float64(n)
	return new(big.Rat).SetInt64(n).Cmp(new(big.Rat).SetFloat64(f)) == 0
}

func (e *evaluator) builtin(n *node, in Value) ([]Value, error) {
	var out []Value
	switch n.name {
	case "empty":
		return nil, nil
	case "keys":
		if in.Kind != ObjectKind && in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "keys requires an object or array")
		}
		count := len(in.Array)
		if in.Kind == ObjectKind {
			count = len(in.Object)
		}
		if err := e.visit(n, count); err != nil {
			return nil, err
		}
		ks := Keys(in)
		vals := make([]Value, len(ks))
		for i, k := range ks {
			if in.Kind == ArrayKind {
				idx, _ := strconv.ParseInt(k, 10, 64)
				vals[i] = Integer(idx)
			} else {
				vals[i] = String(k)
			}
		}
		out = []Value{Value{Kind: ArrayKind, Array: vals}}
	case "length":
		var l int
		switch in.Kind {
		case StringKind:
			l = len([]rune(in.String))
		case ArrayKind:
			l = len(in.Array)
		case ObjectKind:
			l = len(in.Object)
		default:
			return nil, e.failure(n, "evaluation", "length requires a string, array, or object")
		}
		out = []Value{Integer(int64(l))}
	case "type":
		out = []Value{String(in.TypeName())}
	case "tostring":
		var s string
		switch in.Kind {
		case StringKind:
			s = in.String
		case NullKind:
			s = "null"
		case BoolKind:
			s = strconv.FormatBool(in.Bool)
		case NumberKind:
			s = numberString(in.Number)
		case ArrayKind, ObjectKind:
			remaining := e.limits.StringBytes - e.stringBytes
			var ok bool
			s, ok = compactValueWithin(in, remaining)
			if !ok {
				return nil, e.failure(n, "evaluation", "string byte limit exceeded")
			}
		}
		if int64(len(s)) > e.limits.StringBytes-e.stringBytes {
			return nil, e.failure(n, "evaluation", "string byte limit exceeded")
		}
		out = []Value{String(s)}
	case "tonumber":
		if in.Kind != StringKind {
			return nil, e.failure(n, "conversion", "tonumber requires a string")
		}
		v, err := ParseNumber(in.String)
		if err != nil {
			return nil, e.failure(n, "conversion", err.Error())
		}
		out = []Value{v}
	case "sort":
		if in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "sort requires an array")
		}
		if err := e.visit(n, len(in.Array)); err != nil {
			return nil, err
		}
		out = append([]Value(nil), in.Array...)
		sort.SliceStable(out, func(i, j int) bool { return Compare(out[i], out[j]) < 0 })
	case "unique":
		if in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "unique requires an array")
		}
		if err := e.visit(n, len(in.Array)); err != nil {
			return nil, err
		}
		xs := append([]Value(nil), in.Array...)
		sort.SliceStable(xs, func(i, j int) bool { return Compare(xs[i], xs[j]) < 0 })
		for _, v := range xs {
			if len(out) == 0 || !Equal(out[len(out)-1], v) {
				out = append(out, v)
			}
		}
	case "reverse":
		if in.Kind != ArrayKind && in.Kind != StringKind {
			return nil, e.failure(n, "evaluation", "reverse requires an array or string")
		}
		if in.Kind == ArrayKind {
			if err := e.visit(n, len(in.Array)); err != nil {
				return nil, err
			}
			xs := append([]Value(nil), in.Array...)
			for i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 {
				xs[i], xs[j] = xs[j], xs[i]
			}
			out = []Value{{Kind: ArrayKind, Array: xs}}
		} else {
			if err := e.visit(n, len([]rune(in.String))); err != nil {
				return nil, err
			}
			r := []rune(in.String)
			for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
				r[i], r[j] = r[j], r[i]
			}
			out = []Value{String(string(r))}
		}
	case "add":
		if in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "add requires an array")
		}
		if len(in.Array) == 0 {
			out = []Value{Null()}
		} else {
			v := in.Array[0]
			for _, next := range in.Array[1:] {
				var err error
				v, err = e.add(n, v, next)
				if err != nil {
					return nil, err
				}
			}
			out = []Value{v}
		}
	}
	for _, v := range out {
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (e *evaluator) call(n *node, in Value) ([]Value, error) {
	e.depth++
	if int64(e.depth) > e.limits.CallDepth {
		e.depth--
		return nil, e.failure(n, "evaluation", "call depth limit exceeded")
	}
	defer func() { e.depth-- }()
	if (n.name == "map" || n.name == "select" || n.name == "sort_by") && len(n.children) != 1 {
		return nil, e.failure(n, "evaluation", n.name+" requires one argument")
	}
	if n.name == "has" && len(n.children) != 1 {
		return nil, e.failure(n, "evaluation", "has requires one argument")
	}
	switch n.name {
	case "map":
		if in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "map requires an array")
		}
		if err := e.visit(n, len(in.Array)); err != nil {
			return nil, err
		}
		xs := make([]Value, 0, len(in.Array))
		for _, item := range in.Array {
			mapped, err := e.eval(n.children[0], item)
			if err != nil {
				return nil, err
			}
			xs = append(xs, mapped...)
		}
		v := Value{Kind: ArrayKind, Array: xs}
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	case "select":
		xs, err := e.eval(n.children[0], in)
		if err != nil {
			return nil, err
		}
		out := []Value{}
		for _, v := range xs {
			if v.Truthy() {
				if err := e.tickResult(n, in); err != nil {
					return nil, err
				}
				out = append(out, in)
			}
		}
		return out, nil
	case "has":
		xs, err := e.eval(n.children[0], in)
		if err != nil {
			return nil, err
		}
		if len(xs) != 1 {
			return nil, e.failure(n, "evaluation", "has key must produce exactly one value")
		}
		key := xs[0]
		var yes bool
		if in.Kind == ObjectKind && key.Kind == StringKind {
			_, yes = in.Object[key.String]
		} else if in.Kind == ArrayKind && key.Kind == NumberKind && key.Number.Integer {
			yes = key.Number.Int >= 0 && key.Number.Int < int64(len(in.Array))
		} else {
			return nil, e.failure(n, "evaluation", "has requires an object/string-key or array/integer-index pair")
		}
		v := Boolean(yes)
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	case "sort_by":
		if in.Kind != ArrayKind {
			return nil, e.failure(n, "evaluation", "sort_by requires an array")
		}
		type pair struct{ v, k Value }
		pairs := make([]pair, 0, len(in.Array))
		if err := e.visit(n, len(in.Array)); err != nil {
			return nil, err
		}
		for _, v := range in.Array {
			ks, err := e.eval(n.children[0], v)
			if err != nil {
				return nil, err
			}
			if len(ks) != 1 {
				return nil, e.failure(n, "evaluation", "sort_by key must produce exactly one value")
			}
			pairs = append(pairs, pair{v, ks[0]})
		}
		sort.SliceStable(pairs, func(i, j int) bool { return Compare(pairs[i].k, pairs[j].k) < 0 })
		out := make([]Value, len(pairs))
		for i, p := range pairs {
			out[i] = p.v
		}
		v := Value{Kind: ArrayKind, Array: out}
		if err := e.tickResult(n, v); err != nil {
			return nil, err
		}
		return []Value{v}, nil
	default:
		return nil, e.failure(n, "evaluation", "unknown function "+n.name)
	}
}

func numberString(n Number) string {
	if n.Integer {
		return strconv.FormatInt(n.Int, 10)
	}
	return strconv.FormatFloat(n.Float, 'g', -1, 64)
}

type limitedString struct {
	b     strings.Builder
	limit int64
}

func (s *limitedString) write(text string) bool {
	if int64(s.b.Len())+int64(len(text)) > s.limit {
		return false
	}
	s.b.WriteString(text)
	return true
}

func (s *limitedString) quote(text string) bool {
	if !s.write(`"`) {
		return false
	}
	for i := 0; i < len(text); {
		_, size := utf8.DecodeRuneInString(text[i:])
		if size == 1 && text[i] >= utf8.RuneSelf {
			size = 1
		}
		quoted := strconv.Quote(text[i : i+size])
		if !s.write(quoted[1 : len(quoted)-1]) {
			return false
		}
		i += size
	}
	return s.write(`"`)
}

func (s *limitedString) value(v Value) bool {
	switch v.Kind {
	case NullKind:
		return s.write("null")
	case BoolKind:
		return s.write(strconv.FormatBool(v.Bool))
	case NumberKind:
		return s.write(numberString(v.Number))
	case StringKind:
		return s.quote(v.String)
	case ArrayKind:
		if !s.write("[") {
			return false
		}
		for i, item := range v.Array {
			if i > 0 && !s.write(",") || !s.value(item) {
				return false
			}
		}
		return s.write("]")
	case ObjectKind:
		if !s.write("{") {
			return false
		}
		keys := Keys(v)
		for i, key := range keys {
			if i > 0 && !s.write(",") || !s.quote(key) || !s.write(":") || !s.value(v.Object[key]) {
				return false
			}
		}
		return s.write("}")
	}
	return s.write("null")
}

func compactValueWithin(v Value, limit int64) (string, bool) {
	if limit < 0 {
		return "", false
	}
	s := &limitedString{limit: limit}
	if !s.value(v) {
		return "", false
	}
	return s.b.String(), true
}
