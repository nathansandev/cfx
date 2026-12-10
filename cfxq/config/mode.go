// Package config adapts the CFX Go API to the cfxq query value model.
// It resolves input and output modes, parses through cfx only, and performs
// representability checks before canonical encoding. It does not write stdout.
package config

import (
	"fmt"
	"path/filepath"
	"strings"

	cfx "github.com/nathansandev/cfx/go"
)

// Mode is a concrete or auto language selection for CONF, INI, or CFX.
type Mode int

const (
	// ModeAuto selects by filename extension only. It is invalid for stdin and
	// other memory inputs that have no filename.
	ModeAuto Mode = iota
	// ModeConf selects the CONF language.
	ModeConf
	// ModeIni selects the INI language.
	ModeIni
	// ModeCfx selects the typed CFX language.
	ModeCfx
)

// OutputFormat selects a canonical configuration language.
type OutputFormat int

const (
	// OutputConf emits canonical CONF text.
	OutputConf OutputFormat = iota
	// OutputIni emits canonical INI text.
	OutputIni
	// OutputCfx emits canonical CFX text.
	OutputCfx
)

// ParseModeName maps a CLI mode token to Mode. Accepted names are auto, conf,
// ini, and cfx (case-insensitive). Obsolete CFX names are rejected.
func ParseModeName(name string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "auto":
		return ModeAuto, nil
	case "conf":
		return ModeConf, nil
	case "ini":
		return ModeIni, nil
	case "cfx":
		return ModeCfx, nil
	case "":
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: "mode is required; use auto, conf, ini, or cfx",
			Index:   -1,
		}
	default:
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("unknown mode %q; use auto, conf, ini, or cfx", name),
			Index:   -1,
		}
	}
}

// parseOutputName maps a CLI output token to an output selection that may still
// be auto. Call resolveOutput with the effective input mode to obtain a concrete
// OutputFormat.
func parseOutputName(name string) (outputName, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto":
		return outputAuto, nil
	case "conf":
		return outputConf, nil
	case "ini":
		return outputIni, nil
	case "cfx":
		return outputCfx, nil
	default:
		return outputAuto, fmt.Errorf("unknown output %q; use auto, conf, ini, or cfx", name)
	}
}

// outputName is an unresolved output flag value.
type outputName int

const (
	outputAuto outputName = iota
	outputConf
	outputIni
	outputCfx
)

// String returns the stable lowercase mode name.
func (m Mode) String() string {
	switch m {
	case ModeAuto:
		return "auto"
	case ModeConf:
		return "conf"
	case ModeIni:
		return "ini"
	case ModeCfx:
		return "cfx"
	default:
		return fmt.Sprintf("mode(%d)", int(m))
	}
}

// String returns the stable lowercase output format name.
func (f OutputFormat) String() string {
	switch f {
	case OutputConf:
		return "conf"
	case OutputIni:
		return "ini"
	case OutputCfx:
		return "cfx"
	default:
		return fmt.Sprintf("output(%d)", int(f))
	}
}

// IsConcrete reports whether m is conf, ini, or cfx.
func (m Mode) IsConcrete() bool {
	return m == ModeConf || m == ModeIni || m == ModeCfx
}

// NestedPathAllowed reports whether multi-step object paths such as
// .section.key are part of the mode's query contract. CONF keeps single-level
// sections in the value model but rejects nested path lookup; INI and CFX allow it.
func (m Mode) NestedPathAllowed() bool {
	return m == ModeIni || m == ModeCfx
}

// ToCFX maps a concrete Mode to the CFX library mode. ModeAuto is rejected.
func (m Mode) ToCFX() (cfx.Mode, error) {
	switch m {
	case ModeConf:
		return cfx.ModeConf, nil
	case ModeIni:
		return cfx.ModeIni, nil
	case ModeCfx:
		return cfx.ModeCfx, nil
	case ModeAuto:
		return cfx.ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: "concrete mode required; ModeAuto cannot be passed to the parser",
			Index:   -1,
		}
	default:
		return cfx.ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("invalid mode %d", int(m)),
			Index:   -1,
		}
	}
}

