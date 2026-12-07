# CFX

CFX is a configuration library for C, C++, Go, and Rust. It parses CONF, INI,
and CFX files, serializes configuration in a deterministic format, and edits
individual settings while preserving surrounding comments and formatting.

The `.cfx` format supports typed values, nested sections, and arrays of tables.

```cfx
[service]
port = 8080
features = ["metrics", "tracing"]

[[upstreams]]
host = "primary.example"
---
host = "backup.example"
```

## Quickstart

From the repository root, run the Go example with Go 1.21 or later. It reads a
port setting and prints `8080`.

```sh
cd go/examples && go run .
```

The Go guide shows how to change a configuration value while keeping its
original spacing and comments.
[See the port update example](docs/using-in-go.md#edit-a-value-while-preserving-formatting).

## Language guides

| Language | Guide | Example | | --- | --- | --- | | C17 |
[Using CFX in C](docs/using-in-c.md) | [C example](c/examples/) | | C++20 |
[Using CFX in C++](docs/using-in-cpp.md) | [C++ example](cpp/examples/) | | Go |
[Using CFX in Go](docs/using-in-go.md) | [Go example](go/examples/) | | Rust
2021 | [Using CFX in Rust](docs/using-in-rust.md) |
[Rust example](rust/examples/) |

Compare the four language interfaces in the
[public API reference](docs/public-api.md). The
[C ABI specification](docs/c-abi-specification.md) covers ownership, lifetimes,
and version negotiation for callers of [`cfx.h`](abi/cfx.h).

## File formats

| Format | Data model | | --- | --- | |
[CONF](docs/conf-language-specification.md) (`.conf`) | Raw strings and
one-level sections | | [INI](docs/ini-language-specification.md) (`.ini`) | Raw
or quoted strings and one-level sections | |
[CFX](docs/cfx-language-specification.md) (`.cfx`) | Typed scalars, dotted
paths, arrays, inline tables, and arrays of tables |

The linked specifications define the CONF and INI dialects supported by this
library, as well as the CFX language.
