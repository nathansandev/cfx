/*
 * Pure C Node-API v8 addon over the CFX C ABI.
 *
 * The addon exposes a small handle-based surface. Values cross the boundary as
 * immutable snapshots so borrowed cfx_value_t handles never outlive a call.
 */

#include <node_api.h>

#include <cfx.h>

#include <math.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define CFX_SAFE_INTEGER UINT64_C(9007199254740991)

typedef struct {
    cfx_instance_t *handle;
} instance_wrap;

typedef struct {
    cfx_parse_options_t *handle;
} options_wrap;

typedef struct {
    cfx_instance_t *instance;
    cfx_config_t *config;
    cfx_syntax_document_t *syntax;
    cfx_instance_t *private_instance;
    char *filename;
} document_wrap;

static char *duplicate_string(const char *text)
{
    size_t length;
    char *copy;

    if (text == NULL) return NULL;
    length = strlen(text);
    copy = (char *)malloc(length + 1);
    if (copy == NULL) return NULL;
    memcpy(copy, text, length + 1);
    return copy;
}

static const char *category_name(cfx_error_code_t code)
{
    switch (code) {
    case CFX_ERROR_INVALID_ARGUMENT: return "invalid-argument";
    case CFX_ERROR_INVALID_MODE: return "invalid-mode";
    case CFX_ERROR_INVALID_UTF8: return "invalid-utf8";
    case CFX_ERROR_UNEXPECTED_TOKEN: return "unexpected-token";
    case CFX_ERROR_INVALID_KEY: return "invalid-key";
    case CFX_ERROR_INVALID_STRING: return "invalid-string";
    case CFX_ERROR_INVALID_NUMBER: return "invalid-number";
    case CFX_ERROR_INTEGER_OVERFLOW: return "integer-overflow";
    case CFX_ERROR_NONFINITE_FLOAT: return "non-finite-float";
    case CFX_ERROR_DUPLICATE_KEY: return "duplicate-key";
    case CFX_ERROR_DUPLICATE_SECTION: return "duplicate-or-conflicting-section";
    case CFX_ERROR_ASSERTION_MISMATCH: return "type-assertion-mismatch";
    case CFX_ERROR_UNKNOWN_ASSERTION: return "unknown-type-assertion";
    case CFX_ERROR_INVALID_EDIT_OPERATION: return "invalid-edit-operation";
    case CFX_ERROR_RESOURCE_LIMIT: return "resource-limit";
    case CFX_ERROR_UNSUPPORTED_REPRESENTATION: return "unsupported-representation";
    case CFX_ERROR_IO_FAILURE: return "io-failure";
    case CFX_ERROR_ABI_MISUSE: return "abi-misuse";
    case CFX_ERROR_UNSUPPORTED_VERSION: return "unsupported-version";
    case CFX_ERROR_INVALID_ESCAPE: return "invalid-escape";
    case CFX_ERROR_FLOAT_UNDERFLOW: return "float-underflow";
    case CFX_ERROR_SCALAR_TABLE_CONFLICT: return "scalar-table-conflict";
    default: return "none";
    }
}

static int make_uint64(napi_env env, uint64_t value, napi_value *out)
{
    if (value <= CFX_SAFE_INTEGER) {
        return napi_create_double(env, (double)value, out) == napi_ok;
    }
    return napi_create_bigint_uint64(env, value, out) == napi_ok;
}

static int set_named(napi_env env, napi_value object, const char *name, napi_value value)
{
    return napi_set_named_property(env, object, name, value) == napi_ok;
}

static int set_uint64_property(napi_env env, napi_value object, const char *name, uint64_t value)
{
    napi_value converted;
    if (!make_uint64(env, value, &converted)) return 0;
    return set_named(env, object, name, converted);
}

static void throw_generic(napi_env env, const char *message)
{
    (void)napi_throw_error(env, NULL, message);
}

static void throw_type(napi_env env, const char *message)
{
    (void)napi_throw_type_error(env, NULL, message);
}

static napi_value throw_cfx(napi_env env, cfx_status_t status, cfx_error_t *error,
                            const char *filename)
{
    char message[512];
    cfx_error_code_t code = CFX_ERROR_NONE;
    uint8_t has_position = 0;
    uint8_t has_first = 0;
    uint64_t offset = 0, line = 0, column = 0;
    uint64_t first_offset = 0, first_line = 0, first_column = 0;
    napi_value error_value;
    napi_value text;

    (void)snprintf(message, sizeof(message), "CFX operation failed with status %u",
                   (unsigned)status);
    if (error != NULL) {
        const uint8_t *data = NULL;
        uint64_t size = 0;
        if (cfx_error_code(error, &code) != CFX_STATUS_OK) code = CFX_ERROR_NONE;
        if (cfx_error_message(error, &data, &size) == CFX_STATUS_OK && data != NULL && size > 0) {
            size_t copy = size < sizeof(message) - 1 ? (size_t)size : sizeof(message) - 1;
            memcpy(message, data, copy);
            message[copy] = '\0';
        }
        if (cfx_error_position(error, &has_position, &offset, &line, &column) != CFX_STATUS_OK) {
            has_position = 0;
        }
        if (cfx_error_first_declaration_position(error, &has_first, &first_offset,
                                                 &first_line, &first_column) != CFX_STATUS_OK) {
            has_first = 0;
        }
        (void)cfx_error_release(error);
    }

    if (napi_create_string_utf8(env, message, NAPI_AUTO_LENGTH, &text) != napi_ok) {
        return NULL;
    }
    if (napi_create_error(env, NULL, text, &error_value) != napi_ok) {
        return NULL;
    }
    {
        napi_value value;
        if (napi_create_uint32(env, (uint32_t)status, &value) == napi_ok) {
            (void)set_named(env, error_value, "status", value);
        }
        if (napi_create_uint32(env, (uint32_t)code, &value) == napi_ok) {
            (void)set_named(env, error_value, "code", value);
        }
        if (napi_create_string_utf8(env, category_name(code), NAPI_AUTO_LENGTH, &value) == napi_ok) {
            (void)set_named(env, error_value, "category", value);
        }
        if (has_position) {
            napi_value position;
            if (napi_create_object(env, &position) == napi_ok) {
                (void)set_uint64_property(env, position, "offset", offset);
                (void)set_uint64_property(env, position, "line", line);
                (void)set_uint64_property(env, position, "column", column);
                (void)set_named(env, error_value, "position", position);
            }
        }
        if (has_first) {
            napi_value position;
            if (napi_create_object(env, &position) == napi_ok) {
                (void)set_uint64_property(env, position, "offset", first_offset);
                (void)set_uint64_property(env, position, "line", first_line);
                (void)set_uint64_property(env, position, "column", first_column);
                (void)set_named(env, error_value, "firstPosition", position);
            }
        }
        if (filename != NULL) {
            if (napi_create_string_utf8(env, filename, NAPI_AUTO_LENGTH, &value) == napi_ok) {
                (void)set_named(env, error_value, "filename", value);
            }
        }
    }
    (void)napi_throw(env, error_value);
    return NULL;
}

