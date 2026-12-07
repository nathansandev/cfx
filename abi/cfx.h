#ifndef CFX_ABI_CFX_H_INCLUDED
#define CFX_ABI_CFX_H_INCLUDED

/*
 * Public C ABI for CFX. See docs/c-abi-specification.md for status codes,
 * handle ownership, and lifetimes.
 */

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* The ABI version tracks binary compatibility separately from the CFX release version.
 * The high 16 bits store the major version and the low 16 bits store the minor version. */
#define CFX_ABI_VERSION_MAJOR UINT32_C(0)
#define CFX_ABI_VERSION_MINOR UINT32_C(2)
#define CFX_ABI_VERSION_ENCODE(major, minor) \
    (((major) << 16) | ((minor) & UINT32_C(0xffff)))
#define CFX_ABI_VERSION CFX_ABI_VERSION_ENCODE(CFX_ABI_VERSION_MAJOR, CFX_ABI_VERSION_MINOR)

#include "cfx_version.h"

/* All of these are fixed-width integer pseudo-enums, not C enum types. */
typedef uint32_t cfx_status_t;
typedef uint32_t cfx_error_code_t;
typedef uint32_t cfx_mode_t;
typedef uint32_t cfx_value_kind_t;
typedef uint32_t cfx_limit_dimension_t;

/* Opaque objects.  No object layout is part of the ABI. */
typedef struct cfx_instance cfx_instance_t;
typedef struct cfx_parse_options cfx_parse_options_t;
typedef struct cfx_path cfx_path_t;
typedef struct cfx_config cfx_config_t;
typedef struct cfx_syntax_document cfx_syntax_document_t;
typedef struct cfx_value cfx_value_t;
typedef struct cfx_value_builder cfx_value_builder_t;
typedef struct cfx_iterator cfx_iterator_t;
typedef struct cfx_error cfx_error_t;
typedef struct cfx_buffer cfx_buffer_t;

/* Successful operations return CFX_STATUS_OK. */
#define CFX_STATUS_OK UINT32_C(0)
#define CFX_STATUS_INVALID_ARGUMENT UINT32_C(1)
#define CFX_STATUS_OUT_OF_MEMORY UINT32_C(2)
#define CFX_STATUS_INVALID_MODE UINT32_C(3)
#define CFX_STATUS_PARSE_ERROR UINT32_C(4)
#define CFX_STATUS_ABI_MISUSE UINT32_C(5)
#define CFX_STATUS_UNSUPPORTED_ABI_VERSION UINT32_C(6)
#define CFX_STATUS_UNSUPPORTED_REPRESENTATION UINT32_C(7)
#define CFX_STATUS_RESOURCE_LIMIT UINT32_C(8)
#define CFX_STATUS_IO_FAILURE UINT32_C(9)
#define CFX_STATUS_BUFFER_TOO_SMALL UINT32_C(10)
#define CFX_STATUS_STALE_REVISION UINT32_C(11)
#define CFX_STATUS_ITERATOR_INVALIDATED UINT32_C(12)
#define CFX_STATUS_END UINT32_C(13)

/* Shared error categories.  Numeric ordering is not a public contract. */
#define CFX_ERROR_NONE UINT32_C(0)
#define CFX_ERROR_INVALID_ARGUMENT UINT32_C(1)
#define CFX_ERROR_INVALID_MODE UINT32_C(2)
#define CFX_ERROR_INVALID_UTF8 UINT32_C(3)
#define CFX_ERROR_UNEXPECTED_TOKEN UINT32_C(4)
#define CFX_ERROR_INVALID_KEY UINT32_C(5)
#define CFX_ERROR_INVALID_STRING UINT32_C(6)
#define CFX_ERROR_INVALID_NUMBER UINT32_C(7)
#define CFX_ERROR_INTEGER_OVERFLOW UINT32_C(8)
#define CFX_ERROR_NONFINITE_FLOAT UINT32_C(9)
#define CFX_ERROR_DUPLICATE_KEY UINT32_C(10)
#define CFX_ERROR_DUPLICATE_SECTION UINT32_C(11)
#define CFX_ERROR_ASSERTION_MISMATCH UINT32_C(12)
#define CFX_ERROR_UNKNOWN_ASSERTION UINT32_C(13)
#define CFX_ERROR_INVALID_EDIT_OPERATION UINT32_C(14)
#define CFX_ERROR_RESOURCE_LIMIT UINT32_C(15)
#define CFX_ERROR_UNSUPPORTED_REPRESENTATION UINT32_C(16)
#define CFX_ERROR_IO_FAILURE UINT32_C(17)
#define CFX_ERROR_ABI_MISUSE UINT32_C(18)
#define CFX_ERROR_UNSUPPORTED_VERSION UINT32_C(19)
#define CFX_ERROR_INVALID_ESCAPE UINT32_C(20)
#define CFX_ERROR_FLOAT_UNDERFLOW UINT32_C(21)
#define CFX_ERROR_SCALAR_TABLE_CONFLICT UINT32_C(22)

