package cfx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParseSyntax(t *testing.T, source string, mode Mode) *SyntaxDocument {
	t.Helper()
	doc, err := ParseSyntaxBytes([]byte(source), Options{Mode: mode})
	if err != nil {
		t.Fatalf("ParseSyntaxBytes(%v): %v", mode, err)
	}
	return doc
}

func requireErrorCategory(t *testing.T, err error, want ErrorCategory) *Error {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error", want)
	}
	var structured *Error
	if !errors.As(err, &structured) {
		t.Fatalf("error type = %T, want *Error", err)
	}
	if structured.Category != want {
		t.Fatalf("error category = %q, want %q", structured.Category, want)
	}
	return structured
}

func TestParseConfValues(t *testing.T) {
	doc := mustParseSyntax(t, "host = localhost\nport = 8080\n[server]\nname = app # comment\n", ModeConf)
	values := doc.Values()
	if got, ok := values.Root.GetString("host"); !ok || got != "localhost" {
		t.Fatalf("host = (%q, %v)", got, ok)
	}
	if got, ok := values.Root.GetString("port"); !ok || got != "8080" {
		t.Fatalf("port = (%q, %v)", got, ok)
	}
	server, ok := values.Root.GetTable("server")
	if !ok {
		t.Fatal("server section is missing")
	}
	if got, ok := server.GetString("name"); !ok || got != "app" {
		t.Fatalf("server.name = (%q, %v)", got, ok)
	}
}

func TestParseIniValues(t *testing.T) {
	doc := mustParseSyntax(t, "; comment\nname = \"demo\" ; trailing\nnumber = 42\n[server]\nhost = localhost\n", ModeIni)
	values := doc.Values()
	if got, ok := values.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("name = (%q, %v)", got, ok)
	}
	if got, ok := values.Root.GetString("number"); !ok || got != "42" {
		t.Fatalf("number = (%q, %v)", got, ok)
	}
	server, ok := values.Root.GetTable("server")
	if !ok {
		t.Fatal("server section is missing")
	}
	if got, ok := server.GetString("host"); !ok || got != "localhost" {
		t.Fatalf("server.host = (%q, %v)", got, ok)
	}
}

func TestParseCfxTypedValues(t *testing.T) {
	doc := mustParseSyntax(t, `name = "demo"
count = -42
ratio = 1.5
enabled = true
nothing = null
items = [1, 2, 3,]
settings = { debug = true, level = "verbose" }
[server.tls]
cert = "/etc/cert.pem"
`, ModeCfx)
	values := doc.Values()
	if got, ok := values.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("name = (%q, %v)", got, ok)
	}
	if got, ok := values.Root.GetInt("count"); !ok || got != -42 {
		t.Fatalf("count = (%d, %v)", got, ok)
	}
	if got, ok := values.Root.GetFloat("ratio"); !ok || got != 1.5 {
		t.Fatalf("ratio = (%f, %v)", got, ok)
	}
	if got, ok := values.Root.GetBool("enabled"); !ok || !got {
		t.Fatalf("enabled = (%v, %v)", got, ok)
	}
	if _, ok := values.Root["nothing"].(Null); !ok {
		t.Fatalf("nothing has type %T, want Null", values.Root["nothing"])
	}
	items, ok := values.Root.GetArray("items")
	if !ok || len(items) != 3 {
		t.Fatalf("items = (%v, %v)", items, ok)
	}
	settings, ok := values.Root.GetTable("settings")
	if !ok || len(settings) != 2 {
		t.Fatalf("settings = (%v, %v)", settings, ok)
	}
	if got, ok := values.Root.Path("server.tls.cert"); !ok || got != (String{S: "/etc/cert.pem"}) {
		t.Fatalf("server.tls.cert = (%v, %v)", got, ok)
	}
}

