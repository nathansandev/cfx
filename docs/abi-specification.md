# CFX C ABI

The C ABI for the CFX library has a public surface of only `abi/cfx.h`
(C17). Opaque handles, fixed-width integers, no struct layouts, no C `enum`
types, no exceptions across the boundary. Input and text-data outputs are byte
views and are not necessarily NUL-terminated. `cfx_version_string()` is the
header-only exception: it returns a NUL-terminated compile-time string.

## ABI ownership

| Role | Owner |
|---|---|
| Public header | `abi/cfx.h` only; bindings and C consumers include this header alone |
| Normative prose | this document (`docs/abi-specification.md`) |
| Implementation / sole provider | independent C library in `c/` (`c/src/cfx.c`, `c/CMakeLists.txt`) |
| Non-consumers | C++, Rust, and Go **native** parsers must not call or link this ABI |
| Future bindings | secondary-language wrappers consume this ABI only; they must not re-parse grammar |

The C implementation owns every ABI allocation path it exposes: instance
allocators, owned handles, and release functions. ABI changes require a
synchronized header, C provider, bindings, and tests, with `CFX_ABI_VERSION`
updated.

`CFX_ABI_VERSION` is the numeric binary-compatibility negotiation token: major in the high 16 bits,
minor in the low 16. Its current value is `0.1`, and `cfx_abi_version()` returns that token. It is
not a separate CFX project release version. `cfx_instance_create` continues to require an exact
match with this token.

The CFX project release version is the single Git-tag-derived SemVer used throughout the project.
CMake consumers receive it as the `CFX_VERSION_STRING` target compile definition, and
`cfx_version_string()` is a header-only accessor for that same release display. It does not change
the compatibility token or add a linked ABI symbol. The approved CONF and INI specifications define
closed syntax and semantics, and their release labels follow the CFX Git tag.

---

## Status and errors

Every operational call returns `cfx_status_t`. The exceptions are `cfx_abi_version()` (`uint32_t`)
and the header-only `cfx_version_string()` (`const char *`).

| Status | Meaning |
| --- | --- |
| `CFX_STATUS_OK` | success |
| `CFX_STATUS_INVALID_ARGUMENT` | bad null output pointer or byte view, kind, path, index, layer, limit id, format, etc. |
| `CFX_STATUS_OUT_OF_MEMORY` | allocation failed |
| `CFX_STATUS_INVALID_MODE` | mode not CONF/INI/CFX for `cfx_parse_bytes` |
| `CFX_STATUS_PARSE_ERROR` | language/parse failure (see error code) |
| `CFX_STATUS_ABI_MISUSE` | null/dead/stale handle, cross-instance mix, live children on instance release |
| `CFX_STATUS_UNSUPPORTED_ABI_VERSION` | `requested_version != CFX_ABI_VERSION` |
| `CFX_STATUS_UNSUPPORTED_REPRESENTATION` | e.g. edit/lossless output on semantic doc; unrepresentable value |
| `CFX_STATUS_RESOURCE_LIMIT` | a configured limit was hit |
| `CFX_STATUS_IO_FAILURE` | write callback returned non-OK |
| `CFX_STATUS_BUFFER_TOO_SMALL` | copy destination capacity too small |
| `CFX_STATUS_STALE_REVISION` | edit `expected_revision` mismatch |
| `CFX_STATUS_ITERATOR_INVALIDATED` | iterator after invalidating edit |
| `CFX_STATUS_END` | iterator finished (not an error) |

Structured categories are `cfx_error_code_t` values (`CFX_ERROR_*`), including
`CFX_ERROR_INVALID_ARGUMENT`. Numeric order of codes is not API behavior.
Message text is diagnostic only.

Optional `cfx_error_t **out_error`: pass null to ignore the handle; otherwise
on many failures the library may set an owned error. Release exactly once with
`cfx_error_release`. Some early failures (null required outs, wrong scalar
kind on accessors without an error out-param, some null-view checks) return a
status only and leave `*out_error` null or untouched. Version-mismatch errors
may be allocated with the caller's allocator without an instance;
`cfx_error_release` still works.

`cfx_error_code`, `cfx_error_message` (borrowed view), `cfx_error_copy_message`,
`cfx_error_position`, `cfx_error_first_declaration_position`.

Positions: zero-based byte offset, one-based line, one-based Unicode-scalar
column when `present != 0`. Parse failures often have a position. Many API
failures leave `present == 0`. Duplicate/conflict parse errors may also fill
first-declaration position; all three fields of a position group are present
or absent together.

### Failure and outputs

- Required handle outs (`out_document`, `out_path`, …): on entry paths that
  clear them, failure leaves `*out == NULL`.
