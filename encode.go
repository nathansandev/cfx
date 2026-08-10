package cfx

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// These limits mirror the parser limits so marshaled output remains readable
// by the CFX parser. They stay local to avoid coupling package boundaries.
const (
	marshalMaxNestingDepth  = 256
	marshalMaxArrayElements = 100_000
)

// encoder serializes a CFX table into text. The classic flag selects the
// string-only Classic grammar; otherwise the typed Extended grammar is used.
type encoder struct {
	classic bool
	b       strings.Builder
	active  map[visitKey]struct{}
}

// visitKey identifies a reference-bearing Go value currently being converted
// or emitted. Tracking only the active recursion path permits shared values
// while rejecting cycles.
type visitKey struct {
	kind reflect.Kind
	ptr  uintptr
}

// reflectState tracks recursive conversion of Go values.
type reflectState struct {
	active map[visitKey]struct{}
}

// enterVisit marks a reference-bearing value as active and returns a cleanup
// function. A value is removed when recursion unwinds, so repeated references
// that are not cyclic remain valid.
func enterVisit(active map[visitKey]struct{}, kind reflect.Kind, ptr uintptr) (func(), error) {
	if ptr == 0 {
		return func() {}, nil
	}
	key := visitKey{kind: kind, ptr: ptr}
	if _, exists := active[key]; exists {
		return nil, &cfxdata.Error{Message: "marshal: cyclic value cannot be represented"}
	}
	active[key] = struct{}{}
	return func() { delete(active, key) }, nil
}

// checkMarshalDepth applies the same nesting limit used by the parser so a
// successful marshal remains representable by the CFX reader.
func checkMarshalDepth(depth int) error {
	if depth > marshalMaxNestingDepth {
		return &cfxdata.Error{
			Message: fmt.Sprintf(
				"marshal: nesting exceeds maximum depth of %d",
				marshalMaxNestingDepth,
			),
		}
	}
	return nil
}

// encode converts v into CFX text. v may be a struct, map, or pointer to
// either; cfxdata values (from Parse) are accepted as-is. The top-level value
// must be a table (struct or map). When classic is true, the string-only
// Classic grammar is used; otherwise the typed Extended grammar is used.
func encode(v any, classic bool) ([]byte, error) {
	val, err := toValue(v)
	if err != nil {
		return nil, err
	}
	tbl, ok := val.(cfxdata.TableValue)
	if !ok {
		return nil, &cfxdata.Error{
			Message: "marshal: top-level value must be a struct or map",
		}
	}
	e := &encoder{
		classic: classic,
		active:  make(map[visitKey]struct{}),
	}
	if err := e.emitTable(tbl.T, nil); err != nil {
		return nil, err
	}
	return []byte(e.b.String()), nil
}

// toValue converts any Go value into the cfxdata value model. cfxdata values
// pass through unchanged so that Unmarshal results can be re-marshaled.
func toValue(v any) (cfxdata.Value, error) {
	if v == nil {
		return cfxdata.Null{}, nil
	}
	if cv, ok := v.(cfxdata.Value); ok {
		return cv, nil
	}
	return toReflectValue(reflect.ValueOf(v))
}

// toReflectValue converts a reflected Go value into the cfxdata value model.
func toReflectValue(rv reflect.Value) (cfxdata.Value, error) {
	return toReflectValueState(rv, &reflectState{active: make(map[visitKey]struct{})}, 0)
}

