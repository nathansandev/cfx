package cfx

import (
	"math"
	"testing"
)

func TestTableGetters(t *testing.T) {
	table := Table{
		"name":    String{S: "hello"},
		"port":    Int{I: 8080},
		"ratio":   Float{F: 3.14},
		"enabled": Bool{B: true},
		"items":   Array{V: []Value{Int{I: 1}, Int{I: 2}}},
		"section": TableValue{T: Table{"key": String{S: "value"}}},
	}
	if got, ok := table.GetString("name"); !ok || got != "hello" {
		t.Errorf("GetString = (%q, %v)", got, ok)
	}
	if got, ok := table.GetInt("port"); !ok || got != 8080 {
		t.Errorf("GetInt = (%d, %v)", got, ok)
	}
	if got, ok := table.GetFloat("ratio"); !ok || got != 3.14 {
		t.Errorf("GetFloat = (%f, %v)", got, ok)
	}
	if got, ok := table.GetBool("enabled"); !ok || !got {
		t.Errorf("GetBool = (%v, %v)", got, ok)
	}
	if got, ok := table.GetArray("items"); !ok || len(got) != 2 {
		t.Errorf("GetArray = (%v, %v)", got, ok)
	}
	if got, ok := table.GetTable("section"); !ok || got["key"] != (String{S: "value"}) {
		t.Errorf("GetTable = (%v, %v)", got, ok)
	}
	if _, ok := table.GetFloat("name"); ok {
		t.Error("GetFloat accepted a string")
	}
	if _, ok := table.GetTable("missing"); ok {
		t.Error("GetTable accepted a missing key")
	}
}

func TestTablePathAndSplitPath(t *testing.T) {
	root := Table{
		"server": TableValue{T: Table{
			"tls": TableValue{T: Table{
				"cert": String{S: "/etc/cert.pem"},
			}},
		}},
		"plain": String{S: "value"},
	}
	if got, ok := root.Path("server.tls.cert"); !ok || got != (String{S: "/etc/cert.pem"}) {
		t.Fatalf("Path(server.tls.cert) = (%v, %v)", got, ok)
	}
	if got, ok := root.Path("server"); !ok {
		t.Fatal("Path(server) did not find a table")
	} else if _, ok := got.(TableValue); !ok {
		t.Fatalf("Path(server) = %T, want TableValue", got)
	}
	for _, path := range []string{"missing.key", "plain.child", ""} {
		if _, ok := root.Path(path); ok {
			t.Errorf("Path(%q) unexpectedly succeeded", path)
		}
	}

	cases := map[string][]string{
		"a.b.c": {"a", "b", "c"},
		"a":     {"a"},
		"":      nil,
	}
	for input, want := range cases {
		got := SplitPath(input)
		if len(got) != len(want) {
			t.Errorf("SplitPath(%q) = %v, want %v", input, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("SplitPath(%q)[%d] = %q, want %q", input, i, got[i], want[i])
			}
		}
	}
	indexed := Table{
		"products": Array{V: []Value{
			TableValue{T: Table{"name": String{S: "Hammer"}}},
		}},
	}
	if got, ok := indexed.Path("products[0].name"); !ok || got != (String{S: "Hammer"}) {
		t.Fatalf("Path(products[0].name) = (%v, %v)", got, ok)
	}
	if got := SplitPath("products[0].name"); len(got) != 3 || got[0] != "products" || got[1] != "\x000" || got[2] != "name" {
		t.Fatalf("indexed SplitPath = %q", got)
	}
	for _, path := range []string{"products..name", "products[]", "products[-1].name", "products[+1].name", "products[01].name"} {
		if _, ok := indexed.Path(path); ok {
			t.Fatalf("Path(%q) accepted a malformed path", path)
		}
	}
}

func TestValueTypesAndNames(t *testing.T) {
	cases := []struct {
		value Value
		kind  ValueKind
		name  string
	}{
		{String{S: "x"}, KindString, "string"},
		{Int{I: 1}, KindInt, "integer"},
		{Float{F: 1}, KindFloat, "float"},
		{Bool{B: true}, KindBool, "boolean"},
		{Null{}, KindNull, "null"},
		{Array{}, KindArray, "array"},
		{TableValue{T: Table{}}, KindTable, "table"},
	}
	for _, tc := range cases {
		if got := tc.value.Kind(); got != tc.kind || got.String() != tc.name {
			t.Errorf("%T Kind() = %q (%d), want %q (%d)", tc.value, got.String(), got, tc.name, tc.kind)
		}
	}
	if got := ValueKind(99).String(); got != "unknown" {
		t.Errorf("unknown ValueKind.String() = %q", got)
	}
}

func TestDocumentAssertionsAndEquality(t *testing.T) {
	first := &Config{
		Root: Table{
			"value":  Float{F: math.Copysign(0, -1)},
			"nested": TableValue{T: Table{"ok": Bool{B: true}}},
		},
		Assertions: map[string]string{"value": "float"},
	}
	second := &Config{
		Root: Table{
			"value":  Float{F: math.Copysign(0, -1)},
			"nested": TableValue{T: Table{"ok": Bool{B: true}}},
		},
		Assertions: map[string]string{"value": "float"},
	}
	if !ConfigEqual(first, second) || !first.Equal(second) {
		t.Fatal("equal documents were not equal")
	}
	if got, ok := first.Assertion("value"); !ok || got != "float" {
		t.Fatalf("Assertion(value) = (%q, %v)", got, ok)
	}
	second.Root["value"] = Float{F: 0}
	if ConfigEqual(first, second) {
		t.Fatal("signed zeroes were treated as equal")
	}
	if _, ok := first.Assertion(""); ok {
		t.Fatal("empty assertion path unexpectedly succeeded")
	}
}

func TestValueEqualIsRecursiveAndTypeSensitive(t *testing.T) {
	array := Array{V: []Value{Int{I: 1}, TableValue{T: Table{"ok": Bool{B: true}}}}}
	if !ValueEqual(array, cloneValue(array)) {
		t.Fatal("cloned value was not equal")
	}
	if ValueEqual(Int{I: 1}, Float{F: 1}) {
		t.Fatal("integer and float were treated as equal")
	}
	if ValueEqual(array, Array{V: []Value{Int{I: 2}}}) {
		t.Fatal("different arrays were treated as equal")
	}
}
