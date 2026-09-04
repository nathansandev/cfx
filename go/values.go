package cfx

import (
	"math"
	"strings"
)

// Type represents the kind of a Value.
type Type int

const (
	// StringType represents a quoted string value.
	StringType Type = iota

	// IntType represents a base-10 integer value.
	IntType

	// FloatType represents a base-10 floating-point value.
	FloatType

	// BoolType represents a boolean value (true or false).
	BoolType

	// NullType represents the null value.
	NullType

	// ArrayType represents an ordered collection of values.
	ArrayType

	// TableType represents a key-value mapping (section or inline table).
	TableType
)

// String returns the stable lowercase value-kind identifier. The textual names,
// rather than the historical integer ordinals, are the portable form.
func (t Type) String() string {
	switch t {
	case StringType:
		return "string"
	case IntType:
		return "integer"
	case FloatType:
		return "float"
	case BoolType:
		return "boolean"
	case NullType:
		return "null"
	case ArrayType:
		return "array"
	case TableType:
		return "table"
	default:
		return "unknown"
	}
}

// Value is the interface implemented by all concrete value types.
type Value interface {
	Type() Type
}

// String represents a string value.
type String struct{ S string }

// Type returns StringType.
func (String) Type() Type { return StringType }

// Int represents an integer value.
type Int struct{ I int64 }

// Type returns IntType.
func (Int) Type() Type { return IntType }

// Float represents a floating-point value.
type Float struct{ F float64 }

// Type returns FloatType.
func (Float) Type() Type { return FloatType }

// Bool represents a boolean value.
type Bool struct{ B bool }

// Type returns BoolType.
func (Bool) Type() Type { return BoolType }

// Null represents a null value.
type Null struct{}

// Type returns NullType.
func (Null) Type() Type { return NullType }

// Array represents an ordered collection of values.
type Array struct{ V []Value }

// Type returns ArrayType.
func (Array) Type() Type { return ArrayType }

// TableValue wraps a Table so it can be stored as a Value.
type TableValue struct{ T Table }

// Type returns TableType.
func (TableValue) Type() Type { return TableType }

// Table is a map of string keys to values.
type Table map[string]Value

// GetString returns the string value at key and true, or ("", false) if the
// key is absent or not a string.
func (t Table) GetString(key string) (string, bool) {
	v, ok := t[key]
	if !ok {
		return "", false
	}
	s, ok := v.(String)
	return s.S, ok
}

// GetInt returns the int64 value at key and true, or (0, false) if the key is
// absent or not an integer.
func (t Table) GetInt(key string) (int64, bool) {
	v, ok := t[key]
	if !ok {
		return 0, false
	}
	n, ok := v.(Int)
	return n.I, ok
}

// GetFloat returns the float64 value at key and true, or (0, false) if the
// key is absent or not a float.
func (t Table) GetFloat(key string) (float64, bool) {
	v, ok := t[key]
	if !ok {
		return 0, false
	}
	f, ok := v.(Float)
	return f.F, ok
}

// GetBool returns the boolean value at key and true, or (false, false) if the
// key is absent or not a boolean.
func (t Table) GetBool(key string) (bool, bool) {
	v, ok := t[key]
	if !ok {
		return false, false
	}
	b, ok := v.(Bool)
	return b.B, ok
}

// GetTable returns the sub-table at key and true. Returns (nil, false) if the
// key is absent or not a table.
func (t Table) GetTable(key string) (Table, bool) {
	v, ok := t[key]
	if !ok {
		return nil, false
	}
	tv, ok := v.(TableValue)
	if ok {
		return tv.T, true
	}
	return nil, false
}

// GetArray returns the array value at key and true, or (nil, false) if the
// key is absent or not an array.
func (t Table) GetArray(key string) ([]Value, bool) {
	v, ok := t[key]
	if !ok {
		return nil, false
	}
	a, ok := v.(Array)
	return a.V, ok
}