func TestParseCfxAssertionsAndConflicts(t *testing.T) {
	doc := mustParseSyntax(t, "port: INT = 8080\n", ModeCfx)
	if got, ok := doc.Values().Assertion("port"); !ok || got != "int" {
		t.Fatalf("port assertion = (%q, %v)", got, ok)
	}

	_, err := ParseSyntaxBytes([]byte("key = 1\nkey = 2\n"), Options{Mode: ModeCfx})
	requireErrorCategory(t, err, ErrorCategoryDuplicateKey)
	_, err = ParseSyntaxBytes([]byte("root = 1\n[root.child]\nvalue = 2\n"), Options{Mode: ModeCfx})
	requireErrorCategory(t, err, ErrorCategoryScalarTableConflict)
}

func TestParseCfxArraySectionsAndIndexedAssertions(t *testing.T) {
	source := `[[products]]
name: STRING = "Hammer"
price = 10
[products.details]
sku = "HAM"
---
name = "Nail"
price = 5
[products.details]
sku = "NAIL"
`
	doc := mustParseSyntax(t, source, ModeCfx)
	products, ok := doc.Values().Root.GetArray("products")
	if !ok || len(products) != 2 {
		t.Fatalf("products = (%v, %v)", products, ok)
	}
	first, ok := products[0].(TableValue)
	if !ok {
		t.Fatalf("products[0] = %T", products[0])
	}
	if got, ok := first.T.Path("details.sku"); !ok || got != (String{S: "HAM"}) {
		t.Fatalf("products[0].details.sku = (%v, %v)", got, ok)
	}
	if got, ok := doc.Values().Assertion("products[0].name"); !ok || got != "string" {
		t.Fatalf("indexed assertion = (%q, %v)", got, ok)
	}
	if got, ok := doc.Value("products[1].name"); !ok || got != (String{S: "Nail"}) {
		t.Fatalf("indexed lookup = (%v, %v)", got, ok)
	}
	if _, err := doc.Lookup("products[1].name"); err != nil {
		t.Fatalf("indexed SyntaxDocument lookup: %v", err)
	}
}

func TestParseCfxArrayScopeAndOpaqueInlineArrays(t *testing.T) {
	if _, err := ParseSyntaxBytes([]byte("[[products]]\nname = \"Hammer\"\n[other]\n---\n"), Options{Mode: ModeCfx}); err == nil {
		t.Fatal("separator after a position-moving header was accepted")
	} else {
		requireErrorCategory(t, err, ErrorCategoryUnexpectedToken)
	}
	_, err := ParseSyntaxBytes([]byte("products = [{ name = \"Hammer\" }]\n[products.details]\nsku = \"HAM\"\n"), Options{Mode: ModeCfx})
	requireErrorCategory(t, err, ErrorCategoryScalarTableConflict)
}

func TestParseCfxArraySectionLimitAccounting(t *testing.T) {
	_, err := ParseSyntaxBytes([]byte("[[products]]\nname = \"Hammer\"\n---\n"), Options{
		Mode:             ModeCfx,
		MaxArrayElements: 1,
	})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "array elements") {
		t.Fatalf("limit message = %q", structured.Message)
	}
}

func TestParseCfxOpenArrayPathDescentTargetsLastEntry(t *testing.T) {
	// Rooted section headers resolve through the open array to the last entry.
	// In-entry dotted assignments are relative to that entry's table.
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n[products.details]\nsku = \"N1\"\nmeta.color = \"red\"\n", ModeCfx)
	if got, ok := doc.Value("products[1].details.sku"); !ok || got != (String{S: "N1"}) {
		t.Fatalf("rooted header through open array = (%v, %v)", got, ok)
	}
	if got, ok := doc.Value("products[1].details.meta.color"); !ok || got != (String{S: "red"}) {
		t.Fatalf("relative dotted assignment in last entry = (%v, %v)", got, ok)
	}
	if _, ok := doc.Value("products[0].details"); ok {
		t.Fatal("open-array path descent must target only the last entry")
	}
}

