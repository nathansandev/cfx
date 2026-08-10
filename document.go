package cfx

import (
	"github.com/nathansandev/cfx/internal/cfxdata"
)

// Type identifies the kind of a CFX value.
type Type = cfxdata.Type

const (
	// StringType identifies a string value.
	StringType = cfxdata.StringType
	// IntType identifies an integer value.
	IntType = cfxdata.IntType
	// FloatType identifies a floating-point value.
	FloatType = cfxdata.FloatType
	// BoolType identifies a boolean value.
	BoolType = cfxdata.BoolType
	// NullType identifies a null value.
	NullType = cfxdata.NullType
	// ArrayType identifies an array value.
	ArrayType = cfxdata.ArrayType
	// TableType identifies a table value.
	TableType = cfxdata.TableType
)

// Value is the interface implemented by all concrete value types.
type Value = cfxdata.Value

// String represents a string value.
type String = cfxdata.String

// Int represents an integer value.
type Int = cfxdata.Int

// Float represents a floating-point value.
type Float = cfxdata.Float

// Bool represents a boolean value.
type Bool = cfxdata.Bool

// Null represents a null value.
type Null = cfxdata.Null

// Array represents an ordered collection of values.
type Array = cfxdata.Array

// TableValue wraps a Table so it can be stored as a Value.
type TableValue = cfxdata.TableValue

// Table is a map of string keys to values.
type Table = cfxdata.Table

// Document is the top-level result of parsing a CFX file.
type Document = cfxdata.Document

// SplitPath splits a dotted path into its component keys.
func SplitPath(path string) []string {
	return cfxdata.SplitPath(path)
}
