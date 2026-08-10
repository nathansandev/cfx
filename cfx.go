package cfx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nathansandev/cfx/internal/cfxdata"
	"github.com/nathansandev/cfx/internal/decode"
	"github.com/nathansandev/cfx/internal/lexer"
	"github.com/nathansandev/cfx/internal/parser"
)

const maxInputSize int64 = 64 * 1024 * 1024 // 64 MiB

// Parse reads configuration from r and returns a Document. The caller must
// provide an explicit Mode in opts because a reader has no filename.
// ModeAuto is rejected for reader-based parsing.
func Parse(r io.Reader, opts Options) (*Document, error) {
	if opts.Mode == ModeAuto {
		return nil, &cfxdata.Error{
			Message: "cannot auto-detect mode from a reader; specify ModeClassic or ModeExtended",
		}
	}
	if err := validateMode(opts.Mode); err != nil {
		return nil, err
	}
	data, err := readLimited(r)
	if err != nil {
		return nil, &cfxdata.Error{
			Message: "reading input",
			Cause:   err,
		}
	}
	if int64(len(data)) > maxInputSize {
		return nil, &cfxdata.Error{
			Message: fmt.Sprintf("input too large: %d bytes (max %d)", len(data), maxInputSize),
		}
	}
	return parseBytes(data, "", opts.Mode)
}

// ParseFile reads and parses the file at path. When opts.Mode is ModeAuto, the
// mode is determined by the file extension: .conf selects ModeClassic, .cfx
// selects ModeExtended. Any other extension with ModeAuto returns an error.
func ParseFile(path string, opts Options) (*Document, error) {
	if opts.Mode != ModeAuto {
		if err := validateMode(opts.Mode); err != nil {
			return nil, err
		}
	}
	data, err := readFileLimited(path)
	if err != nil {
		return nil, &cfxdata.Error{
			Message: fmt.Sprintf("reading file %s", path),
			Cause:   err,
		}
	}
	if int64(len(data)) > maxInputSize {
		return nil, &cfxdata.Error{
			Message: fmt.Sprintf("file too large: %s is %d bytes (max %d)", path, len(data), maxInputSize),
		}
	}

	mode := opts.Mode
	if mode == ModeAuto {
		mode = detectMode(path)
		if mode == ModeAuto {
			return nil, &cfxdata.Error{
				Message: fmt.Sprintf(
					"cannot auto-detect mode for %s: expected .conf or .cfx extension",
					path,
				),
			}
		}
	}
	return parseBytes(data, path, mode)
}

// Unmarshal parses data and decodes the result into v. The target v must be a
// non-nil pointer to a struct, map, or interface{}. The opts parameter
// configures parsing mode and strict-decode behavior.
func Unmarshal(data []byte, v any, opts Options) error {
	if opts.Mode == ModeAuto {
		return &cfxdata.Error{
			Message: "cannot auto-detect mode for byte slice; specify ModeClassic or ModeExtended",
		}
	}
	if err := validateMode(opts.Mode); err != nil {
		return err
	}
	if int64(len(data)) > maxInputSize {
		return &cfxdata.Error{
			Message: fmt.Sprintf("input too large: %d bytes (max %d)", len(data), maxInputSize),
		}
	}
	doc, err := parseBytes(data, "", opts.Mode)
	if err != nil {
		return err
	}
	d := decode.New(opts.Strict)
	return d.Decode(doc.Root, v)
}

// UnmarshalFile reads and parses the file at path, then decodes the result
// into v. Mode is auto-detected from the file extension unless explicitly set.
func UnmarshalFile(path string, v any, opts Options) error {
	if opts.Mode != ModeAuto {
		if err := validateMode(opts.Mode); err != nil {
			return err
		}
	}
	data, err := readFileLimited(path)
	if err != nil {
		return &cfxdata.Error{
			Message: fmt.Sprintf("reading file %s", path),
			Cause:   err,
		}
	}
	if int64(len(data)) > maxInputSize {
		return &cfxdata.Error{
			Message: fmt.Sprintf("file too large: %s is %d bytes (max %d)", path, len(data), maxInputSize),
		}
	}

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

	doc, err := parseBytes(data, path, mode)
	if err != nil {
		return err
	}
	d := decode.New(opts.Strict)
	return d.Decode(doc.Root, v)
}

// parseBytes parses the given byte slice using the specified mode.
func parseBytes(data []byte, filename string, mode Mode) (*Document, error) {
	if err := validateMode(mode); err != nil {
		return nil, err
	}
	lx := lexer.New(data, filename)
	classicMode := (mode == ModeClassic)
	doc, err := parser.Parse(lx, classicMode)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// validateMode rejects values that do not identify a concrete grammar.
func validateMode(mode Mode) error {
	if mode != ModeClassic && mode != ModeExtended {
		return &cfxdata.Error{Message: fmt.Sprintf("invalid mode %d", mode)}
	}
	return nil
}

// readLimited reads at most maxInputSize+1 bytes so callers can reject an
// oversized source without first buffering its full contents.
func readLimited(r io.Reader) ([]byte, error) {
	return readAtMost(r, maxInputSize)
}

func readAtMost(r io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, limit+1))
}

// readFileLimited opens path and reads it through the same bounded path used
// for arbitrary readers.
func readFileLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f)
}

// detectMode infers the parsing mode from the file extension.
func detectMode(path string) Mode {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".conf":
		return ModeClassic
	case ".cfx":
		return ModeExtended
	default:
		return ModeAuto
	}
}
