package query

import (
	"math"
	"strings"
	"testing"
)

func fixture() Value {
	return Object(map[string]Value{
		"name":         String("Ada"),
		"enabled":      Boolean(true),
		"items":        Array(Object(map[string]Value{"n": Integer(3)}), Object(map[string]Value{"n": Integer(1)}), Object(map[string]Value{"n": Integer(2)})),
		"display name": String("value"),
		"nil":          Null(),
	})
}

func run(t *testing.T, src string, input Value) []Value {
	t.Helper()
	got, err := Evaluate(src, input, Limits{})
	if err != nil {
		t.Fatalf("Evaluate(%q): %v", src, err)
	}
	return got
}

func TestGeneratorAndPathEvaluation(t *testing.T) {
	input := fixture()
	cases := []struct {
		name, query string
		want        []Value
	}{
		{"identity", ".", []Value{input}},
		{"nested and quoted key", `.items[1].n, .["display name"]`, []Value{Integer(1), String("value")}},
		{"array iteration", `.items[].n`, []Value{Integer(3), Integer(1), Integer(2)}},
		{"pipe", `.items[] | .n`, []Value{Integer(3), Integer(1), Integer(2)}},
		{"constructor", `{name, answer: 40 + 2}`, []Value{Object(map[string]Value{"name": String("Ada"), "answer": Integer(42)})}},
		{"array generator", `[(.name, .enabled)]`, []Value{Array(String("Ada"), Boolean(true))}},
		{"missing key", `.missing`, []Value{Null()}},
		{"out of range", `.items[99]`, []Value{Null()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := run(t, tc.query, input)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d values, want %d: %#v", len(got), len(tc.want), got)
			}
			for i := range got {
				if !Equal(got[i], tc.want[i]) {
					t.Errorf("value %d = %#v, want %#v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestCheckNestedPaths(t *testing.T) {
	allowed := []string{".", ".section", `.["section"]`, ".a | .b", "{name}", "keys"}
	for _, src := range allowed {
		p, err := Parse(src, Limits{})
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		if err := p.CheckNestedPaths(false); err != nil {
			t.Fatalf("CheckNestedPaths(false) rejected allowed query %q: %v", src, err)
		}
		if err := p.CheckNestedPaths(true); err != nil {
			t.Fatalf("CheckNestedPaths(true) rejected %q: %v", src, err)
		}
	}
	rejected := []string{".section.key", `.section["key"]`, ".a.b.c", ".items[0]", ".items[]", "map(.a.b)", "{nested: .a.b}"}
	for _, src := range rejected {
		p, err := Parse(src, Limits{})
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		if err := p.CheckNestedPaths(true); err != nil {
			t.Fatalf("CheckNestedPaths(true) rejected %q: %v", src, err)
		}
		err = p.CheckNestedPaths(false)
		if err == nil {
			t.Fatalf("CheckNestedPaths(false) accepted nested query %q", src)
		}
		qe, ok := err.(*Error)
		if !ok || qe.Kind != "evaluation" || !strings.Contains(qe.Message, "nested path lookup is not allowed") {
			t.Fatalf("CheckNestedPaths(%q) = %v", src, err)
		}
	}
}

func TestOperatorsAndBuiltins(t *testing.T) {
	input := fixture()
	cases := []struct {
		query string
		want  Value
	}{
		{`"a" + "b"`, String("ab")},
		{`[1, 2] + [3]`, Array(Integer(1), Integer(2), Integer(3))},
		{`{a: 1} + {a: 2, b: 3}`, Object(map[string]Value{"a": Integer(2), "b": Integer(3)})},
		{`2 < 3`, Boolean(true)},
		{`keys`, Array(String("display name"), String("enabled"), String("items"), String("name"), String("nil"))},
		{`length`, Integer(5)},
		{`type`, String("object")},
		{`has("items")`, Boolean(true)},
	}
	for _, tc := range cases {
		got := run(t, tc.query, input)
		if len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s = %#v, want %#v", tc.query, got, tc.want)
		}
	}
	got, err := Evaluate(`select(.enabled)`, input, Limits{})
	if err != nil || len(got) != 1 || !Equal(got[0], input) {
		t.Fatalf("select result = %#v, %v", got, err)
	}
	got, err = Evaluate(`empty`, input, Limits{})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty result = %#v, %v", got, err)
	}
	got, err = Evaluate(`tonumber`, String("-0.0"), Limits{})
	if err != nil || len(got) != 1 || !math.Signbit(got[0].Number.Float) {
		t.Fatalf("tonumber result = %#v, %v", got, err)
	}
	array := Array(Integer(3), Integer(1), Integer(2), Integer(1))
	for _, tc := range []struct {
		query string
		want  []Value
	}{{`sort`, []Value{Integer(1), Integer(1), Integer(2), Integer(3)}}, {`unique`, []Value{Integer(1), Integer(2), Integer(3)}}, {`reverse`, []Value{Array(Integer(1), Integer(2), Integer(1), Integer(3))}}, {`add`, []Value{Integer(7)}}} {
		got, err = Evaluate(tc.query, array, Limits{})
		if err != nil || len(got) != len(tc.want) {
			t.Errorf("%s = %#v, %v, want %#v", tc.query, got, err, tc.want)
			continue
		}
		for i := range got {
			if !Equal(got[i], tc.want[i]) {
				t.Errorf("%s result %d = %#v, want %#v", tc.query, i, got[i], tc.want[i])
			}
		}
	}
	got, err = Evaluate(`sort_by(.n)`, input.Object["items"], Limits{})
	if err != nil || len(got) != 1 || Compare(got[0].Array[0], Object(map[string]Value{"n": Integer(1)})) != 0 {
		t.Fatalf("sort_by result = %#v, %v", got, err)
	}
}

func TestNumericRulesAndOrdering(t *testing.T) {
	for _, tc := range []struct {
		value int64
		want  bool
	}{
		{0, true},
		{1 << 53, true},
		{(1 << 53) + 1, false},
		{-(1 << 53), true},
		{math.MinInt64, true},
		{math.MaxInt64, false},
		{(1 << 60) + 128, false},
		{(1 << 60) + 1, false},
	} {
		if got := exactFloatInteger(tc.value); got != tc.want {
			t.Errorf("exactFloatInteger(%d) = %t, want %t", tc.value, got, tc.want)
		}
	}
	for _, invalid := range []string{"01", "+1", "1.", ".1", "1e", "9223372036854775808", "1e9999", "1e-9999"} {
		if _, err := ParseNumber(invalid); err == nil {
			t.Errorf("ParseNumber(%q) unexpectedly succeeded", invalid)
		}
	}
	negZero, err := ParseNumber("-0.0")
	if err != nil || !math.Signbit(negZero.Number.Float) {
		t.Fatalf("negative zero not retained: %#v, %v", negZero, err)
	}
	if zero, err := ParseNumber("0e-9999"); err != nil || zero.Number.Float != 0 {
		t.Fatalf("zero exponent = %#v, %v", zero, err)
	}
	if Compare(Integer(9007199254740993), Float(9007199254740992)) <= 0 {
		t.Fatal("integer comparison rounded through binary64")
	}
	if _, err := Evaluate(`9223372036854775807 + 1`, Null(), Limits{}); err == nil {
		t.Fatal("expected integer overflow")
	}
	if _, err := Evaluate(`9007199254740993 + 0.0`, Null(), Limits{}); err == nil {
		t.Fatal("expected inexact mixed numeric promotion")
	}
	if _, err := Evaluate(`tonumber`, String(" 1"), Limits{}); err == nil {
		t.Fatal("tonumber accepted surrounding whitespace")
	}
}

func TestClosedGrammarAndDiagnosticSpans(t *testing.T) {
	for _, src := range []string{".a // 0", "if true then 1 else 2 end", ".a?", "foo", "foo()", "keys()", "1 +", "[1,]", "{\"x\"}", "1 < 2 < 3", ".a trailing"} {
		if _, err := Parse(src, Limits{}); err == nil {
			t.Errorf("Parse(%q) unexpectedly succeeded", src)
		}
	}
	_, err := Parse(".a\n| @", Limits{})
	qerr, ok := err.(*Error)
	if !ok {
		t.Fatalf("error type = %T", err)
	}
	if qerr.Span.Line != 2 || qerr.Span.Column != 3 || !strings.HasPrefix(err.Error(), "cfxq: parse at byte ") {
		t.Fatalf("diagnostic = %#v, %v", qerr, err)
	}
}

func TestLimitsAndLimitOverrides(t *testing.T) {
	if err := CheckInputBytes(3, Limits{InputBytes: 2}); err == nil {
		t.Fatal("expected input byte limit")
	}
	if err := CheckInputBytes(2, Limits{InputBytes: 2}); err != nil {
		t.Fatalf("input at byte limit rejected: %v", err)
	}
	if _, err := Parse(`.a`, Limits{QueryBytes: 2}); err != nil {
		t.Fatalf("query at byte limit rejected: %v", err)
	}
	if _, err := Parse(`(.a)`, Limits{ASTNodes: 1}); err == nil {
		t.Fatal("expected AST node limit")
	}
	if _, err := Evaluate(`.items[]`, fixture(), Limits{Results: 2}); err == nil {
		t.Fatal("expected generated result limit")
	}
	if _, err := Evaluate(`.items[]`, fixture(), Limits{VisitedElements: 2}); err == nil {
		t.Fatal("expected visited element limit")
	}
	if _, err := Evaluate(`.items[0]`, fixture(), Limits{PathSteps: 1}); err == nil {
		t.Fatal("expected path step limit")
	}
	if _, err := Parse(`.a`, Limits{QueryBytes: 1}); err == nil {
		t.Fatal("expected query byte limit")
	}
	if _, err := Parse(`((((.))))`, Limits{CallDepth: 2}); err == nil {
		t.Fatal("expected parser nesting limit")
	}
	if _, err := Evaluate(`"abc"`, Null(), Limits{StringBytes: 2}); err == nil {
		t.Fatal("expected string byte limit")
	}
	p, err := Parse(`.`, Limits{OutputBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.CheckOutput([]Value{String("too large")}); err == nil {
		t.Fatal("expected output byte limit")
	}
	if got, err := ParseLimitOverrides([]string{"results=12", "output-bytes=10"}); err != nil || got.Results != 12 || got.OutputBytes != 10 {
		t.Fatalf("override = %#v, %v", got, err)
	}
	for _, bad := range [][]string{{"results=0"}, {"results=1k"}, {"nope=1"}, {"results=1", "results=2"}, {"results=400001"}, {"results=+1"}} {
		if _, err := ParseLimitOverrides(bad); err == nil {
			t.Errorf("overrides %v unexpectedly succeeded", bad)
		}
	}
}

func TestStableValueOrderingAndStringOperations(t *testing.T) {
	objects := Array(Object(map[string]Value{"b": Integer(0)}), Object(map[string]Value{"a": Integer(9)}))
	got, err := Evaluate(`sort`, objects, Limits{})
	if err != nil || Compare(got[0], objects.Array[1]) != 0 {
		t.Fatalf("object sort order: %#v, %v", got, err)
	}
	got = run(t, `length`, String("é🙂"))
	if got[0].Number.Int != 2 {
		t.Fatalf("unicode length = %#v", got)
	}
	got = run(t, `reverse`, String("aé"))
	if got[0].String != "éa" {
		t.Fatalf("unicode reverse = %#v", got)
	}
}

func TestBuiltinBoundariesAndTypeErrors(t *testing.T) {
	if got := run(t, `keys`, Array(String("x"), String("y")))[0]; !Equal(got, Array(Integer(0), Integer(1))) {
		t.Fatalf("array keys = %#v", got)
	}
	for _, tc := range []struct {
		query string
		input Value
		want  Value
	}{{`tostring`, Integer(12), String("12")}, {`type`, Null(), String("null")}, {`has(1)`, Array(Null(), Null()), Boolean(true)}, {`reverse`, String("ab"), String("ba")}, {`length`, String("é🙂"), Integer(2)}, {`add`, Array(), Null()}} {
		got, err := Evaluate(tc.query, tc.input, Limits{})
		if err != nil || len(got) != 1 || !Equal(got[0], tc.want) {
			t.Errorf("%s on %#v = %#v, %v, want %#v", tc.query, tc.input, got, err, tc.want)
		}
	}
	for _, tc := range []struct {
		query string
		input Value
	}{{`keys`, Integer(1)}, {`length`, Boolean(true)}, {`sort`, Object(map[string]Value{})}, {`unique`, Null()}, {`add`, String("not an array")}, {`reverse`, Boolean(false)}, {`has("x")`, Array()}, {`has(0)`, Object(map[string]Value{})}, {`tonumber`, Boolean(true)}, {`map(.)`, String("not an array")}} {
		if _, err := Evaluate(tc.query, tc.input, Limits{}); err == nil {
			t.Errorf("%s on %#v unexpectedly succeeded", tc.query, tc.input)
		}
	}
	if _, err := Evaluate(`"a" + 1`, Null(), Limits{}); err == nil {
		t.Fatal("incompatible addition unexpectedly succeeded")
	}
}

func TestMapEvaluatesExpressionPerArrayElement(t *testing.T) {
	input := Array(
		Object(map[string]Value{"values": Array(Integer(1), Integer(2))}),
		Object(map[string]Value{"values": Array(Integer(3))}),
	)
	got, err := Evaluate(`map(.values[])`, input, Limits{})
	want := Array(Integer(1), Integer(2), Integer(3))
	if err != nil || len(got) != 1 || !Equal(got[0], want) {
		t.Fatalf("map(.values[]) = %#v, %v, want %#v", got, err, want)
	}

	got, err = Evaluate(`map(. + 1)`, Array(Integer(1), Integer(2)), Limits{})
	want = Array(Integer(2), Integer(3))
	if err != nil || len(got) != 1 || !Equal(got[0], want) {
		t.Fatalf("map(. + 1) = %#v, %v, want %#v", got, err, want)
	}
	if _, err = Evaluate(`map(.)`, Array(Integer(1), Integer(2)), Limits{VisitedElements: 1}); err == nil {
		t.Fatal("map did not charge visited elements")
	}
}

func TestTostringEnforcesStringBudget(t *testing.T) {
	input := Array(String("x"))
	if got, err := Evaluate(`tostring`, input, Limits{StringBytes: 5}); err != nil || len(got) != 1 || got[0].String != `["x"]` {
		t.Fatalf("tostring at string limit = %#v, %v", got, err)
	}
	if _, err := Evaluate(`tostring`, input, Limits{StringBytes: 4}); err == nil {
		t.Fatal("tostring exceeded the string budget")
	}
	large := Object(map[string]Value{"value": String(strings.Repeat("x", 1<<20))})
	if _, err := Evaluate(`tostring`, large, Limits{StringBytes: 32}); err == nil {
		t.Fatal("tostring accepted a value beyond the string budget")
	}
}

func FuzzParseAndEvaluate(f *testing.F) {
	for _, seed := range []string{".", `.items[] | .n`, `[1, 2, 3]`, `{name: "Ada"}`, `select(.enabled)`, `1 + 2`, `"bad\q"`, `1e-9999`, `if x then y end`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 4096 {
			return
		}
		p, err := Parse(src, Limits{QueryBytes: 4096, ASTNodes: 4096, CallDepth: 32, PathSteps: 32, Results: 4096, VisitedElements: 4096, StringBytes: 4096})
		if err == nil {
			_, _ = p.Evaluate(fixture())
		}
	})
}

func FuzzParseNumber(f *testing.F) {
	for _, seed := range []string{"0", "-0", "1", "-42", "1.25", "1e10", "01", "1e-9999", "9223372036854775808"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 1024 {
			return
		}
		_, _ = ParseNumber(s)
	})
}

func FuzzEvaluateBoundedValues(f *testing.F) {
	f.Add([]byte(".items[] | .value"), []byte("object array string number"))
	f.Add([]byte("keys"), []byte{0xff, 0x00, 0x7f})
	f.Add([]byte("sort_by(.score)"), []byte("score=1 score=2"))
	f.Fuzz(func(t *testing.T, src, data []byte) {
		if len(src) > 4096 || len(data) > 4096 {
			return
		}
		input := fuzzValue(data, 0)
		limits := Limits{
			QueryBytes:      4096,
			ASTNodes:        4096,
			CallDepth:       32,
			PathSteps:       32,
			Results:         256,
			VisitedElements: 4096,
			StringBytes:     4096,
			OutputBytes:     8192,
		}
		program, err := Parse(string(src), limits)
		if err != nil {
			return
		}
		_, _ = program.Evaluate(input)
	})
}

func fuzzValue(data []byte, depth int) Value {
	if len(data) == 0 {
		return Null()
	}
	kind := data[0] % 6
	rest := data[1:]
	if depth >= 3 {
		kind %= 4
	}
	switch kind {
	case 0:
		return Null()
	case 1:
		return Boolean(data[0]&1 != 0)
	case 2:
		return String(string(rest[:min(len(rest), 128)]))
	case 3:
		return Integer(int64(int8(data[0])))
	case 4:
		items := make([]Value, 0, min(len(rest), 8))
		for i := 0; i < len(rest) && i < 8; i++ {
			items = append(items, fuzzValue(rest[i:i+1], depth+1))
		}
		return Array(items...)
	default:
		object := make(map[string]Value)
		for i := 0; i+1 < len(rest) && i < 16; i += 2 {
			object[string([]byte{rest[i]})] = fuzzValue(rest[i+1:i+2], depth+1)
		}
		return Object(object)
	}
}
