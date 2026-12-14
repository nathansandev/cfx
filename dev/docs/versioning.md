# CFX versioning

`tools/cfx-version.sh` is the authoritative version resolver. It uses Git and
standard shell utilities, and accepts an exact `vMAJOR.MINOR.PATCH` release tag
pattern.

| Repository state | Full version |
| --- | --- |
| Clean `HEAD` exactly at a valid release tag | Tag without the leading `v`, for example `0.2.0` |
| Commits after the nearest reachable valid release tag | `<tag>-dev.<distance>+g<12-character-commit>` |
| No reachable valid release tag | `0.0.0-dev.<total-commit-count>+g<12-character-commit>` |
| Dirty tracked checkout | The applicable development version with `.dirty` appended |
| No Git metadata | A valid root `VERSION` stamp, otherwise `v0.0.0-dev` |

Untracked files do not affect the version. The resolver accepts `--full`,
`--numeric`, `--commit`, and `--timestamp`; omitting an option is equivalent to
`--full`. `--numeric` returns the release base for package tools that need the
numeric part. The commit timestamp is returned in ISO 8601 form when Git is
available and `unknown` otherwise.

The CMake configure integration resolves the version and generates ignored C and
C++ headers beside their committed fallbacks. Rust's build script invokes the
same resolver and emits its ignored module beside the fallback. Go has no
automatic build hook, so checkout builds that require the resolved version
generate and select the module explicitly:

```sh
sh tools/generate-version.sh go
go build -tags cfx_version_generated ./go/...
```

Generated artifacts are `abi/cfx_version_generated.h`,
`cpp/include/cfx/version_generated.hpp`, `rust/src/version_generated.rs`,
`go/version_generated.go`, and `bindings/python/src/cfx/_version_generated.py`.
They are ignored and can be removed without affecting clean source builds. Each
committed fallback reports `v0.0.0-dev`. The Python binding imports its
generated module when present and otherwise falls back to `v0.0.0-dev`, matching
the convention used by the other languages. Rust package metadata uses a
temporary staged manifest populated by the resolver, while the tracked crate
version is kept aligned with the upcoming release. See
[`tools/test-versioning.sh`](../../tools/test-versioning.sh) for the
deterministic version-contract checks.

## Source archives

A GitHub-generated source archive lacks Git metadata. To build an archive
downloaded from the `v0.2.0` tag with its release version, run this command from
the extracted repository root before configuring CMake or building with Cargo.

```sh
printf '%s\n' v0.2.0 > VERSION
```

The `VERSION` stamp uses the full tag with its leading `v`. A release archive
prepared for reuse can include this file so consumers can use exact CMake
package versions immediately. Unstamped archives use the development fallback.
Go module consumers get their version from module metadata.
