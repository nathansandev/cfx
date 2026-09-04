package cfx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCSTOwnsInputAndRendersIdentity(t *testing.T) {
	cases := []struct {
		name string
		mode Mode
		src  []byte
	}{
		{name: "conf", mode: ModeConf, src: []byte("  # comment\r\nkey = value\r\n")},
		{name: "ini", mode: ModeIni, src: []byte("; comment\nkey = \"value\"\n")},
		{name: "cfx", mode: ModeCfx, src: []byte("/* comment */\nkey = [1, 2,]\n")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			original := append([]byte(nil), tc.src...)
			doc, err := ParseCST(tc.src, Options{Mode: tc.mode})
			if err != nil {
				t.Fatal(err)
			}
			tc.src[0] = 'X'
			if got := doc.Source(); !bytes.Equal(got, original) {
				t.Fatalf("owned source = %q, want %q", got, original)
			}
			if got := doc.String(); got != string(original) {
				t.Fatalf("String() = %q, want %q", got, original)
			}
			got, err := doc.Render()
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, original) {
				t.Fatalf("Render() = %q, want %q", got, original)
			}
		})
	}
}

func TestCSTSnapshotsAreIndependent(t *testing.T) {
	doc := mustParseCST(t, "key = \"value\"\n", ModeCfx)
	source := doc.Source()
	source[0] = 'X'
	if got := doc.Source(); got[0] != 'k' {
		t.Fatalf("Source returned a mutable document buffer: %q", got)
	}
	tokens := doc.Tokens()
	if len(tokens) == 0 {
		t.Fatal("Tokens returned no tokens")
	}
	tokens[0].Text = "changed"
	if got := doc.Tokens()[0].Text; got == "changed" {
		t.Fatal("Tokens returned a mutable document snapshot")
	}
	if doc.Source()[0] != 'k' {
		t.Fatal("Source did not preserve the owned-copy behavior")
	}
}

func TestCSTTokensIncludeTriviaAndEOF(t *testing.T) {
	doc := mustParseCST(t, "# keep\nkey = value\n", ModeConf)
	tokens := doc.Tokens()
	var comment, newline, eof bool
	for _, token := range tokens {
		switch token.Kind {
		case CSTTokenComment:
			comment = true
		case CSTTokenNewline:
			newline = true
		case CSTTokenEOF:
			eof = true
			if token.Start != len(doc.Source()) || token.End != len(doc.Source()) {
				t.Fatalf("EOF range = %d:%d", token.Start, token.End)
			}
		}
	}
	if !comment || !newline || !eof {
		t.Fatalf("tokens omitted retained trivia: comment=%v newline=%v eof=%v", comment, newline, eof)
	}
}

func TestCSTNodeTreeLookupAndParents(t *testing.T) {
	doc := mustParseCST(t, "root = { key = 1 }\n", ModeCfx)
	root := doc.Root()
	if root == nil || root.Kind != CSTNodeDocument || root.Parent() != nil {
		t.Fatalf("document root = %#v", root)
	}
	assignment, err := doc.Lookup("root")
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Kind != CSTNodeAssignment || !assignment.IsValue() {
		t.Fatalf("assignment = %#v", assignment)
	}
	if got := assignment.Text(); got != "root = { key = 1 }\n" {
		t.Fatalf("assignment text = %q", got)
	}
	if parent := assignment.Parent(); parent == nil || parent.ID != root.ID {
		t.Fatalf("assignment parent = %#v, want document root", parent)
	}
	if got := doc.Node(assignment.ID); got == nil || got.Kind != CSTNodeAssignment {
		t.Fatalf("Node(%d) = %#v", assignment.ID, got)
	}
	byPath, err := doc.LookupPath([]string{"root"})
	if err != nil || byPath.ID != assignment.ID {
		t.Fatalf("LookupPath = %#v, err=%v", byPath, err)
	}
	value, ok := assignment.Value()
	if !ok {
		t.Fatal("assignment has no semantic value")
	}
	if _, ok := value.(TableValue); !ok {
		t.Fatalf("assignment value = %T, want TableValue", value)
	}

	var inline, entry, key *CSTNode
	for _, child := range assignment.Children() {
		if child.Kind == CSTNodeInlineTable {
			inline = child
		}
	}
	if inline == nil {
		t.Fatal("inline-table node is missing")
	}
	for _, child := range inline.Children() {
		if child.Kind == CSTNodeTableEntry {
			entry = child
			break
		}
	}
	if entry == nil {
		t.Fatal("table-entry node is missing")
	}
	for _, child := range entry.Children() {
		if child.Kind == CSTNodeKey {
			key = child
			break
		}
	}
	if key == nil {
		t.Fatal("table-entry key node is missing")
	}
	if parent := key.Parent(); parent == nil || parent.ID != entry.ID {
		t.Fatalf("key parent = %#v, want table entry", parent)
	}
	if len(doc.Nodes()) == 0 {
		t.Fatal("Nodes returned no top-level nodes")
	}
}

