package config

import (
	"errors"
	"fmt"
	"strings"

	cfx "github.com/nathansandev/cfx/go"
)

// ErrorKind classifies adapter and mode failures. CFX parse and marshal errors
// retain their library categories through Cause and Category.
type ErrorKind string

const (
	KindInvalidMode          ErrorKind = "invalid-mode"
	KindUnsupportedExtension ErrorKind = "unsupported-extension"
	KindStdinAuto            ErrorKind = "stdin-auto"
	KindParse                ErrorKind = "parse"
	KindValidation           ErrorKind = "validation"
	KindConversion           ErrorKind = "conversion"
	KindRepresentability     ErrorKind = "representability"
	KindIO                   ErrorKind = "io"
)

// Error is a mode, adaptation, or conversion failure.
type Error struct {
	Kind     ErrorKind
	Category cfx.ErrorCategory
	Position *cfx.Position
	Message  string
	Path     string // filesystem path or semantic path
	Target   string // target mode or output format name
	Index    int    // query result index when known; -1 if unset
	Cause    error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	if e.Target != "" {
		fmt.Fprintf(&b, "cfxq: %s: ", e.Target)
	} else {
		b.WriteString("cfxq: ")
	}
	if e.Index >= 0 {
		fmt.Fprintf(&b, "result %d: ", e.Index)
	}
	if e.Path != "" && e.Kind != KindUnsupportedExtension {
		fmt.Fprintf(&b, "%s: ", e.Path)
	}
	if e.Position != nil {
		fmt.Fprintf(&b, "%d:%d: ", e.Position.Line, e.Position.Column)
	}
	b.WriteString(e.Message)
	if e.Cause != nil {
		cause := e.Cause.Error()
		if cause != "" && !strings.Contains(e.Message, cause) {
			fmt.Fprintf(&b, ": %v", e.Cause)
		}
	}
	return b.String()
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Cause }

// newError builds an adapter error without a result index.
func newError(kind ErrorKind, message string) *Error {
	return &Error{Kind: kind, Message: message, Index: -1}
}

// wrapCFX preserves CFX categories and positions for parse and marshal failures.
func wrapCFX(kind ErrorKind, fallback string, err error) error {
	if err == nil {
		return nil
	}
	out := &Error{Kind: kind, Message: fallback, Cause: err, Index: -1}
	var ce *cfx.Error
	if errors.As(err, &ce) {
		out.Category = ce.Category
		out.Position = ce.Position
		if ce.Filename != "" {
			out.Path = ce.Filename
		}
		if ce.Message != "" {
			out.Message = ce.Message
		}
		// Keep only an underlying non-CFX cause (for example I/O) to avoid
		// duplicating the structured CFX message in Error().
		out.Cause = ce.Cause
	}
	return out
}

// AsError extracts *Error from err.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