- Required scalar outs: if the pointer itself is null →
  `CFX_STATUS_INVALID_ARGUMENT`. If the handle is stale/invalid →
  `CFX_STATUS_ABI_MISUSE` and scalar outs are not updated.
- Stale borrowed values/views after document release or a successful non-no-op
  edit: further value APIs return `CFX_STATUS_ABI_MISUSE`. Do not dereference
  retained byte pointers after that lifetime.

---

## Instances and allocators

```c
cfx_instance_create(requested_version, allocate, deallocate, user_data,
                    &instance, &error);
cfx_instance_release(instance);
```

**Create checks (in order):**

1. `out_instance == NULL` → `INVALID_ARGUMENT`
2. Exactly one of `allocate`/`deallocate` non-null → `INVALID_ARGUMENT`
   (before version is considered; no error handle)
3. `requested_version != CFX_ABI_VERSION` → `UNSUPPORTED_ABI_VERSION`,
   optional orphan error with `CFX_ERROR_UNSUPPORTED_VERSION`
4. Else create instance (both callbacks null = libc malloc/free; both set =
   custom allocator)

An instance owns every child handle it creates. Release all children before
`cfx_instance_release`. Live children → `ABI_MISUSE`, instance remains usable.
Do not mix handles across instances → `ABI_MISUSE` (with
`CFX_ERROR_ABI_MISUSE` when an error is produced).

Allocator callbacks and `user_data` must stay valid until the instance and all
children are gone. Matching allocate/deallocate pairs only.

---

## Modes, layers, options, limits

Modes: `CFX_MODE_CONF`, `CFX_MODE_INI`, `CFX_MODE_CFX`.  
`CFX_MODE_AUTO` is reserved; `cfx_parse_bytes` rejects it with
`INVALID_MODE` / `CFX_ERROR_INVALID_MODE`. No content sniffing. No
filename-based entry point in this ABI.

Layers:

- `CFX_DOCUMENT_LAYER_SEMANTIC` (default) — immutable semantic tree
- `CFX_DOCUMENT_LAYER_LOSSLESS` — retains source; required for edits and
  lossless serialization

```c
cfx_parse_options_create(instance, &options, &error);
cfx_parse_options_set_layer(options, layer, &error);
cfx_parse_options_set_limit(options, dimension, limit, &error);
cfx_parse_options_release(options);
```

Null `options` on parse = semantic layer + defaults below. A created options
handle starts with the same defaults. Setting a dimension to `0` is allowed
and enforces a zero cap. Unknown layer or dimension id →
`INVALID_ARGUMENT`.

| Dimension | Default constant | Default |
| --- | --- | --- |
| `CFX_LIMIT_INPUT_BYTES` | `CFX_DEFAULT_LIMIT_INPUT_BYTES` | 16 MiB |
| `CFX_LIMIT_NESTING_DEPTH` | `…_NESTING_DEPTH` | 256 |
| `CFX_LIMIT_TOTAL_VALUES` | `…_TOTAL_VALUES` | 1_000_000 |
| `CFX_LIMIT_TABLE_ENTRIES` | `…_TABLE_ENTRIES` | 1_000_000 |
| `CFX_LIMIT_ARRAY_ELEMENTS` | `…_ARRAY_ELEMENTS` | 1_000_000 |
| `CFX_LIMIT_STRING_BYTES` | `…_STRING_BYTES` | 16 MiB |
| `CFX_LIMIT_KEY_BYTES` | `…_KEY_BYTES` | 1 MiB |
| `CFX_LIMIT_RETAINED_COMMENT_BYTES` | `…_RETAINED_COMMENT_BYTES` | 16 MiB |
| `CFX_LIMIT_OUTPUT_BYTES` | `…_OUTPUT_BYTES` | 16 MiB |

Hit limit → `RESOURCE_LIMIT` / `CFX_ERROR_RESOURCE_LIMIT`.

### `cfx_parse_bytes`

```c
cfx_parse_bytes(instance, mode, data, size, options, &document, &error);
```

Input is exactly `[data, data + size)`. Null `data` only with `size == 0`.

**Validation order (provider):** live instance → null/size view → concrete
mode → options same-instance → **input byte limit** → **UTF-8 validity** →
parse. So oversized input fails as `RESOURCE_LIMIT` even if the prefix is
also invalid UTF-8. Invalid UTF-8 → `PARSE_ERROR` / `CFX_ERROR_INVALID_UTF8`
at the first bad byte.

