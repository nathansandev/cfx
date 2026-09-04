package cfx

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// These limits mirror the parser limits so marshaled output remains readable
// by the CFX parser.
const (
	marshalMaxNestingDepth  = 256
	marshalMaxArrayElements = 100_000
)

// Marshal serializes v into canonical configuration text. The target v must
// be a struct, map, Document, or pointer to one of those; values from a
// parsed Document (such as doc.Root) are accepted as-is. opts.Mode selects
// CONF, INI, or CFX. ModeAuto is rejected because a byte slice has no
// filename. Output is deterministic: keys are emitted in sorted order.
func Marshal(v any, opts Options) ([]byte, error) {
	if err := validateMarshalMode(opts.Mode); err != nil {
		return nil, err
	}
	limits, err := normalizeOptions(opts)
	if err != nil {
		return nil, err
	}
	root, assertions, err := marshalInput(v)
	if err != nil {
		return nil, err
	}
	data, err := marshalCanonical(root, assertions, opts.Mode)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limits.outputBytes {
		return nil, &Error{
			Category: ErrorCategoryResourceLimit,
			Message:  fmt.Sprintf("output exceeds limit of %d bytes", limits.outputBytes),
		}
	}
	return data, nil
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
			Category:  ErrorCategoryIOFailure,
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
	kind reflect.Kind
	ptr  uintptr
}

type marshalReflectState struct {
	active map[marshalVisitKey]struct{}
}

func enterMarshalVisit(active map[marshalVisitKey]struct{}, kind reflect.Kind, ptr uintptr) (func(), error) {
	if ptr == 0 {
		return func() {}, nil
	}
	key := marshalVisitKey{kind: kind, ptr: ptr}
	if _, exists := active[key]; exists {
		return nil, marshalUnsupported("cyclic value cannot be represented")
	}
	active[key] = struct{}{}
	return func() { delete(active, key) }, nil
}

func checkMarshalDepth(depth int) error {
	if depth > marshalMaxNestingDepth {
		return &Error{
			Category: ErrorCategoryResourceLimit,
			Message: fmt.Sprintf(
				"nesting exceeds maximum depth of %d",
				marshalMaxNestingDepth,
			),
		}
	}
	return nil
}

func marshalInput(v any) (Table, map[string]string, error) {
	switch value := v.(type) {
	case Document:
		return value.Root, copyAssertions(value.Assertions), nil
	case *Document:
		if value == nil {
			return nil, nil, marshalUnsupported("top-level value must be a struct, map, or Document")
		}
		return value.Root, copyAssertions(value.Assertions), nil
	}

	value, err := marshalReflectValue(
		reflect.ValueOf(v),
		&marshalReflectState{active: make(map[marshalVisitKey]struct{})},
		0,
	)
	if err != nil {
		return nil, nil, err
	}
	table, ok, err := marshalTable(value)
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return nil, nil, marshalUnsupported("top-level value must be a struct, map, or Document")
	}
	return table, nil, nil
}

func copyAssertions(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for path, assertion := range src {
		dst[path] = assertion
	}
	return dst
}

