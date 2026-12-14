# CFX releases

Use a [GitHub release](https://github.com/nathansandev/cfx/releases) containing
the requested binding. Replace TAG with the full tag, including the leading v.

- Rust: `cargo add cfx --git https://github.com/nathansandev/cfx.git --tag TAG`.
  Cargo finds the crate under rust/. Keep Cargo.lock for reproducible builds.
- Python: download the matching wheel and run `python -m pip install ./FILE.whl`.
  For a source build, use
  `python -m pip install "cfx @ git+https://github.com/nathansandev/cfx.git@TAG#subdirectory=bindings/python"`.
  This requires Git, sh, CMake and a C17 compiler. Use a fresh virtual environment
  to avoid conflicts with unrelated distributions named cfx.
- Node: `npm install @nathansan/cfx` after the first npm publication.
- VS Code: `code --install-extension nathansan.cfx` after Marketplace publication.

Native packages target Ubuntu 24.04 x64, macOS 15 ARM64 and Windows x64.
Linux wheels are platform-specific builds, with no manylinux compatibility claim.

## Preview and publish

In Actions → Release → Run workflow, choose main and enter a numeric version
such as 0.2.0. Manual runs build and verify packages without publishing.
Download and extract cfx-packages. Install the VSIX in a temporary VS Code
profile and try syntax highlighting and snippets on a .cfx file.

For production, push a new stable vMAJOR.MINOR.PATCH tag on main. Review
the artifacts from the tag run before approving release-approval. The workflow
publishes GitHub assets first, then the Marketplace and npm jobs run separately.
If one registry fails, rerun only failed jobs on that run.

## Register npm once before the first production tag

Run the manual preview on main with an unused version such as 0.2.0.
Wait for all verification jobs to succeed. Extract the cfx-packages artifact
and compare the tarball digest with the package job summary. From that folder:

```sh
shasum -a 256 nathansan-cfx-0.2.0.tgz
npm login
npm whoami
```

Confirm the account is nathansan, then publish the assembled tarball:

```sh
npm publish ./nathansan-cfx-0.2.0.tgz --access public --ignore-scripts
npm logout
```

The source manifest stays private to prevent accidental source-only publication.
The tarball includes native modules for all three release platforms.

When ready for the next release, configure GitHub Actions in the npm package's
Trusted Publishing settings. Use owner nathansandev, repository cfx, workflow
release.yml and environment npm. Enable direct npm publish. Complete the first
CI publication within two days of creating the connection.

Use a higher version for the first production tag (for example v0.2.1).
Every production tag attempts npm publication. Never reuse the manual version.
The other GitHub environments are release-approval and vscode-marketplace.
