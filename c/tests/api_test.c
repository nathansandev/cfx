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

static void check_output(cfx_buffer_t *buffer, const char *expected) {
    const uint8_t *data = NULL;
    uint64_t size = 0;
    assert(cfx_buffer_data(buffer, &data, &size) == CFX_STATUS_OK);
    assert(size == strlen(expected) && memcmp(data, expected, (size_t)size) == 0);
    assert(cfx_buffer_release(buffer) == CFX_STATUS_OK);
}

static void check_assignment_scopes(cfx_instance_t *instance) {
    const uint8_t source[] =
        "/* first line\r\n"
        "[ignored]\r\n"
        "*/\r\n"
        "[server]\r\n"
        "  port = 8080\r\n"
        "[[items]]\r\n"
        "name = \"first\"\r\n"
        "---\r\n"
        "name = \"second\"\r\n";
    cfx_parse_options_t *options = NULL;
    cfx_syntax_document_t *document = NULL;
    assert(cfx_parse_options_create(instance, &options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1,
                           options, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);

    const uint8_t *root_parts[] = {(const uint8_t *)"enabled"};
    const uint64_t root_sizes[] = {7};
    const uint8_t *section_parts[] = {(const uint8_t *)"server", (const uint8_t *)"enabled"};
    const uint64_t section_sizes[] = {6, 7};
    const uint8_t *item_parts[] = {
        (const uint8_t *)"items", (const uint8_t *)"0", (const uint8_t *)"enabled",
    };
    const uint64_t item_sizes[] = {5, 1, 7};
    cfx_path_t *root = path(instance, root_parts, root_sizes, 1);
    cfx_path_t *section = path(instance, section_parts, section_sizes, 2);
    cfx_path_t *item = path(instance, item_parts, item_sizes, 3);
    cfx_value_builder_t *builder = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_BOOLEAN, &builder, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_boolean(builder, 1, NULL) == CFX_STATUS_OK);

    assert(cfx_syntax_document_insert_assignment(document, root, builder, 0, NULL) == CFX_STATUS_OK);
    assert(cfx_syntax_document_insert_assignment(document, section, builder, 1, NULL) == CFX_STATUS_OK);
    assert(cfx_syntax_document_insert_assignment(document, item, builder, 2, NULL) == CFX_STATUS_OK);

    cfx_buffer_t *output = NULL;
    assert(cfx_syntax_document_render_to_buffer(document, &output, NULL) == CFX_STATUS_OK);
    check_output(output,
                 "/* first line\r\n"
                 "[ignored]\r\n"
                 "*/\r\n"
                 "enabled = true\r\n"
                 "[server]\r\n"
                 "  port = 8080\r\n"
                 "  enabled = true\r\n"
                 "[[items]]\r\n"
                 "name = \"first\"\r\n"
                 "enabled = true\r\n"
                 "---\r\n"
                 "name = \"second\"\r\n");
    assert(cfx_value_builder_release(builder) == CFX_STATUS_OK);
    assert(cfx_path_release(item) == CFX_STATUS_OK);
    assert(cfx_path_release(section) == CFX_STATUS_OK);
    assert(cfx_path_release(root) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);
}

static void check_empty_section_encoding(cfx_instance_t *instance) {
    const uint8_t source[] = "[parent.child]\n[other]\n";
    cfx_config_t *document = NULL;
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1,
                           NULL, &document, NULL) == CFX_STATUS_OK);
    cfx_buffer_t *output = NULL;
    assert(cfx_config_encode_to_buffer(document, &output, NULL) == CFX_STATUS_OK);
    check_output(output, "[other]\n\n[parent.child]\n");
    assert(cfx_config_release(document) == CFX_STATUS_OK);
}

