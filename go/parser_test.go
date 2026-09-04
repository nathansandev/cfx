package cfx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func mustParseCST(t *testing.T, source string, mode Mode) *CST {
	t.Helper()
	doc, err := ParseCST([]byte(source), Options{Mode: mode})
	if err != nil {
		t.Fatalf("ParseCST(%v): %v", mode, err)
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
	doc := mustParseCST(t, "host = localhost\nport = 8080\n[server]\nname = app # comment\n", ModeConf)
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
	doc := mustParseCST(t, "; comment\nname = \"demo\" ; trailing\nnumber = 42\n[server]\nhost = localhost\n", ModeIni)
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
	doc := mustParseCST(t, `name = "demo"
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
	doc := mustParseCST(t, "port: INT = 8080\n", ModeCfx)
	if got, ok := doc.Values().Assertion("port"); !ok || got != "int" {
		t.Fatalf("port assertion = (%q, %v)", got, ok)
	}

	_, err := ParseCST([]byte("key = 1\nkey = 2\n"), Options{Mode: ModeCfx})
	requireErrorCategory(t, err, ErrorCategoryDuplicateKey)
	_, err = ParseCST([]byte("root = 1\n[root.child]\nvalue = 2\n"), Options{Mode: ModeCfx})
	requireErrorCategory(t, err, ErrorCategoryScalarTableConflict)
}

func TestParseDuplicateInlineKeyReportsFirstPosition(t *testing.T) {
	source := []byte("root = { key = 1, key = 2 }\n")
	_, err := ParseCST(source, Options{Mode: ModeCfx})
	structured := requireErrorCategory(t, err, ErrorCategoryDuplicateKey)
	first := bytes.Index(source, []byte("key"))
	second := bytes.LastIndex(source, []byte("key"))
	if structured.Offset != second || structured.FirstPosition == nil || structured.FirstPosition.Offset != first {
		t.Fatalf("duplicate positions = %#v, want second=%d first=%d", structured, second, first)
	}
}

func TestParseSemanticWrapper(t *testing.T) {
	semantic, err := Parse(bytes.NewBufferString("name = \"demo\"\n"), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := semantic.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("semantic name = (%q, %v)", got, ok)
	}
}

func TestParseRejectsNonConcreteMemoryModes(t *testing.T) {
	for _, mode := range []Mode{ModeAuto, Mode(99)} {
		_, err := ParseCST([]byte("key = value\n"), Options{Mode: mode})
		requireErrorCategory(t, err, ErrorCategoryInvalidMode)
	}
	if _, err := Parse(bytes.NewBufferString("key = value\n"), Options{Mode: ModeAuto}); err == nil {
		t.Fatal("Parse accepted ModeAuto without a filename")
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
	_, err := ParseCSTReader(errorReader{err: want}, Options{Mode: ModeCfx})
	if !errors.Is(err, want) {
		t.Fatalf("ParseCSTReader error = %v, does not wrap %v", err, want)
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

var _ io.Reader = errorReader{}
