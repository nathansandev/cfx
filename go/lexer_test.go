package cfx

import (
	"errors"
	"testing"
)

func nonTriviaTokens(tokens []CSTToken) []CSTToken {
	result := make([]CSTToken, 0, len(tokens))
	for _, token := range tokens {
		switch token.Kind {
		case CSTTokenWhitespace, CSTTokenNewline, CSTTokenComment:
			continue
		default:
			result = append(result, token)
		}
	}
	return result
}

func tokenKinds(tokens []CSTToken) []CSTTokenKind {
	result := make([]CSTTokenKind, len(tokens))
	for i, token := range tokens {
		result[i] = token.Kind
	}
	return result
}

func TestLexCFXScalarsAndPunctuation(t *testing.T) {
	source := []byte("name = \"hello\"\nitems = [1, 2, true, null]\n")
	tokens := nonTriviaTokens(lexCFX(source, "test.cfx"))

	wantKinds := []CSTTokenKind{
		CSTTokenBareKey,
		CSTTokenPunctuation,
		CSTTokenString,
		CSTTokenBareKey,
		CSTTokenPunctuation,
		CSTTokenPunctuation,
		CSTTokenInteger,
		CSTTokenPunctuation,
		CSTTokenInteger,
		CSTTokenPunctuation,
		CSTTokenBoolean,
		CSTTokenPunctuation,
		CSTTokenNull,
		CSTTokenPunctuation,
		CSTTokenEOF,
	}
	if got := tokenKinds(tokens); !cstTokenKindsEqual(got, wantKinds) {
		t.Fatalf("token kinds = %v, want %v", got, wantKinds)
	}

	if tokens[0].Text != "name" || tokens[2].Text != `"hello"` {
		t.Fatalf("scalar token text = %q and %q", tokens[0].Text, tokens[2].Text)
	}
	if tokens[len(tokens)-1].Start != len(source) || tokens[len(tokens)-1].End != len(source) {
		t.Fatalf("EOF range = %d:%d, want %d:%d", tokens[len(tokens)-1].Start, tokens[len(tokens)-1].End, len(source), len(source))
	}
}

func TestLexLineSyntaxModeSpecificComments(t *testing.T) {
	conf := lexLineSyntax([]byte("name = value # conf\r\n"), ModeConf, "test.conf")
	ini := lexLineSyntax([]byte("name = value ; ini\r\n"), ModeIni, "test.ini")

	if len(nonTriviaTokens(conf)) != 4 || nonTriviaTokens(conf)[2].Text != "value" {
		t.Fatalf("CONF tokens = %#v", conf)
	}
	if len(nonTriviaTokens(ini)) != 4 || nonTriviaTokens(ini)[2].Text != "value" {
		t.Fatalf("INI tokens = %#v", ini)
	}

	var confComment, iniComment CSTToken
	for _, token := range conf {
		if token.Kind == CSTTokenComment {
			confComment = token
		}
	}
	for _, token := range ini {
		if token.Kind == CSTTokenComment {
			iniComment = token
		}
	}
	if confComment.Text != "# conf" || iniComment.Text != "; ini" {
		t.Fatalf("mode-specific comments = %q, %q", confComment.Text, iniComment.Text)
	}
}

func TestLexCFXCommentsAndNumbers(t *testing.T) {
	source := []byte("# line\n// line\n/* block */a = -42\nb = 1.5e-3\nc = -flag\n")
	tokens := lexCFX(source, "test.cfx")
	var comments int
	for _, token := range tokens {
		if token.Kind == CSTTokenComment {
			comments++
		}
	}
	if comments != 3 {
		t.Fatalf("comment count = %d, want 3", comments)
	}

	var numeric, float, bareKey CSTToken
	for _, token := range tokens {
		switch token.Text {
		case "-42":
			numeric = token
		case "1.5e-3":
			float = token
		case "-flag":
			bareKey = token
		}
	}
	if numeric.Kind != CSTTokenInteger || float.Kind != CSTTokenFloat || bareKey.Kind != CSTTokenBareKey {
		t.Fatalf("numeric kinds = %v, %v, %v", numeric.Kind, float.Kind, bareKey.Kind)
	}
}

func TestLexCFXArraySeparatorUsesExactBareScan(t *testing.T) {
	tokens := nonTriviaTokens(lexCFX([]byte("---\n---- = 1\n---abc = 2\n"), "test.cfx"))
	if tokens[0].Kind != CSTTokenPunctuation || tokens[0].Text != "---" {
		t.Fatalf("separator token = %#v", tokens[0])
	}
	for _, token := range tokens {
		if token.Text == "----" || token.Text == "---abc" {
			if token.Kind != CSTTokenBareKey {
				t.Fatalf("hyphen key token %q = %s", token.Text, token.Kind)
			}
		}
	}
	conf := nonTriviaTokens(lexLineSyntax([]byte("--- = value\n"), ModeConf, "test.conf"))
	ini := nonTriviaTokens(lexLineSyntax([]byte("--- = value\n"), ModeIni, "test.ini"))
	if len(conf) == 0 || len(ini) == 0 || conf[0].Kind != CSTTokenPunctuation || ini[0].Kind != CSTTokenPunctuation {
		t.Fatalf("line-language hyphen punctuation changed: CONF=%#v INI=%#v", conf, ini)
	}
}

func TestLexPositionsAndBOM(t *testing.T) {
	source := append([]byte{0xef, 0xbb, 0xbf}, []byte("é = 1\r\nb = 2")...)
	tokens := lexCFX(source, "test.cfx")
	if tokens[0].Kind != CSTTokenBOM || tokens[0].Start != 0 || tokens[0].End != 3 {
		t.Fatalf("BOM token = %#v", tokens[0])
	}
	var first, second CSTToken
	for _, token := range tokens {
		if token.Text == "é" {
			first = token
		}
		if token.Text == "b" {
			second = token
		}
	}
	if first.Line != 1 || first.Column != 1 || second.Line != 2 || second.Column != 1 {
		t.Fatalf("key positions = %d:%d and %d:%d", first.Line, first.Column, second.Line, second.Column)
	}
	if got := makePosition([]byte("é\nx"), 3); got != (Position{Offset: 3, Line: 2, Column: 1}) {
		t.Fatalf("makePosition = %#v", got)
	}
}

func TestLexInvalidBytesBecomeErrorTokens(t *testing.T) {
	for _, input := range [][]byte{{'@'}, {0}} {
		tokens := lexCFX(input, "test.cfx")
		if len(tokens) != 2 || tokens[0].Kind != CSTTokenError || tokens[0].Text != string(input) || tokens[1].Kind != CSTTokenEOF {
			t.Fatalf("input %v tokens = %#v", input, tokens)
		}
	}
}

func TestLexValidationHelpers(t *testing.T) {
	if err := validateUTF8([]byte{'a', 0xff}, "test.cfx"); err == nil {
		t.Fatal("expected invalid UTF-8 error")
	} else {
		var structured *Error
		if !errors.As(err, &structured) || structured.Category != ErrorCategoryInvalidUTF8 || structured.Offset != 1 {
			t.Fatalf("invalid UTF-8 error = %#v", err)
		}
	}
	if err := validateLineEndings([]byte("a\rb"), "test.cfx"); err == nil {
		t.Fatal("expected bare carriage-return error")
	} else {
		var structured *Error
		if !errors.As(err, &structured) || structured.Category != ErrorCategoryUnexpectedToken || structured.Offset != 1 {
			t.Fatalf("line-ending error = %#v", err)
		}
	}
}

func cstTokenKindsEqual(a, b []CSTTokenKind) bool {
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
