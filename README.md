<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="icons/cfx-logo-horizontal-dark.svg">
    <img src="icons/cfx-logo-horizontal-light.svg" alt="CFX" width="116" height="40">
  </picture>
</h1>

<p align="center">
  Read and edit CONF, INI, and CFX files while preserving comments and formatting.
</p>

<p align="center">
  <a href="#quickstart">Quickstart</a> ·
  <a href="#install">Install</a> ·
  <a href="docs/public-api.md">API reference</a> ·
  <a href="docs/cfx-language-specification.md">Language specification</a> ·
  <a href="https://github.com/nathansandev/cfx/releases">Releases</a>
</p>

CFX is a configuration library for reading and editing CONF, INI, and CFX files
in C, C++, Go, Rust, Python, and JavaScript/TypeScript. It provides consistent
value lookup and serialization, and preserves comments and formatting when you
edit an existing file.

The C++, Go, and Rust packages are native implementations. Python and
JavaScript/TypeScript use the C ABI from the C library. CFX handles typed values,
dotted paths, nested sections, inline tables, arrays, and arrays of tables.
Parsing is data-only: it does not follow include directives or expand
placeholders.

## Quickstart

Save this as `service.cfx`. The `[service]` section groups related settings,
and `---` separates the two entries in the `upstreams` array of tables.

```cfx
[service]
port = 8080
features = ["metrics", "tracing"]

[[upstreams]]
host = "primary.example"
---
host = "backup.example"
```

### Read a value in Python

