# Developing the CFX extension

## Run locally

From the repository root, open an Extension Development Host with:

```sh
code --extensionDevelopmentPath="$PWD/editors/vscode"
```

Open a `.cfx` file in the new window. Reload that window after changing the
manifest, grammar, extension code, language configuration, or snippets.

## Package

Packaging requires Node.js, npm, Git, Go 1.21+ and a POSIX shell.
From this directory, use the locked packaging tool.

```sh
npm ci --ignore-scripts
npm run package
```

The command builds the host platform's `cfxq`, then creates a VSIX under
`../../build/packages/vscode/<target>/`. The target is selected from the
host by default. For local development, Go can cross-compile the bundled CLI
by passing `--target`, for example `npm run package -- --target win32-x64`.
The other targets are `linux-x64`, `linux-arm64`, `darwin-x64`, and
`darwin-arm64`. Official release VSIX files are built and verified on matching
Linux, macOS, and Windows GitHub runners. Linux VSIX packages are shared across
Debian, Fedora, and other glibc-based distributions with the same CPU
architecture. The matching CLI is included inside each VSIX, so validation
works without a separate `cfxq` installation. Install a local package in VS Code with
**Extensions: Install from VSIX...**.

Release builds use the same output tree:

```text
build/
├── packages/
│   ├── npm/                 # JavaScript package tarball
│   ├── sdk/                 # C and C++ SDK archives
│   └── vscode/<target>/     # Platform-specific VSIX files
├── staging/
│   ├── npm/                 # Temporary npm package assembly
│   ├── sdk/                 # Temporary C/C++ SDK assembly
│   └── vscode/              # Isolated extension builds
├── python/wheels/           # Python wheel builds
└── node/modules/<target>/   # Native JavaScript modules
```

The C and C++ compiler workspaces stay under `build/c/` and `build/cpp/`.

The package version is resolved from the repository's nearest Git release tag.
Local builds use the matching development version, including the commit ID and
dirty state.
