# Using CFX from Go

## Add CFX to your project

From the directory containing your project’s `go.mod`, add CFX.

```sh
go get github.com/nathansandev/cfx/go@main
```

This adds CFX as a dependency from the repository's main branch. To pin a
release or commit, use its tag or commit ID in place of `main`.

## Read a configuration file

Create a `settings.cfx` file containing the following line.

```cfx
port = 8080
```

Use `ParseFile` to load the configuration and `GetInt` to read an integer from
its root table. With the file above, `loadPort("settings.cfx")` returns `8080`.

```go
import (
	"fmt"

	"github.com/nathansandev/cfx/go"
)

func loadPort(path string) (int64, error) {
	config, err := cfx.ParseFile(path, cfx.Options{Mode: cfx.ModeAuto})
	if err != nil {
		return 0, fmt.Errorf("load %s: %w", path, err)
	}

	port, ok := config.Root.GetInt("port")
	if !ok {
		return 0, fmt.Errorf("%s: port is missing or is not an integer", path)
	}
	return port, nil
}
```

## Choose a file format

`ModeAuto` selects CFX, INI, or CONF from the filename extension. Use
`ParseBytes` for an in-memory buffer or `ParseReader` for an `io.Reader`. Both
require an explicit format, such as `ModeCfx`, `ModeIni`, or `ModeConf`. INI and
CONF assignment values are strings.

Use `cfx.UnmarshalFile` to fill a Go value directly and `cfx.Marshal` to
serialize Go data. To serialize a parsed `Config` as canonical CFX, call
`cfx.Encode(config, cfx.Options{Mode: cfx.ModeCfx})`. Encoding a `Config`
preserves type assertions and the distinction between inline tables and sections
when the output format supports them.

## Edit a value while preserving formatting

Use `ParseSyntaxFile` to keep the original comments and spacing when changing a
value. `ParseSyntaxBytes` and `ParseSyntaxReader` accept a buffer and a reader,
respectively. This example updates `service.port`.

```cfx
[service]
port  = 8080 # HTTP listener
```

```go
import "github.com/nathansandev/cfx/go"

func renderServicePort(path string, port int64) ([]byte, error) {
	source, err := cfx.ParseSyntaxFile(path, cfx.Options{Mode: cfx.ModeCfx})
	if err != nil {
		return nil, err
	}
	if err := source.ReplaceScalar("service.port", port); err != nil {
		return nil, err
	}
	return source.Render()
}
```

Calling `renderServicePort("settings.cfx", 9000)` returns:

```cfx
[service]
port  = 9000 # HTTP listener
```

Write the returned bytes to the file to save the edit.

See the [standalone consumer example](../go/examples/) for a complete project.
