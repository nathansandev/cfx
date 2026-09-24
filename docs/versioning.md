# CFX versioning

`tools/cfx-version.sh` is the authoritative version resolver. It uses Git and standard shell
utilities, and accepts an exact `vMAJOR.MINOR.PATCH` release tag pattern.

| Repository state | Full version |
| --- | --- |
| Clean `HEAD` exactly at a valid release tag | Tag without the leading `v`, for example `0.2.0` |
| Commits after the nearest reachable valid release tag | `<tag>-dev.<distance>+g<12-character-commit>` |
| No reachable valid release tag | `0.0.0-dev.<total-commit-count>+g<12-character-commit>` |
| Dirty tracked checkout | The applicable development version with `.dirty` appended |
| No Git metadata | A valid root `VERSION` stamp, otherwise `v0.0.0-dev` |

Untracked files do not affect the version. The resolver accepts `--full`, `--numeric`, `--commit`,
and `--timestamp`; omitting an option is equivalent to `--full`. `--numeric` returns the release
base for package tools that need the numeric part. The commit timestamp is returned in ISO 8601 form
when Git is available and `unknown` otherwise.

The CMake configure integration resolves the version and generates ignored C and C++ headers beside
their committed fallbacks. Rust's build script invokes the same resolver and emits its ignored module
beside the fallback. Go has no automatic build hook, so checkout builds that require the resolved
version generate and select the module explicitly:

```sh
sh tools/generate-version.sh go
go build -tags cfx_version_generated ./go/...
```

Generated artifacts are `abi/version_generated.h`, `cpp/include/cfx/version_generated.hpp`,
`rust/src/version_generated.rs`, and `go/version_generated.go`. They are ignored and can be removed
without affecting clean source builds. Each committed fallback reports `v0.0.0-dev`. Rust package
metadata uses a temporary staged manifest populated by the resolver, leaving the tracked
`rust/Cargo.toml` unchanged. See [`tools/test-versioning.sh`](../tools/test-versioning.sh) for the
deterministic version-contract checks.