func TestCSTNodeAssertionMetadata(t *testing.T) {
	doc := mustParseCST(t, "port: INT = 8080\n", ModeCfx)
	node, err := doc.Lookup("port")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := node.AssertionName(); !ok || got != "int" {
		t.Fatalf("AssertionName() = (%q, %v)", got, ok)
	}
	var assertion bool
	for _, child := range node.Children() {
		if child.Kind == CSTNodeAssertion {
			assertion = true
		}
	}
	if !assertion {
		t.Fatal("assignment has no assertion node")
	}
}

func TestParseCSTFileResolvesModeAndFilename(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name     string
		filename string
		source   string
		wantMode Mode
	}{
		{name: "conf", filename: "app.conf", source: "name = value\n", wantMode: ModeConf},
		{name: "ini case insensitive", filename: "app.INI", source: "name = value\n", wantMode: ModeIni},
		{name: "cfx case insensitive", filename: "app.CFX", source: "name = \"value\"\n", wantMode: ModeCfx},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.filename)
			if err := os.WriteFile(path, []byte(tc.source), 0644); err != nil {
				t.Fatal(err)
			}
			doc, err := ParseCSTFile(path, Options{Mode: ModeAuto})
			if err != nil {
				t.Fatal(err)
			}
			if doc.Mode() != tc.wantMode || doc.Filename() != path {
				t.Fatalf("file context = mode %v, filename %q", doc.Mode(), doc.Filename())
			}
		})
	}

	for _, filename := range []string{"app.txt", "app", "app.conf.bak"} {
		t.Run("reject "+filename, func(t *testing.T) {
			if _, err := ParseCSTFile(filepath.Join(dir, filename), Options{Mode: ModeAuto}); err == nil {
				t.Fatal("expected invalid mode")
			} else {
				requireErrorCategory(t, err, ErrorCategoryInvalidMode)
			}
		})
	}

	explicitPath := filepath.Join(dir, "explicit.conf")
	if err := os.WriteFile(explicitPath, []byte("items = [1]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseCSTFile(explicitPath, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode() != ModeCfx {
		t.Fatalf("explicit mode = %v, want %v", doc.Mode(), ModeCfx)
	}
}

func TestCSTRenderToReportsShortWrite(t *testing.T) {
	doc := mustParseCST(t, "key = value\n", ModeConf)
	var structured *Error
	err := doc.RenderTo(shortCSTWriter{})
	if !errors.As(err, &structured) || structured.Category != ErrorCategoryIOFailure || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("RenderTo error = %#v", err)
	}
}

type shortCSTWriter struct{}

func (shortCSTWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	return len(data) - 1, nil
}

func TestParseCSTReportsValidationPosition(t *testing.T) {
	_, err := ParseCST([]byte("é = value"), Options{Mode: ModeConf})
	structured := requireErrorCategory(t, err, ErrorCategoryInvalidKey)
	if !structured.OffsetValid || structured.Offset != 0 || structured.Line != 1 || structured.Column != 1 || structured.Position == nil {
		t.Fatalf("positioned error = %#v", structured)
	}
}
