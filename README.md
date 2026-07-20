# CFX

CFX parses Classic and Extended configuration files for Go applications.

## Modes

- **Classic** (`.conf`): string values and single-level sections.
- **Extended** (`.cfx`): strings, integers, floats, booleans, nulls, arrays, inline tables, dotted sections, and type annotations.

Use `ModeAuto` with file APIs to select Classic for `.conf` files and Extended for `.cfx` files. Reader and byte-slice APIs require an explicit mode.

```cfx
# Comments, sections, typed scalars
[server]
host = "localhost"
port = 8080
debug = true
timeout = 30.5
nothing = null

# Dotted sections, arrays, inline tables
[deploy.registry]
tags = ["v1.0", "v2.0"]
limits = { cpu = "2", mem = "512" }
matrix = [[1, 0], [0, 1]]

# Type annotation (validates value at parse time)
count: int = 100
ratio: float = 0.75
```

## Usage

```go
var cfg struct {
    Server struct {
        Host string `cfx:"host"`
        Port int    `cfx:"port"`
    } `cfx:"server"`
}

input := []byte(`[server]
host = "localhost"
port = 8080
`)
err := cfx.Unmarshal(input, &cfg, cfx.Options{Mode: cfx.ModeExtended})
```

For document-oriented access, use `Parse`, `ParseFile`, `Unmarshal`, or `UnmarshalFile`. Enable `Options.Strict` to reject configuration keys that do not map to a struct field.

## Safety

Parsing rejects malformed input and enforces a 64 MiB input limit, a nesting limit of 256, and an array limit of 100,000 elements. CFX never executes code, resolves imports, reads environment variables, or accesses files other than an explicitly requested path.

## Requirements

Go 1.21 or later.