static void check_inline_comment_limits(cfx_instance_t *instance) {
    const struct {
        cfx_mode_t mode;
        const char *source;
        uint64_t comment_offset;
        uint64_t total_comment_bytes;
    } cases[] = {
        {CFX_MODE_CONF, "port = 8080 # note\r\n", 12, 8},
        {CFX_MODE_INI, "[server] ; note\n", 9, 7},
        {CFX_MODE_INI, "label = \"# value\" ; note\n", 18, 7},
    };

    cfx_parse_options_t *options = NULL;
    assert(cfx_parse_options_create(instance, &options, NULL) == CFX_STATUS_OK);
    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
        const uint8_t *source = (const uint8_t *)cases[i].source;
        uint64_t size = (uint64_t)strlen(cases[i].source);
        cfx_config_t *document = NULL;
        assert(cfx_parse_options_set_limit(options, CFX_LIMIT_RETAINED_COMMENT_BYTES,
                                           cases[i].total_comment_bytes - 1, NULL) == CFX_STATUS_OK);
        assert(cfx_parse_bytes(instance, cases[i].mode, source, size, options,
                               &document, NULL) == CFX_STATUS_OK);
        assert(cfx_config_release(document) == CFX_STATUS_OK);

        cfx_syntax_document_t *syntax = NULL;
        cfx_error_t *error = NULL;
        assert(cfx_parse_syntax_bytes(instance, cases[i].mode, source, size, options,
                               &syntax, &error) == CFX_STATUS_RESOURCE_LIMIT);
        assert(syntax == NULL && error != NULL);
        uint8_t present = 0;
        uint64_t offset, line, column;
        assert(cfx_error_position(error, &present, &offset, &line, &column) == CFX_STATUS_OK);
        assert(present && offset == cases[i].comment_offset && line == 1 && column == offset + 1);
        assert(cfx_error_release(error) == CFX_STATUS_OK);

        assert(cfx_parse_options_set_limit(options, CFX_LIMIT_RETAINED_COMMENT_BYTES,
                                           cases[i].total_comment_bytes, NULL) == CFX_STATUS_OK);
        assert(cfx_parse_syntax_bytes(instance, cases[i].mode, source, size, options,
                               &syntax, NULL) == CFX_STATUS_OK);
        assert(cfx_syntax_document_release(syntax) == CFX_STATUS_OK);
    }
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
}

