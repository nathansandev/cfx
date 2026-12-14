# CFX for Visual Studio Code

This extension associates `.cfx` files with the CFX language and provides
TextMate syntax highlighting, editor language settings, and snippets. It does
not currently validate, format, or complete CFX documents.

The syntax grammar follows the repository's
[CFX language specification](https://github.com/nathansandev/cfx/blob/main/docs/cfx-language-specification.md).

## Run locally

From the repository root, open an Extension Development Host with:

```sh
code --extensionDevelopmentPath="$PWD/editors/vscode"
```

Open a `.cfx` file in the new window to try the grammar and snippets. Changes
to the manifest, grammar, language configuration, or snippets take effect after
reloading that window.

## Package

From this directory, use the locked packaging tool:

```sh
npm ci --ignore-scripts
npm run package
```

The command creates a `.vsix` package in this directory. Install it in VS Code
with **Extensions: Install from VSIX...**.

## Scope

The extension currently supports CFX `.cfx` files. CONF and INI have separate
grammars and are not claimed as CFX, even though the CFX command-line tool can
also read those formats.
