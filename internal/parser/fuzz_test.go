package parser

import (
	"testing"

	"github.com/nathansandev/cfx/internal/lexer"
)

// FuzzParserClassic ensures the Classic parser never panics on arbitrary input.
func FuzzParserClassic(f *testing.F) {
	f.Add([]byte("key = val\n"))
	f.Add([]byte("[section]\nhost = localhost\n"))
	f.Add([]byte("# comment\n"))
	f.Add([]byte(""))
	f.Add([]byte("[\n"))
	f.Add([]byte("key = "))
	f.Add([]byte("key = value\n@invalid\n"))
	f.Add([]byte("\xef\xbb\xbfkey = value\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		lx := lexer.New(data, "fuzz.conf")
		doc, err := Parse(lx, true)
		if err == nil && doc == nil {
			t.Fatal("successful parse returned a nil document")
		}
	})
}

// FuzzParserExtended ensures the Extended parser never panics on arbitrary input.
func FuzzParserExtended(f *testing.F) {
	f.Add([]byte("key = \"value\"\n"))
	f.Add([]byte("[section]\nport = 8080\n"))
	f.Add([]byte("items = [1, 2, 3]\n"))
	f.Add([]byte("tls = { cert = \"/c\" }\n"))
	f.Add([]byte(""))
	f.Add([]byte("[\n"))
	f.Add([]byte("[server.tls]\n"))
	f.Add([]byte("key = \"unterminated"))
	f.Add([]byte("a = 1\na = 2\n"))
	f.Add([]byte("key = \"\\uD800\"\n"))
	f.Add([]byte("items = [[[[[]]]]]\n"))
	f.Add([]byte("key = 1\n@invalid\n"))
	f.Add([]byte("\xef\xbb\xbfkey = 1\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		lx := lexer.New(data, "fuzz.cfx")
		doc, err := Parse(lx, false)
		if err == nil && doc == nil {
			t.Fatal("successful parse returned a nil document")
		}
	})
}