// marshalReflectValue converts a reflected Go value into the root Value
// model. Root Value implementations pass through unchanged, while ordinary
// Go values are converted recursively.
func marshalReflectValue(rv reflect.Value, state *marshalReflectState, depth int) (Value, error) {
	if err := checkMarshalDepth(depth); err != nil {
		return nil, err
	}
	if !rv.IsValid() {
		return Null{}, nil
	}
	if rv.CanInterface() {
		if value, ok := rv.Interface().(Value); ok {
			return value, nil
		}
	}

	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return Null{}, nil
		}
		if rv.Kind() == reflect.Ptr {
			leave, err := enterMarshalVisit(state.active, rv.Kind(), rv.Pointer())
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		return marshalReflectValue(rv.Elem(), state, depth+1)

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
		if n > marshalMaxArrayElements {
			return nil, &Error{
				Category: ErrorCategoryResourceLimit,
				Message: fmt.Sprintf(
					"array exceeds maximum element count of %d",
					marshalMaxArrayElements,
				),
			}
		}
		var leave func()
		if rv.Kind() == reflect.Slice && n > 0 {
			var err error
			leave, err = enterMarshalVisit(state.active, rv.Kind(), rv.Pointer())
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		values := make([]Value, 0, n)
		for i := 0; i < n; i++ {
			value, err := marshalReflectValue(rv.Index(i), state, depth+1)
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
		leave, err := enterMarshalVisit(state.active, rv.Kind(), rv.Pointer())
		if err != nil {
			return nil, err
		}
		defer leave()
		table := make(Table, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			value, err := marshalReflectValue(iter.Value(), state, depth+1)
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
		value, err := marshalReflectValue(rv.Field(i), state, depth+1)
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

// marshalTableEntries separates direct scalar values from child tables while
// preserving the root Value model. Keys are sorted by their decoded bytes by
// the callers after the mode-specific key rules have been checked.
func marshalTableEntries(tbl Table) (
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
		if table, ok := value.(TableValue); ok {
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
func marshalCanonical(root Table, assertions map[string]string, mode Mode) ([]byte, error) {
	switch mode {
	case ModeConf:
		if len(assertions) != 0 {
			return nil, marshalUnsupported("CONF cannot represent CFX type assertions")
		}
		return marshalCONF(root)
	case ModeIni:
		if len(assertions) != 0 {
			return nil, marshalUnsupported("INI cannot represent CFX type assertions")
		}
		return marshalINI(root)
	case ModeCfx:
		return marshalCFX(root, assertions)
	default:
		return nil, &Error{
			Category: ErrorCategoryInvalidMode,
			Message:  fmt.Sprintf("invalid mode %d", mode),
		}
	}
}

type marshalLineFormatter func(Value) (string, error)

func marshalCONF(root Table) ([]byte, error) {
	return marshalLineDocument(root, formatCanonicalCONFValue, "CONF")
}

func marshalINI(root Table) ([]byte, error) {
	return marshalLineDocument(root, formatCanonicalINIValue, "INI")
}

func marshalLineDocument(root Table, formatValue marshalLineFormatter, language string) ([]byte, error) {
	rootBlock, err := marshalLineBlock(root, "", formatValue, language)
	if err != nil {
		return nil, err
	}
	blocks := make([]string, 0, len(root)+1)
	if rootBlock != "" {
		blocks = append(blocks, rootBlock)
	}
	_, sectionKeys, _, sections, err := marshalTableEntries(root)
	if err != nil {
		return nil, err
	}
	for _, key := range sectionKeys {
		if err := validateLineKey(key, language); err != nil {
			return nil, err
		}
		block, err := marshalLineBlock(
			sections[key],
			"["+key+"]",
			formatValue,
			language,
		)
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, block)
	}
	if len(blocks) == 0 {
		return []byte{}, nil
	}
	return []byte(strings.Join(blocks, "\n\n") + "\n"), nil
}

func marshalLineBlock(
	tbl Table,
	header string,
	formatValue marshalLineFormatter,
	language string,
) (string, error) {
	scalarKeys, tableKeys, scalars, _, err := marshalTableEntries(tbl)
	if err != nil {
		return "", err
	}
	if header != "" && len(tableKeys) != 0 {
		return "", marshalUnsupported(
			fmt.Sprintf("%s does not support nested sections", language),
		)
	}
	lines := make([]string, 0, len(scalarKeys)+1)
	if header != "" {
		lines = append(lines, header)
	}
	for _, key := range scalarKeys {
		if err := validateLineKey(key, language); err != nil {
			return "", err
		}
		text, err := formatValue(scalars[key])
		if err != nil {
			return "", err
		}
		if text == "" {
			lines = append(lines, key+" =")
		} else {
			lines = append(lines, key+" = "+text)
		}
	}
	return strings.Join(lines, "\n"), nil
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
	b           strings.Builder
	assertions  map[string]string
	used        map[string]bool
	active      map[marshalVisitKey]struct{}
}

func marshalCFX(root Table, assertions map[string]string) ([]byte, error) {
	writer := &cfxMarshalWriter{
		assertions: assertions,
		used:       make(map[string]bool),
		active:     make(map[marshalVisitKey]struct{}),
	}
	if err := writer.emitTable(root, nil); err != nil {
		return nil, err
	}
	for path := range assertions {
		if !writer.used[path] {
			return nil, marshalUnsupported(
				fmt.Sprintf("type assertion %q is not attached to an assignment", path),
			)
		}
	}
	if writer.b.Len() == 0 {
		return []byte{}, nil
	}
	return []byte(writer.b.String()), nil
}

func (w *cfxMarshalWriter) emitTable(tbl Table, path []string) error {
	if err := checkMarshalDepth(len(path)); err != nil {
		return err
	}
	leave, err := enterMarshalVisit(
		w.active,
		reflect.Map,
		reflect.ValueOf(tbl).Pointer(),
	)
	if err != nil {
		return err
	}
	defer leave()

	scalarKeys, tableKeys, scalars, tables, err := marshalTableEntries(tbl)
	if err != nil {
		return err
	}
	if len(path) == 0 {
		if len(scalarKeys) > 0 {
			w.beginBlock()
			for _, key := range scalarKeys {
				if err := w.writeAssignment(nil, key, scalars[key]); err != nil {
					return err
				}
			}
		}
	} else if len(tbl) == 0 || len(scalarKeys) > 0 {
		header, err := w.formatSection(path)
		if err != nil {
			return err
		}
		w.beginBlock()
		w.b.WriteByte('[')
		w.b.WriteString(header)
		w.b.WriteString("]\n")
		for _, key := range scalarKeys {
			if err := w.writeAssignment(path, key, scalars[key]); err != nil {
				return err
			}
		}
	}

	for _, key := range tableKeys {
		childPath := append(append([]string(nil), path...), key)
		if err := w.emitTable(tables[key], childPath); err != nil {
			return err
		}
	}
	return nil
}

func (w *cfxMarshalWriter) beginBlock() {
	if w.b.Len() > 0 && !strings.HasSuffix(w.b.String(), "\n\n") {
		w.b.WriteByte('\n')
	}
}

func (w *cfxMarshalWriter) formatSection(path []string) (string, error) {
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
	pathText := strings.Join(fullPath, ".")
	assertion, err := w.takeAssertion(pathText, normalized)
	if err != nil {
		return err
	}
	if assertion != "" {
		formattedKey += ":" + assertion
	}
	text, err := w.formatValue(normalized, len(path))
	if err != nil {
		return err
	}
	w.b.WriteString(formattedKey)
	w.b.WriteString(" = ")
	w.b.WriteString(text)
	w.b.WriteByte('\n')
	return nil
}

func (w *cfxMarshalWriter) takeAssertion(path string, value Value) (string, error) {
	name, ok := w.assertions[path]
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
	if err := checkMarshalDepth(depth); err != nil {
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
		if strings.ContainsRune(v.S, '\n') {
			return quoteCanonicalCFXMultiline(v.S), nil
		}
		return quoteCanonicalCFXBasic(v.S), nil

	case Int:
		return strconv.FormatInt(v.I, 10), nil

	case Float:
		return formatCanonicalFloat(v.F)

	case Bool:
		if v.B {
			return "true", nil
		}
		return "false", nil

	case Null:
		return "null", nil

	case Array:
		nextDepth := depth + 1
		if err := checkMarshalDepth(nextDepth); err != nil {
			return "", err
		}
		if len(v.V) > marshalMaxArrayElements {
			return "", &Error{
				Category: ErrorCategoryResourceLimit,
				Message: fmt.Sprintf(
					"array exceeds maximum element count of %d",
					marshalMaxArrayElements,
				),
			}
		}
		if len(v.V) > 0 {
			leave, err := enterMarshalVisit(
				w.active,
				reflect.Slice,
				reflect.ValueOf(v.V).Pointer(),
			)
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
		if err := checkMarshalDepth(nextDepth); err != nil {
			return "", err
		}
		if len(v.T) == 0 {
			return "{}", nil
		}
		leave, err := enterMarshalVisit(
			w.active,
			reflect.Map,
			reflect.ValueOf(v.T).Pointer(),
		)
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
			child, err := w.formatValue(v.T[key], nextDepth)
			if err != nil {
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
	if validCanonicalBareKey(key) {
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
