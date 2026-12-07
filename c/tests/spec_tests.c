#include <assert.h>
#include <dirent.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "cfx.h"

#ifndef CFX_SOURCE_DIR
#define CFX_SOURCE_DIR "."
#endif

static char *read_file(const char *path, uint64_t *size) {
    FILE *file = fopen(path, "rb");
    if (!file) return NULL;
    if (fseek(file, 0, SEEK_END) != 0) { fclose(file); return NULL; }
    long length = ftell(file);
    if (length < 0 || fseek(file, 0, SEEK_SET) != 0) { fclose(file); return NULL; }
    char *data = (char *)malloc((size_t)length + 1);
    if (!data) { fclose(file); return NULL; }
    if (length && fread(data, 1, (size_t)length, file) != (size_t)length) { free(data); fclose(file); return NULL; }
    fclose(file); data[length] = 0; *size = (uint64_t)length; return data;
}

static int exists(const char *path) { FILE *file = fopen(path, "rb"); if (!file) return 0; fclose(file); return 1; }

static char *take_change_field(char **cursor) {
    if (!cursor || !*cursor) return NULL;
    char *field = *cursor;
    char *separator = strchr(field, '\t');
    if (separator) {
        *separator = 0;
        *cursor = separator + 1;
    } else {
        *cursor = NULL;
    }
    return field;
}

static cfx_mode_t mode_for(const char *language) {
    if (!strcmp(language, "conf")) return CFX_MODE_CONF;
    if (!strcmp(language, "ini")) return CFX_MODE_INI;
    return CFX_MODE_CFX;
}

static cfx_error_code_t expected_code(const char *name) {
    struct pair { const char *name; cfx_error_code_t code; } pairs[] = {
        {"invalid-mode", CFX_ERROR_INVALID_MODE}, {"invalid-utf8", CFX_ERROR_INVALID_UTF8},
        {"unexpected-token", CFX_ERROR_UNEXPECTED_TOKEN}, {"invalid-key", CFX_ERROR_INVALID_KEY},
        {"invalid-string", CFX_ERROR_INVALID_STRING}, {"invalid-escape", CFX_ERROR_INVALID_ESCAPE},
        {"invalid-number", CFX_ERROR_INVALID_NUMBER}, {"integer-overflow", CFX_ERROR_INTEGER_OVERFLOW},
        {"float-underflow", CFX_ERROR_FLOAT_UNDERFLOW}, {"non-finite-float", CFX_ERROR_NONFINITE_FLOAT},
        {"duplicate-key", CFX_ERROR_DUPLICATE_KEY}, {"duplicate-section", CFX_ERROR_DUPLICATE_SECTION},
        {"duplicate-or-conflicting-section", CFX_ERROR_DUPLICATE_SECTION},
        {"scalar-table-conflict", CFX_ERROR_SCALAR_TABLE_CONFLICT}, {"resource-limit", CFX_ERROR_RESOURCE_LIMIT},
        {"type-assertion-mismatch", CFX_ERROR_ASSERTION_MISMATCH}, {"unknown-type-assertion", CFX_ERROR_UNKNOWN_ASSERTION},
        {"unsupported-representation", CFX_ERROR_UNSUPPORTED_REPRESENTATION},
    };
    for (size_t i = 0; i < sizeof(pairs) / sizeof(pairs[0]); ++i) if (!strcmp(name, pairs[i].name)) return pairs[i].code;
    return CFX_ERROR_NONE;
}

static cfx_status_t expected_status_for_error(const char *path) {
    uint64_t size = 0;
    char *text = read_file(path, &size);
    if (!text) return CFX_STATUS_PARSE_ERROR;
    char category[64] = {0};
    char *cursor = text;
    while (cursor && *cursor) {
        char *end = strchr(cursor, '\n');
        if (end) *end = 0;
        if (!strncmp(cursor, "category=", 9)) {
            (void)snprintf(category, sizeof(category), "%s", cursor + 9);
        }
        cursor = end ? end + 1 : NULL;
    }
    cfx_error_code_t code = expected_code(category);
    free(text);
    return code == CFX_ERROR_RESOURCE_LIMIT ? CFX_STATUS_RESOURCE_LIMIT : CFX_STATUS_PARSE_ERROR;
}