/* File parsers accept AUTO to select a grammar from the filename. */
#define CFX_MODE_AUTO UINT32_C(0)
#define CFX_MODE_CONF UINT32_C(1)
#define CFX_MODE_INI UINT32_C(2)
#define CFX_MODE_CFX UINT32_C(3)

#define CFX_VALUE_KIND_STRING UINT32_C(1)
#define CFX_VALUE_KIND_INTEGER UINT32_C(2)
#define CFX_VALUE_KIND_FLOAT UINT32_C(3)
#define CFX_VALUE_KIND_BOOLEAN UINT32_C(4)
#define CFX_VALUE_KIND_NULL UINT32_C(5)
#define CFX_VALUE_KIND_ARRAY UINT32_C(6)
#define CFX_VALUE_KIND_TABLE UINT32_C(7)

#define CFX_LIMIT_INPUT_BYTES UINT32_C(1)
#define CFX_LIMIT_NESTING_DEPTH UINT32_C(2)
#define CFX_LIMIT_TOTAL_VALUES UINT32_C(3)
#define CFX_LIMIT_TABLE_ENTRIES UINT32_C(4)
#define CFX_LIMIT_ARRAY_ELEMENTS UINT32_C(5)
#define CFX_LIMIT_STRING_BYTES UINT32_C(6)
#define CFX_LIMIT_KEY_BYTES UINT32_C(7)
#define CFX_LIMIT_RETAINED_COMMENT_BYTES UINT32_C(8)
#define CFX_LIMIT_OUTPUT_BYTES UINT32_C(9)

/* Defaults used by a NULL options handle, in bytes/counts as named above. */
#define CFX_DEFAULT_LIMIT_INPUT_BYTES UINT64_C(16777216)
#define CFX_DEFAULT_LIMIT_NESTING_DEPTH UINT64_C(256)
#define CFX_DEFAULT_LIMIT_TOTAL_VALUES UINT64_C(1000000)
#define CFX_DEFAULT_LIMIT_TABLE_ENTRIES UINT64_C(1000000)
#define CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS UINT64_C(1000000)
#define CFX_DEFAULT_LIMIT_STRING_BYTES UINT64_C(16777216)
#define CFX_DEFAULT_LIMIT_KEY_BYTES UINT64_C(1048576)
#define CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES UINT64_C(16777216)
#define CFX_DEFAULT_LIMIT_OUTPUT_BYTES UINT64_C(16777216)

/* There is no revision wildcard; every edit supplies an exact revision. */
#define CFX_REVISION_INITIAL UINT64_C(0)

typedef void *(*cfx_allocate_fn)(void *user_data, uint64_t size);
typedef void (*cfx_deallocate_fn)(void *user_data, void *pointer);

/* The callback receives a valid chunk only for the duration of the call. */
typedef cfx_status_t (*cfx_write_fn)(void *user_data, const uint8_t *data, uint64_t size);

/* Returns the binary-compatibility token without allocating or touching global state. */
uint32_t cfx_abi_version(void);

/* Returns the CFX release version. */
static inline const char *cfx_version_string(void) { return CFX_VERSION_STRING; }

/*
 * Creates an ABI instance.  Pass all allocator callbacks as NULL for the
 * implementation default, or pass both callbacks for a custom allocator.
 * The requested compatibility token must equal CFX_ABI_VERSION.  This is not
 * a project release-version check.  The instance owns the allocator binding
 * until every handle from the instance has been released.
 * This function is thread-safe when the supplied allocator is thread-safe.
 */
