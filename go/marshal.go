package cfx

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// marshalState carries normalized Options limits, semantic usage counters, and
// the canonical output buffer for one Marshal operation.
type marshalState struct {
	limits limits
	usage  marshalUsage
	buf    []byte
}

type marshalUsage struct {
	totalValues  int64
	tableEntries int64
	stringBytes  int64
	keyBytes     int64
}

func newMarshalState(lim limits) *marshalState {
	return &marshalState{limits: lim}
}

func (s *marshalState) resourceLimit(message string) *Error {
	return &Error{Category: ErrorCategoryResourceLimit, Message: message}
}

func (s *marshalState) checkNesting(depth int) error {
	if int64(depth) > s.limits.nestingDepth {
		return s.resourceLimit(fmt.Sprintf(
			"nesting depth exceeds limit of %d",
			s.limits.nestingDepth,
		))
	}
	return nil
}

func (s *marshalState) accountKey(key string) error {
	s.usage.keyBytes += int64(len(key))
	if s.usage.keyBytes > s.limits.keyBytes {
		return s.resourceLimit(fmt.Sprintf(
			"decoded key bytes exceed limit of %d",
			s.limits.keyBytes,
		))
	}
	return nil
}

func (s *marshalState) accountString(str string) error {
	s.usage.stringBytes += int64(len(str))
	if s.usage.stringBytes > s.limits.stringBytes {
		return s.resourceLimit(fmt.Sprintf(
			"decoded string bytes exceed limit of %d",
			s.limits.stringBytes,
		))
	}
	return nil
}

func (s *marshalState) accountTotalValue() error {
	s.usage.totalValues++
	if s.usage.totalValues > s.limits.totalValues {
		return s.resourceLimit(fmt.Sprintf(
			"total values exceed limit of %d",
			s.limits.totalValues,
		))
	}
	return nil
}

func (s *marshalState) accountTableEntry() error {
	s.usage.tableEntries++
	if s.usage.tableEntries > s.limits.tableEntries {
		return s.resourceLimit(fmt.Sprintf(
			"table entries exceed limit of %d",
			s.limits.tableEntries,
		))
	}
	return nil
}

func (s *marshalState) checkArrayElements(n int) error {
	if int64(n) > s.limits.arrayElements {
		return s.resourceLimit(fmt.Sprintf(
			"array elements exceed limit of %d",
			s.limits.arrayElements,
		))
	}
	return nil
}

// write appends p only after confirming the output-byte limit. A limit failure
// leaves the buffer unchanged so Marshal never returns successful output.
func (s *marshalState) write(p []byte) error {
	if int64(len(s.buf))+int64(len(p)) > s.limits.outputBytes {
		return s.resourceLimit(fmt.Sprintf(
			"output exceeds limit of %d bytes",
			s.limits.outputBytes,
		))
	}
	s.buf = append(s.buf, p...)
	return nil
}

func (s *marshalState) writeString(str string) error {
	return s.write([]byte(str))
}

func (s *marshalState) writeByte(c byte) error {
	return s.write([]byte{c})
}

// Encode serializes a Config in the selected language's canonical format.
// It preserves type assertions and inline-table placement when representable.
func Encode(config *Config, opts Options) ([]byte, error) {
	return Marshal(config, opts)
}

// Marshal serializes v into canonical configuration text. The target v must
// be a struct, map, Config, or pointer to one of those; values from a
// parsed Config (such as doc.Root) are accepted as-is. Pass the Config
// itself to retain type assertions and inline-table placement. opts.Mode selects
// CONF, INI, or CFX. ModeAuto is rejected because a byte slice has no
// filename. Output is deterministic: keys are emitted in sorted order.
//
// Resource limits from opts are normalized and enforced during conversion and
// canonical emission (nesting, total values, table entries, per-array elements,
// decoded string/key bytes, and output bytes). Output bytes are checked before
// each append so a limit failure cannot return successful output.
func Marshal(v any, opts Options) ([]byte, error) {
	if err := validateMarshalMode(opts.Mode); err != nil {
		return nil, err
	}
	limits, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	state := newMarshalState(limits)
	document, err := marshalInput(v, state)
	if err != nil {
		return nil, err
	}
	if err := marshalCanonical(document, opts.Mode, state); err != nil {
		return nil, err
	}
	if state.buf == nil {
		return []byte{}, nil
	}
	return state.buf, nil
}

// MarshalFile serializes v and writes it to path. When opts.Mode is ModeAuto,
// the mode is determined by the file extension: .conf selects CONF, .ini
// selects INI, and .cfx selects CFX. Any other extension with ModeAuto returns
// an error.
func MarshalFile(path string, v any, opts Options) error {
	mode, err := resolveFileMode(path, opts.Mode)
	if err != nil {
		return err
	}
	opts.Mode = mode
	data, err := Marshal(v, opts)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return &Error{
			Category: ErrorCategoryIOFailure,
			Filename: path,
			Message:  fmt.Sprintf("writing file %s", path),
			Cause:    err,
		}
	}
	return nil
}