static int check_expected_error(const char *path, cfx_error_t *error) {
    uint64_t size = 0; char *text = read_file(path, &size); if (!text) return 0;
    char category[64] = {0}; uint64_t offset = 0, line = 0, column = 0; int has_position = 0;
    char *cursor = text;
    while (cursor && *cursor) {
        char *end = strchr(cursor, '\n'); if (end) *end = 0;
        if (!strncmp(cursor, "category=", 9)) (void)snprintf(category, sizeof(category), "%s", cursor + 9);
        else if (!strncmp(cursor, "offset=", 7)) { offset = strtoull(cursor + 7, NULL, 10); has_position = 1; }
        else if (!strncmp(cursor, "line=", 5)) line = strtoull(cursor + 5, NULL, 10);
        else if (!strncmp(cursor, "column=", 7)) column = strtoull(cursor + 7, NULL, 10);
        cursor = end ? end + 1 : NULL;
    }
    free(text);
    cfx_error_code_t actual = CFX_ERROR_NONE; uint8_t present = 0; uint64_t ao = 0, al = 0, ac = 0;
    if (cfx_error_code(error, &actual) != CFX_STATUS_OK || actual != expected_code(category)) return 0;
    if (cfx_error_position(error, &present, &ao, &al, &ac) != CFX_STATUS_OK) return 0;
    return (!has_position && !present) || (has_position && present && ao == offset && al == line && ac == column);
}

static int make_path(cfx_instance_t *instance, const char *pointer, cfx_path_t **out) {
    const char *parts[32]; uint64_t sizes[32]; uint64_t count = 0; const char *input = pointer + (pointer[0] == '/' ? 1 : 0); size_t input_size = strlen(input); char *copy = (char *)malloc(input_size + 1); if (copy) memcpy(copy, input, input_size + 1);
    if (!copy) return 0;
    char *part = strtok(copy, "/");
    while (part && count < 32) {
        for (char *p = part; *p; ++p) if (*p == '~' && p[1] == '0') { *p = '~'; memmove(p + 1, p + 2, strlen(p + 2) + 1); }
        else if (*p == '~' && p[1] == '1') { *p = '/'; memmove(p + 1, p + 2, strlen(p + 2) + 1); }
        parts[count] = part; sizes[count] = (uint64_t)strlen(part); ++count; part = strtok(NULL, "/");
    }
    cfx_status_t status = cfx_path_create(instance, (const uint8_t *const *)parts, sizes, count, out, NULL);
    free(copy); return status == CFX_STATUS_OK;
}

static int make_builder(cfx_instance_t *instance, const char *kind, const char *literal, cfx_value_builder_t **out) {
    cfx_value_kind_t value_kind = CFX_VALUE_KIND_STRING;
    if (!strcmp(kind, "integer")) value_kind = CFX_VALUE_KIND_INTEGER;
    else if (!strcmp(kind, "float")) value_kind = CFX_VALUE_KIND_FLOAT;
    else if (!strcmp(kind, "boolean")) value_kind = CFX_VALUE_KIND_BOOLEAN;
    else if (!strcmp(kind, "null")) value_kind = CFX_VALUE_KIND_NULL;
    else if (!strcmp(kind, "table")) value_kind = CFX_VALUE_KIND_TABLE;
    if (cfx_value_builder_create(instance, value_kind, out, NULL) != CFX_STATUS_OK) return 0;
    if (value_kind == CFX_VALUE_KIND_STRING) {
        size_t n = strlen(literal); const char *text = literal;
        if (n >= 2 && literal[0] == '"' && literal[n - 1] == '"') { text++; n -= 2; }
        if (cfx_value_builder_set_string(*out, (const uint8_t *)text, n, NULL) != CFX_STATUS_OK) return 0;
    } else if (value_kind == CFX_VALUE_KIND_INTEGER) {
        if (cfx_value_builder_set_integer(*out, strtoll(literal, NULL, 10), NULL) != CFX_STATUS_OK) return 0;
    } else if (value_kind == CFX_VALUE_KIND_BOOLEAN) {
        if (cfx_value_builder_set_boolean(*out, (uint8_t)(!strcmp(literal, "true")), NULL) != CFX_STATUS_OK) return 0;
    }
    return 1;
}

