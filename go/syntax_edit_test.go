package cfx

import (
	"errors"
	"strings"
	"testing"
)

func TestReplaceInsertAndRemoveAssignment(t *testing.T) {
	doc := mustParseSyntax(t, "# keep\na = 1 # inline\n\n[server]\n  host = \"old\"\n", ModeCfx)
	if err := doc.ReplaceScalar("server.host", String{S: "new"}); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "# keep\na = 1 # inline\n\n[server]\n  host = \"new\"\n" {
		t.Fatalf("replace changed unrelated source: %q", got)
	}
	if err := doc.InsertAssignment("server.port", Int{I: 42}); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "# keep\na = 1 # inline\n\n[server]\n  host = \"new\"\n  port = 42\n" {
		t.Fatalf("insert output: %q", got)
	}
	if err := doc.RemoveAssignment("server.host"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "# keep\na = 1 # inline\n\n[server]\n  port = 42\n" {
		t.Fatalf("remove output: %q", got)
	}
}

func TestNoOpAndStableNodeIdentity(t *testing.T) {
	doc := mustParseSyntax(t, "first = \"one\"\nsecond = \"two\"\n", ModeCfx)
	first, err := doc.Lookup("first")
	if err != nil {
		t.Fatal(err)
	}
	id := first.ID
	if err := doc.ReplaceScalar("first", String{S: "one"}); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "first = \"one\"\nsecond = \"two\"\n" {
		t.Fatalf("equal replacement changed source: %q", got)
	}
	if err := doc.ReplaceScalar("second", String{S: "updated"}); err != nil {
		t.Fatal(err)
	}
	if got := doc.Node(id); got == nil || got.Text() != "first = \"one\"\n" {
		t.Fatalf("unchanged node identity was not retained: %#v", got)
	}
}

func TestArrayAndTypeAssertionEdits(t *testing.T) {
	doc := mustParseSyntax(t, "value = [1, 2,]\n", ModeCfx)
	if err := doc.AppendArrayElement("value", Int{I: 3}); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value = [1, 2, 3,]\n" {
		t.Fatalf("append output: %q", got)
	}
	if err := doc.RemoveArrayElement("value", 1); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value = [1, 3,]\n" {
		t.Fatalf("remove element output: %q", got)
	}
	if err := doc.SetAssertion("value", "array"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value: array = [1, 3,]\n" {
		t.Fatalf("add assertion output: %q", got)
	}
	if err := doc.SetAssertion("value", "ARRAY"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value: ARRAY = [1, 3,]\n" {
		t.Fatalf("update assertion output: %q", got)
	}
	if err := doc.RemoveAssertion("value"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value = [1, 3,]\n" {
		t.Fatalf("remove assertion output: %q", got)
	}
}

func TestAppendArrayElementUsesClosingLineLayout(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   string
	}{
		{"value = [\n  1, 2,]\n", "value = [\n  1, 2, 3,]\n"},
		{"value = [\n  1, 2]\n", "value = [\n  1, 2, 3]\n"},
		{"value = [1,\n  2\n]\n", "value = [1,\n  2,\n  3\n]\n"},
	} {
		doc := mustParseSyntax(t, tc.source, ModeCfx)
		if err := doc.AppendArrayElement("value", 3); err != nil {
			t.Fatalf("append to %q: %v", tc.source, err)
		}
		if got := doc.String(); got != tc.want {
			t.Errorf("append to %q = %q, want %q", tc.source, got, tc.want)
		}
	}
}

func TestInvalidEditOmitsCandidateSource(t *testing.T) {
	const source = "label = \"sample-setting\"\nvalue: int = 1\n"
	doc := mustParseSyntax(t, source, ModeCfx)
	err := doc.ReplaceScalar("value", "text")
	structured := requireErrorCategory(t, err, ErrorCategoryInvalidEditOperation)
	requireErrorCategory(t, structured.Unwrap(), ErrorCategoryTypeAssertionMismatch)
	if strings.Contains(err.Error(), "sample-setting") || strings.Contains(structured.Message, "sample-setting") {
		t.Fatal("edit diagnostic includes source from an unrelated assignment")
	}
	if doc.String() != source {
		t.Fatal("failed edit changed the source")
	}
}

