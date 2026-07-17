package cfx

import (
	"bytes"
	"testing"
)

// FuzzParseClassic ensures the Classic parser never panics on arbitrary input.
func FuzzParseClassic(f *testing.F) {
	// Seed corpus with known inputs.
	f.Add([]byte("key = val\n"))
	f.Add([]byte("[section]\nkey = val\n"))
	f.Add([]byte("# comment\n"))
	f.Add([]byte(""))
	f.Add([]byte("[nested.dotted]\nkey = val\n"))
	f.Add([]byte("key = value\n@invalid\n"))
	f.Add([]byte("\xef\xbb\xbfkey = value\n"))
	f.Add([]byte("-flag = enabled\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		r := bytes.NewReader(data)
		doc, err := Parse(r, Options{Mode: ModeClassic})
		if err == nil && doc == nil {
			t.Fatal("successful parse returned a nil document")
		}
	})
}

// FuzzParseExtended ensures the Extended parser never panics on arbitrary input.
func FuzzParseExtended(f *testing.F) {
	f.Add([]byte("key = \"value\"\n"))
	f.Add([]byte("[section]\nkey = 42\n"))
	f.Add([]byte("items = [1, 2, 3]\n"))
	f.Add([]byte("table = { a = 1, b = 2 }\n"))
	f.Add([]byte(""))
	f.Add([]byte("[server.tls]\ncert = \"/path\"\n"))
	f.Add([]byte("name = \"\\uD800\"\n"))
	f.Add([]byte("items = [[[[[]]]]]\n"))
	f.Add([]byte("key = 1\n@invalid\n"))
	f.Add([]byte("\xef\xbb\xbfkey = 1\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		r := bytes.NewReader(data)
		doc, err := Parse(r, Options{Mode: ModeExtended})
		if err == nil && doc == nil {
			t.Fatal("successful parse returned a nil document")
		}
	})
}
