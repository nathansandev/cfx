package lexer

import (
	"strings"
)

// Lexer tokenizes CFX input text. It operates as a state machine that reads
// one token at a time via the Next method. The lexer is not safe for concurrent
// use.
type Lexer struct {
	input  []byte
	pos    int
	line   int
	col    int
	file   string
	tokens []Token
	head   int
}

// New creates a Lexer for the given input. The file parameter is used only in
// error messages and may be empty.
func New(input []byte, file string) *Lexer {
	return &Lexer{
		input: input,
		pos:   0,
		line:  1,
		col:   1,
		file:  file,
	}
}

// Lex tokenizes the entire input and returns all tokens. The returned slice
// always ends with a TokenEOF.
func (lx *Lexer) Lex() []Token {
	if lx.tokens != nil {
		return lx.tokens
	}
	for {
		tok := lx.next()
		lx.tokens = append(lx.tokens, tok)
		if tok.Kind == TokenEOF {
			break
		}
	}
	return lx.tokens
}

// Next returns the next token from the token stream. Returns TokenEOF once
// the stream is exhausted.
func (lx *Lexer) Next() Token {
	if lx.tokens == nil {
		lx.Lex()
	}
	if lx.head >= len(lx.tokens) {
		return Token{Kind: TokenEOF, Line: lx.line, Column: lx.col}
	}
	tok := lx.tokens[lx.head]
	lx.head++
	return tok
}

// Peek returns the next token without advancing the stream.
func (lx *Lexer) Peek() Token {
	if lx.tokens == nil {
		lx.Lex()
	}
	if lx.head >= len(lx.tokens) {
		return Token{Kind: TokenEOF, Line: lx.line, Column: lx.col}
	}
	return lx.tokens[lx.head]
}

// File returns the filename associated with this lexer.
func (lx *Lexer) File() string {
	return lx.file
}

// next reads the next token from the raw input.
func (lx *Lexer) next() Token {
	if lx.pos >= len(lx.input) {
		return Token{Kind: TokenEOF, Line: lx.line, Column: lx.col}
	}

	startLine := lx.line
	startCol := lx.col
	ch := lx.input[lx.pos]

	// Newlines.
	if ch == '\n' {
		lx.advance()
		return Token{Kind: TokenNewline, Literal: "\n", Line: startLine, Column: startCol}
	}

	// Carriage return (treat as newline; handle \r\n).
	if ch == '\r' {
		lx.advance()
		if lx.pos < len(lx.input) && lx.input[lx.pos] == '\n' {
			lx.advance()
		}
		return Token{Kind: TokenNewline, Literal: "\n", Line: startLine, Column: startCol}
	}

	// Whitespace (spaces and tabs, but not newlines).
	if ch == ' ' || ch == '\t' {
		lit := lx.readWhile(func(b byte) bool { return b == ' ' || b == '\t' })
		return Token{Kind: TokenWhitespace, Literal: lit, Line: startLine, Column: startCol}
	}

	// Comments.
	if ch == '#' {
		lit := lx.readUntilNewline()
		return Token{Kind: TokenComment, Literal: lit, Line: startLine, Column: startCol}
	}

	// Single-character punctuation.
	switch ch {
	case '[':
		lx.advance()
		return Token{Kind: TokenLBracket, Literal: "[", Line: startLine, Column: startCol}
	case ']':
		lx.advance()
		return Token{Kind: TokenRBracket, Literal: "]", Line: startLine, Column: startCol}
	case '{':
		lx.advance()
		return Token{Kind: TokenLBrace, Literal: "{", Line: startLine, Column: startCol}
	case '}':
		lx.advance()
		return Token{Kind: TokenRBrace, Literal: "}", Line: startLine, Column: startCol}
	case ',':
		lx.advance()
		return Token{Kind: TokenComma, Literal: ",", Line: startLine, Column: startCol}
	case ':':
		lx.advance()
		return Token{Kind: TokenColon, Literal: ":", Line: startLine, Column: startCol}
	case '=':
		lx.advance()
		return Token{Kind: TokenEqual, Literal: "=", Line: startLine, Column: startCol}
	case '.':
		lx.advance()
		return Token{Kind: TokenDot, Literal: ".", Line: startLine, Column: startCol}
	}

	// Quoted strings (double-quoted only).
	if ch == '"' {
		return lx.readString(startLine, startCol)
	}

	// Negative numbers start with '-'. A hyphen not followed by a digit is a
	// valid bare-key starter and is handled by the bare-key branch below.
	if ch == '-' {
		if lx.pos+1 < len(lx.input) && isDigit(lx.input[lx.pos+1]) {
			return lx.readNumber(startLine, startCol)
		}
	}

	// Digit start: number. Must check before bare keys since digits are
	// valid bare key continuation characters but never bare key starters.
	if isDigit(ch) {
		return lx.readNumber(startLine, startCol)
	}

	// Bare keys, keywords (true, false, null). Bare keys must start with
	// a letter, underscore, or hyphen. Digits are only valid in subsequent
	// positions.
	if isBareKeyStartChar(ch) {
		return lx.readBareOrKeyword(startLine, startCol)
	}

	// Any other byte is invalid. Keep lexing after reporting it so consumers
	// receive an explicit error token rather than a false end-of-input.
	lx.advance()
	return Token{Kind: TokenError, Literal: string([]byte{ch}), Line: startLine, Column: startCol}
}

