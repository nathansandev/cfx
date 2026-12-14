# CFX C ABI

`abi/cfx.h` is the public C17 header for the CFX ABI. It exposes opaque handles
and fixed-width integer types. The public signatures omit structure layouts and
C `enum` types. Exceptions must never cross the ABI boundary. A byte view
consists of a pointer and a length. Input and output byte views may lack a
terminating NUL. The header-only `cfx_version_string()` returns a NUL-terminated
compile-time string.

## Where the ABI is defined

The public C ABI is declared in `abi/cfx.h`, which includes `abi/cfx_version.h`
for the compile-time release version. This specification defines the ABI's
behavior. The C library in `c/` is its sole implementation.

The native C++, Rust, and Go parsers must neither call nor link against the C
ABI. For other languages, we recommend using the C ABI.

The C implementation manages allocations through its instance allocators and
exposes release functions for owned handles. Update the header,
`CFX_ABI_VERSION`, the C implementation, bindings, and tests together when a
change breaks binary compatibility.

Language guides for ABI consumers: [Using CFX from Python](using-in-python.md)
and [Using CFX from JavaScript and TypeScript](using-in-javascript.md).

The current ABI version is 0.2. `CFX_ABI_VERSION` encodes the major version in
the high 16 bits and the minor version in the low 16 bits of a `uint32_t`.
`cfx_abi_version()` returns this token. The `requested_version` argument to
`cfx_instance_create` must match it exactly.

The CFX project derives its release version from Git tags using SemVer. CMake
consumers receive the generated version header through the
`CFX_USE_GENERATED_VERSION` target compile definition. The header-only
`cfx_version_string()` returns `CFX_VERSION_STRING` from the version header. The
CONF and INI specifications define closed syntax and semantics and use the CFX
Git tag as their release label.

______________________________________________________________________

## Status and errors

All ABI functions return `cfx_status_t` except the two version accessors.
`cfx_abi_version()` returns `uint32_t`, and `cfx_version_string()` returns
`const char *`.

| Status | Meaning | | --- | --- | | `CFX_STATUS_OK` | The operation succeeded.
| | `CFX_STATUS_INVALID_ARGUMENT` | A required output pointer is null, or an
argument such as a byte view, value kind, path, index, or limit identifier is
invalid. | | `CFX_STATUS_OUT_OF_MEMORY` | Memory allocation failed. | |
`CFX_STATUS_INVALID_MODE` | The parse mode is unsupported or automatic detection
could not identify the file format. | | `CFX_STATUS_PARSE_ERROR` | Parsing
failed. An error code can identify the specific failure. | |
`CFX_STATUS_ABI_MISUSE` | Examples include null or stale handles, handles from
another instance where disallowed, and attempts to release an instance with live
children. | | `CFX_STATUS_UNSUPPORTED_ABI_VERSION` |
`requested_version != CFX_ABI_VERSION` | |
`CFX_STATUS_UNSUPPORTED_REPRESENTATION` | The requested value or operation
cannot be represented in the selected format. | | `CFX_STATUS_RESOURCE_LIMIT` |
The operation exceeded a configured limit. | | `CFX_STATUS_IO_FAILURE` | A file
could not be opened, read, or closed, or the write callback returned a failure.
| | `CFX_STATUS_BUFFER_TOO_SMALL` | The destination capacity was too small for
the copy. | | `CFX_STATUS_STALE_REVISION` | The edit supplied an
`expected_revision` that differs from the current revision. | |
`CFX_STATUS_ITERATOR_INVALIDATED` | The iterator predates an edit that changed
the document revision. | | `CFX_STATUS_END` | The iterator reached the end
successfully. |

Use the returned status to determine whether the call succeeded. When an error
handle is available, use its `cfx_error_code_t` value (`CFX_ERROR_*`) for
structured handling. Compare named codes directly. Error messages are for
diagnostics.

Pass `NULL` for `out_error` to skip the error handle. With a non-null
`out_error` pointer, a failure may return an owned `cfx_error_t`. Initialize the
output variable to `NULL` before the call and release any returned handle
exactly once with `cfx_error_release`. Some failures report only a status,
including missing required output pointers and scalar getter calls with the
wrong value kind. If the library cannot allocate a requested error handle, some
calls return `CFX_STATUS_OUT_OF_MEMORY` in place of the original failure status.

Use `cfx_error_code` to read the error code, `cfx_error_message` to borrow the
diagnostic message, or `cfx_error_copy_message` to copy it.

