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

// CSTNodeID is stable for the lifetime of the corresponding CST subtree. A
// successful edit preserves IDs for unchanged nodes; removed nodes cease to
// resolve.  IDs are opaque and have no ordering significance.
type CSTNodeID uint64

// CSTNodeKind identifies a concrete syntax-tree node.
type CSTNodeKind string

const (
	CSTNodeDocument       CSTNodeKind = "document"
	CSTNodeBOM            CSTNodeKind = "bom"
	CSTNodeTrivia         CSTNodeKind = "trivia"
	CSTNodeBlankLine      CSTNodeKind = "blank-line"
	CSTNodeComment        CSTNodeKind = "comment"
	CSTNodeSection        CSTNodeKind = "section"
	CSTNodeArraySection   CSTNodeKind = "array-section"
	CSTNodeArrayEntry     CSTNodeKind = "array-entry"
	CSTNodeArraySeparator CSTNodeKind = "array-separator"
	CSTNodeAssignment     CSTNodeKind = "assignment"
	CSTNodePath           CSTNodeKind = "path"
	CSTNodeKey            CSTNodeKind = "key"
	CSTNodeAssertion      CSTNodeKind = "assertion"
	CSTNodeValue          CSTNodeKind = "value"
	CSTNodeString         CSTNodeKind = "string"
	CSTNodeInteger        CSTNodeKind = "integer"
	CSTNodeFloat          CSTNodeKind = "float"
	CSTNodeBoolean        CSTNodeKind = "boolean"
	CSTNodeNull           CSTNodeKind = "null"
	CSTNodeArray          CSTNodeKind = "array"
	CSTNodeArrayElement   CSTNodeKind = "array-element"
	CSTNodeInlineTable    CSTNodeKind = "inline-table"
	CSTNodeTableEntry     CSTNodeKind = "table-entry"
	CSTNodeToken          CSTNodeKind = "token"
)

// CSTTokenKind identifies a lexical unit.  Trivia is retained rather than
// discarded, so an identity render never has to reconstruct it.
type CSTTokenKind string

const (
	CSTTokenEOF         CSTTokenKind = "eof"
	CSTTokenBOM         CSTTokenKind = "bom"
	CSTTokenWhitespace  CSTTokenKind = "whitespace"
	CSTTokenNewline     CSTTokenKind = "newline"
	CSTTokenComment     CSTTokenKind = "comment"
	CSTTokenBareKey     CSTTokenKind = "bare-key"
	CSTTokenQuotedKey   CSTTokenKind = "quoted-key"
	CSTTokenString      CSTTokenKind = "string"
	CSTTokenInteger     CSTTokenKind = "integer"
	CSTTokenFloat       CSTTokenKind = "float"
	CSTTokenBoolean     CSTTokenKind = "boolean"
	CSTTokenNull        CSTTokenKind = "null"
	CSTTokenPunctuation CSTTokenKind = "punctuation"
	CSTTokenError       CSTTokenKind = "error"
)

// CSTToken is a source-backed lexical unit. Start is inclusive and End is
// exclusive.  Text is copied so retaining a token never retains a mutable
// caller-owned input buffer.
type CSTToken struct {
	Kind   CSTTokenKind
	Start  int
	End    int
	Line   int
	Column int
	Text   string
}

// CSTNode is a stable handle to a concrete syntax-tree node. Start and End are a snapshot taken
// when the handle is obtained; methods refresh the handle against its owning
// CST when possible.  A handle obtained before a mutation is therefore
// safe to retain, but callers must reacquire it to observe the new range.
type CSTNode struct {
	ID        CSTNodeID
	Kind      CSTNodeKind
	Start     int
	End       int
	Path      string
	Key       string
	Assertion string

	doc *CST
}

// sourceVisitKey is used only while converting host values for an edit.  It is
// intentionally private; CST handles never expose host pointer
// identities.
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
	id        CSTNodeID
	kind      CSTNodeKind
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
	nodes         map[CSTNodeID]*nodeData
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

// CST is a source-backed concrete syntax tree with a semantic snapshot.  The
// source buffer is owned by the CST.  Methods are safe
// for concurrent read-only use; edits take an exclusive lock and invalidate
// snapshots returned by Tokens and Source only by replacing their copies.
type CST struct {
	mu sync.RWMutex

	source   []byte
	filename string
	mode     Mode
	opts     Options
	limits   limits

	tokens   []CSTToken
	state    documentState
	semantic *Document
	nextID   CSTNodeID
	revision uint64
	decls    map[string]*statement
	usage    resourceUsage
	comments []sourceRange
}

// ParseCST parses a complete source buffer into a lossless concrete syntax tree.  The
// input is copied before parsing, so later caller mutations cannot affect the
// CST or any borrowed source range.
func ParseCST(data []byte, opts Options) (*CST, error) {
	return parseCST(data, "", opts)
}

// ParseCSTReader reads and parses a source stream.  The input-byte limit is
// enforced while buffering; the byte beyond the limit is not retained.
func ParseCSTReader(r io.Reader, opts Options) (*CST, error) {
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
	return parseCST(data, "", opts)
}

// ParseCSTFile parses path.  ModeAuto is resolved from the final extension
// before opening the file, so an unknown extension is never reported as I/O.
func ParseCSTFile(path string, opts Options) (*CST, error) {
	mode, err := resolveFileMode(path, opts.Mode)
	if err != nil {
		return nil, err
	}
	opts.Mode = mode
	if _, err := normalizeOptions(opts); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, &Error{Category: ErrorCategoryIOFailure, Filename: path, Message: "reading file", Cause: err}
	}
	lim, _ := normalizeOptions(opts)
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
	return parseCST(data, path, opts)
}