cfx_status_t cfx_instance_create(uint32_t requested_version,
                                  cfx_allocate_fn allocate,
                                  cfx_deallocate_fn deallocate,
                                  void *allocator_user_data,
                                  cfx_instance_t **out_instance,
                                  cfx_error_t **out_error);

/* Fails with CFX_STATUS_ABI_MISUSE while any child handle remains live.
 * Released child tombstones are reclaimed with the instance. */
cfx_status_t cfx_instance_release(cfx_instance_t *instance);

/*
 * The parser treats options as read-only once parsing starts.
 * A NULL options handle selects the documented default for each limit.
 */
cfx_status_t cfx_parse_options_create(cfx_instance_t *instance,
                                      cfx_parse_options_t **out_options,
                                      cfx_error_t **out_error);
cfx_status_t cfx_parse_options_set_limit(cfx_parse_options_t *options,
                                         cfx_limit_dimension_t dimension,
                                         uint64_t limit,
                                         cfx_error_t **out_error);
cfx_status_t cfx_parse_options_release(cfx_parse_options_t *options);

/* Byte parsers take a bounded input span and require a concrete mode. */
cfx_status_t cfx_parse_bytes(cfx_instance_t *instance,
                             cfx_mode_t mode,
                             const uint8_t *data,
                             uint64_t size,
                             const cfx_parse_options_t *options,
                             cfx_config_t **out_config,
                             cfx_error_t **out_error);
cfx_status_t cfx_parse_syntax_bytes(cfx_instance_t *instance,
                                    cfx_mode_t mode,
                                    const uint8_t *data,
                                    uint64_t size,
                                    const cfx_parse_options_t *options,
                                    cfx_syntax_document_t **out_document,
                                    cfx_error_t **out_error);

/* File parsers read a NUL-terminated native path in binary mode.
 * AUTO recognizes .conf, .ini, and .cfx extensions without regard to ASCII case.
 * An explicit mode overrides the extension. File I/O failures are unpositioned. */
cfx_status_t cfx_parse_file(cfx_instance_t *instance,
                            cfx_mode_t mode,
                            const char *filename,
                            const cfx_parse_options_t *options,
                            cfx_config_t **out_config,
                            cfx_error_t **out_error);
cfx_status_t cfx_parse_syntax_file(cfx_instance_t *instance,
                                   cfx_mode_t mode,
                                   const char *filename,
                                   const cfx_parse_options_t *options,
                                   cfx_syntax_document_t **out_document,
                                   cfx_error_t **out_error);

cfx_status_t cfx_config_release(cfx_config_t *config);
cfx_status_t cfx_config_mode(const cfx_config_t *config, cfx_mode_t *out_mode);
cfx_status_t cfx_syntax_document_release(cfx_syntax_document_t *document);
cfx_status_t cfx_syntax_document_mode(const cfx_syntax_document_t *document, cfx_mode_t *out_mode);
cfx_status_t cfx_syntax_document_revision(const cfx_syntax_document_t *document,
                                          uint64_t *out_revision);

/* Both root accessors return borrowed values. */
cfx_status_t cfx_config_root(const cfx_config_t *config, cfx_value_t **out_value);
cfx_status_t cfx_syntax_document_root(const cfx_syntax_document_t *document,
                                      cfx_value_t **out_value);
cfx_status_t cfx_value_kind(const cfx_value_t *value, cfx_value_kind_t *out_kind);
cfx_status_t cfx_value_get_string(const cfx_value_t *value,
                                  const uint8_t **out_data,
                                  uint64_t *out_size);
cfx_status_t cfx_value_get_integer(const cfx_value_t *value, int64_t *out_value);
/* Float values are returned as IEEE-754 binary64 bits, avoiding a C double ABI. */
cfx_status_t cfx_value_get_float_bits(const cfx_value_t *value, uint64_t *out_bits);
cfx_status_t cfx_value_get_boolean(const cfx_value_t *value, uint8_t *out_value);
cfx_status_t cfx_value_is_null(const cfx_value_t *value, uint8_t *out_is_null);
cfx_status_t cfx_value_array_length(const cfx_value_t *value, uint64_t *out_length);
cfx_status_t cfx_value_array_at(const cfx_value_t *value,
                                uint64_t index,
                                cfx_value_t **out_value,
                                cfx_error_t **out_error);
