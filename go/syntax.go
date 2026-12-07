package cfx

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
)

// SyntaxNodeID is an opaque identifier for a syntax tree node. Successful edits
// preserve IDs for unchanged nodes. Removed nodes cease to resolve.
type SyntaxNodeID uint64

// SyntaxNodeKind identifies a concrete syntax-tree node.
type SyntaxNodeKind string

const (
	SyntaxNodeDocument       SyntaxNodeKind = "document"
	SyntaxNodeBOM            SyntaxNodeKind = "bom"
	SyntaxNodeTrivia         SyntaxNodeKind = "trivia"
	SyntaxNodeBlankLine      SyntaxNodeKind = "blank-line"
	SyntaxNodeComment        SyntaxNodeKind = "comment"
	SyntaxNodeSection        SyntaxNodeKind = "section"
	SyntaxNodeArraySection   SyntaxNodeKind = "array-section"
	SyntaxNodeArrayEntry     SyntaxNodeKind = "array-entry"
	SyntaxNodeArraySeparator SyntaxNodeKind = "array-separator"
	SyntaxNodeAssignment     SyntaxNodeKind = "assignment"
	SyntaxNodePath           SyntaxNodeKind = "path"
	SyntaxNodeKey            SyntaxNodeKind = "key"
	SyntaxNodeAssertion      SyntaxNodeKind = "assertion"
	SyntaxNodeValue          SyntaxNodeKind = "value"
	SyntaxNodeString         SyntaxNodeKind = "string"
	SyntaxNodeInteger        SyntaxNodeKind = "integer"
	SyntaxNodeFloat          SyntaxNodeKind = "float"
	SyntaxNodeBoolean        SyntaxNodeKind = "boolean"
	SyntaxNodeNull           SyntaxNodeKind = "null"
	SyntaxNodeArray          SyntaxNodeKind = "array"
	SyntaxNodeArrayElement   SyntaxNodeKind = "array-element"
	SyntaxNodeInlineTable    SyntaxNodeKind = "inline-table"
	SyntaxNodeTableEntry     SyntaxNodeKind = "table-entry"
	SyntaxNodeToken          SyntaxNodeKind = "token"
)

// SyntaxTokenKind identifies a lexical unit.  Trivia is retained rather than
// discarded, so an identity render never has to reconstruct it.
type SyntaxTokenKind string

const (
	SyntaxTokenEOF         SyntaxTokenKind = "eof"
	SyntaxTokenBOM         SyntaxTokenKind = "bom"
	SyntaxTokenWhitespace  SyntaxTokenKind = "whitespace"
	SyntaxTokenNewline     SyntaxTokenKind = "newline"
	SyntaxTokenComment     SyntaxTokenKind = "comment"
	SyntaxTokenBareKey     SyntaxTokenKind = "bare-key"
	SyntaxTokenQuotedKey   SyntaxTokenKind = "quoted-key"
	SyntaxTokenString      SyntaxTokenKind = "string"
	SyntaxTokenInteger     SyntaxTokenKind = "integer"
	SyntaxTokenFloat       SyntaxTokenKind = "float"
	SyntaxTokenBoolean     SyntaxTokenKind = "boolean"
	SyntaxTokenNull        SyntaxTokenKind = "null"
	SyntaxTokenPunctuation SyntaxTokenKind = "punctuation"
	SyntaxTokenError       SyntaxTokenKind = "error"
)

// SyntaxToken is a source-backed lexical unit. Start is inclusive and End is
// exclusive.  Text is copied so retaining a token never retains a mutable
// caller-owned input buffer.
type SyntaxToken struct {
	Kind   SyntaxTokenKind
	Start  int
	End    int
	Line   int
	Column int
	Text   string
}

// SyntaxNode is a stable handle to a concrete syntax tree node. Start and End
// record the range when you obtain the handle. You can keep the handle
// after an edit. Call Range or obtain a new handle for the current range.
type SyntaxNode struct {
	ID        SyntaxNodeID
	Kind      SyntaxNodeKind
	Start     int
	End       int
	Path      string
	Key       string
	Assertion string

	doc *SyntaxDocument
}

// sourceVisitKey identifies a Go value during conversion for an edit.
type sourceVisitKey struct {
	kind reflect.Kind
	ptr  uintptr
}