func parseCST(data []byte, filename string, opts Options) (*CST, error) {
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
	owned := append([]byte(nil), data...)
	if err := validateUTF8(owned, filename); err != nil {
		return nil, err
	}
	if err := validateLineEndings(owned, filename); err != nil {
		return nil, err
	}

	d := &CST{
		source:   owned,
		filename: filename,
		mode:     mode,
		opts:     opts,
		limits:   lim,
		nextID:   1,
	}
	d.initState()
	if err := d.parse(); err != nil {
		return nil, err
	}
	if err := d.checkRetainedCommentLimit(); err != nil {
		return nil, err
	}
	d.semantic = d.makeSemantic()
	return d, nil
}

// Mode returns the concrete language mode of the CST.
func (d *CST) Mode() Mode {
	if d == nil {
		return ModeAuto
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.mode
}

// Filename returns the optional filename context used while parsing.
func (d *CST) Filename() string {
	if d == nil {
		return ""
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.filename
}

// Source returns an owned copy of the complete current source buffer.
func (d *CST) Source() []byte {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]byte(nil), d.source...)
}

// String returns the current source as a string.  It is intended for display;
// use Render when output-limit failures must be observed.
func (d *CST) String() string {
	if d == nil {
		return ""
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return string(d.source)
}

// Render emits the complete lossless source.  An unmodified CST returns
// exactly the bytes supplied to ParseCST.  The output limit is checked before a
// result is returned.
func (d *CST) Render() ([]byte, error) {
	if d == nil {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil CST"}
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
func (d *CST) RenderTo(w io.Writer) error {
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
func (d *CST) Tokens() []CSTToken {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return append([]CSTToken(nil), d.tokens...)
}

// Root returns the CST root handle.
func (d *CST) Root() *CSTNode {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.publicNodeLocked(d.state.rootNode)
}

// Nodes returns the top-level CST nodes in source order.  The returned slice
// is independent; nodes themselves remain handles owned by the CST.
func (d *CST) Nodes() []*CSTNode {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	result := make([]*CSTNode, 0, len(d.state.topLevel))
	for _, n := range d.state.topLevel {
		result = append(result, d.publicNodeLocked(n))
	}
	return result
}

// Node returns a node by its stable opaque ID.  It returns nil after the node
// has been removed by an edit.
func (d *CST) Node(id CSTNodeID) *CSTNode {
	if d == nil || id == 0 {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.publicNodeLocked(d.state.nodes[id])
}

func (d *CST) publicNodeLocked(n *nodeData) *CSTNode {
	if n == nil {
		return nil
	}
	return &CSTNode{ID: n.id, Kind: n.kind, Start: n.start, End: n.end,
		Path: n.path, Key: n.key, Assertion: n.assertion, doc: d}
}

// Values returns a deep immutable snapshot of the current semantic values.
// Returning a copy prevents callers from mutating the CST's
// semantic state through the map-backed model.
func (d *CST) Values() *Document {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	return cloneSemantic(d.semantic)
}

// Value looks up a semantic value by a dotted or indexed path and returns a copy of the
// value tree.  It is a convenience for callers that do not need a CST node.
func (d *CST) Value(path string) (Value, bool) {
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
func (d *CST) Lookup(path string) (*CSTNode, error) {
	parts, ok := parsePublicPath(path)
	if !ok {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation,
			Message: fmt.Sprintf("invalid path %q", path)}
	}
	return d.LookupPath(parts)
}

// LookupPath resolves a path supplied as decoded key components.
func (d *CST) LookupPath(parts []string) (*CSTNode, error) {
	if d == nil {
		return nil, &Error{Category: ErrorCategoryInvalidEditOperation, Message: "nil CST"}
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

func (n *CSTNode) current() *nodeData {
	if n == nil || n.doc == nil {
		return nil
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	return n.doc.state.nodes[n.ID]
}

// Text returns the exact source slice covered by the node.  It returns an
// empty string for a removed or invalidated node.
func (n *CSTNode) Text() string {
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
func (n *CSTNode) Range() (start, end int, ok bool) {
	cur := n.current()
	if cur == nil {
		return 0, 0, false
	}
	return cur.start, cur.end, true
}

// Value returns the semantic value represented by a value or assignment node.
func (n *CSTNode) Value() (Value, bool) {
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

// Children returns the direct CST children in source order.
func (n *CSTNode) Children() []*CSTNode {
	if n == nil || n.doc == nil {
		return nil
	}
	n.doc.mu.RLock()
	defer n.doc.mu.RUnlock()
	cur := n.doc.state.nodes[n.ID]
	if cur == nil {
		return nil
	}
	result := make([]*CSTNode, 0, len(cur.children))
	for _, child := range cur.children {
		result = append(result, n.doc.publicNodeLocked(child))
	}
	return result
}

// Parent returns the nearest CST parent of the handle, or nil for the
// CST root and removed nodes.  Parent lookup is derived from the owned
// tree rather than exposing mutable node pointers.
func (n *CSTNode) Parent() *CSTNode {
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
func (n *CSTNode) AssertionName() (string, bool) {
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
func (n *CSTNode) IsRemoved() bool { return n == nil || n.current() == nil }

// IsValue reports whether this node represents a semantic value.
func (n *CSTNode) IsValue() bool {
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
	switch strings.ToLower(filepath.Ext(path)) {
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

func (d *CST) checkRetainedCommentLimit() error {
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
