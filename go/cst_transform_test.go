package cfx

import (
	"testing"
)

func TestReplaceInsertAndRemoveAssignment(t *testing.T) {
	doc := mustParseCST(t, "# keep\na = 1 # inline\n\n[server]\n  host = \"old\"\n", ModeCfx)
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
	doc := mustParseCST(t, "first = \"one\"\nsecond = \"two\"\n", ModeCfx)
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
	doc := mustParseCST(t, "value = [1, 2,]\n", ModeCfx)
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
	if err := doc.UpdateTypeAssertion("value", "array"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value: array = [1, 3,]\n" {
		t.Fatalf("add assertion output: %q", got)
	}
	if err := doc.UpdateTypeAssertion("value", "ARRAY"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value: ARRAY = [1, 3,]\n" {
		t.Fatalf("update assertion output: %q", got)
	}
	if err := doc.RemoveTypeAssertion("value"); err != nil {
		t.Fatal(err)
	}
	if got := doc.String(); got != "value = [1, 3,]\n" {
		t.Fatalf("remove assertion output: %q", got)
	}
}

func TestSectionEditsPreserveStandaloneTrivia(t *testing.T) {
	doc := mustParseCST(t, "root = value\n\n# keep this comment\n", ModeConf)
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
	doc := mustParseCST(t, "value = old # keep\nempty = # old comment\n", ModeConf)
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
	doc := mustParseCST(t, "[server]\nhost = \"localhost\"\n[server.tls]\ncert = \"cert\"\n[other]\nvalue = 1\n", ModeCfx)
	if err := doc.InsertAssignment("server.port", Int{I: 443}); err != nil {
		t.Fatal(err)
	}
	want := "[server]\nhost = \"localhost\"\nport = 443\n[server.tls]\ncert = \"cert\"\n[other]\nvalue = 1\n"
	if got := doc.String(); got != want {
		t.Fatalf("nested section insertion: got %q, want %q", got, want)
	}
}

func TestEditRejectsDuplicateAndUnrepresentableOperations(t *testing.T) {
	doc := mustParseCST(t, "value = 1\n", ModeCfx)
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
