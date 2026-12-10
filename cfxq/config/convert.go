package config

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/nathansandev/cfx/cfxq/query"
	cfx "github.com/nathansandev/cfx/go"
)

// Document is the query-facing semantic view of one parsed configuration.
//
// Root is always an object. Object keys are stored in ordinary maps; callers
// obtain deterministic UTF-8 byte order through query.Keys. Assertions holds
// CFX type-assertion metadata keyed by semantic paths. Assertions are not
// logical object keys and are never merged into Root.
type Document struct {
	Mode       Mode
	Root       query.Value
	Assertions map[string]string
}

// QueryRoot returns the semantic root for evaluation.
func (d *Document) QueryRoot() query.Value {
	if d == nil {
		return query.Null()
	}
	return d.Root
}

// Adapt converts a CFX semantic document into the query value model.
//
// mode is the effective concrete input mode and drives CONF/INI string-only
// conformance. Assertions are copied and kept separate from Root. Tables become
// objects; array order is preserved. Object key order is not stored; query
// traversal sorts decoded UTF-8 keys.
func Adapt(doc *cfx.Config, mode Mode) (*Document, error) {
	if doc == nil {
		return nil, newError(KindConformance, "nil CFX document")
	}
	if !mode.IsConcrete() {
		return nil, newError(KindInvalidMode, "adapt requires a concrete mode")
	}
	root, err := adaptTable(doc.Root, mode, "", 0)
	if err != nil {
		return nil, err
	}
	out := &Document{
		Mode: mode,
		Root: root,
	}
	if len(doc.Assertions) > 0 {
		if mode != ModeCfx {
			return nil, &Error{
				Kind:    KindConformance,
				Message: fmt.Sprintf("%s documents cannot carry CFX type assertions", mode),
				Index:   -1,
			}
		}
		out.Assertions = copyAssertions(doc.Assertions)
	}
	return out, nil
}

func copyAssertions(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func adaptTable(tbl cfx.Table, mode Mode, semanticPath string, depth int) (query.Value, error) {
	if tbl == nil {
		return query.Object(map[string]query.Value{}), nil
	}
	obj := make(map[string]query.Value, len(tbl))
	keys := make([]string, 0, len(tbl))
	for k := range tbl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		childPath := joinPath(semanticPath, key)
		v, err := adaptValue(tbl[key], mode, childPath, depth)
		if err != nil {
			return query.Value{}, err
		}
		obj[key] = v
	}
	return query.Object(obj), nil
}

func adaptValue(v cfx.Value, mode Mode, semanticPath string, depth int) (query.Value, error) {
	if v == nil {
		return query.Value{}, &Error{
			Kind:    KindConformance,
			Message: "nil CFX value",
			Path:    semanticPath,
			Index:   -1,
		}
	}
	switch val := v.(type) {
	case cfx.String:
		return query.String(val.S), nil
	case cfx.Int:
		if mode != ModeCfx {
			return query.Value{}, typedValueError(mode, "integer", semanticPath)
		}
		return query.Integer(val.I), nil
	case cfx.Float:
		if mode != ModeCfx {
			return query.Value{}, typedValueError(mode, "float", semanticPath)
		}
		if math.IsNaN(val.F) || math.IsInf(val.F, 0) {
			return query.Value{}, &Error{
				Kind:    KindConformance,
				Message: fmt.Sprintf("non-finite float at %s", displayPath(semanticPath)),
				Path:    semanticPath,
				Index:   -1,
			}
		}
		return query.Float(val.F), nil
	case cfx.Bool:
		if mode != ModeCfx {
			return query.Value{}, typedValueError(mode, "boolean", semanticPath)
		}
		return query.Boolean(val.B), nil
	case cfx.Null:
		if mode != ModeCfx {
			return query.Value{}, typedValueError(mode, "null", semanticPath)
		}
		return query.Null(), nil
	case cfx.Array:
		if mode != ModeCfx {
			return query.Value{}, typedValueError(mode, "array", semanticPath)
		}
		items := make([]query.Value, len(val.V))
		for i, child := range val.V {
			cv, err := adaptValue(child, mode, joinIndex(semanticPath, i), depth+1)
			if err != nil {
				return query.Value{}, err
			}
			items[i] = cv
		}
		return query.Array(items...), nil
	case cfx.TableValue:
		// CONF and INI allow one level of section tables under the root only.
		if mode == ModeConf || mode == ModeIni {
			if depth >= 1 {
				return query.Value{}, &Error{
					Kind: KindConformance,
					Message: fmt.Sprintf(
						"%s does not support nested sections at %s",
						mode,
						displayPath(semanticPath),
					),
					Path:  semanticPath,
					Index: -1,
				}
			}
		}
		return adaptTable(val.T, mode, semanticPath, depth+1)
	default:
		return query.Value{}, &Error{
			Kind:    KindConformance,
			Message: fmt.Sprintf("unsupported CFX value type %T at %s", v, displayPath(semanticPath)),
			Path:    semanticPath,
			Index:   -1,
		}
	}
}

