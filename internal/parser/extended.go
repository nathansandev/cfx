package parser

import (
	"strconv"
	"strings"

	"github.com/nathansandev/cfx/internal/cfxdata"
	"github.com/nathansandev/cfx/internal/lexer"
)

// parseExtended parses the input using the CFX Extended grammar.
func (p *parser) parseExtended() (*cfxdata.Document, error) {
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
			if err := p.extendedSection(); err != nil {
				return nil, err
			}

		case lexer.TokenBareKey:
			if err := p.extendedAssignment(); err != nil {
				return nil, err
			}

		default:
			return nil, p.parseError("unexpected token %s", tok.Kind)
		}
	}
}

// extendedSection parses a section header that may use dotted keys.
func (p *parser) extendedSection() error {
	p.lx.Next() // consume [
	p.skipWhitespace()

	parts, err := p.readDottedKey()
	if err != nil {
		return err
	}

	p.skipWhitespace()

	close := p.lx.Next()
	if close.Kind != lexer.TokenRBracket {
		return p.parseError("expected ']' to close section, got %s", close.Kind)
	}

	current, err := p.resolveSection(parts)
	if err != nil {
		return err
	}
	p.current = current
	p.skipLineEnd()
	return nil
}

// extendedAssignment parses a key [: type] = value pair.
func (p *parser) extendedAssignment() error {
	keyTok := p.lx.Next()
	if keyTok.Kind != lexer.TokenBareKey {
		return p.parseError("expected key, got %s", keyTok.Kind)
	}

	p.skipWhitespace()

	// Check for type annotation: key: type = value
	var declaredType string
	if p.lx.Peek().Kind == lexer.TokenColon {
		p.lx.Next() // consume ':'
		p.skipWhitespace()
		typeTok := p.lx.Next()
		if typeTok.Kind != lexer.TokenBareKey {
			return p.parseError("expected type name after ':', got %s", typeTok.Kind)
		}
		declaredType = typeTok.Literal
		p.skipWhitespace()
	}

	eq := p.lx.Next()
	if eq.Kind != lexer.TokenEqual {
		return p.parseError("expected '=' after key %q, got %s", keyTok.Literal, eq.Kind)
	}

	p.skipWhitespace()

	val, err := p.readValue(0)
	if err != nil {
		return err
	}

	if declaredType != "" {
		if err := validateTypeAnnotation(declaredType, val); err != nil {
			return p.parseErrorWithCause(err, "type annotation %q", declaredType)
		}
	}

	if keyExists(p.current, keyTok.Literal) {
		return p.parseError("duplicate key %q", keyTok.Literal)
	}

	p.current[keyTok.Literal] = val
	return nil
}

// readValue dispatches to the appropriate value reader.
func (p *parser) readValue(depth int) (cfxdata.Value, error) {
	tok := p.lx.Peek()
	switch tok.Kind {
	case lexer.TokenString:
		return p.readString()
	case lexer.TokenInteger:
		return p.readInt()
	case lexer.TokenFloat:
		return p.readFloat()
	case lexer.TokenTrue:
		p.lx.Next()
		return cfxdata.Bool{B: true}, nil
	case lexer.TokenFalse:
		p.lx.Next()
		return cfxdata.Bool{B: false}, nil
	case lexer.TokenNull:
		p.lx.Next()
		return cfxdata.Null{}, nil
	case lexer.TokenLBracket:
		return p.readArray(depth + 1)
	case lexer.TokenLBrace:
		return p.readInlineTable(depth + 1)
	case lexer.TokenError:
		return nil, p.invalidTokenError(tok)
	default:
		return nil, p.parseError("expected value, got %s", tok.Kind)
	}
}

