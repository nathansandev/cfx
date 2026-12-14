package cfx

import (
	"fmt"
	"strings"
)

// ErrorCategory is the stable, language-neutral category of a CFX error.
//
// Categories are strings deliberately. Their numeric ordering is not part of
// the public contract and must not be used for interoperability.
type ErrorCategory string

const (
	ErrorCategoryInvalidMode                   ErrorCategory = "invalid-mode"
	ErrorCategoryInvalidUTF8                   ErrorCategory = "invalid-utf8"
	ErrorCategoryUnexpectedToken               ErrorCategory = "unexpected-token"
	ErrorCategoryInvalidKey                    ErrorCategory = "invalid-key"
	ErrorCategoryInvalidString                 ErrorCategory = "invalid-string"
	ErrorCategoryInvalidEscape                 ErrorCategory = "invalid-escape"
	ErrorCategoryInvalidNumber                 ErrorCategory = "invalid-number"
	ErrorCategoryIntegerOverflow               ErrorCategory = "integer-overflow"
	ErrorCategoryFloatUnderflow                ErrorCategory = "float-underflow"
	ErrorCategoryNonFiniteFloat                ErrorCategory = "non-finite-float"
	ErrorCategoryDuplicateKey                  ErrorCategory = "duplicate-key"
	ErrorCategoryDuplicateOrConflictingSection ErrorCategory = "duplicate-or-conflicting-section"
	ErrorCategoryScalarTableConflict           ErrorCategory = "scalar-table-conflict"
	ErrorCategoryTypeAssertionMismatch         ErrorCategory = "type-assertion-mismatch"
	ErrorCategoryUnknownTypeAssertion          ErrorCategory = "unknown-type-assertion"
	ErrorCategoryResourceLimit                 ErrorCategory = "resource-limit"
	ErrorCategoryUnsupportedRepresentation     ErrorCategory = "unsupported-representation"
	ErrorCategoryIOFailure                     ErrorCategory = "io-failure"
	ErrorCategoryInvalidEditOperation          ErrorCategory = "invalid-edit-operation"
	ErrorCategoryABIMisuse                     ErrorCategory = "abi-misuse"
)

// Position identifies a source location. Offset is zero-based and measured in
// bytes; Line and Column are one-based, with Column counting Unicode scalars.
// A Position is present only when all three fields are meaningful.
type Position struct {
	Offset int
	Line   int
	Column int
}

// Error reports a CFX parsing, decoding, or serialization failure. It may
// include source position information and an underlying cause.
//
// Construct positioned errors with NewPositionError or NewPositionErrorf, which
// accept a structured category and byte offset. The legacy PositionError and
// PositionErrorf are deprecated and cannot carry a category or offset.
type Error struct {
	// Category is stable and suitable for cross-implementation comparisons.
	// Message is intentionally human-readable and is not a compatibility key.
	Category ErrorCategory

	Filename string
	// Offset is a zero-based byte offset. OffsetValid distinguishes a valid
	// offset of zero from an error without source position.
	Offset      int
	OffsetValid bool
	Line        int
	Column      int
	// Position duplicates the three legacy position fields in a structured
	// form. It is set for positioned errors and is nil otherwise.
	Position      *Position
	FirstPosition *Position
	Message       string
	Cause         error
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

// NewPositionError creates an Error with a structured category and source
// position.
//
// offset is a zero-based byte offset; line and column are one-based. The
// returned error carries Category, Offset, OffsetValid, Line, Column, and
// Message. Position is set when line and column are both meaningful (greater
// than zero); a caller that knows only the byte offset passes 0 for line and
// column and receives an error with the offset but no full Position.
func NewPositionError(category ErrorCategory, filename string, offset, line, column int, msg string) *Error {
	e := &Error{
		Category:    category,
		Filename:    filename,
		Offset:      offset,
		OffsetValid: true,
		Line:        line,
		Column:      column,
		Message:     msg,
	}
	if line > 0 && column > 0 {
		e.Position = &Position{Offset: offset, Line: line, Column: column}
	}
	return e
}

// NewPositionErrorf creates a formatted Error with a structured category and
// source position. It behaves like NewPositionError, formatting msg with the
// given arguments.
func NewPositionErrorf(category ErrorCategory, filename string, offset, line, column int, format string, args ...any) *Error {
	return NewPositionError(category, filename, offset, line, column, fmt.Sprintf(format, args...))
}

// PositionError creates an Error with source position information.
//
// Deprecated: PositionError cannot carry a structured category or byte offset.
// Use NewPositionError instead.
func PositionError(filename string, line, column int, msg string) *Error {
	return &Error{
		Filename: filename,
		Line:     line,
		Column:   column,
		Message:  msg,
	}
}

// PositionErrorf creates a formatted Error with source position information.
//
// Deprecated: PositionErrorf cannot carry a structured category or byte offset.
// Use NewPositionErrorf instead.
func PositionErrorf(filename string, line, column int, format string, args ...any) *Error {
	return &Error{
		Filename: filename,
		Line:     line,
		Column:   column,
		Message:  fmt.Sprintf(format, args...),
	}
}