static int apply_limits(cfx_parse_options_t *options, const char *path) {
    uint64_t size = 0; char *text = read_file(path, &size); if (!text) return 1;
    (void)size;
    char *line = text;
    while (line && *line) {
        char *end = strchr(line, '\n'); if (end) *end = 0;
        char *equal = strchr(line, '=');
        if (equal) {
            *equal = 0;
            cfx_limit_dimension_t dimension = 0;
            if (!strcmp(line, "input-bytes")) dimension = CFX_LIMIT_INPUT_BYTES;
            else if (!strcmp(line, "nesting-depth")) dimension = CFX_LIMIT_NESTING_DEPTH;
            else if (!strcmp(line, "total-values")) dimension = CFX_LIMIT_TOTAL_VALUES;
            else if (!strcmp(line, "table-entries")) dimension = CFX_LIMIT_TABLE_ENTRIES;
            else if (!strcmp(line, "array-elements")) dimension = CFX_LIMIT_ARRAY_ELEMENTS;
            else if (!strcmp(line, "string-bytes")) dimension = CFX_LIMIT_STRING_BYTES;
            else if (!strcmp(line, "key-bytes")) dimension = CFX_LIMIT_KEY_BYTES;
            else if (!strcmp(line, "retained-comment-bytes")) dimension = CFX_LIMIT_RETAINED_COMMENT_BYTES;
            else if (!strcmp(line, "output-bytes")) dimension = CFX_LIMIT_OUTPUT_BYTES;
            if (dimension && cfx_parse_options_set_limit(options, dimension,
                                                         strtoull(equal + 1, NULL, 10), NULL) != CFX_STATUS_OK) {
                free(text); return 0;
            }
        }
        line = end ? end + 1 : NULL;
    }
    free(text); return 1;
}