static int get_args(napi_env env, napi_callback_info info, size_t count, napi_value *argv)
{
    size_t argc = count;
    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok) {
        throw_generic(env, "unable to read callback arguments");
        return 0;
    }
    if (argc < count) {
        throw_type(env, "missing arguments");
        return 0;
    }
    return 1;
}

static int is_nullish(napi_env env, napi_value value)
{
    napi_valuetype type;
    if (napi_typeof(env, value, &type) != napi_ok) return 1;
    return type == napi_undefined || type == napi_null;
}

static int get_uint64(napi_env env, napi_value value, uint64_t *out)
{
    napi_valuetype type;
    if (napi_typeof(env, value, &type) != napi_ok) return 0;
    if (type == napi_bigint) {
        bool lossless = false;
        if (napi_get_value_bigint_uint64(env, value, out, &lossless) != napi_ok || !lossless) {
            throw_type(env, "value is not a non-negative uint64");
            return 0;
        }
        return 1;
    }
    if (type == napi_number) {
        double number = 0;
        if (napi_get_value_double(env, value, &number) != napi_ok) return 0;
        if (!isfinite(number) || floor(number) != number || number < 0 ||
            number > (double)CFX_SAFE_INTEGER) {
            throw_type(env, "number must be a non-negative safe integer");
            return 0;
        }
        *out = (uint64_t)number;
        return 1;
    }
    throw_type(env, "expected a bigint or number");
    return 0;
}

static char *copy_js_string(napi_env env, napi_value value, size_t *out_length)
{
    napi_valuetype type;
    size_t length = 0;
    size_t copied = 0;
    char *buffer;

    if (napi_typeof(env, value, &type) != napi_ok || type != napi_string) {
        throw_type(env, "expected a string");
        return NULL;
    }
    if (napi_get_value_string_utf8(env, value, NULL, 0, &length) != napi_ok) return NULL;
    buffer = (char *)malloc(length + 1);
    if (buffer == NULL) {
        throw_generic(env, "out of memory");
        return NULL;
    }
    if (napi_get_value_string_utf8(env, value, buffer, length + 1, &copied) != napi_ok) {
        free(buffer);
        return NULL;
    }
    buffer[copied] = '\0';
    if (out_length != NULL) *out_length = copied;
    return buffer;
}

static void finalize_instance(napi_env env, void *data, void *hint)
{
    instance_wrap *wrap = (instance_wrap *)data;
    (void)env;
    (void)hint;
    if (wrap == NULL) return;
    if (wrap->handle != NULL) (void)cfx_instance_release(wrap->handle);
    free(wrap);
}

static void finalize_options(napi_env env, void *data, void *hint)
{
    options_wrap *wrap = (options_wrap *)data;
    (void)env;
    (void)hint;
    if (wrap == NULL) return;
    if (wrap->handle != NULL) (void)cfx_parse_options_release(wrap->handle);
    free(wrap);
}

static void finalize_document(napi_env env, void *data, void *hint)
{
    document_wrap *wrap = (document_wrap *)data;
    (void)env;
    (void)hint;
    if (wrap == NULL) return;
    if (wrap->syntax != NULL) (void)cfx_syntax_document_release(wrap->syntax);
    if (wrap->config != NULL) (void)cfx_config_release(wrap->config);
    if (wrap->private_instance != NULL) (void)cfx_instance_release(wrap->private_instance);
    free(wrap->filename);
    free(wrap);
}

static int get_external(napi_env env, napi_value value, void **out)
{
    napi_valuetype type;
    if (napi_typeof(env, value, &type) != napi_ok || type != napi_external) {
        throw_type(env, "expected a native CFX handle");
        return 0;
    }
    if (napi_get_value_external(env, value, out) != napi_ok) {
        throw_generic(env, "unable to read native handle");
        return 0;
    }
    return 1;
}

static instance_wrap *get_instance(napi_env env, napi_value value)
{
    instance_wrap *wrap = NULL;
    if (!get_external(env, value, (void **)&wrap)) return NULL;
    if (wrap == NULL || wrap->handle == NULL) {
        throw_type(env, "CFX instance has been closed");
        return NULL;
    }
    return wrap;
}

static document_wrap *get_document(napi_env env, napi_value value, int require_syntax)
{
    document_wrap *wrap = NULL;
    if (!get_external(env, value, (void **)&wrap)) return NULL;
    if (wrap == NULL || (wrap->config == NULL && wrap->syntax == NULL)) {
        throw_type(env, "CFX document has been closed");
        return NULL;
    }
    if (require_syntax && wrap->syntax == NULL) {
        throw_type(env, "operation requires a syntax document");
        return NULL;
    }
    return wrap;
}

static napi_value make_snapshot(napi_env env, const cfx_value_t *value);

static napi_value make_snapshot_array(napi_env env, const cfx_value_t *value, napi_value object)
{
    napi_value items;
    uint64_t length = 0;
    uint64_t index;

    if (cfx_value_array_length(value, &length) != CFX_STATUS_OK) {
        throw_generic(env, "unable to read array length");
        return NULL;
    }
    if (napi_create_array_with_length(env, (size_t)length, &items) != napi_ok) return NULL;
    for (index = 0; index < length; ++index) {
        cfx_value_t *item = NULL;
        cfx_error_t *error = NULL;
        napi_value snapshot;
        if (cfx_value_array_at(value, index, &item, &error) != CFX_STATUS_OK) {
            return throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
        }
        snapshot = make_snapshot(env, item);
        if (snapshot == NULL) return NULL;
        if (napi_set_element(env, items, (uint32_t)index, snapshot) != napi_ok) return NULL;
    }
    if (!set_named(env, object, "items", items)) return NULL;
    return object;
}

static napi_value make_snapshot_table(napi_env env, const cfx_value_t *value, napi_value object)
{
    cfx_iterator_t *iterator = NULL;
    cfx_error_t *error = NULL;
    napi_value entries;
    uint32_t count = 0;

    if (cfx_table_iterator_create(value, &iterator, &error) != CFX_STATUS_OK) {
        return throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
    }
    if (napi_create_array(env, &entries) != napi_ok) {
        (void)cfx_iterator_destroy(iterator);
        return NULL;
    }
    for (;;) {
        const uint8_t *key = NULL;
        uint64_t key_size = 0;
        cfx_value_t *item = NULL;
        cfx_status_t status;
        napi_value entry;
        napi_value key_value;
        napi_value item_value;

        status = cfx_iterator_next(iterator, &key, &key_size, &item, &error);
        if (status == CFX_STATUS_END) break;
        if (status != CFX_STATUS_OK) {
            (void)cfx_iterator_destroy(iterator);
            return throw_cfx(env, status, error, NULL);
        }
        if (napi_create_array_with_length(env, 2, &entry) != napi_ok) {
            (void)cfx_iterator_destroy(iterator);
            return NULL;
        }
        if (napi_create_string_utf8(env, (const char *)key, (size_t)key_size,
                                    &key_value) != napi_ok) {
            (void)cfx_iterator_destroy(iterator);
            return NULL;
        }
        item_value = make_snapshot(env, item);
        if (item_value == NULL) {
            (void)cfx_iterator_destroy(iterator);
            return NULL;
        }
        if (napi_set_element(env, entry, 0, key_value) != napi_ok ||
            napi_set_element(env, entry, 1, item_value) != napi_ok ||
            napi_set_element(env, entries, count, entry) != napi_ok) {
            (void)cfx_iterator_destroy(iterator);
            return NULL;
        }
        ++count;
    }
    (void)cfx_iterator_destroy(iterator);
    if (!set_named(env, object, "entries", entries)) return NULL;
    return object;
}

