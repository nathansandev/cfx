package parser

import (
	"strings"

	"github.com/nathansandev/cfx/internal/cfxdata"
	"github.com/nathansandev/cfx/internal/lexer"
)

// parseClassic parses the input using the CFX Classic grammar. Classic mode
// supports only single-level sections, bare keys, and string values.
func (p *parser) parseClassic() (*cfxdata.Document, error) {
	for {
		tok := p.lx.Peek()
		switch tok.Kind {
		case lexer.TokenEOF:
			return p.doc, nil

		case lexer.TokenNewline, lexer.TokenWhitespace:
			p.lx.Next()

		case lexer.TokenComment:
			p.skipLineEnd()

		case lexer.TokenError:
			return nil, p.invalidTokenError(tok)

		case lexer.TokenLBracket:
			if err := p.classicSection(); err != nil {
				return nil, err
			}

		case lexer.TokenBareKey:
			if err := p.classicAssignment(); err != nil {
				return nil, err
			}

		default:
			return nil, p.parseError("unexpected token %s in Classic mode", tok.Kind)
		}
	}
}

// classicSection parses a single-level section header: [ key ]
// Dotted sections are rejected in Classic mode.
func (p *parser) classicSection() error {
	p.lx.Next() // consume [

	p.skipWhitespace()

	keyTok := p.lx.Next()
	if keyTok.Kind != lexer.TokenBareKey {
		return p.parseError("expected section key, got %s", keyTok.Kind)
	}

	p.skipWhitespace()

	if p.lx.Peek().Kind == lexer.TokenDot {
		return p.parseError("dotted section [%s...] is not allowed in Classic mode; use [single_key] only", keyTok.Literal)
	}

	close := p.lx.Next()
	if close.Kind != lexer.TokenRBracket {
		return p.parseError("expected ']' to close section, got %s", close.Kind)
	}

	// Navigate to or create the section table.
	if _, exists := p.doc.Root[keyTok.Literal]; !exists {
		p.doc.Root[keyTok.Literal] = cfxdata.TableValue{T: make(cfxdata.Table)}
	}
	tv, ok := p.doc.Root[keyTok.Literal].(cfxdata.TableValue)
	if !ok {
		return p.parseError("key %q is already defined as a non-table value", keyTok.Literal)
	}
	p.current = tv.T

	p.skipLineEnd()
	return nil
}

// classicAssignment parses a key = value pair where the value is always a
// trimmed string.
func (p *parser) classicAssignment() error {
	keyTok := p.lx.Next()
	if keyTok.Kind != lexer.TokenBareKey {
		return p.parseError("expected key, got %s", keyTok.Kind)
	}

	p.skipWhitespace()

	eq := p.lx.Next()
	if eq.Kind != lexer.TokenEqual {
		return p.parseError("expected '=' after key %q, got %s", keyTok.Literal, eq.Kind)
	}

	p.skipWhitespace()

	val, err := p.classicReadValue()
	if err != nil {
		return err
	}

	if keyExists(p.current, keyTok.Literal) {
		return p.parseError("duplicate key %q", keyTok.Literal)
	}

	p.current[keyTok.Literal] = cfxdata.String{S: val}
	return nil
}

// classicReadValue collects the remaining tokens on the line as a trimmed
// string value.
func (p *parser) classicReadValue() (string, error) {
	var parts []string

	for {
		tok := p.lx.Peek()
		switch tok.Kind {
		case lexer.TokenEOF, lexer.TokenNewline:
			val := strings.TrimSpace(strings.Join(parts, ""))
			return val, nil

		case lexer.TokenComment:
			val := strings.TrimSpace(strings.Join(parts, ""))
			return val, nil

		default:
			p.lx.Next()
			if tok.Kind == lexer.TokenWhitespace && len(parts) > 0 {
				parts = append(parts, tok.Literal)
			} else {
				parts = append(parts, tok.Literal)
			}
		}
	}
}
