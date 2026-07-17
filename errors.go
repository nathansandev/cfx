package cfx

import (
	"fmt"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// Error is an alias for the underlying error type used across the package.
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