static napi_value make_snapshot(napi_env env, const cfx_value_t *value)
{
    cfx_value_kind_t kind = CFX_VALUE_KIND_NULL;
    uint8_t present = 0;
    const uint8_t *assertion = NULL;
    uint64_t assertion_size = 0;
    napi_value object;
    napi_value converted;
    const char *kind_name;

    if (cfx_value_kind(value, &kind) != CFX_STATUS_OK) {
        throw_generic(env, "unable to read value kind");
        return NULL;
    }
    if (napi_create_object(env, &object) != napi_ok) return NULL;

    switch (kind) {
    case CFX_VALUE_KIND_STRING: kind_name = "string"; break;
    case CFX_VALUE_KIND_INTEGER: kind_name = "integer"; break;
    case CFX_VALUE_KIND_FLOAT: kind_name = "float"; break;
    case CFX_VALUE_KIND_BOOLEAN: kind_name = "boolean"; break;
    case CFX_VALUE_KIND_NULL: kind_name = "null"; break;
    case CFX_VALUE_KIND_ARRAY: kind_name = "array"; break;
    case CFX_VALUE_KIND_TABLE: kind_name = "table"; break;
    default:
        throw_generic(env, "unknown CFX value kind");
        return NULL;
    }
    if (napi_create_string_utf8(env, kind_name, NAPI_AUTO_LENGTH, &converted) != napi_ok ||
        !set_named(env, object, "kind", converted)) {
        return NULL;
    }

    if (cfx_value_get_assertion(value, &present, &assertion, &assertion_size) == CFX_STATUS_OK &&
        present != 0 && assertion != NULL) {
        if (napi_create_string_utf8(env, (const char *)assertion, (size_t)assertion_size,
                                    &converted) != napi_ok ||
            !set_named(env, object, "assertion", converted)) {
            return NULL;
        }
    }

    if (kind == CFX_VALUE_KIND_STRING) {
        const uint8_t *data = NULL;
        uint64_t size = 0;
        if (cfx_value_get_string(value, &data, &size) != CFX_STATUS_OK) {
            throw_generic(env, "unable to read string value");
            return NULL;
        }
        if (napi_create_string_utf8(env, data == NULL ? "" : (const char *)data, (size_t)size,
                                    &converted) != napi_ok ||
            !set_named(env, object, "value", converted)) {
            return NULL;
        }
    } else if (kind == CFX_VALUE_KIND_INTEGER) {
        int64_t integer = 0;
        if (cfx_value_get_integer(value, &integer) != CFX_STATUS_OK) {
            throw_generic(env, "unable to read integer value");
            return NULL;
        }
        if (napi_create_bigint_int64(env, integer, &converted) != napi_ok ||
            !set_named(env, object, "value", converted)) {
            return NULL;
        }
    } else if (kind == CFX_VALUE_KIND_FLOAT) {
        uint64_t bits = 0;
        double number = 0;
        if (cfx_value_get_float_bits(value, &bits) != CFX_STATUS_OK) {
            throw_generic(env, "unable to read float value");
            return NULL;
        }
        memcpy(&number, &bits, sizeof(number));
        if (napi_create_bigint_uint64(env, bits, &converted) != napi_ok ||
            !set_named(env, object, "floatBits", converted)) {
            return NULL;
        }
        if (napi_create_double(env, number, &converted) != napi_ok ||
            !set_named(env, object, "value", converted)) {
            return NULL;
        }
    } else if (kind == CFX_VALUE_KIND_BOOLEAN) {
        uint8_t boolean = 0;
        if (cfx_value_get_boolean(value, &boolean) != CFX_STATUS_OK) {
            throw_generic(env, "unable to read boolean value");
            return NULL;
        }
        if (napi_get_boolean(env, boolean != 0, &converted) != napi_ok ||
            !set_named(env, object, "value", converted)) {
            return NULL;
        }
    } else if (kind == CFX_VALUE_KIND_ARRAY) {
        return make_snapshot_array(env, value, object);
    } else if (kind == CFX_VALUE_KIND_TABLE) {
        return make_snapshot_table(env, value, object);
    }
    return object;
}

