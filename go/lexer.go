package cfx

import (
	"strings"
	"unicode/utf8"
)

func tokenAt(source []byte, kind SyntaxTokenKind, start, end int) SyntaxToken {
	pos := makePosition(source, start)
	return SyntaxToken{Kind: kind, Start: start, End: end, Line: pos.Line, Column: pos.Column,
		Text: string(source[start:end])}
}

func tokenAtPosition(source []byte, kind SyntaxTokenKind, start, end, line, column int) SyntaxToken {
	return SyntaxToken{Kind: kind, Start: start, End: end, Line: line, Column: column,
		Text: string(source[start:end])}
}

func advancePosition(source []byte, line, column *int) {
	for pos := 0; pos < len(source); {
		switch source[pos] {
		case '\r':
			if pos+1 < len(source) && source[pos+1] == '\n' {
				(*line)++
				*column = 1
				pos += 2
				continue
			}
			(*column)++
			pos++
		case '\n':
			(*line)++
			*column = 1
			pos++
		default:
			_, size := utf8.DecodeRune(source[pos:])
			if size <= 0 {
				size = 1
			}
			(*column)++
			pos += size
		}
	}
}

func lexLineSyntax(source []byte, mode Mode, filename string) []SyntaxToken {
	_ = filename
	var tokens []SyntaxToken
	pos := 0
	line, column := 1, 1
	if hasBOM(source) {
		tokens = append(tokens, tokenAtPosition(source, SyntaxTokenBOM, 0, 3, line, column))
		pos = 3
	}
	for pos < len(source) {
		start := pos
		tokenLine, tokenColumn := line, column
		b := source[pos]
		kind := SyntaxTokenError
		switch {
		case b == '\n':
			pos++
			kind = SyntaxTokenNewline
		case b == '\r' && pos+1 < len(source) && source[pos+1] == '\n':
			pos += 2
			kind = SyntaxTokenNewline
		case b == ' ' || b == '\t':
			pos++
			for pos < len(source) && (source[pos] == ' ' || source[pos] == '\t') {
				pos++
			}
			kind = SyntaxTokenWhitespace
		case b == '#' || (mode == ModeIni && b == ';'):
			pos++
			for pos < len(source) && source[pos] != '\n' && source[pos] != '\r' {
				pos++
			}
			kind = SyntaxTokenComment
		case b == '"':
			pos = scanLineString(source, pos)
			kind = SyntaxTokenString
		case isLinePunctuation(b):
			pos++
			kind = SyntaxTokenPunctuation
		default:
			// A line-oriented SyntaxDocument retains raw values.  The lexer still
			// groups ordinary UTF-8 runs as bare-key-ish tokens for SyntaxDocument
			// inspection; the language parser applies the stricter key and
			// value rules in context.
			for pos < len(source) && !isLineTokenBoundary(source, pos, mode) {
				pos++
			}
			kind = SyntaxTokenBareKey
			if start == pos {
				pos++
				kind = SyntaxTokenError
			}
		}
		tokens = append(tokens, tokenAtPosition(source, kind, start, pos, tokenLine, tokenColumn))
		advancePosition(source[start:pos], &line, &column)
	}
	end := len(source)
	tokens = append(tokens, tokenAtPosition(source, SyntaxTokenEOF, end, end, line, column))
	return tokens
}

func isLinePunctuation(b byte) bool {
	switch b {
	case '[', ']', '=', '.', ':', '{', '}', ',', '+', '-':
		return true
	default:
		return false
	}
}

func isLineTokenBoundary(source []byte, pos int, mode Mode) bool {
	b := source[pos]
	if b == '\n' || b == '\r' || b == ' ' || b == '\t' || b == '"' || b == '#' {
		return true
	}
	return mode == ModeIni && b == ';'
}

func scanLineString(source []byte, start int) int {
	pos := start + 1
	for pos < len(source) {
		switch source[pos] {
		case '\\':
			pos++
			if pos < len(source) {
				pos++
			}
		case '"':
			return pos + 1
		case '\n', '\r':
			return pos
		default:
			pos++
		}
	}
	return pos
}

