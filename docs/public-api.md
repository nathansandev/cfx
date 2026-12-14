# CFX public API reference

Use this reference to find the library entry points for parsing, inspecting,
encoding, and editing CFX, CONF, and INI files. For setup and runnable examples,
see the language guides linked in each section.

| Language | Parse values in memory | Parse editable source in memory |
Canonical output | | --- | --- | --- | --- | | [C](#c) | `cfx_parse_bytes` |
`cfx_parse_syntax_bytes` | `cfx_config_encode` | | [C++](#c-1) | `parse_text` |
`parse_syntax_text` | `encode` | | [Go](#go) | `ParseBytes` | `ParseSyntaxBytes`
| `Encode` | | [Rust](#rust) | `parse_bytes` | `parse_syntax_bytes` | `encode` |
| [Python](#python) | `parse_bytes` | `parse_syntax_bytes` | `encode` | |
[JavaScript and TypeScript](#javascript-and-typescript) | `parseBytes` |
`parseSyntaxBytes` | `encode` |

A **config** contains parsed values. A **syntax document** retains the source so
edits can preserve comments and formatting. A **table** is a collection of
key-value pairs. A **section** is a named block in the source.

The C++, Go, and Rust packages are independent native implementations. The C
library is also the sole provider of the experimental C ABI; the Python and
JavaScript/TypeScript packages are bindings over that ABI and do not contain
their own parsers.

## C

Include `cfx.h`. ABI 0.2 uses separate opaque handles for parsed values and
editable source. Check each operation's status before using its outputs, and
release owned handles with the corresponding release or destroy function.
[Using CFX from C](using-in-c.md) ·
[C ABI specification](c-abi-specification.md) · [Public header](../abi/cfx.h)

| Area | Functions | | --- | --- | | Version and instance | `cfx_abi_version`,
`cfx_version_string`, `cfx_instance_create`, `cfx_instance_release` | | Parse
options | `cfx_parse_options_create`, `cfx_parse_options_set_limit`,
`cfx_parse_options_release` | | Parsing | `cfx_parse_bytes` and `cfx_parse_file`
return `cfx_config_t` handles. `cfx_parse_syntax_bytes` and
`cfx_parse_syntax_file` return `cfx_syntax_document_t` handles. | | Config and
syntax handles | Both handle types provide `mode`, `root`, `lookup`, and
`release` functions with prefixes that identify the handle type.
`cfx_syntax_document_revision` returns the revision required for edits. | |
Paths and traversal | `cfx_path_create`, `cfx_path_release`,
`cfx_value_array_length`, `cfx_value_array_at`, `cfx_value_table_lookup`,
`cfx_table_iterator_create`, `cfx_iterator_next`, `cfx_iterator_destroy` | |
Value inspection | `cfx_value_kind`, `cfx_value_get_string`,
`cfx_value_get_integer`, `cfx_value_get_float_bits`, `cfx_value_get_boolean`,
`cfx_value_is_null`, `cfx_value_get_assertion` | | Value builders |
`cfx_value_builder_create`, `cfx_value_builder_set_string`,
`cfx_value_builder_set_integer`, `cfx_value_builder_set_float_bits`,
`cfx_value_builder_set_boolean`, `cfx_value_builder_array_append`,
`cfx_value_builder_table_set`, `cfx_value_builder_release` | | Assignment and
section edits | `cfx_syntax_document_replace_scalar`,
`cfx_syntax_document_insert_assignment`,
`cfx_syntax_document_remove_assignment`, `cfx_syntax_document_create_section`,
`cfx_syntax_document_remove_section` | | Array and assertion edits |
`cfx_syntax_document_append_array_element`,
`cfx_syntax_document_remove_array_element`,
`cfx_syntax_document_append_array_table_entry`,
`cfx_syntax_document_remove_array_table_entry`,
`cfx_syntax_document_set_assertion`, `cfx_syntax_document_remove_assertion` | |
Canonical output | `cfx_config_encode`, `cfx_config_encode_to_buffer`,
`cfx_syntax_document_encode`, `cfx_syntax_document_encode_to_buffer` | |
Source-preserving output and buffers | `cfx_syntax_document_render`,
`cfx_syntax_document_render_to_buffer`, `cfx_buffer_data`, `cfx_buffer_copy`,
`cfx_buffer_release` | | Diagnostics | `cfx_error_code`, `cfx_error_message`,
`cfx_error_copy_message`, `cfx_error_position`,
`cfx_error_first_declaration_position`, `cfx_error_release` |

Reacquire borrowed values and iterators after an edit that changes the source.

## C++

Include `<cfx/cfx.hpp>` and use the `cfx` namespace. Parsing, encoding, and
source edits return `result<T>` or `result<void>`. Check the result before
calling `value()` or `error_value()`. [Using CFX from C++](using-in-cpp.md) ·
[Public headers](../cpp/include/cfx/) ·
[Configuration header](../cpp/include/cfx/config.hpp)

| Area | Types and operations | | --- | --- | | Parsing | `parse_text` reads
text in memory and `parse_file` takes a file path. Both return `result<config>`.
Use `parse_syntax_text` or `parse_syntax_file` to retain source for editing. | |
Semantic configuration | `config` provides `root`, `mutable_root`, `root_view`,
`lookup`, `assertion`, `assertions`, `set_assertion`, `is_open_table`,
`mark_open_table`, and `equal`. Use the free function `config_equal` to compare
two configurations. | | Owned values | `value` provides scalar constructors,
`array` and `table` factories, `kind`, scalar getters, `array_elements`,
`table_entries`, and mutable container accessors. Related types are
`value_kind`, `null_value`, `array_value`, and `table_value`. Use `operator==`
or `value_equal` for comparison. | | Borrowed values | `value_view` provides
`valid`, `kind`, scalar getters, `size`, `at`, `as_int64`, `as_uint64`,
`as_double`, and `as_float`. Keep the owning configuration or value alive while
using the view. | | Syntax inspection | `syntax_document` provides `language`,
`source`, `values`, `copy_values`, `root`, and `lookup`. A `syntax_node_view`
provides `valid`, `removed`, `kind`, `start`, `end`, `path`, `key`, `text`, and
`value`. | | Syntax edits | `syntax_document` provides `replace_scalar`,
`insert_assignment`, `remove_assignment`, `create_section`, `remove_section`,
`append_array_element`, `remove_array_element`, `append_array_table_entry`,
`remove_array_table_entry`, `set_assertion`, and `remove_assertion`. | | Output
| `encode` returns serialized text, `encode_file` writes it to a file, and
`syntax_document::render` returns the source text with the edits applied. | |
Options and diagnostics | `options`, `mode`, `mode_name`, `mode_from_extension`,
`default_max_*` constants, `error`, `error_category`, `error_category_name`,
`position`, `result<T>`, `failure`, and `failure_void`. Use `value_kind_name`
for value kind names and `version_string` for the library version. |

## Go

Import `github.com/nathansandev/cfx/go` as package `cfx`. Use `ParseBytes` or
`ParseReader` to inspect values, `Unmarshal` to decode into Go data, or
`ParseSyntaxBytes` to retain source for editing. Run `go doc -all ./go` from the
repository root for signatures, exported fields, and constants.
[Using CFX from Go](using-in-go.md) · [Package source](../go/)

| Area | Types and operations | | --- | --- | | Parsing | `ParseBytes`,
`ParseReader`, `ParseFile`, `ParseSyntaxBytes`, `ParseSyntaxReader`,
`ParseSyntaxFile` | | Go data mapping | `Unmarshal`, `UnmarshalFile`,
`DecodeValue`, `New`, `Decoder.Decode`, `Marshal`, `MarshalFile` | | Semantic
documents and values | `Config`, `Config.Assertion`, `Config.Equal`,
`ConfigEqual`, `ValueEqual`, `SplitPath`. Value types include `Value`,
`ValueKind`, `Table`, `TableValue`, `Array`, `String`, `Int`, `Float`, `Bool`,
and `Null`. `Table` provides `Path`, `GetArray`, `GetBool`, `GetFloat`,
`GetInt`, `GetString`, and `GetTable`. | | Canonical output | `Encode`
serializes a parsed `Config`. | | Syntax documents | `SyntaxDocument` provides
`Filename`, `Mode`, `Source`, `Tokens`, `Root`, `Node`, `Nodes`, `Lookup`,
`LookupPath`, `Value`, `Values`, `Render`, `RenderTo`, and `String`. | | Nodes
and tokens | `SyntaxNode` provides `AssertionName`, `Children`, `IsRemoved`,
`IsValue`, `Parent`, `Range`, `Text`, and `Value`. Related types are
`SyntaxNodeID`, `SyntaxNodeKind`, `SyntaxToken`, and `SyntaxTokenKind`. | |
Assignment and section edits | `SyntaxDocument.ReplaceScalar`,
`InsertAssignment`, `RemoveAssignment`, `CreateSection`, and `RemoveSection` | |
Array and assertion edits | `SyntaxDocument.AppendArrayElement`,
`RemoveArrayElement`, `AppendArrayTableEntry`, `RemoveArrayTableEntry`,
`SetAssertion`, and `RemoveAssertion` | | Options, diagnostics, and version |
`Options`, `Mode`, `Error`, `ErrorCategory`, `Position`, `NewPositionError`,
`NewPositionErrorf`, `PositionError`, `PositionErrorf`, and `Version` |

Each SyntaxDocument edit has a companion method ending in `Path` that accepts
path components as a `[]string`. For example, `ReplaceScalarPath` accepts the
components of an assignment path directly.

## Rust

Use the `cfx` crate. `Config` exposes semantic values, while `SyntaxDocument`
adds syntax nodes and tokens for source inspection and editing. `OwnedValue`
stores a value and `Value<'doc>` borrows one.
[Using CFX from Rust](using-in-rust.md) ·
[Rust crate API definitions](../rust/src/lib.rs)

| Area | Types and operations | | --- | --- | | Parsing | `parse_bytes`,
`parse_file`, `parse_with_options`, `parse_with_filename`, `parse_cfx`,
`parse_conf`, `parse_ini`, `parse_syntax_bytes`, `parse_syntax_with_filename`,
`parse_syntax_file` | | Lexing | `lex`, `lex_with_filename`, `Lexer`, `Token`,
and `TokenKind` | | Semantic documents | `Config` provides `new`, `empty`,
`with_mode`, `with_metadata`, `root`, `root_table`, `into_root`, `lookup`,
`lookup_path`, `get`, `get_path`, `root_typed`, `lookup_typed`,
`lookup_path_typed`, `assertion`, `assertions`, `set_assertion`, and
`semantic_equal`. Semantic parsing retains values. To render the original source
or edit it by path, start with a syntax parse.
[Config API](../rust/src/config.rs) | | Values and conversions | `OwnedValue`,
`Value`, `ValueKind`, `Table`, `ArrayView`, `ArrayIter`, `TableView`,
`TableIter`, `owned_value_equal`, `ValueAccess`, `FromValue`, `TryFromValue`,
`ConversionResult`, `ConversionError`, `ConversionErrorKind`, and their
`Value*Error*` aliases. [Value API](../rust/src/value.rs) | | Syntax inspection
| `SyntaxDocument` provides `new`, `with_filename`, `with_options`,
`from_config`, `source`, `source_text`, `filename`, `mode`, `revision`,
`config`, `values`, `copy_values`, `tokens`, `root`, `node`, `token_node`,
`lookup`, and `lookup_path`. `SyntaxNode`, `NodeId`, and `NodeKind` describe
syntax nodes. [Syntax API](../rust/src/syntax.rs) | | Syntax edits |
`SyntaxDocument` provides `replace_scalar`, `insert_assignment`,
`remove_assignment`, `create_section`, `remove_section`, `append_array_element`,
`remove_array_element`, `append_array_table_entry`, `remove_array_table_entry`,
`set_assertion`, and `remove_assertion`. Each has a companion method ending in
`_path` for separate path components. | | Output and text helpers | `encode`,
`encode_with_options`, `encode_bytes`, `write_bytes`, `has_bom`, `position_at`,
`validate_utf8`, `validate_line_endings`, and `encode::UTF8_BOM`.
`SyntaxDocument::render` emits retained source, and `SyntaxDocument::encode`
emits canonical output. | | Options and limits | `Options`, `Mode`, `ModeAuto`,
`ModeCfx`, `ModeConf`, `ModeIni`, `resolve_memory_mode`, `resolve_file_mode`,
`Limits`, `NormalizedLimits`, `LimitDimension`, `LimitTracker`, the
`DEFAULT_MAX_*` constants, and `MAX_SAFE_RECURSION_DEPTH` | | Diagnostics and
version | `Error`, `ErrorKind`, `ErrorCategory`, `Position`, `Result`, and
`VERSION` |

## Python

Import the `cfx` package from `bindings/python/src`. It uses the standard
library `ctypes` module over shared `libcfx`, requires Python 3.9 or later, and
ships `py.typed`. [Using CFX from Python](using-in-python.md) ·
[C ABI specification](c-abi-specification.md)

| Area | Types and operations | | --- | --- | | Parsing | `parse_bytes`,
`parse_file`, `parse_syntax_bytes`, `parse_syntax_file`, `Instance.parse_bytes`,
`Instance.parse_file`, `Instance.parse_syntax_bytes`,
`Instance.parse_syntax_file` | | Documents | `Config` provides `mode`, `root`,
`lookup`, `encode`, `close`, and context managers. `SyntaxDocument` adds
`revision`, `render`, and all eleven edit methods. | | Values | `Mode`,
`ValueKind`, `Limits`, `Value`, `Value.string`, `Value.integer`, `Value.float`,
`Value.boolean`, `Value.null`, `Value.array`, `Value.table`, `value_equal`,
`document_equal` | | Diagnostics | `Status`, `ErrorCategory`, `Position`,
`CfxError`, `CfxParseError`, `CfxResourceLimitError`, `CfxStaleRevisionError`,
`CfxAbiMisuseError`, `CfxLibraryLoadError` |

## JavaScript and TypeScript

Import the `cfx` package from `bindings/javascript`. It targets Node.js 20 or
later and provides dual ESM and CommonJS runtime exports over a pure-C Node-API
v8 addon, with strict TypeScript declarations.
[Using CFX from JavaScript and TypeScript](using-in-javascript.md) ·
[C ABI specification](c-abi-specification.md)

| Area | Types and operations | | --- | --- | | Parsing | `parseBytes`,
`parseFile`, `parseSyntaxBytes`, `parseSyntaxFile`, `Instance.parseBytes`,
`Instance.parseFile`, `Instance.parseSyntaxBytes`, `Instance.parseSyntaxFile` |
| Documents | `Config` provides `mode`, `root`, `lookup`, `encode`, `close`, and
`[Symbol.dispose]`. `SyntaxDocument` adds `revision`, `render`, and all eleven
edit methods. | | Values | `Mode`, `ValueKind`, `Value.string`, `Value.integer`,
`Value.float`, `Value.fromFloatBits`, `Value.boolean`, `Value.null`,
`Value.array`, `Value.table`, `valueEqual`, `documentEqual`, and the `CfxValue`
discriminated union | | Diagnostics | `Status`, `ErrorCategory`, `CfxError`,
`CfxParseError`, `CfxResourceLimitError`, `CfxStaleRevisionError`,
`CfxAbiMisuseError`, `CfxAddonLoadError` |
