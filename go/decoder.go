package cfx

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
)

// Decoder decodes CFX values into Go types.
type Decoder struct {
	strict bool
}

const maxDecodeDepth = 256

// New creates a Decoder. When strict is true, unknown keys in structs cause errors.
func New(strict bool) *Decoder {
	return &Decoder{strict: strict}
}

// Decode decodes a CFX Table into the value pointed to by v. The target v must
// be a pointer to a struct, map, or interface{}. Nil pointers are initialized.
func (d *Decoder) Decode(tbl Table, v any) error {
	if v == nil {
		return decodeErrorf("decode: target must not be nil")
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return decodeErrorf("decode: target must be a non-nil pointer, got %T", v)
	}
	return d.decodeTable(tbl, rv.Elem(), 0)
}

// decodeTable decodes a CFX Table into a reflect.Value. The target must be
// a struct, map, or interface{}.
func (d *Decoder) decodeTable(tbl Table, dst reflect.Value, depth int) error {
	if depth > maxDecodeDepth {
		return decodeErrorf("decode: nesting exceeds maximum depth of %d", maxDecodeDepth)
	}

	switch dst.Kind() {
	case reflect.Interface:
		return setAssignable(dst, tbl)

	case reflect.Map:
		return d.decodeTableToMap(tbl, dst, depth)

	case reflect.Struct:
		return d.decodeTableToStruct(tbl, dst, depth)

	default:
		return decodeErrorf("decode: cannot decode table into %s", dst.Kind())
	}
}

// decodeTableToStruct maps CFX table keys to struct fields. Fields are matched
// by cfx:"key" tag first, then by lowercased field name. Exported fields without
// a matching key are left at their zero value.
func (d *Decoder) decodeTableToStruct(tbl Table, dst reflect.Value, depth int) error {
	t := dst.Type()
	fieldCount := t.NumField()

	// Build a mapping of tag/field name to field index. Duplicate mappings are
	// ambiguous, so reject them instead of silently choosing the last field.
	fieldMap := make(map[string]int)
	fieldNames := make(map[string]string)
	for i := 0; i < fieldCount; i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("cfx")
		key := tag
		if key == "" {
			// Use lowercased field name as default key.
			key = strings.ToLower(f.Name)
		}
		if previous, exists := fieldNames[key]; exists {
			return decodeErrorf("decode: struct field collision for key %q between %s and %s", key, previous, f.Name)
		}
		fieldMap[key] = i
		fieldNames[key] = f.Name
	}

	// Iterate over the CFX table and assign values.
	for key, val := range tbl {
		idx, ok := fieldMap[key]
		if !ok {
			if d.strict {
				return decodeErrorf("decode: unknown key %q has no matching struct field", key)
			}
			continue
		}

		field := dst.Field(idx)
		if !field.CanSet() {
			continue
		}
		if err := d.decodeValue(val, field, depth); err != nil {
			return wrapDecodeError(err, "decode: key %q", key)
		}
	}

	return nil
}

// decodeTableToMap decodes a CFX table into a reflect.Value of kind Map.
func (d *Decoder) decodeTableToMap(tbl Table, dst reflect.Value, depth int) error {
	if dst.IsNil() {
		dst.Set(reflect.MakeMap(dst.Type()))
	}

	keyType := dst.Type().Key()
	valType := dst.Type().Elem()

	for key, val := range tbl {
		mk := reflect.ValueOf(key)
		if !mk.Type().AssignableTo(keyType) {
			if keyType.Kind() != reflect.String {
				return decodeErrorf("decode: map key type %s cannot hold string %q", keyType, key)
			}
			mk = mk.Convert(keyType)
		}

		// Create a new value of the map's value type and decode into it.
		mv := reflect.New(valType).Elem()
		if err := d.decodeValue(val, mv, depth); err != nil {
			return wrapDecodeError(err, "decode: key %q", key)
		}
		dst.SetMapIndex(mk, mv)
	}

	return nil
}