func TestParseCfxNestedArraySectionThroughParentEntry(t *testing.T) {
	source := "[[groups]]\nname = \"First\"\n[[groups.items]]\nid = 1\n---\nid = 2\n[[groups]]\nname = \"Second\"\n"
	doc := mustParseSyntax(t, source, ModeCfx)
	if got, ok := doc.Value("groups[0].items[1].id"); !ok || got != (Int{I: 2}) {
		t.Fatalf("nested array entry = (%v, %v)", got, ok)
	}
	if got, ok := doc.Value("groups[1].name"); !ok || got != (String{S: "Second"}) {
		t.Fatalf("second parent entry = (%v, %v)", got, ok)
	}
	if node, err := doc.Lookup("groups[0].items[0]"); err != nil || node.Kind != SyntaxNodeArraySection {
		t.Fatalf("nested array section lookup = %#v, err=%v", node, err)
	}
}

func TestParsePublicPathIndexedForms(t *testing.T) {
	parts, ok := parsePublicPath("products[0].name")
	if !ok || len(parts) != 3 || parts[0] != "products" || parts[1] != "\x000" || parts[2] != "name" {
		t.Fatalf("parsePublicPath(products[0].name) = %q ok=%v", parts, ok)
	}
	if got := displayPath(parts); got != "products[0].name" {
		t.Fatalf("displayPath = %q", got)
	}
	for _, path := range []string{"[0]", "products[", "products[01]", "products[0]name", ".a", "a.", "a..b"} {
		if _, ok := parsePublicPath(path); ok {
			t.Fatalf("parsePublicPath(%q) accepted a malformed path", path)
		}
	}
}

