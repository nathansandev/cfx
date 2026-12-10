package config

import (
	"errors"
	"fmt"
	"math"

	"github.com/nathansandev/cfx/cfxq/query"
	cfx "github.com/nathansandev/cfx/go"
)

// CheckRepresentable reports whether v can be emitted in format without
// calling the encoder. Configuration formats require a single object root.
// CONF and INI accept only strings and one-level section tables. CFX accepts
// all supported query kinds; non-finite floats fail. Assertions are allowed
// only for CFX and must not be treated as object keys.
//
// index is the query result index for diagnostics (-1 when unknown).
func CheckRepresentable(v query.Value, format OutputFormat, assertions map[string]string, index int) error {
	mode, err := format.ToLanguageMode()
	if err != nil {
		return err
	}
	if v.Kind != query.ObjectKind {
		return &Error{
			Kind:    KindRepresentability,
			Target:  format.String(),
			Index:   index,
			Message: "configuration output requires a single object/table result",
		}
	}
	if len(assertions) > 0 && mode != ModeCfx {
		return &Error{
			Kind:    KindRepresentability,
			Target:  format.String(),
			Index:   index,
			Message: fmt.Sprintf("%s cannot represent CFX type assertions", mode),
		}
	}
	return checkValueRepresentable(v, mode, "", 0, format.String(), index)
}

func checkValueRepresentable(v query.Value, mode Mode, semanticPath string, depth int, target string, index int) error {
	switch v.Kind {
	case query.NullKind, query.BoolKind, query.NumberKind, query.StringKind, query.ArrayKind, query.ObjectKind:
	default:
		return &Error{
			Kind:    KindRepresentability,
			Target:  target,
			Path:    semanticPath,
			Index:   index,
			Message: fmt.Sprintf("unsupported query value kind %d at %s", v.Kind, displayPath(semanticPath)),
		}
	}
	switch v.Kind {
	case query.StringKind:
		return nil
	case query.ObjectKind:
		if (mode == ModeConf || mode == ModeIni) && depth >= 2 {
			return &Error{
				Kind:   KindRepresentability,
				Target: target,
				Path:   semanticPath,
				Index:  index,
				Message: fmt.Sprintf(
					"%s does not support nested sections at %s",
					mode,
					displayPath(semanticPath),
				),
			}
		}
		for _, key := range query.Keys(v) {
			child := v.Object[key]
			if err := checkValueRepresentable(child, mode, joinPath(semanticPath, key), depth+1, target, index); err != nil {
				return err
			}
		}
		return nil
	case query.NumberKind, query.BoolKind, query.NullKind, query.ArrayKind:
		if mode == ModeConf || mode == ModeIni {
			return &Error{
				Kind:   KindRepresentability,
				Target: target,
				Path:   semanticPath,
				Index:  index,
				Message: fmt.Sprintf(
					"%s cannot represent %s at %s; convert with tostring when a string is intended",
					mode,
					v.TypeName(),
					displayPath(semanticPath),
				),
			}
		}
		if v.Kind == query.NumberKind && !v.Number.Integer {
			if isNonFinite(v.Number.Float) {
				return &Error{
					Kind:    KindRepresentability,
					Target:  target,
					Path:    semanticPath,
					Index:   index,
					Message: fmt.Sprintf("non-finite float at %s", displayPath(semanticPath)),
				}
			}
		}
		if v.Kind == query.ArrayKind {
			for i, child := range v.Array {
				if err := checkValueRepresentable(child, mode, joinIndex(semanticPath, i), depth+1, target, index); err != nil {
					return err
				}
			}
		}
		return nil
	default:
		return &Error{
			Kind:    KindRepresentability,
			Target:  target,
			Path:    semanticPath,
			Index:   index,
			Message: fmt.Sprintf("unsupported value kind %s at %s", v.TypeName(), displayPath(semanticPath)),
		}
	}
}

func isNonFinite(f float64) bool {
	return math.IsNaN(f) || math.IsInf(f, 0)
}

// EncodeCanonical runs representability preflight and returns canonical CONF,
// INI, or CFX text via cfx.Marshal. It does not write stdout; the CLI buffers
// and emits the returned bytes.
//
// assertions are passed only for CFX encoding. index is the result index for
// conversion diagnostics.
func EncodeCanonical(v query.Value, format OutputFormat, assertions map[string]string, limits Limits, index int) ([]byte, error) {
	if err := CheckRepresentable(v, format, assertions, index); err != nil {
		return nil, err
	}
	mode, err := format.ToLanguageMode()
	if err != nil {
		return nil, err
	}
	cfxMode, err := mode.ToCFX()
	if err != nil {
		return nil, err
	}
	var exportAssertions map[string]string
	if mode == ModeCfx {
		exportAssertions = assertions
	}
	doc, err := Export(v, exportAssertions)
	if err != nil {
		if e, ok := err.(*Error); ok {
			e.Target = format.String()
			if e.Index < 0 {
				e.Index = index
			}
			return nil, e
		}
		return nil, err
	}
	data, err := cfx.Marshal(doc, limits.toOptions(cfxMode))
	if err != nil {
		msg := err.Error()
		var ce *cfx.Error
		if errors.As(err, &ce) && ce.Message != "" {
			msg = ce.Message
		}
		out := &Error{
			Kind:    KindRepresentability,
			Target:  format.String(),
			Index:   index,
			Message: msg,
			Cause:   err,
		}
		if ce != nil {
			out.Category = ce.Category
		}
		return nil, out
	}
	return data, nil
}

// EncodeDocument encodes a full adapted document (root plus assertions) for
// the given configuration format.
func EncodeDocument(doc *Document, format OutputFormat, limits Limits) ([]byte, error) {
	if doc == nil {
		return nil, newError(KindConversion, "nil document")
	}
	var assertions map[string]string
	if format == OutputCfx {
		assertions = doc.Assertions
	}
	return EncodeCanonical(doc.Root, format, assertions, limits, 0)
}