With the [Python package](#install) installed, open the file and look up the
port by its path. The parser infers the format from the file extension.

```python
from cfx import parse_file

with parse_file("service.cfx") as config:
    port = config.lookup(["service", "port"]).integer
    print(port)  # 8080
```

### Query the same file from the command line

The [native SDK](#native-sdk) includes `cfxq`. In a POSIX shell, select the
port and write it as a standalone configuration entry.

```sh
cfxq '{port: .service.port}' service.cfx
```

```cfx
port = 8080
```

See the [cfxq guide](cfxq/README.md) for filters, transformations, and output formats.

## Install

Choose a language guide for setup and examples. The Git commands below target
`v0.2.0`. Check [GitHub Releases](https://github.com/nathansandev/cfx/releases)
for a published tag that includes your package.

| Language guide | Installation | Source |
| --- | --- | --- |
| [C17](docs/using-in-c.md) | Install the [SDK](#native-sdk) and link `cfx::c` with CMake. | [C](c/) |
| [C++20](docs/using-in-cpp.md) | Install the [SDK](#native-sdk) and link `cfx::cpp` with CMake. | [C++](cpp/) |
| [Go 1.21+](docs/using-in-go.md) | `go get github.com/nathansandev/cfx/go@v0.2.0` | [Go](go/) |
| [Rust 2021](docs/using-in-rust.md) | `cargo add cfx --git https://github.com/nathansandev/cfx.git --tag v0.2.0` | [Rust](rust/) |
| [Python 3.9+](docs/using-in-python.md) | Install a [release wheel](https://github.com/nathansandev/cfx/releases) or [build from Git](#python-from-git). | [Python](bindings/python/) |
| [JavaScript / TypeScript](docs/using-in-javascript.md) (Node.js 20+) | `npm install @nathansan/cfx` | [Node.js](bindings/javascript/) |

C, C++, Go, and Rust each have a native implementation. Python and the
[npm package](https://www.npmjs.com/package/@nathansan/cfx) use the C parser
through the [C ABI](docs/c-abi-specification.md). Both ship their native runtime
in prebuilt packages. The npm package also includes TypeScript declarations.

### Python from Git

Use a virtual environment with Git, a POSIX shell, CMake 3.16 or later, and
a C17 compiler. This command builds the C library locally.

```sh
python -m pip install "cfx @ git+https://github.com/nathansandev/cfx.git@v0.2.0#subdirectory=bindings/python"
```

### Native SDK

The installers download the latest release bundle with `cfxq`, C and C++
libraries, headers, and CMake package files. Linux SDK archives also include
pkg-config metadata. Supported targets include Linux x64 and ARM64, macOS Intel
and Apple silicon, and Windows x64.

**Linux and macOS**

```sh
curl -fsSL https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.sh | sh
```

The installer asks for the install directory and whether to add CFX's
environment setup to your shell profile. The default prefix is `~/.local`.
Accepting shell integration adds a managed source block to `.bashrc`, `.zshrc`,
or `.profile`; declining it leaves your profile untouched and prints a command
to load the environment in the current shell. That environment makes CFX's
`bin`, CMake package, and pkg-config package discoverable. The prompts work
when the installer is piped from `curl` because they read from the terminal.

Set `CFX_INSTALL_PREFIX` or pass `--prefix DIR` to choose another install
directory. For noninteractive installs, the script uses the selected/default
prefix and skips shell-profile changes. A home-directory install does not need
`sudo`. CMake and pkg-config only read the installed files and use your
environment, so they do not need `sudo` either. Only a protected install prefix
such as `/usr/local` requires administrator write permission.

To install the development version from a local checkout, run the installer
from inside the CFX Git repository:

```sh
sh scripts/install.sh --dev
```

This builds C, C++, and `cfxq` from that checkout into a temporary staging
directory, then installs the result to the selected prefix. It requires Git,
CMake, C and C++ compilers, and Go. The regular curl command continues to
install the latest published release.

To remove an installation, run this from a POSIX shell or pass the same
`--prefix DIR` used for a custom install:

```sh
curl -fsSL https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.sh | sh -s -- --uninstall
```

The script removes CFX binaries, SDK files, package metadata, its managed
profile block, and CFX file association assets while leaving unrelated files in
the prefix. For a noninteractive uninstall, add `--yes`; use `--dry-run` to
preview first.

**Windows PowerShell**

```powershell
$installer = Join-Path $env:TEMP 'cfx-install.ps1'
Invoke-WebRequest https://raw.githubusercontent.com/nathansandev/cfx/main/scripts/install.ps1 -OutFile $installer
& $installer
```

The installer adds `%LOCALAPPDATA%\CFX\bin` to your user `PATH` and
`%LOCALAPPDATA%\CFX` to your user `CMAKE_PREFIX_PATH`. Open a new terminal to
use `cfxq` and let CMake find the installed packages. These per-user settings do
not require administrator permission.

To uninstall, download the script as above and run `& $installer -Uninstall`.
Pass `-Prefix` if you installed to a custom directory. This removes CFX files,
its user environment entries, and its `.cfx` icon registration without removing
unrelated files from the installation prefix. For noninteractive use, add
`-Yes`; use `-DryRun` to preview the actions.

<details>
<summary>Custom installation directories and file icons</summary>

Set `CFX_INSTALL_PREFIX` before running either installer to change the destination.
Both installers register the `.cfx` file icon. On Linux, if the icon is missing
after a custom installation, add the prefix's `share` directory to
`XDG_DATA_DIRS`. On macOS and Windows, registration leaves your default
application for `.cfx` files unchanged.

</details>

## File formats

The same setting can have a different type depending on the file format.
For example, `port = 8080` produces a string in CONF and INI and an integer in CFX.

| Specification | Values | Structure |
| --- | --- | --- |
| [CONF](docs/conf-language-specification.md) | Raw strings | One level of sections |
| [INI](docs/ini-language-specification.md) | Raw or quoted strings | One level of sections |
| [CFX](docs/cfx-language-specification.md) | Strings, numbers, booleans, and null | Nested sections, dotted paths, arrays, inline tables, and arrays of tables |

The parser follows the linked dialects; it does not follow include directives
or expand placeholders. Other tools may interpret the same extensions
differently.

## VS Code

Install [CFX from the Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or run the following command.

```sh
code --install-extension nathansan.cfx
```

Open a `.cfx` file for syntax highlighting, completions, and snippets.
Run **CFX: Validate Document** to check the file with the bundled `cfxq`,
or **Format Document** to normalize spacing.

See the [extension guide](editors/vscode/README.md) for examples,
[release guide](docs/releases.md) for offline VSIX installation, and
[development guide](editors/vscode/DEVELOPMENT.md) for local builds.

## Build and test

The full suite requires Bash, C17 and C++20 compilers, CMake 3.20+, Go 1.21+,
Rust, Python 3.9+, and Node.js 20+. From the repository root, install TypeScript
for the JavaScript type checks and run the suite.

```sh
npm --prefix bindings/javascript ci --ignore-scripts
./tools/test-cross-language.sh
```

The suite tests all six interfaces against shared fixtures, checks release and
development versions, and writes results to `build/cross-language-tests/report.json`.
See the [test script](tools/test-cross-language.sh) for options to select a
language or change the report path.

To reproduce the Linux release jobs locally, run `make ci`. This builds Linux
packages and validates the VSIX under `build/ci/`. The default version is
`0.2.0`.
