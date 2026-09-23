# Using CFX from Go

The Go module path is `github.com/nathansandev/cfx/go`, and its package name is `cfx`. In a Go
consumer project, add the module as a dependency:

```sh
go get github.com/nathansandev/cfx/go@latest
```

Import it using the module path. The package name `cfx` is the identifier used in Go code:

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

Run `go run .` from the consumer project; the example prints `8080`. To keep a local copy of the
dependency in the application, run `go mod vendor` after adding the module. The import path and
source code do not change.

For development against a local CFX checkout instead of downloading the module, use a `replace`
directive in the consumer's `go.mod`. For example, when the consumer and CFX checkout are siblings:

```go
require github.com/nathansandev/cfx/go v0.0.0

replace github.com/nathansandev/cfx/go => ../cfx/go
```

The replacement path is relative to the consumer project. A maintained separate-project example
is in [`examples/consumers/go/`](../examples/consumers/go/).

Byte and reader APIs require a concrete mode. `ParseFile` and `UnmarshalFile` can use `ModeAuto`
to select from a `.conf`, `.ini`, or `.cfx` extension. `Marshal` emits canonical text, while
`ParseCST` and CST transforms support lossless source edits.