// decodeValue decodes a single CFX value into a reflect.Value.
func (d *Decoder) decodeValue(val Value, dst reflect.Value, depth int) error {
	// Null decodes only into nullable targets: pointers, interfaces, maps, and
	// slices are set to nil; any other target is rejected. This runs before
	// the interface shortcut so an interface target receives nil rather than a
	// Null{} value, and before the pointer branch so a pointer is not allocated.
	if _, ok := val.(Null); ok {
		return d.decodeNull(dst)
	}

	// Reject manually constructed non-finite floats before the interface
	// shortcut so that interface targets fail too.
	if fv, ok := val.(Float); ok && (math.IsNaN(fv.F) || math.IsInf(fv.F, 0)) {
		return &Error{
			Category: ErrorCategoryNonFiniteFloat,
			Message:  fmt.Sprintf("decode: non-finite float %g cannot be decoded", fv.F),
		}
	}

	// Handle interface{} targets.
	if dst.Kind() == reflect.Interface {
		return setAssignable(dst, val)
	}

	// Handle pointer targets: allocate and decode into the element.
	if dst.Kind() == reflect.Ptr {
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return d.decodeValue(val, dst.Elem(), depth)
	}

	switch v := val.(type) {
	case String:
		return d.decodeString(v.S, dst)
	case Int:
		return d.decodeInt(v.I, dst)
	case Float:
		return d.decodeFloat(v.F, dst)
	case Bool:
		return d.decodeBool(v.B, dst)
	case Array:
		return d.decodeArray(v.V, dst, depth+1)
	case TableValue:
		return d.decodeTable(v.T, dst, depth+1)
	default:
		return decodeErrorf("decode: unsupported value type %T", val)
	}
}

// decodeString decodes a string value into a target field.
func (d *Decoder) decodeString(s string, dst reflect.Value) error {
	switch dst.Kind() {
	case reflect.String:
		dst.SetString(s)
	case reflect.Interface:
		return setAssignable(dst, s)
	default:
		return decodeErrorf("decode: cannot decode string into %s", dst.Kind())
	}
	return nil
}

// decodeInt decodes an integer value into a target field with overflow checks.
func (d *Decoder) decodeInt(n int64, dst reflect.Value) error {
	switch dst.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if dst.OverflowInt(n) {
			return decodeErrorf("decode: integer %d overflows %s", n, dst.Type())
		}
		dst.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if n < 0 {
			return decodeErrorf("decode: negative integer %d cannot decode into %s", n, dst.Type())
		}
		if dst.OverflowUint(uint64(n)) {
			return decodeErrorf("decode: integer %d overflows %s", n, dst.Type())
		}
		dst.SetUint(uint64(n))
	case reflect.Float32, reflect.Float64:
		f := float64(n)
		if dst.OverflowFloat(f) {
			return decodeErrorf("decode: integer %d overflows %s", n, dst.Type())
		}
		// The stored value is narrowed to the target's precision, so the
		// round-trip check uses the value that will actually be stored.
		if dst.Kind() == reflect.Float32 {
			f = float64(float32(n))
		}
		// Accept only when the stored float is finite and exactly
		// round-trippable to the original integer. The range guard avoids
		// implementation-dependent float-to-int conversion at the int64 edge.
		if f >= math.MaxInt64 || f < math.MinInt64 || int64(f) != n {
			return decodeErrorf("decode: integer %d is not exactly representable as %s", n, dst.Type())
		}
		dst.SetFloat(f)
	case reflect.Interface:
		return setAssignable(dst, n)
	default:
		return decodeErrorf("decode: cannot decode integer into %s", dst.Kind())
	}
	return nil
}

