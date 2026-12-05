# Using CFX from Go

The Go module is `github.com/nathansandev/cfx`, and its package is in the `go` subdirectory. When
the v0.2.0 release tag is available, pin it in a Go consumer project with:

```sh
go get github.com/nathansandev/cfx@v0.2.0
```

Import the package using its path. The package name `cfx` is the identifier used in Go code:

```go
package main

import (
	"bytes"
	"fmt"
	"log"

	"github.com/nathansandev/cfx/go"
)

func main() {
	document, err := cfx.Parse(bytes.NewBufferString("port = 8080\n"), cfx.Options{Mode: cfx.ModeCfx})
	if err != nil {
		log.Fatal(err)
	}
	port, ok := document.Root.GetInt("port")
	if !ok {
		log.Fatal("port is missing or is not an integer")
	}
	fmt.Println(port)
}
```

`cfx.Version()` reports the CFX release version embedded in the build. Run `go run .` from the
consumer project; the example prints `8080`. To keep a local copy of the
dependency in the application, run `go mod vendor` after adding the module. The import path and
source code do not change.

For development against a local CFX checkout instead of downloading the module, use a `replace`
directive in the consumer's `go.mod`. For example, when the consumer and CFX checkout are siblings:

```go
require github.com/nathansandev/cfx v0.0.0

replace github.com/nathansandev/cfx => ../cfx
```

The replacement path is relative to the consumer project and points to the CFX repository root.
A maintained separate-project example is in [`go/examples/`](../go/examples/).

Byte and reader APIs require a concrete mode. `ParseFile` and `UnmarshalFile` can use `ModeAuto`
to select from a `.conf`, `.ini`, or `.cfx` extension. `Marshal` emits canonical text, while
`ParseCST` and CST transforms support lossless source edits.

When canonicalizing parsed CFX, pass the full `*Document` to `Marshal` to keep type assertions
and the distinction between inline tables and sections.

## Edit a value without rewriting the file

```go
package main

import (
	"fmt"
	"log"

	"github.com/nathansandev/cfx/go"
)

func main() {
	source := []byte("[service]\nport  = 8080 # HTTP listener\n")
	syntax, err := cfx.ParseCST(source, cfx.Options{Mode: cfx.ModeCfx})
	if err != nil {
		log.Fatal(err)
	}
	if err := syntax.ReplaceScalar("service.port", int64(9000)); err != nil {
		log.Fatal(err)
	}
	updated, err := syntax.Render()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(string(updated))
}
```

The value changes and the spacing and comment are preserved.

```cfx
[service]
port  = 9000 # HTTP listener
```

## Version metadata

The root Git tag controls the Go module release version. To make a checkout-specific development
build report the same version as C, C++, and Rust, generate the ignored module and use its build tag:

```sh
cd /path/to/cfx
sh tools/generate-version.sh go
go test -tags cfx_version_generated ./go/...
```

The generated module is not tracked. Without it, the package uses Go module metadata when available
and otherwise reports the committed fallback `v0.0.0-dev`. The approved CONF and INI specifications
define closed syntax and semantics, and their release labels follow the same repository tag.

## Upgrading from v0.1.0

- Change the import from `github.com/nathansandev/cfx` to `github.com/nathansandev/cfx/go`.
  The module path used for `go get` remains `github.com/nathansandev/cfx`.
- Use `ModeConf` in place of `ModeClassic` and `ModeCfx` in place of `ModeExtended`.
  Use `ModeIni` for the new `.ini` grammar. Keep `ModeAuto` for filename-based APIs.
- Recheck existing configuration files against the [CONF](conf-language-specification.md) and
  [CFX](cfx-language-specification.md) specifications. For example, a CONF `#` embedded in a raw
  value such as `a#b` stays in the value, and bare carriage returns are rejected. CFX adds quoted
  keys, dotted assignments, and stricter number syntax.
- Review callers using resource limits or structured errors. The current Go API exposes
  configurable limits and stable error categories through `Options` and `Error`.
- When constructing a `Document` directly, use named fields, such as `cfx.Document{Root: table}`.