cfx_status_t cfx_value_table_lookup(const cfx_value_t *value,
                                    const uint8_t *key,
                                    uint64_t key_size,
                                    cfx_value_t **out_value,
                                    cfx_error_t **out_error);

/* present is zero when the value is not an asserted CFX assignment. */
cfx_status_t cfx_value_get_assertion(const cfx_value_t *value,
                                     uint8_t *out_present,
                                     const uint8_t **out_name,
                                     uint64_t *out_name_size);

/* Paths contain decoded UTF-8 key components and are immutable after creation. */
cfx_status_t cfx_path_create(cfx_instance_t *instance,
                             const uint8_t *const *components,
                             const uint64_t *component_sizes,
                             uint64_t component_count,
                             cfx_path_t **out_path,
                             cfx_error_t **out_error);
cfx_status_t cfx_path_release(cfx_path_t *path);
cfx_status_t cfx_config_lookup(const cfx_config_t *config,
                               const cfx_path_t *path,
                               cfx_value_t **out_value,
                               cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_lookup(const cfx_syntax_document_t *document,
                                        const cfx_path_t *path,
                                        cfx_value_t **out_value,
                                        cfx_error_t **out_error);

/* Iterators are owned handles.  CFX_STATUS_END is a successful end marker. */
cfx_status_t cfx_table_iterator_create(const cfx_value_t *table,
                                       cfx_iterator_t **out_iterator,
                                       cfx_error_t **out_error);
cfx_status_t cfx_iterator_next(cfx_iterator_t *iterator,
                               const uint8_t **out_key,
                               uint64_t *out_key_size,
                               cfx_value_t **out_value,
                               cfx_error_t **out_error);
cfx_status_t cfx_iterator_destroy(cfx_iterator_t *iterator);

/* Builders own their value and copy all input bytes. */
cfx_status_t cfx_value_builder_create(cfx_instance_t *instance,
                                      cfx_value_kind_t kind,
                                      cfx_value_builder_t **out_builder,
                                      cfx_error_t **out_error);
cfx_status_t cfx_value_builder_set_string(cfx_value_builder_t *builder,
                                          const uint8_t *data,
                                          uint64_t size,
                                          cfx_error_t **out_error);
cfx_status_t cfx_value_builder_set_integer(cfx_value_builder_t *builder,
                                           int64_t value,
                                           cfx_error_t **out_error);
cfx_status_t cfx_value_builder_set_float_bits(cfx_value_builder_t *builder,
                                              uint64_t bits,
                                              cfx_error_t **out_error);
cfx_status_t cfx_value_builder_set_boolean(cfx_value_builder_t *builder,
                                           uint8_t value,
                                           cfx_error_t **out_error);
cfx_status_t cfx_value_builder_array_append(cfx_value_builder_t *array,
                                            const cfx_value_builder_t *element,
                                            cfx_error_t **out_error);
cfx_status_t cfx_value_builder_table_set(cfx_value_builder_t *table,
                                         const uint8_t *key,
                                         uint64_t key_size,
                                         const cfx_value_builder_t *value,
                                         cfx_error_t **out_error);
cfx_status_t cfx_value_builder_release(cfx_value_builder_t *builder);

/*
 * Encode produces canonical output. Render preserves the syntax document's
 * current source. A sink may use a chunk until the callback returns. A non-OK
 * sink status is reported as CFX_STATUS_IO_FAILURE.
 */
cfx_status_t cfx_config_encode(const cfx_config_t *config,
                               cfx_write_fn write,
                               void *user_data,
                               cfx_error_t **out_error);
cfx_status_t cfx_config_encode_to_buffer(const cfx_config_t *config,
                                         cfx_buffer_t **out_buffer,
                                         cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_encode(const cfx_syntax_document_t *document,
                                        cfx_write_fn write,
                                        void *user_data,
                                        cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_encode_to_buffer(const cfx_syntax_document_t *document,
                                                  cfx_buffer_t **out_buffer,
                                                  cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_render(const cfx_syntax_document_t *document,
                                        cfx_write_fn write,
                                        void *user_data,
                                        cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_render_to_buffer(const cfx_syntax_document_t *document,
                                                  cfx_buffer_t **out_buffer,
                                                  cfx_error_t **out_error);

cfx_status_t cfx_buffer_data(const cfx_buffer_t *buffer,
                             const uint8_t **out_data,
                             uint64_t *out_size);
cfx_status_t cfx_buffer_copy(const cfx_buffer_t *buffer,
                             uint8_t *destination,
                             uint64_t capacity,
                             uint64_t *out_required);
cfx_status_t cfx_buffer_release(cfx_buffer_t *buffer);

/*
 * Every edit is atomic and checks the caller's exact revision.  The builder
 * is copied; the caller may release or reuse it after the function returns.
 * An edit that changes the source invalidates borrowed values, views, and
 * iterators. Reacquire them from the syntax document after editing. The
 * syntax document handle remains valid.
 */
cfx_status_t cfx_syntax_document_replace_scalar(cfx_syntax_document_t *document,
                                                const cfx_path_t *path,
                                                const cfx_value_builder_t *scalar,
                                                uint64_t expected_revision,
                                                cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_insert_assignment(cfx_syntax_document_t *document,
                                                   const cfx_path_t *path,
                                                   const cfx_value_builder_t *value,
                                                   uint64_t expected_revision,
                                                   cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_remove_assignment(cfx_syntax_document_t *document,
                                                   const cfx_path_t *path,
                                                   uint64_t expected_revision,
                                                   cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_create_section(cfx_syntax_document_t *document,
                                                const cfx_path_t *path,
                                                uint64_t expected_revision,
                                                cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_remove_section(cfx_syntax_document_t *document,
                                                const cfx_path_t *path,
                                                uint64_t expected_revision,
                                                cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_append_array_element(cfx_syntax_document_t *document,
                                                      const cfx_path_t *path,
                                                      const cfx_value_builder_t *value,
                                                      uint64_t expected_revision,
                                                      cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_remove_array_element(cfx_syntax_document_t *document,
                                                      const cfx_path_t *path,
                                                      uint64_t index,
                                                      uint64_t expected_revision,
                                                      cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_append_array_table_entry(cfx_syntax_document_t *document,
                                                          const cfx_path_t *path,
                                                          const cfx_value_builder_t *table,
                                                          uint64_t expected_revision,
                                                          cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_remove_array_table_entry(cfx_syntax_document_t *document,
                                                          const cfx_path_t *path,
                                                          uint64_t index,
                                                          uint64_t expected_revision,
                                                          cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_set_assertion(cfx_syntax_document_t *document,
                                               const cfx_path_t *path,
                                               const uint8_t *name,
                                               uint64_t name_size,
                                               uint64_t expected_revision,
                                               cfx_error_t **out_error);
cfx_status_t cfx_syntax_document_remove_assertion(cfx_syntax_document_t *document,
                                                  const cfx_path_t *path,
                                                  uint64_t expected_revision,
                                                  cfx_error_t **out_error);

/* Error text and source positions are borrowed from the error until release. */
cfx_status_t cfx_error_code(const cfx_error_t *error, cfx_error_code_t *out_code);
cfx_status_t cfx_error_message(const cfx_error_t *error,
                               const uint8_t **out_data,
                               uint64_t *out_size);
cfx_status_t cfx_error_copy_message(const cfx_error_t *error,
                                    uint8_t *destination,
                                    uint64_t capacity,
                                    uint64_t *out_required);
cfx_status_t cfx_error_position(const cfx_error_t *error,
                                uint8_t *out_present,
                                uint64_t *out_offset,
                                uint64_t *out_line,
                                uint64_t *out_column);
cfx_status_t cfx_error_first_declaration_position(const cfx_error_t *error,
                                                  uint8_t *out_present,
                                                  uint64_t *out_offset,
                                                  uint64_t *out_line,
                                                  uint64_t *out_column);
cfx_status_t cfx_error_release(cfx_error_t *error);

#ifdef __cplusplus
} /* extern "C" */
#endif

#endif /* CFX_ABI_CFX_H_INCLUDED */
