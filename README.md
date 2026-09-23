# CFX

CFX is a configuration-language library family implementing three repository-owned formats:

- **CONF** (`.conf`), a closed string-and-table format, v0.1.0.
- **INI** (`.ini`), a closed string-and-table format, v0.1.0.
- **CFX** (`.cfx`), a typed configuration data format.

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

Run the cross-language builds and tests against the shared fixture corpus:

```sh
tools/verify.sh
```

For one implementation, run Go tests in `go/`, configure CMake in `c/` or `cpp/`, or run
`cargo test --manifest-path rust/Cargo.toml`. CI runs the root verifier.