func TestArrayOfTablesEntryEditsPreserveBoundaries(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n", ModeCfx)
	if err := doc.AppendArrayTableEntry("products", map[string]any{"name": "Nail"}); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n"; got != want {
		t.Fatalf("append array entry: got %q, want %q", got, want)
	}
	if err := doc.RemoveArrayTableEntry("products", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "[[products]]\nname = \"Nail\"\n"; got != want {
		t.Fatalf("remove first array entry: got %q, want %q", got, want)
	}
	if got, ok := doc.Value("products[0].name"); !ok || got != (String{S: "Nail"}) {
		t.Fatalf("entry after removal = (%v, %v)", got, ok)
	}
}

func TestNestedArrayOfTablesEntryRemovalPreservesSiblingScopes(t *testing.T) {
	source := "[[groups]]\nname = \"First\"\n[[groups.items]]\nvalue = 1\n---\nvalue = 2\n[[groups]]\nname = \"Second\"\n[[groups.items]]\nvalue = 3\n"
	doc := mustParseSyntax(t, source, ModeCfx)
	if err := doc.RemoveArrayTableEntry("groups[0].items", 0); err != nil {
		t.Fatal(err)
	}
	firstRemaining := "[[groups]]\nname = \"First\"\n[[groups.items]]\nvalue = 2\n[[groups]]\nname = \"Second\"\n[[groups.items]]\nvalue = 3\n"
	if got := doc.String(); got != firstRemaining {
		t.Fatalf("nested entry removal: got %q, want %q", got, firstRemaining)
	}
	if err := doc.RemoveArrayTableEntry("groups", 0); err != nil {
		t.Fatal(err)
	}
	want := "[[groups]]\nname = \"Second\"\n[[groups.items]]\nvalue = 3\n"
	if got := doc.String(); got != want {
		t.Fatalf("outer entry removal: got %q, want %q", got, want)
	}
}

func TestArrayOfTablesEntryPathsAndTrivia(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\r\nname = \"Hammer\"\r\n# keep between entries\r\n---\r\nname = \"Nail\"", ModeCfx)
	if err := doc.InsertAssignment("products[1].price", Int{I: 5}); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "[[products]]\r\nname = \"Hammer\"\r\n# keep between entries\r\n---\r\nname = \"Nail\"\r\nprice = 5\r\n"; got != want {
		t.Fatalf("indexed entry insertion: got %q, want %q", got, want)
	}
	if err := doc.RemoveArrayTableEntry("products", 0); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "[[products]]\r\n# keep between entries\r\nname = \"Nail\"\r\nprice = 5\r\n"; got != want {
		t.Fatalf("entry removal with trivia: got %q, want %q", got, want)
	}
}

func TestAppendArrayTableEntryAfterNestedScope(t *testing.T) {
	source := "[[groups]]\nname = \"First\"\n[[groups.items]]\nvalue = 1\n[[groups]]\nname = \"Second\"\n"
	doc := mustParseSyntax(t, source, ModeCfx)
	if err := doc.AppendArrayTableEntry("groups", map[string]any{"name": "Third"}); err != nil {
		t.Fatal(err)
	}
	want := "[[groups]]\nname = \"First\"\n[[groups.items]]\nvalue = 1\n[[groups]]\nname = \"Second\"\n---\nname = \"Third\"\n"
	if got := doc.String(); got != want {
		t.Fatalf("append after nested scope: got %q, want %q", got, want)
	}
}

func TestRemoveMiddleArrayEntryKeepsNeighbors(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"A\"\n---\nname = \"B\"\n---\nname = \"C\"\n", ModeCfx)
	if err := doc.RemoveArrayTableEntry("products", 1); err != nil {
		t.Fatal(err)
	}
	want := "[[products]]\nname = \"A\"\n---\nname = \"C\"\n"
	if got := doc.String(); got != want {
		t.Fatalf("remove middle entry: got %q, want %q", got, want)
	}
	if got, ok := doc.Value("products[1].name"); !ok || got != (String{S: "C"}) {
		t.Fatalf("remaining entries = (%v, %v)", got, ok)
	}
}