static cfx_value_builder_t *build_builder(napi_env env, cfx_instance_t *instance,
                                          napi_value snapshot)
{
    char kind[16];
    size_t kind_length = 0;
    napi_value property;
    napi_valuetype type;
    cfx_value_kind_t value_kind = CFX_VALUE_KIND_NULL;
    cfx_value_builder_t *builder = NULL;
    cfx_error_t *error = NULL;

    if (napi_typeof(env, snapshot, &type) != napi_ok || type != napi_object) {
        throw_type(env, "value snapshot must be an object");
        return NULL;
    }
    if (napi_get_named_property(env, snapshot, "kind", &property) != napi_ok ||
        napi_typeof(env, property, &type) != napi_ok || type != napi_string) {
        throw_type(env, "value snapshot is missing a string kind");
        return NULL;
    }
    if (napi_get_value_string_utf8(env, property, kind, sizeof(kind), &kind_length) != napi_ok) {
        return NULL;
    }
    (void)kind_length;

    if (strcmp(kind, "string") == 0) value_kind = CFX_VALUE_KIND_STRING;
    else if (strcmp(kind, "integer") == 0) value_kind = CFX_VALUE_KIND_INTEGER;
    else if (strcmp(kind, "float") == 0) value_kind = CFX_VALUE_KIND_FLOAT;
    else if (strcmp(kind, "boolean") == 0) value_kind = CFX_VALUE_KIND_BOOLEAN;
    else if (strcmp(kind, "null") == 0) value_kind = CFX_VALUE_KIND_NULL;
    else if (strcmp(kind, "array") == 0) value_kind = CFX_VALUE_KIND_ARRAY;
    else if (strcmp(kind, "table") == 0) value_kind = CFX_VALUE_KIND_TABLE;
    else {
        throw_type(env, "unknown value kind");
        return NULL;
    }

    if (cfx_value_builder_create(instance, value_kind, &builder, &error) != CFX_STATUS_OK) {
        (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
        return NULL;
    }

    if (value_kind == CFX_VALUE_KIND_STRING) {
        char *text = NULL;
        size_t length = 0;
        if (napi_get_named_property(env, snapshot, "value", &property) != napi_ok) goto fail;
        text = copy_js_string(env, property, &length);
        if (text == NULL) goto fail;
        if (cfx_value_builder_set_string(builder, (const uint8_t *)text, (uint64_t)length,
                                         &error) != CFX_STATUS_OK) {
            free(text);
            (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
            goto fail;
        }
        free(text);
    } else if (value_kind == CFX_VALUE_KIND_INTEGER) {
        int64_t integer = 0;
        bool lossless = false;
        if (napi_get_named_property(env, snapshot, "value", &property) != napi_ok) goto fail;
        if (napi_get_value_bigint_int64(env, property, &integer, &lossless) != napi_ok ||
            !lossless) {
            throw_type(env, "integer value must be an exact int64 bigint");
            goto fail;
        }
        if (cfx_value_builder_set_integer(builder, integer, &error) != CFX_STATUS_OK) {
            (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
            goto fail;
        }
    } else if (value_kind == CFX_VALUE_KIND_FLOAT) {
        uint64_t bits = 0;
        bool lossless = false;
        if (napi_get_named_property(env, snapshot, "floatBits", &property) != napi_ok) goto fail;
        if (napi_get_value_bigint_uint64(env, property, &bits, &lossless) != napi_ok ||
            !lossless) {
            throw_type(env, "floatBits must be an exact uint64 bigint");
            goto fail;
        }
        if (cfx_value_builder_set_float_bits(builder, bits, &error) != CFX_STATUS_OK) {
            (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
            goto fail;
        }
    } else if (value_kind == CFX_VALUE_KIND_BOOLEAN) {
        bool boolean = false;
        if (napi_get_named_property(env, snapshot, "value", &property) != napi_ok) goto fail;
        if (napi_get_value_bool(env, property, &boolean) != napi_ok) {
            throw_type(env, "boolean value must be a boolean");
            goto fail;
        }
        if (cfx_value_builder_set_boolean(builder, (uint8_t)(boolean ? 1 : 0), &error) !=
            CFX_STATUS_OK) {
            (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
            goto fail;
        }
    } else if (value_kind == CFX_VALUE_KIND_ARRAY) {
        napi_value items;
        uint32_t length = 0;
        uint32_t index;
        bool is_array = false;
        if (napi_get_named_property(env, snapshot, "items", &property) != napi_ok) goto fail;
        if (napi_is_array(env, property, &is_array) != napi_ok || !is_array) {
            throw_type(env, "array value must provide items");
            goto fail;
        }
        if (napi_get_array_length(env, property, &length) != napi_ok) goto fail;
        items = property;
        for (index = 0; index < length; ++index) {
            napi_value element;
            cfx_value_builder_t *child;
            if (napi_get_element(env, items, index, &element) != napi_ok) goto fail;
            child = build_builder(env, instance, element);
            if (child == NULL) goto fail;
            if (cfx_value_builder_array_append(builder, child, &error) != CFX_STATUS_OK) {
                (void)cfx_value_builder_release(child);
                (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
                goto fail;
            }
            (void)cfx_value_builder_release(child);
        }
    } else if (value_kind == CFX_VALUE_KIND_TABLE) {
        napi_value entries;
        uint32_t length = 0;
        uint32_t index;
        bool is_array = false;
        if (napi_get_named_property(env, snapshot, "entries", &property) != napi_ok) goto fail;
        if (napi_is_array(env, property, &is_array) != napi_ok || !is_array) {
            throw_type(env, "table value must provide entries");
            goto fail;
        }
        if (napi_get_array_length(env, property, &length) != napi_ok) goto fail;
        entries = property;
        for (index = 0; index < length; ++index) {
            napi_value entry;
            napi_value key_value;
            char *key = NULL;
            size_t key_length = 0;
            cfx_value_builder_t *child;
            if (napi_get_element(env, entries, index, &entry) != napi_ok) goto fail;
            if (napi_get_element(env, entry, 0, &key_value) != napi_ok) goto fail;
            key = copy_js_string(env, key_value, &key_length);
            if (key == NULL) goto fail;
            if (napi_get_element(env, entry, 1, &key_value) != napi_ok) {
                free(key);
                goto fail;
            }
            child = build_builder(env, instance, key_value);
            if (child == NULL) {
                free(key);
                goto fail;
            }
            if (cfx_value_builder_table_set(builder, (const uint8_t *)key,
                                            (uint64_t)key_length, child, &error) != CFX_STATUS_OK) {
                free(key);
                (void)cfx_value_builder_release(child);
                (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
                goto fail;
            }
            free(key);
            (void)cfx_value_builder_release(child);
        }
    }
    return builder;

fail:
    if (builder != NULL) (void)cfx_value_builder_release(builder);
    return NULL;
}

static cfx_path_t *build_path(napi_env env, cfx_instance_t *instance, napi_value components)
{
    bool is_array = false;
    uint32_t count = 0;
    uint32_t index;
    char **parts = NULL;
    uint64_t *sizes = NULL;
    cfx_path_t *path = NULL;
    cfx_error_t *error = NULL;

    if (napi_is_array(env, components, &is_array) != napi_ok || !is_array) {
        throw_type(env, "path must be an array of strings");
        return NULL;
    }
    if (napi_get_array_length(env, components, &count) != napi_ok) return NULL;
    if (count > 0) {
        parts = (char **)calloc((size_t)count, sizeof(char *));
        sizes = (uint64_t *)calloc((size_t)count, sizeof(uint64_t));
        if (parts == NULL || sizes == NULL) {
            free(parts);
            free(sizes);
            throw_generic(env, "out of memory");
            return NULL;
        }
    }
    for (index = 0; index < count; ++index) {
        napi_value element;
        size_t length = 0;
        if (napi_get_element(env, components, index, &element) != napi_ok) goto fail;
        parts[index] = copy_js_string(env, element, &length);
        if (parts[index] == NULL) goto fail;
        sizes[index] = (uint64_t)length;
    }
    if (cfx_path_create(instance, (const uint8_t *const *)parts, sizes, (uint64_t)count,
                        &path, &error) != CFX_STATUS_OK) {
        (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
        goto fail;
    }
    for (index = 0; index < count; ++index) free(parts[index]);
    free(parts);
    free(sizes);
    return path;

fail:
    if (parts != NULL) {
        for (index = 0; index < count; ++index) free(parts[index]);
    }
    free(parts);
    free(sizes);
    return NULL;
}

static napi_value make_undefined(napi_env env)
{
    napi_value value;
    if (napi_get_undefined(env, &value) != napi_ok) return NULL;
    return value;
}

static napi_value AbiVersion(napi_env env, napi_callback_info info)
{
    napi_value result;
    (void)info;
    if (napi_create_uint32(env, cfx_abi_version(), &result) != napi_ok) return NULL;
    return result;
}

static napi_value Version(napi_env env, napi_callback_info info)
{
    napi_value result;
    (void)info;
    if (napi_create_string_utf8(env, cfx_version_string(), NAPI_AUTO_LENGTH, &result) != napi_ok) {
        return NULL;
    }
    return result;
}

static napi_value InstanceCreate(napi_env env, napi_callback_info info)
{
    size_t argc = 1;
    napi_value argv[1];
    uint64_t requested = CFX_ABI_VERSION;
    cfx_instance_t *handle = NULL;
    cfx_error_t *error = NULL;
    instance_wrap *wrap;
    napi_value external;
    cfx_status_t status;

    if (napi_get_cb_info(env, info, &argc, argv, NULL, NULL) != napi_ok) {
        throw_generic(env, "unable to read callback arguments");
        return NULL;
    }
    if (argc > 0 && !is_nullish(env, argv[0])) {
        if (!get_uint64(env, argv[0], &requested)) return NULL;
        if (requested > UINT32_MAX) {
            throw_type(env, "requested ABI version must fit in uint32");
            return NULL;
        }
    }
    status = cfx_instance_create((uint32_t)requested, NULL, NULL, NULL, &handle, &error);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, NULL);
    wrap = (instance_wrap *)calloc(1, sizeof(*wrap));
    if (wrap == NULL) {
        (void)cfx_instance_release(handle);
        throw_generic(env, "out of memory");
        return NULL;
    }
    wrap->handle = handle;
    if (napi_create_external(env, wrap, finalize_instance, NULL, &external) != napi_ok) {
        (void)cfx_instance_release(handle);
        free(wrap);
        return NULL;
    }
    return external;
}

static napi_value InstanceRelease(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    instance_wrap *wrap;
    cfx_status_t status;
    if (!get_args(env, info, 1, argv)) return NULL;
    if (!get_external(env, argv[0], (void **)&wrap)) return NULL;
    if (wrap == NULL || wrap->handle == NULL) return make_undefined(env);
    status = cfx_instance_release(wrap->handle);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, NULL);
    wrap->handle = NULL;
    return make_undefined(env);
}

static napi_value OptionsCreate(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    instance_wrap *instance;
    cfx_parse_options_t *handle = NULL;
    cfx_error_t *error = NULL;
    options_wrap *wrap;
    napi_value external;
    cfx_status_t status;

    if (!get_args(env, info, 1, argv)) return NULL;
    instance = get_instance(env, argv[0]);
    if (instance == NULL) return NULL;
    status = cfx_parse_options_create(instance->handle, &handle, &error);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, NULL);
    wrap = (options_wrap *)calloc(1, sizeof(*wrap));
    if (wrap == NULL) {
        (void)cfx_parse_options_release(handle);
        throw_generic(env, "out of memory");
        return NULL;
    }
    wrap->handle = handle;
    if (napi_create_external(env, wrap, finalize_options, NULL, &external) != napi_ok) {
        (void)cfx_parse_options_release(handle);
        free(wrap);
        return NULL;
    }
    return external;
}

static napi_value OptionsSetLimit(napi_env env, napi_callback_info info)
{
    napi_value argv[3];
    options_wrap *options;
    uint64_t dimension = 0;
    uint64_t limit = 0;
    cfx_error_t *error = NULL;
    cfx_status_t status;

    if (!get_args(env, info, 3, argv)) return NULL;
    if (!get_external(env, argv[0], (void **)&options)) return NULL;
    if (options == NULL || options->handle == NULL) {
        throw_type(env, "CFX parse options have been closed");
        return NULL;
    }
    if (!get_uint64(env, argv[1], &dimension)) return NULL;
    if (!get_uint64(env, argv[2], &limit)) return NULL;
    if (dimension > UINT32_MAX) {
        throw_type(env, "limit dimension must fit in uint32");
        return NULL;
    }
    status = cfx_parse_options_set_limit(options->handle, (uint32_t)dimension, limit, &error);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, NULL);
    return make_undefined(env);
}

static napi_value OptionsRelease(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    options_wrap *options;
    cfx_status_t status;
    if (!get_args(env, info, 1, argv)) return NULL;
    if (!get_external(env, argv[0], (void **)&options)) return NULL;
    if (options == NULL || options->handle == NULL) return make_undefined(env);
    status = cfx_parse_options_release(options->handle);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, NULL);
    options->handle = NULL;
    return make_undefined(env);
}

static int make_options(napi_env env, cfx_instance_t *instance, napi_value limits,
                        cfx_parse_options_t **out)
{
    bool is_array = false;
    uint32_t count = 0;
    uint32_t index;
    cfx_parse_options_t *options = NULL;
    cfx_error_t *error = NULL;

    *out = NULL;
    if (is_nullish(env, limits)) return 1;
    if (napi_is_array(env, limits, &is_array) != napi_ok || !is_array) {
        throw_type(env, "limits must be an array of [dimension, limit] pairs");
        return 0;
    }
    if (napi_get_array_length(env, limits, &count) != napi_ok) return 0;
    if (cfx_parse_options_create(instance, &options, &error) != CFX_STATUS_OK) {
        (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
        return 0;
    }
    for (index = 0; index < count; ++index) {
        napi_value pair;
        napi_value dimension_value;
        napi_value limit_value;
        bool pair_is_array = false;
        uint64_t dimension = 0;
        uint64_t limit = 0;

        if (napi_get_element(env, limits, index, &pair) != napi_ok ||
            napi_is_array(env, pair, &pair_is_array) != napi_ok || !pair_is_array) {
            (void)cfx_parse_options_release(options);
            throw_type(env, "each limit must be a [dimension, limit] pair");
            return 0;
        }
        if (napi_get_element(env, pair, 0, &dimension_value) != napi_ok ||
            napi_get_element(env, pair, 1, &limit_value) != napi_ok) {
            (void)cfx_parse_options_release(options);
            return 0;
        }
        if (!get_uint64(env, dimension_value, &dimension) ||
            !get_uint64(env, limit_value, &limit)) {
            (void)cfx_parse_options_release(options);
            return 0;
        }
        if (dimension > UINT32_MAX) {
            (void)cfx_parse_options_release(options);
            throw_type(env, "limit dimension must fit in uint32");
            return 0;
        }
        if (cfx_parse_options_set_limit(options, (uint32_t)dimension, limit, &error) !=
            CFX_STATUS_OK) {
            (void)cfx_parse_options_release(options);
            (void)throw_cfx(env, CFX_STATUS_INVALID_ARGUMENT, error, NULL);
            return 0;
        }
    }
    *out = options;
    return 1;
}

static napi_value parse_common(napi_env env, napi_callback_info info, int syntax, int from_file)
{
    napi_value argv[4];
    instance_wrap *instance_value = NULL;
    cfx_instance_t *instance = NULL;
    cfx_instance_t *private_instance = NULL;
    cfx_parse_options_t *options = NULL;
    uint64_t mode = 0;
    const uint8_t *data = NULL;
    size_t data_size = 0;
    void *owned_data = NULL;
    char *filename = NULL;
    char *stored_filename = NULL;
    cfx_config_t *config = NULL;
    cfx_syntax_document_t *document = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    document_wrap *wrap;
    napi_value external;
    napi_value result;

    if (!get_args(env, info, 4, argv)) return NULL;
    if (!is_nullish(env, argv[0])) {
        instance_value = get_instance(env, argv[0]);
        if (instance_value == NULL) return NULL;
        instance = instance_value->handle;
    }
    if (!get_uint64(env, argv[1], &mode)) return NULL;
    if (mode > UINT32_MAX) {
        throw_type(env, "mode must fit in uint32");
        return NULL;
    }

    if (from_file) {
        filename = copy_js_string(env, argv[2], NULL);
        if (filename == NULL) return NULL;
    } else {
        napi_valuetype type;
        bool is_buffer = false;
        bool is_typedarray = false;
        if (napi_typeof(env, argv[2], &type) != napi_ok) return NULL;
        if (type == napi_string) {
            size_t length = 0;
            owned_data = copy_js_string(env, argv[2], &length);
            if (owned_data == NULL) return NULL;
            data = (const uint8_t *)owned_data;
            data_size = length;
        } else if (napi_is_buffer(env, argv[2], &is_buffer) == napi_ok && is_buffer) {
            if (napi_get_buffer_info(env, argv[2], (void **)&data, &data_size) != napi_ok) {
                return NULL;
            }
        } else if (napi_is_typedarray(env, argv[2], &is_typedarray) == napi_ok &&
                   is_typedarray) {
            napi_typedarray_type array_type;
            size_t length = 0;
            void *raw = NULL;
            if (napi_get_typedarray_info(env, argv[2], &array_type, &length, &raw, NULL,
                                         NULL) != napi_ok ||
                array_type != napi_uint8_array) {
                throw_type(env, "data must be a Buffer, Uint8Array, or string");
                return NULL;
            }
            data = (const uint8_t *)raw;
            data_size = length;
        } else {
            throw_type(env, "data must be a Buffer, Uint8Array, or string");
            return NULL;
        }
    }

    if (instance == NULL) {
        status = cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &private_instance, &error);
        if (status != CFX_STATUS_OK) {
            free(owned_data);
            free(filename);
            return throw_cfx(env, status, error, NULL);
        }
        instance = private_instance;
    }

    if (!make_options(env, instance, argv[3], &options)) {
        if (private_instance != NULL) (void)cfx_instance_release(private_instance);
        free(owned_data);
        free(filename);
        return NULL;
    }

    if (from_file) {
        if (syntax) {
            status = cfx_parse_syntax_file(instance, (cfx_mode_t)mode, filename, options,
                                           &document, &error);
        } else {
            status = cfx_parse_file(instance, (cfx_mode_t)mode, filename, options,
                                    &config, &error);
        }
    } else if (syntax) {
        status = cfx_parse_syntax_bytes(instance, (cfx_mode_t)mode, data, (uint64_t)data_size,
                                        options, &document, &error);
    } else {
        status = cfx_parse_bytes(instance, (cfx_mode_t)mode, data, (uint64_t)data_size,
                                 options, &config, &error);
    }
    if (options != NULL) (void)cfx_parse_options_release(options);
    free(owned_data);
    if (status != CFX_STATUS_OK) {
        if (private_instance != NULL) (void)cfx_instance_release(private_instance);
        result = throw_cfx(env, status, error, filename);
        free(filename);
        return result;
    }
    if (filename != NULL) {
        stored_filename = duplicate_string(filename);
        free(filename);
    }

    wrap = (document_wrap *)calloc(1, sizeof(*wrap));
    if (wrap == NULL) {
        if (document != NULL) (void)cfx_syntax_document_release(document);
        if (config != NULL) (void)cfx_config_release(config);
        if (private_instance != NULL) (void)cfx_instance_release(private_instance);
        free(stored_filename);
        throw_generic(env, "out of memory");
        return NULL;
    }
    wrap->instance = instance;
    wrap->config = config;
    wrap->syntax = document;
    wrap->private_instance = private_instance;
    wrap->filename = stored_filename;
    if (napi_create_external(env, wrap, finalize_document, NULL, &external) != napi_ok) {
        if (document != NULL) (void)cfx_syntax_document_release(document);
        if (config != NULL) (void)cfx_config_release(config);
        if (private_instance != NULL) (void)cfx_instance_release(private_instance);
        free(stored_filename);
        free(wrap);
        return NULL;
    }
    return external;
}
static napi_value ParseBytes(napi_env env, napi_callback_info info)
{
    return parse_common(env, info, 0, 0);
}

static napi_value ParseSyntaxBytes(napi_env env, napi_callback_info info)
{
    return parse_common(env, info, 1, 0);
}

static napi_value ParseFile(napi_env env, napi_callback_info info)
{
    return parse_common(env, info, 0, 1);
}

static napi_value ParseSyntaxFile(napi_env env, napi_callback_info info)
{
    return parse_common(env, info, 1, 1);
}

static napi_value DocumentRelease(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    document_wrap *document;
    cfx_status_t status = CFX_STATUS_OK;
    if (!get_args(env, info, 1, argv)) return NULL;
    if (!get_external(env, argv[0], (void **)&document)) return NULL;
    if (document == NULL) return make_undefined(env);
    if (document->syntax != NULL) {
        status = cfx_syntax_document_release(document->syntax);
        if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, NULL);
        document->syntax = NULL;
    }
    if (document->config != NULL) {
        status = cfx_config_release(document->config);
        if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, NULL);
        document->config = NULL;
    }
    if (document->private_instance != NULL) {
        (void)cfx_instance_release(document->private_instance);
        document->private_instance = NULL;
    }
    document->instance = NULL;
    return make_undefined(env);
}

static napi_value DocumentMode(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    document_wrap *document;
    cfx_mode_t mode = CFX_MODE_AUTO;
    cfx_status_t status;
    napi_value result;
    if (!get_args(env, info, 1, argv)) return NULL;
    document = get_document(env, argv[0], 0);
    if (document == NULL) return NULL;
    status = document->syntax != NULL
        ? cfx_syntax_document_mode(document->syntax, &mode)
        : cfx_config_mode(document->config, &mode);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, document->filename);
    if (napi_create_uint32(env, (uint32_t)mode, &result) != napi_ok) return NULL;
    return result;
}

