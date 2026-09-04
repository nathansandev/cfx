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
type Error struct {
	// Category is stable and suitable for conformance comparisons. Message is
	// intentionally human-readable and is not a compatibility key.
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