type sourceRange struct {
	start int
	end   int
}

const (
	defaultMaxInputBytes           int64 = 64 * 1024 * 1024
	defaultMaxNestingDepth         int64 = 256
	defaultMaxTotalValues          int64 = 100_000
	defaultMaxTableEntries         int64 = 100_000
	defaultMaxArrayElements        int64 = 100_000
	defaultMaxStringBytes          int64 = 16 * 1024 * 1024
	defaultMaxKeyBytes             int64 = 1 * 1024 * 1024
	defaultMaxRetainedCommentBytes int64 = 16 * 1024 * 1024
	defaultMaxOutputBytes          int64 = 64 * 1024 * 1024
)

type limits struct {
	inputBytes           int64
	nestingDepth         int64
	totalValues          int64
	tableEntries         int64
	arrayElements        int64
	stringBytes          int64
	keyBytes             int64
	retainedCommentBytes int64
	outputBytes          int64
}

func normalizeOptions(opts Options) (limits, error) {
	values := []struct {
		name string
		got  int64
		def  int64
	}{
		{"input-bytes", opts.MaxInputBytes, defaultMaxInputBytes},
		{"nesting-depth", opts.MaxNestingDepth, defaultMaxNestingDepth},
		{"total-values", opts.MaxTotalValues, defaultMaxTotalValues},
		{"table-entries", opts.MaxTableEntries, defaultMaxTableEntries},
		{"array-elements", opts.MaxArrayElements, defaultMaxArrayElements},
		{"string-bytes", opts.MaxStringBytes, defaultMaxStringBytes},
		{"key-bytes", opts.MaxKeyBytes, defaultMaxKeyBytes},
		{"retained-comment-bytes", opts.MaxRetainedCommentBytes, defaultMaxRetainedCommentBytes},
		{"output-bytes", opts.MaxOutputBytes, defaultMaxOutputBytes},
	}
	for i := range values {
		if values[i].got < 0 {
			return limits{}, &Error{
				Category: ErrorCategoryResourceLimit,
				Message:  fmt.Sprintf("%s limit cannot be negative", values[i].name),
			}
		}
		if values[i].got == 0 {
			values[i].got = values[i].def
		}
	}
	return limits{
		inputBytes:           values[0].got,
		nestingDepth:         values[1].got,
		totalValues:          values[2].got,
		tableEntries:         values[3].got,
		arrayElements:        values[4].got,
		stringBytes:          values[5].got,
		keyBytes:             values[6].got,
		retainedCommentBytes: values[7].got,
		outputBytes:          values[8].got,
	}, nil
}

type nodeData struct {
	id        SyntaxNodeID
	kind      SyntaxNodeKind
	start     int
	end       int
	path      string
	key       string
	assertion string
	value     Value
	children  []*nodeData
}

type statement struct {
	node *nodeData
	path []string

	section bool
	// The complete physical line, including its line ending.  Keeping this
	// separate from node.start/end makes edits able to remove a declaration
	// without accidentally consuming a preceding comment.
	lineStart   int
	lineEnd     int
	removeStart int

	keyStart, keyEnd             int
	valueStart, valueEnd         int
	assertionStart, assertionEnd int
	assertionNameStart           int
	assertionNameEnd             int
	valueNode                    *nodeData
	sectionPath                  []string
	arraySection                 bool
	arraySeparator               bool
	arrayBase                    []string
	arrayIndex                   int
	arrayEntryPath               []string
}

type documentState struct {
	rootNode      *nodeData
	topLevel      []*nodeData
	statements    []*statement
	nodes         map[SyntaxNodeID]*nodeData
	assignments   map[string]*nodeData
	sections      map[string][]*nodeData
	arraySections map[string][]*nodeData
	arrayEntries  map[string][]*nodeData
	values        map[string]*nodeData
}

type resourceUsage struct {
	totalValues  int64
	tableEntries int64
	stringBytes  int64
	keyBytes     int64
}

// SyntaxDocument holds the source text, its concrete syntax tree, and parsed values.
// Methods support concurrent reads, and edits take an exclusive lock.
// Tokens and Source return independent snapshots. Edits leave previously
// returned snapshots unchanged.
type SyntaxDocument struct {
	mu sync.RWMutex

	source   []byte
	filename string
	mode     Mode
	opts     Options
	limits   limits
	lossless bool

	tokens   []SyntaxToken
	state    documentState
	semantic *Config
	nextID   SyntaxNodeID
	revision uint64
	decls    map[string]*statement
	usage    resourceUsage
	comments []sourceRange
}