// FromCFXMode maps a concrete CFX library mode to Mode.
func FromCFXMode(m cfx.Mode) (Mode, error) {
	switch m {
	case cfx.ModeConf:
		return ModeConf, nil
	case cfx.ModeIni:
		return ModeIni, nil
	case cfx.ModeCfx:
		return ModeCfx, nil
	case cfx.ModeAuto:
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: "CFX ModeAuto is not a concrete effective mode",
			Index:   -1,
		}
	default:
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("unsupported CFX mode %d", int(m)),
			Index:   -1,
		}
	}
}

// IsStdinPath reports whether path selects stdin ("", "-", or the conventional
// missing path). The CLI may pass "-" explicitly.
func IsStdinPath(path string) bool {
	return path == "" || path == "-"
}

// ResolveInputMode returns the effective concrete mode for one input source.
//
// requested may be ModeAuto or a concrete mode. path is the positional file
// path; empty or "-" means stdin. nullInput is true for --null-input, which is
// a memory input without a filename.
//
// Rules:
//   - an explicit concrete mode always wins over the filename extension;
//   - ModeAuto on a file path resolves only by case-insensitive extension
//     (.conf, .ini, .cfx); every other extension is an error;
//   - ModeAuto on stdin or null input is rejected and requires conf, ini, or cfx;
//   - content is never inspected.
func ResolveInputMode(requested Mode, path string, nullInput bool) (Mode, error) {
	if requested != ModeAuto && !requested.IsConcrete() {
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("invalid mode %d", int(requested)),
			Index:   -1,
		}
	}
	if requested.IsConcrete() {
		return requested, nil
	}
	if nullInput || IsStdinPath(path) {
		return ModeAuto, &Error{
			Kind:    KindStdinAuto,
			Message: "mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx",
			Index:   -1,
		}
	}
	return ResolveExtension(path)
}

// ResolveExtension maps a file path's final extension to a concrete mode.
// Matching is case-insensitive. Unsupported extensions fail without opening the file.
func ResolveExtension(path string) (Mode, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".conf":
		return ModeConf, nil
	case ".ini":
		return ModeIni, nil
	case ".cfx":
		return ModeCfx, nil
	default:
		return ModeAuto, &Error{
			Kind:    KindUnsupportedExtension,
			Message: fmt.Sprintf("cannot auto-detect mode for %s: expected .conf, .ini, or .cfx extension", path),
			Path:    path,
			Index:   -1,
		}
	}
}

// resolveOutput returns the concrete output format. Auto follows the effective
// input language, ensuring that every output is CONF, INI, or CFX.
func resolveOutput(name outputName, input Mode) (OutputFormat, error) {
	switch name {
	case outputConf:
		return OutputConf, nil
	case outputIni:
		return OutputIni, nil
	case outputCfx:
		return OutputCfx, nil
	case outputAuto:
		if !input.IsConcrete() {
			return OutputConf, &Error{
				Kind:    KindInvalidMode,
				Message: "output auto requires a concrete input mode",
				Index:   -1,
			}
		}
		switch input {
		case ModeConf:
			return OutputConf, nil
		case ModeIni:
			return OutputIni, nil
		case ModeCfx:
			return OutputCfx, nil
		default:
			return OutputConf, &Error{
				Kind:    KindInvalidMode,
				Message: fmt.Sprintf("output auto cannot use mode %s", input),
				Index:   -1,
			}
		}
	default:
		return OutputConf, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("invalid output selection %d", int(name)),
			Index:   -1,
		}
	}
}

// ParseOutputName parses name and resolves auto against input in one step.
func ParseOutputName(name string, input Mode) (OutputFormat, error) {
	parsed, err := parseOutputName(name)
	if err != nil {
		return OutputConf, err
	}
	return resolveOutput(parsed, input)
}

// ToLanguageMode maps an OutputFormat to its configuration Mode.
func (f OutputFormat) ToLanguageMode() (Mode, error) {
	switch f {
	case OutputConf:
		return ModeConf, nil
	case OutputIni:
		return ModeIni, nil
	case OutputCfx:
		return ModeCfx, nil
	default:
		return ModeAuto, &Error{
			Kind:    KindInvalidMode,
			Message: fmt.Sprintf("invalid output format %d", int(f)),
			Index:   -1,
		}
	}
}
