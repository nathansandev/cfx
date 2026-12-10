package config

import (
	"bytes"
	"io"
	"strings"

	cfx "github.com/nathansandev/cfx/go"
)

// ParseFile reads path through the public CFX ParseFile API and adapts the
// semantic document. requested may be ModeAuto or a concrete mode. Auto is
// resolved from the filename extension before parsing; the effective concrete
// mode is stored on the result. Explicit concrete modes override the extension.
//
// The adapter does not read environment variables, follow includes, or discover
// additional files.
func ParseFile(path string, requested Mode, limits Limits) (*Document, error) {
	mode, err := ResolveInputMode(requested, path, false)
	if err != nil {
		return nil, err
	}
	cfxMode, err := mode.ToCFX()
	if err != nil {
		return nil, err
	}
	doc, err := cfx.ParseFile(path, limits.toOptions(cfxMode))
	if err != nil {
		return nil, wrapCFX(KindParse, "parse failed", err)
	}
	return Adapt(doc, mode)
}

// ParseReader reads a complete stream through cfx.Parse and adapts it.
// mode must be concrete; ModeAuto is rejected because streams have no filename.
func ParseReader(r io.Reader, mode Mode, limits Limits) (*Document, error) {
	if r == nil {
		return nil, newError(KindIO, "nil reader")
	}
	if !mode.IsConcrete() {
		return nil, &Error{
			Kind:    KindStdinAuto,
			Message: "mode auto requires a filename; specify --mode conf, --mode ini, or --mode cfx",
			Index:   -1,
		}
	}
	cfxMode, err := mode.ToCFX()
	if err != nil {
		return nil, err
	}
	doc, err := cfx.ParseReader(r, limits.toOptions(cfxMode))
	if err != nil {
		return nil, wrapCFX(KindParse, "parse failed", err)
	}
	return Adapt(doc, mode)
}

// ParseBytes parses an in-memory document. mode must be concrete.
func ParseBytes(data []byte, mode Mode, limits Limits) (*Document, error) {
	return ParseReader(bytes.NewReader(data), mode, limits)
}

// ParseString parses a string document. mode must be concrete.
func ParseString(src string, mode Mode, limits Limits) (*Document, error) {
	return ParseReader(strings.NewReader(src), mode, limits)
}
