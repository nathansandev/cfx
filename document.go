package cfx

import (
	"github.com/nathansandev/cfx/internal/cfxdata"
)

// Type aliases for the public API, backed by cfxdata types.
type Type = cfxdata.Type

// Exported type constants.
const (
	StringType = cfxdata.StringType
	IntType    = cfxdata.IntType
	FloatType  = cfxdata.FloatType
	BoolType   = cfxdata.BoolType
	NullType   = cfxdata.NullType
	ArrayType  = cfxdata.ArrayType
	TableType  = cfxdata.TableType
)

// Value is the interface implemented by all concrete value types.
type Value = cfxdata.Value

// Concrete value types.
type String = cfxdata.String
type Int = cfxdata.Int
type Float = cfxdata.Float
type Bool = cfxdata.Bool
type Null = cfxdata.Null
type Array = cfxdata.Array

// TableValue wraps a Table so it can be stored as a Value.
type TableValue = cfxdata.TableValue

// Table is a map of string keys to values.
type Table = cfxdata.Table

// Document is the top-level result of parsing a CFX file.
type Document = cfxdata.Document

// SplitPath splits a dotted path into its component keys.
var SplitPath = cfxdata.SplitPath
