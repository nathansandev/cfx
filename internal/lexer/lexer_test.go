package lexer

import (
	"testing"
)

func tokenKinds(tokens []Token) []Kind {
	kinds := make([]Kind, len(tokens))
	for i, tok := range tokens {
		kinds[i] = tok.Kind
	}
	return kinds
}

func kindsEqual(a, b []Kind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestLexerBareKeys(t *testing.T) {
	lx := New([]byte("name = value\nport = 8080"), "test.conf")
	tokens := lx.Lex()

	// Filter out whitespace and newlines for easier assertion.
	var relevant []Token
	for _, tok := range tokens {
		if tok.Kind != TokenWhitespace && tok.Kind != TokenNewline {
			relevant = append(relevant, tok)
		}
	}

	expected := []struct {
		kind    Kind
		literal string
	}{
		{TokenBareKey, "name"},
		{TokenEqual, "="},
		{TokenBareKey, "value"},
		{TokenBareKey, "port"},
		{TokenEqual, "="},
		{TokenInteger, "8080"},
		{TokenEOF, ""},
	}

	if len(relevant) != len(expected) {
		t.Fatalf("token count: got %d, want %d", len(relevant), len(expected))
	}

	for i, exp := range expected {
		if relevant[i].Kind != exp.kind {
			t.Errorf("token[%d]: kind = %v, want %v", i, relevant[i].Kind, exp.kind)
		}
		if relevant[i].Literal != exp.literal {
			t.Errorf("token[%d]: literal = %q, want %q", i, relevant[i].Literal, exp.literal)
		}
	}
}

func TestLexerComments(t *testing.T) {
	lx := New([]byte("# this is a comment\nkey = val"), "")
	tokens := lx.Lex()

	var comments []Token
	for _, tok := range tokens {
		if tok.Kind == TokenComment {
			comments = append(comments, tok)
		}
	}

	if len(comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(comments))
	}
	if comments[0].Literal != "# this is a comment" {
		t.Errorf("comment literal: got %q", comments[0].Literal)
	}
}

func TestLexerSections(t *testing.T) {
	lx := New([]byte("[server]\nhost = \"localhost\""), "")
	tokens := lx.Lex()

	var relevant []Token
	for _, tok := range tokens {
		if tok.Kind != TokenWhitespace && tok.Kind != TokenNewline {
			relevant = append(relevant, tok)
		}
	}

	expected := []Kind{TokenLBracket, TokenBareKey, TokenRBracket, TokenBareKey, TokenEqual, TokenString, TokenEOF}
	got := tokenKinds(relevant)
	if !kindsEqual(got, expected) {
		t.Errorf("section tokens: got %v, want %v", got, expected)
	}
}

func TestLexerDottedSections(t *testing.T) {
	lx := New([]byte("[server.tls]\ncert = \"/path\""), "")
	tokens := lx.Lex()

	var relevant []Token
	for _, tok := range tokens {
		if tok.Kind != TokenWhitespace && tok.Kind != TokenNewline {
			relevant = append(relevant, tok)
		}
	}

	// [ server . tls ] cert = "/path"
	expectedKinds := []Kind{
		TokenLBracket,
		TokenBareKey,
		TokenDot,
		TokenBareKey,
		TokenRBracket,
		TokenBareKey,
		TokenEqual,
		TokenString,
		TokenEOF,
	}

	got := tokenKinds(relevant)
	if len(got) != len(expectedKinds) {
		t.Fatalf("dotted section token count: got %d, want %d\nTokens: %v", len(got), len(expectedKinds), relevant)
	}
	for i, ek := range expectedKinds {
		if got[i] != ek {
			t.Errorf("dotted section token[%d]: kind = %v, want %v (literal=%q)", i, got[i], ek, relevant[i].Literal)
		}
	}
}

func TestLexerStrings(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{`"hello"`, `"hello"`},
		{`"escape \"quotes\""`, `"escape \"quotes\""`},
		{`"new\nline"`, `"new\nline"`},
		{`"tab\there"`, `"tab\there"`},
		{`"back\\slash"`, `"back\\slash"`},
	}

	for _, tc := range tests {
		lx := New([]byte(tc.input), "")
		tok := lx.Next()
		if tok.Kind != TokenString {
			t.Errorf("input %s: kind = %v, want TokenString", tc.input, tok.Kind)
			continue
		}
		if tok.Literal != tc.want {
			t.Errorf("input %s: literal = %q, want %q", tc.input, tok.Literal, tc.want)
		}
	}
}

func TestLexerUnterminatedString(t *testing.T) {
	input := []byte("\"hello\nkey=val")
	lx := New(input, "")
	tok := lx.Next()
	// The lexer produces a String token even for unterminated strings;
	// the parser is responsible for error reporting.
	if tok.Kind != TokenString {
		t.Errorf("expected TokenString for unterminated string, got %v", tok.Kind)
	}
}

