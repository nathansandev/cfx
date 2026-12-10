# CFX

CFX is a configuration library for C, C++, Go, and Rust. It parses CONF, INI,
and CFX files, serializes values in a consistent format, and preserves comments
and formatting when you edit a file.

The CFX format supports typed values, dotted paths, nested sections, inline
tables, arrays, and arrays of tables. The parser reads configuration values
without importing files or expanding placeholders.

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

The install scripts download a prebuilt bundle from the latest GitHub release.
Bundles are available for Linux x86-64, macOS on Apple silicon, and Windows
x86-64.

On Linux and macOS, run:

```sh
curl -fsSL https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.sh | sh
```

The installer unpacks the bundle into `~/.local` and tells you how to update
`PATH` if it does not include `~/.local/bin`. The bundle includes `cfxq`, the C
and C++ libraries, public headers, and CMake package files. You need CMake to
build the C or C++ library from source or to configure a project that uses the
CMake package.

On Windows, run the PowerShell installer:

```powershell
$installer = Join-Path $env:TEMP 'cfx-install.ps1'
Invoke-WebRequest https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.ps1 -OutFile $installer
& $installer
```

The Windows installer uses `%LOCALAPPDATA%\CFX` and adds its `bin` directory
to your user `PATH`. Open a new terminal after installation. Set
`CFX_INSTALL_PREFIX` before running either installer to use a different
directory.

## Command-line tool

Use `cfxq` to query CONF, INI, and CFX files and write the results as
configuration. Run `cfxq --help` to see the available options. [cfxq usage guide](cfxq/README.md)

## Quickstarts

Choose your language to browse the source, add CFX to your project, or run the
bundled example. Each example prints `8080`.

| Language | Source | Guide | Run the bundled example |
| --- | --- | --- | --- |
| C17 | [`c/`](c/) | [Using CFX in C](docs/using-in-c.md) | [Build and run](docs/using-in-c.md#run-the-example) |
| C++20 | [`cpp/`](cpp/) | [Using CFX in C++](docs/using-in-cpp.md) | [Build and run](docs/using-in-cpp.md#run-the-example) |
| Go 1.21+ | [`go/`](go/) | [Using CFX in Go](docs/using-in-go.md) | [Run with Go](docs/using-in-go.md#run-the-example) |
| Rust 2021 | [`rust/`](rust/) | [Using CFX in Rust](docs/using-in-rust.md) | [Run with Cargo](docs/using-in-rust.md#run-the-example) |

The [public API reference](docs/public-api.md) compares the four interfaces.
The [C ABI specification](docs/c-abi-specification.md) documents ownership,
lifetimes, and version negotiation for callers using [`cfx.h`](abi/cfx.h).

## File formats

| Format | Data model |
| --- | --- |
| [CONF](docs/conf-language-specification.md) (`.conf`) | Raw strings and one-level sections |
| [INI](docs/ini-language-specification.md) (`.ini`) | Raw or quoted strings and one-level sections |
| [CFX](docs/cfx-language-specification.md) (`.cfx`) | Typed scalars, dotted paths, arrays, inline tables, and arrays of tables |

CFX follows the dialects defined in these specifications. Other tools that use
the same file extensions may follow different syntax rules.

## Build and test

The cross-language test suite requires Go 1.21 or later, Rust, C17 and C++20
compilers, CMake 3.20 or later, and Bash. The test script uses Python 3 to write
the full machine-readable report. If Python 3 is unavailable, the script writes
a shorter report.
From the repository root, run:

```sh
./tools/test-cross-language.sh
```

The suite builds and tests all four implementations against the shared fixture
corpus, checks release and development version behavior, and writes a report to
`build/cross-language-tests/report.json`. See the [cross-language test script](tools/test-cross-language.sh)
for options to test individual implementations or choose a different report path.