func validateMarshalMode(mode Mode) error {
	switch mode {
	case ModeConf, ModeIni, ModeCfx:
		return nil
	case ModeAuto:
		return &Error{
			Category: ErrorCategoryInvalidMode,
			Message:  "cannot auto-detect mode for byte slice; specify ModeConf, ModeIni, or ModeCfx",
		}
	default:
		return &Error{
			Category: ErrorCategoryInvalidMode,
			Message:  fmt.Sprintf("invalid mode %d", mode),
		}
	}
}

// marshalVisitKey identifies a reference-bearing Go value currently being
// converted or emitted. Tracking only the active recursion path permits
// shared values while rejecting cycles.
type marshalVisitKey struct {
	typ    reflect.Type
	ptr    uintptr
	length int // A shorter slice can share a start address without being cyclic.
}

type marshalReflectState struct {
	limits limits
	active map[marshalVisitKey]struct{}
}

func enterMarshalVisit(active map[marshalVisitKey]struct{}, value reflect.Value) (func(), error) {
	key := marshalVisitKey{typ: value.Type(), ptr: value.Pointer()}
	if key.ptr == 0 {
		return func() {}, nil
	}
	if value.Kind() == reflect.Slice {
		key.length = value.Len()
	}
	if _, exists := active[key]; exists {
		return nil, marshalUnsupported("cyclic value cannot be represented")
	}
	active[key] = struct{}{}
	return func() { delete(active, key) }, nil
}

func marshalInput(v any, state *marshalState) (*Config, error) {
	switch value := v.(type) {
	case Config:
		return &value, nil
	case *Config:
		if value == nil {
			return nil, marshalUnsupported("top-level value must be a struct, map, or Config")
		}
		return value, nil
	}

	reflectState := &marshalReflectState{
		limits: state.limits,
		active: make(map[marshalVisitKey]struct{}),
	}
	value, err := marshalReflectValue(reflect.ValueOf(v), reflectState, -1)
	if err != nil {
		return nil, err
	}
	table, ok, err := marshalTable(value)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, marshalUnsupported("top-level value must be a struct, map, or Config")
	}
	return &Config{Root: table}, nil
}

// marshalReflectValue converts a reflected Go value into the root Value
// model. Root Value implementations pass through unchanged, while ordinary
// Go values are converted recursively. Nesting is checked here to bound
// conversion recursion. Depth is the enclosing container's depth and grows
// only when a container is reached after visiting its wrappers. Remaining
// dimensions are enforced during canonical emission.
func marshalReflectValue(rv reflect.Value, state *marshalReflectState, depth int) (Value, error) {
	if !rv.IsValid() {
		return Null{}, nil
	}
	if rv.CanInterface() {
		if value, ok := rv.Interface().(Value); ok {
			return value, nil
		}
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map, reflect.Struct:
		depth++
		if err := checkReflectNesting(state.limits, depth); err != nil {
			return nil, err
		}
	}

	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return Null{}, nil
		}
		if rv.Kind() == reflect.Ptr {
			leave, err := enterMarshalVisit(state.active, rv)
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		return marshalReflectValue(rv.Elem(), state, depth)

	case reflect.String:
		return String{S: rv.String()}, nil

	case reflect.Bool:
		return Bool{B: rv.Bool()}, nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Int{I: rv.Int()}, nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Uintptr:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, &Error{
				Category: ErrorCategoryUnsupportedRepresentation,
				Message:  fmt.Sprintf("unsigned integer %d overflows int64", u),
			}
		}
		return Int{I: int64(u)}, nil

	case reflect.Float32, reflect.Float64:
		return Float{F: rv.Float()}, nil

	case reflect.Slice, reflect.Array:
		n := rv.Len()
		var leave func()
		if rv.Kind() == reflect.Slice && n > 0 {
			var err error
			leave, err = enterMarshalVisit(state.active, rv)
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		values := make([]Value, 0, n)
		for i := 0; i < n; i++ {
			value, err := marshalReflectValue(rv.Index(i), state, depth)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return Array{V: values}, nil

	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return nil, &Error{
				Category: ErrorCategoryUnsupportedRepresentation,
				Message: fmt.Sprintf(
					"map key type %s is not a string",
					rv.Type().Key(),
				),
			}
		}
		if rv.IsNil() {
			return TableValue{T: make(Table)}, nil
		}
		leave, err := enterMarshalVisit(state.active, rv)
		if err != nil {
			return nil, err
		}
		defer leave()
		table := make(Table, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			value, err := marshalReflectValue(iter.Value(), state, depth)
			if err != nil {
				return nil, err
			}
			table[iter.Key().String()] = value
		}
		return TableValue{T: table}, nil

	case reflect.Struct:
		return marshalStructToTable(rv, state, depth)

	default:
		return nil, &Error{
			Category: ErrorCategoryUnsupportedRepresentation,
			Message:  fmt.Sprintf("unsupported type %s", rv.Type()),
		}
	}
}

