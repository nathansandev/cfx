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

For document-oriented access, use `Parse` or `ParseFile`; use `Unmarshal` or `UnmarshalFile` to decode directly into Go values. Enable `Options.Strict` to reject configuration keys that do not map to a struct field. To serialize a parsed document, pass its root table to `Marshal`.

## Serialization (v0.2)

`Marshal` serializes a struct, map, or pointer to either into CFX text; `MarshalFile` writes it to a file (with `ModeAuto` selecting the grammar from the `.conf`/`.cfx` extension). Output is deterministic — keys are emitted in sorted order — and re-parses to an equivalent document. In Classic mode every value is emitted as a string; in Extended mode values are emitted with their types (arrays and inline tables included). Invalid keys, non-finite floats, cycles, excessive nesting, oversized arrays, and unrepresentable Classic values produce errors. Type annotations are not emitted.

```go
cfg := map[string]any{
    "server": map[string]any{
        "host": "localhost",
        "port": 8080,
    },
}

data, err := cfx.Marshal(cfg, cfx.Options{Mode: cfx.ModeExtended})
// [server]
// host = "localhost"
// port = 8080
```

## Safety

Parsing and serialization enforce a 64 MiB data limit, a nesting limit of 256, and an array limit of 100,000 elements. CFX never executes code, resolves imports, reads environment variables, or accesses files other than an explicitly requested path.

## Requirements

Go 1.21 or later.