func TestArrayEntryEditsRejectMalformedPaths(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n", ModeCfx)
	if err := doc.AppendArrayTableEntry("products[]", map[string]any{"name": "Nail"}); err == nil {
		t.Fatal("AppendArrayTableEntry accepted a malformed path")
	}
	if err := doc.RemoveArrayTableEntry("products[-1]", 0); err == nil {
		t.Fatal("RemoveArrayTableEntry accepted a malformed path")
	}
}

func TestSectionEditsPreserveStandaloneTrivia(t *testing.T) {
	doc := mustParseSyntax(t, "root = value\n\n# keep this comment\n", ModeConf)
	if err := doc.CreateSection("server"); err != nil {
		t.Fatal(err)
	}
	if err := doc.InsertAssignment("server.host", String{S: "localhost"}); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "root = value\n\n# keep this comment\n[server]\nhost = localhost\n" {
		t.Fatalf("section insertion output: %q", got)
	}
	if err := doc.RemoveSection("server"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "root = value\n\n# keep this comment\n" {
		t.Fatalf("section removal output: %q", got)
	}
}

func TestConfMarkerEditsRemainRawValues(t *testing.T) {
	doc := mustParseSyntax(t, "value = old # keep\nempty = # old comment\n", ModeConf)
	if err := doc.ReplaceScalar("value", String{S: "#new"}); err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceScalar("empty", String{S: "#replacement"}); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "value =#new # keep\nempty =#replacement # old comment\n"; got != want {
		t.Fatalf("CONF marker replacement: got %q, want %q", got, want)
	}
	if got, ok := doc.Value("value"); !ok || got != (String{S: "#new"}) {
		t.Fatalf("replacement value = %#v (ok=%v)", got, ok)
	}
	if err := doc.InsertAssignment("inserted", String{S: "#raw"}); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "value =#new # keep\nempty =#replacement # old comment\ninserted=#raw\n"; got != want {
		t.Fatalf("CONF marker insertion: got %q, want %q", got, want)
	}
}

func TestNestedSectionInsertionPoint(t *testing.T) {
	doc := mustParseSyntax(t, "[server]\nhost = \"localhost\"\n[server.tls]\ncert = \"cert\"\n[other]\nvalue = 1\n", ModeCfx)
	if err := doc.InsertAssignment("server.port", Int{I: 443}); err != nil {
		t.Fatal(err)
	}
	want := "[server]\nhost = \"localhost\"\nport = 443\n[server.tls]\ncert = \"cert\"\n[other]\nvalue = 1\n"
	if got := doc.String(); got != want {
		t.Fatalf("nested section insertion: got %q, want %q", got, want)
	}
}

func TestEditRejectsDuplicateAndUnrepresentableOperations(t *testing.T) {
	doc := mustParseSyntax(t, "value = 1\n", ModeCfx)
	if err := doc.InsertAssignment("value", Int{I: 2}); err == nil {
		t.Fatal("expected duplicate assignment error")
	}
	if err := doc.ReplaceScalar("value", Array{V: []Value{Int{I: 2}}}); err == nil {
		t.Fatal("expected scalar replacement error")
	}
	if err := doc.RemoveArrayElement("value", 0); err == nil {
		t.Fatal("expected non-array removal error")
	}
}

func TestEditFormattingHonorsConfiguredLimits(t *testing.T) {
	const original = "a = 1\n"
	doc, err := ParseSyntaxBytes([]byte(original), Options{
		Mode:             ModeCfx,
		MaxNestingDepth:  1,
		MaxArrayElements: 2,
		MaxStringBytes:   4,
		MaxKeyBytes:      2,
	})
	if err != nil {
		t.Fatal(err)
	}

	nested := Array{V: []Value{Array{V: []Value{Int{I: 1}}}}}
	if err := doc.InsertAssignment("n", nested); err == nil {
		t.Fatal("expected nesting-depth resource limit")
	} else {
		requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	}
	if got := doc.String(); got != original {
		t.Fatalf("nesting failure published output: %q", got)
	}

	tooMany := Array{V: []Value{Int{I: 1}, Int{I: 2}, Int{I: 3}}}
	if err := doc.InsertAssignment("m", tooMany); err == nil {
		t.Fatal("expected array-elements resource limit")
	} else {
		requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	}
	if got := doc.String(); got != original {
		t.Fatalf("array failure published output: %q", got)
	}

	if err := doc.InsertAssignment("s", String{S: "abcde"}); err == nil {
		t.Fatal("expected string-bytes resource limit")
	} else {
		requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	}
	if got := doc.String(); got != original {
		t.Fatalf("string failure published output: %q", got)
	}

	if err := doc.InsertAssignment("tool", Int{I: 1}); err == nil {
		t.Fatal("expected key-bytes resource limit")
	} else {
		requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	}
	if got := doc.String(); got != original {
		t.Fatalf("key failure published output: %q", got)
	}

	// A single container level remains within MaxNestingDepth=1.
	// Key budget is 2 decoded bytes total ("a" + "b").
	if err := doc.InsertAssignment("b", Array{V: []Value{Int{I: 1}, Int{I: 2}}}); err != nil {
		t.Fatalf("allowed nested value: %v", err)
	}
	if got, want := doc.String(), "a = 1\nb = [1, 2]\n"; got != want {
		t.Fatalf("allowed edit: got %q, want %q", got, want)
	}
}

func TestEditOutputLimitFailsAtomically(t *testing.T) {
	const original = "a = 1\n"
	doc, err := ParseSyntaxBytes([]byte(original), Options{
		Mode:           ModeCfx,
		MaxOutputBytes: int64(len(original)),
	})
	if err != nil {
		t.Fatal(err)
	}
	before := doc.String()
	if err := doc.InsertAssignment("b", Int{I: 2}); err == nil {
		t.Fatal("expected output-bytes resource limit")
	} else {
		requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	}
	if got := doc.String(); got != before {
		t.Fatalf("output-limit failure published candidate: got %q, want %q", got, before)
	}
	if _, err := doc.Lookup("b"); err == nil {
		t.Fatal("output-limit failure must not install the new assignment")
	}
	// Replace that does not grow past the limit still succeeds.
	if err := doc.ReplaceScalar("a", Int{I: 9}); err != nil {
		t.Fatal(err)
	}
	if got, want := doc.String(), "a = 9\n"; got != want {
		t.Fatalf("in-limit replace: got %q, want %q", got, want)
	}
}

func TestRemoveAssertionKeepsInterstitialComments(t *testing.T) {
	const original = "value /* before */ : /* mid */ string /* after */ = \"x\"\n"
	doc := mustParseSyntax(t, original, ModeCfx)
	if err := doc.RemoveAssertion("value"); err != nil {
		t.Fatal(err)
	}
	got := doc.String()
	if strings.Contains(got, ":") {
		t.Fatalf("assertion colon remained: %q", got)
	}
	if strings.Contains(got, "string") {
		t.Fatalf("assertion name remained: %q", got)
	}
	if !strings.Contains(got, "/* before */") || !strings.Contains(got, "/* mid */") {
		t.Fatalf("interstitial comments were dropped: %q", got)
	}
	if !strings.Contains(got, "/* after */") {
		t.Fatalf("trailing block comment after assertion was dropped: %q", got)
	}
	if got, ok := doc.Value("value"); !ok || got != (String{S: "x"}) {
		t.Fatalf("value after assertion removal: %#v (ok=%v)", got, ok)
	}
	// No-comment form still collapses cleanly to a single separator space.
	plain := mustParseSyntax(t, "port: INT = 8080\n", ModeCfx)
	if err := plain.RemoveAssertion("port"); err != nil {
		t.Fatal(err)
	}
	if got, want := plain.String(), "port = 8080\n"; got != want {
		t.Fatalf("plain assertion removal: got %q, want %q", got, want)
	}
}

func TestEditResourceLimitErrorIsStructured(t *testing.T) {
	doc, err := ParseSyntaxBytes([]byte("a = 1\n"), Options{Mode: ModeCfx, MaxStringBytes: 1})
	if err != nil {
		t.Fatal(err)
	}
	err = doc.ReplaceScalar("a", String{S: "xy"})
	var structured *Error
	if err == nil || !errors.As(err, &structured) {
		t.Fatalf("error = %v, want structured resource-limit", err)
	}
	if structured.Category != ErrorCategoryResourceLimit {
		t.Fatalf("category = %q, want %q", structured.Category, ErrorCategoryResourceLimit)
	}
	if structured.Message == "" {
		t.Fatal("resource-limit message must be non-empty")
	}
}