func checkReflectNesting(lim limits, depth int) error {
	if int64(depth) > lim.nestingDepth {
		return &Error{
			Category: ErrorCategoryResourceLimit,
			Message: fmt.Sprintf(
				"nesting depth exceeds limit of %d",
				lim.nestingDepth,
			),
		}
	}
	return nil
}

// marshalStructToTable maps exported struct fields to table keys. Fields are
// matched by cfx:"key" first, then by lowercased field name.
func marshalStructToTable(rv reflect.Value, state *marshalReflectState, depth int) (Value, error) {
	t := rv.Type()
	table := make(Table)
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		key := field.Tag.Get("cfx")
		if key == "" {
			key = strings.ToLower(field.Name)
		}
		if _, exists := table[key]; exists {
			return nil, &Error{
				Category: ErrorCategoryUnsupportedRepresentation,
				Message:  fmt.Sprintf("struct field collision for key %q", key),
			}
		}
		value, err := marshalReflectValue(rv.Field(i), state, depth)
		if err != nil {
			return nil, err
		}
		table[key] = value
	}
	return TableValue{T: table}, nil
}

func marshalTable(value Value) (Table, bool, error) {
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return nil, false, err
	}
	tableValue, ok := normalized.(TableValue)
	if !ok {
		return nil, false, nil
	}
	return tableValue.T, true, nil
}

