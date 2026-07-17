package cfx

import (
	"testing"
)

func TestTableGetters(t *testing.T) {
	tbl := Table{
		"name":    String{S: "hello"},
		"port":    Int{I: 8080},
		"ratio":   Float{F: 3.14},
		"enabled": Bool{B: true},
		"empty":   Null{},
		"items":   Array{V: []Value{Int{I: 1}, Int{I: 2}}},
	}

	if s, ok := tbl.GetString("name"); !ok || s != "hello" {
		t.Errorf("GetString: got (%q, %v), want (\"hello\", true)", s, ok)
	}
	if n, ok := tbl.GetInt("port"); !ok || n != 8080 {
		t.Errorf("GetInt: got (%d, %v), want (8080, true)", n, ok)
	}
	if f, ok := tbl.GetFloat("ratio"); !ok || f != 3.14 {
		t.Errorf("GetFloat: got (%f, %v), want (3.14, true)", f, ok)
	}
	if b, ok := tbl.GetBool("enabled"); !ok || b != true {
		t.Errorf("GetBool: got (%v, %v), want (true, true)", b, ok)
	}
	if _, ok := tbl.GetFloat("name"); ok {
		t.Error("GetFloat on string value should return false")
	}
	if _, ok := tbl.GetInt("ratio"); ok {
		t.Error("GetInt on float value should return false")
	}
	if _, ok := tbl.GetArray("items"); !ok {
		t.Error("GetArray should return true for array value")
	}
}

func TestTableGetTable(t *testing.T) {
	inner := Table{"x": Int{I: 1}}
	tbl := Table{
		"section": TableValue{T: inner},
	}

	sub, ok := tbl.GetTable("section")
	if !ok {
		t.Fatal("GetTable: expected true")
	}
	if v, ok := sub.GetInt("x"); !ok || v != 1 {
		t.Errorf("GetTable inner: got (%d, %v), want (1, true)", v, ok)
	}

	if _, ok := tbl.GetTable("missing"); ok {
		t.Error("GetTable missing key should return false")
	}
}

func TestTablePath(t *testing.T) {
	inner := Table{
		"cert": String{S: "/etc/cert.pem"},
	}
	server := Table{
		"tls": TableValue{T: inner},
	}
	root := Table{
		"server": TableValue{T: server},
	}

	v, ok := root.Path("server.tls.cert")
	if !ok {
		t.Fatal("Path: expected true")
	}
	s, ok := v.(String)
	if !ok || s.S != "/etc/cert.pem" {
		t.Errorf("Path: got %v, want String(\"/etc/cert.pem\")", v)
	}

	if _, ok := root.Path("server.http.port"); ok {
		t.Error("Path with missing key should return false")
	}

	if _, ok := root.Path("missing.key"); ok {
		t.Error("Path with missing root key should return false")
	}

	bad := Table{
		"notable": String{S: "plain"},
	}
	if _, ok := bad.Path("notable.sub"); ok {
		t.Error("Path through non-table should return false")
	}

	if _, ok := root.Path(""); ok {
		t.Error("empty path should return false")
	}

	v, ok = root.Path("server")
	if !ok {
		t.Fatal("Path single key: expected true")
	}
	if _, ok := v.(TableValue); !ok {
		t.Errorf("Path single key: got %T, want TableValue", v)
	}
}

func TestSplitPath(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{"a.b.c", []string{"a", "b", "c"}},
		{"a", []string{"a"}},
		{"a.b", []string{"a", "b"}},
		{"", nil},
	}
	for _, tc := range tests {
		got := SplitPath(tc.input)
		if len(got) != len(tc.want) {
			t.Errorf("SplitPath(%q): got %v, want %v", tc.input, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("SplitPath(%q)[%d]: got %q, want %q", tc.input, i, got[i], tc.want[i])
			}
		}
	}
}

func TestDocumentType(t *testing.T) {
	d := Document{Root: Table{"k": String{S: "v"}}}
	if d.Root == nil {
		t.Fatal("Document.Root should not be nil")
	}
	s, ok := d.Root.GetString("k")
	if !ok || s != "v" {
		t.Errorf("Document.Root: got (%q, %v), want (\"v\", true)", s, ok)
	}
}

func TestValueTypes(t *testing.T) {
	var v Value
	v = String{S: "x"}
	if v.Type() != StringType {
		t.Errorf("String.Type(): got %d, want %d", v.Type(), StringType)
	}
	v = Int{I: 1}
	if v.Type() != IntType {
		t.Errorf("Int.Type(): got %d, want %d", v.Type(), IntType)
	}
	v = Float{F: 1.0}
	if v.Type() != FloatType {
		t.Errorf("Float.Type(): got %d, want %d", v.Type(), FloatType)
	}
	v = Bool{B: true}
	if v.Type() != BoolType {
		t.Errorf("Bool.Type(): got %d, want %d", v.Type(), BoolType)
	}
	v = Null{}
	if v.Type() != NullType {
		t.Errorf("Null.Type(): got %d, want %d", v.Type(), NullType)
	}
	v = Array{V: nil}
	if v.Type() != ArrayType {
		t.Errorf("Array.Type(): got %d, want %d", v.Type(), ArrayType)
	}
	v = TableValue{T: Table{}}
	if v.Type() != TableType {
		t.Errorf("TableValue.Type(): got %d, want %d", v.Type(), TableType)
	}
}