// readString parses a double-quoted string token and processes escape sequences.
func (p *parser) readString() (cfxdata.String, error) {
	tok := p.lx.Next()
	if tok.Kind != lexer.TokenString {
		return cfxdata.String{}, p.parseErrorAt(tok, "expected string, got %s", tok.Kind)
	}

	raw := tok.Literal
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return cfxdata.String{}, p.parseErrorAt(tok, "unterminated string")
	}

	inner := raw[1 : len(raw)-1]

	var b strings.Builder
	b.Grow(len(inner))

	i := 0
	for i < len(inner) {
		if inner[i] == '\\' {
			if i+1 >= len(inner) {
				return cfxdata.String{}, p.parseErrorAt(tok, "trailing backslash in string")
			}
			esc := inner[i+1]
			switch esc {
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'u':
				if i+5 >= len(inner) {
					return cfxdata.String{}, p.parseErrorAt(tok, "incomplete unicode escape \\u")
				}
				hex := inner[i+2 : i+6]
				cp, err := strconv.ParseInt(hex, 16, 32)
				if err != nil {
					return cfxdata.String{}, p.parseErrorAt(tok, "invalid unicode escape \\u%s", hex)
				}
				if cp > 0x10FFFF || (cp >= 0xD800 && cp <= 0xDFFF) {
					return cfxdata.String{}, p.parseErrorAt(tok, "invalid unicode code point \\u%s", hex)
				}
				b.WriteRune(rune(cp))
				i += 4
			default:
				return cfxdata.String{}, p.parseErrorAt(tok, "invalid escape sequence '\\%c'", esc)
			}
			i += 2
			continue
		}
		b.WriteByte(inner[i])
		i++
	}

	return cfxdata.String{S: b.String()}, nil
}

// readInt parses an integer token.
func (p *parser) readInt() (cfxdata.Int, error) {
	tok := p.lx.Next()
	n, err := strconv.ParseInt(tok.Literal, 10, 64)
	if err != nil {
		return cfxdata.Int{}, p.parseErrorAtWithCause(tok, err, "invalid integer %q", tok.Literal)
	}
	return cfxdata.Int{I: n}, nil
}

// readFloat parses a floating-point token.
func (p *parser) readFloat() (cfxdata.Float, error) {
	tok := p.lx.Next()
	f, err := strconv.ParseFloat(tok.Literal, 64)
	if err != nil {
		return cfxdata.Float{}, p.parseErrorAtWithCause(tok, err, "invalid float %q", tok.Literal)
	}
	return cfxdata.Float{F: f}, nil
}

// readArray parses an array value: [ v1, v2, v3 ]
// Multiline arrays are supported by skipping newlines between elements.
func (p *parser) readArray(depth int) (cfxdata.Array, error) {
	if depth > maxNestingDepth {
		return cfxdata.Array{}, p.parseError("nesting exceeds maximum depth of %d", maxNestingDepth)
	}
	p.lx.Next() // consume [
	p.skipWhitespaceAndNewlines()

	var vals []cfxdata.Value

	if p.lx.Peek().Kind == lexer.TokenRBracket {
		p.lx.Next()
		return cfxdata.Array{V: vals}, nil
	}

	for {
		p.skipWhitespaceAndNewlines()

		if len(vals) >= maxArrayElements {
			return cfxdata.Array{}, p.parseError("array exceeds maximum element count of %d", maxArrayElements)
		}

		v, err := p.readValue(depth)
		if err != nil {
			return cfxdata.Array{}, err
		}
		vals = append(vals, v)

		p.skipWhitespaceAndNewlines()

		tok := p.lx.Peek()
		switch tok.Kind {
		case lexer.TokenComma:
			p.lx.Next()
			p.skipWhitespaceAndNewlines()
			if p.lx.Peek().Kind == lexer.TokenRBracket {
				p.lx.Next()
				return cfxdata.Array{V: vals}, nil
			}
		case lexer.TokenRBracket:
			p.lx.Next()
			return cfxdata.Array{V: vals}, nil
		default:
			return cfxdata.Array{}, p.parseError("expected ',' or ']' in array, got %s", tok.Kind)
		}
	}
}

