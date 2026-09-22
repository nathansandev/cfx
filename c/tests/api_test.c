#include <assert.h>
#include <stdint.h>
#include <string.h>

#include "cfx.h"

static cfx_path_t *path(cfx_instance_t *instance, const uint8_t *const *parts,
                        const uint64_t *sizes, uint64_t count) {
    cfx_path_t *result = NULL;
    assert(cfx_path_create(instance, parts, sizes, count, &result, NULL) == CFX_STATUS_OK);
    return result;
}

static int contains(const uint8_t *data, uint64_t size, const char *needle) {
    uint64_t length = (uint64_t)strlen(needle);
    if (length > size) return 0;
    for (uint64_t i = 0; i + length <= size; ++i)
        if (memcmp(data + i, needle, (size_t)length) == 0) return 1;
    return 0;
}

int main(void) {
    cfx_instance_t *instance = NULL;
    assert(cfx_abi_version() == CFX_ABI_VERSION);
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) ==
           CFX_STATUS_OK);

    const uint8_t source[] =
        "# keep this comment\n"
        "name = \"edge\"\n"
        "[server]\n"
        "port = 8080\n"
        "tags = [\"a\", \"b\"]\n";
    cfx_parse_options_t *options = NULL;
    assert(cfx_parse_options_create(instance, &options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_layer(options, CFX_DOCUMENT_LAYER_LOSSLESS, NULL) ==
           CFX_STATUS_OK);
    cfx_document_t *document = NULL;
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, options,
                           &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);

    const uint8_t server[] = "server";
    const uint8_t port[] = "port";
    const uint8_t *server_parts[] = {server, port};
    const uint64_t server_sizes[] = {6, 4};
    cfx_path_t *port_path = path(instance, server_parts, server_sizes, 2);
    cfx_value_t *port_value = NULL;
    assert(cfx_document_lookup(document, port_path, &port_value, NULL) == CFX_STATUS_OK);
    int64_t port_number = 0;
    assert(cfx_value_get_integer(port_value, &port_number) == CFX_STATUS_OK);
    assert(port_number == 8080);

    cfx_value_builder_t *replacement = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_INTEGER, &replacement, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_integer(replacement, 9090, NULL) == CFX_STATUS_OK);
    uint64_t revision = 0;
    assert(cfx_document_revision(document, &revision) == CFX_STATUS_OK);
    assert(cfx_document_replace_scalar(document, port_path, replacement, revision, NULL) ==
           CFX_STATUS_OK);
    cfx_value_kind_t stale_kind = CFX_VALUE_KIND_NULL;
    assert(cfx_value_kind(port_value, &stale_kind) == CFX_STATUS_ABI_MISUSE);

    cfx_buffer_t *buffer = NULL;
    assert(cfx_document_to_buffer(document, CFX_OUTPUT_LOSSLESS, &buffer, NULL) ==
           CFX_STATUS_OK);
    const uint8_t *rendered = NULL;
    uint64_t rendered_size = 0;
    assert(cfx_buffer_data(buffer, &rendered, &rendered_size) == CFX_STATUS_OK);
    /* Replacing one four-byte integer with another preserves the lossless size. */
    assert(rendered_size == sizeof(source) - 1);
    assert(contains(rendered, rendered_size, "port = 9090"));
    uint8_t short_copy[8]; memset(short_copy, 0xa5, sizeof(short_copy));
    uint64_t required = 0;
    assert(cfx_buffer_copy(buffer, short_copy, sizeof(short_copy), &required) == CFX_STATUS_BUFFER_TOO_SMALL);
    assert(required == rendered_size);
    for (size_t i = 0; i < sizeof(short_copy); ++i) assert(short_copy[i] == 0xa5);
    assert(cfx_buffer_copy(buffer, NULL, rendered_size, &required) == CFX_STATUS_INVALID_ARGUMENT);
    assert(cfx_buffer_release(buffer) == CFX_STATUS_OK);

    cfx_value_builder_t *element = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, &element, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(element, (const uint8_t *)"c", 1, NULL) ==
           CFX_STATUS_OK);
    const uint8_t tags[] = "tags";
    const uint8_t *tags_parts[] = {server, tags};
    const uint64_t tags_sizes[] = {6, 4};
    cfx_path_t *tags_path = path(instance, tags_parts, tags_sizes, 2);
    assert(cfx_document_append_array(document, tags_path, element, 1, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(element) == CFX_STATUS_OK);

    assert(cfx_path_release(tags_path) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(replacement) == CFX_STATUS_OK);
    assert(cfx_path_release(port_path) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);

    cfx_error_t *error = NULL;
    cfx_value_t *missing = NULL;
    assert(cfx_document_lookup(document, port_path, &missing, &error) == CFX_STATUS_ABI_MISUSE);
    if (error) assert(cfx_error_release(error) == CFX_STATUS_OK);

    const uint8_t duplicate[] = "a = 1\na = 2\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, duplicate, sizeof(duplicate) - 1,
                           NULL, &document, &error) == CFX_STATUS_PARSE_ERROR);
    assert(document == NULL && error != NULL);
    cfx_error_code_t code = CFX_ERROR_NONE;
    uint8_t present = 0; uint64_t offset = 0, line = 0, column = 0;
    assert(cfx_error_code(error, &code) == CFX_STATUS_OK && code == CFX_ERROR_DUPLICATE_KEY);
    assert(cfx_error_position(error, &present, &offset, &line, &column) == CFX_STATUS_OK && present);
    assert(cfx_error_first_declaration_position(error, &present, &offset, &line, &column) == CFX_STATUS_OK && present);
    assert(cfx_error_release(error) == CFX_STATUS_OK);

    const uint8_t exact_float[] =
        "whole: float   = 9007199254740994\n"
        "zero = -0.0\n"
        "tiny = 0.0000001\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, exact_float, sizeof(exact_float) - 1,
                           NULL, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);

    const uint8_t conf_source[] = "root = value\n";
    cfx_parse_options_t *conf_options = NULL;
    assert(cfx_parse_options_create(instance, &conf_options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_layer(conf_options, CFX_DOCUMENT_LAYER_LOSSLESS, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_bytes(instance, CFX_MODE_CONF, conf_source, sizeof(conf_source) - 1,
                           conf_options, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(conf_options) == CFX_STATUS_OK);
    const uint8_t section_name[] = "missing";
    const uint8_t child_name[] = "child";
    const uint8_t *missing_parts[] = {section_name, child_name};
    const uint64_t missing_sizes[] = {7, 5};
    cfx_path_t *missing_path = path(instance, missing_parts, missing_sizes, 2);
    cfx_value_builder_t *text_builder = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, &text_builder, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(text_builder, (const uint8_t *)"value", 5, NULL) == CFX_STATUS_OK);
    assert(cfx_document_insert_assignment(document, missing_path, text_builder, 0, NULL) == CFX_STATUS_INVALID_ARGUMENT);
    assert(cfx_value_builder_release(text_builder) == CFX_STATUS_OK);
    assert(cfx_path_release(missing_path) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);

    const uint8_t quoted_source[] = "\"a.b\" = \"http://old/#keep\" # comment\n";
    cfx_parse_options_t *quoted_options = NULL;
    assert(cfx_parse_options_create(instance, &quoted_options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_layer(quoted_options, CFX_DOCUMENT_LAYER_LOSSLESS, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, quoted_source, sizeof(quoted_source) - 1,
                           quoted_options, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(quoted_options) == CFX_STATUS_OK);
    const uint8_t dotted_key[] = "a.b";
    const uint8_t *dotted_parts[] = {dotted_key};
    const uint64_t dotted_sizes[] = {3};
    cfx_path_t *dotted_path = path(instance, dotted_parts, dotted_sizes, 1);
    cfx_value_builder_t *quoted_builder = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, &quoted_builder, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(quoted_builder, (const uint8_t *)"http://new/#keep", 16, NULL) == CFX_STATUS_OK);
    assert(cfx_document_replace_scalar(document, dotted_path, quoted_builder, 0, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(quoted_builder) == CFX_STATUS_OK);
    assert(cfx_path_release(dotted_path) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);

    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    return 0;
}
