package config

import (
	"bytes"
	"testing"

	"github.com/nathansandev/cfx/cfxq/query"
)

func FuzzCanonicalRoundTrip(f *testing.F) {
	for _, seed := range []string{
		"host = localhost\n",
		"[server]\nhost = localhost\n",
		"name = \"demo\"\nport = 8080\nenabled = true\nitems = [1, 2]\n",
	} {
		f.Add(seed, uint8(0))
	}
	f.Fuzz(func(t *testing.T, src string, selector uint8) {
		if len(src) > 4096 {
			return
		}
		mode := []Mode{ModeConf, ModeIni, ModeCfx}[int(selector)%3]
		format := []OutputFormat{OutputConf, OutputIni, OutputCfx}[int(selector)%3]
		limits := Limits{
			MaxInputBytes:    4096,
			MaxNestingDepth:  16,
			MaxTotalValues:   512,
			MaxTableEntries:  256,
			MaxArrayElements: 256,
			MaxStringBytes:   1024,
			MaxKeyBytes:      128,
			MaxOutputBytes:   8192,
		}
		doc, err := ParseString(src, mode, limits)
		if err != nil {
			return
		}
		encoded, err := EncodeCanonical(doc.Root, format, doc.Assertions, limits, 0)
		if err != nil {
			return
		}
		if len(encoded) > 8192 {
			t.Fatalf("canonical output exceeded configured bound: %d", len(encoded))
		}
		roundTrip, err := ParseBytes(encoded, modeForFormat(format), limits)
		if err != nil {
			t.Fatalf("canonical output failed to parse: %v", err)
		}
		if !query.Equal(doc.Root, roundTrip.Root) {
			t.Fatalf("canonical semantic roundtrip changed value: before=%#v after=%#v", doc.Root, roundTrip.Root)
		}
		if mode == ModeCfx && !equalStringMaps(doc.Assertions, roundTrip.Assertions) {
			t.Fatalf("canonical roundtrip changed assertions: before=%#v after=%#v", doc.Assertions, roundTrip.Assertions)
		}
	})
}

func modeForFormat(format OutputFormat) Mode {
	switch format {
	case OutputConf:
		return ModeConf
	case OutputIni:
		return ModeIni
	default:
		return ModeCfx
	}
}

func equalStringMaps(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if got, ok := right[key]; !ok || got != value {
			return false
		}
	}
	return true
}

func FuzzParseBytesInput(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte("key = value\n"),
		[]byte("key = \"value\"\n"),
		{0xff, 0xfe, '\n'},
		{},
	} {
		f.Add(seed, uint8(0))
	}
	f.Fuzz(func(t *testing.T, data []byte, selector uint8) {
		if len(data) > 4096 {
			return
		}
		mode := []Mode{ModeConf, ModeIni, ModeCfx}[int(selector)%3]
		_, _ = ParseBytes(bytes.Clone(data), mode, Limits{MaxInputBytes: 4096, MaxNestingDepth: 16, MaxTotalValues: 512, MaxTableEntries: 256, MaxArrayElements: 256, MaxStringBytes: 1024, MaxKeyBytes: 128})
	})
}