// decodeFloat decodes a float value into a target field with overflow checks.
// Non-finite floats are rejected even when constructed manually.
func (d *Decoder) decodeFloat(f float64, dst reflect.Value) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return &Error{
			Category: ErrorCategoryNonFiniteFloat,
			Message:  fmt.Sprintf("decode: non-finite float %g cannot be decoded", f),
		}
	}
	switch dst.Kind() {
	case reflect.Float32, reflect.Float64:
		if dst.OverflowFloat(f) {
			return decodeErrorf("decode: float %g overflows %s", f, dst.Type())
		}
		dst.SetFloat(f)
	case reflect.Interface:
		return setAssignable(dst, f)
	default:
		return decodeErrorf("decode: cannot decode float into %s", dst.Kind())
	}
	return nil
}

// decodeBool decodes a boolean value into a target field.
func (d *Decoder) decodeBool(b bool, dst reflect.Value) error {
	switch dst.Kind() {
	case reflect.Bool:
		dst.SetBool(b)
	case reflect.Interface:
		return setAssignable(dst, b)
	default:
		return decodeErrorf("decode: cannot decode bool into %s", dst.Kind())
	}
	return nil
}

// decodeNull sets nullable targets (pointer, interface, map, slice) to nil.
// Non-nullable targets are rejected; null is never filled with a scalar zero.
func (d *Decoder) decodeNull(dst reflect.Value) error {
	switch dst.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map, reflect.Slice:
		dst.Set(reflect.Zero(dst.Type()))
	default:
		return decodeErrorf("decode: cannot decode null into %s", dst.Kind())
	}
	return nil
}

// decodeArray decodes a CFX array into a target slice or array.
func (d *Decoder) decodeArray(vals []Value, dst reflect.Value, depth int) error {
	if depth > maxDecodeDepth {
		return decodeErrorf("decode: nesting exceeds maximum depth of %d", maxDecodeDepth)
	}
	switch dst.Kind() {
	case reflect.Slice:
		if dst.IsNil() {
			dst.Set(reflect.MakeSlice(dst.Type(), 0, len(vals)))
		}
		elemType := dst.Type().Elem()
		for i, val := range vals {
			elem := reflect.New(elemType).Elem()
			if err := d.decodeValue(val, elem, depth); err != nil {
				return wrapDecodeError(err, "decode: array index %d", i)
			}
			dst.Set(reflect.Append(dst, elem))
		}

	case reflect.Array:
		if len(vals) > dst.Len() {
			return decodeErrorf("decode: array has %d elements but destination has size %d", len(vals), dst.Len())
		}
		for i, val := range vals {
			elem := dst.Index(i)
			if err := d.decodeValue(val, elem, depth); err != nil {
				return wrapDecodeError(err, "decode: array index %d", i)
			}
		}

	case reflect.Interface:
		return setAssignable(dst, vals)

	default:
		return decodeErrorf("decode: cannot decode array into %s", dst.Kind())
	}
	return nil
}

// DecodeValue decodes a single CFX Value into the target. This is used by
// Unmarshal for top-level value targets.
func DecodeValue(val Value, v any) error {
	if v == nil {
		return decodeErrorf("decode: target must not be nil")
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Ptr || rv.IsNil() {
		return decodeErrorf("decode: target must be a non-nil pointer, got %T", v)
	}
	d := New(false)
	return d.decodeValue(val, rv.Elem(), 0)
}

func decodeErrorf(format string, args ...any) *Error {
	return &Error{Message: fmt.Sprintf(format, args...)}
}

func wrapDecodeError(cause error, format string, args ...any) *Error {
	wrapped := &Error{Message: fmt.Sprintf(format, args...), Cause: cause}
	var structured *Error
	if errors.As(cause, &structured) {
		wrapped.Category = structured.Category
	}
	return wrapped
}

func setAssignable(dst reflect.Value, src any) error {
	sv := reflect.ValueOf(src)
	if !sv.Type().AssignableTo(dst.Type()) {
		return decodeErrorf("decode: cannot assign %s to %s", sv.Type(), dst.Type())
	}
	dst.Set(sv)
	return nil
}
