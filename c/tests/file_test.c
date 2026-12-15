#ifdef NDEBUG
#undef NDEBUG
#endif

#include <assert.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "cfx.h"

enum { cfx_test_padding_bytes = 4096 };

static const uint8_t bom_source[] = "\xef\xbb\xbf" "port = 8080\n";

/* Fixtures are written in binary mode at run time: file(WRITE) from CMake and
   git checkouts both translate line endings on Windows, while this test
   depends on exact byte counts and on intentional CRLF bytes. */
static void write_fixture(const char *filename, const void *data, size_t size) {
    FILE *file = fopen(filename, "wb");
    assert(file != NULL);
    assert(fwrite(data, 1, size, file) == size);
    assert(fclose(file) == 0);
}

static void write_text_fixture(const char *filename, const char *text) {
    write_fixture(filename, text, strlen(text));
}

static void write_fixtures(void) {
    static const char comment[] = "# comment\r\n";
    static const char statement[] = "port = 8080\r\n";
    /* The padding makes the file larger than one 4096-byte read chunk, so
       loading has to join partial reads before parsing. */
    uint8_t padded[sizeof(comment) - 1 + cfx_test_padding_bytes + sizeof(statement) - 1];
    memcpy(padded, comment, sizeof(comment) - 1);
    memset(padded + (sizeof(comment) - 1), ' ', cfx_test_padding_bytes);
    memcpy(padded + (sizeof(comment) - 1) + cfx_test_padding_bytes, statement,
           sizeof(statement) - 1);

    write_fixture("settings.CFX", padded, sizeof(padded));
    write_text_fixture("settings.ini", "port = 8080\n");
    write_text_fixture("settings.conf", "port = 8080\n");
    write_text_fixture("settings", "port = 8080\n");
    write_text_fixture("invalid.cfx", "port = 01\n");
    write_fixture("empty.cfx", "", 0);
    write_fixture("bom.cfx", bom_source, sizeof(bom_source) - 1);
}

/* A bare assertion cannot show the parser's reason, so failures of parses
   that are expected to succeed print the error details first. */
static void report_unexpected_error(const char *filename, cfx_status_t status,
                                    cfx_error_t **error) {
    fprintf(stderr, "file_test: %s: expected CFX_STATUS_OK, got status %lu", filename,
            (unsigned long)status);
    if (*error) {
        cfx_error_code_t code;
        uint8_t present;
        uint64_t offset, line, column;
        const uint8_t *message = NULL;
        uint64_t size = 0;
        if (cfx_error_code(*error, &code) == CFX_STATUS_OK)
            fprintf(stderr, ", code %lu", (unsigned long)code);
        if (cfx_error_position(*error, &present, &offset, &line, &column) == CFX_STATUS_OK &&
            present)
            fprintf(stderr, " at offset %llu (line %llu, column %llu)",
                    (unsigned long long)offset, (unsigned long long)line,
                    (unsigned long long)column);
        if (cfx_error_message(*error, &message, &size) == CFX_STATUS_OK)
            fprintf(stderr, ": %.*s", (int)size, (const char *)message);
        cfx_error_release(*error);
        *error = NULL;
    }
    fputc('\n', stderr);
}

static void parse_syntax_file_ok(cfx_instance_t *instance, cfx_mode_t mode, const char *filename,
                                 const cfx_parse_options_t *options,
                                 cfx_syntax_document_t **document) {
    cfx_error_t *error = NULL;
    cfx_status_t status = cfx_parse_syntax_file(instance, mode, filename, options, document,
                                                &error);
    if (status != CFX_STATUS_OK) report_unexpected_error(filename, status, &error);
    assert(status == CFX_STATUS_OK);
    assert(error == NULL);
}

static void expect_error(cfx_instance_t *instance, cfx_mode_t mode, const char *filename,
                         const cfx_parse_options_t *options, cfx_status_t expected_status,
                         cfx_error_code_t expected_code, uint8_t positioned, uint64_t offset) {
    cfx_config_t *document = NULL;
    cfx_error_t *error = NULL;
    assert(cfx_parse_file(instance, mode, filename, options, &document, &error) ==
           expected_status);
    assert(document == NULL && error != NULL);

    cfx_error_code_t code;
    assert(cfx_error_code(error, &code) == CFX_STATUS_OK && code == expected_code);
    uint8_t present;
    uint64_t actual_offset, line, column;
    assert(cfx_error_position(error, &present, &actual_offset, &line, &column) ==
           CFX_STATUS_OK);
    assert(present == positioned);
    if (positioned) assert(actual_offset == offset);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
}

