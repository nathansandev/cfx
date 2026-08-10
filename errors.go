package cfx

import (
	"fmt"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// Error reports a CFX parsing, decoding, or serialization failure. It may
// include source position information and an underlying cause.
type Error = cfxdata.Error

// PositionError creates an Error with source position information.
func PositionError(filename string, line, column int, msg string) *Error {
	return &Error{
		Filename: filename,
		Line:     line,
		Column:   column,
		Message:  msg,
	}
}

// PositionErrorf creates a formatted Error with source position information.
func PositionErrorf(filename string, line, column int, format string, args ...any) *Error {
	return &Error{
		Filename: filename,
		Line:     line,
		Column:   column,
		Message:  fmt.Sprintf(format, args...),
	}
}
