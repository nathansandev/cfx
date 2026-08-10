package cfx

// Mode selects the CFX grammar used for parsing or serialization.
type Mode int

const (
	// ModeAuto selects the grammar based on the file extension. .conf maps to
	// ModeClassic and .cfx maps to ModeExtended. It is rejected by APIs without
	// a filename.
	ModeAuto Mode = iota

	// ModeClassic selects the CFX Classic grammar. Every value is a string.
	// Sections are single-level. Intended for simple .conf files.
	ModeClassic

	// ModeExtended selects the CFX Extended grammar. Supports typed scalars,
	// dotted sections, arrays, inline tables, and duplicate-key detection.
	ModeExtended
)

// Options configures parsing, decoding, and serialization.
type Options struct {
	// Mode selects the grammar. Zero value (ModeAuto) defers to file extension
	// detection in file APIs, or is rejected by reader and byte-slice APIs.
	// Other values are invalid and cause the operation to return an error.
	Mode Mode

	// Strict, when true, causes Unmarshal to return an error if the document
	// contains keys not mapped to a struct field. Strict is ignored when
	// decoding into a generic Document, Table, or map.
	Strict bool
}