static napi_value DocumentRevision(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    document_wrap *document;
    uint64_t revision = 0;
    napi_value result;
    if (!get_args(env, info, 1, argv)) return NULL;
    document = get_document(env, argv[0], 1);
    if (document == NULL) return NULL;
    if (cfx_syntax_document_revision(document->syntax, &revision) != CFX_STATUS_OK) {
        throw_generic(env, "unable to read document revision");
        return NULL;
    }
    if (!make_uint64(env, revision, &result)) return NULL;
    return result;
}

static napi_value DocumentRoot(napi_env env, napi_callback_info info)
{
    napi_value argv[1];
    document_wrap *document;
    cfx_value_t *value = NULL;
    cfx_status_t status;
    if (!get_args(env, info, 1, argv)) return NULL;
    document = get_document(env, argv[0], 0);
    if (document == NULL) return NULL;
    status = document->syntax != NULL
        ? cfx_syntax_document_root(document->syntax, &value)
        : cfx_config_root(document->config, &value);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, NULL, document->filename);
    return make_snapshot(env, value);
}

static napi_value DocumentLookup(napi_env env, napi_callback_info info)
{
    napi_value argv[2];
    document_wrap *document;
    cfx_path_t *path;
    cfx_value_t *value = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    napi_value result;
    if (!get_args(env, info, 2, argv)) return NULL;
    document = get_document(env, argv[0], 0);
    if (document == NULL) return NULL;
    path = build_path(env, document->instance, argv[1]);
    if (path == NULL) return NULL;
    status = document->syntax != NULL
        ? cfx_syntax_document_lookup(document->syntax, path, &value, &error)
        : cfx_config_lookup(document->config, path, &value, &error);
    (void)cfx_path_release(path);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    result = make_snapshot(env, value);
    return result;
}

