package cfx

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestParseSyntaxBytesOwnsInputAndRendersIdentity(t *testing.T) {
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
			doc, err := ParseSyntaxBytes(tc.src, Options{Mode: tc.mode})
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

func TestSyntaxSnapshotsAreIndependent(t *testing.T) {
	doc := mustParseSyntax(t, "key = \"value\"\n", ModeCfx)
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

func TestSyntaxTokensIncludeTriviaAndEOF(t *testing.T) {
	doc := mustParseSyntax(t, "# keep\nkey = value\n", ModeConf)
	tokens := doc.Tokens()
	var comment, newline, eof bool
	for _, token := range tokens {
		switch token.Kind {
		case SyntaxTokenComment:
			comment = true
		case SyntaxTokenNewline:
			newline = true
		case SyntaxTokenEOF:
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

func TestSyntaxDistinguishesHyphenPathComponentsFromNumericValues(t *testing.T) {
	const source = "-1.-2.example = -3.25\n"
	doc := mustParseSyntax(t, source, ModeCfx)
	tokens := nonTriviaTokens(doc.Tokens())
	wantText := []string{"-1", ".", "-2", ".", "example", "=", "-3.25", ""}
	wantKinds := []SyntaxTokenKind{SyntaxTokenBareKey, SyntaxTokenPunctuation, SyntaxTokenBareKey,
		SyntaxTokenPunctuation, SyntaxTokenBareKey, SyntaxTokenPunctuation, SyntaxTokenFloat, SyntaxTokenEOF}
	if len(tokens) != len(wantText) {
		t.Fatalf("tokens = %#v", tokens)
	}
	for i, tok := range tokens {
		if tok.Text != wantText[i] || tok.Kind != wantKinds[i] || tok.Text != source[tok.Start:tok.End] {
			t.Errorf("token %d = %#v; want %s %q", i, tok, wantKinds[i], wantText[i])
		}
	}
}

func TestSyntaxNodeTreeLookupAndParents(t *testing.T) {
	doc := mustParseSyntax(t, "root = { key = 1 }\n", ModeCfx)
	root := doc.Root()
	if root == nil || root.Kind != SyntaxNodeDocument || root.Parent() != nil {
		t.Fatalf("document root = %#v", root)
	}
	assignment, err := doc.Lookup("root")
	if err != nil {
		t.Fatal(err)
	}
	if assignment.Kind != SyntaxNodeAssignment || !assignment.IsValue() {
		t.Fatalf("assignment = %#v", assignment)
	}
	if got := assignment.Text(); got != "root = { key = 1 }\n" {
		t.Fatalf("assignment text = %q", got)
	}
	if parent := assignment.Parent(); parent == nil || parent.ID != root.ID {
		t.Fatalf("assignment parent = %#v, want document root", parent)
	}
	if got := doc.Node(assignment.ID); got == nil || got.Kind != SyntaxNodeAssignment {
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

	var inline, entry, key *SyntaxNode
	for _, child := range assignment.Children() {
		if child.Kind == SyntaxNodeInlineTable {
			inline = child
		}
	}
	if inline == nil {
		t.Fatal("inline-table node is missing")
	}
	for _, child := range inline.Children() {
		if child.Kind == SyntaxNodeTableEntry {
			entry = child
			break
		}
	}
	if entry == nil {
		t.Fatal("table-entry node is missing")
	}
	for _, child := range entry.Children() {
		if child.Kind == SyntaxNodeKey {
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

func TestSyntaxNodeAssertionMetadata(t *testing.T) {
	doc := mustParseSyntax(t, "port: INT = 8080\n", ModeCfx)
	node, err := doc.Lookup("port")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := node.AssertionName(); !ok || got != "int" {
		t.Fatalf("AssertionName() = (%q, %v)", got, ok)
	}
	var assertion bool
	for _, child := range node.Children() {
		if child.Kind == SyntaxNodeAssertion {
			assertion = true
		}
	}
	if !assertion {
		t.Fatal("assignment has no assertion node")
	}
}

func TestSyntaxArraySectionNodesAndIndexedLookup(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n", ModeCfx)
	var arraySection, separator bool
	for _, node := range doc.Nodes() {
		if node.Kind == SyntaxNodeArraySection {
			arraySection = true
		}
		if node.Kind == SyntaxNodeArraySeparator {
			separator = true
		}
	}
	if !arraySection || !separator {
		t.Fatalf("array-section nodes = section:%v separator:%v", arraySection, separator)
	}
	if node, err := doc.Lookup("products[0]"); err != nil || node.Kind != SyntaxNodeArraySection {
		t.Fatalf("first indexed entry lookup = %#v, err=%v", node, err)
	}
	if node, err := doc.Lookup("products[1]"); err != nil || node.Kind != SyntaxNodeArraySeparator {
		t.Fatalf("second indexed entry lookup = %#v, err=%v", node, err)
	}
	if node, err := doc.Lookup("products[1].name"); err != nil || node.Kind != SyntaxNodeAssignment {
		t.Fatalf("indexed assignment lookup = %#v, err=%v", node, err)
	}
}

func TestSyntaxRejectsMalformedIndexedPaths(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n", ModeCfx)
	for _, path := range []string{"products..name", "products[]", "products[-1].name", "products[+1].name", "products[01].name"} {
		if _, ok := doc.Value(path); ok {
			t.Fatalf("Value(%q) accepted a malformed path", path)
		}
		if _, err := doc.Lookup(path); err == nil {
			t.Fatalf("Lookup(%q) accepted a malformed path", path)
		}
	}
}

func TestSyntaxLookupPathAcceptsDecodedArrayIndexes(t *testing.T) {
	doc := mustParseSyntax(t, "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n", ModeCfx)
	node, err := doc.LookupPath([]string{"products", "1", "name"})
	if err != nil || node.Kind != SyntaxNodeAssignment {
		t.Fatalf("LookupPath with bare index = %#v, err=%v", node, err)
	}
	if got, ok := doc.Value("products[1].name"); !ok || got != (String{S: "Nail"}) {
		t.Fatalf("indexed Value = (%v, %v)", got, ok)
	}
}

func TestSyntaxDecodedPathPreservesLiteralBracketKeys(t *testing.T) {
	doc := mustParseSyntax(t, "\"[0]\" = 1\nitems = [{ \"[0]\" = 2 }]\n", ModeCfx)
	nested, err := doc.LookupPath([]string{"items", "[0]", "[0]"})
	if err != nil {
		t.Fatal(err)
	}
	if value, ok := nested.Value(); !ok || value != (Int{I: 2}) {
		t.Fatalf("nested bracket key = (%v, %v)", value, ok)
	}
	if err := doc.ReplaceScalarPath([]string{"[0]"}, 3); err != nil {
		t.Fatal(err)
	}
	if value, ok := doc.Values().Root.GetInt("[0]"); !ok || value != 3 {
		t.Fatalf("root bracket key = (%d, %v)", value, ok)
	}
}

func TestParseSyntaxFileResolvesModeAndFilename(t *testing.T) {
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
			doc, err := ParseSyntaxFile(path, Options{Mode: ModeAuto})
			if err != nil {
				t.Fatal(err)
			}
			if doc.Mode() != tc.wantMode || doc.Filename() != path {
				t.Fatalf("file context = mode %v, filename %q", doc.Mode(), doc.Filename())
			}
		})
	}

	for _, filename := range []string{"app.txt", "app", "app.conf.bak", "app.İNİ"} {
		t.Run("reject "+filename, func(t *testing.T) {
			if _, err := ParseSyntaxFile(filepath.Join(dir, filename), Options{Mode: ModeAuto}); err == nil {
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
	doc, err := ParseSyntaxFile(explicitPath, Options{Mode: ModeCfx})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Mode() != ModeCfx {
		t.Fatalf("explicit mode = %v, want %v", doc.Mode(), ModeCfx)
	}
}

func TestSyntaxRenderToReportsShortWrite(t *testing.T) {
	doc := mustParseSyntax(t, "key = value\n", ModeConf)
	var structured *Error
	err := doc.RenderTo(shortSyntaxWriter{})
	if !errors.As(err, &structured) || structured.Category != ErrorCategoryIOFailure || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("RenderTo error = %#v", err)
	}
}

type shortSyntaxWriter struct{}

func (shortSyntaxWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	return len(data) - 1, nil
}

func TestParseSyntaxBytesReportsValidationPosition(t *testing.T) {
	_, err := ParseSyntaxBytes([]byte("é = value"), Options{Mode: ModeConf})
	structured := requireErrorCategory(t, err, ErrorCategoryInvalidKey)
	if !structured.OffsetValid || structured.Offset != 0 || structured.Line != 1 || structured.Column != 1 || structured.Position == nil {
		t.Fatalf("positioned error = %#v", structured)
	}
}

// limitProbeReader delivers src while counting bytes read.  It fails if the
// implementation pulls more than maxRead bytes (limit + one overflow probe).
type limitProbeReader struct {
	data    []byte
	offset  int
	readN   int
	maxRead int
}

func (r *limitProbeReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.offset:])
	if r.maxRead > 0 && r.readN+n > r.maxRead {
		allowed := r.maxRead - r.readN
		if allowed < 0 {
			allowed = 0
		}
		n = allowed
		r.offset += n
		r.readN += n
		return n, errors.New("over-read beyond overflow probe")
	}
	r.offset += n
	r.readN += n
	if r.offset >= len(r.data) {
		return n, io.EOF
	}
	return n, nil
}

func TestReadSourceLimitedDoesNotRetainOverflowByte(t *testing.T) {
	const limit = 4
	src := []byte("abcdefgh")
	probe := &limitProbeReader{data: src, maxRead: limit + 1}
	data, exceeded, err := readSourceLimited(probe, limit)
	if err != nil {
		t.Fatal(err)
	}
	if !exceeded {
		t.Fatal("expected overflow detection")
	}
	if len(data) != limit || string(data) != "abcd" {
		t.Fatalf("retained prefix = %q (len %d), want exactly %d accepted bytes", data, len(data), limit)
	}
	// Overflow byte must not appear in the buffered source.
	if bytes.Contains(data, []byte("e")) {
		t.Fatalf("overflow byte retained in buffer: %q", data)
	}
	if probe.readN != limit+1 {
		t.Fatalf("bytes read = %d, want %d (accepted prefix + one discarded probe)", probe.readN, limit+1)
	}
}

func TestReadSourceLimitedExactLimitNoOverflow(t *testing.T) {
	src := []byte("abcd")
	probe := &limitProbeReader{data: src, maxRead: 4}
	data, exceeded, err := readSourceLimited(probe, 4)
	if err != nil {
		t.Fatal(err)
	}
	if exceeded {
		t.Fatal("exact-sized input must not report overflow")
	}
	if string(data) != "abcd" {
		t.Fatalf("data = %q", data)
	}
	if probe.readN != 4 {
		t.Fatalf("bytes read = %d, want 4", probe.readN)
	}
}

func TestReadSourceLimitedEmptyAndShort(t *testing.T) {
	data, exceeded, err := readSourceLimited(bytes.NewReader(nil), 8)
	if err != nil || exceeded || len(data) != 0 {
		t.Fatalf("empty: data=%q exceeded=%v err=%v", data, exceeded, err)
	}
	data, exceeded, err = readSourceLimited(bytes.NewReader([]byte("ab")), 8)
	if err != nil || exceeded || string(data) != "ab" {
		t.Fatalf("short: data=%q exceeded=%v err=%v", data, exceeded, err)
	}
}

func TestReadSourceLimitedProbeReadError(t *testing.T) {
	want := errors.New("probe failed")
	r := io.MultiReader(bytes.NewReader([]byte("abcd")), errorReader{err: want})
	data, exceeded, err := readSourceLimited(r, 4)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if exceeded {
		t.Fatal("probe I/O failure must not be reported as overflow")
	}
	if string(data) != "abcd" {
		t.Fatalf("prefix = %q", data)
	}
}

func TestParseSyntaxBytesReaderInputLimitPositionAndRetention(t *testing.T) {
	src := []byte("key = 1\n")
	probe := &limitProbeReader{data: src, maxRead: 2}
	_, err := ParseSyntaxReader(probe, Options{Mode: ModeCfx, MaxInputBytes: 1})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !structured.OffsetValid || structured.Offset != 1 || structured.Line != 1 || structured.Column != 2 {
		t.Fatalf("limit error = %#v", structured)
	}
	if structured.Position == nil || structured.Position.Offset != 1 {
		t.Fatalf("Position = %#v", structured.Position)
	}
	if probe.readN != 2 {
		t.Fatalf("bytes read = %d, want 2", probe.readN)
	}
}

func TestParseSyntaxBytesReaderBOMCountsTowardInputLimit(t *testing.T) {
	bom := []byte{0xef, 0xbb, 0xbf}
	// BOM alone fits a 3-byte limit.
	doc, err := ParseSyntaxReader(bytes.NewReader(bom), Options{Mode: ModeCfx, MaxInputBytes: 3})
	if err != nil {
		t.Fatalf("BOM-only within limit: %v", err)
	}
	if got := doc.Source(); !bytes.Equal(got, bom) {
		t.Fatalf("source = %v", got)
	}

	// BOM counts: three BOM bytes fill the limit, so the next scalar is excluded at offset 3.
	withScalar := append(append([]byte(nil), bom...), []byte("key = 1\n")...)
	probe := &limitProbeReader{data: withScalar, maxRead: 4}
	_, err = ParseSyntaxReader(probe, Options{Mode: ModeCfx, MaxInputBytes: 3})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !structured.OffsetValid || structured.Offset != 3 || structured.Line != 1 || structured.Column != 1 {
		t.Fatalf("BOM boundary limit error = %#v", structured)
	}
	if probe.readN != 4 {
		t.Fatalf("BOM boundary bytes read = %d, want 4", probe.readN)
	}

	// Limit inside the BOM rejects at the first excluded BOM byte.  An incomplete
	// BOM prefix is not treated as an accepted BOM for column accounting.
	_, err = ParseSyntaxReader(bytes.NewReader(withScalar), Options{Mode: ModeCfx, MaxInputBytes: 2})
	structured = requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if !structured.OffsetValid || structured.Offset != 2 || structured.Line != 1 || structured.Column != 3 {
		t.Fatalf("mid-BOM limit error = %#v", structured)
	}

	// BOM plus body succeeds when the limit includes every input byte.
	okInput := append(append([]byte(nil), bom...), []byte("x = 1\n")...)
	doc, err = ParseSyntaxReader(bytes.NewReader(okInput), Options{Mode: ModeCfx, MaxInputBytes: int64(len(okInput))})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.Source(), okInput) {
		t.Fatalf("BOM+body source = %v", doc.Source())
	}
}

func TestParseSyntaxFileInputLimitDoesNotRetainOverflow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "too-large.cfx")
	content := []byte("key = \"value\"\n")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	_, err := ParseSyntaxFile(path, Options{Mode: ModeAuto, MaxInputBytes: 1})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if structured.Filename != path {
		t.Fatalf("filename = %q, want %q", structured.Filename, path)
	}
	if !structured.OffsetValid || structured.Offset != 1 || structured.Line != 1 || structured.Column != 2 {
		t.Fatalf("file limit error = %#v", structured)
	}

	// Exact file size succeeds.
	exact := filepath.Join(dir, "exact.cfx")
	body := []byte("a = 1\n")
	if err := os.WriteFile(exact, body, 0644); err != nil {
		t.Fatal(err)
	}
	doc, err := ParseSyntaxFile(exact, Options{Mode: ModeCfx, MaxInputBytes: int64(len(body))})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.Source(), body) {
		t.Fatalf("exact file source = %q", doc.Source())
	}
}

func TestParseSyntaxBytesReaderNilAndChunkedIO(t *testing.T) {
	if _, err := ParseSyntaxReader(nil, Options{Mode: ModeCfx}); err == nil {
		t.Fatal("expected nil reader failure")
	} else {
		requireErrorCategory(t, err, ErrorCategoryIOFailure)
	}

	// Chunked delivery still enforces the limit without retaining overflow.
	chunked := &chunkedReader{data: []byte("name = demo\n"), chunk: 3}
	_, err := ParseSyntaxReader(chunked, Options{Mode: ModeConf, MaxInputBytes: 5})
	structured := requireErrorCategory(t, err, ErrorCategoryResourceLimit)
	if structured.Offset != 5 {
		t.Fatalf("chunked limit offset = %d, want 5", structured.Offset)
	}

	doc, err := ParseSyntaxReader(&chunkedReader{data: []byte("name = demo\n"), chunk: 2}, Options{Mode: ModeConf})
	if err != nil {
		t.Fatal(err)
	}
	if string(doc.Source()) != "name = demo\n" {
		t.Fatalf("chunked source = %q", doc.Source())
	}
}

type chunkedReader struct {
	data   []byte
	offset int
	chunk  int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := r.chunk
	if n <= 0 {
		n = 1
	}
	if n > len(p) {
		n = len(p)
	}
	if r.offset+n > len(r.data) {
		n = len(r.data) - r.offset
	}
	copy(p, r.data[r.offset:r.offset+n])
	r.offset += n
	if r.offset >= len(r.data) {
		return n, io.EOF
	}
	return n, nil
}
