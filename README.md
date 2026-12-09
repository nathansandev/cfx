# CFX

CFX is a configuration library for C, C++, Go, and Rust. Its independent native
implementations read CONF, INI, and CFX files, serialize values in a deterministic
format, and edit source while preserving comments and formatting.

The CFX format supports typed values, dotted paths, nested sections, inline
tables, arrays, and arrays of tables. Parsing is data-only; it does not import
files or interpolate values.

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

With Go 1.21 or later, run the example from the repository root:

```sh
cd go/examples && go run .
```

It prints:

```text
8080
```

## Implementations

| Language | Source | Guide | Example |
| --- | --- | --- | --- |
| C17 | [`c/`](c/) | [Using CFX in C](docs/using-in-c.md) | [C consumer](c/examples/) |
| C++20 | [`cpp/`](cpp/) | [Using CFX in C++](docs/using-in-cpp.md) | [C++ consumer](cpp/examples/) |
| Go | [`go/`](go/) | [Using CFX in Go](docs/using-in-go.md) | [Go consumer](go/examples/) |
| Rust 2021 | [`rust/`](rust/) | [Using CFX in Rust](docs/using-in-rust.md) | [Rust consumer](rust/examples/) |

The [public API reference](docs/public-api.md) compares the four interfaces.
The [C ABI specification](docs/c-abi-specification.md) documents ownership,
lifetimes, and version negotiation for callers using [`cfx.h`](abi/cfx.h).

## File formats

| Format | Data model |
| --- | --- |
| [CONF](docs/conf-language-specification.md) (`.conf`) | Raw strings and one-level sections |
| [INI](docs/ini-language-specification.md) (`.ini`) | Raw or quoted strings and one-level sections |
| [CFX](docs/cfx-language-specification.md) (`.cfx`) | Typed scalars, dotted paths, arrays, inline tables, and arrays of tables |

These specifications define the dialects supported by CFX. File extensions do
not imply compatibility with every other CONF, INI, or TOML implementation.

## Build and verify

The full cross-language verification requires Go 1.21 or later, Rust, C17 and
C++20 compilers, CMake 3.20 or later, and Bash. Python 3 enables the complete
machine-readable report; without it, the verifier writes a reduced report.
From the repository root, run:

```sh
./tools/verify.sh
```

This builds the four implementations, runs their tests against the shared
fixture corpus, checks release and development version behavior, and writes an
aggregate report to `build/verify/report.json`. See [tools/verify.sh](tools/verify.sh)
for options to select individual implementations or choose another report path.