// ParseSyntaxBytes parses a complete source buffer and retains an independent
// copy for rendering and edits.
func ParseSyntaxBytes(data []byte, opts Options) (*SyntaxDocument, error) {
	return parseSyntax(data, "", opts)
}

// ParseSyntaxReader reads and parses a source stream. The input-byte limit is
// enforced while buffering; the byte beyond the limit is not retained.
func ParseSyntaxReader(r io.Reader, opts Options) (*SyntaxDocument, error) {
	return parseSourceReader(r, opts, true)
}

func parseSourceReader(r io.Reader, opts Options, lossless bool) (*SyntaxDocument, error) {
	if r == nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Message: "nil reader"}
	}
	if err := validateConcreteMode(opts.Mode); err != nil {
		return nil, err
	}
	lim, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	data, exceeded, err := readSourceLimited(r, lim.inputBytes)
	if err != nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Message: "reading input", Cause: err}
	}
	if exceeded {
		return nil, inputBytesLimitError(data, "", lim.inputBytes)
	}
	return parseSource(data, "", opts, lossless)
}

// ParseSyntaxFile parses path. ModeAuto is resolved from the final extension
// before opening the file, so an unknown extension is never reported as I/O.
func ParseSyntaxFile(path string, opts Options) (*SyntaxDocument, error) {
	return parseSourceFile(path, opts, true)
}

func parseSourceFile(path string, opts Options, lossless bool) (*SyntaxDocument, error) {
	mode, err := resolveFileMode(path, opts.Mode)
	if err != nil {
		return nil, err
	}
	opts.Mode = mode
	lim, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Filename: path, Message: "reading file", Cause: err}
	}
	data, exceeded, readErr := readSourceLimited(file, lim.inputBytes)
	closeErr := file.Close()
	if readErr != nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Filename: path, Message: "reading file", Cause: readErr}
	}
	if closeErr != nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Filename: path, Message: "closing file", Cause: closeErr}
	}
	if exceeded {
		return nil, inputBytesLimitError(data, path, lim.inputBytes)
	}
	return parseSource(data, path, opts, lossless)
}

func parseSyntax(data []byte, filename string, opts Options) (*SyntaxDocument, error) {
	return parseSource(data, filename, opts, true)
}

func parseSource(data []byte, filename string, opts Options, lossless bool) (*SyntaxDocument, error) {
	mode := opts.Mode
	if err := validateConcreteMode(mode); err != nil {
		return nil, err
	}
	lim, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > lim.inputBytes {
		offset := int(lim.inputBytes)
		if lim.inputBytes > int64(len(data)) {
			offset = len(data)
		}
		pos := makePosition(data, offset)
		return nil, &Error{Category: ErrorCategoryResourceLimit, Filename: filename,
			Offset: pos.Offset, OffsetValid: true, Line: pos.Line, Column: pos.Column,
			Position: &pos, Message: fmt.Sprintf("input exceeds limit of %d bytes", lim.inputBytes)}
	}
	if lossless {
		data = append([]byte(nil), data...)
	}
	if err := validateUTF8(data, filename); err != nil {
		return nil, err
	}
	if err := validateLineEndings(data, filename); err != nil {
		return nil, err
	}

	d := &SyntaxDocument{
		source:   data,
		filename: filename,
		mode:     mode,
		opts:     opts,
		limits:   lim,
		lossless: lossless,
		nextID:   1,
	}
	d.initState()
	if err := d.parse(); err != nil {
		return nil, err
	}
	if lossless {
		if err := d.checkRetainedCommentLimit(); err != nil {
			return nil, err
		}
		d.semantic = cloneConfig(d.semantic)
	}
	return d, nil
}

// Mode returns the concrete language mode of the SyntaxDocument.
func (d *SyntaxDocument) Mode() Mode {
	if d == nil {
		return ModeAuto
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.mode
}

// Filename returns the optional filename context used while parsing.
func (d *SyntaxDocument) Filename() string {
	if d == nil {
		return ""
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.filename
}

// Source returns an owned copy of the complete current source buffer.
func (d *SyntaxDocument) Source() []byte {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]byte(nil), d.source...)
}