int main(void) {
    cfx_instance_t *instance = NULL;
    assert(cfx_abi_version() == CFX_ABI_VERSION);
    assert(strcmp(cfx_version_string(), CFX_EXPECT_VERSION) == 0);
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) ==
           CFX_STATUS_OK);

    check_assignment_scopes(instance);
    check_empty_section_encoding(instance);
    check_inline_comment_limits(instance);

    const uint8_t source[] =
        "# keep this comment\n"
        "name = \"edge\"\n"
        "[server]\n"
        "port = 8080\n"
        "tags = [\"a\", \"b\"]\n";
    cfx_parse_options_t *options = NULL;
    assert(cfx_parse_options_create(instance, &options, NULL) == CFX_STATUS_OK);
    cfx_syntax_document_t *document = NULL;
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, options,
                           &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);

    const uint8_t server[] = "server";
    const uint8_t port[] = "port";
    const uint8_t *server_parts[] = {server, port};
    const uint64_t server_sizes[] = {6, 4};
    cfx_path_t *port_path = path(instance, server_parts, server_sizes, 2);
    cfx_value_t *port_value = NULL;
    assert(cfx_syntax_document_lookup(document, port_path, &port_value, NULL) == CFX_STATUS_OK);
    int64_t port_number = 0;
    assert(cfx_value_get_integer(port_value, &port_number) == CFX_STATUS_OK);
    assert(port_number == 8080);

    cfx_value_builder_t *replacement = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_INTEGER, &replacement, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_integer(replacement, 9090, NULL) == CFX_STATUS_OK);
    uint64_t revision = 0;
    assert(cfx_syntax_document_revision(document, &revision) == CFX_STATUS_OK);
    assert(cfx_syntax_document_replace_scalar(document, port_path, replacement, revision, NULL) ==
           CFX_STATUS_OK);
    cfx_value_kind_t stale_kind = CFX_VALUE_KIND_NULL;
    assert(cfx_value_kind(port_value, &stale_kind) == CFX_STATUS_ABI_MISUSE);

    cfx_buffer_t *buffer = NULL;
    assert(cfx_syntax_document_render_to_buffer(document, &buffer, NULL) ==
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
    assert(cfx_syntax_document_append_array_element(document, tags_path, element, 1, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(element) == CFX_STATUS_OK);

    assert(cfx_path_release(tags_path) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(replacement) == CFX_STATUS_OK);
    assert(cfx_path_release(port_path) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);

    cfx_error_t *error = NULL;
    cfx_value_t *missing = NULL;
    assert(cfx_syntax_document_lookup(document, port_path, &missing, &error) == CFX_STATUS_ABI_MISUSE);
    if (error) assert(cfx_error_release(error) == CFX_STATUS_OK);

    cfx_config_t *config = NULL;
    const uint8_t duplicate[] = "a = 1\na = 2\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, duplicate, sizeof(duplicate) - 1,
                           NULL, &config, &error) == CFX_STATUS_PARSE_ERROR);
    assert(config == NULL && error != NULL);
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
                           NULL, &config, NULL) == CFX_STATUS_OK);
    assert(cfx_config_release(config) == CFX_STATUS_OK);

    const uint8_t conf_source[] = "root = value\n";
    cfx_parse_options_t *conf_options = NULL;
    assert(cfx_parse_options_create(instance, &conf_options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CONF, conf_source, sizeof(conf_source) - 1,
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
    assert(cfx_syntax_document_insert_assignment(document, missing_path, text_builder, 0, NULL) == CFX_STATUS_INVALID_ARGUMENT);
    assert(cfx_value_builder_release(text_builder) == CFX_STATUS_OK);
    assert(cfx_path_release(missing_path) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);

    const uint8_t quoted_source[] = "\"a.b\" = \"http://old/#keep\" # comment\n";
    cfx_parse_options_t *quoted_options = NULL;
    assert(cfx_parse_options_create(instance, &quoted_options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CFX, quoted_source, sizeof(quoted_source) - 1,
                           quoted_options, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(quoted_options) == CFX_STATUS_OK);
    const uint8_t dotted_key[] = "a.b";
    const uint8_t *dotted_parts[] = {dotted_key};
    const uint64_t dotted_sizes[] = {3};
    cfx_path_t *dotted_path = path(instance, dotted_parts, dotted_sizes, 1);
    cfx_value_builder_t *quoted_builder = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, &quoted_builder, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(quoted_builder, (const uint8_t *)"http://new/#keep", 16, NULL) == CFX_STATUS_OK);
    assert(cfx_syntax_document_replace_scalar(document, dotted_path, quoted_builder, 0, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(quoted_builder) == CFX_STATUS_OK);
    assert(cfx_path_release(dotted_path) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);

    const uint8_t array_source[] =
        "[[products]]\n"
        "name = \"Hammer\"\n"
        "---\n"
        "name = \"Nail\"\n";
    cfx_parse_options_t *array_options = NULL;
    assert(cfx_parse_options_create(instance, &array_options, NULL) == CFX_STATUS_OK);
    cfx_syntax_document_t *array_document = NULL;
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CFX, array_source, sizeof(array_source) - 1,
                           array_options, &array_document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(array_options) == CFX_STATUS_OK);
    const uint8_t products_name[] = "products";
    const uint8_t products_index[] = "1";
    const uint8_t product_name[] = "name";
    const uint8_t *products_parts[] = {products_name};
    const uint64_t products_sizes[] = {8};
    cfx_path_t *products_path = path(instance, products_parts, products_sizes, 1);
    cfx_value_t *products_value = NULL;
    assert(cfx_syntax_document_lookup(array_document, products_path, &products_value, NULL) == CFX_STATUS_OK);
    uint64_t product_count = 0;
    assert(cfx_value_array_length(products_value, &product_count) == CFX_STATUS_OK && product_count == 2);
    const uint8_t *indexed_parts[] = {products_name, products_index, product_name};
    const uint64_t indexed_sizes[] = {8, 1, 4};
    cfx_path_t *indexed_path = path(instance, indexed_parts, indexed_sizes, 3);
    cfx_value_t *indexed_value = NULL;
    assert(cfx_syntax_document_lookup(array_document, indexed_path, &indexed_value, NULL) == CFX_STATUS_OK);
    const uint8_t *indexed_text = NULL;
    uint64_t indexed_text_size = 0;
    assert(cfx_value_get_string(indexed_value, &indexed_text, &indexed_text_size) == CFX_STATUS_OK);
    assert(indexed_text_size == 4 && !memcmp(indexed_text, "Nail", 4));

    cfx_value_builder_t *entry_builder = NULL;
    cfx_value_builder_t *entry_name_builder = NULL;
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_TABLE, &entry_builder, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_create(instance, CFX_VALUE_KIND_STRING, &entry_name_builder, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(entry_name_builder, (const uint8_t *)"Screw", 5, NULL) == CFX_STATUS_OK);
    assert(cfx_value_builder_table_set(entry_builder, (const uint8_t *)"name", 4,
                                       entry_name_builder, NULL) == CFX_STATUS_OK);
    uint64_t array_revision = 0;
    assert(cfx_syntax_document_revision(array_document, &array_revision) == CFX_STATUS_OK);
    assert(cfx_syntax_document_append_array_table_entry(array_document, products_path, entry_builder,
                                           array_revision, NULL) == CFX_STATUS_OK);
    assert(cfx_syntax_document_revision(array_document, &array_revision) == CFX_STATUS_OK);
    assert(cfx_syntax_document_remove_array_table_entry(array_document, products_path, 1,
                                           array_revision, NULL) == CFX_STATUS_OK);
    cfx_buffer_t *array_buffer = NULL;
    assert(cfx_syntax_document_render_to_buffer(array_document, &array_buffer, NULL) == CFX_STATUS_OK);
    const uint8_t *array_rendered = NULL;
    uint64_t array_rendered_size = 0;
    assert(cfx_buffer_data(array_buffer, &array_rendered, &array_rendered_size) == CFX_STATUS_OK);
    assert(contains(array_rendered, array_rendered_size, "name = \"Screw\"\n") &&
           !contains(array_rendered, array_rendered_size, "name = \"Nail\"\n"));
    assert(cfx_buffer_release(array_buffer) == CFX_STATUS_OK);
    cfx_buffer_t *canonical_array_buffer = NULL;
    assert(cfx_syntax_document_encode_to_buffer(array_document,
                                  &canonical_array_buffer, NULL) == CFX_STATUS_OK);
    const uint8_t *canonical_array = NULL;
    uint64_t canonical_array_size = 0;
    assert(cfx_buffer_data(canonical_array_buffer, &canonical_array,
                           &canonical_array_size) == CFX_STATUS_OK);
    const char canonical_array_text[] =
        "[[products]]\n"
        "name = \"Hammer\"\n"
        "\n"
        "---\n"
        "name = \"Screw\"\n";
    assert(canonical_array_size == sizeof(canonical_array_text) - 1 &&
           !memcmp(canonical_array, canonical_array_text, sizeof(canonical_array_text) - 1));
    assert(cfx_buffer_release(canonical_array_buffer) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(entry_name_builder) == CFX_STATUS_OK);
    assert(cfx_value_builder_release(entry_builder) == CFX_STATUS_OK);
    assert(cfx_path_release(indexed_path) == CFX_STATUS_OK);
    assert(cfx_path_release(products_path) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(array_document) == CFX_STATUS_OK);

    const uint8_t nested_array_source[] = "values = [[1], [2]]\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, nested_array_source,
                           sizeof(nested_array_source) - 1, NULL, &config, NULL) == CFX_STATUS_OK);
    const uint8_t values_name[] = "values";
    const uint8_t nested_index[] = "1";
    const uint8_t nested_value_index[] = "0";
    const uint8_t *nested_parts[] = {values_name, nested_index, nested_value_index};
    const uint64_t nested_sizes[] = {6, 1, 1};
    cfx_path_t *nested_path = path(instance, nested_parts, nested_sizes, 3);
    cfx_value_t *nested_value = NULL;
    int64_t nested_integer = 0;
    assert(cfx_config_lookup(config, nested_path, &nested_value, NULL) == CFX_STATUS_OK);
    assert(cfx_value_get_integer(nested_value, &nested_integer) == CFX_STATUS_OK && nested_integer == 2);
    assert(cfx_path_release(nested_path) == CFX_STATUS_OK);
    assert(cfx_config_release(config) == CFX_STATUS_OK);

    const uint8_t hyphen_source[] = "---- = 5\n---abc = 6\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, hyphen_source,
                           sizeof(hyphen_source) - 1, NULL, &config, NULL) == CFX_STATUS_OK);
    const uint8_t four_hyphens[] = "----";
    const uint8_t three_hyphens_name[] = "---abc";
    const uint8_t *four_parts[] = {four_hyphens};
    const uint8_t *three_parts[] = {three_hyphens_name};
    const uint64_t four_sizes[] = {4};
    const uint64_t three_sizes[] = {6};
    cfx_path_t *four_path = path(instance, four_parts, four_sizes, 1);
    cfx_path_t *three_path = path(instance, three_parts, three_sizes, 1);
    cfx_value_t *four_value = NULL;
    cfx_value_t *three_value = NULL;
    int64_t four_integer = 0;
    int64_t three_integer = 0;
    assert(cfx_config_lookup(config, four_path, &four_value, NULL) == CFX_STATUS_OK);
    assert(cfx_config_lookup(config, three_path, &three_value, NULL) == CFX_STATUS_OK);
    assert(cfx_value_get_integer(four_value, &four_integer) == CFX_STATUS_OK && four_integer == 5);
    assert(cfx_value_get_integer(three_value, &three_integer) == CFX_STATUS_OK && three_integer == 6);
    assert(cfx_path_release(four_path) == CFX_STATUS_OK);
    assert(cfx_path_release(three_path) == CFX_STATUS_OK);
    assert(cfx_config_release(config) == CFX_STATUS_OK);

    cfx_parse_options_t *limit_options = NULL;
    assert(cfx_parse_options_create(instance, &limit_options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_limit(limit_options, CFX_LIMIT_ARRAY_ELEMENTS, 1, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, array_source, sizeof(array_source) - 1,
                           limit_options, &config, &error) == CFX_STATUS_RESOURCE_LIMIT);
    assert(config == NULL && error != NULL);
    assert(cfx_error_code(error, &code) == CFX_STATUS_OK && code == CFX_ERROR_RESOURCE_LIMIT);
    uint8_t limit_present = 0;
    uint64_t limit_offset = 0;
    uint64_t limit_line = 0;
    uint64_t limit_column = 0;
    assert(cfx_error_position(error, &limit_present, &limit_offset, &limit_line,
                              &limit_column) == CFX_STATUS_OK && limit_present &&
           limit_offset == 29 && limit_line == 3 && limit_column == 1);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(limit_options) == CFX_STATUS_OK);

    const uint8_t separator_source[] = "---\n";
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, separator_source,
                           sizeof(separator_source) - 1, NULL, &config, &error) == CFX_STATUS_PARSE_ERROR);
    assert(config == NULL && error != NULL);
    assert(cfx_error_code(error, &code) == CFX_STATUS_OK && code == CFX_ERROR_UNEXPECTED_TOKEN);
    assert(cfx_error_release(error) == CFX_STATUS_OK);

    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    return 0;
}
