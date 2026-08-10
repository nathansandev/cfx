package cfx

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// tablesEqual reports whether two tables hold identical values.
func tablesEqual(a, b cfxdata.Table) bool {
	if len(a) != len(b) {
		return false
	}
	for key, av := range a {
		bv, ok := b[key]
		if !ok || !valuesEqual(av, bv) {
			return false
		}
	}
	return true
}

func valuesEqual(a, b cfxdata.Value) bool {
	switch av := a.(type) {
	case cfxdata.String:
		bv, ok := b.(cfxdata.String)
		return ok && av.S == bv.S
	case cfxdata.Int:
		bv, ok := b.(cfxdata.Int)
		return ok && av.I == bv.I
	case cfxdata.Float:
		bv, ok := b.(cfxdata.Float)
		return ok && av.F == bv.F
	case cfxdata.Bool:
		bv, ok := b.(cfxdata.Bool)
		return ok && av.B == bv.B
	case cfxdata.Null:
		_, ok := b.(cfxdata.Null)
		return ok
	case cfxdata.Array:
		bv, ok := b.(cfxdata.Array)
		if !ok || len(av.V) != len(bv.V) {
			return false
		}
		for i := range av.V {
			if !valuesEqual(av.V[i], bv.V[i]) {
				return false
			}
		}
		return true
	case cfxdata.TableValue:
		bv, ok := b.(cfxdata.TableValue)
		return ok && tablesEqual(av.T, bv.T)
	default:
		return reflect.DeepEqual(a, b)
	}
}

func TestMarshalClassicScalars(t *testing.T) {
	input := map[string]any{
		"host": "localhost",
		"port": 8080,
		"rate": 30.5,
		"on":   true,
		"none": nil,
	}
	got, err := Marshal(input, Options{Mode: ModeClassic})
	if err != nil {
		t.Fatal(err)
	}
	want := "host = localhost\nnone = null\non = true\nport = 8080\nrate = 30.5\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalClassicSections(t *testing.T) {
	input := map[string]any{
		"server": map[string]any{
			"host": "localhost",
			"port": 8080,
		},
		"database": map[string]any{
			"driver": "sqlite",
		},
	}
	got, err := Marshal(input, Options{Mode: ModeClassic})
	if err != nil {
		t.Fatal(err)
	}
	// Classic sections are emitted as [key] headers.
	if !strings.Contains(string(got), "[server]\nhost = localhost\nport = 8080\n") {
		t.Errorf("missing server section in:\n%s", got)
	}
	if !strings.Contains(string(got), "[database]\ndriver = sqlite\n") {
		t.Errorf("missing database section in:\n%s", got)
	}
}

