# cfxq

`cfxq` queries CONF, INI, and CFX configuration documents with a bounded
query language. CONF and INI values are strings. CFX also supports typed
numbers, booleans, nulls, arrays, and tables.

## Install

Install the current release with the platform installer described in the
[project README](../README.md#install). Release bundles include `cfxq`, the C
and C++ libraries, public headers, and CMake package files.

## Build and test

Run these commands from the repository root. They use the root Go module and
the CFX Go library in the same checkout.

```sh
mkdir -p build
go build -o build/cfxq ./cfxq
go test ./cfxq/...
```

The CFX Go library source is in `go/`. cfxq builds against that source at the
checked-out revision. Release builds use the Go library from the same release
tag as the native libraries.

## Source layout

`main.go` handles command-line options. `query/` implements the query parser,
evaluator, and value model. `config/` adapts the CFX Go library for document
parsing, mode selection, value conversion, and canonical output encoding.

## Invocation

```text
cfxq [OPTIONS] [QUERY] [PATH]
```

The query defaults to `.`. The path defaults to standard input. Standard input,
including path `-`, requires an explicit `--mode conf`, `--mode ini`, or
`--mode cfx`. Auto mode selects by filename extension only: `.conf`, `.ini`,
or `.cfx`, case-insensitively. Unknown extensions fail. An explicit mode
overrides the extension. Output defaults to the resolved input mode.

Use `--null-input` to evaluate once with `null` as input. It requires an
explicit mode. Use `--from-file FILE` to read a bounded UTF-8 query program.
This option cannot be combined with a query argument. When using it, the
optional positional argument is the input path.

Use `--limit NAME=VALUE` to set resource limits. Limits take positive decimal
byte or element counts, may be repeated for distinct names, and cannot exceed
the hard ceilings.

| Limit | Default | Maximum |
| --- | ---: | ---: |
| `input-bytes` | 16,777,216 | 67,108,864 |
| `query-bytes` | 1,048,576 | 4,194,304 |
| `ast-nodes` | 100,000 | 400,000 |
| `call-depth` | 128 | 256 |
| `path-steps` | 256 | 1,024 |
| `results` | 100,000 | 400,000 |
| `visited-elements` | 1,000,000 | 4,000,000 |
| `string-bytes` | 16,777,216 | 67,108,864 |
| `output-bytes` | 67,108,864 | 268,435,456 |

## Query language

The v1 language supports identity and key/index paths, array iteration,
string, number, boolean, and null literals, array and object constructors,
pipes, comma-separated result streams, comparisons, addition, and these
built-ins: `keys`, `length`, `type`, `tostring`, `tonumber`, `sort`,
`unique`, `reverse`, `add`, `empty`, `map`, `select`, `has`, and
`sort_by`.

Path forms include `.`, `.name`, `.name.child`, ".[\"quoted key\"]`,
`.items[index]`, and `.items[]`. Object constructors use
`{name, value: expression}`. Arrays use `[expression, expression]`.
Parentheses group expressions. Functions with arguments use forms such as
`select(expression)`, `map(expression)`, `has(expression)`, and
`sort_by(expression)`. Zero-argument built-ins are written without
parentheses.

The language does not provide variables, assignment, update operators,
conditionals, or arbitrary functions.

## Output and exit status

Output is canonical CONF, INI, or CFX. It can normalize comments, whitespace,
ordering, quote style, and numeric spelling. It is semantic output rather than
a lossless rewrite. cfxq never modifies input files.

Each result is encoded separately. The selected format must represent every
result. CONF and INI cannot represent typed CFX-only values unless the query
converts them to strings with `tostring`. Results must be objects or tables.

Exit status is 0 on success, 1 for input, query, evaluation, conversion, output,
or `--exit-status` failure, and 2 for command-line usage errors. Diagnostics go
to standard error. Query and conversion errors leave standard output empty
because results are buffered before writing.

## Examples

The command and expected output pairs below are checked by the Go tests.

```sh
printf '%s\n' 'enabled = true' | cfxq --mode cfx '{enabled: .enabled}'
# stdout:
# enabled = true
```

```sh
printf '%s\n' 'host = localhost' | cfxq --mode ini '.'
# stdout:
# host = localhost
```

```sh
printf '%s\n' 'host = localhost' | cfxq --mode conf --output ini '.'
# stdout:
# host = localhost
```

```sh
printf '%s\n' 'port = 8080' | cfxq --mode cfx '{port: .port}'
# stdout:
# port = 8080
```

```sh
printf '%s\n' 'message = "ready"' | cfxq --mode cfx '{message: .message}'
# stdout:
# message = "ready"
```

For files, auto mode uses the extension:

```sh
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT
printf '%s\n' 'port = 8080' >"$tmpdir/app.cfx"
cfxq --mode auto '{port: .port}' "$tmpdir/app.cfx"
# stdout:
# port = 8080
```