// readString reads a double-quoted string with escape sequences. Returns the
// complete string token including quotes.
func (lx *Lexer) readString(startLine, startCol int) Token {
	var b strings.Builder
	b.WriteByte(lx.input[lx.pos]) // opening quote
	lx.advance()

	for lx.pos < len(lx.input) {
		ch := lx.input[lx.pos]
		if ch == '"' {
			b.WriteByte(ch)
			lx.advance()
			return Token{Kind: TokenString, Literal: b.String(), Line: startLine, Column: startCol}
		}
		if ch == '\\' {
			b.WriteByte(ch)
			lx.advance()
			if lx.pos >= len(lx.input) {
				return Token{
					Kind:    TokenString,
					Literal: b.String(),
					Line:    startLine,
					Column:  startCol,
				}
			}
			esc := lx.input[lx.pos]
			switch esc {
			case '"', '\\', 'n', 'r', 't':
				b.WriteByte(esc)
				lx.advance()
			case 'u':
				b.WriteByte(esc)
				lx.advance()
				for i := 0; i < 4 && lx.pos < len(lx.input); i++ {
					b.WriteByte(lx.input[lx.pos])
					lx.advance()
				}
			default:
				b.WriteByte(esc)
				lx.advance()
			}
			continue
		}
		if ch == '\n' {
			// Unterminated string (newline before closing quote).
			return Token{
				Kind:    TokenString,
				Literal: b.String(),
				Line:    startLine,
				Column:  startCol,
			}
		}
		b.WriteByte(ch)
		lx.advance()
	}

	// Unterminated string at EOF.
	return Token{Kind: TokenString, Literal: b.String(), Line: startLine, Column: startCol}
}

// readNumber reads an integer or float token.
func (lx *Lexer) readNumber(startLine, startCol int) Token {
	start := lx.pos

	if lx.pos < len(lx.input) && lx.input[lx.pos] == '-' {
		lx.advance()
	}

	lx.readDigits()

	isFloat := false
	if lx.pos < len(lx.input) && lx.input[lx.pos] == '.' {
		isFloat = true
		lx.advance()
		lx.readDigits()
	}

	if lx.pos < len(lx.input) && (lx.input[lx.pos] == 'e' || lx.input[lx.pos] == 'E') {
		isFloat = true
		lx.advance()
		if lx.pos < len(lx.input) && (lx.input[lx.pos] == '+' || lx.input[lx.pos] == '-') {
			lx.advance()
		}
		lx.readDigits()
	}

	lit := string(lx.input[start:lx.pos])
	kind := TokenInteger
	if isFloat {
		kind = TokenFloat
	}
	return Token{Kind: kind, Literal: lit, Line: startLine, Column: startCol}
}

// readDigits consumes consecutive digit characters.
func (lx *Lexer) readDigits() {
	for lx.pos < len(lx.input) && isDigit(lx.input[lx.pos]) {
		lx.advance()
	}
}

// readBareOrKeyword reads a bare key or a keyword (true, false, null).
func (lx *Lexer) readBareOrKeyword(startLine, startCol int) Token {
	lit := lx.readWhile(isBareKeyChar)

	switch lit {
	case "true":
		return Token{Kind: TokenTrue, Literal: lit, Line: startLine, Column: startCol}
	case "false":
		return Token{Kind: TokenFalse, Literal: lit, Line: startLine, Column: startCol}
	case "null":
		return Token{Kind: TokenNull, Literal: lit, Line: startLine, Column: startCol}
	default:
		return Token{Kind: TokenBareKey, Literal: lit, Line: startLine, Column: startCol}
	}
}

// readWhile consumes bytes while the predicate holds and returns them as a string.
func (lx *Lexer) readWhile(pred func(byte) bool) string {
	start := lx.pos
	for lx.pos < len(lx.input) && pred(lx.input[lx.pos]) {
		lx.advance()
	}
	return string(lx.input[start:lx.pos])
}

// readUntilNewline consumes bytes until a newline or EOF.
func (lx *Lexer) readUntilNewline() string {
	start := lx.pos
	for lx.pos < len(lx.input) && lx.input[lx.pos] != '\n' && lx.input[lx.pos] != '\r' {
		lx.advance()
	}
	return string(lx.input[start:lx.pos])
}

// advance moves the lexer position forward by one byte, tracking line/column.
func (lx *Lexer) advance() {
	if lx.pos >= len(lx.input) {
		return
	}
	if lx.input[lx.pos] == '\n' {
		lx.line++
		lx.col = 1
	} else {
		lx.col++
	}
	lx.pos++
}

// isBareKeyStartChar reports whether ch can start an ASCII bare key. Digits
// are not allowed as starters to avoid ambiguity with numeric literals.
// Non-ASCII bare keys are not supported.
func isBareKeyStartChar(ch byte) bool {
	return ch == '_' || ch == '-' ||
		(ch >= 'a' && ch <= 'z') ||
		(ch >= 'A' && ch <= 'Z')
}

// isBareKeyChar reports whether ch is valid in a bare key (including
// continuation characters like digits).
func isBareKeyChar(ch byte) bool {
	if isBareKeyStartChar(ch) {
		return true
	}
	if ch >= '0' && ch <= '9' {
		return true
	}
	return false
}

// isDigit reports whether ch is an ASCII digit.
func isDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}
