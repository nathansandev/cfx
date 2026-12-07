package fuzz_test

import (
	"bytes"
	"testing"

	cfx "github.com/nathansandev/cfx/go"
)

// FuzzLexer exercises the lexer through the lossless SyntaxDocument API and checks that
// every retained token remains backed by a valid source range.
func FuzzLexer(f *testing.F) {
	f.Add([]byte("key = 1\n"))
	f.Add([]byte("# comment\nvalue = { nested = true }\n"))
	f.Add([]byte("\xef\xbb\xbfvalue = [1, 2,]\r\n"))
	f.Add([]byte("text = \"line\\nvalue\"\n"))
	f.Add([]byte("[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n"))
	f.Add([]byte("--- = 5\n---- = 5\n---abc = 5\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := cfx.ParseSyntaxBytes(data, cfx.Options{Mode: cfx.ModeCfx})
		if err != nil {
			return
		}
		if doc == nil {
			t.Fatal("successful parse returned a nil SyntaxDocument")
		}
		source := doc.Source()
		tokens := doc.Tokens()
		if len(tokens) == 0 {
			t.Fatal("successful parse returned no tokens")
		}
		for i, token := range tokens {
			if token.Start < 0 || token.End < token.Start || token.End > len(source) {
				t.Fatalf("token %d has invalid range %d:%d", i, token.Start, token.End)
			}
			if token.Text != string(source[token.Start:token.End]) {
				t.Fatalf("token %d text does not match source range", i)
			}
			if token.Line < 1 || token.Column < 1 {
				t.Fatalf("token %d has invalid position %d:%d", i, token.Line, token.Column)
			}
		}
		if tokens[len(tokens)-1].Kind != cfx.SyntaxTokenEOF {
			t.Fatal("token stream did not end with EOF")
		}
	})
}

// FuzzParser consolidates parser fuzzing for all three concrete languages.
func FuzzParser(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("name = value\n[server]\nport = 8080\n"))
	f.Add([]byte("name = \"value\"\nitems = [1, { enabled = true }]\n"))
	f.Add([]byte("[[servers]]\nname: STRING = \"one\"\n[servers.tls]\ncert = \"a\"\n---\nname = \"two\"\n"))
	f.Add([]byte("; comment\nname = \"value\"\n"))
	f.Add([]byte("[server.tls\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		for _, mode := range []cfx.Mode{cfx.ModeConf, cfx.ModeIni, cfx.ModeCfx} {
			doc, err := cfx.ParseSyntaxBytes(data, cfx.Options{Mode: mode})
			if err != nil {
				continue
			}
			if doc == nil || doc.Values() == nil {
				t.Fatalf("successful %v parse returned an incomplete document", mode)
			}
			out, err := doc.Render()
			if err != nil {
				t.Fatalf("Render after %v parse: %v", mode, err)
			}
			if !bytes.Equal(out, data) {
				t.Fatalf("lossless render changed a successful %v parse", mode)
			}
		}
	})
}

// FuzzEncodeRoundTrip checks the semantic invariant that canonical CFX output
// can be parsed back to the same value and assertion projection.
func FuzzEncodeRoundTrip(f *testing.F) {
	f.Add([]byte("name = \"demo\"\n"))
	f.Add([]byte("[server]\nport = 8080\nitems = [1, 2, true]\n"))
	f.Add([]byte("value: INT = 1\n"))
	f.Add([]byte(""))
	f.Add([]byte("[[products]]\nname: STRING = \"Hammer\"\n---\nname = \"Nail\"\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := cfx.ParseSyntaxBytes(data, cfx.Options{Mode: cfx.ModeCfx})
		if err != nil {
			return
		}
		want := doc.Values()
		out, err := cfx.Encode(want, cfx.Options{Mode: cfx.ModeCfx})
		if err != nil {
			t.Fatalf("Encode of parsed values failed: %v", err)
		}
		roundTrip, err := cfx.ParseSyntaxBytes(out, cfx.Options{Mode: cfx.ModeCfx})
		if err != nil {
			t.Fatalf("canonical output did not parse: %v", err)
		}
		if !cfx.ConfigEqual(want, roundTrip.Values()) {
			t.Fatal("canonical round-trip changed the semantic projection")
		}
	})
}

// FuzzDecoder feeds both parsed compound values and arbitrary scalar payloads
// through the public decoder targets that commonly expose reflection panics.
func FuzzDecoder(f *testing.F) {
	f.Add([]byte("hello"))
	f.Add([]byte("[1, 2, 3]"))
	f.Add([]byte("value = { nested = true }\n"))
	f.Add([]byte("\x00\xff"))

	f.Fuzz(func(t *testing.T, data []byte) {
		table := cfx.Table{
			"text":   cfx.String{S: string(data)},
			"length": cfx.Int{I: int64(len(data))},
			"values": cfx.Array{V: []cfx.Value{cfx.Bool{B: len(data)%2 == 0}, cfx.Null{}}},
		}
		if doc, err := cfx.ParseSyntaxBytes(data, cfx.Options{Mode: cfx.ModeCfx}); err == nil {
			table = doc.Values().Root
		}

		decoder := cfx.New(false)
		var generic map[string]cfx.Value
		_ = decoder.Decode(table, &generic)
		var dynamic any
		_ = decoder.Decode(table, &dynamic)
		type target struct {
			Text   string `cfx:"text"`
			Length int64  `cfx:"length"`
		}
		var typed target
		_ = decoder.Decode(table, &typed)
		var typedValue cfx.Value
		_ = decoder.Decode(table, &typedValue)
	})
}