static int check_expected_values(cfx_instance_t *instance, cfx_config_t *config,
                                 cfx_syntax_document_t *syntax,
                                 const char *path) {
    uint64_t size = 0; char *text = read_file(path, &size); if (!text) return 1;
    (void)size;
    char *line = text;
    while (line && *line) {
        char *end = strchr(line, '\n'); if (end) *end = 0;
        char *kind = line;
        char *separator = strchr(kind, '\t');
        if (separator) *separator++ = 0;
        char *pointer = separator;
        separator = pointer ? strchr(pointer, '\t') : NULL;
        char *literal = NULL;
        if (separator) { *separator++ = 0; literal = separator; }
        if (!kind || !pointer) { free(text); return 0; }
        cfx_path_t *target = NULL; cfx_value_t *actual = NULL;
        if (!make_path(instance, pointer, &target) ||
            (syntax ? cfx_syntax_document_lookup(syntax, target, &actual, NULL)
                    : cfx_config_lookup(config, target, &actual, NULL)) != CFX_STATUS_OK) {
            if (target) cfx_path_release(target); free(text); return 0;
        }
        cfx_value_kind_t actual_kind = 0;
        int okay = cfx_value_kind(actual, &actual_kind) == CFX_STATUS_OK;
        if (!strcmp(kind, "array")) okay = okay && actual_kind == CFX_VALUE_KIND_ARRAY;
        else if (!strcmp(kind, "table")) okay = okay && actual_kind == CFX_VALUE_KIND_TABLE;
        else if (!strcmp(kind, "null")) {
            uint8_t is_null = 0;
            okay = okay && cfx_value_is_null(actual, &is_null) == CFX_STATUS_OK && is_null;
        } else if (!strcmp(kind, "boolean")) {
            uint8_t value = 0;
            okay = okay && actual_kind == CFX_VALUE_KIND_BOOLEAN && literal &&
                   cfx_value_get_boolean(actual, &value) == CFX_STATUS_OK &&
                   value == (uint8_t)!strcmp(literal, "true");
        } else if (!strcmp(kind, "integer")) {
            int64_t value = 0;
            okay = okay && actual_kind == CFX_VALUE_KIND_INTEGER && literal &&
                   cfx_value_get_integer(actual, &value) == CFX_STATUS_OK &&
                   value == strtoll(literal, NULL, 10);
        } else if (!strcmp(kind, "float")) {
            uint64_t value = 0, expected = 0;
            if (literal) {
                const char *digits = !strncmp(literal, "0x", 2) ? literal + 2 : literal;
                while (*digits) {
                    int digit = *digits >= '0' && *digits <= '9' ? *digits - '0' :
                                *digits >= 'a' && *digits <= 'f' ? *digits - 'a' + 10 :
                                *digits >= 'A' && *digits <= 'F' ? *digits - 'A' + 10 : -1;
                    if (digit < 0) { okay = 0; break; }
                    expected = (expected << 4) | (uint64_t)digit; ++digits;
                }
            } else okay = 0;
            okay = okay && actual_kind == CFX_VALUE_KIND_FLOAT &&
                   cfx_value_get_float_bits(actual, &value) == CFX_STATUS_OK && value == expected;
        } else if (!strcmp(kind, "string")) {
            const uint64_t source_capacity = (uint64_t)strlen(literal ? literal : "") + 16;
            char *source = (char *)malloc((size_t)source_capacity);
            cfx_config_t *expected_document = NULL;
            cfx_value_t *expected_value = NULL;
            cfx_path_t *expected_path = NULL;
            if (!source) okay = 0;
            if (okay) {
                (void)snprintf(source, (size_t)source_capacity, "item = %s\n", literal ? literal : "\"\"");
                okay = cfx_parse_bytes(instance, CFX_MODE_CFX, (const uint8_t *)source,
                                       (uint64_t)strlen(source), NULL, &expected_document, NULL) == CFX_STATUS_OK;
            }
            if (okay) {
                okay = make_path(instance, "/item", &expected_path) &&
                       cfx_config_lookup(expected_document, expected_path, &expected_value, NULL) == CFX_STATUS_OK;
            }
            if (okay) {
                const uint8_t *actual_data = NULL, *expected_data = NULL;
                uint64_t actual_size = 0, expected_size = 0;
                okay = actual_kind == CFX_VALUE_KIND_STRING &&
                       cfx_value_get_string(actual, &actual_data, &actual_size) == CFX_STATUS_OK &&
                       cfx_value_get_string(expected_value, &expected_data, &expected_size) == CFX_STATUS_OK &&
                       actual_size == expected_size && (!actual_size || !memcmp(actual_data, expected_data, (size_t)actual_size));
            }
            if (expected_path) cfx_path_release(expected_path);
            if (expected_document) cfx_config_release(expected_document);
            free(source);
        } else if (!strcmp(kind, "assertion")) {
            uint8_t present = 0; const uint8_t *name = NULL; uint64_t name_size = 0;
            okay = literal && cfx_value_get_assertion(actual, &present, &name, &name_size) == CFX_STATUS_OK &&
                   present && name_size == (uint64_t)strlen(literal) &&
                   !memcmp(name, literal, (size_t)name_size);
        } else okay = 0;
        cfx_path_release(target);
        if (!okay) { free(text); return 0; }
        line = end ? end + 1 : NULL;
    }
    free(text); return 1;
}

