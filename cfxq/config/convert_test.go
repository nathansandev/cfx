package config

import (
	"math"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/cfxq/query"
	cfx "github.com/nathansandev/cfx/go"
)

func TestAdaptConfStringsAndSections(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"host": cfx.String{S: "localhost"},
			"port": cfx.String{S: "8080"},
			"server": cfx.TableValue{T: cfx.Table{
				"name": cfx.String{S: "app"},
			}},
		},
	}
	adapted, err := Adapt(doc, ModeConf)
	if err != nil {
		t.Fatal(err)
	}
	if adapted.Mode != ModeConf {
		t.Fatalf("mode = %s", adapted.Mode)
	}
	root := adapted.Root
	if root.Kind != query.ObjectKind {
		t.Fatalf("root kind = %s", root.TypeName())
	}
	if got := root.Object["host"]; got.Kind != query.StringKind || got.String != "localhost" {
		t.Fatalf("host = %#v", got)
	}
	if got := root.Object["port"]; got.Kind != query.StringKind || got.String != "8080" {
		t.Fatalf("port = %#v (must remain string)", got)
	}
	section := root.Object["server"]
	if section.Kind != query.ObjectKind {
		t.Fatalf("server = %#v", section)
	}
	if got := section.Object["name"]; got.String != "app" {
		t.Fatalf("server.name = %#v", got)
	}
	keys := query.Keys(root)
	wantKeys := []string{"host", "port", "server"}
	if len(keys) != len(wantKeys) {
		t.Fatalf("keys = %v", keys)
	}
	for i := range wantKeys {
		if keys[i] != wantKeys[i] {
			t.Fatalf("keys = %v, want %v", keys, wantKeys)
		}
	}
	if adapted.Assertions != nil {
		t.Fatalf("CONF assertions = %#v", adapted.Assertions)
	}
}

func TestAdaptIniNestedSection(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"name": cfx.String{S: "demo"},
			"server": cfx.TableValue{T: cfx.Table{
				"host": cfx.String{S: "localhost"},
			}},
		},
	}
	adapted, err := Adapt(doc, ModeIni)
	if err != nil {
		t.Fatal(err)
	}
	server := adapted.Root.Object["server"]
	if server.Object["host"].String != "localhost" {
		t.Fatalf("ini section = %#v", server)
	}
	if !adapted.Mode.NestedPathAllowed() {
		t.Fatal("INI nested paths must be allowed")
	}
}

func TestAdaptCfxTypedValuesAndAssertions(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"count":   cfx.Int{I: -42},
			"ratio":   cfx.Float{F: 1.5},
			"enabled": cfx.Bool{B: true},
			"nothing": cfx.Null{},
			"items":   cfx.Array{V: []cfx.Value{cfx.Int{I: 1}, cfx.Int{I: 2}}},
			"settings": cfx.TableValue{T: cfx.Table{
				"debug": cfx.Bool{B: true},
			}},
		},
		Assertions: map[string]string{
			"count": "int",
		},
	}
	adapted, err := Adapt(doc, ModeCfx)
	if err != nil {
		t.Fatal(err)
	}
	root := adapted.Root.Object
	if n := root["count"]; !n.Number.Integer || n.Number.Int != -42 {
		t.Fatalf("count = %#v", n)
	}
	if n := root["ratio"]; n.Number.Integer || n.Number.Float != 1.5 {
		t.Fatalf("ratio = %#v", n)
	}
	if !root["enabled"].Bool {
		t.Fatal("enabled")
	}
	if root["nothing"].Kind != query.NullKind {
		t.Fatal("null")
	}
	if len(root["items"].Array) != 2 || root["items"].Array[0].Number.Int != 1 {
		t.Fatalf("items = %#v", root["items"])
	}
	if !root["settings"].Object["debug"].Bool {
		t.Fatal("settings.debug")
	}
	// Assertions stay out of the logical object.
	if _, ok := root["count:int"]; ok {
		t.Fatal("assertion leaked into object keys")
	}
	if adapted.Assertions["count"] != "int" {
		t.Fatalf("assertions = %#v", adapted.Assertions)
	}
}

func TestAdaptConfRejectsTypedValues(t *testing.T) {
	doc := &cfx.Config{Root: cfx.Table{"n": cfx.Int{I: 1}}}
	_, err := Adapt(doc, ModeConf)
	e, ok := AsError(err)
	if !ok || e.Kind != KindConformance {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(e.Message, "integer") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestAdaptConfRejectsNestedSections(t *testing.T) {
	doc := &cfx.Config{
		Root: cfx.Table{
			"a": cfx.TableValue{T: cfx.Table{
				"b": cfx.TableValue{T: cfx.Table{
					"c": cfx.String{S: "x"},
				}},
			}},
		},
	}
	_, err := Adapt(doc, ModeConf)
	if err == nil {
		t.Fatal("expected nested section error")
	}
}

func TestAdaptConfRejectsAssertions(t *testing.T) {
	doc := &cfx.Config{
		Root:       cfx.Table{"a": cfx.String{S: "b"}},
		Assertions: map[string]string{"a": "string"},
	}
	_, err := Adapt(doc, ModeConf)
	if err == nil {
		t.Fatal("expected assertion conformance error")
	}
}

func TestAdaptRejectsNonFiniteFloat(t *testing.T) {
	doc := &cfx.Config{Root: cfx.Table{"x": cfx.Float{F: math.NaN()}}}
	_, err := Adapt(doc, ModeCfx)
	if err == nil {
		t.Fatal("expected non-finite error")
	}
}

func TestExportRoundTripObject(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"name": query.String("demo"),
		"n":    query.Integer(3),
		"flag": query.Boolean(true),
		"arr":  query.Array(query.Integer(1), query.String("x")),
		"sub": query.Object(map[string]query.Value{
			"k": query.Null(),
		}),
	})
	doc, err := Export(v, map[string]string{"n": "int"})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := doc.Root.GetString("name"); !ok || got != "demo" {
		t.Fatalf("name = %q, %v", got, ok)
	}
	if got, ok := doc.Root.GetInt("n"); !ok || got != 3 {
		t.Fatalf("n = %d, %v", got, ok)
	}
	if doc.Assertions["n"] != "int" {
		t.Fatalf("assertions = %#v", doc.Assertions)
	}
	_, err = Export(query.Integer(1), nil)
	if err == nil {
		t.Fatal("scalar export must fail")
	}
}