static napi_value buffer_to_string(napi_env env, cfx_buffer_t *buffer)
{
    const uint8_t *data = NULL;
    uint64_t size = 0;
    napi_value result;
    if (cfx_buffer_data(buffer, &data, &size) != CFX_STATUS_OK) {
        throw_generic(env, "unable to read serialized bytes");
        return NULL;
    }
    if (napi_create_string_utf8(env, data == NULL ? "" : (const char *)data, (size_t)size,
                                &result) != napi_ok) {
        return NULL;
    }
    return result;
}

static napi_value DocumentEncode(napi_env env, napi_callback_info info, int render)
{
    napi_value argv[1];
    document_wrap *document;
    cfx_buffer_t *buffer = NULL;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    napi_value result;
    if (!get_args(env, info, 1, argv)) return NULL;
    document = get_document(env, argv[0], render ? 1 : 0);
    if (document == NULL) return NULL;
    if (document->syntax != NULL) {
        if (render) {
            status = cfx_syntax_document_render_to_buffer(document->syntax, &buffer, &error);
        } else {
            status = cfx_syntax_document_encode_to_buffer(document->syntax, &buffer, &error);
        }
    } else {
        status = cfx_config_encode_to_buffer(document->config, &buffer, &error);
    }
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    result = buffer_to_string(env, buffer);
    (void)cfx_buffer_release(buffer);
    return result;
}