static int apply_changes(cfx_instance_t *instance, cfx_syntax_document_t *document, const char *path) {
    uint64_t size = 0; char *text = read_file(path, &size); if (!text) return 0;
    uint64_t revision = 0; char *line = text;
    while (line && *line) {
        char *end = strchr(line, '\n'); if (end) *end = 0;
        char *cursor = line;
        char *op = take_change_field(&cursor);
        char *pointer = take_change_field(&cursor);
        char *kind = take_change_field(&cursor);
        char *literal = take_change_field(&cursor);
        cfx_path_t *target = NULL; cfx_value_builder_t *builder = NULL; cfx_error_t *error = NULL; cfx_status_t status = CFX_STATUS_OK;
        if (!op || !pointer || !make_path(instance, pointer, &target)) { free(text); return 0; }
        if (!strcmp(op, "replace-scalar") || !strcmp(op, "insert-assignment") || !strcmp(op, "append-array") || !strcmp(op, "append-array-entry")) {
            if (!kind || !literal || !make_builder(instance, kind, literal, &builder)) { cfx_path_release(target); free(text); return 0; }
        }
        if (!strcmp(op, "replace-scalar")) status = cfx_syntax_document_replace_scalar(document, target, builder, revision, &error);
        else if (!strcmp(op, "insert-assignment")) status = cfx_syntax_document_insert_assignment(document, target, builder, revision, &error);
        else if (!strcmp(op, "remove-assignment")) status = cfx_syntax_document_remove_assignment(document, target, revision, &error);
        else if (!strcmp(op, "create-table")) status = cfx_syntax_document_create_section(document, target, revision, &error);
        else if (!strcmp(op, "remove-table")) status = cfx_syntax_document_remove_section(document, target, revision, &error);
        else if (!strcmp(op, "append-array")) status = cfx_syntax_document_append_array_element(document, target, builder, revision, &error);
        else if (!strcmp(op, "remove-array-element")) status = cfx_syntax_document_remove_array_element(document, target, strtoull(kind, NULL, 10), revision, &error);
        else if (!strcmp(op, "append-array-entry")) status = cfx_syntax_document_append_array_table_entry(document, target, builder, revision, &error);
        else if (!strcmp(op, "remove-array-entry")) status = cfx_syntax_document_remove_array_table_entry(document, target, strtoull(kind, NULL, 10), revision, &error);
        else if (!strcmp(op, "set-assertion")) status = cfx_syntax_document_set_assertion(document, target, (const uint8_t *)kind, (uint64_t)strlen(kind), revision, &error);
        else if (!strcmp(op, "remove-assertion")) status = cfx_syntax_document_remove_assertion(document, target, revision, &error);
        else { if (error) cfx_error_release(error); if (builder) cfx_value_builder_release(builder); cfx_path_release(target); free(text); return 0; }
        if (status != CFX_STATUS_OK) { if (error) cfx_error_release(error); if (builder) cfx_value_builder_release(builder); cfx_path_release(target); free(text); return 0; }
        if (error) cfx_error_release(error); if (builder) cfx_value_builder_release(builder); cfx_path_release(target);
        if (cfx_syntax_document_revision(document, &revision) != CFX_STATUS_OK) { free(text); return 0; }
        line = end ? end + 1 : NULL;
    }
    free(text); return 1;
}

static int run_fixture(cfx_instance_t *instance, const char *language, const char *category, const char *name) {
    const char *extension = !strcmp(language, "conf") ? ".conf" : !strcmp(language, "ini") ? ".ini" : ".cfx";
    char source_path[1024], base[1024], expected_error[1024], expected_output[1024], expected_values[1024], limits_path[1024], changes[1024];
    (void)snprintf(source_path, sizeof(source_path), "%s/tests/fixtures/spec/%s/%s/%s%s", CFX_SOURCE_DIR, language, category, name, extension);
    (void)snprintf(base, sizeof(base), "%s/tests/fixtures/spec/%s/%s/%s", CFX_SOURCE_DIR, language, category, name);
    (void)snprintf(expected_error, sizeof(expected_error), "%s.expected.error", base);
    (void)snprintf(expected_output, sizeof(expected_output), "%s.expected.output", base);
    (void)snprintf(expected_values, sizeof(expected_values), "%s.expected.values", base);
    (void)snprintf(limits_path, sizeof(limits_path), "%s.limits", base);
    (void)snprintf(changes, sizeof(changes), "%s.changes", base);
    uint64_t input_size = 0; char *input = read_file(source_path, &input_size); if (!input) return 0;
    cfx_parse_options_t *options = NULL;
    cfx_config_t *config = NULL;
    cfx_syntax_document_t *syntax = NULL;
    cfx_error_t *error = NULL;
    if (cfx_parse_options_create(instance, &options, NULL) != CFX_STATUS_OK ||
        !apply_limits(options, limits_path)) {
        if (options) cfx_parse_options_release(options);
        free(input);
        return 0;
    }
    cfx_mode_t mode = mode_for(language);
    cfx_status_t status = !strcmp(category, "lossless")
        ? cfx_parse_syntax_bytes(instance, mode, (const uint8_t *)input, input_size,
                                 options, &syntax, &error)
        : cfx_parse_bytes(instance, mode, (const uint8_t *)input, input_size,
                          options, &config, &error);
    cfx_parse_options_release(options);
    free(input);
    int okay = status == CFX_STATUS_OK;
    if (exists(expected_error)) {
        okay = status == expected_status_for_error(expected_error) && error &&
               check_expected_error(expected_error, error);
    } else if (okay) {
        if (exists(changes)) okay = syntax && apply_changes(instance, syntax, changes);
        if (okay && exists(expected_values))
            okay = check_expected_values(instance, config, syntax, expected_values);
        if (okay && exists(expected_output)) {
            uint64_t expected_size = 0;
            char *expected = read_file(expected_output, &expected_size);
            cfx_buffer_t *buffer = NULL;
            status = syntax ? cfx_syntax_document_render_to_buffer(syntax, &buffer, NULL)
                            : cfx_config_encode_to_buffer(config, &buffer, NULL);
            const uint8_t *actual = NULL;
            uint64_t actual_size = 0;
            okay = expected && status == CFX_STATUS_OK &&
                   cfx_buffer_data(buffer, &actual, &actual_size) == CFX_STATUS_OK &&
                   actual_size == expected_size &&
                   (!actual_size || !memcmp(actual, expected, (size_t)expected_size));
            if (buffer) cfx_buffer_release(buffer);
            free(expected);
        }
    }
    if (error) cfx_error_release(error);
    if (syntax) cfx_syntax_document_release(syntax);
    if (config) cfx_config_release(config);
    return okay;
}

