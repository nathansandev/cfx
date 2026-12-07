package cfx

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncodePreservesDistinctAssertionPaths(t *testing.T) {
	const source = "\"a.b\": int = 1\n\"[0]\": bool = true\n[a]\nb: string = \"text\"\n"
	opts := Options{Mode: ModeCfx}
	doc, err := ParseReader(strings.NewReader(source), opts)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{`"a.b"`: "int", `"[0]"`: "bool", "a.b": "string"} {
		if got, ok := doc.Assertion(path); !ok || got != want {
			t.Errorf("Assertion(%q) = (%q, %v), want %q", path, got, ok, want)
		}
	}
	encoded, err := Encode(doc, opts)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := ParseReader(bytes.NewReader(encoded), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !ConfigEqual(doc, roundTrip) {
		t.Fatalf("canonical encoding changed values or assertions: %s", encoded)
	}
}

func TestMarshalConfCanonicalDocument(t *testing.T) {
	input := map[string]any{
		"z": "last",
		"a": "first",
		"server": map[string]any{
			"host": "localhost",
			"port": "8080",
		},
	}
	got, err := Marshal(input, Options{Mode: ModeConf})
	if err != nil {
		t.Fatal(err)
	}
	want := "a = first\nz = last\n\n[server]\nhost = localhost\nport = 8080\n"
	if string(got) != want {
		t.Fatalf("CONF output = %q, want %q", got, want)
	}
}

func TestMarshalIniQuotesUnsafeStrings(t *testing.T) {
	input := map[string]any{
		"plain":   "value",
		"comment": "#start",
		"unsafe":  "a ; b",
	}
	got, err := Marshal(input, Options{Mode: ModeIni})
	if err != nil {
		t.Fatal(err)
	}
	want := "comment = \"#start\"\nplain = value\nunsafe = \"a ; b\"\n"
	if string(got) != want {
		t.Fatalf("INI output = %q, want %q", got, want)
	}
}

func TestMarshalCfxCanonicalValues(t *testing.T) {
	input := map[string]any{
		"name":    "app",
		"port":    8080,
		"enabled": true,
		"nothing": nil,
		"items": []any{
			1,
			map[string]any{"level": "verbose", "debug": true},
		},
		"server": map[string]any{
			"host": "localhost",
		},
	}
	got, err := Marshal(input, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	want := "enabled = true\nitems = [1, { debug = true, level = \"verbose\" }]\nname = \"app\"\nnothing = null\nport = 8080\n\n[server]\nhost = \"localhost\"\n"
	if string(got) != want {
		t.Fatalf("CFX output = %q, want %q", got, want)
	}
	doc, err := ParseSyntaxBytes(got, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatalf("canonical output did not parse: %v", err)
	}
	if doc.Values().Root["name"] != (String{S: "app"}) {
		t.Fatalf("round-trip name = %#v", doc.Values().Root["name"])
	}
}

func TestMarshalCfxHostArrayOfTables(t *testing.T) {
	input := map[string]any{
		"products": []map[string]any{
			{"price": 10, "name": "Hammer"},
			{"name": "Nail", "price": 5},
		},
	}
	got, err := Marshal(input, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	want := "[[products]]\nname = \"Hammer\"\nprice = 10\n\n---\nname = \"Nail\"\nprice = 5\n"
	if string(got) != want {
		t.Fatalf("array-of-tables output = %q, want %q", got, want)
	}
	doc, err := ParseSyntaxBytes(got, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatalf("array-of-tables output did not parse: %v", err)
	}
	if value, ok := doc.Value("products[1].name"); !ok || value != (String{S: "Nail"}) {
		t.Fatalf("round-trip indexed value = (%v, %v)", value, ok)
	}
}

func TestMarshalCfxNestedArrayOfTablesRemainInline(t *testing.T) {
	input := map[string]any{
		"groups": []map[string]any{
			{
				"children": []map[string]any{
					{"name": "one"},
					{"name": "two"},
				},
				"name": "first",
			},
		},
	}
	got, err := Marshal(input, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	want := "[[groups]]\nchildren = [{ name = \"one\" }, { name = \"two\" }]\nname = \"first\"\n"
	if string(got) != want {
		t.Fatalf("nested array-of-tables output = %q, want %q", got, want)
	}
	doc, err := ParseSyntaxBytes(got, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatalf("nested array-of-tables output did not parse: %v", err)
	}
	if value, ok := doc.Value("groups[0].children[1].name"); !ok || value != (String{S: "two"}) {
		t.Fatalf("nested indexed value = (%v, %v)", value, ok)
	}
}

func TestMarshalCfxArrayEntryAssertionsUseIndexedPaths(t *testing.T) {
	document := &Config{
		Root: Table{"products": Array{V: []Value{
			TableValue{T: Table{"name": String{S: "Hammer"}}},
		}}},
		Assertions: map[string]string{"products[0].name": "string"},
	}
	got, err := Marshal(document, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if want := "[[products]]\nname:string = \"Hammer\"\n"; string(got) != want {
		t.Fatalf("indexed assertion output = %q, want %q", got, want)
	}
}

func TestMarshalCfxKeepsInlineTablesWhenPromotingArrayEntries(t *testing.T) {
	const source = "items = [{ inner = { x = 1 } }]\n"
	const want = "[[items]]\ninner = { x = 1 }\n"
	opts := Options{Mode: ModeCfx}
	doc, err := ParseReader(strings.NewReader(source), opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Marshal(*doc, opts)
	if err != nil || string(got) != want {
		t.Fatalf("Marshal = %q, %v; want %q", got, err, want)
	}
	reparsed, err := ParseReader(bytes.NewReader(got), opts)
	if err != nil || !doc.Equal(reparsed) {
		t.Fatalf("canonical round trip = %#v, %v", reparsed, err)
	}
}

func TestMarshalAcceptsOverlappingSliceViews(t *testing.T) {
	host := []any{1, nil}
	host[1] = host[:1]
	semantic := []Value{Int{I: 1}, nil}
	semantic[1] = Array{V: semantic[:1]}

	for name, input := range map[string]any{
		"host":     map[string]any{"items": host},
		"semantic": Table{"items": Array{V: semantic}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Marshal(input, Options{Mode: ModeCfx})
			if err != nil || string(got) != "items = [1, [1]]\n" {
				t.Fatalf("Marshal = %q, %v", got, err)
			}
		})
	}
}

func TestMarshalFloatFormattingAndNonFiniteRejection(t *testing.T) {
	cases := []struct {
		value float64
		want  string
	}{
		{value: 1, want: "1.0"},
		{value: 100, want: "100.0"},
		{value: -0.5, want: "-0.5"},
		{value: 1e21, want: "1e21"},
	}
	for _, tc := range cases {
		got, err := Marshal(map[string]any{"value": tc.value}, Options{Mode: ModeCfx})
		if err != nil {
			t.Fatalf("%v: %v", tc.value, err)
		}
		want := "value = " + tc.want + "\n"
		if string(got) != want {
			t.Errorf("float %v = %q, want %q", tc.value, got, want)
		}
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := Marshal(map[string]any{"value": value}, Options{Mode: ModeCfx}); err == nil {
			t.Errorf("non-finite value %v was accepted", value)
		}
	}
}

func TestMarshalStructTagsAndParsedAssertions(t *testing.T) {
	type Config struct {
		Host    string `cfx:"host"`
		Port    int    `cfx:"port"`
		Default string
		hidden  string
	}
	got, err := Marshal(Config{Host: "localhost", Port: 8080, Default: "x", hidden: "y"}, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	want := "default = \"x\"\nhost = \"localhost\"\nport = 8080\n"
	if string(got) != want {
		t.Fatalf("struct output = %q, want %q", got, want)
	}
	got, err = Marshal(&Config{Host: "localhost", Port: 8080, Default: "x"}, Options{Mode: ModeCfx})
	if err != nil || string(got) != want {
		t.Fatalf("pointer struct output = %q, err=%v", got, err)
	}

	doc, err := ParseSyntaxBytes([]byte("value: INT = 1\n"), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	got, err = Marshal(doc.Values(), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "value:int = 1\n" {
		t.Fatalf("assertion output = %q", got)
	}
}

func TestMarshalRoundTripAndDeterminism(t *testing.T) {
	source := []byte("[server]\nhost = \"localhost\"\nport = 8080\nitems = [1, 2]\n")
	doc, err := ParseSyntaxBytes(source, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	first, err := Marshal(doc.Values(), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Marshal(doc.Values(), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("marshal output was not deterministic: %q vs %q", first, second)
	}
	roundTrip, err := ParseSyntaxBytes(first, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if !ConfigEqual(doc.Values(), roundTrip.Values()) {
		t.Fatalf("round-trip values differ: %#v vs %#v", doc.Values(), roundTrip.Values())
	}
}

func TestMarshalRejectsInvalidRepresentations(t *testing.T) {
	cases := []struct {
		name  string
		value any
		mode  Mode
	}{
		{name: "auto mode", value: map[string]any{"a": 1}, mode: ModeAuto},
		{name: "invalid mode", value: map[string]any{"a": 1}, mode: Mode(99)},
		{name: "nil root", value: nil, mode: ModeCfx},
		{name: "non-string map key", value: map[int]any{1: "x"}, mode: ModeCfx},
		{name: "unsupported type", value: map[string]any{"c": make(chan int)}, mode: ModeCfx},
		{name: "unsigned overflow", value: map[string]any{"u": uint64(1 << 63)}, mode: ModeCfx},
		{name: "CONF typed value", value: map[string]any{"a": 1}, mode: ModeConf},
		{name: "nested CONF section", value: map[string]any{"a": map[string]any{"b": map[string]any{"c": "x"}}}, mode: ModeConf},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Marshal(tc.value, Options{Mode: tc.mode}); err == nil {
				t.Fatal("expected representation error")
			}
		})
	}
	if _, err := Marshal(map[string]any{"bad\x00key": 1}, Options{Mode: ModeCfx}); err == nil {
		t.Fatal("expected controlled-key error")
	}
	if _, err := Marshal(TableValue{T: Table{"value": nil}}, Options{Mode: ModeCfx}); err == nil {
		t.Fatal("expected nil semantic value error")
	}
}

func TestMarshalSupportsUintptr(t *testing.T) {
	got, err := Marshal(map[string]any{"address": uintptr(42)}, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if want := "address = 42\n"; string(got) != want {
		t.Fatalf("uintptr output = %q, want %q", got, want)
	}
}

func TestMarshalRejectsCyclesAndLimits(t *testing.T) {
	mapCycle := make(map[string]any)
	mapCycle["self"] = mapCycle
	if _, err := Marshal(mapCycle, Options{Mode: ModeCfx}); err == nil {
		t.Fatal("expected map cycle error")
	}
	type node struct {
		Child *node `cfx:"child"`
	}
	pointerCycle := &node{}
	pointerCycle.Child = pointerCycle
	if _, err := Marshal(pointerCycle, Options{Mode: ModeCfx}); err == nil {
		t.Fatal("expected pointer cycle error")
	}
	if _, err := Marshal(map[string]any{"value": "long"}, Options{Mode: ModeCfx, MaxOutputBytes: 1}); err == nil {
		t.Fatal("expected output-limit error")
	} else {
		var structured *Error
		if !errors.As(err, &structured) || structured.Category != ErrorCategoryResourceLimit {
			t.Fatalf("output-limit error = %#v", err)
		}
	}
}

func requireMarshalResourceLimit(t *testing.T, err error, wantSubstr string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected resource-limit error")
	}
	var structured *Error
	if !errors.As(err, &structured) || structured.Category != ErrorCategoryResourceLimit {
		t.Fatalf("error = %#v", err)
	}
	if wantSubstr != "" && !strings.Contains(structured.Message, wantSubstr) {
		t.Fatalf("message %q does not contain %q", structured.Message, wantSubstr)
	}
}

func TestMarshalLimitNestingDepth(t *testing.T) {
	// depth-1 child table is allowed with MaxNestingDepth=1; depth-2 is not.
	shallow := map[string]any{
		"child": map[string]any{"leaf": 1},
	}
	if _, err := Marshal(shallow, Options{Mode: ModeCfx, MaxNestingDepth: 1}); err != nil {
		t.Fatalf("depth-1 should succeed: %v", err)
	}
	deep := map[string]any{
		"a": map[string]any{"b": map[string]any{"c": 1}},
	}
	_, err := Marshal(deep, Options{Mode: ModeCfx, MaxNestingDepth: 1})
	requireMarshalResourceLimit(t, err, "nesting depth")

	// Reflection path: nested slices beyond the configured depth.
	nested := []any{[]any{[]any{1}}}
	_, err = Marshal(map[string]any{"v": nested}, Options{Mode: ModeCfx, MaxNestingDepth: 2})
	requireMarshalResourceLimit(t, err, "nesting depth")
}

func TestMarshalLimitTotalValues(t *testing.T) {
	_, err := Marshal(map[string]any{"a": 1, "b": 2}, Options{Mode: ModeCfx, MaxTotalValues: 1})
	requireMarshalResourceLimit(t, err, "total values")

	// Single assignment fits.
	got, err := Marshal(map[string]any{"a": 1}, Options{Mode: ModeCfx, MaxTotalValues: 1})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "a = 1\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMarshalLimitArrayOfTablesEntries(t *testing.T) {
	input := map[string]any{
		"products": []map[string]any{
			{"name": "Hammer"},
			{"name": "Nail"},
		},
	}
	_, err := Marshal(input, Options{Mode: ModeCfx, MaxTotalValues: 3})
	requireMarshalResourceLimit(t, err, "total values")

	if _, err := Marshal(input, Options{Mode: ModeCfx, MaxTotalValues: 5}); err != nil {
		t.Fatalf("array-of-tables entry budget: %v", err)
	}
}

func TestMarshalLimitTableEntries(t *testing.T) {
	_, err := Marshal(map[string]any{"a": 1, "b": 2}, Options{Mode: ModeCfx, MaxTableEntries: 1})
	requireMarshalResourceLimit(t, err, "table entries")

	// Section child entry plus two members: parent entry (1) + first member (2) + second (3).
	_, err = Marshal(
		map[string]any{"root": map[string]any{"x": 1, "y": 2}},
		Options{Mode: ModeCfx, MaxTableEntries: 2},
	)
	requireMarshalResourceLimit(t, err, "table entries")

	// Inline table members inside an array also charge the global entry counter.
	_, err = Marshal(
		map[string]any{"items": []any{map[string]any{"a": 1, "b": 2}}},
		Options{Mode: ModeCfx, MaxTableEntries: 2},
	)
	requireMarshalResourceLimit(t, err, "table entries")
}

func TestMarshalLimitArrayElements(t *testing.T) {
	_, err := Marshal(
		map[string]any{"items": []any{1, 2, 3}},
		Options{Mode: ModeCfx, MaxArrayElements: 2},
	)
	requireMarshalResourceLimit(t, err, "array elements")

	got, err := Marshal(
		map[string]any{"items": []any{1, 2}},
		Options{Mode: ModeCfx, MaxArrayElements: 2},
	)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "items = [1, 2]\n" {
		t.Fatalf("got %q", got)
	}
}

func TestMarshalLimitStringBytes(t *testing.T) {
	_, err := Marshal(
		map[string]any{"a": "xy"},
		Options{Mode: ModeCfx, MaxStringBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded string bytes")

	// Global across multiple strings.
	_, err = Marshal(
		map[string]any{"a": "x", "b": "y"},
		Options{Mode: ModeCfx, MaxStringBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded string bytes")

	_, err = Marshal(
		map[string]any{"name": "ab"},
		Options{Mode: ModeConf, MaxStringBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded string bytes")
}

func TestMarshalLimitKeyBytes(t *testing.T) {
	_, err := Marshal(
		map[string]any{"ab": 1},
		Options{Mode: ModeCfx, MaxKeyBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded key bytes")

	_, err = Marshal(
		map[string]any{"a": 1, "b": 2},
		Options{Mode: ModeCfx, MaxKeyBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded key bytes")

	_, err = Marshal(
		map[string]any{"ab": "v"},
		Options{Mode: ModeIni, MaxKeyBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded key bytes")
}

func TestMarshalLimitOutputBytesNoSuccessfulOutput(t *testing.T) {
	data, err := Marshal(
		map[string]any{"value": "long"},
		Options{Mode: ModeCfx, MaxOutputBytes: 1},
	)
	if data != nil {
		t.Fatalf("limit failure must not return output, got %q", data)
	}
	requireMarshalResourceLimit(t, err, "output exceeds limit")

	// Failure mid-document: first assignment fits in a large budget that still
	// cannot hold the second line; Marshal must return nil data.
	data, err = Marshal(
		map[string]any{"a": 1, "bbbbbbbb": 2},
		Options{Mode: ModeCfx, MaxOutputBytes: 10},
	)
	if data != nil {
		t.Fatalf("partial output must not be returned, got %q", data)
	}
	requireMarshalResourceLimit(t, err, "output exceeds limit")

	data, err = Marshal(
		map[string]any{"name": "demo"},
		Options{Mode: ModeConf, MaxOutputBytes: 3},
	)
	if data != nil {
		t.Fatalf("CONF limit failure returned %q", data)
	}
	requireMarshalResourceLimit(t, err, "output exceeds limit")
}

func TestMarshalLimitPrecedence(t *testing.T) {
	// string bytes before total values at the same assignment.
	_, err := Marshal(
		map[string]any{"a": "xy"},
		Options{Mode: ModeCfx, MaxStringBytes: 1, MaxTotalValues: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded string bytes")

	// total values before table entries when both are exhausted on the next member.
	// After "a"=1: total=1, entries=1. Next "b"=2 fails total before entry.
	_, err = Marshal(
		map[string]any{"a": 1, "b": 2},
		Options{Mode: ModeCfx, MaxTotalValues: 1, MaxTableEntries: 1},
	)
	requireMarshalResourceLimit(t, err, "total values")

	// total values before array-elements when the array value itself cannot be counted.
	_, err = Marshal(
		map[string]any{"x": 1, "y": []any{1, 2}},
		Options{Mode: ModeCfx, MaxTotalValues: 1, MaxArrayElements: 1},
	)
	requireMarshalResourceLimit(t, err, "total values")

	// key bytes before string bytes on the same assignment.
	_, err = Marshal(
		map[string]any{"ab": "xy"},
		Options{Mode: ModeCfx, MaxKeyBytes: 1, MaxStringBytes: 1},
	)
	requireMarshalResourceLimit(t, err, "decoded key bytes")

	// table entries before array-elements is not a same-op pair for arrays; when an
	// inline table is full on entries and also oversized as an array sibling, the
	// first failed applicable check on the failing operation wins.
	_, err = Marshal(
		map[string]any{
			"t": map[string]any{"a": 1, "b": 2},
		},
		Options{Mode: ModeCfx, MaxTableEntries: 1, MaxArrayElements: 1},
	)
	requireMarshalResourceLimit(t, err, "table entries")
}

func TestMarshalCanonicalIdempotenceAndRepresentability(t *testing.T) {
	input := map[string]any{
		"z": 2,
		"a": 1,
		"nested": map[string]any{
			"flag": true,
			"list": []any{1, "two", nil},
		},
	}
	first, err := Marshal(input, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Marshal(input, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("not deterministic: %q vs %q", first, second)
	}
	doc, err := ParseSyntaxBytes(first, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatalf("canonical output not parseable: %v", err)
	}
	again, err := Marshal(doc.Values(), Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, again) {
		t.Fatalf("not idempotent after parse: %q vs %q", first, again)
	}

	// Tight but sufficient limits still produce the same canonical bytes.
	limited, err := Marshal(input, Options{
		Mode:             ModeCfx,
		MaxNestingDepth:  8,
		MaxTotalValues:   32,
		MaxTableEntries:  32,
		MaxArrayElements: 32,
		MaxStringBytes:   1024,
		MaxKeyBytes:      1024,
		MaxOutputBytes:   4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, limited) {
		t.Fatalf("limits changed canonical output: %q vs %q", first, limited)
	}
}

func TestMarshalConfIniLimits(t *testing.T) {
	_, err := Marshal(
		map[string]any{"a": "1", "b": "2"},
		Options{Mode: ModeConf, MaxTotalValues: 1},
	)
	requireMarshalResourceLimit(t, err, "total values")

	_, err = Marshal(
		map[string]any{"a": "1", "b": "2"},
		Options{Mode: ModeIni, MaxTableEntries: 1},
	)
	requireMarshalResourceLimit(t, err, "table entries")

	// Section name charges key bytes and a table entry.
	_, err = Marshal(
		map[string]any{"sec": map[string]any{"k": "v"}},
		Options{Mode: ModeConf, MaxKeyBytes: 2},
	)
	requireMarshalResourceLimit(t, err, "decoded key bytes")
}

func TestMarshalFileResolvesModes(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "app.conf")
	if err := MarshalFile(confPath, map[string]any{"name": "demo"}, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	conf, err := ParseSyntaxFile(confPath, Options{Mode: ModeAuto})
	if err != nil || conf.Mode() != ModeConf {
		t.Fatalf("CONF file round-trip = doc=%#v, err=%v", conf, err)
	}

	iniPath := filepath.Join(dir, "app.ini")
	if err := MarshalFile(iniPath, map[string]any{"name": "demo"}, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	ini, err := ParseSyntaxFile(iniPath, Options{Mode: ModeAuto})
	if err != nil || ini.Mode() != ModeIni {
		t.Fatalf("INI file round-trip = doc=%#v, err=%v", ini, err)
	}

	cfxPath := filepath.Join(dir, "app.cfx")
	if err := MarshalFile(cfxPath, map[string]any{"port": 8080}, Options{Mode: ModeAuto}); err != nil {
		t.Fatal(err)
	}
	cfxDoc, err := ParseSyntaxFile(cfxPath, Options{Mode: ModeAuto})
	if err != nil || cfxDoc.Mode() != ModeCfx {
		t.Fatalf("CFX file round-trip = doc=%#v, err=%v", cfxDoc, err)
	}

	badPath := filepath.Join(dir, "app.txt")
	if err := MarshalFile(badPath, map[string]any{"name": "demo"}, Options{Mode: ModeAuto}); err == nil {
		t.Fatal("expected unknown-extension error")
	}
	if err := MarshalFile(badPath, map[string]any{"port": 8080}, Options{Mode: ModeCfx}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(badPath); err != nil {
		t.Fatal(err)
	}
}
