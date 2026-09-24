# CFX

CFX is a configuration-language library family implementing three repository-owned formats:

- **CONF** (`.conf`), a closed string-and-table language.
- **INI** (`.ini`), a closed string-and-table language.
- **CFX** (`.cfx`), the evolving typed configuration data language.

CONF and INI are not claims of compatibility with Apache, NGINX, Python `configparser`, Windows
INI, or other external dialects. Parsers are data-only: they do not import files, read the
environment, interpolate values, execute code, or resolve secrets.

## Documentation

- [C guide](docs/using-c.md) | [C++ guide](docs/using-cpp.md) | [Go guide](docs/using-go.md) | [Rust guide](docs/using-rust.md)
- [Consumer examples](examples/consumers/): [C](examples/consumers/c/) | [C++](examples/consumers/cpp/) | [Go](examples/consumers/go/) | [Rust](examples/consumers/rust/)
- [CONF specification](docs/conf-language-specification.md)
- [INI specification](docs/ini-language-specification.md)
- [CFX specification](docs/cfx-language-specification.md)
- [C ABI](docs/abi-specification.md), public header: [`abi/cfx.h`](abi/cfx.h)

The language specifications are authoritative for syntax and semantics. The shared executable
specification corpus is under [`tests/fixtures/spec/`](tests/fixtures/spec/).

## Versioning

The resolver in [`tools/cfx-version.sh`](tools/cfx-version.sh) is the source of version semantics for
all four implementations. A clean exact `vMAJOR.MINOR.PATCH` tag reports the numeric release version,
for example `v0.2.0` reports `0.2.0`. Commits after a valid tag report
`<tag>-dev.<distance>+g<12-character-commit>`. If no valid tag is reachable, the version uses the
total commit count in `0.0.0-dev.<count>+g<12-character-commit>`. A dirty tracked checkout appends
`.dirty`; untracked files do not affect the version. Without Git metadata, a valid root `VERSION`
stamp is used, otherwise the fallback is `v0.0.0-dev`.

CMake generates ignored C and C++ version headers during configuration, Rust generates its ignored
version module from `build.rs`, and Go builds that need checkout-specific version data generate and
select their ignored module explicitly:

```sh
sh tools/generate-version.sh go
go test -tags cfx_version_generated ./go/...
```

Committed fallback modules and headers report `v0.0.0-dev`. Generated files are kept beside their
fallbacks and are never tracked. Cargo package metadata is stamped in a temporary staging copy by
[`tools/rust-package-metadata.sh`](tools/rust-package-metadata.sh); ordinary builds do not rewrite
tracked manifests. See [Versioning](docs/versioning.md) for resolver commands and build integration.

The approved CONF and INI specifications define their closed syntax and semantics, and their release
labels follow the CFX repository Git tag like the rest of the project. The numeric `CFX_ABI_VERSION`
token in `abi/cfx.h` is used only for binary compatibility negotiation by the C ABI. It is currently
`0.1`, and is not a separate project release version or an ABI stability promise. User-facing
project release-version displays use the Git-tag-derived CFX version described above.

The Go module is rooted at the repository and its `go` package retains the import path
`github.com/nathansandev/cfx/go`, so the root Git release tag also selects its published module
version. Cargo requires a literal package version in `Cargo.toml`; the source manifest uses `0.0.0`
for local checkout builds, while package metadata is derived from the same resolver in a temporary
staging copy.

## Scope and limitations

CFX is a parser and lossless configuration editing library, not a configuration runtime. Its
parsers do not include files, read environment variables, interpolate, execute directives, resolve
secrets, apply schemas, or interpret external CONF/INI dialects. CONF and INI are repository-owned
languages, not compatibility modes for Apache, NGINX, Python `configparser`, Windows INI, or other
formats. The C ABI is experimental; no stable ABI or performance guarantee is claimed.

## Implementations

Four independent native implementations support all three formats. C++ and C are separate
implementations; Go and Rust do not use the C ABI.

| Language | Source | Public API |
|---|---|---|
| C17 | [`c/`](c/) | ABI in `abi/cfx.h` |
| C++20 | [`cpp/`](cpp/) | Headers in `cpp/include/cfx/` |
| Go | [`go/`](go/) | `package cfx` |
| Rust 2021 | [`rust/`](rust/) | `cfx` crate |

See the [ABI specification](docs/abi-specification.md) for C ABI ownership and lifetime
requirements.

## Verification

Run the cross-language suites, sanitizer builds, consumer/package checks, and version-contract
fixtures against the shared corpus:

```sh
tools/verify.sh
```

For one implementation, run Go tests in `go/`, configure CMake in `c/` or `cpp/`, or run
`cargo test --manifest-path rust/Cargo.toml`. `bash tools/test-versioning.sh` checks release tags,
development distance, no-tag history, dirty state, untracked files, source fallbacks, and no-Git
stamps. CI runs the root verifier; this repository state makes no claim that CI has passed.