// String returns the current source as a string.  It is intended for display;
// use Render when output-limit failures must be observed.
func (d *SyntaxDocument) String() string {
	if d == nil {
		return ""
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return string(d.source)
}

// Render emits the complete lossless source.  An unmodified SyntaxDocument returns
// exactly the bytes supplied to ParseSyntaxBytes.  The output limit is checked before a
// result is returned.
func (d *SyntaxDocument) Render() ([]byte, error) {
	if d == nil {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil SyntaxDocument"}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if int64(len(d.source)) > d.limits.outputBytes {
		return nil, &Error{Category: ErrorCategoryResourceLimit, Message: fmt.Sprintf("output exceeds limit of %d bytes", d.limits.outputBytes)}
	}
	return append([]byte(nil), d.source...), nil
}

// RenderTo writes lossless output to w and reports a structured I/O failure.
// The complete result is checked against the output limit before the first
// write, so a limit failure cannot produce partial successful output.
func (d *SyntaxDocument) RenderTo(w io.Writer) error {
	if w == nil {
		return &Error{Category: ErrorCategoryIOFailure, Message: "nil writer"}
	}
	data, err := d.Render()
	if err != nil {
		return err
	}
	n, err := w.Write(data)
	if err != nil {
		return &Error{Category: ErrorCategoryIOFailure, Filename: d.Filename(), Message: "writing output", Cause: err}
	}
	if n != len(data) {
		return &Error{Category: ErrorCategoryIOFailure, Filename: d.Filename(), Message: "writing output", Cause: io.ErrShortWrite}
	}
	return nil
}

// Tokens returns a copied snapshot of every token, including whitespace,
// comments, newline units, and EOF.
func (d *SyntaxDocument) Tokens() []SyntaxToken {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]SyntaxToken(nil), d.tokens...)
}

// Root returns the SyntaxDocument root handle.
func (d *SyntaxDocument) Root() *SyntaxNode {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.publicNodeLocked(d.state.rootNode)
}

// Nodes returns the top-level SyntaxDocument nodes in source order.  The returned slice
// is independent; nodes themselves remain handles owned by the SyntaxDocument.
func (d *SyntaxDocument) Nodes() []*SyntaxNode {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	result := make([]*SyntaxNode, 0, len(d.state.topLevel))
	for _, n := range d.state.topLevel {
		result = append(result, d.publicNodeLocked(n))
	}
	return result
}

// Node returns a node by its stable opaque ID.  It returns nil after the node
// has been removed by an edit.
func (d *SyntaxDocument) Node(id SyntaxNodeID) *SyntaxNode {
	if d == nil || id == 0 {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.publicNodeLocked(d.state.nodes[id])
}

func (d *SyntaxDocument) publicNodeLocked(n *nodeData) *SyntaxNode {
	if n == nil {
		return nil
	}
	return &SyntaxNode{ID: n.id, Kind: n.kind, Start: n.start, End: n.end,
		Path: n.path, Key: n.key, Assertion: n.assertion, doc: d}
}

// Values returns a deep copy of the current semantic values. Changes to
// the returned document leave the SyntaxDocument unchanged.
func (d *SyntaxDocument) Values() *Config {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return cloneConfig(d.semantic)
}

// Value returns a copy of the semantic value at a dotted or indexed path.
func (d *SyntaxDocument) Value(path string) (Value, bool) {
	sem := d.Values()
	if sem == nil {
		return nil, false
	}
	parts, ok := parsePublicPath(path)
	if !ok {
		return nil, false
	}
	return tablePath(sem.Root, parts)
}

// Lookup resolves an assignment, section, or nested value node by dotted or indexed path.
// Quoted key components containing dots should use LookupPath instead.
func (d *SyntaxDocument) Lookup(path string) (*SyntaxNode, error) {
	parts, ok := parsePublicPath(path)
	if !ok {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation,
			Message: fmt.Sprintf("invalid path %q", path)}
	}
	return d.LookupPath(parts)
}

