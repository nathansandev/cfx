package decode

import (
	"testing"

	"github.com/nathansandev/cfx/internal/cfxdata"
)

// FuzzDecode ensures the decoder never panics on arbitrary table values.
func FuzzDecode(f *testing.F) {
	f.Add("hello")
	f.Add("42")
	f.Add("3.14")
	f.Add("true")
	f.Add("null")
	f.Add("")

	f.Fuzz(func(t *testing.T, s string) {
		// Build a table with the seed value in various types.
		tbl := cfxdata.Table{
			"str": cfxdata.String{S: s},
		}

		// Decode into a generic map.
		var m map[string]cfxdata.Value
		d := New(false)
		_ = d.Decode(tbl, &m)

		// Decode into a struct with an interface field.
		type Generic struct {
			Value any `cfx:"str"`
		}
		var g Generic
		_ = d.Decode(tbl, &g)

		// Decode into a struct with typed fields.
		type Typed struct {
			Name string `cfx:"str"`
		}
		var td Typed
		_ = d.Decode(tbl, &td)

		// A typed interface that cannot hold a table must return an error rather
		// than panic during reflect.Value.Set.
		var value cfxdata.Value
		_ = d.Decode(tbl, &value)
	})
}