// toReflectValueState converts a reflected Go value while enforcing resource
// limits and detecting cycles in maps, slices, and pointers.
func toReflectValueState(rv reflect.Value, state *reflectState, depth int) (cfxdata.Value, error) {
	if err := checkMarshalDepth(depth); err != nil {
		return nil, err
	}
	if rv.IsValid() && rv.CanInterface() {
		if cv, ok := rv.Interface().(cfxdata.Value); ok {
			return cv, nil
		}
	}

	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface:
		if rv.IsNil() {
			return cfxdata.Null{}, nil
		}
		if rv.Kind() == reflect.Ptr {
			leave, err := enterVisit(state.active, rv.Kind(), rv.Pointer())
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		return toReflectValueState(rv.Elem(), state, depth+1)

	case reflect.String:
		return cfxdata.String{S: rv.String()}, nil

	case reflect.Bool:
		return cfxdata.Bool{B: rv.Bool()}, nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cfxdata.Int{I: rv.Int()}, nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, &cfxdata.Error{
				Message: fmt.Sprintf("marshal: unsigned integer %d overflows int64", u),
			}
		}
		return cfxdata.Int{I: int64(u)}, nil

	case reflect.Uintptr:
		u := rv.Uint()
		if u > math.MaxInt64 {
			return nil, &cfxdata.Error{
				Message: fmt.Sprintf("marshal: unsigned integer %d overflows int64", u),
			}
		}
		return cfxdata.Int{I: int64(u)}, nil

	case reflect.Float32, reflect.Float64:
		return cfxdata.Float{F: rv.Float()}, nil

	case reflect.Slice, reflect.Array:
		n := rv.Len()
		if n > marshalMaxArrayElements {
			return nil, &cfxdata.Error{
				Message: fmt.Sprintf(
					"marshal: array exceeds maximum element count of %d",
					marshalMaxArrayElements,
				),
			}
		}
		var leave func()
		if rv.Kind() == reflect.Slice && n > 0 {
			var err error
			leave, err = enterVisit(state.active, rv.Kind(), rv.Pointer())
			if err != nil {
				return nil, err
			}
			defer leave()
		}
		vals := make([]cfxdata.Value, 0, n)
		for i := 0; i < n; i++ {
			ev, err := toReflectValueState(rv.Index(i), state, depth+1)
			if err != nil {
				return nil, err
			}
			vals = append(vals, ev)
		}
		return cfxdata.Array{V: vals}, nil

	case reflect.Map:
		if rv.IsNil() {
			return cfxdata.TableValue{T: make(cfxdata.Table)}, nil
		}
		leave, err := enterVisit(state.active, rv.Kind(), rv.Pointer())
		if err != nil {
			return nil, err
		}
		defer leave()
		tbl := make(cfxdata.Table, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			k := iter.Key()
			if k.Kind() != reflect.String {
				return nil, &cfxdata.Error{
					Message: fmt.Sprintf("marshal: map key type %s is not a string", k.Type()),
				}
			}
			mv, err := toReflectValueState(iter.Value(), state, depth+1)
			if err != nil {
				return nil, err
			}
			tbl[k.String()] = mv
		}
		return cfxdata.TableValue{T: tbl}, nil

	case reflect.Struct:
		return structToTable(rv, state, depth)

	default:
		return nil, &cfxdata.Error{
			Message: fmt.Sprintf("marshal: unsupported type %s", rv.Type()),
		}
	}
}

// structToTable maps exported struct fields to table keys. Fields are matched
// by cfx:"key" tag first, then by lowercased field name, mirroring the
// decoder's field resolution.
func structToTable(rv reflect.Value, state *reflectState, depth int) (cfxdata.Value, error) {
	t := rv.Type()
	tbl := make(cfxdata.Table)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		key := f.Tag.Get("cfx")
		if key == "" {
			key = strings.ToLower(f.Name)
		}
		if _, exists := tbl[key]; exists {
			return nil, &cfxdata.Error{
				Message: fmt.Sprintf("marshal: struct field collision for key %q", key),
			}
		}
		fv, err := toReflectValueState(rv.Field(i), state, depth+1)
		if err != nil {
			return nil, err
		}
		tbl[key] = fv
	}
	return cfxdata.TableValue{T: tbl}, nil
}