static int compare_stems(const void *left, const void *right) {
    return strcmp(*(const char *const *)left, *(const char *const *)right);
}

static int collect_source_stems(const char *directory, const char *extension, char ***stems_out, size_t *count_out) {
    DIR *dir = opendir(directory);
    if (!dir) return 0;
    char **stems = NULL;
    size_t count = 0;
    size_t capacity = 0;
    struct dirent *entry;
    while ((entry = readdir(dir)) != NULL) {
        const char *dot = strrchr(entry->d_name, '.');
        if (!dot || strcmp(dot, extension) != 0) continue;
        size_t length = (size_t)(dot - entry->d_name);
        if (length == 0 || length >= 256) {
            closedir(dir);
            for (size_t i = 0; i < count; ++i) free(stems[i]);
            free(stems);
            return 0;
        }
        char *stem = (char *)malloc(length + 1);
        if (!stem) {
            closedir(dir);
            for (size_t i = 0; i < count; ++i) free(stems[i]);
            free(stems);
            return 0;
        }
        memcpy(stem, entry->d_name, length);
        stem[length] = 0;
        if (count == capacity) {
            size_t next = capacity ? capacity * 2 : 16;
            char **grown = (char **)realloc(stems, next * sizeof(char *));
            if (!grown) {
                free(stem);
                closedir(dir);
                for (size_t i = 0; i < count; ++i) free(stems[i]);
                free(stems);
                return 0;
            }
            stems = grown;
            capacity = next;
        }
        stems[count++] = stem;
    }
    closedir(dir);
    qsort(stems, count, sizeof(char *), compare_stems);
    *stems_out = stems;
    *count_out = count;
    return 1;
}

int main(void) {
    cfx_instance_t *instance = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) == CFX_STATUS_OK);
    const char *languages[] = {"conf", "ini", "cfx"};
    const char *categories[] = {"valid", "invalid", "canonical", "lossless", "limits"};
    int failures = 0;
    for (size_t l = 0; l < 3; ++l) {
        for (size_t c = 0; c < 5; ++c) {
            char directory[512];
            (void)snprintf(directory, sizeof(directory), "%s/tests/fixtures/spec/%s/%s", CFX_SOURCE_DIR, languages[l], categories[c]);
            const char *extension = !strcmp(languages[l], "conf") ? ".conf" : !strcmp(languages[l], "ini") ? ".ini" : ".cfx";
            char **stems = NULL;
            size_t stem_count = 0;
            if (!collect_source_stems(directory, extension, &stems, &stem_count)) {
                fprintf(stderr, "CFX_DISCOVERY failed %s/%s: missing or unreadable category directory\n", languages[l], categories[c]);
                failures += 1;
                continue;
            }
            for (size_t i = 0; i < stem_count; ++i) {
                char case_id[512];
                (void)snprintf(case_id, sizeof(case_id), "%s/%s/%s", languages[l], categories[c], stems[i]);
                int okay = run_fixture(instance, languages[l], categories[c], stems[i]);
                printf("CFX_CASE %s %s\n", case_id, okay ? "passed" : "failed");
                fflush(stdout);
                if (!okay) {
                    fprintf(stderr, "CFX_CASE %s failed\n", case_id);
                    failures += 1;
                }
                free(stems[i]);
            }
            free(stems);
        }
    }
    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    return failures ? 1 : 0;
}
