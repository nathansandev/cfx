// Package cfxdata defines the canonical data model shared between the public
// API and internal parser/decoder packages. It exists solely to break the
// import cycle between the top-level cfx package and internal sub-packages.
package cfxdata

import (
	"fmt"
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

// Document is the top-level result of parsing a CFX file.
type Document struct {
	Root Table
}

// Error represents a parse or decode error with optional source position.
type Error struct {
	Filename string
	Line     int
	Column   int
	Message  string
	Cause    error
}

// Error implements the error interface.
func (e *Error) Error() string {
	var b strings.Builder
	if e.Filename != "" {
		fmt.Fprintf(&b, "%s:", e.Filename)
	}
	if e.Line > 0 {
		fmt.Fprintf(&b, "%d:", e.Line)
		if e.Column > 0 {
			fmt.Fprintf(&b, "%d:", e.Column)
		}
		b.WriteByte(' ')
	} else if e.Filename != "" {
		b.WriteByte(' ')
	}
	b.WriteString(e.Message)
	if e.Cause != nil {
		fmt.Fprintf(&b, ": %v", e.Cause)
	}
	return b.String()
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error {
	return e.Cause
}