func lexCFX(source []byte, filename string) []SyntaxToken {
	_ = filename
	var tokens []SyntaxToken
	pos := 0
	line, column := 1, 1
	if hasBOM(source) {
		tokens = append(tokens, tokenAtPosition(source, SyntaxTokenBOM, 0, 3, line, column))
		pos = 3
	}
	for pos < len(source) {
		start := pos
		tokenLine, tokenColumn := line, column
		b := source[pos]
		kind := SyntaxTokenError
		switch {
		case b == '\n':
			pos++
			kind = SyntaxTokenNewline
		case b == '\r' && pos+1 < len(source) && source[pos+1] == '\n':
			pos += 2
			kind = SyntaxTokenNewline
		case b == ' ' || b == '\t':
			pos++
			for pos < len(source) && (source[pos] == ' ' || source[pos] == '\t') {
				pos++
			}
			kind = SyntaxTokenWhitespace
		case b == '#':
			pos = scanLineComment(source, pos+1)
			kind = SyntaxTokenComment
		case b == '/' && pos+1 < len(source) && source[pos+1] == '/':
			pos = scanLineComment(source, pos+2)
			kind = SyntaxTokenComment
		case b == '/' && pos+1 < len(source) && source[pos+1] == '*':
			end, closed := scanBlockComment(source, pos+2)
			pos = end
			if !closed {
				kind = SyntaxTokenError
			} else {
				kind = SyntaxTokenComment
			}
		case b == '"':
			pos, _ = scanCFXString(source, pos)
			kind = SyntaxTokenString
		case b == '-' && pos+1 < len(source) &&
			(source[pos+1] == '.' || source[pos+1] == '+' || isDigit(source[pos+1])):
			pos = scanCFXNumericOrHyphenKey(source, pos)
			kind = numericTokenKind(source, start, pos)
		case isDigit(b) || (b == '.' && pos+1 < len(source) && isDigit(source[pos+1])) ||
			(b == '+' && pos+1 < len(source) && isNumericCandidateChar(source[pos+1])):
			pos = scanNumericCandidate(source, pos)
			kind = numericTokenKind(source, start, pos)
		case isCFXNonFiniteStart(source, pos):
			// Non-finite spellings are retained as one bare token.  They are
			// rejected by the value parser, but must not be split into a
			// hyphen and a key prefix.
			pos = scanCFXBareToken(source, pos)
			kind = SyntaxTokenBareKey
		case isBareStart(b):
			pos = scanCFXBareToken(source, pos)
			text := string(source[start:pos])
			kind = SyntaxTokenBareKey
			if text == "---" {
				kind = SyntaxTokenPunctuation
			}
			switch text {
			case "true", "false":
				if kind == SyntaxTokenBareKey {
					kind = SyntaxTokenBoolean
				}
			case "null":
				if kind == SyntaxTokenBareKey {
					kind = SyntaxTokenNull
				}
			}
		case isCFXPunctuation(b):
			pos++
			kind = SyntaxTokenPunctuation
		default:
			// Catch stray closing block-comment delimiters and all bytes
			// that cannot be a CFX token. UTF-8 validity was checked before
			// lexing, so this is a syntax/lexical error rather than an
			// encoding error.
			_, size := utf8.DecodeRune(source[pos:])
			if size <= 0 {
				size = 1
			}
			pos += size
		}
		tokens = append(tokens, tokenAtPosition(source, kind, start, pos, tokenLine, tokenColumn))
		advancePosition(source[start:pos], &line, &column)
	}
	end := len(source)
	tokens = append(tokens, tokenAtPosition(source, SyntaxTokenEOF, end, end, line, column))
	return tokens
}

func isCFXPunctuation(b byte) bool {
	switch b {
	case '[', ']', '{', '}', ',', ':', '=', '.':
		return true
	default:
		return false
	}
}

func scanLineComment(source []byte, pos int) int {
	for pos < len(source) && source[pos] != '\n' && source[pos] != '\r' {
		pos++
	}
	return pos
}

func scanBlockComment(source []byte, pos int) (int, bool) {
	for pos+1 < len(source) {
		if source[pos] == '*' && source[pos+1] == '/' {
			return pos + 2, true
		}
		pos++
	}
	return len(source), false
}

func scanNumericCandidate(source []byte, pos int) int {
	for pos < len(source) {
		if !isNumericCandidateChar(source[pos]) {
			return pos
		}
		pos++
	}
	return pos
}

// scanCFXNumericOrHyphenKey keeps a hyphen-start bare key intact when its
// initial characters also look like a number.  CFX permits keys such as
// -1worker and -0x1; the same source prefix is a numeric candidate at a value
// position.  The parser resolves that context, while the lexer must not split
// a valid key into a number and a second bare token.
func scanCFXNumericOrHyphenKey(source []byte, start int) int {
	end := scanNumericCandidate(source, start)
	if end <= start || !allBareKeyBytes(source[start:end]) {
		return end
	}
	for end < len(source) && isBareChar(source[end]) {
		end++
	}
	return end
}

func scanCFXBareToken(source []byte, start int) int {
	pos := start
	for pos < len(source) && isBareChar(source[pos]) {
		pos++
	}
	return pos
}

func isCFXNonFiniteStart(source []byte, start int) bool {
	end := scanCFXBareToken(source, start)
	return end > start && isNonFinite(string(source[start:end]))
}

