package config

import (
	"math"
	"strings"
	"testing"

	"github.com/nathansandev/cfx/cfxq/query"
)

func TestEncodeCanonicalConfAndIni(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"host": query.String("localhost"),
		"server": query.Object(map[string]query.Value{
			"name": query.String("app"),
		}),
	})
	conf, err := EncodeCanonical(v, OutputConf, nil, Limits{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), "host = localhost") {
		t.Fatalf("conf = %q", conf)
	}
	if !strings.Contains(string(conf), "[server]") {
		t.Fatalf("conf missing section: %q", conf)
	}
	ini, err := EncodeCanonical(v, OutputIni, nil, Limits{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ini), "host = localhost") {
		t.Fatalf("ini = %q", ini)
	}
}

func TestEncodeCanonicalCfxTyped(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"port":    query.Integer(8080),
		"enabled": query.Boolean(true),
		"name":    query.String("demo"),
	})
	data, err := EncodeCanonical(v, OutputCfx, nil, Limits{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "port = 8080") || !strings.Contains(text, "enabled = true") {
		t.Fatalf("cfx = %q", text)
	}
	// Reparse and confirm typed values survive canonical round-trip.
	doc, err := ParseBytes(data, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Root.Object["port"].Number.Int != 8080 {
		t.Fatalf("round-trip port = %#v", doc.Root.Object["port"])
	}
}

func TestCheckRepresentableRejectsTypedConfIni(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"port": query.Integer(8080),
	})
	for _, format := range []OutputFormat{OutputConf, OutputIni} {
		err := CheckRepresentable(v, format, nil, 1)
		e, ok := AsError(err)
		if !ok || e.Kind != KindRepresentability {
			t.Fatalf("%s err = %v", format, err)
		}
		if e.Index != 1 || e.Target != format.String() {
			t.Fatalf("meta = %#v", e)
		}
		if !strings.Contains(e.Message, "tostring") {
			t.Fatalf("message = %q, want tostring guidance", e.Message)
		}
	}
	// Explicit string conversion makes CONF representable.
	asString := query.Object(map[string]query.Value{
		"port": query.String("8080"),
	})
	if err := CheckRepresentable(asString, OutputConf, nil, 0); err != nil {
		t.Fatal(err)
	}
}

func TestCheckRepresentableRejectsScalarRoot(t *testing.T) {
	err := CheckRepresentable(query.String("x"), OutputConf, nil, 0)
	if err == nil {
		t.Fatal("scalar root must fail")
	}
}

func TestCheckRepresentableRejectsNestedSections(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"a": query.Object(map[string]query.Value{
			"b": query.Object(map[string]query.Value{
				"c": query.String("x"),
			}),
		}),
	})
	if err := CheckRepresentable(v, OutputConf, nil, 0); err == nil {
		t.Fatal("nested sections must fail for CONF")
	}
}

func TestCheckRepresentableRejectsAssertionsOnConf(t *testing.T) {
	v := query.Object(map[string]query.Value{"a": query.String("b")})
	err := CheckRepresentable(v, OutputConf, map[string]string{"a": "string"}, 0)
	if err == nil {
		t.Fatal("expected assertion rejection")
	}
}

func TestCheckRepresentableNonFiniteFloat(t *testing.T) {
	v := query.Object(map[string]query.Value{
		"x": query.Float(math.Inf(1)),
	})
	err := CheckRepresentable(v, OutputCfx, nil, 0)
	if err == nil {
		t.Fatal("non-finite must fail")
	}
}

func TestEncodeDocumentPreservesCfxAssertions(t *testing.T) {
	src := "count: INT = 3\n"
	doc, err := ParseString(src, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := EncodeDocument(doc, OutputCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "count:int = 3") {
		t.Fatalf("encoded = %q", data)
	}
	// CONF output rejects remaining typed CFX values.
	_, err = EncodeDocument(doc, OutputConf, Limits{})
	if err == nil {
		t.Fatal("typed CFX root must not encode as CONF")
	}
}

func TestEncodeCrossModeConfToIni(t *testing.T) {
	doc, err := ParseString("host = localhost\n", ModeConf, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := EncodeDocument(doc, OutputIni, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "host = localhost") {
		t.Fatalf("ini = %q", data)
	}
}

func TestLosslessBoundaryCanonicalNotIdentity(t *testing.T) {
	// Canonical output may reorder keys and drop comments; it is not lossless.
	src := "# keep\nz = 1\na = 2\n"
	doc, err := ParseString(src, ModeCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	data, err := EncodeDocument(doc, OutputCfx, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "# keep") {
		t.Fatalf("canonical must not preserve comments: %q", text)
	}
	// Sorted keys: a before z.
	ai := strings.Index(text, "a =")
	zi := strings.Index(text, "z =")
	if ai < 0 || zi < 0 || ai > zi {
		t.Fatalf("expected sorted keys in %q", text)
	}
}

func TestCanonicalOutputSemanticallyRoundTripsEveryMode(t *testing.T) {
	cases := []struct {
		mode   Mode
		format OutputFormat
		source string
	}{
		{ModeConf, OutputConf, "name = demo\n[server]\nhost = localhost\n"},
		{ModeIni, OutputIni, "name = demo\n[server]\nhost = localhost\n"},
		{ModeCfx, OutputCfx, "name = \"demo\"\nport = 8080\nitems = [1, 2]\n[server]\nhost = \"localhost\"\n"},
	}
	for _, tc := range cases {
		t.Run(tc.mode.String(), func(t *testing.T) {
			before, err := ParseString(tc.source, tc.mode, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			canonical, err := EncodeDocument(before, tc.format, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			after, err := ParseBytes(canonical, tc.mode, Limits{})
			if err != nil {
				t.Fatalf("canonical output did not parse: %v; output=%q", err, canonical)
			}
			if !query.Equal(before.Root, after.Root) {
				t.Fatalf("semantic value changed: before=%#v after=%#v", before.Root, after.Root)
			}
			if tc.mode == ModeCfx && !equalStringMaps(before.Assertions, after.Assertions) {
				t.Fatalf("assertions changed: before=%#v after=%#v", before.Assertions, after.Assertions)
			}
		})
	}
}
