# cfxq

`cfxq` queries CONF, INI, and CFX files. Its query language selects and transforms
configuration values. CONF and INI assignments contain strings.
CFX assignments can also contain numbers, Booleans, nulls, arrays, and tables.

## Install

Install the current release with the platform installer described in the
[project README](../README.md#install). Release bundles include `cfxq`, the C
and C++ libraries, public headers, and CMake package files.

## Quickstart

In POSIX shells, enclose the query in single quotes to pass it as one argument.
The following command reads a CFX config from standard input and selects its `port` value.

```sh
printf '%s\n' 'port = 8080' | cfxq --mode cfx '{port: .port}'
# stdout:
# port = 8080
```

The expression `{port: .port}` puts the value of `.port` under the output key
`port`. Queries must return objects or tables for configuration output. Use
`.` to return the entire input document.

## Invocation

```text
cfxq [OPTIONS] [QUERY] [PATH]
```

The default query is `.`. Omit the path or pass `-` to read from standard input.

| Option | Behavior |
| --- | --- |
| `-m`, `--mode MODE` | Choose `conf`, `ini`, or `cfx` explicitly. The default, `auto`, matches those filename extensions regardless of case and rejects unknown extensions. Standard input requires an explicit format. |
| `-o`, `--output FORMAT` | Write `conf`, `ini`, or `cfx`. The default, `auto`, uses the input format. |
| `-n`, `--null-input` | Evaluate once with `null` as input. Specify an explicit input format. |
| `-f`, `--from-file FILE` | Read the UTF-8 query from a file, subject to the `query-bytes` limit. The only positional argument is the optional input path. |
| `-e`, `--exit-status` | Return status 1 when the query produces no results or its final result is false or null. |
| `--version` | Print the CFX version embedded when `cfxq` was built. |
| `-h`, `--help` | Show command-line help. |

The version comes from the generated CFX version source, so it works when Go
VCS stamping is disabled with `-buildvcs=false`. For example, a clean build at
tag `v1.4.0` prints `cfxq 1.4.0`; a build three commits after that tag with local
changes prints `cfxq 1.4.0-dev.3+g1a2b3c4d5e6.dirty`.

## Resource limits

Use `--limit NAME=VALUE` to set a resource limit. Supply a positive decimal
count up to the maximum shown below. To set several limits, repeat the option
with a different name each time.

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

The query language supports identity (`.`), lookup by key or index, array
iteration, string, number, Boolean, and null literals, array and object
constructors, pipes, comma-separated results, comparisons, and addition. Its
built-in functions include `keys`, `length`, `type`, `tostring`, `tonumber`, `sort`,
`unique`, `reverse`, `add`, `empty`, `map`, `select`, `has`, and
`sort_by`.

Path forms include `.`, `.name`, `.name.child`, `.["quoted key"]`,
`.items[index]`, and `.items[]`. Object constructors use
`{name, value: expression}`. Arrays use `[expression, expression]`.
Parentheses group expressions. Functions with arguments use forms such as
`select(expression)`, `map(expression)`, `has(expression)`, and
`sort_by(expression)`. Zero-argument built-ins are written without
parentheses.

The language does not provide variables, assignment, update operators,
conditionals, or arbitrary functions.

## Output and exit status

`cfxq` writes canonical CONF, INI, or CFX. It omits comments and uses standard
whitespace, ordering, quoting, and number formatting. It leaves input files
untouched.

Each result is encoded separately as a configuration document. For CONF or INI
output, shape the result as string assignments with at most one level of
sections. Use `tostring` to convert a typed scalar to a string when needed.

| Exit status | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Input, query, evaluation, conversion, or output failure, or an unmet `--exit-status` condition |
| `2` | Command-line usage error |

When the parser provides a source location, `cfxq` reports it as
`cfxq: line:column: message` for standard input. Lines and Unicode scalar
columns start at one.

Diagnostics go to standard error. `cfxq` evaluates the query and encodes every
result before writing to standard output.

## Examples

The Go tests check the output of these commands.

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
printf '%s\n' 'message = "ready"' | cfxq --mode cfx '{message: .message}'
# stdout:
# message = "ready"
```

This example reads a file and selects the input format from its extension.

```sh
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT
printf '%s\n' 'port = 8080' >"$tmpdir/app.cfx"
cfxq --mode auto '{port: .port}' "$tmpdir/app.cfx"
# stdout:
# port = 8080
```

## Build and test

Run these commands from the repository root. They use the root Go module and
the CFX Go library in the same checkout.

```sh
mkdir -p build
sh tools/generate-version.sh go
CGO_ENABLED=0 go build -buildvcs=false -tags cfx_version_generated \
  -o build/cfxq ./cfxq
build/cfxq --version
go test ./cfxq/...
```

`cfxq` builds with the copy of the CFX Go library in `go/`. Release builds use
the same tag for the Go library and the C and C++ libraries.

## Source layout

`main.go` handles command-line options. `query/` implements the query parser,
evaluator, and value model. `config/` adapts the CFX Go library for document
parsing, mode selection, value conversion, and canonical output encoding.
