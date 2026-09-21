# CFX

CFX is a specification-first configuration-language project and library family. It defines
three repository-owned languages:

- **CONF** for `.conf` files
- **INI** for `.ini` files
- **CFX** for `.cfx` files

The project is alpha software. The language specifications, implementations, and ABI remain
in the `v0.x.x` series until the project charter says otherwise. The formats are configuration
languages, not schema languages, and their parsers are data-only: they do not import files,
read the environment, interpolate values, execute code, or resolve secrets.

## Normative starting points

- [CONF language specification](docs/conf-language-specification.md)
- [INI language specification](docs/ini-language-specification.md)
- [CFX language specification](docs/cfx-language-specification.md)
- [Specification fixtures](tests/fixtures/spec/)
- [Fuzz fixtures](tests/fixtures/fuzz/)
- [Development plan registry](dev/README.md)
- [Roadmap and fixed decisions](dev/plans/000-roadmap-and-fixed-decisions.md)
- [Specification governance](dev/archive/plans/010-specification-governance-and-standards.md)

Specifications are authoritative. The current Go implementation lives under `go/` and is
aligned with the three language specifications; it remains alpha software in the `v0.x.x`
series until the project charter says otherwise.

## Repository direction

The initial baseline targets independent native implementations in C, C++, Rust, and Go,
shared implementation-neutral conformance fixtures, an experimental C-compatible ABI supplied
by the C implementation, and later ABI-based secondary bindings. The complete work order and
the dependency gates are recorded in the development plans.