static napi_value DocumentEncodeCanonical(napi_env env, napi_callback_info info)
{
    return DocumentEncode(env, info, 0);
}

static napi_value DocumentRender(napi_env env, napi_callback_info info)
{
    return DocumentEncode(env, info, 1);
}

static napi_value EditWithBuilder(napi_env env, napi_callback_info info,
                                  cfx_status_t (*edit)(cfx_syntax_document_t *,
                                                       const cfx_path_t *,
                                                       const cfx_value_builder_t *,
                                                       uint64_t, cfx_error_t **))
{
    napi_value argv[4];
    document_wrap *document;
    cfx_path_t *path = NULL;
    cfx_value_builder_t *builder = NULL;
    uint64_t revision = 0;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    napi_value result;

    if (!get_args(env, info, 4, argv)) return NULL;
    document = get_document(env, argv[0], 1);
    if (document == NULL) return NULL;
    if (!get_uint64(env, argv[2], &revision)) return NULL;
    path = build_path(env, document->instance, argv[1]);
    if (path == NULL) return NULL;
    builder = build_builder(env, document->instance, argv[3]);
    if (builder == NULL) {
        (void)cfx_path_release(path);
        return NULL;
    }
    status = edit(document->syntax, path, builder, revision, &error);
    (void)cfx_value_builder_release(builder);
    (void)cfx_path_release(path);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    result = make_undefined(env);
    return result;
}

static cfx_status_t edit_replace_scalar(cfx_syntax_document_t *document,
                                        const cfx_path_t *path,
                                        const cfx_value_builder_t *builder,
                                        uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_replace_scalar(document, path, builder, revision, error);
}

static cfx_status_t edit_insert_assignment(cfx_syntax_document_t *document,
                                           const cfx_path_t *path,
                                           const cfx_value_builder_t *builder,
                                           uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_insert_assignment(document, path, builder, revision, error);
}

static cfx_status_t edit_append_array(cfx_syntax_document_t *document,
                                      const cfx_path_t *path,
                                      const cfx_value_builder_t *builder,
                                      uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_append_array_element(document, path, builder, revision, error);
}

static cfx_status_t edit_append_table_entry(cfx_syntax_document_t *document,
                                            const cfx_path_t *path,
                                            const cfx_value_builder_t *builder,
                                            uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_append_array_table_entry(document, path, builder, revision,
                                                        error);
}

static napi_value ReplaceScalar(napi_env env, napi_callback_info info)
{
    return EditWithBuilder(env, info, edit_replace_scalar);
}

static napi_value InsertAssignment(napi_env env, napi_callback_info info)
{
    return EditWithBuilder(env, info, edit_insert_assignment);
}

static napi_value AppendArrayElement(napi_env env, napi_callback_info info)
{
    return EditWithBuilder(env, info, edit_append_array);
}

static napi_value AppendArrayTableEntry(napi_env env, napi_callback_info info)
{
    return EditWithBuilder(env, info, edit_append_table_entry);
}

static napi_value EditSimple(napi_env env, napi_callback_info info,
                             cfx_status_t (*edit)(cfx_syntax_document_t *,
                                                  const cfx_path_t *, uint64_t,
                                                  cfx_error_t **))
{
    napi_value argv[3];
    document_wrap *document;
    cfx_path_t *path = NULL;
    uint64_t revision = 0;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    if (!get_args(env, info, 3, argv)) return NULL;
    document = get_document(env, argv[0], 1);
    if (document == NULL) return NULL;
    if (!get_uint64(env, argv[2], &revision)) return NULL;
    path = build_path(env, document->instance, argv[1]);
    if (path == NULL) return NULL;
    status = edit(document->syntax, path, revision, &error);
    (void)cfx_path_release(path);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    return make_undefined(env);
}