// emitTable writes a table. Nested tables become sections ([key] or [a.b]);
// all other values become key = value assignments. Keys are emitted in sorted
// order for deterministic output. path is also used to enforce the section
// nesting limit shared with the parser.
func (e *encoder) emitTable(tbl cfxdata.Table, path []string) error {
	if len(path) > marshalMaxNestingDepth {
		return checkMarshalDepth(len(path))
	}
	leave, err := enterVisit(e.active, reflect.Map, reflect.ValueOf(tbl).Pointer())
	if err != nil {
		return err
	}
	defer leave()

	for _, key := range sortedKeys(tbl) {
		if err := validateKey(key); err != nil {
			return err
		}
		val := tbl[key]
		if isNilValue(val) {
			return &cfxdata.Error{Message: "marshal: nil value cannot be represented"}
		}
		if tv, ok := val.(cfxdata.TableValue); ok {
			if e.classic && len(path) > 0 {
				return &cfxdata.Error{
					Message: fmt.Sprintf(
						"marshal: nested section %q is not representable in Classic mode", key),
				}
			}
			newPath := append(append([]string(nil), path...), key)
			// Emit a header only when the table is empty or holds direct
			// values; tables that only contain sub-tables are represented by
			// their dotted sub-section headers alone ([a.b] implies [a]).
			if len(tv.T) == 0 || hasScalars(tv.T) {
				e.writeSection(newPath)
			}
			if err := e.emitTable(tv.T, newPath); err != nil {
				return err
			}
			continue
		}
		e.b.WriteString(key)
		e.b.WriteString(" = ")
		if e.classic {
			if err := e.emitClassicValue(val); err != nil {
				return err
			}
		} else if err := e.emitExtendedValue(val, 0); err != nil {
			return err
		}
		e.b.WriteByte('\n')
	}
	return nil
}

// writeSection writes a section header such as [server] or [deploy.registry],
// separated from preceding content by a blank line.
func (e *encoder) writeSection(path []string) {
	if e.b.Len() > 0 && !strings.HasSuffix(e.b.String(), "\n\n") {
		e.b.WriteByte('\n')
	}
	e.b.WriteByte('[')
	for i, p := range path {
		if i > 0 {
			e.b.WriteByte('.')
		}
		e.b.WriteString(p)
	}
	e.b.WriteString("]\n")
}

// emitClassicValue writes a value in Classic grammar, where every value is a
// raw string. Non-string scalars are stringified; arrays and tables cannot be
// represented and are rejected. Leading/trailing whitespace is also rejected
// because the Classic parser trims it from values.
func (e *encoder) emitClassicValue(val cfxdata.Value) error {
	if isNilValue(val) {
		return &cfxdata.Error{Message: "marshal: nil value cannot be represented"}
	}
	switch v := val.(type) {
	case cfxdata.String:
		if strings.ContainsAny(v.S, "\n\r#") || strings.TrimSpace(v.S) != v.S {
			return &cfxdata.Error{
				Message: "marshal: Classic value contains unsupported whitespace, a newline, or '#' and cannot be represented",
			}
		}
		e.b.WriteString(v.S)
	case cfxdata.Int:
		e.b.WriteString(strconv.FormatInt(v.I, 10))
	case cfxdata.Float:
		s, err := formatFloat(v.F)
		if err != nil {
			return err
		}
		e.b.WriteString(s)
	case cfxdata.Bool:
		if v.B {
			e.b.WriteString("true")
		} else {
			e.b.WriteString("false")
		}
	case cfxdata.Null:
		e.b.WriteString("null")
	default:
		return &cfxdata.Error{
			Message: fmt.Sprintf("marshal: value of type %d is not representable in Classic mode", val.Type()),
		}
	}
	return nil
}

