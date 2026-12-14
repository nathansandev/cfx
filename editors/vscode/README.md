# CFX for Visual Studio Code

Write **CFX (Config Format eXtended)** files with syntax highlighting, contextual
completions, and formatting. The CFX parser checks your configuration as you type
using the bundled `cfxq` executable.

[Language specification](https://github.com/nathansandev/cfx/blob/main/docs/cfx-language-specification.md) · [Install CFX](https://github.com/nathansandev/cfx#install) · [Report an issue](https://github.com/nathansandev/cfx/issues)

## Install

Open [CFX in the Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
or run the following command with the VS Code CLI on your path.

```sh
code --install-extension nathansan.cfx
```

Open a `.cfx` file and check that the status bar shows **CFX**.
For offline installation, download the matching VSIX from
[GitHub Releases](https://github.com/nathansandev/cfx/releases) and choose
**Extensions: Install from VSIX...** in the Command Palette.

## Try it in a file

Create `service.cfx` and paste this example.

```cfx
[service]
port:int = 8080
enabled:bool = true
features = ["metrics", "tracing"]

[[upstreams]]
host = "primary.example.com"
weight = 80
---
host = "backup.example.com"
weight = 20
```

Add another `---` at the end of the file. On the next line, press **Ctrl+Space**
to suggest `host` and `weight` for the new upstream. Each entry has its own keys.

## Completions

| Where you type | What CFX suggests |
| --- | --- |
| After `[` or `[[` | Known section names |
| At the start of a line | Fields from the current section, followed by common keys |
| After `port:` | Type assertions such as `int`, `float`, and `number` |
| After `enabled:bool =` | `true` and `false` |

CFX remembers section and field names from saved files in the current workspace.
String suggestions come from the same key in the open document.

## Validation and formatting

Run **CFX: Validate Document** from the Command Palette to check the current
file. Open **Problems** to read parser errors. For example, changing
`port:int = 8080` to `port:int = "8080"` produces a type mismatch.

Validation uses the `cfxq` executable bundled with the extension on Linux x64
and ARM64, macOS Intel and Apple silicon, and Windows x64. VS Code selects the
matching package for your platform. Linux packages are shared by Debian,
Fedora, and other glibc-based distributions. To use another installation, set
`cfx.executable` to its full path in **User Settings**.

Run **Format Document** to normalize spacing around assignments. The formatter
preserves multiline string content, line endings, and whether the file ends
with a newline. Formatting and completions work without `cfxq`.

## Snippets

Type `cfx` and press **Ctrl+Space** to browse snippets. Press **Tab** to move
between fields.

| Prefix | Inserts |
| --- | --- |
| `cfx` | Key and value |
| `cfx-type` | Assignment with a choice of type assertions |
| `cfx-section` | Section header |
| `cfx-array-table` | Array of tables header |
| `cfx-multiline` | Triple-quoted string |
