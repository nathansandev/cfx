# Using CFX from Go

The Go implementation is the `cfx` package in the `go/` module. Its module path is
`github.com/nathansandev/cfx/go`. The example below uses the byte-slice API, which requires an
explicit format mode.

Save this complete program as `example.go` and run it from the repository's `go/` directory with
`go run /path/to/example.go`:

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

Output:

```text
8080
```

For files, `ParseFile` and `UnmarshalFile` accept `ModeAuto` and select a format from the `.conf`,
`.ini`, or `.cfx` extension. Byte and reader APIs require a concrete mode. `Marshal` serializes
semantic values to canonical text; `ParseCST` and the CST transform methods support lossless
source edits. See [package documentation](../go/doc.go) and the
[language specifications](../README.md#documentation).