// emitExtendedValue writes a typed value: quoted strings, decimal numbers,
// booleans, null, arrays, and inline tables.
func (e *encoder) emitExtendedValue(val cfxdata.Value, depth int) error {
	if isNilValue(val) {
		return &cfxdata.Error{Message: "marshal: nil value cannot be represented"}
	}
	switch v := val.(type) {
	case cfxdata.String:
		e.b.WriteString(quoteString(v.S))
	case cfxdata.Int:
		e.b.WriteString(strconv.FormatInt(v.I, 10))
	case cfxdata.Float:
		s, err := formatFloat(v.F)
		if err != nil {
			return err
		}
		e.b.WriteString(s)
	case cfxdata.Bool:
		if v.B {
			e.b.WriteString("true")
		} else {
			e.b.WriteString("false")
		}
	case cfxdata.Null:
		e.b.WriteString("null")
	case cfxdata.Array:
		if len(v.V) > marshalMaxArrayElements {
			return &cfxdata.Error{
				Message: fmt.Sprintf(
					"marshal: array exceeds maximum element count of %d",
					marshalMaxArrayElements,
				),
			}
		}
		nextDepth := depth + 1
		if err := checkMarshalDepth(nextDepth); err != nil {
			return err
		}
		var leave func()
		if len(v.V) > 0 {
			var err error
			leave, err = enterVisit(e.active, reflect.Slice, reflect.ValueOf(v.V).Pointer())
			if err != nil {
				return err
			}
			defer leave()
		}
		e.b.WriteByte('[')
		for i, item := range v.V {
			if i > 0 {
				e.b.WriteString(", ")
			}
			if err := e.emitExtendedValue(item, nextDepth); err != nil {
				return err
			}
		}
		e.b.WriteByte(']')
	case cfxdata.TableValue:
		nextDepth := depth + 1
		if err := checkMarshalDepth(nextDepth); err != nil {
			return err
		}
		if len(v.T) == 0 {
			e.b.WriteString("{}")
			return nil
		}
		leave, err := enterVisit(e.active, reflect.Map, reflect.ValueOf(v.T).Pointer())
		if err != nil {
			return err
		}
		defer leave()
		e.b.WriteString("{ ")
		for i, key := range sortedKeys(v.T) {
			if err := validateKey(key); err != nil {
				return err
			}
			if i > 0 {
				e.b.WriteString(", ")
			}
			e.b.WriteString(key)
			e.b.WriteString(" = ")
			if err := e.emitExtendedValue(v.T[key], nextDepth); err != nil {
				return err
			}
		}
		e.b.WriteString(" }")
	default:
		return &cfxdata.Error{
			Message: fmt.Sprintf("marshal: unsupported value type %d", val.Type()),
		}
	}
	return nil
}

// quoteString writes a double-quoted string with the escape sequences the
// lexer and parser understand: \" \\ \n \r \t and \uXXXX for other control
// bytes. It copies bytes rather than ranging over runes so invalid UTF-8 is
// preserved instead of silently being replaced with U+FFFD.
func quoteString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 || c == 0x7F {
				fmt.Fprintf(&b, `\u%04X`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// isNilValue detects both a nil cfxdata.Value interface and a typed nil
// pointer stored inside one. Malformed values must return errors rather than
// panic while the encoder reports their type.
func isNilValue(val cfxdata.Value) bool {
	if val == nil {
		return true
	}
	rv := reflect.ValueOf(val)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map,
		reflect.Ptr, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

// formatFloat formats a float so the lexer re-reads it as a float token:
// 'g' formatting with a trailing ".0" when the result has no decimal point
// or exponent. Non-finite values have no textual representation and error.
func formatFloat(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", &cfxdata.Error{
			Message: fmt.Sprintf("marshal: non-finite float %g cannot be represented", f),
		}
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return s, nil
}

// validateKey rejects keys that the lexer cannot tokenize as bare keys:
// empty keys, keys starting with a digit, keys containing characters outside
// [A-Za-z0-9_-], and the reserved keywords true, false, and null.
func validateKey(key string) error {
	if key == "" {
		return &cfxdata.Error{Message: "marshal: empty key cannot be represented as a bare key"}
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-'
		if i > 0 {
			ok = ok || (c >= '0' && c <= '9')
		}
		if !ok {
			return &cfxdata.Error{
				Message: fmt.Sprintf("marshal: key %q cannot be represented as a bare key", key),
			}
		}
	}
	switch key {
	case "true", "false", "null":
		return &cfxdata.Error{
			Message: fmt.Sprintf("marshal: key %q is a reserved keyword and cannot be used as a bare key", key),
		}
	}
	return nil
}

// hasScalars reports whether the table holds at least one non-table value.
func hasScalars(tbl cfxdata.Table) bool {
	for _, v := range tbl {
		if _, ok := v.(cfxdata.TableValue); !ok {
			return true
		}
	}
	return false
}

// sortedKeys returns the table keys in sorted order for deterministic output.
func sortedKeys(tbl cfxdata.Table) []string {
	keys := make([]string, 0, len(tbl))
	for k := range tbl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