func allBareKeyBytes(source []byte) bool {
	if len(source) == 0 || !isBareStart(source[0]) {
		return false
	}
	for pos := 1; pos < len(source); pos++ {
		if !isBareChar(source[pos]) {
			return false
		}
	}
	return true
}

func isNumericCandidateChar(b byte) bool {
	switch b {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '.', 'e', 'E', '+', '-':
		return true
	default:
		return false
	}
}

func numericToken(source []byte, start, end int) SyntaxToken {
	text := string(source[start:end])
	return tokenAt(source, numericTokenKindText(text), start, end)
}

func numericTokenKind(source []byte, start, end int) SyntaxTokenKind {
	return numericTokenKindText(string(source[start:end]))
}

func numericTokenKindText(text string) SyntaxTokenKind {
	if strings.ContainsAny(text, ".eE") {
		return SyntaxTokenFloat
	}
	return SyntaxTokenInteger
}

// scanCFXString returns the end of the longest string token and whether it
// uses triple quotes. The parser checks escapes and
// reports an invalid escape at its opening backslash.
func scanCFXString(source []byte, start int) (int, bool) {
	multiline := start+3 <= len(source) && string(source[start:start+3]) == `"""`
	pos := start
	if multiline {
		pos += 3
		for pos < len(source) {
			if source[pos] == '\\' {
				pos++
				if pos < len(source) {
					pos++
				}
				continue
			}
			if pos+2 < len(source) && source[pos] == '"' && source[pos+1] == '"' && source[pos+2] == '"' {
				return pos + 3, true
			}
			pos++
		}
		return pos, true
	}
	pos++
	for pos < len(source) {
		switch source[pos] {
		case '\\':
			pos++
			if pos < len(source) {
				pos++
			}
		case '"':
			return pos + 1, false
		case '\n', '\r':
			return pos, false
		default:
			pos++
		}
	}
	return pos, false
}

func hasBOM(source []byte) bool {
	return len(source) >= 3 && source[0] == 0xef && source[1] == 0xbb && source[2] == 0xbf
}

func validateUTF8(source []byte, filename string) error {
	pos := 0
	if hasBOM(source) {
		pos = 3
	}
	for pos < len(source) {
		r, size := utf8.DecodeRune(source[pos:])
		if r == utf8.RuneError && size == 1 {
			p := makePosition(source, pos)
			return positionedError(ErrorCategoryInvalidUTF8, nil, p.Offset, p.Line, p.Column,
				filename, "invalid UTF-8 encoding")
		}
		pos += size
	}
	return nil
}

func validateLineEndings(source []byte, filename string) error {
	for pos := 0; pos < len(source); pos++ {
		if source[pos] != '\r' {
			continue
		}
		if pos+1 >= len(source) || source[pos+1] != '\n' {
			p := makePosition(source, pos)
			return positionedError(ErrorCategoryUnexpectedToken, nil, p.Offset, p.Line, p.Column,
				filename, "bare carriage return is not a line ending")
		}
		pos++
	}
	return nil
}

func makePosition(source []byte, offset int) Position {
	if offset < 0 {
		offset = 0
	}
	if offset > len(source) {
		offset = len(source)
	}
	line := 1
	column := 1
	pos := 0
	if hasBOM(source) {
		pos = 3
	}
	for pos < offset {
		switch source[pos] {
		case '\n':
			line++
			column = 1
			pos++
		case '\r':
			if pos+1 < offset && source[pos+1] == '\n' {
				line++
				column = 1
				pos += 2
			} else {
				// Invalid bare CR still receives a deterministic scalar
				// position.
				column++
				pos++
			}
		default:
			_, size := utf8.DecodeRune(source[pos:])
			if size == 0 {
				size = 1
			}
			if pos+size > offset {
				// The offset points into an invalid/incomplete scalar. The
				// contract calls this the next scalar column.
				column++
				pos = offset
				continue
			}
			column++
			pos += size
		}
	}
	return Position{Offset: offset, Line: line, Column: column}
}

func lineAt(source []byte, offset int) int { return makePosition(source, offset).Line }

func columnAt(source []byte, offset int) int { return makePosition(source, offset).Column }

func isBareStart(b byte) bool {
	return b == '_' || b == '-' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isBareChar(b byte) bool {
	return isBareStart(b) || isDigit(b)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func positionedError(category ErrorCategory, first *Position, offset, line, column int, filename, message string) *Error {
	p := &Position{Offset: offset, Line: line, Column: column}
	return &Error{Category: category, Filename: filename, Offset: offset, OffsetValid: true,
		Line: line, Column: column, Position: p, FirstPosition: first, Message: message}
}