func TestSemanticEntryPointsIgnoreRetainedCommentLimit(t *testing.T) {
	const source = "# some comment\nport = 8080\n"
	opts := Options{Mode: ModeCfx, MaxRetainedCommentBytes: 1}
	filename := filepath.Join(t.TempDir(), "settings.cfx")
	if err := os.WriteFile(filename, []byte(source), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := ParseSyntaxBytes([]byte(source), opts)
	requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	_, err = ParseSyntaxReader(strings.NewReader(source), opts)
	requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	_, err = ParseSyntaxFile(filename, opts)
	requireErrorCategory(t, err, ErrorCategoryResourceLimit)

	config, err := ParseBytes([]byte(source), opts)
	if err != nil {
		t.Fatal(err)
	}
	readerConfig, err := ParseReader(strings.NewReader(source), opts)
	if err != nil {
		t.Fatal(err)
	}
	fileConfig, err := ParseFile(filename, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !ConfigEqual(config, readerConfig) || !ConfigEqual(config, fileConfig) {
		t.Fatal("byte, reader, and file parsing returned different configuration values")
	}

	var memory, file map[string]int
	if err := Unmarshal([]byte(source), &memory, opts); err != nil {
		t.Fatal(err)
	}
	if err := UnmarshalFile(filename, &file, opts); err != nil {
		t.Fatal(err)
	}
	if memory["port"] != 8080 || file["port"] != 8080 {
		t.Fatalf("decoded port from memory = %d, from file = %d", memory["port"], file["port"])
	}
}

func TestUnmarshalAcceptsDefinedStringMapKeys(t *testing.T) {
	type settingName string
	var got map[settingName]int
	if err := Unmarshal([]byte("port = 8080\n"), &got, Options{Mode: ModeCfx}); err != nil {
		t.Fatal(err)
	}
	if got["port"] != 8080 {
		t.Fatalf("decoded port = %d, want 8080", got["port"])
	}
}

func TestParseDuplicateInlineKeyReportsFirstPosition(t *testing.T) {
	source := []byte("root = { key = 1, key = 2 }\n")
	_, err := ParseSyntaxBytes(source, Options{Mode: ModeCfx})
	structured := requireErrorCategory(t, err, ErrorCategoryDuplicateKey)
	first := bytes.Index(source, []byte("key"))
	second := bytes.LastIndex(source, []byte("key"))
	if structured.Offset != second || structured.FirstPosition == nil || structured.FirstPosition.Offset != first {
		t.Fatalf("duplicate positions = %#v, want second=%d first=%d", structured, second, first)
	}
}

func TestParseSemanticWrapper(t *testing.T) {
	semantic, err := ParseReader(bytes.NewBufferString("name = \"demo\"\n"), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := semantic.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("semantic name = (%q, %v)", got, ok)
	}
}

func TestParseRejectsNonConcreteMemoryModes(t *testing.T) {
	for _, mode := range []Mode{ModeAuto, Mode(99)} {
		_, err := ParseSyntaxBytes([]byte("key = value\n"), Options{Mode: mode})
		requireErrorCategory(t, err, ErrorCategoryInvalidMode)
	}
	if _, err := ParseReader(bytes.NewBufferString("key = value\n"), Options{Mode: ModeAuto}); err == nil {
		t.Fatal("ParseReader accepted ModeAuto without a filename")
	}
	var target map[string]any
	if err := Unmarshal([]byte("key = value\n"), &target, Options{Mode: ModeAuto}); err == nil {
		t.Fatal("Unmarshal accepted ModeAuto without a filename")
	}
}

func TestUnmarshalCfx(t *testing.T) {
	type Config struct {
		Name    string `cfx:"name"`
		Port    int    `cfx:"port"`
		Enabled bool   `cfx:"enabled"`
		Items   []int  `cfx:"items"`
	}
	var config Config
	err := Unmarshal([]byte("name = \"demo\"\nport = 8080\nenabled = true\nitems = [1, 2]\n"), &config, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if config.Name != "demo" || config.Port != 8080 || !config.Enabled || len(config.Items) != 2 || config.Items[1] != 2 {
		t.Fatalf("decoded config = %#v", config)
	}
}

func TestParseAndUnmarshalFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.cfx")
	source := []byte("name = \"demo\"\nport = 8080\n")
	if err := os.WriteFile(path, source, 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(path, Options{Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := doc.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("ParseFile name = (%q, %v)", got, ok)
	}
	type Config struct {
		Name string `cfx:"name"`
		Port int    `cfx:"port"`
	}
	var config Config
	if err := UnmarshalFile(path, &config, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	if config.Name != "demo" || config.Port != 8080 {
		t.Fatalf("UnmarshalFile config = %#v", config)
	}
	if _, err := ParseFile(filepath.Join(dir, "missing.cfx"), Options{Mode: ModeAuto}); err == nil {
		t.Fatal("ParseFile accepted a missing file")
	}
	if _, err := ParseFile(filepath.Join(dir, "app.txt"), Options{Mode: ModeAuto}); err == nil {
		t.Fatal("ParseFile accepted an unknown extension")
	}
}

func TestParseReaderErrorPreservesCause(t *testing.T) {
	want := errors.New("reader failed")
	_, err := ParseSyntaxReader(errorReader{err: want}, Options{Mode: ModeCfx})
	if !errors.Is(err, want) {
		t.Fatalf("ParseSyntaxReader error = %v, does not wrap %v", err, want)
	}
}

func TestParseInlineTableEntryLimit(t *testing.T) {
	// The inline table value itself is one total-value; each member is one
	// table-entry charged before insertion. With MaxTableEntries=1 the second
	// member must fail without accepting the document.
	_, err := ParseSyntaxBytes([]byte("t = { a = 1, b = 2 }\n"), Options{
		Mode:            ModeCfx,
		MaxTableEntries: 1,
	})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "table entries") {
		t.Fatalf("limit message = %q, want table entries", structured.Message)
	}

	// Exactly one inline member fits when the top-level assignment is the only
	// other entry: root key "t" plus inline "a" would be two entries, so a
	// single-entry budget rejects the root install after a successful inline.
	_, err = ParseSyntaxBytes([]byte("t = { a = 1 }\n"), Options{
		Mode:            ModeCfx,
		MaxTableEntries: 1,
	})
	structured = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "table entries") {
		t.Fatalf("limit message = %q, want table entries", structured.Message)
	}

	doc, err := ParseSyntaxBytes([]byte("t = { a = 1 }\n"), Options{
		Mode:            ModeCfx,
		MaxTableEntries: 2,
	})
	if err != nil {
		t.Fatalf("ParseSyntaxBytes within table-entry budget: %v", err)
	}
	table, ok := doc.Values().Root.GetTable("t")
	if !ok || len(table) != 1 {
		t.Fatalf("inline table = (%v, %v)", table, ok)
	}
}

func TestParseResourceLimitPrecedenceStringTotalTableBeforeArray(t *testing.T) {
	// Shared order: string-bytes, total-values, table-entries, then array-elements.
	// Options treats 0 as "use default", so tests use positive ceilings. Each
	// case makes the next array element violate an earlier dimension and the
	// per-array budget; the earlier dimension must win.
	cases := []struct {
		name    string
		source  string
		opts    Options
		wantMsg string
	}{
		{
			name:   "string-bytes before array-elements",
			source: "a = [\"x\", \"yy\"]\n",
			opts: Options{
				Mode:             ModeCfx,
				MaxArrayElements: 1,
				MaxStringBytes:   1,
			},
			wantMsg: "string bytes",
		},
		{
			name:   "total-values before array-elements",
			source: "a = [1, 2]\n",
			opts: Options{
				Mode:             ModeCfx,
				MaxArrayElements: 1,
				MaxTotalValues:   2,
			},
			wantMsg: "total values",
		},
		{
			name:   "table-entries before array-elements",
			source: "a = [1, { k = 1, m = 2 }]\n",
			opts: Options{
				Mode:             ModeCfx,
				MaxArrayElements: 1,
				MaxTableEntries:  1,
			},
			wantMsg: "table entries",
		},
		{
			name:   "array-elements when earlier dimensions allow",
			source: "a = [1, 2]\n",
			opts: Options{
				Mode:             ModeCfx,
				MaxArrayElements: 1,
			},
			wantMsg: "array elements",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSyntaxBytes([]byte(tc.source), tc.opts)
			structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
			if !strings.Contains(structured.Message, tc.wantMsg) {
				t.Fatalf("limit message = %q, want substring %q", structured.Message, tc.wantMsg)
			}
		})
	}
}

func TestParseEmptyAssignmentPathUsesInvalidKey(t *testing.T) {
	// Defensive parser paths for an impossible empty semantic path must not
	// borrow the edit-API category invalid-edit-operation.
	limits, err := normalizeOptions(Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	doc := &SyntaxDocument{
		source:   []byte("key = 1\n"),
		mode:     ModeCfx,
		limits:   limits,
		semantic: &Config{Root: make(Table), Assertions: make(map[string]string)},
	}
	requireErrorCategory(t, doc.installLineSemantic(nil, String{S: "x"}), ErrorCategoryInvalidKey)

	p := &cfxParser{d: doc}
	requireErrorCategory(t, p.installAssignment(nil, nil, String{S: "x"}, nil, 0), ErrorCategoryInvalidKey)
}

func TestParseConfIniAccountBeforeInsert(t *testing.T) {
	_, err := ParseSyntaxBytes([]byte("a = 1\nb = 2\n"), Options{
		Mode:           ModeConf,
		MaxTotalValues: 1,
	})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "total values") {
		t.Fatalf("CONF limit message = %q, want total values", structured.Message)
	}

	_, err = ParseSyntaxBytes([]byte("a = 1\nb = 2\n"), Options{
		Mode:            ModeIni,
		MaxTableEntries: 1,
	})
	structured = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !strings.Contains(structured.Message, "table entries") {
		t.Fatalf("INI limit message = %q, want table entries", structured.Message)
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

var _ io.Reader = errorReader{}
