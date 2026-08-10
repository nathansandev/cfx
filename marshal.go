package cfx

import (
	"fmt"
	"os"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// Marshal serializes v into CFX text. The target v must be a struct, map, or
// pointer to either; values from a parsed Document (such as doc.Root) are
// accepted as-is. opts.Mode selects the grammar: ModeClassic emits the
// string-only subset, and ModeExtended emits typed values. ModeAuto is rejected
// because a byte slice has no filename. Output is deterministic: keys are
// emitted in sorted order.
func Marshal(v any, opts Options) ([]byte, error) {
	if opts.Mode == ModeAuto {
		return nil, &cfxdata.Error{
			Message: "cannot auto-detect mode for byte slice; specify ModeClassic or ModeExtended",
		}
	}
	if err := validateMode(opts.Mode); err != nil {
		return nil, err
	}
	data, err := encode(v, opts.Mode == ModeClassic)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxInputSize {
		return nil, &cfxdata.Error{
			Message: fmt.Sprintf("output too large: %d bytes (max %d)", len(data), maxInputSize),
		}
	}
	return data, nil
}

// MarshalFile serializes v and writes it to path. When opts.Mode is ModeAuto,
// the mode is determined by the file extension: .conf selects ModeClassic,
// .cfx selects ModeExtended. Any other extension with ModeAuto returns an
// error.
func MarshalFile(path string, v any, opts Options) error {
	mode := opts.Mode
	if mode == ModeAuto {
		mode = detectMode(path)
		if mode == ModeAuto {
			return &cfxdata.Error{
				Message: fmt.Sprintf(
					"cannot auto-detect mode for %s: expected .conf or .cfx extension",
					path,
				),
			}
		}
	}
	data, err := Marshal(v, Options{Mode: mode})
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return &cfxdata.Error{
			Message: fmt.Sprintf("writing file %s", path),
			Cause:   err,
		}
	}
	return nil
}
