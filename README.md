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

## Install

The repository installers download a prebuilt archive from the latest GitHub
Release. Bundles are available for Linux x86-64, macOS Apple silicon, and
Windows x86-64.

On Linux and macOS, run:

```sh
curl -fsSL https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.sh | sh
```

The installer downloads the current platform bundle into `~/.local` and prints
the directory to add when `~/.local/bin` is missing from PATH. The bundle includes `cfxq`, the
C and C++ libraries, public headers, and CMake package files. CMake is only
needed when building CFX from source or configuring a CMake consumer.

On Windows, run the PowerShell installer:

```powershell
$installer = Join-Path $env:TEMP 'cfx-install.ps1'
Invoke-WebRequest https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.ps1 -OutFile $installer
& $installer
```

The Windows installer uses `%LOCALAPPDATA%\CFX` and adds its `bin` directory
to your user PATH. Open a new terminal after installation. Set
`CFX_INSTALL_PREFIX` before running either installer to use a different
directory.

## Command-line tool

Use `cfxq` to query CONF, INI, and CFX files and write the results as
configuration. Run `cfxq --help` to see the available options. [cfxq usage guide](cfxq/README.md)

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

## Build and test

The full cross-language tests requires Go 1.21 or later, Rust, C17 and
C++20 compilers, CMake 3.20 or later, and Bash. Python 3 enables the complete
machine-readable report; without it, the verifier writes a reduced report.
From the repository root, run:

```sh
./tools/test-cross-language.sh
```

This builds the four implementations, runs their tests against the shared
fixture corpus, checks release and development version behavior, and writes an
aggregate report to `build/cross-language-tests/report.json`. See [tools/test-cross-language.sh](tools/test-cross-language.sh)
for options to select individual implementations or choose another report path.