static cfx_status_t edit_remove_assignment(cfx_syntax_document_t *document,
                                           const cfx_path_t *path, uint64_t revision,
                                           cfx_error_t **error)
{
    return cfx_syntax_document_remove_assignment(document, path, revision, error);
}

static cfx_status_t edit_create_section(cfx_syntax_document_t *document,
                                        const cfx_path_t *path, uint64_t revision,
                                        cfx_error_t **error)
{
    return cfx_syntax_document_create_section(document, path, revision, error);
}

static cfx_status_t edit_remove_section(cfx_syntax_document_t *document,
                                        const cfx_path_t *path, uint64_t revision,
                                        cfx_error_t **error)
{
    return cfx_syntax_document_remove_section(document, path, revision, error);
}

static cfx_status_t edit_remove_assertion(cfx_syntax_document_t *document,
                                          const cfx_path_t *path, uint64_t revision,
                                          cfx_error_t **error)
{
    return cfx_syntax_document_remove_assertion(document, path, revision, error);
}

static napi_value RemoveAssignment(napi_env env, napi_callback_info info)
{
    return EditSimple(env, info, edit_remove_assignment);
}

static napi_value CreateSection(napi_env env, napi_callback_info info)
{
    return EditSimple(env, info, edit_create_section);
}

static napi_value RemoveSection(napi_env env, napi_callback_info info)
{
    return EditSimple(env, info, edit_remove_section);
}

static napi_value RemoveAssertion(napi_env env, napi_callback_info info)
{
    return EditSimple(env, info, edit_remove_assertion);
}

static napi_value EditWithIndex(napi_env env, napi_callback_info info,
                                cfx_status_t (*edit)(cfx_syntax_document_t *,
                                                     const cfx_path_t *, uint64_t,
                                                     uint64_t, cfx_error_t **))
{
    napi_value argv[4];
    document_wrap *document;
    cfx_path_t *path = NULL;
    uint64_t index = 0;
    uint64_t revision = 0;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    if (!get_args(env, info, 4, argv)) return NULL;
    document = get_document(env, argv[0], 1);
    if (document == NULL) return NULL;
    if (!get_uint64(env, argv[2], &index)) return NULL;
    if (!get_uint64(env, argv[3], &revision)) return NULL;
    path = build_path(env, document->instance, argv[1]);
    if (path == NULL) return NULL;
    status = edit(document->syntax, path, index, revision, &error);
    (void)cfx_path_release(path);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    return make_undefined(env);
}

static cfx_status_t edit_remove_array_element(cfx_syntax_document_t *document,
                                              const cfx_path_t *path, uint64_t index,
                                              uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_remove_array_element(document, path, index, revision, error);
}

static cfx_status_t edit_remove_array_table_entry(cfx_syntax_document_t *document,
                                                  const cfx_path_t *path, uint64_t index,
                                                  uint64_t revision, cfx_error_t **error)
{
    return cfx_syntax_document_remove_array_table_entry(document, path, index, revision, error);
}

static napi_value RemoveArrayElement(napi_env env, napi_callback_info info)
{
    return EditWithIndex(env, info, edit_remove_array_element);
}

static napi_value RemoveArrayTableEntry(napi_env env, napi_callback_info info)
{
    return EditWithIndex(env, info, edit_remove_array_table_entry);
}

static napi_value SetAssertion(napi_env env, napi_callback_info info)
{
    napi_value argv[4];
    document_wrap *document;
    cfx_path_t *path = NULL;
    char *name = NULL;
    size_t name_length = 0;
    uint64_t revision = 0;
    cfx_error_t *error = NULL;
    cfx_status_t status;
    if (!get_args(env, info, 4, argv)) return NULL;
    document = get_document(env, argv[0], 1);
    if (document == NULL) return NULL;
    name = copy_js_string(env, argv[2], &name_length);
    if (name == NULL) return NULL;
    if (!get_uint64(env, argv[3], &revision)) {
        free(name);
        return NULL;
    }
    path = build_path(env, document->instance, argv[1]);
    if (path == NULL) {
        free(name);
        return NULL;
    }
    status = cfx_syntax_document_set_assertion(document->syntax, path,
                                                (const uint8_t *)name,
                                                (uint64_t)name_length, revision, &error);
    free(name);
    (void)cfx_path_release(path);
    if (status != CFX_STATUS_OK) return throw_cfx(env, status, error, document->filename);
    return make_undefined(env);
}

static int export_function(napi_env env, napi_value exports, const char *name,
                           napi_callback callback)
{
    napi_value function;
    if (napi_create_function(env, name, NAPI_AUTO_LENGTH, callback, NULL, &function) != napi_ok) {
        return 0;
    }
    return napi_set_named_property(env, exports, name, function) == napi_ok;
}

NAPI_MODULE_INIT()
{
    if (!export_function(env, exports, "abiVersion", AbiVersion) ||
        !export_function(env, exports, "version", Version) ||
        !export_function(env, exports, "instanceCreate", InstanceCreate) ||
        !export_function(env, exports, "instanceRelease", InstanceRelease) ||
        !export_function(env, exports, "optionsCreate", OptionsCreate) ||
        !export_function(env, exports, "optionsSetLimit", OptionsSetLimit) ||
        !export_function(env, exports, "optionsRelease", OptionsRelease) ||
        !export_function(env, exports, "parseBytes", ParseBytes) ||
        !export_function(env, exports, "parseSyntaxBytes", ParseSyntaxBytes) ||
        !export_function(env, exports, "parseFile", ParseFile) ||
        !export_function(env, exports, "parseSyntaxFile", ParseSyntaxFile) ||
        !export_function(env, exports, "documentRelease", DocumentRelease) ||
        !export_function(env, exports, "documentMode", DocumentMode) ||
        !export_function(env, exports, "documentRevision", DocumentRevision) ||
        !export_function(env, exports, "documentRoot", DocumentRoot) ||
        !export_function(env, exports, "documentLookup", DocumentLookup) ||
        !export_function(env, exports, "documentEncode", DocumentEncodeCanonical) ||
        !export_function(env, exports, "documentRender", DocumentRender) ||
        !export_function(env, exports, "replaceScalar", ReplaceScalar) ||
        !export_function(env, exports, "insertAssignment", InsertAssignment) ||
        !export_function(env, exports, "removeAssignment", RemoveAssignment) ||
        !export_function(env, exports, "createSection", CreateSection) ||
        !export_function(env, exports, "removeSection", RemoveSection) ||
        !export_function(env, exports, "appendArrayElement", AppendArrayElement) ||
        !export_function(env, exports, "removeArrayElement", RemoveArrayElement) ||
        !export_function(env, exports, "appendArrayTableEntry", AppendArrayTableEntry) ||
        !export_function(env, exports, "removeArrayTableEntry", RemoveArrayTableEntry) ||
        !export_function(env, exports, "setAssertion", SetAssertion) ||
        !export_function(env, exports, "removeAssertion", RemoveAssertion)) {
        return NULL;
    }
    return exports;
}