func typedValueError(mode Mode, kind, semanticPath string) error {
	return &Error{
		Kind: KindConformance,
		Message: fmt.Sprintf(
			"%s values must be strings or tables; found %s at %s",
			mode,
			kind,
			displayPath(semanticPath),
		),
		Path:  semanticPath,
		Index: -1,
	}
}

// Export converts a query value into a CFX Document root for canonical encoding.
// The value must be an object. Assertions are attached only for CFX output and
// must not appear as ordinary object keys.
func Export(v query.Value, assertions map[string]string) (*cfx.Config, error) {
	if v.Kind != query.ObjectKind {
		return nil, &Error{
			Kind:    KindRepresentability,
			Message: "configuration output requires a single object/table result",
			Index:   -1,
		}
	}
	root, err := exportTable(v.Object, "")
	if err != nil {
		return nil, err
	}
	doc := &cfx.Config{Root: root}
	if len(assertions) > 0 {
		doc.Assertions = copyAssertions(assertions)
	}
	return doc, nil
}

func exportTable(obj map[string]query.Value, semanticPath string) (cfx.Table, error) {
	if obj == nil {
		return cfx.Table{}, nil
	}
	tbl := make(cfx.Table, len(obj))
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		child, err := exportValue(obj[key], joinPath(semanticPath, key))
		if err != nil {
			return nil, err
		}
		tbl[key] = child
	}
	return tbl, nil
}

func exportValue(v query.Value, semanticPath string) (cfx.Value, error) {
	switch v.Kind {
	case query.NullKind:
		return cfx.Null{}, nil
	case query.BoolKind:
		return cfx.Bool{B: v.Bool}, nil
	case query.StringKind:
		return cfx.String{S: v.String}, nil
	case query.NumberKind:
		if v.Number.Integer {
			return cfx.Int{I: v.Number.Int}, nil
		}
		if math.IsNaN(v.Number.Float) || math.IsInf(v.Number.Float, 0) {
			return nil, &Error{
				Kind:    KindRepresentability,
				Message: fmt.Sprintf("non-finite float at %s", displayPath(semanticPath)),
				Path:    semanticPath,
				Index:   -1,
			}
		}
		return cfx.Float{F: v.Number.Float}, nil
	case query.ArrayKind:
		items := make([]cfx.Value, len(v.Array))
		for i, child := range v.Array {
			cv, err := exportValue(child, joinIndex(semanticPath, i))
			if err != nil {
				return nil, err
			}
			items[i] = cv
		}
		return cfx.Array{V: items}, nil
	case query.ObjectKind:
		tbl, err := exportTable(v.Object, semanticPath)
		if err != nil {
			return nil, err
		}
		return cfx.TableValue{T: tbl}, nil
	default:
		return nil, &Error{
			Kind:    KindRepresentability,
			Message: fmt.Sprintf("unsupported query value kind %s at %s", v.TypeName(), displayPath(semanticPath)),
			Path:    semanticPath,
			Index:   -1,
		}
	}
}

func joinPath(parent, key string) string {
	if parent == "" {
		return key
	}
	// Use a dotted form compatible with CFX assertion paths for bare keys.
	if isBarePathKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func joinIndex(parent string, index int) string {
	if parent == "" {
		return "[" + strconv.Itoa(index) + "]"
	}
	return parent + "[" + strconv.Itoa(index) + "]"
}

func isBarePathKey(key string) bool {
	if key == "" {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		ok := c == '_' || c == '-' ||
			(c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func displayPath(semanticPath string) string {
	if semanticPath == "" {
		return "<root>"
	}
	return semanticPath
}
