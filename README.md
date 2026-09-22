# CFX

CFX is a specification-first configuration-language project and library family. It defines
three repository-owned languages:

- **CONF** for `.conf` files (closed v0.1.0)
- **INI** for `.ini` files (closed v0.1.0)
- **CFX** for `.cfx` files (Config Extended; evolves only through the specification-first process)

The project is alpha software. Language specifications, native implementations, and the
experimental C ABI evolve through the project charter and specification-first process.
The formats are configuration languages, not schema languages. Parsers are data-only: they
do not import files, read the environment, interpolate values, execute code, or resolve
secrets.

## Project identity

| Name | Role |
|---|---|
| **CFX** (project) | The repository and library family that implements all three languages |
| **CFX** (language) | The evolving `.cfx` configuration data language |
| **CONF** | Repository-owned closed `.conf` language |
| **INI** | Repository-owned closed `.ini` language |

One library family implements all three. Modes are explicit (`CONF`, `INI`, `CFX`) plus
filename-based auto-selection where a native API exposes it. There is no Classic/Extended
mode split.

## Compatibility boundaries

There is **no** claim of universal `.conf` or `.ini` compatibility with Apache, NGINX,
Python `configparser`, EditorConfig, Windows INI, or any other external dialect. CONF and
INI are first-class, self-contained repository languages with fixed grammars. External
sources used during authoring are evidence for the compatibility boundary only; they are
not syntax requirements. See the compatibility sections in each language specification.

CFX is independent of CONF and INI. Shared value kinds, error categories, limits, and
lossless rules are coordinated across the three specs; they do not make CONF or INI
subsets or profiles of CFX.

Completeness of the current feature set is not an API stability promise. Native package
APIs and the experimental C ABI may change while the project remains alpha software.

## Normative starting points

- [CONF language specification](docs/conf-language-specification.md)
- [INI language specification](docs/ini-language-specification.md)
- [CFX language specification](docs/cfx-language-specification.md)
- [C ABI specification](docs/abi-specification.md) (experimental; header `abi/cfx.h`)
- [Specification fixtures](tests/fixtures/spec/)
- [Fuzz fixtures](tests/fixtures/fuzz/)
- [Development plan registry](dev/README.md)
- [Roadmap and fixed decisions](dev/archive/plans/000-roadmap-and-fixed-decisions.md)
- [Specification governance](dev/archive/plans/010-specification-governance-and-standards.md)

Specifications under `docs/` are authoritative. Implementations must not invent
undocumented normative behavior. Fixture outcomes under `tests/fixtures/spec/` are the
shared specification corpus.

## Native implementations

Four independent native implementations cover all three languages and the shared specification
corpus. None wraps another language's parser.

| Tree | Language | Public surface | Notes |
|---|---|---|---|
| `go/` | Go | `package cfx` | Semantic parse, lossless CST, marshal, decode, and CFX language features |
| `c/` | C17 | via experimental ABI only | Sole provider of `abi/cfx.h`; native CFX implementation |
| `cpp/` | C++20 | `cpp/include/cfx/*.hpp` | Idiomatic C++; does not call the C ABI |
| `rust/` | Rust 2021 | `rust/` crate (`cfx`) | Safe idiomatic API; does not call the C ABI |

### Native API notes

- **Go** (`go/`): import path is the module root package `cfx`. Mode selection, limits,
  semantic documents, lossless CST transforms, and canonical/lossless marshal live in this
  package. See `go/doc.go`.
- **C++** (`cpp/include/cfx/`): owning `document` / `syntax_document`; borrowing
  `value_view` / `syntax_node_view` with explicit owner lifetime. Public operations return
  `result<T>` rather than throwing across the library boundary.
- **Rust** (`rust/`): crate root re-exports parse, document, value, syntax, encode, and
  error types. No `unsafe` in the public API surface; no FFI to the C ABI.
- **C** (`c/`): no second public header. Callers and bindings use only `abi/cfx.h`,
  implemented by `c/src/cfx.c`.

Per-language builds and tests still work alone (for example `go test` under `go/`,
CMake under `c/` or `cpp/`, `cargo test --manifest-path rust/Cargo.toml`).

## ABI ownership

The experimental C-compatible ABI is defined only by:

- public header: [`abi/cfx.h`](abi/cfx.h)
- normative prose: [`docs/abi-specification.md`](docs/abi-specification.md)

**Ownership rules:**

1. The **C implementation** (`c/`) owns and provides the ABI. It is the only ABI backend.
2. C++, Rust, and Go native parsers **must not** call or depend on this ABI.
3. Future secondary language bindings (Plan 150) consume the ABI only; they must not
   reimplement grammar.
4. Opaque handles, fixed-width integers, explicit create/release pairs, and borrowed
   view lifetimes are part of the contract. There is **no** stable-ABI promise in `v0.x.x`.
5. ABI version is the compile-time constant `CFX_ABI_VERSION` in `abi/cfx.h`.

Handle ownership, release order, and borrowed-view lifetimes are documented in the ABI
specification under "Ownership and release order".

## Verification

One root command builds and runs all four native implementations against the shared fixture
corpus, then writes an aggregate report:

```bash
tools/verify.sh
```

Partial runs (explicit targets only; missing toolchains still fail for selected targets):

```bash
tools/verify.sh --target go
tools/verify.sh --target c --target cpp
```

Default report path: `build/verify/report.json`. CI runs the same orchestrator via
`.github/workflows/cross-language-verification.yml`.

## Language status

- **CONF v0.1.0** and **INI v0.1.0** are approved and **closed**. Later changes are
  corrections, clarifications, or security fixes only; accepted syntax or semantics require
  a new approved version.
- **CFX** includes anonymous array-of-tables sections (`[[path]]` / `---` entries) as a language
  feature. The shared fixture corpus and default verifier cover this feature across the native
  implementations. Its feature history is recorded in [Plan 170](dev/archive/plans/170-anonymous-array-of-tables.md)
  and the [Plan 140 feature register](dev/archive/plans/140-cfx-evolution.md).
- **Secondary ABI bindings** remain later work under
  [Plan 150](dev/plans/later/150-secondary-language-bindings.md).

## Repository layout

```text
docs/           language specs + ABI prose
abi/cfx.h       experimental C ABI header (C-owned)
go/ c/ cpp/ rust/
tests/fixtures/ shared specification and fuzz corpora
tools/verify.sh cross-language verification
dev/plans/      active plans only
dev/archive/    finished plans
```