// Path traverses a dotted path through nested tables and returns the value
// at the leaf. Returns (nil, false) if any intermediate key is missing or
// not a table.
func (t Table) Path(dotpath string) (Value, bool) {
	if dotpath == "" {
		return nil, false
	}
	current := t
	parts := SplitPath(dotpath)
	for i, part := range parts {
		v, ok := current[part]
		if !ok {
			return nil, false
		}
		if i == len(parts)-1 {
			return v, true
		}
		switch tv := v.(type) {
		case TableValue:
			current = tv.T
		default:
			return nil, false
		}
	}
	return nil, false
}

// SplitPath splits a dotted path into its component keys.
func SplitPath(path string) []string {
	if path == "" {
		return nil
	}
	var parts []string
	start := 0
	for i := 0; i < len(path); i++ {
		if path[i] == '.' {
			if i > start {
				parts = append(parts, path[start:i])
			}
			start = i + 1
		}
	}
	if start < len(path) {
		parts = append(parts, path[start:])
	}
	return parts
}

// Document is the top-level semantic result of parsing a CFX file.
// Assertions contains normalized CFX assertion names keyed by dotted path.
type Document struct {
	Root       Table
	Assertions map[string]string
}

// Assertion returns the normalized assertion attached to path.
func (d *Document) Assertion(path string) (string, bool) {
	if d == nil {
		return "", false
	}
	if value, ok := d.Assertions[path]; ok {
		return value, true
	}
	parts := SplitPath(path)
	if len(parts) == 0 {
		return "", false
	}
	value, ok := d.Assertions[strings.Join(parts, ".")]
	return value, ok
}

func cloneSemantic(src *Document) *Document {
	if src == nil {
		return nil
	}
	dst := &Document{Root: cloneTable(src.Root), Assertions: make(map[string]string, len(src.Assertions))}
	for key, value := range src.Assertions {
		dst.Assertions[key] = value
	}
	return dst
}

func cloneTable(src Table) Table {
	if src == nil {
		return nil
	}
	dst := make(Table, len(src))
	for key, value := range src {
		dst[key] = cloneValue(value)
	}
	return dst
}

func cloneValue(value Value) Value {
	switch v := value.(type) {
	case String:
		return v
	case Int:
		return v
	case Float:
		return v
	case Bool:
		return v
	case Null:
		return v
	case Array:
		values := make([]Value, len(v.V))
		for i, child := range v.V {
			values[i] = cloneValue(child)
		}
		return Array{V: values}
	case TableValue:
		return TableValue{T: cloneTable(v.T)}
	default:
		return value
	}
}

// ValueEqual implements the language-neutral recursive, type-sensitive value
// comparison. Float comparison uses IEEE-754 bit patterns, so signed zeroes
// remain distinct.
func ValueEqual(a, b Value) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	switch av := a.(type) {
	case String:
		bv, ok := b.(String)
		return ok && av.S == bv.S
	case Int:
		bv, ok := b.(Int)
		return ok && av.I == bv.I
	case Float:
		bv, ok := b.(Float)
		return ok && math.Float64bits(av.F) == math.Float64bits(bv.F)
	case Bool:
		bv, ok := b.(Bool)
		return ok && av.B == bv.B
	case Null:
		_, ok := b.(Null)
		return ok
	case Array:
		bv, ok := b.(Array)
		if !ok || len(av.V) != len(bv.V) {
			return false
		}
		for i := range av.V {
			if !ValueEqual(av.V[i], bv.V[i]) {
				return false
			}
		}
		return true
	case TableValue:
		bv, ok := b.(TableValue)
		if !ok || len(av.T) != len(bv.T) {
			return false
		}
		for key, value := range av.T {
			other, exists := bv.T[key]
			if !exists || !ValueEqual(value, other) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// DocumentEqual compares semantic projections, including normalized CFX
// assertion metadata, while ignoring source trivia and representation.
func DocumentEqual(a, b *Document) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if !ValueEqual(TableValue{T: a.Root}, TableValue{T: b.Root}) {
		return false
	}
	if len(a.Assertions) != len(b.Assertions) {
		return false
	}
	for path, assertion := range a.Assertions {
		if b.Assertions[path] != assertion {
			return false
		}
	}
	return true
}

// Equal reports semantic equality of two snapshots.
func (d *Document) Equal(other *Document) bool {
	return DocumentEqual(d, other)
}
