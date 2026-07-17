package parser

import (
	"fmt"

	"github.com/nathansandev/cfx/internal/cfxdata"
	"github.com/nathansandev/cfx/internal/lexer"
)

// parser holds the shared state for both Classic and Extended parsers.
type parser struct {
	lx      *lexer.Lexer
	doc     *cfxdata.Document
	current cfxdata.Table
}

const (
	maxNestingDepth  = 256
	maxArrayElements = 100_000
)

// Parse tokenizes and parses the input. When classicMode is true, the Classic
// grammar is used; otherwise Extended. It returns a complete Document or a
// positioned error.
func Parse(lx *lexer.Lexer, classicMode bool) (*cfxdata.Document, error) {
	p := &parser{
		lx: lx,
		doc: &cfxdata.Document{
			Root: make(cfxdata.Table),
		},
	}
	p.current = p.doc.Root

	_ = lx.Lex()

	if classicMode {
		return p.parseClassic()
	}
	return p.parseExtended()
}

// skipWhitespaceAndNewlines advances past whitespace and newlines.
func (p *parser) skipWhitespaceAndNewlines() {
	for {
		tok := p.lx.Peek()
		switch tok.Kind {
		case lexer.TokenWhitespace, lexer.TokenNewline:
			p.lx.Next()
		default:
			return
		}
	}
}

// skipWhitespace advances past whitespace only (not newlines).
func (p *parser) skipWhitespace() {
	for {
		tok := p.lx.Peek()
		if tok.Kind == lexer.TokenWhitespace {
			p.lx.Next()
		} else {
			return
		}
	}
}

// skipLineEnd skips whitespace, optional comment, and newline or EOF.
func (p *parser) skipLineEnd() {
	p.skipWhitespace()
	tok := p.lx.Peek()
	if tok.Kind == lexer.TokenComment {
		p.lx.Next()
	}
	tok = p.lx.Peek()
	if tok.Kind == lexer.TokenNewline {
		p.lx.Next()
	}
}

// parseError creates a positioned error from the current lexer position.
func (p *parser) parseError(format string, args ...any) error {
	return p.parseErrorWithCause(nil, format, args...)
}

// parseErrorAt creates a positioned error using the given token's position.
func (p *parser) parseErrorAt(tok lexer.Token, format string, args ...any) error {
	return p.parseErrorAtWithCause(tok, nil, format, args...)
}

// parseErrorWithCause creates a positioned error from the current token and
// preserves an underlying error for errors.Is/errors.As callers.
func (p *parser) parseErrorWithCause(cause error, format string, args ...any) error {
	return p.parseErrorAtWithCause(p.lx.Peek(), cause, format, args...)
}

// parseErrorAtWithCause creates a positioned error at tok and preserves cause.
func (p *parser) parseErrorAtWithCause(tok lexer.Token, cause error, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	f := p.lx.File()
	if f != "" {
		return &cfxdata.Error{
			Filename: f,
			Line:     tok.Line,
			Column:   tok.Column,
			Message:  msg,
			Cause:    cause,
		}
	}
	return &cfxdata.Error{
		Line:    tok.Line,
		Column:  tok.Column,
		Message: msg,
		Cause:   cause,
	}
}

// invalidTokenError returns a positioned error for a byte rejected by the lexer.
func (p *parser) invalidTokenError(tok lexer.Token) error {
	return p.parseErrorAt(tok, "unexpected character %q", tok.Literal)
}

// resolveSection navigates to (or creates) the table for a dotted key path.
// It rejects a section that conflicts with a previously assigned scalar.
func (p *parser) resolveSection(parts []string) (cfxdata.Table, error) {
	current := p.doc.Root
	for _, part := range parts {
		v, ok := current[part]
		switch {
		case !ok:
			sub := make(cfxdata.Table)
			current[part] = cfxdata.TableValue{T: sub}
			current = sub
		case v.Type() == cfxdata.TableType:
			tv, _ := v.(cfxdata.TableValue)
			current = tv.T
		default:
			return nil, p.parseError("key %q is already defined as a non-table value", part)
		}
	}
	return current, nil
}

// keyExists reports whether key exists in the given table.
func keyExists(t cfxdata.Table, key string) bool {
	_, ok := t[key]
	return ok
}
