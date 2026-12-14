# CFX releases

## Install a release

[GitHub Releases](https://github.com/nathansandev/cfx/releases) provides SDK
archives, Python wheels, the npm tarball, VSIX packages and `SHA256SUMS`.
Choose the release and architecture that match your environment.

| Platform | SDK with `cfxq` | VSIX suffix |
| --- | --- | --- |
| Linux x64 (glibc) | `cfx-linux-x86_64.tar.gz` | `linux-x64.vsix` |
| Linux ARM64 (glibc) | `cfx-linux-arm64.tar.gz` | `linux-arm64.vsix` |
| macOS Intel x64 | `cfx-macos-x86_64.tar.gz` | `darwin-x64.vsix` |
| macOS Apple silicon ARM64 | `cfx-macos-arm64.tar.gz` | `darwin-arm64.vsix` |
| Windows x64 | `cfx-windows-x86_64.zip` | `win32-x64.vsix` |

The Linux VSIX targets work across Debian, Fedora, and other glibc-based Linux
systems with a matching CPU architecture. CI checks `cfxq` in Debian stable and
Fedora images.

For C and C++, use the [SDK installer](../README.md#install). For
[Go](using-in-go.md), [Rust](using-in-rust.md) and [Python](using-in-python.md),
the guides show how to pin a GitHub release with Go modules, Cargo or pip.
Python wheels bundle the C runtime. Linux wheels are built on Ubuntu 24.04
and carry a platform tag without a manylinux compatibility guarantee.

For JavaScript and TypeScript, install [@nathansan/cfx on npm](https://www.npmjs.com/package/@nathansan/cfx)
with `npm install @nathansan/cfx`. For VS Code, install
[CFX on the Marketplace](https://marketplace.visualstudio.com/items?itemName=nathansan.cfx)
with `code --install-extension nathansan.cfx`. To install offline, download
the VSIX with the matching suffix and run `code --install-extension ./FILE.vsix`
using its actual filename.

## Preview and publish

Before pushing, run the Linux portion of the release checks locally:

```sh
make ci CFX_CI_VERSION=0.2.0
```

This runs the shared language tests, builds the Linux SDK, Python wheel, Node
addon, npm tarball and VSIX, then verifies the package contents and runs the
VSIX's bundled validator without opening VS Code. It requires the project
toolchains and Node.js headers. Outputs are written under `build/ci/`. This
simulates the Linux jobs only; GitHub Actions must still build and verify macOS
and Windows.

In Actions → Release → Run workflow, choose main and enter a numeric version
such as 0.2.0. Manual runs build and verify packages without publishing.
The `cfx-packages` artifact contains `npm/*.tgz` and `vscode/<target>/*.vsix`.
Each VSIX and its bundled `cfxq` are built on the matching native GitHub runner
and then exercised on Linux, macOS, and Windows. Verification also runs the
installed Python and Node.js examples and checks both TypeScript entry points.

For production, push a new stable vMAJOR.MINOR.PATCH tag on main. Review
the artifacts from the tag run before approving release-approval. The workflow
publishes GitHub assets first, then the Marketplace and npm jobs run separately.
If one registry fails, rerun only failed jobs on that run.

## Publish to npm after GitHub approval

In the Trusted Publishing settings for `@nathansan/cfx`, select GitHub Actions.
Use owner `nathansandev`, repository `cfx`, workflow filename `release.yml`
and environment `npm`. Enable `npm publish` and leave `npm dist-tag` disabled.

Once you approve the release in GitHub and the GitHub release succeeds,
the npm job checks that the tarball contains `@nathansan/cfx` and that its
version matches the Git tag. It uses OIDC to publish the verified tarball
publicly with provenance. No separate approval on npm is required.

## Publish to the VS Code Marketplace

Configure Trusted Publishing for publisher `nathansan` with owner
`nathansandev`, repository `cfx`, workflow `release.yml` and GitHub
environment `vscode-marketplace`. The job publishes each platform package
under `nathansan.cfx`. A retry skips versions already published for a target.
If a published binary needs correction, use a new release version.