`cfx_error_position` reports a zero-based byte offset, a one-based line number,
and a one-based column counted in Unicode scalar values. All three fields are
present together when `present != 0`. Duplicate declaration or conflict errors
may also report where the first declaration occurred through
`cfx_error_first_declaration_position`.

### Failure and outputs

When the output pointer is non-null, the following functions set the handle
output to `NULL` before further validation and leave it null on failure.

- `cfx_instance_create`, `cfx_parse_options_create`, `cfx_parse_bytes`,
  `cfx_parse_file`, `cfx_parse_syntax_bytes`, `cfx_parse_syntax_file`, and
  `cfx_path_create`
- `cfx_config_lookup`, `cfx_syntax_document_lookup`, `cfx_value_table_lookup`,
  and `cfx_value_array_at`
- `cfx_table_iterator_create`, `cfx_value_builder_create`, and all
  `encode_to_buffer` and `render_to_buffer` functions

Both root accessors leave their outputs unchanged on failure. Scalar accessors
leave their outputs unchanged when the handle is null or stale. See
[Iterators](#iterators) and [Serialization](#serialization) for those
operations' output rules.

______________________________________________________________________

## Instances and allocators

```c
cfx_instance_create(requested_version, allocate, deallocate, user_data,
                    &instance, &error);
cfx_instance_release(instance);
```

`cfx_instance_create` checks its arguments in this order.

1. A null `out_instance` returns `CFX_STATUS_INVALID_ARGUMENT`.
1. Providing only one allocator callback returns `CFX_STATUS_INVALID_ARGUMENT`
   without an error handle.
1. A version mismatch returns `CFX_STATUS_UNSUPPORTED_ABI_VERSION` and may
   produce an error handle with code `CFX_ERROR_UNSUPPORTED_VERSION`.
1. If both callbacks are null, the instance uses `malloc` and `free`. If both
   are supplied, it uses the caller's allocator.

Release all live child handles before calling `cfx_instance_release`. If any
remain, the call returns `CFX_STATUS_ABI_MISUSE` and the instance remains
usable. When an operation takes multiple handles, use handles from the same
instance.

Keep the allocator callbacks and `user_data` valid through instance release. On
a version mismatch, instance creation may allocate an error with the supplied
allocator even though it creates no instance. Keep the callbacks and `user_data`
valid until the error is released with `cfx_error_release`.

______________________________________________________________________

## Modes and parse options

Pass `CFX_MODE_CONF`, `CFX_MODE_INI`, or `CFX_MODE_CFX` to select a grammar
explicitly. Both file parsers accept `CFX_MODE_AUTO` to select the grammar from
the filename. Both byte parsers require an explicit mode and return
`CFX_STATUS_INVALID_MODE` for `CFX_MODE_AUTO`.

`cfx_parse_bytes` and `cfx_parse_file` return an immutable `cfx_config_t` with
parsed values. `cfx_parse_syntax_bytes` and `cfx_parse_syntax_file` return a
`cfx_syntax_document_t` that retains the source for editing and rendering.

```c
cfx_parse_options_create(instance, &options, &error);
cfx_parse_options_set_limit(options, dimension, limit, &error);
cfx_parse_options_release(options);
```

Pass `NULL` for `options` to use the defaults below. New options handles start
with the same defaults. Set a limit to `0` to enforce a zero cap. An unknown
limit identifier returns `CFX_STATUS_INVALID_ARGUMENT`.

| Dimension | Default constant | Default | | --- | --- | --- | |
`CFX_LIMIT_INPUT_BYTES` | `CFX_DEFAULT_LIMIT_INPUT_BYTES` | 16 MiB | |
`CFX_LIMIT_NESTING_DEPTH` | `CFX_DEFAULT_LIMIT_NESTING_DEPTH` | 256 | |
`CFX_LIMIT_TOTAL_VALUES` | `CFX_DEFAULT_LIMIT_TOTAL_VALUES` | 1,000,000 | |
`CFX_LIMIT_TABLE_ENTRIES` | `CFX_DEFAULT_LIMIT_TABLE_ENTRIES` | 1,000,000 | |
`CFX_LIMIT_ARRAY_ELEMENTS` | `CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS` | 1,000,000 | |
`CFX_LIMIT_STRING_BYTES` | `CFX_DEFAULT_LIMIT_STRING_BYTES` | 16 MiB | |
`CFX_LIMIT_KEY_BYTES` | `CFX_DEFAULT_LIMIT_KEY_BYTES` | 1 MiB | |
`CFX_LIMIT_RETAINED_COMMENT_BYTES` | `CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES`
| 16 MiB | | `CFX_LIMIT_OUTPUT_BYTES` | `CFX_DEFAULT_LIMIT_OUTPUT_BYTES` | 16
MiB |

A limit violation is reported as `CFX_STATUS_RESOURCE_LIMIT`, with
`CFX_ERROR_RESOURCE_LIMIT` when an error handle describes the violation.

### `cfx_parse_bytes`

```c
cfx_parse_bytes(instance, mode, data, size, options, &document, &error);
```

The parser reads exactly `size` bytes starting at `data`. Pass `NULL` for `data`
only when `size` is zero.

After checking the document output pointer, the parser validates the instance,
input byte view, mode, and options in that order. It checks the input byte limit
before checking UTF-8, so oversized input is rejected even if it also contains
invalid UTF-8. Invalid UTF-8 returns `CFX_STATUS_PARSE_ERROR`. If an error
handle is available, its code is `CFX_ERROR_INVALID_UTF8` and its position
identifies the first invalid byte.

The parser accepts a single UTF-8 BOM at the start of the input. CONF and INI
have string and table values. CFX also supports integers, finite floats,
booleans, null values, and arrays. The ABI represents floats as finite IEEE-754
binary64 bit patterns carried in `uint64_t`.

### `cfx_parse_file`

```c
cfx_parse_file(instance, CFX_MODE_AUTO, filename, options, &document, &error);
```

Pass a nonempty, NUL-terminated path in the platform's native narrow filename
encoding. In automatic mode, the final extension selects CONF, INI, or CFX using
ASCII case-insensitive matching. A missing or unrecognized extension returns
`CFX_STATUS_INVALID_MODE` and may produce `CFX_ERROR_INVALID_MODE`. An explicit
mode takes precedence over the extension.

The function reads the file in binary mode, up to one byte past the configured
input limit, then uses the same parser and options as `cfx_parse_bytes`. Parse
and resource-limit errors refer to positions in the original file. A failure to
open, read, or close the file returns `CFX_STATUS_IO_FAILURE` and may produce an
unpositioned `CFX_ERROR_IO_FAILURE`. The library closes the file before
returning.

______________________________________________________________________

## Ownership and release order

Release owned objects through their documented ABI release functions, including
when using a custom allocator.

| Object | Obtain through | Release with | Lifetime notes | | --- | --- | --- |
--- | | Instance | `cfx_instance_create` | `cfx_instance_release` | Release
after all live child handles. | | Parse options | `cfx_parse_options_create` |
`cfx_parse_options_release` | Keep alive until the parse call returns. | | Path
| `cfx_path_create` | `cfx_path_release` | Use with documents from the same
instance. | | Config | `cfx_parse_bytes`, `cfx_parse_file` |
`cfx_config_release` | Release invalidates borrowed values and iterators. | |
Syntax document | `cfx_parse_syntax_bytes`, `cfx_parse_syntax_file` |
`cfx_syntax_document_release` | Release invalidates borrowed values and
iterators. | | Value | Root, lookup, array, and iterator functions | Borrowed |
Valid until document release or a revision-changing edit. | | Iterator |
`cfx_table_iterator_create` | `cfx_iterator_destroy` | Destroy before releasing
the document, even after reaching the end. | | Builder |
`cfx_value_builder_create` | `cfx_value_builder_release` | Owns copies of its
inputs. | | Buffer | Encode or render to buffer | `cfx_buffer_release` | Owns a
serialized snapshot. | | Error | `out_error` on failure | `cfx_error_release` |
A version-mismatch error can exist without an instance. |

Borrowed values and byte views do not keep their owner alive. Copy strings,
assertion names, and iterator keys before releasing the document or making an
edit that changes its revision. A revision-changing edit leaves the document
handle valid. Obtain fresh values and iterators after the edit and destroy old
iterators before releasing the document. Value accessors return
`CFX_STATUS_ABI_MISUSE` for invalidated values while the instance remains live.

A view from `cfx_buffer_data` is valid until buffer release. A view from
`cfx_error_message` is valid until error release. Use a borrowed pointer only
within its documented lifetime.

Some released handles can still be diagnosed while the instance remains live.
Callers must discard released handles and must not reuse them.

______________________________________________________________________

## Nullability

- Pass `NULL` for `out_error` when only the status is required. All other output
  pointers are required.
- For parse input, strings, keys, assertion names, and individual path
  components, a null byte pointer requires a length of zero.
- The component and size arrays passed to `cfx_path_create` may be null only
  when the component count is zero.
- `cfx_error_copy_message` accepts a null destination with zero capacity to
  report the required message size.
- Streaming encode and render functions require a callback. A zero-length chunk
  may have a null data pointer.

A null required output pointer or an invalid input byte view returns
`CFX_STATUS_INVALID_ARGUMENT`. A null or stale handle generally returns
`CFX_STATUS_ABI_MISUSE`. For optional parse options and copy destinations, see
[Modes and parse options](#modes-and-parse-options) and
[Serialization](#serialization).

______________________________________________________________________

## Semantic access

`cfx_config_root` and `cfx_syntax_document_root` return the root table.
`cfx_config_mode` and `cfx_syntax_document_mode` report the selected grammar.
Use `cfx_syntax_document_revision` to get the revision for an edit.

Use `cfx_value_kind` to choose the appropriate scalar accessor.
`cfx_value_get_string`, `cfx_value_get_integer`, `cfx_value_get_float_bits`, and
`cfx_value_get_boolean` return `CFX_STATUS_INVALID_ARGUMENT` for the wrong value
kind. `cfx_value_is_null` tests whether a value is null. When a value has no
assertion, `cfx_value_get_assertion` reports an absent assertion with a null
name pointer and a length of zero.

Use `cfx_value_array_length` and `cfx_value_array_at` for arrays and
`cfx_value_table_lookup` for table keys. An out-of-range index, a missing key,
or a lookup on the wrong container kind returns `CFX_STATUS_INVALID_ARGUMENT`.
Functions with an `out_error` parameter may supply additional diagnostic
information.

### Paths

```c
cfx_path_create(instance, components, component_sizes, count, &path, &error);
cfx_config_lookup(config, path, &value, &error);
```

Use `cfx_syntax_document_lookup` to look up a path in editable source. Each path
component contains the decoded UTF-8 bytes of a key. `cfx_path_create` copies
the components and rejects invalid UTF-8 with `CFX_STATUS_INVALID_ARGUMENT`.
Paths are immutable after creation. An empty path selects the document root.

Lookup interprets each component according to the current value. At a table it
selects a key. At an array it selects a zero-based decimal index written with
digits only, such as `"0"` or `"12"`. An invalid index or a missing key returns
`CFX_STATUS_INVALID_ARGUMENT`.

### Iterators

```c
cfx_table_iterator_create(table, &it, &error);
cfx_iterator_next(it, &key, &key_size, &value, &error);
cfx_iterator_destroy(it);
```

Iteration order is implementation-defined. Table entry order does not affect
semantic equality.

`cfx_iterator_next` requires the key, key length, and value output pointers on
every call. At the end of iteration it returns `CFX_STATUS_END`, sets the key
and value to `NULL`, and sets the key length to zero. After a revision-changing
edit, advancing an existing iterator returns `CFX_STATUS_ITERATOR_INVALIDATED`
and may produce an error with code `CFX_ERROR_ABI_MISUSE`.

______________________________________________________________________

## Builders

```c
cfx_value_builder_create(instance, kind, &b, &error);
cfx_value_builder_array_append(array_builder, element_builder, &error);
cfx_value_builder_table_set(table_builder, key, key_size, value_builder, &error);
cfx_value_builder_release(b);
```

Use `cfx_value_builder_set_string`, `cfx_value_builder_set_integer`,
`cfx_value_builder_set_float_bits`, and `cfx_value_builder_set_boolean` to set
scalar values. Builders copy input bytes. Array and table builders copy the
values supplied by element and member builders. Edits copy builder contents into
the document, so later changes to the builder have no effect on the document.

String values must be valid UTF-8. Table builder keys are copied as raw bytes
without UTF-8 validation. Float bit patterns must represent finite values, and
booleans must be `0` or `1`. Violating these value requirements returns
`CFX_STATUS_INVALID_ARGUMENT`.

`cfx_value_builder_array_append` and `cfx_value_builder_table_set` return
`CFX_STATUS_INVALID_ARGUMENT` when the element or member builder belongs to a
different instance. Edit functions require any builder to belong to the
document's instance. Scalar replacement and assignment insertion report a
mismatched builder as `CFX_STATUS_ABI_MISUSE`. Array and array-entry append
report it as `CFX_STATUS_INVALID_ARGUMENT`.

______________________________________________________________________

## Serialization

Encode parsed values to produce canonical text. Render a syntax document to
preserve its current source, including formatting and comments.

```c
cfx_config_encode(config, write_fn, user_data, &error);
cfx_config_encode_to_buffer(config, &buffer, &error);

cfx_syntax_document_render(syntax, write_fn, user_data, &error);
cfx_syntax_document_render_to_buffer(syntax, &buffer, &error);
```

Use `cfx_syntax_document_encode` or `cfx_syntax_document_encode_to_buffer` for
canonical output from a syntax document.

- `CFX_STATUS_RESOURCE_LIMIT` can report an output limit violation, an
  allocation failure, or certain failures during serialization, such as a float
  that cannot be rendered.
- The callback may read the chunk only until it returns. If it returns a status
  other than `CFX_STATUS_OK`, the write call returns `CFX_STATUS_IO_FAILURE` and
  may produce an error with code `CFX_ERROR_IO_FAILURE`. Any bytes already
  written remain in the destination.
- Use `cfx_buffer_data` to borrow the stored bytes and `cfx_buffer_release` to
  release the buffer.
- With a valid buffer and a non-null `out_required`, `cfx_buffer_copy` reports
  the full byte count in `*out_required`. If capacity is too small, it returns
  `CFX_STATUS_BUFFER_TOO_SMALL` without copying bytes. Pass a null destination
  with capacity zero to query the size. For a nonempty buffer, a null
  destination with enough capacity returns `CFX_STATUS_INVALID_ARGUMENT`.

An empty root table serializes to zero bytes in canonical format. Nested empty
CFX tables and arrays serialize as `{}` and `[]`, respectively.

______________________________________________________________________

## Syntax edits

Every edit requires the document's current revision as `expected_revision`. The
initial revision is `CFX_REVISION_INITIAL` (`0`). A successful edit that changes
the source bytes increments the revision and invalidates previously borrowed
values, views, and iterators. A byte-identical edit keeps the current revision
and leaves them valid.

Edit functions accept a syntax document handle. A revision mismatch returns
`CFX_STATUS_STALE_REVISION` and may produce an error with code
`CFX_ERROR_INVALID_EDIT_OPERATION`. A failed edit leaves the document and
revision unchanged.

| API | Role | | --- | --- | | `cfx_syntax_document_replace_scalar` | Replace an
existing scalar with a scalar builder value. | |
`cfx_syntax_document_insert_assignment` | Insert at an unused path. CONF and INI
accept string values and at most two path components. CFX supports dotted paths.
| | `cfx_syntax_document_remove_assignment` | Remove an assignment. | |
`cfx_syntax_document_create_section` | Add a section header. | |
`cfx_syntax_document_remove_section` | Remove a section and its contents. | |
`cfx_syntax_document_append_array_element` | Append an element to a CFX array. |
| `cfx_syntax_document_remove_array_element` | Remove an element from a CFX
array by index. | | `cfx_syntax_document_append_array_table_entry` | Append a
table builder value to a CFX anonymous array of tables. | |
`cfx_syntax_document_remove_array_table_entry` | Remove an entry from a CFX
anonymous array of tables by index. | | `cfx_syntax_document_set_assertion` |
Set the type assertion on a CFX assignment. | |
`cfx_syntax_document_remove_assertion` | Remove a type assertion. If it is
already absent, the source stays the same. |

An invalid path, kind, mode, or target can return `CFX_STATUS_INVALID_ARGUMENT`.
If the edit cannot be represented, it can return
`CFX_STATUS_UNSUPPORTED_REPRESENTATION`. The parser recognizes the following
assertion names. `string`, `int`, `float`, `bool`, `number`, `null`, `array`,
`table`.

Anonymous array-entry edits preserve the existing array-section and separator
syntax. Appending an entry inserts one `---` separator. When the first entry is
removed and the next entry begins with a separator, the array header stays in
place and the next entry becomes the first.

______________________________________________________________________

## Threading

Serialize access to each instance and its handles, including reads and releases.
Calls to `cfx_instance_create` may run concurrently when the allocator supports
concurrent use.

______________________________________________________________________

## Tests and build

Configure the C library with CMake using the `c/` directory as the source. The
install includes the library, `cfx.h`, and the required version headers. The
library builds as static by default. Set `BUILD_SHARED_LIBS=ON` for a shared
build. With `BUILD_TESTING=ON`, CTest runs the following tests.

| CTest name | Source | | --- | --- | | `cfx_abi_header` |
`abi/tests/header_test.c` | | `cfx_abi_misuse` | `abi/tests/abi_misuse_test.c` |
| `cfx_api` | `c/tests/api_test.c` | | `cfx_numeric`, `cfx_numeric_locale` |
`c/tests/numeric_test.c` | | `cfx_alloc_failure` |
`c/tests/alloc_failure_test.c` | | `cfx_spec_tests` | `c/tests/spec_tests.c`
(language fixture corpus) |