At most one UTF-8 BOM at offset zero. CONF/INI semantic values are strings
and tables. CFX also has integer, finite float, boolean, null, array, table.
Floats at the ABI are finite IEEE-754 binary64 bits (`uint64_t`).

---

## Ownership and release order

Handle ownership is part of the ABI contract. Every owned object has exactly
one create path and one release path on the same instance (except orphan
version-mismatch errors, which still use `cfx_error_release`). Callers must
not free ABI memory with `free` unless they supplied the matching custom
deallocate callback for that instance.

| Object | Create | Release | Notes |
| --- | --- | --- | --- |
| instance | `cfx_instance_create` | `cfx_instance_release` | after all children |
| options | `cfx_parse_options_create` | `cfx_parse_options_release` | not during an in-flight parse you still need |
| path | `cfx_path_create` | `cfx_path_release` | same instance as use |
| document | `cfx_parse_bytes` | `cfx_document_release` | invalidates its values/iterators |
| value | root/lookup/array/iterator | none | borrowed |
| string/assertion bytes | value accessors | none | borrowed |
| iterator | `cfx_table_iterator_create` | `cfx_iterator_destroy` | even after `END` |
| builder | `cfx_value_builder_create` | `cfx_value_builder_release` | owns copies of inputs |
| buffer | `cfx_document_to_buffer` | `cfx_buffer_release` | |
| error | failure out-param | `cfx_error_release` | |

Typical teardown: destroy iterators → release buffers/errors/builders/paths/
options/documents → release instance.

Borrowed values and byte views do not keep the document alive. Copy what you
need before `cfx_document_release` or before a successful non-no-op edit.
Document handle itself stays valid across edits; reacquire values/iterators
after a revision-changing edit.

Borrowed payloads end with the corresponding child handle release: value and
iterator bytes and the lossless source end at `cfx_document_release`; error
message views end at `cfx_error_release`. Only the dead handle tombstones used
for misuse checks remain until instance release.

Released handles must not be reused. The C provider keeps enough internal
state to return `ABI_MISUSE` for many stale handles until instance release;
that does not make dangling C pointers safe. Do not mix handles across
instances.

---

## Nullability

- `out_error` optional wherever declared.
- Other `out_*` pointers required.
- Byte pointer null only with zero length: parse input, string/key/assertion
  bytes, path component when that component’s size is 0, buffer-copy dest when
  capacity is 0.
- Path component array pointers null only when `component_count == 0`.
- Write callback required. Zero-length chunk may use null data.
- `cfx_iterator_next` outs required even on `END` (provider clears them).

Required null output pointers and invalid byte views (null data with nonzero
size) → `INVALID_ARGUMENT`. Null or stale object handles (instance, options,
document, value, path, iterator, builder, buffer, error) → `ABI_MISUSE`.
Error handle only if the call uses `fail` and you passed `out_error`.

---

## Semantic access

```c
cfx_document_root(doc, &root);
cfx_document_layer / mode / revision
cfx_value_kind, get_string, get_integer, get_float_bits, get_boolean, is_null
cfx_value_array_length, cfx_value_array_at
cfx_value_table_lookup(table, key, key_size, &child, &error)
cfx_value_get_assertion  /* present==0 → name null/size 0 */
```

Wrong scalar kind on getters → `INVALID_ARGUMENT` (no error object). Missing
key, non-table lookup, bad array index → `INVALID_ARGUMENT` (error when
`out_error` provided). Root is always a table.

### Paths

```c
cfx_path_create(instance, components, component_sizes, count, &path, &error);
cfx_document_lookup(doc, path, &value, &error);
```

Components are decoded UTF-8 key bytes (copied). Empty path (`count == 0`)
selects the root. Invalid UTF-8 component → `INVALID_ARGUMENT`.

On lookup, each component is a table key, or—if the current node is an
**array**—a base-10 index spelled with digits only (`"0"`, `"12"`, …). Bad
index or missing key → `INVALID_ARGUMENT` (“path not found”). Paths are
immutable after create.

### Iterators

```c
cfx_table_iterator_create(table, &it, &error);
cfx_iterator_next(it, &key, &key_size, &value, &error);  /* END when done */
cfx_iterator_destroy(it);
```

Table entry order is implementation-defined for semantic equality. After a
successful non-no-op edit, `next` → `ITERATOR_INVALIDATED` /
`CFX_ERROR_ABI_MISUSE`.

---

## Builders

```c
cfx_value_builder_create(instance, kind, &b, &error);
cfx_value_builder_set_string / set_integer / set_float_bits / set_boolean
cfx_value_builder_array_append(array_builder, element_builder, &error);
cfx_value_builder_table_set(table_builder, key, key_size, value_builder, &error);
cfx_value_builder_release(b);
```

