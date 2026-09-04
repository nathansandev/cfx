package cfx

// Mode selects the CFX grammar used for parsing or serialization.
type Mode int

const (
	// ModeAuto selects the grammar based on the file extension. It is rejected
	// by APIs without a filename.
	ModeAuto Mode = iota

	// ModeConf selects the CONF grammar. Values are raw strings and sections are
	// single-level.
	ModeConf

	// ModeIni selects the INI grammar.
	ModeIni

	// ModeCfx selects the typed CFX grammar. It supports typed scalars, dotted
	// sections, arrays, inline tables, and duplicate-key detection.
	ModeCfx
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

	// The following finite limits are consumed by the lossless syntax API and
	// are also carried here so callers can preserve one options value when
	// switching between semantic and syntax entry points. Zero selects the
	// shared finite default; negative values are invalid.
	MaxInputBytes           int64
	MaxNestingDepth         int64
	MaxTotalValues          int64
	MaxTableEntries         int64
	MaxArrayElements        int64
	MaxStringBytes          int64
	MaxKeyBytes             int64
	MaxRetainedCommentBytes int64
	MaxOutputBytes          int64
}