int main(void) {
    cfx_instance_t *instance = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) ==
           CFX_STATUS_OK);
    write_fixtures();

    const struct {
        const char *filename;
        cfx_mode_t requested_mode;
        cfx_mode_t expected_mode;
    } cases[] = {
        {"settings.CFX", CFX_MODE_AUTO, CFX_MODE_CFX},
        {"settings.ini", CFX_MODE_AUTO, CFX_MODE_INI},
        {"settings.conf", CFX_MODE_AUTO, CFX_MODE_CONF},
        {"settings.conf", CFX_MODE_CFX, CFX_MODE_CFX},
        {"settings", CFX_MODE_CFX, CFX_MODE_CFX},
    };

    const uint8_t key[] = "port";
    cfx_syntax_document_t *document = NULL;
    cfx_parse_options_t *options = NULL;
    assert(cfx_parse_options_create(instance, &options, NULL) == CFX_STATUS_OK);

    for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); ++i) {
        parse_syntax_file_ok(instance, cases[i].requested_mode, cases[i].filename,
                             options, &document);
        cfx_mode_t actual_mode;
        assert(cfx_syntax_document_mode(document, &actual_mode) == CFX_STATUS_OK);
        assert(actual_mode == cases[i].expected_mode);
        cfx_value_t *root = NULL;
        cfx_value_t *value = NULL;
        assert(cfx_syntax_document_root(document, &root) == CFX_STATUS_OK);
        assert(cfx_value_table_lookup(root, key, sizeof(key) - 1, &value, NULL) ==
               CFX_STATUS_OK);
        if (actual_mode == CFX_MODE_CFX) {
            int64_t integer;
            assert(cfx_value_get_integer(value, &integer) == CFX_STATUS_OK && integer == 8080);
        } else {
            const uint8_t *text;
            uint64_t size;
            assert(cfx_value_get_string(value, &text, &size) == CFX_STATUS_OK);
            assert(size == 4 && memcmp(text, "8080", 4) == 0);
        }
        assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);
    }
    expect_error(instance, CFX_MODE_AUTO, "settings", NULL, CFX_STATUS_INVALID_MODE,
                 CFX_ERROR_INVALID_MODE, 0, 0);
    expect_error(instance, CFX_MODE_AUTO, "settings.txt", NULL, CFX_STATUS_INVALID_MODE,
                 CFX_ERROR_INVALID_MODE, 0, 0);
    expect_error(instance, CFX_MODE_AUTO, "missing.cfx", NULL, CFX_STATUS_IO_FAILURE,
                 CFX_ERROR_IO_FAILURE, 0, 0);
    expect_error(instance, CFX_MODE_AUTO, "invalid.cfx", NULL, CFX_STATUS_PARSE_ERROR,
                 CFX_ERROR_INVALID_NUMBER, 1, 7);

    assert(cfx_parse_options_set_limit(options, CFX_LIMIT_INPUT_BYTES, 12, NULL) ==
           CFX_STATUS_OK);
    parse_syntax_file_ok(instance, CFX_MODE_AUTO, "settings.ini", options, &document);
    cfx_buffer_t *buffer = NULL;
    assert(cfx_syntax_document_render_to_buffer(document, &buffer, NULL) ==
           CFX_STATUS_OK);
    const uint8_t *data = NULL;
    uint64_t size = 0;
    assert(cfx_buffer_data(buffer, &data, &size) == CFX_STATUS_OK);
    assert(size == 12 && memcmp(data, "port = 8080\n", 12) == 0);
    assert(cfx_buffer_release(buffer) == CFX_STATUS_OK);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);

    assert(cfx_parse_options_set_limit(options, CFX_LIMIT_INPUT_BYTES, 11, NULL) ==
           CFX_STATUS_OK);
    expect_error(instance, CFX_MODE_AUTO, "settings.ini", options, CFX_STATUS_RESOURCE_LIMIT,
                 CFX_ERROR_RESOURCE_LIMIT, 1, 11);
    assert(cfx_parse_options_set_limit(options, CFX_LIMIT_INPUT_BYTES, 0, NULL) ==
           CFX_STATUS_OK);
    expect_error(instance, CFX_MODE_AUTO, "settings.ini", options, CFX_STATUS_RESOURCE_LIMIT,
                 CFX_ERROR_RESOURCE_LIMIT, 1, 0);
    parse_syntax_file_ok(instance, CFX_MODE_AUTO, "empty.cfx", options, &document);
    assert(cfx_syntax_document_release(document) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_limit(options, CFX_LIMIT_INPUT_BYTES, 1, NULL) ==
           CFX_STATUS_OK);
    cfx_error_t *file_error = NULL;
    cfx_error_t *bytes_error = NULL;
    assert(cfx_parse_syntax_file(instance, CFX_MODE_AUTO, "bom.cfx", options,
                          &document, &file_error) == CFX_STATUS_RESOURCE_LIMIT);
    assert(document == NULL);
    assert(cfx_parse_syntax_bytes(instance, CFX_MODE_CFX, bom_source, sizeof(bom_source) - 1,
                           options, &document, &bytes_error) == CFX_STATUS_RESOURCE_LIMIT);
    assert(document == NULL);
    uint8_t file_present, bytes_present;
    uint64_t file_offset, bytes_offset, file_line, bytes_line, file_column, bytes_column;
    assert(cfx_error_position(file_error, &file_present, &file_offset, &file_line,
                              &file_column) == CFX_STATUS_OK);
    assert(cfx_error_position(bytes_error, &bytes_present, &bytes_offset, &bytes_line,
                              &bytes_column) == CFX_STATUS_OK);
    assert(file_present && bytes_present && file_offset == 1 && bytes_offset == file_offset);
    assert(file_line == 1 && bytes_line == file_line && file_column == 1 &&
           bytes_column == file_column);
    assert(cfx_error_release(bytes_error) == CFX_STATUS_OK);
    assert(cfx_error_release(file_error) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    return 0;
}
