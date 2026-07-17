package cfx

// Mode selects the parsing grammar.
type Mode int

const (
	// ModeAuto selects the grammar based on the file extension. .conf maps to
	// ModeClassic, .cfx maps to ModeExtended. ModeAuto is rejected when parsing
	// from a reader without a filename.
	ModeAuto Mode = iota

	// ModeClassic selects the CFX Classic grammar. Every value is a string.
	// Sections are single-level. Intended for simple .conf files.
	ModeClassic

	// ModeExtended selects the CFX Extended grammar. Supports typed scalars,
	// dotted sections, arrays, inline tables, and duplicate-key detection.
	ModeExtended
)

// Options configures the parser and decoder behavior.
type Options struct {
	// Mode selects the parsing grammar. Zero value (ModeAuto) defers to
	// file extension detection in ParseFile, or is rejected by Parse.
	Mode Mode

	// Strict, when true, causes Unmarshal to return an error if the document
	// contains keys not mapped to a struct field. Strict is ignored when
	// decoding into a generic Document, Table, or map.
	Strict bool
}