Builders copy input bytes. Nested builders build arrays/tables. Edit APIs
copy builder contents; releasing or mutating the builder afterward does not
change the document. `set_string` input must be valid UTF-8; invalid UTF-8 →
`INVALID_ARGUMENT`. Table-builder keys are copied as raw bytes with only the
byte-view rule (null only with zero size); keys are not UTF-8 validated.
Non-finite float bits → `INVALID_ARGUMENT`. Boolean must be 0 or 1.
Cross-instance element/value on append/set → `INVALID_ARGUMENT`; cross-instance
builder on edit → `ABI_MISUSE`.

---

## Serialization

Formats: `CFX_OUTPUT_CANONICAL`, `CFX_OUTPUT_LOSSLESS`.

```c
cfx_document_write(doc, format, write_fn, user_data, &error);
cfx_document_to_buffer(doc, format, &buffer, &error);
cfx_buffer_data / cfx_buffer_copy / cfx_buffer_release
```

- Lossless format requires a lossless document; otherwise
  `UNSUPPORTED_REPRESENTATION`.
- Output is subject to `CFX_LIMIT_OUTPUT_BYTES`. The serializer reports
  `RESOURCE_LIMIT` for output-limit hits, allocation failures, and some
  construction failures (e.g. unrepresentable float text); the status does not
  distinguish these.
- `write_fn` must not retain the chunk after return. Non-OK callback →
  `IO_FAILURE` / `CFX_ERROR_IO_FAILURE`. Partial sink side effects are the
  callback’s problem; the ABI does not roll them back.
- `cfx_buffer_copy` always writes `*out_required`. If `capacity < required` →
  `BUFFER_TOO_SMALL` and does not write past capacity.

**Canonical empty document:** empty root table serializes to **zero bytes**
(not `{}`, not a lone newline). Inline empty tables/arrays inside CFX values
still render as `{}` / `[]` when nested in value text.

---

## Edits (lossless documents only)

Every edit takes exact `expected_revision` (`CFX_REVISION_INITIAL` is `0`).
Success that changes bytes increments revision; byte-identical no-op does not.
Mismatch → `STALE_REVISION` / `CFX_ERROR_INVALID_EDIT_OPERATION`. Semantic
documents → `UNSUPPORTED_REPRESENTATION`. Failure leaves document and
revision unchanged. Successful non-no-op edit invalidates prior borrowed
values, views, and iterators.

| API | Role |
| --- | --- |
| `cfx_document_replace_scalar` | existing scalar only; builder must be scalar |
| `cfx_document_insert_assignment` | absent path; CONF/INI depth ≤ 2 and string values; CFX dotted paths |
| `cfx_document_remove_assignment` | remove assignment line |
| `cfx_document_create_table` | section/table header |
| `cfx_document_remove_table` | section/table range |
| `cfx_document_append_array` | CFX array path only |
| `cfx_document_remove_array_element` | CFX array path + index |
| `cfx_document_append_array_entry` | CFX anonymous array-of-tables path + table builder |
| `cfx_document_remove_array_entry` | CFX anonymous array-of-tables path + entry index |
| `cfx_document_set_assertion` | CFX assignment metadata |
| `cfx_document_remove_assertion` | strip assertion; no-op if absent |

Invalid path/kind/mode/target often → `INVALID_ARGUMENT`. Unrepresentable
renderings → `UNSUPPORTED_REPRESENTATION`. Known parse-time assertion names:
`string`, `int`, `float`, `bool`, `number`, `null`, `array`, `table`.

Anonymous array-entry edits preserve the existing array-section and separator
syntax. Appending requires a table builder and inserts one `---` entry boundary;
removing an entry removes its declaration range while retaining a valid header
when a later separator can take its place.

---

## Threading

One thread at a time per instance/handle unless a provider documents more.
`cfx_instance_create` is safe to call concurrently when the allocator is.
Do not race release with any use of the same handle. No implied concurrent
mutation or shared read of the same handle.

---

## Tests and build

Build with CMake from `c/CMakeLists.txt`; install produces the static (and
optional shared) library plus `cfx.h`. With `BUILD_TESTING` on, CTest runs
the targets built from the listed source files:

| CTest name | Source |
| --- | --- |
| `cfx_abi_header` | `abi/tests/header_test.c` |
| `cfx_abi_misuse` | `abi/tests/abi_misuse_test.c` |
| `cfx_api` | `c/tests/api_test.c` |
| `cfx_alloc_failure` | `c/tests/alloc_failure_test.c` |
| `cfx_spec_tests` | `c/tests/spec_tests.c` (language fixture corpus) |
