package query

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
)

type Kind uint8

const (
	NullKind Kind = iota
	BoolKind
	NumberKind
	StringKind
	ArrayKind
	ObjectKind
)

type Number struct {
	Integer bool
	Int     int64
	Float   float64
}

type Value struct {
	Kind   Kind
	Bool   bool
	String string
	Number Number
	Array  []Value
	Object map[string]Value
}

func Null() Value                     { return Value{Kind: NullKind} }
func Boolean(v bool) Value            { return Value{Kind: BoolKind, Bool: v} }
func String(v string) Value           { return Value{Kind: StringKind, String: v} }
func Integer(v int64) Value           { return Value{Kind: NumberKind, Number: Number{Integer: true, Int: v}} }
func Float(v float64) Value           { return Value{Kind: NumberKind, Number: Number{Float: v}} }
func Array(v ...Value) Value          { return Value{Kind: ArrayKind, Array: v} }
func Object(v map[string]Value) Value { return Value{Kind: ObjectKind, Object: v} }

func (v Value) Truthy() bool { return v.Kind != NullKind && !(v.Kind == BoolKind && !v.Bool) }

func (v Value) TypeName() string {
	return [...]string{"null", "boolean", "number", "string", "array", "object"}[v.Kind]
}

func ParseNumber(text string) (Value, error) {
	if !validNumber(text) {
		return Value{}, fmt.Errorf("invalid number %q", text)
	}
	if !strings.ContainsAny(text, ".eE") {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return Value{}, fmt.Errorf("integer out of range: %q", text)
		}
		return Integer(n), nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return Value{}, fmt.Errorf("floating-point number out of range: %q", text)
	}
	if f == 0 && decimalNonzero(text) {
		return Value{}, fmt.Errorf("nonzero number underflows to zero: %q", text)
	}
	return Float(f), nil
}

func validNumber(s string) bool {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	if i == len(s) {
		return false
	}
	if s[i] == '0' {
		i++
		if i < len(s) && s[i] >= '0' && s[i] <= '9' {
			return false
		}
	} else {
		if s[i] < '1' || s[i] > '9' {
			return false
		}
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	}
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}

func decimalNonzero(s string) bool {
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		s = s[:i]
	}
	for _, r := range s {
		if r >= '1' && r <= '9' {
			return true
		}
	}
	return false
}

func compareNumbers(a, b Number) int {
	if a.Integer && b.Integer {
		if a.Int < b.Int {
			return -1
		}
		if a.Int > b.Int {
			return 1
		}
		return 0
	}
	toRat := func(n Number) *big.Rat {
		if n.Integer {
			return new(big.Rat).SetInt64(n.Int)
		}
		r := new(big.Rat)
		r.SetFloat64(n.Float)
		return r
	}
	return toRat(a).Cmp(toRat(b))
}

func Compare(a, b Value) int {
	if a.Kind != b.Kind {
		if a.Kind < b.Kind {
			return -1
		}
		return 1
	}
	switch a.Kind {
	case NullKind:
		return 0
	case BoolKind:
		if a.Bool == b.Bool {
			return 0
		}
		if !a.Bool {
			return -1
		}
		return 1
	case NumberKind:
		return compareNumbers(a.Number, b.Number)
	case StringKind:
		return strings.Compare(a.String, b.String)
	case ArrayKind:
		for i := 0; i < len(a.Array) && i < len(b.Array); i++ {
			if c := Compare(a.Array[i], b.Array[i]); c != 0 {
				return c
			}
		}
		if len(a.Array) < len(b.Array) {
			return -1
		}
		if len(a.Array) > len(b.Array) {
			return 1
		}
		return 0
	case ObjectKind:
		ak, bk := Keys(a), Keys(b)
		for i := 0; i < len(ak) && i < len(bk); i++ {
			if c := strings.Compare(ak[i], bk[i]); c != 0 {
				return c
			}
			if c := Compare(a.Object[ak[i]], b.Object[bk[i]]); c != 0 {
				return c
			}
		}
		if len(ak) < len(bk) {
			return -1
		}
		if len(ak) > len(bk) {
			return 1
		}
		return 0
	}
	return 0
}

func Keys(v Value) []string {
	if v.Kind == ObjectKind {
		keys := make([]string, 0, len(v.Object))
		for k := range v.Object {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return keys
	}
	if v.Kind == ArrayKind {
		keys := make([]string, len(v.Array))
		for i := range v.Array {
			keys[i] = strconv.Itoa(i)
		}
		return keys
	}
	return nil
}

func Equal(a, b Value) bool { return Compare(a, b) == 0 }