// readInlineTable parses an inline table: { k1 = v1, k2 = v2 }
func (p *parser) readInlineTable(depth int) (cfxdata.TableValue, error) {
	if depth > maxNestingDepth {
		return cfxdata.TableValue{}, p.parseError("nesting exceeds maximum depth of %d", maxNestingDepth)
	}
	p.lx.Next() // consume {
	p.skipWhitespace()

	tbl := make(cfxdata.Table)

	if p.lx.Peek().Kind == lexer.TokenRBrace {
		p.lx.Next()
		return cfxdata.TableValue{T: tbl}, nil
	}

	for {
		p.skipWhitespace()

		keyTok := p.lx.Next()
		if keyTok.Kind != lexer.TokenBareKey {
			return cfxdata.TableValue{}, p.parseError("expected key in inline table, got %s", keyTok.Kind)
		}

		p.skipWhitespace()

		eq := p.lx.Next()
		if eq.Kind != lexer.TokenEqual {
			return cfxdata.TableValue{}, p.parseError("expected '=' in inline table after key %q, got %s", keyTok.Literal, eq.Kind)
		}

		p.skipWhitespace()

		val, err := p.readValue(depth)
		if err != nil {
			return cfxdata.TableValue{}, err
		}

		if keyExists(tbl, keyTok.Literal) {
			return cfxdata.TableValue{}, p.parseError("duplicate key %q in inline table", keyTok.Literal)
		}
		tbl[keyTok.Literal] = val

		p.skipWhitespace()

		tok := p.lx.Peek()
		switch tok.Kind {
		case lexer.TokenComma:
			p.lx.Next()
			p.skipWhitespace()
			if p.lx.Peek().Kind == lexer.TokenRBrace {
				p.lx.Next()
				return cfxdata.TableValue{T: tbl}, nil
			}
		case lexer.TokenRBrace:
			p.lx.Next()
			return cfxdata.TableValue{T: tbl}, nil
		default:
			return cfxdata.TableValue{}, p.parseError("expected ',' or '}' in inline table, got %s", tok.Kind)
		}
	}
}

// readDottedKey reads a dot-separated key path and returns the parts.
func (p *parser) readDottedKey() ([]string, error) {
	var parts []string

	tok := p.lx.Next()
	if tok.Kind != lexer.TokenBareKey {
		return nil, p.parseError("expected key, got %s", tok.Kind)
	}
	parts = append(parts, tok.Literal)
	if len(parts) > maxNestingDepth {
		return nil, p.parseError("section nesting exceeds maximum depth of %d", maxNestingDepth)
	}

	for {
		p.skipWhitespace()
		if p.lx.Peek().Kind != lexer.TokenDot {
			break
		}
		p.lx.Next() // consume dot
		p.skipWhitespace()

		next := p.lx.Next()
		if next.Kind != lexer.TokenBareKey {
			return nil, p.parseError("expected key after '.', got %s", next.Kind)
		}
		parts = append(parts, next.Literal)
		if len(parts) > maxNestingDepth {
			return nil, p.parseError("section nesting exceeds maximum depth of %d", maxNestingDepth)
		}
	}

	return parts, nil
}

// validateTypeAnnotation checks that a value is compatible with the declared
// type annotation.
func validateTypeAnnotation(typ string, val cfxdata.Value) error {
	switch strings.ToLower(typ) {
	case "string":
		if val.Type() != cfxdata.StringType {
			return &cfxdata.Error{Message: "value is not a string"}
		}
	case "int":
		if val.Type() != cfxdata.IntType {
			return &cfxdata.Error{Message: "value is not an integer"}
		}
	case "float":
		if val.Type() != cfxdata.FloatType && val.Type() != cfxdata.IntType {
			return &cfxdata.Error{Message: "value is not a number"}
		}
	case "bool":
		if val.Type() != cfxdata.BoolType {
			return &cfxdata.Error{Message: "value is not a boolean"}
		}
	default:
		return &cfxdata.Error{Message: "unknown type annotation: " + typ}
	}
	return nil
}