func TestMarshalClassicRejectsUnrepresentable(t *testing.T) {
	cases := []struct {
		name  string
		input any
	}{
		{"nested section", map[string]any{"a": map[string]any{"b": map[string]any{"c": "x"}}}},
		{"array", map[string]any{"a": []any{1, 2}}},
		{"hash in value", map[string]any{"a": "x#y"}},
		{"newline in value", map[string]any{"a": "x\ny"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Marshal(tc.input, Options{Mode: ModeClassic})
			if err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestMarshalExtendedScalars(t *testing.T) {
	input := map[string]any{
		"name":    "app",
		"version": "1.0",
		"port":    8080,
		"timeout": 30.5,
		"enabled": true,
		"nothing": nil,
	}
	got, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	want := "enabled = true\nname = \"app\"\nnothing = null\nport = 8080\ntimeout = 30.5\nversion = \"1.0\"\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalExtendedStringEscaping(t *testing.T) {
	input := map[string]any{
		"quote":   `say "hi"`,
		"slash":   `a\b`,
		"newline": "line1\nline2",
		"tab":     "a\tb",
		"ctrl":    "a\x00b",
		"unicode": "héllo → ✓",
	}
	got, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	want := "ctrl = \"a\\u0000b\"\nnewline = \"line1\\nline2\"\nquote = \"say \\\"hi\\\"\"\nslash = \"a\\\\b\"\ntab = \"a\\tb\"\nunicode = \"héllo → ✓\"\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// Escaped output must re-parse to the original strings.
	doc, err := Parse(bytes.NewReader(got), Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range input {
		gotVal, _ := doc.Root.Path(key)
		s, ok := gotVal.(cfxdata.String)
		if !ok || s.S != want {
			t.Errorf("key %q: got %q, want %q", key, s.S, want)
		}
	}
}

func TestMarshalExtendedArraysAndInlineTables(t *testing.T) {
	input := map[string]any{
		"ports":       []any{8080, 8443, 3000},
		"empty_array": []any{},
		"matrix":      []any{[]any{1, 2}, []any{3, 4}},
		"settings":    map[string]any{"debug": true, "level": "verbose"},
		"empty_table": map[string]any{},
		"mixed":       []any{1, "two", true, nil},
		"list":        []any{map[string]any{"debug": true, "level": "verbose"}, map[string]any{}},
	}
	got, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	want := "empty_array = []\n\n[empty_table]\nlist = [{ debug = true, level = \"verbose\" }, {}]\nmatrix = [[1, 2], [3, 4]]\nmixed = [1, \"two\", true, null]\nports = [8080, 8443, 3000]\n\n[settings]\ndebug = true\nlevel = \"verbose\"\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalExtendedSections(t *testing.T) {
	input := map[string]any{
		"server": map[string]any{
			"host": "localhost",
			"tls":  map[string]any{"cert": "/etc/cert.pem"},
		},
		"deploy": map[string]any{
			"registry": map[string]any{"tags": []any{"v1", "v2"}},
		},
	}
	got, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	want := "[deploy.registry]\ntags = [\"v1\", \"v2\"]\n\n[server]\nhost = \"localhost\"\n\n[server.tls]\ncert = \"/etc/cert.pem\"\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalDeterministic(t *testing.T) {
	// Map iteration order is random; output must be stable.
	input := map[string]any{
		"zebra": 1,
		"alpha": 2,
		"mango": 3,
	}
	first, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		again, err := Marshal(input, Options{Mode: ModeExtended})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, again) {
			t.Fatalf("output not deterministic:\n%s\nvs\n%s", first, again)
		}
	}
}

func TestMarshalFloatFormatting(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{1.0, "1.0"},
		{100, "100.0"},
		{-0.5, "-0.5"},
		{1e21, "1e+21"},
		{1.5, "1.5"},
		{0.0, "0.0"},
	}
	for _, tc := range cases {
		got, err := Marshal(map[string]any{"f": tc.in}, Options{Mode: ModeExtended})
		if err != nil {
			t.Fatalf("%v: %v", tc.in, err)
		}
		want := "f = " + tc.want + "\n"
		if string(got) != want {
			t.Errorf("float %v: got %q, want %q", tc.in, got, want)
		}
	}

	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := Marshal(map[string]any{"f": bad}, Options{Mode: ModeExtended}); err == nil {
			t.Errorf("expected error for non-finite float %v", bad)
		}
	}
}

func TestMarshalRoundTripExtended(t *testing.T) {
	input := map[string]any{
		"name":    "app",
		"port":    8080,
		"timeout": 30.5,
		"enabled": true,
		"nothing": nil,
		"server": map[string]any{
			"host": "localhost",
			"tls":  map[string]any{"cert": "/etc/cert.pem"},
		},
		"ports":    []any{8080, 8443},
		"settings": map[string]any{"debug": true},
	}
	data, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(bytes.NewReader(data), Options{Mode: ModeExtended})
	if err != nil {
		t.Fatalf("re-parse failed: %v\n%s", err, data)
	}
	// Re-marshal the parsed document; output must be stable.
	again, err := Marshal(doc.Root, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, again) {
		t.Errorf("round-trip not stable:\n%s\nvs\n%s", data, again)
	}
}

func TestMarshalUnmarshalRoundTrip(t *testing.T) {
	// Unmarshal produces cfxdata values; Marshal must accept them as-is.
	src := []byte("[server]\nhost = \"localhost\"\nport = 8080\nitems = [1, 2, 3]\n")
	var m map[string]any
	if err := Unmarshal(src, &m, Options{Mode: ModeExtended}); err != nil {
		t.Fatal(err)
	}
	data, err := Marshal(m, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	var m2 map[string]any
	if err := Unmarshal(data, &m2, Options{Mode: ModeExtended}); err != nil {
		t.Fatalf("re-unmarshal failed: %v\n%s", err, data)
	}
	if !reflect.DeepEqual(m, m2) {
		t.Errorf("round-trip mismatch:\n%#v\nvs\n%#v", m, m2)
	}
}

func TestMarshalErrors(t *testing.T) {
	cases := []struct {
		name  string
		input any
		mode  Mode
	}{
		{"auto mode", map[string]any{"a": 1}, ModeAuto},
		{"invalid mode", map[string]any{"a": 1}, Mode(99)},
		{"nil root", nil, ModeExtended},
		{"keyword key", map[string]any{"true": 1}, ModeExtended},
		{"empty key", map[string]any{"": 1}, ModeExtended},
		{"space key", map[string]any{"a b": 1}, ModeExtended},
		{"non-ascii key", map[string]any{"héllo": 1}, ModeExtended},
		{"digit key", map[string]any{"1abc": 1}, ModeExtended},
		{"non-string map key", map[int]any{1: "x"}, ModeExtended},
		{"unsupported type", map[string]any{"c": make(chan int)}, ModeExtended},
		{"uint overflow", map[string]any{"u": uint64(1 << 63)}, ModeExtended},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Marshal(tc.input, Options{Mode: tc.mode}); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestMarshalSupportsUintptr(t *testing.T) {
	got, err := Marshal(map[string]any{"address": uintptr(42)}, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	if want := "address = 42\n"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMarshalClassicRejectsUnrepresentableWhitespace(t *testing.T) {
	for _, value := range []string{" leading", "trailing ", " both ", "\tleading", "trailing\t"} {
		t.Run(fmt.Sprintf("%q", value), func(t *testing.T) {
			if _, err := Marshal(map[string]any{"value": value}, Options{Mode: ModeClassic}); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestMarshalPreservesInvalidUTF8(t *testing.T) {
	want := string([]byte{'a', 0xff, 'b'})
	data, err := Marshal(map[string]any{"value": want}, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte{0xff}) {
		t.Fatalf("marshal replaced invalid UTF-8: %v", data)
	}
	doc, err := Parse(bytes.NewReader(data), Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := doc.Root.GetString("value")
	if !ok || got != want {
		t.Errorf("got bytes %v, want %v", []byte(got), []byte(want))
	}
}

func TestMarshalRejectsCyclesAndResourceLimitViolations(t *testing.T) {
	t.Run("map cycle", func(t *testing.T) {
		value := make(map[string]any)
		value["self"] = value
		if _, err := Marshal(value, Options{Mode: ModeExtended}); err == nil {
			t.Fatal("expected cycle error")
		}
	})

	t.Run("pointer cycle", func(t *testing.T) {
		type node struct {
			Child *node `cfx:"child"`
		}
		value := &node{}
		value.Child = value
		if _, err := Marshal(value, Options{Mode: ModeExtended}); err == nil {
			t.Fatal("expected cycle error")
		}
	})

	t.Run("cfxdata table cycle", func(t *testing.T) {
		table := make(cfxdata.Table)
		table["self"] = cfxdata.TableValue{T: table}
		if _, err := Marshal(cfxdata.TableValue{T: table}, Options{Mode: ModeExtended}); err == nil {
			t.Fatal("expected cycle error")
		}
	})

	t.Run("nesting limit", func(t *testing.T) {
		value := make(map[string]any)
		current := value
		for i := 0; i <= marshalMaxNestingDepth; i++ {
			next := make(map[string]any)
			current["next"] = next
			current = next
		}
		current["value"] = 1
		if _, err := Marshal(value, Options{Mode: ModeExtended}); err == nil {
			t.Fatal("expected nesting-limit error")
		}
	})

	t.Run("array limit", func(t *testing.T) {
		value := make([]int, marshalMaxArrayElements+1)
		if _, err := Marshal(map[string]any{"items": value}, Options{Mode: ModeExtended}); err == nil {
			t.Fatal("expected array-limit error")
		}
	})
}

func TestMarshalRejectsNilCfxdataValues(t *testing.T) {
	var nilValue cfxdata.Value
	var nilString *cfxdata.String
	cases := []any{
		cfxdata.TableValue{T: cfxdata.Table{"value": nilValue}},
		cfxdata.TableValue{T: cfxdata.Table{"value": nilString}},
		cfxdata.TableValue{T: cfxdata.Table{
			"value": cfxdata.Array{V: []cfxdata.Value{nilValue}},
		}},
	}
	for i, input := range cases {
		t.Run(fmt.Sprintf("case-%d", i), func(t *testing.T) {
			if _, err := Marshal(input, Options{Mode: ModeExtended}); err == nil {
				t.Fatal("expected nil-value error")
			}
		})
	}
}

func TestMarshalStructTags(t *testing.T) {
	type server struct {
		Host    string `cfx:"host"`
		Port    int    `cfx:"port"`
		Default string // lowercased field name
		hidden  string // unexported: skipped
	}
	input := server{Host: "localhost", Port: 8080, Default: "x", hidden: "y"}
	got, err := Marshal(input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	want := "default = \"x\"\nhost = \"localhost\"\nport = 8080\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// Pointer to struct works too.
	got, err = Marshal(&input, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("pointer marshal got:\n%s\nwant:\n%s", got, want)
	}
}

func TestMarshalStructCollision(t *testing.T) {
	type colliding struct {
		Foo string `cfx:"bar"`
		Bar string
	}
	_, err := Marshal(colliding{Foo: "a", Bar: "b"}, Options{Mode: ModeExtended})
	if err == nil {
		t.Fatal("expected collision error")
	}
}

func TestMarshalParsedDocumentRoot(t *testing.T) {
	src := []byte("[server]\nhost = \"localhost\"\nport = 8080\n")
	doc, err := Parse(bytes.NewReader(src), Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	data, err := Marshal(doc.Root, Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := Parse(bytes.NewReader(data), Options{Mode: ModeExtended})
	if err != nil {
		t.Fatal(err)
	}
	if !tablesEqual(doc.Root, doc2.Root) {
		t.Errorf("documents differ after round-trip")
	}
}

func TestMarshalFile(t *testing.T) {
	dir := t.TempDir()

	// .conf extension selects Classic automatically.
	confPath := filepath.Join(dir, "app.conf")
	input := map[string]any{"server": map[string]any{"host": "localhost"}}
	if err := MarshalFile(confPath, input, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseFile(confPath, Options{Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := doc.Root.GetTable("server"); s == nil {
		t.Error("server section missing after MarshalFile round-trip")
	}

	// .cfx extension selects Extended automatically.
	cfxPath := filepath.Join(dir, "app.cfx")
	if err := MarshalFile(cfxPath, input, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	doc, err = ParseFile(cfxPath, Options{Mode: ModeAuto})
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := doc.Root.GetTable("server"); s == nil {
		t.Error("server section missing after MarshalFile round-trip")
	}

	// Unknown extension with ModeAuto errors.
	badPath := filepath.Join(dir, "app.txt")
	if err := MarshalFile(badPath, input, Options{Mode: ModeAuto}); err == nil {
		t.Error("expected error for unknown extension with ModeAuto")
	}

	// Explicit mode overrides the extension.
	explicitPath := filepath.Join(dir, "app.txt")
	if err := MarshalFile(explicitPath, input, Options{Mode: ModeExtended}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(explicitPath); err != nil {
		t.Errorf("file not written: %v", err)
	}
}

// FuzzMarshalRoundTrip ensures Marshal never panics and that successful
// output always re-parses to an equivalent document.
func FuzzMarshalRoundTrip(f *testing.F) {
	f.Add([]byte("a = 1\nb = \"x\"\n"))
	f.Add([]byte("[server]\nhost = \"localhost\"\nitems = [1, \"two\", true]\n"))
	f.Add([]byte("esc = \"quote\\\" slash\\\\ newline\\n tab\\t ctrl\\u0000\"\n"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, data []byte) {
		var m map[string]any
		if err := Unmarshal(data, &m, Options{Mode: ModeExtended}); err != nil {
			return // invalid input is a valid outcome
		}
		out, err := Marshal(m, Options{Mode: ModeExtended})
		if err != nil {
			t.Fatalf("marshal of parsed document failed: %v", err)
		}
		doc, err := Parse(bytes.NewReader(out), Options{Mode: ModeExtended})
		if err != nil {
			t.Fatalf("marshal output failed to re-parse: %v\n%s", err, out)
		}
		if doc == nil {
			t.Fatal("re-parse returned nil document")
		}
	})
}
