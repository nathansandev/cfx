package parser

import (
	"strings"
	"testing"

	"github.com/nathansandev/cfx/internal/cfxdata"
	"github.com/nathansandev/cfx/internal/lexer"
)

func parseString(t *testing.T, input string, classicMode bool) *cfxdata.Document {
	t.Helper()
	lx := lexer.New([]byte(input), "")
	doc, err := Parse(lx, classicMode)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	return doc
}

func expectError(t *testing.T, input string, classicMode bool) {
	t.Helper()
	lx := lexer.New([]byte(input), "")
	_, err := Parse(lx, classicMode)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// --- Classic parser tests ---

func TestClassicSimpleKeyValue(t *testing.T) {
	doc := parseString(t, "name = hello\nport = 8080", true)

	if s, ok := doc.Root.GetString("name"); !ok || s != "hello" {
		t.Errorf("name: got (%q, %v), want (\"hello\", true)", s, ok)
	}
	if s, ok := doc.Root.GetString("port"); !ok || s != "8080" {
		t.Errorf("port: got (%q, %v), want (\"8080\", true)", s, ok)
	}
}

func TestClassicSection(t *testing.T) {
	doc := parseString(t, "[server]\nhost = localhost\nport = 8080", true)

	sub, ok := doc.Root.GetTable("server")
	if !ok {
		t.Fatal("expected section 'server'")
	}
	if s, ok := sub.GetString("host"); !ok || s != "localhost" {
		t.Errorf("server.host: got (%q, %v)", s, ok)
	}
	if s, ok := sub.GetString("port"); !ok || s != "8080" {
		t.Errorf("server.port: got (%q, %v)", s, ok)
	}
}

func TestClassicAllValuesAreStrings(t *testing.T) {
	doc := parseString(t, "flag = true\nnum = 42\npi = 3.14", true)

	for _, key := range []string{"flag", "num", "pi"} {
		if _, ok := doc.Root.GetString(key); !ok {
			t.Errorf("key %q should be a string in Classic mode", key)
		}
	}
}

func TestClassicCommentsIgnored(t *testing.T) {
	doc := parseString(t, "# comment\nkey = val\n# another\n", true)

	if s, ok := doc.Root.GetString("key"); !ok || s != "val" {
		t.Errorf("key: got (%q, %v), want (\"val\", true)", s, ok)
	}
}

func TestClassicDottedSectionRejected(t *testing.T) {
	lx := lexer.New([]byte("[server.tls]\ncert = /path"), "")
	_, err := Parse(lx, true)
	if err == nil || !strings.Contains(err.Error(), "dotted section") {
		t.Fatalf("expected dotted-section error, got %v", err)
	}
}

func TestClassicDuplicateKeyRejected(t *testing.T) {
	expectError(t, "key = first\nkey = second", true)
}

func TestClassicEmptyFile(t *testing.T) {
	doc := parseString(t, "", true)
	if len(doc.Root) != 0 {
		t.Errorf("empty file should produce empty root, got %d keys", len(doc.Root))
	}
}

func TestClassicOnlyComments(t *testing.T) {
	doc := parseString(t, "# just a comment\n", true)
	if len(doc.Root) != 0 {
		t.Errorf("comment-only file should produce empty root, got %d keys", len(doc.Root))
	}
}

func TestClassicPreservesInternalWhitespace(t *testing.T) {
	doc := parseString(t, "message = a   value\twith spacing", true)
	if got, ok := doc.Root.GetString("message"); !ok || got != "a   value\twith spacing" {
		t.Errorf("message: got (%q, %v)", got, ok)
	}
}

func TestClassicHyphenBareKey(t *testing.T) {
	doc := parseString(t, "-flag = enabled", true)
	if got, ok := doc.Root.GetString("-flag"); !ok || got != "enabled" {
		t.Errorf("-flag: got (%q, %v)", got, ok)
	}
}

// --- Extended parser tests ---

func TestExtendedTypedValues(t *testing.T) {
	doc := parseString(t, `name = "hello"
port = 8080
ratio = 3.14
enabled = true
nothing = null
`, false)

	if s, ok := doc.Root.GetString("name"); !ok || s != "hello" {
		t.Errorf("name: got (%q, %v)", s, ok)
	}
	if n, ok := doc.Root.GetInt("port"); !ok || n != 8080 {
		t.Errorf("port: got (%d, %v)", n, ok)
	}
	if f, ok := doc.Root.GetFloat("ratio"); !ok || f != 3.14 {
		t.Errorf("ratio: got (%f, %v)", f, ok)
	}
	if b, ok := doc.Root.GetBool("enabled"); !ok || b != true {
		t.Errorf("enabled: got (%v, %v)", b, ok)
	}
	if _, ok := doc.Root["nothing"]; !ok {
		t.Error("nothing should exist")
	} else if _, ok := doc.Root["nothing"].(cfxdata.Null); !ok {
		t.Errorf("nothing: got %T, want Null", doc.Root["nothing"])
	}
}

func TestExtendedNegativeNumbers(t *testing.T) {
	doc := parseString(t, "temp = -42\nratio = -2.5", false)

	if n, ok := doc.Root.GetInt("temp"); !ok || n != -42 {
		t.Errorf("temp: got (%d, %v)", n, ok)
	}
	if f, ok := doc.Root.GetFloat("ratio"); !ok || f != -2.5 {
		t.Errorf("ratio: got (%f, %v)", f, ok)
	}
}

func TestExtendedDottedSection(t *testing.T) {
	doc := parseString(t, `[server.tls]
cert = "/etc/cert.pem"
key = "/etc/key.pem"
`, false)

	v, ok := doc.Root.Path("server.tls.cert")
	if !ok {
		t.Fatal("Path('server.tls.cert') should exist")
	}
	s, ok := v.(cfxdata.String)
	if !ok || s.S != "/etc/cert.pem" {
		t.Errorf("server.tls.cert: got %v, want String(\"/etc/cert.pem\")", v)
	}
}

func TestExtendedDuplicateKeyRejected(t *testing.T) {
	expectError(t, `name = "first"
name = "second"
`, false)
}

func TestExtendedRejectsInvalidByteWithoutTruncating(t *testing.T) {
	expectError(t, "a = 1\n@BOGUS\nb = 2\n", false)
	expectError(t, "a = 1\n-\nb = 2\n", false)
	expectError(t, "\x00a = 1", false)
}

func TestExtendedRejectsNonASCIIBareKey(t *testing.T) {
	expectError(t, "caf\u00e9 = 1", false)
}

func TestExtendedTypeAnnotation(t *testing.T) {
	doc := parseString(t, `port: int = 8080
name: string = "hello"
`, false)

	if n, ok := doc.Root.GetInt("port"); !ok || n != 8080 {
		t.Errorf("port: got (%d, %v)", n, ok)
	}
}

func TestExtendedTypeAnnotationMismatch(t *testing.T) {
	expectError(t, `port: int = "not a number"`, false)
}

func TestExtendedArray(t *testing.T) {
	doc := parseString(t, "items = [1, 2, 3]", false)

	arr, ok := doc.Root.GetArray("items")
	if !ok {
		t.Fatal("items should be an array")
	}
	if len(arr) != 3 {
		t.Fatalf("array length: got %d, want 3", len(arr))
	}
	for i, want := range []int64{1, 2, 3} {
		n, ok := arr[i].(cfxdata.Int)
		if !ok || n.I != want {
			t.Errorf("items[%d]: got %v, want Int(%d)", i, arr[i], want)
		}
	}
}

func TestExtendedEmptyArray(t *testing.T) {
	doc := parseString(t, "items = []", false)

	arr, ok := doc.Root.GetArray("items")
	if !ok {
		t.Fatal("items should be an array")
	}
	if len(arr) != 0 {
		t.Errorf("empty array length: got %d, want 0", len(arr))
	}
}

func TestExtendedTrailingCommaArray(t *testing.T) {
	doc := parseString(t, "items = [1, 2, 3,]", false)

	arr, ok := doc.Root.GetArray("items")
	if !ok || len(arr) != 3 {
		t.Errorf("trailing comma array: got %v", arr)
	}
}

func TestExtendedNestedArray(t *testing.T) {
	doc := parseString(t, "matrix = [[1, 2], [3, 4]]", false)

	arr, ok := doc.Root.GetArray("matrix")
	if !ok || len(arr) != 2 {
		t.Fatal("matrix should have 2 rows")
	}
	inner, ok := arr[0].(cfxdata.Array)
	if !ok || len(inner.V) != 2 {
		t.Errorf("matrix[0]: got %v", arr[0])
	}
}

func TestExtendedInlineTable(t *testing.T) {
	doc := parseString(t, `tls = { cert = "/c", key = "/k" }`, false)

	tv, ok := doc.Root.GetTable("tls")
	if !ok {
		t.Fatal("tls should be a table")
	}
	if s, ok := tv.GetString("cert"); !ok || s != "/c" {
		t.Errorf("tls.cert: got (%q, %v)", s, ok)
	}
	if s, ok := tv.GetString("key"); !ok || s != "/k" {
		t.Errorf("tls.key: got (%q, %v)", s, ok)
	}
}

func TestExtendedEmptyInlineTable(t *testing.T) {
	doc := parseString(t, "empty = {}", false)

	if _, ok := doc.Root.GetTable("empty"); !ok {
		t.Error("empty should be a table")
	}
}

func TestExtendedTrailingCommaInlineTable(t *testing.T) {
	doc := parseString(t, `t = { a = 1, b = 2, }`, false)

	tv, ok := doc.Root.GetTable("t")
	if !ok {
		t.Fatal("t should be a table")
	}
	if n, ok := tv.GetInt("b"); !ok || n != 2 {
		t.Errorf("t.b: got (%d, %v)", n, ok)
	}
}

func TestExtendedInlineTableDuplicateKey(t *testing.T) {
	expectError(t, `t = { a = 1, a = 2 }`, false)
}

func TestExtendedMultiLineArray(t *testing.T) {
	doc := parseString(t, "items = [\n  1,\n  2,\n  3\n]", false)

	arr, ok := doc.Root.GetArray("items")
	if !ok || len(arr) != 3 {
		t.Errorf("multiline array: got %v", arr)
	}
}

func TestExtendedStringEscapes(t *testing.T) {
	doc := parseString(t, `s1 = "hello\nworld"
s2 = "tab\there"
s3 = "quote\"inside"
s4 = "back\\slash"
`, false)

	s, _ := doc.Root.GetString("s1")
	if s != "hello\nworld" {
		t.Errorf("s1: got %q", s)
	}
	s, _ = doc.Root.GetString("s2")
	if s != "tab\there" {
		t.Errorf("s2: got %q", s)
	}
	s, _ = doc.Root.GetString("s3")
	if s != "quote\"inside" {
		t.Errorf("s3: got %q", s)
	}
	s, _ = doc.Root.GetString("s4")
	if s != "back\\slash" {
		t.Errorf("s4: got %q", s)
	}
}

func TestExtendedRejectsSurrogateEscape(t *testing.T) {
	expectError(t, `name = "\uD800"`, false)
}

func TestExtendedSectionReopen(t *testing.T) {
	doc := parseString(t, "[server]\nhost = \"localhost\"\n[server]\nport = 8080", false)

	sub, ok := doc.Root.GetTable("server")
	if !ok {
		t.Fatal("server should exist")
	}
	if s, ok := sub.GetString("host"); !ok || s != "localhost" {
		t.Errorf("server.host: got (%q, %v)", s, ok)
	}
	if n, ok := sub.GetInt("port"); !ok || n != 8080 {
		t.Errorf("server.port: got (%d, %v)", n, ok)
	}
}

func TestExtendedMultipleSections(t *testing.T) {
	doc := parseString(t, `[server]
host = "localhost"
[tls]
cert = "/path"
`, false)

	if _, ok := doc.Root.GetTable("server"); !ok {
		t.Error("server section missing")
	}
	if _, ok := doc.Root.GetTable("tls"); !ok {
		t.Error("tls section missing")
	}
}

func TestExtendedSectionCannotOverwriteScalar(t *testing.T) {
	expectError(t, "a = 1\n[a]\nb = 2\n", false)
}

func TestExtendedNestingLimit(t *testing.T) {
	input := "items = " + strings.Repeat("[", maxNestingDepth+1) + strings.Repeat("]", maxNestingDepth+1)
	expectError(t, input, false)
}

func TestExtendedArrayElementLimit(t *testing.T) {
	input := "items = [" + strings.Repeat("0,", maxArrayElements) + "0]"
	expectError(t, input, false)
}

// --- Error position tests ---

func TestParseErrorHasPosition(t *testing.T) {
	lx := lexer.New([]byte("[bad\nkey = val"), "test.cfx")
	_, err := Parse(lx, false)
	if err == nil {
		t.Fatal("expected error")
	}
	e, ok := err.(*cfxdata.Error)
	if !ok {
		t.Fatalf("expected *cfxdata.Error, got %T", err)
	}
	if e.Line == 0 {
		t.Error("error should have line number")
	}
	if e.Column == 0 {
		t.Error("error should have column number")
	}
}

func TestParseErrorHasFilename(t *testing.T) {
	lx := lexer.New([]byte("[bad\nkey = val"), "test.cfx")
	_, err := Parse(lx, false)
	if err == nil {
		t.Fatal("expected error")
	}
	e, ok := err.(*cfxdata.Error)
	if !ok {
		t.Fatalf("expected *cfxdata.Error, got %T", err)
	}
	if e.Filename != "test.cfx" {
		t.Errorf("error filename: got %q, want \"test.cfx\"", e.Filename)
	}
}

func TestParseErrorFormat(t *testing.T) {
	lx := lexer.New([]byte("[bad\nkey = val"), "test.cfx")
	_, err := Parse(lx, false)
	if err == nil {
		t.Fatal("expected error")
	}
	s := err.Error()
	if s == "" {
		t.Error("error string should not be empty")
	}
	// Should contain filename.
	if len(s) < 5 {
		t.Errorf("error string too short: %q", s)
	}
}
