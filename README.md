# CFX

CFX reads, writes, and edits configuration files in **C, C++, Go, and Rust**. Each implementation
uses its own parser and runs against the same [conformance fixtures](tests/fixtures/spec/).

Use canonical output for deterministic serialization. Use lossless editing when comments,
whitespace, and the original layout matter, such as when a tool updates one setting in a file
maintained by a person.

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

From a checkout, run the Go consumer with Go 1.21 or later. It reads a typed port setting and
prints `8080`.

```sh
(cd go/examples && go run .)
```

The Go guide shows how to [change a value while preserving its comment and spacing](docs/using-in-go.md#edit-a-value-without-rewriting-the-file).

| Implementation | Usage guide | Example | Public API |
| --- | --- | --- | --- |
| C17 | [C](docs/using-in-c.md) | [C consumer](c/examples/) | [`cfx.h`](abi/cfx.h) |
| C++20 | [C++](docs/using-in-cpp.md) | [C++ consumer](cpp/examples/) | [`cfx/cfx.hpp`](cpp/include/cfx/cfx.hpp) |
| Go | [Go](docs/using-in-go.md) | [Go consumer](go/examples/) | [`github.com/nathansandev/cfx/go`](go/) |
| Rust 2021 | [Rust](docs/using-in-rust.md) | [Rust consumer](rust/examples/) | [`cfx` crate](rust/) |

## Formats

| Format | Data model |
| --- | --- |
| [CONF](docs/conf-language-specification.md) (`.conf`) | Raw strings and one-level sections |
| [INI](docs/ini-language-specification.md) (`.ini`) | Raw or quoted strings and one-level sections |
| [CFX](docs/cfx-language-specification.md) (`.cfx`) | Typed scalars, dotted paths, arrays, inline tables, and arrays of tables |

CONF and INI follow the specifications in this repository. File extensions alone do not imply
compatibility with other dialects. Parsing is data-only. It performs no imports, interpolation,
environment lookups, or code execution. The [C ABI specification](docs/c-abi-specification.md)
describes ownership and lifetimes for the experimental C API.

## Verification

Run the shared conformance suite on Linux with Go 1.21 or later, a Rust toolchain, CMake, and
C17/C++20 compilers. It also checks native sanitizer builds, consumer projects, and versioning.

```sh
./tools/verify.sh
```

The verifier writes `build/verify/report.json`. See [the GitHub Actions workflow](.github/workflows/cross-language-verification.yml)
for the CI configuration. When adding syntax or changing canonical output, add a shared fixture
so all four implementations exercise the same behavior.

## Versions and license

Root Git tags version the project, its language specifications, and the Go module. See
[Versioning](docs/versioning.md) for development builds, generated metadata, and source archives.
Go users upgrading from `v0.1.0` can follow the [migration notes](docs/using-in-go.md#upgrading-from-v010).
The C ABI has a separate compatibility token. Rust is available from the source tree as a path
dependency. The project is licensed under [Apache-2.0](LICENSE).