// LookupPath resolves a path supplied as decoded key components.
func (d *SyntaxDocument) LookupPath(parts []string) (*SyntaxNode, error) {
	if d == nil {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil SyntaxDocument"}
	}
	if len(parts) == 0 {
		return d.Root(), nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.semantic != nil {
		parts = normalizePathParts(d.semantic.Root, parts)
	}
	n := d.state.assignments[pathKey(parts)]
	if n == nil {
		n = d.state.values[pathKey(parts)]
	}
	if n == nil {
		if section := d.state.sections[pathKey(parts)]; len(section) > 0 {
			n = section[0]
		}
	}
	if n == nil {
		if section := d.state.arraySections[pathKey(parts)]; len(section) > 0 {
			n = section[0]
		}
	}
	if n == nil {
		if entry := d.state.arrayEntries[pathKey(parts)]; len(entry) > 0 {
			n = entry[0]
		}
	}
	if n == nil {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation, Message: fmt.Sprintf("path %q was not found", displayPath(parts))}
	}
	return d.publicNodeLocked(n), nil
}

// Node methods -------------------------------------------------------------

func (n *SyntaxNode) current() *nodeData {
	if n == nil || n.doc == nil {
		return nil
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	return n.doc.state.nodes[n.ID]
}

// Text returns the exact source slice covered by the node.  It returns an
// empty string for a removed or invalidated node.
func (n *SyntaxNode) Text() string {
	if n == nil || n.doc == nil {
		return ""
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	cur := n.doc.state.nodes[n.ID]
	if cur == nil || cur.start < 0 || cur.end < cur.start || cur.end > len(n.doc.source) {
		return ""
	}
	return string(n.doc.source[cur.start:cur.end])
}

// Range returns the current half-open byte range of the node.
func (n *SyntaxNode) Range() (start, end int, ok bool) {
	cur := n.current()
	if cur == nil {
		return 0, 0, false
	}
	return cur.start, cur.end, true
}

// Value returns the semantic value represented by a value or assignment node.
func (n *SyntaxNode) Value() (Value, bool) {
	if n == nil || n.doc == nil {
		return nil, false
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	cur := n.doc.state.nodes[n.ID]
	if cur == nil || cur.value == nil {
		return nil, false
	}
	return cloneValue(cur.value), true
}

// Children returns the direct SyntaxDocument children in source order.
func (n *SyntaxNode) Children() []*SyntaxNode {
	if n == nil || n.doc == nil {
		return nil
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	cur := n.doc.state.nodes[n.ID]
	if cur == nil {
		return nil
	}
	result := make([]*SyntaxNode, 0, len(cur.children))
	for _, child := range cur.children {
		result = append(result, n.doc.publicNodeLocked(child))
	}
	return result
}

// Parent returns the node's parent, or nil for the root and removed nodes.
func (n *SyntaxNode) Parent() *SyntaxNode {
	if n == nil || n.doc == nil {
		return nil
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	if n.doc.state.rootNode == nil || n.ID == n.doc.state.rootNode.id {
		return nil
	}
	var walk func(*nodeData) *nodeData
	walk = func(parent *nodeData) *nodeData {
		for _, child := range parent.children {
			if child.id == n.ID {
				return parent
			}
			if found := walk(child); found != nil {
				return found
			}
		}
		return nil
	}
	return n.doc.publicNodeLocked(walk(n.doc.state.rootNode))
}

// AssertionName returns the normalized assertion metadata for an assignment.
func (n *SyntaxNode) AssertionName() (string, bool) {
	if n == nil || n.doc == nil {
		return "", false
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	cur := n.doc.state.nodes[n.ID]
	if cur == nil || cur.assertion == "" {
		return "", false
	}
	return cur.assertion, true
}

// IsRemoved reports whether a previously obtained handle no longer resolves.
func (n *SyntaxNode) IsRemoved() bool { return n == nil || n.current() == nil }

// IsValue reports whether this node represents a semantic value.
func (n *SyntaxNode) IsValue() bool {
	cur := n.current()
	return cur != nil && cur.value != nil
}

// helper functions ---------------------------------------------------------

// readSourceLimited buffers at most limit bytes from r.  When the stream
// contains more than limit bytes, exceeded is true and the returned buffer
// still contains only the accepted prefix: the first excluded byte is observed
// for overflow detection and then discarded.  An accepted UTF-8 BOM is part of
// the counted input prefix.
func readSourceLimited(r io.Reader, limit int64) (data []byte, exceeded bool, err error) {
	if limit < 0 {
		return nil, false, fmt.Errorf("negative read limit")
	}
	if limit == math.MaxInt64 {
		data, err = io.ReadAll(r)
		return data, false, err
	}
	data, err = io.ReadAll(io.LimitReader(r, limit))
	if err != nil {
		return data, false, err
	}
	if int64(len(data)) < limit {
		return data, false, nil
	}
	// Prefix is full. Probe one more byte to detect overflow without retaining it.
	var probe [1]byte
	n, probeErr := r.Read(probe[:])
	for n == 0 && probeErr == nil {
		n, probeErr = r.Read(probe[:])
	}
	if n > 0 {
		return data, true, nil
	}
	if probeErr == nil || probeErr == io.EOF {
		return data, false, nil
	}
	return data, false, probeErr
}

// inputBytesLimitError reports the first excluded input byte.  data is the
// retained prefix of at most limit bytes and is used only to derive line/column.
func inputBytesLimitError(data []byte, filename string, limit int64) *Error {
	offset := int(limit)
	if offset < 0 {
		offset = 0
	}
	// When the accepted prefix is full, offset equals len(data) and names the
	// first excluded byte even though that byte was not retained.
	if offset > len(data) {
		offset = len(data)
	}
	p := makePosition(data, offset)
	return &Error{
		Category:    ErrorCategoryResourceLimit,
		Filename:    filename,
		Offset:      p.Offset,
		OffsetValid: true,
		Line:        p.Line,
		Column:      p.Column,
		Position:    &p,
		Message:     fmt.Sprintf("input exceeds limit of %d bytes", limit),
	}
}

func validateConcreteMode(mode Mode) error {
	if mode == ModeAuto {
		return &Error{Category: ErrorCategoryInvalidMode, Message: "memory and stream parsing require a concrete mode"}
	}
	if mode != ModeConf && mode != ModeIni && mode != ModeCfx {
		return &Error{Category: ErrorCategoryInvalidMode, Message: fmt.Sprintf("invalid syntax mode %d", mode)}
	}
	return nil
}

func resolveFileMode(path string, requested Mode) (Mode, error) {
	if requested != ModeAuto {
		if requested != ModeConf && requested != ModeIni && requested != ModeCfx {
			return ModeAuto, &Error{Category: ErrorCategoryInvalidMode, Message: fmt.Sprintf("invalid syntax mode %d", requested)}
		}
		return requested, nil
	}
	extension := strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, filepath.Ext(path))
	switch extension {
	case ".conf":
		return ModeConf, nil
	case ".ini":
		return ModeIni, nil
	case ".cfx":
		return ModeCfx, nil
	default:
		return ModeAuto, &Error{Category: ErrorCategoryInvalidMode,
			Message: fmt.Sprintf("cannot auto-detect mode for %s: expected .conf, .ini, or .cfx extension", path)}
	}
}

func (d *SyntaxDocument) recordComment(start, end int) {
	if d.lossless {
		d.comments = append(d.comments, sourceRange{start: start, end: end})
	}
}

func (d *SyntaxDocument) checkRetainedCommentLimit() error {
	var total int64
	for _, comment := range d.comments {
		end := comment.end
		commentBytes := int64(end - comment.start)
		// Comment retention includes the physical line-ending bytes.  Lexers
		// stop a line comment before the ending, so charge it here.
		for end < len(d.source) && (d.source[end] == ' ' || d.source[end] == '\t') {
			end++
		}
		lineEndingBytes := 0
		if end < len(d.source) && d.source[end] == '\r' {
			end++
			lineEndingBytes++
			if end < len(d.source) && d.source[end] == '\n' {
				end++
				lineEndingBytes++
			}
		} else if end < len(d.source) && d.source[end] == '\n' {
			end++
			lineEndingBytes++
		}
		total += commentBytes + int64(lineEndingBytes)
		if total > d.limits.retainedCommentBytes {
			pos := makePosition(d.source, comment.start)
			return &Error{Category: ErrorCategoryResourceLimit, Filename: d.filename,
				Offset: pos.Offset, OffsetValid: true, Line: pos.Line, Column: pos.Column,
				Position: &pos, Message: fmt.Sprintf("retained comments exceed limit of %d bytes", d.limits.retainedCommentBytes)}
		}
	}
	return nil
}