func normalizeMarshalValue(value Value) (Value, error) {
	if value == nil {
		return nil, marshalUnsupported("nil value cannot be represented")
	}
	rv := reflect.ValueOf(value)
	for rv.IsValid() && (rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface) {
		if rv.IsNil() {
			return nil, marshalUnsupported("nil value cannot be represented")
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() || !rv.CanInterface() {
		return nil, marshalUnsupported("nil value cannot be represented")
	}
	normalized, ok := rv.Interface().(Value)
	if !ok {
		return nil, &Error{
			Category: ErrorCategoryUnsupportedRepresentation,
			Message:  fmt.Sprintf("unsupported semantic value %T", value),
		}
	}
	return normalized, nil
}

// marshalTableEntries sorts direct assignments and child tables by key.
// CFX passes an inline predicate to retain table-valued assignments.
func marshalTableEntries(tbl Table, path []string, document *Config) (
	[]string,
	[]string,
	map[string]Value,
	map[string]Table,
	error,
) {
	scalarKeys := make([]string, 0, len(tbl))
	tableKeys := make([]string, 0, len(tbl))
	scalars := make(map[string]Value)
	tables := make(map[string]Table)
	for key, raw := range tbl {
		value, err := normalizeMarshalValue(raw)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if table, ok := value.(TableValue); ok && !marshalInlineTable(document, path, key) {
			tableKeys = append(tableKeys, key)
			tables[key] = table.T
			continue
		}
		scalarKeys = append(scalarKeys, key)
		scalars[key] = value
	}
	sort.Strings(scalarKeys)
	sort.Strings(tableKeys)
	return scalarKeys, tableKeys, scalars, tables, nil
}

func marshalInlineTable(document *Config, path []string, key string) bool {
	if document == nil || (len(document.closedTables) == 0 && len(document.Assertions) == 0) {
		return false
	}
	fullPath := append(path, key)
	if len(document.closedTables) != 0 && document.closedTables[pathKey(fullPath)] {
		return true
	}
	// A section header cannot carry an assertion. This also supports a
	// manually constructed Config whose asserted table has no provenance.
	if len(document.Assertions) == 0 {
		return false
	}
	_, asserted := document.Assertions[assertionPath(fullPath)]
	return asserted
}

func sortedMarshalKeys(tbl Table) []string {
	keys := make([]string, 0, len(tbl))
	for key := range tbl {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func marshalUnsupported(message string) *Error {
	return &Error{Category: ErrorCategoryUnsupportedRepresentation, Message: "marshal: " + message}
}

// marshalCanonical is the single language dispatch for semantic encoding.
func marshalCanonical(document *Config, mode Mode, state *marshalState) error {
	switch mode {
	case ModeConf:
		if len(document.Assertions) != 0 {
			return marshalUnsupported("CONF cannot represent CFX type assertions")
		}
		return marshalCONF(document.Root, state)
	case ModeIni:
		if len(document.Assertions) != 0 {
			return marshalUnsupported("INI cannot represent CFX type assertions")
		}
		return marshalINI(document.Root, state)
	case ModeCfx:
		return marshalCFX(document, state)
	default:
		return &Error{
			Category: ErrorCategoryInvalidMode,
			Message:  fmt.Sprintf("invalid mode %d", mode),
		}
	}
}

type marshalLineFormatter func(Value) (string, error)

func marshalCONF(root Table, state *marshalState) error {
	return marshalLineDocument(root, formatCanonicalCONFValue, "CONF", state)
}

func marshalINI(root Table, state *marshalState) error {
	return marshalLineDocument(root, formatCanonicalINIValue, "INI", state)
}

func marshalLineDocument(
	root Table,
	formatValue marshalLineFormatter,
	language string,
	state *marshalState,
) error {
	// Build each block as lines, account limits while formatting, then emit
	// with output-byte checks so block separators cannot bypass the limit.
	type block struct {
		lines []string
	}
	blocks := make([]block, 0, len(root)+1)

	rootLines, err := marshalLineBlockLines(root, "", formatValue, language, state)
	if err != nil {
		return err
	}
	if len(rootLines) > 0 {
		blocks = append(blocks, block{lines: rootLines})
	}

	_, sectionKeys, _, sections, err := marshalTableEntries(root, nil, nil)
	if err != nil {
		return err
	}
	for _, key := range sectionKeys {
		if err := validateLineKey(key, language); err != nil {
			return err
		}
		// Section tables are structural in CONF/INI: charge the root entry and
		// decoded section name, but not a total-value node for the table itself.
		if err := state.accountKey(key); err != nil {
			return err
		}
		if err := state.accountTableEntry(); err != nil {
			return err
		}
		sectionLines, err := marshalLineBlockLines(
			sections[key],
			"["+key+"]",
			formatValue,
			language,
			state,
		)
		if err != nil {
			return err
		}
		blocks = append(blocks, block{lines: sectionLines})
	}

	if len(blocks) == 0 {
		return nil
	}
	for i, blk := range blocks {
		if i > 0 {
			if err := state.writeString("\n\n"); err != nil {
				return err
			}
		}
		for j, line := range blk.lines {
			if j > 0 {
				if err := state.writeByte('\n'); err != nil {
					return err
				}
			}
			if err := state.writeString(line); err != nil {
				return err
			}
		}
	}
	return state.writeByte('\n')
}

func marshalLineBlockLines(
	tbl Table,
	header string,
	formatValue marshalLineFormatter,
	language string,
	state *marshalState,
) ([]string, error) {
	scalarKeys, tableKeys, scalars, _, err := marshalTableEntries(tbl, nil, nil)
	if err != nil {
		return nil, err
	}
	if header != "" && len(tableKeys) != 0 {
		return nil, marshalUnsupported(
			fmt.Sprintf("%s does not support nested sections", language),
		)
	}
	lines := make([]string, 0, len(scalarKeys)+1)
	if header != "" {
		lines = append(lines, header)
	}
	for _, key := range scalarKeys {
		if err := validateLineKey(key, language); err != nil {
			return nil, err
		}
		text, err := formatValue(scalars[key])
		if err != nil {
			return nil, err
		}
		// First-failed-dimension order: key bytes, string bytes, total values,
		// table entries (output checked when the assembled document is written).
		if err := state.accountKey(key); err != nil {
			return nil, err
		}
		if str, ok := mustMarshalString(scalars[key]); ok {
			if err := state.accountString(str); err != nil {
				return nil, err
			}
		}
		if err := state.accountTotalValue(); err != nil {
			return nil, err
		}
		if err := state.accountTableEntry(); err != nil {
			return nil, err
		}
		if text == "" {
			lines = append(lines, key+" =")
		} else {
			lines = append(lines, key+" = "+text)
		}
	}
	return lines, nil
}

func mustMarshalString(value Value) (string, bool) {
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return "", false
	}
	s, ok := normalized.(String)
	if !ok {
		return "", false
	}
	return s.S, true
}

func validateLineKey(key, language string) error {
	if !utf8.ValidString(key) || !validCanonicalBareKey(key) {
		return marshalUnsupported(
			fmt.Sprintf("%s key %q cannot be represented as a bare key", language, key),
		)
	}
	return nil
}

func formatCanonicalCONFValue(value Value) (string, error) {
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return "", err
	}
	stringValue, ok := normalized.(String)
	if !ok {
		return "", marshalUnsupported("CONF assignments must be strings")
	}
	if !utf8.ValidString(stringValue.S) {
		return "", marshalUnsupported("CONF value contains invalid UTF-8")
	}
	if stringValue.S == "" {
		return "", nil
	}
	if strings.Trim(stringValue.S, " \t") != stringValue.S {
		return "", marshalUnsupported("CONF raw value cannot preserve edge whitespace")
	}
	for i, r := range stringValue.S {
		if isMarshalControl(r) {
			return "", marshalUnsupported("CONF raw value contains a control character")
		}
		if r == '#' && (i == 0 || isMarshalHSpace(stringValue.S[i-1])) {
			return "", marshalUnsupported("CONF raw value would create an inline comment")
		}
	}
	return stringValue.S, nil
}

func formatCanonicalINIValue(value Value) (string, error) {
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return "", err
	}
	stringValue, ok := normalized.(String)
	if !ok {
		return "", marshalUnsupported("INI assignments must be strings")
	}
	if !utf8.ValidString(stringValue.S) {
		return "", marshalUnsupported("INI value contains invalid UTF-8")
	}
	if stringValue.S == "" {
		return "", nil
	}
	if !strings.HasPrefix(stringValue.S, "\"") &&
		!strings.HasPrefix(stringValue.S, "#") &&
		!strings.HasPrefix(stringValue.S, ";") &&
		strings.Trim(stringValue.S, " \t") == stringValue.S &&
		!containsMarshalControl(stringValue.S) {
		unsafe := false
		for i := 1; i < len(stringValue.S); i++ {
			if (stringValue.S[i] == '#' || stringValue.S[i] == ';') &&
				isMarshalHSpace(stringValue.S[i-1]) {
				unsafe = true
				break
			}
		}
		if !unsafe {
			return stringValue.S, nil
		}
	}
	return quoteCanonicalINI(stringValue.S), nil
}

func quoteCanonicalINI(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if isMarshalControl(r) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

type cfxMarshalWriter struct {
	state    *marshalState
	document *Config
	used     map[string]bool
	active   map[marshalVisitKey]struct{}
}

func marshalCFX(document *Config, state *marshalState) error {
	if len(document.Assertions) != 0 {
		// Use canonical paths for documents constructed by callers too.
		normalized := *document
		normalized.Assertions = make(map[string]string, len(document.Assertions))
		for path, name := range document.Assertions {
			parts, ok := parseAssertionPath(path)
			if !ok || len(parts) == 0 {
				return marshalUnsupported(fmt.Sprintf("invalid type assertion path %q", path))
			}
			canonical := assertionPath(parts)
			if _, exists := normalized.Assertions[canonical]; exists {
				return marshalUnsupported(fmt.Sprintf("duplicate type assertion for %q", canonical))
			}
			normalized.Assertions[canonical] = name
		}
		document = &normalized
	}
	writer := &cfxMarshalWriter{
		state:    state,
		document: document,
		used:     make(map[string]bool),
		active:   make(map[marshalVisitKey]struct{}),
	}
	if err := writer.emitTable(document.Root, nil); err != nil {
		return err
	}
	for path := range document.Assertions {
		if !writer.used[path] {
			return marshalUnsupported(
				fmt.Sprintf("type assertion %q is not attached to an assignment", path),
			)
		}
	}
	return nil
}

func (w *cfxMarshalWriter) emitTable(tbl Table, path []string) error {
	if err := w.state.checkNesting(len(path)); err != nil {
		return err
	}
	leave, err := enterMarshalVisit(w.active, reflect.ValueOf(tbl))
	if err != nil {
		return err
	}
	defer leave()

	scalarKeys, tableKeys, scalars, tables, err := marshalTableEntries(tbl, path, w.document)
	if err != nil {
		return err
	}
	directKeys, blockArrayKeys := splitBlockArrayKeys(scalarKeys, scalars, path, w.document.Assertions)
	sectionKeys, blockArrays := mergeSectionKeys(blockArrayKeys, tableKeys)
	if len(path) == 0 {
		if len(directKeys) > 0 {
			if err := w.beginBlock(); err != nil {
				return err
			}
			for _, key := range directKeys {
				if err := w.writeAssignment(nil, key, scalars[key]); err != nil {
					return err
				}
			}
		}
	} else if len(tbl) == 0 || len(directKeys) > 0 {
		header, err := w.formatSection(path)
		if err != nil {
			return err
		}
		if err := w.beginBlock(); err != nil {
			return err
		}
		if err := w.state.writeByte('['); err != nil {
			return err
		}
		if err := w.state.writeString(header); err != nil {
			return err
		}
		if err := w.state.writeString("]\n"); err != nil {
			return err
		}
		for _, key := range directKeys {
			if err := w.writeAssignment(path, key, scalars[key]); err != nil {
				return err
			}
		}
	}
	for _, key := range sectionKeys {
		if blockArrays[key] {
			if err := w.emitBlockArray(path, key, scalars[key]); err != nil {
				return err
			}
			continue
		}
		childPath := append(append([]string(nil), path...), key)
		// Open/path-created child tables count as values and as parent entries.
		// First-failed order: nesting, key bytes, total values, table entries.
		if err := w.state.checkNesting(len(childPath)); err != nil {
			return err
		}
		if err := w.state.accountKey(key); err != nil {
			return err
		}
		if err := w.state.accountTotalValue(); err != nil {
			return err
		}
		if err := w.state.accountTableEntry(); err != nil {
			return err
		}
		if err := w.emitTable(tables[key], childPath); err != nil {
			return err
		}
	}
	return nil
}

func mergeSectionKeys(blockArrayKeys, tableKeys []string) ([]string, map[string]bool) {
	keys := make([]string, 0, len(blockArrayKeys)+len(tableKeys))
	keys = append(keys, blockArrayKeys...)
	keys = append(keys, tableKeys...)
	sort.Strings(keys)
	blockArrays := make(map[string]bool, len(blockArrayKeys))
	for _, key := range blockArrayKeys {
		blockArrays[key] = true
	}
	return keys, blockArrays
}

func splitBlockArrayKeys(keys []string, values map[string]Value, path []string, assertions map[string]string) ([]string, []string) {
	direct := make([]string, 0, len(keys))
	block := make([]string, 0)
	for _, key := range keys {
		value, ok := values[key].(Array)
		if ok && len(value.V) > 0 && allTableArray(value) && !pathHasArrayIndex(path) {
			arrayPath := append(append([]string(nil), path...), key)
			if _, asserted := assertions[assertionPath(arrayPath)]; !asserted {
				block = append(block, key)
				continue
			}
		}
		direct = append(direct, key)
	}
	return direct, block
}

func allTableArray(value Array) bool {
	if len(value.V) == 0 {
		return false
	}
	for _, child := range value.V {
		if _, ok := child.(TableValue); !ok {
			return false
		}
	}
	return true
}

func pathHasArrayIndex(path []string) bool {
	for _, part := range path {
		if _, ok := pathIndexComponent(part); ok {
			return true
		}
	}
	return false
}

func (w *cfxMarshalWriter) emitBlockArray(path []string, key string, value Value) error {
	array, ok := value.(Array)
	if !ok || !allTableArray(array) {
		return w.writeAssignment(path, key, value)
	}
	arrayPath := append(append([]string(nil), path...), key)
	if err := w.state.checkNesting(len(arrayPath)); err != nil {
		return err
	}
	if err := w.state.accountKey(key); err != nil {
		return err
	}
	if err := w.state.accountTotalValue(); err != nil {
		return err
	}
	if err := w.state.checkArrayElements(len(array.V)); err != nil {
		return err
	}
	if err := w.state.accountTableEntry(); err != nil {
		return err
	}
	return w.emitArraySection(arrayPath, array)
}

func (w *cfxMarshalWriter) emitArraySection(arrayPath []string, array Array) error {
	leave, err := enterMarshalVisit(w.active, reflect.ValueOf(array.V))
	if err != nil {
		return err
	}
	defer leave()
	if err := w.beginBlock(); err != nil {
		return err
	}
	headerPath := sourcePathWithoutIndexes(arrayPath)
	header, err := w.formatSection(headerPath)
	if err != nil {
		return err
	}
	for index, raw := range array.V {
		if err := w.state.accountTotalValue(); err != nil {
			return err
		}
		entry, ok := raw.(TableValue)
		if !ok {
			return marshalUnsupported("array-of-tables entry is not a table")
		}
		if index > 0 {
			if err := w.state.writeByte('\n'); err != nil {
				return err
			}
			if err := w.state.writeString("---\n"); err != nil {
				return err
			}
		} else {
			if err := w.state.writeString("[["); err != nil {
				return err
			}
			if err := w.state.writeString(header); err != nil {
				return err
			}
			if err := w.state.writeString("]]\n"); err != nil {
				return err
			}
		}
		entryPath := append(append([]string(nil), arrayPath...), makeIndexPathPart(index))
		if err := w.emitArrayEntry(entry.T, entryPath); err != nil {
			return err
		}
	}
	return nil
}

func (w *cfxMarshalWriter) emitArrayEntry(tbl Table, path []string) error {
	if err := w.state.checkNesting(len(path)); err != nil {
		return err
	}
	leave, err := enterMarshalVisit(w.active, reflect.ValueOf(tbl))
	if err != nil {
		return err
	}
	defer leave()
	scalarKeys, tableKeys, scalars, tables, err := marshalTableEntries(tbl, path, w.document)
	if err != nil {
		return err
	}
	directKeys, blockArrayKeys := splitBlockArrayKeys(scalarKeys, scalars, path, w.document.Assertions)
	sectionKeys, blockArrays := mergeSectionKeys(blockArrayKeys, tableKeys)
	for _, key := range directKeys {
		if err := w.writeAssignment(path, key, scalars[key]); err != nil {
			return err
		}
	}
	for _, key := range sectionKeys {
		if blockArrays[key] {
			if err := w.emitBlockArray(path, key, scalars[key]); err != nil {
				return err
			}
			continue
		}
		childPath := append(append([]string(nil), path...), key)
		if err := w.state.checkNesting(len(childPath)); err != nil {
			return err
		}
		if err := w.state.accountKey(key); err != nil {
			return err
		}
		if err := w.state.accountTotalValue(); err != nil {
			return err
		}
		if err := w.state.accountTableEntry(); err != nil {
			return err
		}
		if err := w.emitTable(tables[key], childPath); err != nil {
			return err
		}
	}
	return nil
}

func (w *cfxMarshalWriter) beginBlock() error {
	if len(w.state.buf) > 0 && !bytes.HasSuffix(w.state.buf, []byte("\n\n")) {
		return w.state.writeByte('\n')
	}
	return nil
}

func (w *cfxMarshalWriter) formatSection(path []string) (string, error) {
	path = sourcePathWithoutIndexes(path)
	parts := make([]string, len(path))
	for i, key := range path {
		formatted, err := formatCanonicalCFXKey(key)
		if err != nil {
			return "", err
		}
		parts[i] = formatted
	}
	return strings.Join(parts, "."), nil
}

func sourcePathWithoutIndexes(path []string) []string {
	result := make([]string, 0, len(path))
	for _, part := range path {
		if _, ok := pathIndexComponent(part); ok {
			continue
		}
		result = append(result, part)
	}
	return result
}

func (w *cfxMarshalWriter) writeAssignment(path []string, key string, value Value) error {
	formattedKey, err := formatCanonicalCFXKey(key)
	if err != nil {
		return err
	}
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return err
	}
	fullPath := append(append([]string(nil), path...), key)
	pathText := assertionPath(fullPath)
	assertion, err := w.takeAssertion(pathText, normalized)
	if err != nil {
		return err
	}
	if assertion != "" {
		formattedKey += ":" + assertion
	}

	// Shared first-failed-dimension order for this assignment operation:
	// key bytes, then value dimensions (string/total/table/array), then the
	// table entry for this member, then output bytes on write.
	if err := w.state.accountKey(key); err != nil {
		return err
	}
	text, err := w.formatValue(normalized, len(path))
	if err != nil {
		return err
	}
	if err := w.state.accountTableEntry(); err != nil {
		return err
	}

	if err := w.state.writeString(formattedKey); err != nil {
		return err
	}
	if err := w.state.writeString(" = "); err != nil {
		return err
	}
	if err := w.state.writeString(text); err != nil {
		return err
	}
	return w.state.writeByte('\n')
}

func (w *cfxMarshalWriter) takeAssertion(path string, value Value) (string, error) {
	name, ok := w.document.Assertions[path]
	if !ok {
		return "", nil
	}
	if w.used[path] {
		return "", marshalUnsupported(fmt.Sprintf("duplicate type assertion for %q", path))
	}
	name = strings.ToLower(name)
	if !knownAssertion(name) {
		return "", marshalUnsupported(fmt.Sprintf("unknown type assertion %q", name))
	}
	if !assertionAccepts(name, value) {
		return "", marshalUnsupported(
			fmt.Sprintf("type assertion %q does not accept the assigned value", name),
		)
	}
	w.used[path] = true
	return name, nil
}

func (w *cfxMarshalWriter) formatValue(value Value, depth int) (string, error) {
	if err := w.state.checkNesting(depth); err != nil {
		return "", err
	}
	normalized, err := normalizeMarshalValue(value)
	if err != nil {
		return "", err
	}
	switch v := normalized.(type) {
	case String:
		if !utf8.ValidString(v.S) {
			return "", marshalUnsupported("CFX string contains invalid UTF-8")
		}
		// string bytes before total values
		if err := w.state.accountString(v.S); err != nil {
			return "", err
		}
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		if strings.ContainsRune(v.S, '\n') {
			return quoteCanonicalCFXMultiline(v.S), nil
		}
		return quoteCanonicalCFXBasic(v.S), nil

	case Int:
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		return strconv.FormatInt(v.I, 10), nil

	case Float:
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		return formatCanonicalFloat(v.F)

	case Bool:
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		if v.B {
			return "true", nil
		}
		return "false", nil

	case Null:
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		return "null", nil

	case Array:
		nextDepth := depth + 1
		if err := w.state.checkNesting(nextDepth); err != nil {
			return "", err
		}
		// total values before array-elements
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		if err := w.state.checkArrayElements(len(v.V)); err != nil {
			return "", err
		}
		if len(v.V) > 0 {
			leave, err := enterMarshalVisit(w.active, reflect.ValueOf(v.V))
			if err != nil {
				return "", err
			}
			defer leave()
		}
		parts := make([]string, len(v.V))
		for i, child := range v.V {
			parts[i], err = w.formatValue(child, nextDepth)
			if err != nil {
				return "", err
			}
		}
		return "[" + strings.Join(parts, ", ") + "]", nil

	case TableValue:
		nextDepth := depth + 1
		if err := w.state.checkNesting(nextDepth); err != nil {
			return "", err
		}
		if err := w.state.accountTotalValue(); err != nil {
			return "", err
		}
		if len(v.T) == 0 {
			return "{}", nil
		}
		leave, err := enterMarshalVisit(w.active, reflect.ValueOf(v.T))
		if err != nil {
			return "", err
		}
		defer leave()
		keys := sortedMarshalKeys(v.T)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			formattedKey, err := formatCanonicalCFXKey(key)
			if err != nil {
				return "", err
			}
			// inline member: key, value dimensions, table entry
			if err := w.state.accountKey(key); err != nil {
				return "", err
			}
			child, err := w.formatValue(v.T[key], nextDepth)
			if err != nil {
				return "", err
			}
			if err := w.state.accountTableEntry(); err != nil {
				return "", err
			}
			parts = append(parts, formattedKey+" = "+child)
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil

	default:
		return "", marshalUnsupported(fmt.Sprintf("unsupported semantic value %T", normalized))
	}
}

func formatCanonicalCFXKey(key string) (string, error) {
	if !utf8.ValidString(key) || key == "" || containsMarshalControl(key) {
		return "", marshalUnsupported(fmt.Sprintf("CFX key %q is not representable", key))
	}
	if validCanonicalBareKey(key) && key != "---" {
		return key, nil
	}
	return quoteCanonicalCFXBasic(key), nil
}

func quoteCanonicalCFXBasic(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if isMarshalControl(r) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quoteCanonicalCFXMultiline(s string) string {
	var b strings.Builder
	b.WriteString(`"""`)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteByte('\n')
		default:
			if isMarshalControl(r) {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteString(`"""`)
	return b.String()
}

// formatCanonicalFloat selects the specification's notation before emitting
// the shortest round-tripping decimal supplied by strconv.
func formatCanonicalFloat(value float64) (string, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "", &Error{
			Category: ErrorCategoryNonFiniteFloat,
			Message:  fmt.Sprintf("non-finite float %g cannot be represented", value),
		}
	}
	sign := ""
	if math.Signbit(value) {
		sign = "-"
		value = -value
	}
	if value == 0 {
		return sign + "0.0", nil
	}

	raw := strconv.FormatFloat(value, 'g', -1, 64)
	mantissa := raw
	exponent := 0
	index := strings.IndexByte(raw, 'e')
	if index < 0 {
		index = strings.IndexByte(raw, 'E')
	}
	if index >= 0 {
		mantissa = raw[:index]
		parsed, err := strconv.Atoi(raw[index+1:])
		if err != nil {
			return "", marshalUnsupported("float has an invalid canonical exponent")
		}
		exponent = parsed
	}
	integerPart := mantissa
	fractionPart := ""
	if index := strings.IndexByte(mantissa, '.'); index >= 0 {
		integerPart = mantissa[:index]
		fractionPart = mantissa[index+1:]
	}
	digits := integerPart + fractionPart
	decimalPosition := len(integerPart) + exponent
	leading := 0
	for leading < len(digits)-1 && digits[leading] == '0' {
		leading++
	}
	digits = digits[leading:]
	decimalPosition -= leading
	for len(digits) > 1 && digits[len(digits)-1] == '0' {
		digits = digits[:len(digits)-1]
	}

	decimalExponent := decimalPosition - 1
	if decimalExponent >= -6 && decimalExponent <= 20 {
		return sign + fixedDecimal(digits, decimalPosition), nil
	}
	scientific := digits[:1]
	if len(digits) > 1 {
		scientific += "." + digits[1:]
	}
	return sign + scientific + "e" + strconv.Itoa(decimalExponent), nil
}

func fixedDecimal(digits string, decimalPosition int) string {
	var result string
	switch {
	case decimalPosition <= 0:
		result = "0." + strings.Repeat("0", -decimalPosition) + digits
	case decimalPosition >= len(digits):
		result = digits + strings.Repeat("0", decimalPosition-len(digits))
	default:
		result = digits[:decimalPosition] + "." + digits[decimalPosition:]
	}
	if !strings.ContainsRune(result, '.') {
		result += ".0"
	}
	return result
}

func isMarshalControl(r rune) bool {
	return r < 0x20 || (r >= 0x7f && r <= 0x9f)
}

func containsMarshalControl(s string) bool {
	for _, r := range s {
		if isMarshalControl(r) {
			return true
		}
	}
	return false
}

func validCanonicalBareKey(key string) bool {
	if key == "" || !isCanonicalBareStart(key[0]) {
		return false
	}
	for i := 1; i < len(key); i++ {
		if !isCanonicalBareChar(key[i]) {
			return false
		}
	}
	return true
}

func isCanonicalBareStart(b byte) bool {
	return b == '_' || b == '-' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isCanonicalBareChar(b byte) bool {
	return isCanonicalBareStart(b) || (b >= '0' && b <= '9')
}

func isMarshalHSpace(b byte) bool { return b == ' ' || b == '\t' }
