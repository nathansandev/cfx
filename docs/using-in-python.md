# Using CFX from Python

## Install with pip from GitHub

Use Python 3.9 or later in a virtual environment. Installing from GitHub
requires Git, a POSIX shell (`sh`), CMake 3.16 or later, and a C17 compiler.

```sh
python -m venv .venv
. .venv/bin/activate
python -m pip install "cfx @ git+https://github.com/nathansandev/cfx.git@v0.2.0#subdirectory=bindings/python"
```

In PowerShell, activate with `.\.venv\Scripts\Activate.ps1`. To skip compilation,
download a wheel for your platform from [GitHub Releases](https://github.com/nathansandev/cfx/releases)
and run `python -m pip install ./FILE.whl` with the downloaded filename.
Both installation methods include the native runtime required by the package.

```python
from cfx import Mode, parse_bytes

with parse_bytes(b"port = 8080", Mode.CFX) as config:
    print(config.lookup("port").integer)
```

## Type checking

The package includes `py.typed`, so type checkers can use its PEP 484
annotations without a separate stub package.

## Parse configuration from memory

`parse_bytes` parses a document and returns a `Config` that owns a private
instance. `Instance` manages an explicit native instance; close it after its
documents.

```python
from cfx import Instance, Limits, Mode, parse_bytes

with parse_bytes(b"port = 8080\n", Mode.CONF) as config:
    assert config.lookup("port").string == "8080"

with Instance() as instance:
    with instance.parse_bytes(b"[server]\nport = 8080\n", Mode.INI) as config:
        print(config.lookup(["server", "port"]).string)
```

Use `Mode.CONF`, `Mode.INI`, or `Mode.CFX` for in-memory parsing. `Mode.AUTO` is
valid only for file parsing. Lookup paths accept a `/`-separated string or a
sequence of decoded key components. Arrays use decimal indices.

## Read a configuration file

`parse_file` and `parse_syntax_file` accept `Mode.AUTO` (the default) and select
the grammar from the `.conf`, `.ini`, or `.cfx` extension without regard to
case. Give any supported path type accepted by `os.fspath`.

```python
from cfx import Mode, parse_file

with parse_file("settings.CFX") as config:
    print(config.mode.name)
```

An explicit mode overrides the extension. File I/O failures raise `CfxIoError`
with an unpositioned `io-failure` category and the source filename.

## Format selection

Byte parsers require a concrete mode and raise `CfxInvalidModeError` for
`Mode.AUTO`. File parsers accept `Mode.AUTO` or an explicit mode:

| Mode | Grammar |
| --- | --- |
| `Mode.CONF` | CONF |
| `Mode.INI` | INI |
| `Mode.CFX` | CFX |
| `Mode.AUTO` | File parsers only; inferred from the extension |

## Edit a value while preserving formatting

`parse_syntax_bytes` and `parse_syntax_file` return a `SyntaxDocument` that
retains source text and exposes all eleven edit operations. Pass
`expected_revision` to detect concurrent changes; omitting it uses the current
revision.

```python
from cfx import Mode, Value, parse_syntax_bytes

with parse_syntax_bytes(b'host = "example.com"\nport = 8080\n', Mode.CFX) as doc:
    doc.replace_scalar(["host"], Value.string("example.org"))
    doc.replace_scalar(["port"], Value.integer(9090))
    doc.insert_assignment(["debug"], Value.boolean(True))
    doc.create_section(["cache"])
    doc.insert_assignment(["cache", "size"], Value.integer(100))
    print(doc.render())
```

A successful edit that changes the source increments `revision` and invalidates
previously materialized `Value` snapshots. Access values again through `lookup`
or `root`. A stale `expected_revision` raises `CfxStaleRevisionError`.

## Limits and errors

`Limits` accepts the nine resource dimensions. Omitted dimensions keep the C ABI
defaults; an explicit `0` enforces a zero cap. Negative, non-integer, and
out-of-range values raise an unpositioned `resource-limit` error before parsing.

```python
from cfx import Limits, Mode, parse_bytes

with parse_bytes(b"port = 8080\n", Mode.CONF, Limits(input_bytes=64)) as config:
    print(config.encode())
```

Parse failures raise a `CfxError` subclass carrying `status`, `category`,
`message`, optional `position`, optional `first_position`, and optional
`filename`. The twenty shared categories plus `invalid-argument` and
`unsupported-version` are stable lowercase identifiers. Use `value_equal` for
kind-strict equality without assertion metadata and `document_equal` to compare
recursive CFX assertions as well.

`Value.integer` rejects `bool` and values outside the signed 64-bit range.
`Value.float` rejects non-finite numbers and preserves the exact IEEE-754
binary64 bits, so `-0.0` and `+0.0` remain distinct. `to_python()` is opt-in and
lossy for metadata and numeric kinds; it never coerces CONF or INI strings into
numbers or booleans.

## Public API surface

| Module | Exports |
| --- | --- |
| `cfx` | `Instance`, `Config`, `SyntaxDocument`, `parse_bytes`, `parse_file`, `parse_syntax_bytes`, `parse_syntax_file` |
| `cfx.types` | `Mode`, `ValueKind`, `Limits`, `Value`, `value_equal`, `document_equal` |
| `cfx.errors` | `Status`, `ErrorCategory`, `Position`, `CfxError`, focused subclasses such as `CfxParseError`, `CfxStaleRevisionError`, and `CfxLibraryLoadError` |

Every `Instance` serializes C ABI calls with a per-instance `threading.RLock`.
`Instance.close()` raises `CfxAbiMisuseError` while child documents are live and
keeps the instance valid. Documents also support context managers and release
their private instance when standalone.

See the [C ABI specification](c-abi-specification.md) for ownership and lifetime
rules, and [Using CFX from C](using-in-c.md) for the underlying API.
