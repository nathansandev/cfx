<picture>
  <source media="(prefers-color-scheme: dark)" srcset="icons/cfx-dark.svg">
  <img src="icons/cfx-light.svg" alt="CFX" width="144">
</picture>

# CFX

[GitHub releases](https://github.com/nathansandev/cfx/releases) · [npm](https://www.npmjs.com/package/@nathansan/cfx) · [VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx) · [Language specification](docs/cfx-language-specification.md)

CFX (Config Format eXtended) is a configuration library for C, C++, Go, Rust,
Python, and JavaScript/TypeScript. It parses CONF, INI, and CFX files, serializes
values in a consistent format, and preserves comments and formatting when you
edit a file.

The C++, Go, and Rust packages are independent native implementations. Python
and JavaScript/TypeScript are bindings over the experimental C ABI provided by
the C library, so they share its parser and never reimplement the grammar.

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

Choose the package for your project. The pinned commands below target the
`v0.2.0` release. Use a tag available on [GitHub](https://github.com/nathansandev/cfx/releases)
that includes your binding.

| Language | Add CFX to your project |
| --- | --- |
| [C](docs/using-in-c.md) | Install the [SDK](#native-sdk) and link `cfx::c` with CMake. |
| [C++](docs/using-in-cpp.md) | Install the [SDK](#native-sdk) and link `cfx::cpp` with CMake. |
| [Go](docs/using-in-go.md) | `go get github.com/nathansandev/cfx/go@v0.2.0` |
| [Rust](docs/using-in-rust.md) | `cargo add cfx --git https://github.com/nathansandev/cfx.git --tag v0.2.0` |
| [Python](docs/using-in-python.md) | `python -m pip install "cfx @ git+https://github.com/nathansandev/cfx.git@v0.2.0#subdirectory=bindings/python"` |
| [JavaScript and TypeScript](docs/using-in-javascript.md) | `npm install @nathansan/cfx` |

The Python Git installation builds the C library locally. To skip compilation,
install the matching wheel from [GitHub Releases](https://github.com/nathansandev/cfx/releases).
The [npm package](https://www.npmjs.com/package/@nathansan/cfx) bundles native
code and TypeScript declarations. Version 0.1.0 supports Linux x64 with glibc.
The 0.2.0 packages target Linux x64 and ARM64, macOS Intel and Apple silicon,
and Windows x64.

### Native SDK

The install scripts download a prebuilt bundle from the latest GitHub release.
Bundles are available for Linux x86-64 and ARM64, macOS Intel and Apple silicon,
and Windows x86-64.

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

The Windows installer uses `%LOCALAPPDATA%\CFX` and adds its `bin` directory to
your user `PATH`. Open a new terminal after installation. Set
`CFX_INSTALL_PREFIX` before running either installer to use a different
directory. The installers register the `.cfx` file icon with the operating
system. On Linux, the default `~/.local` install uses the standard
user data directory; with a custom prefix, add its `share` directory to
`XDG_DATA_DIRS` if the icon does not appear. On Windows, the icon registration
does not change the default application for `.cfx` files. On macOS, CFX
registers the icon without becoming the default application for opening `.cfx`
files.

## Command-line tool

Use `cfxq` to query CONF, INI, and CFX files and write the results as
configuration. Run `cfxq --help` to see the available options.
[cfxq usage guide](cfxq/README.md)

## VS Code

Install [CFX from the VS Code Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
with the Extensions panel or the VS Code CLI.

```sh
code --install-extension nathansan.cfx
```

Open a `.cfx` file for highlighting, snippets, contextual completions and
validation with the bundled `cfxq`. Use **CFX: Validate Document** to check
the current file or **Format Document** to normalize spacing.

For offline installation, choose the [VSIX for your platform](docs/releases.md).
See the [extension guide](editors/vscode/README.md) for examples and the
[development guide](editors/vscode/DEVELOPMENT.md) for local builds.

## Quickstarts

Choose your language to browse the source, add CFX to your project, or run the
bundled example. Each example prints `8080`.

| Language | Source | Guide | Run the bundled example |
| --- | --- | --- | --- |
| C17 | [`c/`](c/) | [Using CFX in C](docs/using-in-c.md) | [Build and run](docs/using-in-c.md#run-the-example) |
| C++20 | [`cpp/`](cpp/) | [Using CFX in C++](docs/using-in-cpp.md) | [Build and run](docs/using-in-cpp.md#run-the-example) |
| Go 1.21+ | [`go/`](go/) | [Using CFX in Go](docs/using-in-go.md) | [Run with Go](docs/using-in-go.md#run-the-example) |
| Rust 2021 | [`rust/`](rust/) | [Using CFX in Rust](docs/using-in-rust.md) | [Run with Cargo](docs/using-in-rust.md#run-the-example) |
| Python 3.9+ | [`bindings/python/`](bindings/python/) | [Using CFX in Python](docs/using-in-python.md) | [Build and run](docs/using-in-python.md#run-the-example) |
| Node.js 20+ | [`bindings/javascript/`](bindings/javascript/) | [Using CFX in JavaScript and TypeScript](docs/using-in-javascript.md) | [Build and run](docs/using-in-javascript.md#run-the-example) |

The [public API reference](docs/public-api.md) compares the six interfaces. The
[C ABI specification](docs/c-abi-specification.md) documents ownership,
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
compilers, CMake 3.20 or later, Python 3.9 or later, Node.js 20 or later, and
Bash. The Python and JavaScript targets build the shared C library and the
Node-API addon offline; the JavaScript type contract additionally requires
`npm --prefix bindings/javascript ci --ignore-scripts` (TypeScript only). The
test script uses Python 3 to write the full machine-readable report. If Python 3
is unavailable, the script writes a shorter report. From the repository root,
run:

```sh
./tools/test-cross-language.sh
```

The suite builds and tests all six implementations against the shared fixture
corpus, checks release and development version behavior, and writes a report to
`build/cross-language-tests/report.json`. See the
[cross-language test script](tools/test-cross-language.sh) for options to test
individual implementations or choose a different report path. GitHub Actions
runs this suite on Linux and macOS. Its Windows runner builds and tests the C,
C++, Go, and Rust implementations with their native toolchains.

To simulate the Linux release jobs locally, including package creation and
VSIX validation, run `make ci`. The target defaults to version `0.2.0` and
writes outputs under `build/ci/`. It does not build macOS or Windows packages.