func TestLexerBooleansAndNull(t *testing.T) {
	lx := New([]byte("a = true\nb = false\nc = null"), "")
	tokens := lx.Lex()

	var relevant []Token
	for _, tok := range tokens {
		if tok.Kind != TokenWhitespace && tok.Kind != TokenNewline {
			relevant = append(relevant, tok)
		}
	}

	expected := []struct {
		kind    Kind
		literal string
	}{
		{TokenBareKey, "a"},
		{TokenEqual, "="},
		{TokenTrue, "true"},
		{TokenBareKey, "b"},
		{TokenEqual, "="},
		{TokenFalse, "false"},
		{TokenBareKey, "c"},
		{TokenEqual, "="},
		{TokenNull, "null"},
		{TokenEOF, ""},
	}

	if len(relevant) != len(expected) {
		t.Fatalf("count: got %d, want %d", len(relevant), len(expected))
	}
	for i, exp := range expected {
		if relevant[i].Kind != exp.kind {
			t.Errorf("token[%d]: kind = %v, want %v", i, relevant[i].Kind, exp.kind)
		}
		if relevant[i].Literal != exp.literal {
			t.Errorf("token[%d]: literal = %q, want %q", i, relevant[i].Literal, exp.literal)
		}
	}
}

func TestLexerFloats(t *testing.T) {
	tests := []struct {
		input string
		kind  Kind
		lit   string
	}{
		{"3.14", TokenFloat, "3.14"},
		{"-2.5", TokenFloat, "-2.5"},
		{"1e10", TokenFloat, "1e10"},
		{"1.5e-3", TokenFloat, "1.5e-3"},
		{"42", TokenInteger, "42"},
		{"-7", TokenInteger, "-7"},
		{"0", TokenInteger, "0"},
	}

	for _, tc := range tests {
		lx := New([]byte(tc.input), "")
		tok := lx.Next()
		if tok.Kind != tc.kind {
			t.Errorf("input %s: kind = %v, want %v", tc.input, tok.Kind, tc.kind)
			continue
		}
		if tok.Literal != tc.lit {
			t.Errorf("input %s: literal = %q, want %q", tc.input, tok.Literal, tc.lit)
		}
	}
}

func TestLexerInlineTable(t *testing.T) {
	lx := New([]byte(`tls = { cert = "/c", key = "/k" }`), "")
	tokens := lx.Lex()

	var relevant []Token
	for _, tok := range tokens {
		if tok.Kind != TokenWhitespace && tok.Kind != TokenNewline {
			relevant = append(relevant, tok)
		}
	}

	// Expect: tls = { cert = "/c" , key = "/k" } EOF
	found := map[Kind]bool{}
	for _, tok := range relevant {
		found[tok.Kind] = true
	}

	if !found[TokenLBrace] {
		t.Error("expected LBRACE token")
	}
	if !found[TokenRBrace] {
		t.Error("expected RBRACE token")
	}
	if !found[TokenComma] {
		t.Error("expected COMMA token")
	}
}

func TestLexerCarriageReturn(t *testing.T) {
	lx := New([]byte("a = 1\rb = 2\r\n"), "")
	tokens := lx.Lex()

	// Count newlines (should be 2: \r and \r\n).
	var newlines int
	for _, tok := range tokens {
		if tok.Kind == TokenNewline {
			newlines++
		}
	}
	if newlines != 2 {
		t.Errorf("expected 2 newlines, got %d", newlines)
	}
}

func TestLexerLineTracking(t *testing.T) {
	lx := New([]byte("a = 1\nb = 2\nc = 3"), "")
	tokens := lx.Lex()

	// 'b' should be on line 2.
	for _, tok := range tokens {
		if tok.Kind == TokenBareKey && tok.Literal == "b" {
			if tok.Line != 2 {
				t.Errorf("key 'b' line: got %d, want 2", tok.Line)
			}
		}
	}
}

func TestLexerEmpty(t *testing.T) {
	lx := New([]byte(""), "")
	tokens := lx.Lex()
	if len(tokens) != 1 || tokens[0].Kind != TokenEOF {
		t.Errorf("empty input: expected single EOF, got %v", tokens)
	}
}

func TestLexerPunctuation(t *testing.T) {
	lx := New([]byte("[ ] { } , : = . "), "")
	tokens := lx.Lex()

	expected := []Kind{
		TokenLBracket, TokenWhitespace,
		TokenRBracket, TokenWhitespace,
		TokenLBrace, TokenWhitespace,
		TokenRBrace, TokenWhitespace,
		TokenComma, TokenWhitespace,
		TokenColon, TokenWhitespace,
		TokenEqual, TokenWhitespace,
		TokenDot, TokenWhitespace,
		TokenEOF,
	}

	got := tokenKinds(tokens)
	if !kindsEqual(got, expected) {
		t.Errorf("punctuation tokens:\n  got  %v\n  want %v", got, expected)
	}
}

func TestLexerInvalidBytesProduceErrorTokens(t *testing.T) {
	tests := []struct {
		name  string
		input []byte
		want  string
	}{
		{name: "at sign", input: []byte("@"), want: "@"},
		{name: "nul", input: []byte{0}, want: "\x00"},
		{name: "utf8 bom", input: []byte{0xEF, 0xBB, 0xBF}, want: string([]byte{0xEF})},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokens := New(tc.input, "").Lex()
			if tokens[0].Kind != TokenError {
				t.Fatalf("first token kind = %v, want TokenError", tokens[0].Kind)
			}
			if tokens[0].Literal != tc.want {
				t.Errorf("error literal = %q, want %q", tokens[0].Literal, tc.want)
			}
			if tokens[len(tokens)-1].Kind != TokenEOF {
				t.Errorf("final token kind = %v, want TokenEOF", tokens[len(tokens)-1].Kind)
			}
		})
	}
}

func TestLexerHyphenBareKey(t *testing.T) {
	tokens := New([]byte("-flag = value"), "").Lex()
	if tokens[0].Kind != TokenBareKey || tokens[0].Literal != "-flag" {
		t.Fatalf("first token = %#v, want bare key -flag", tokens[0])
	}
}
