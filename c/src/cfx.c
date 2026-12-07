/* C17 implementation of the public CFX ABI.
 *
 * The parser builds a semantic tree and retains the original source for
 * lossless documents. Handle ownership and borrowed-view lifetimes are
 * documented in docs/c-abi-specification.md.
 */
#if !defined(_WIN32) && !defined(_POSIX_C_SOURCE)
#define _POSIX_C_SOURCE 200809L
#endif

#include "cfx.h"

#include <ctype.h>
#include <errno.h>
#include <fenv.h>
#include <float.h>
#include <inttypes.h>
#include <limits.h>
#include <locale.h>
#include <math.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

_Static_assert(sizeof(double) == sizeof(uint64_t) && FLT_RADIX == 2 &&
                   DBL_MANT_DIG == 53 && DBL_MAX_EXP == 1024,
               "CFX requires an IEEE 754 binary64 double");

#define CFX_MAGIC UINT64_C(0x43465848414e444c)
typedef struct cfx_object cfx_object;
typedef struct cfx_node cfx_node;
typedef struct cfx_entry cfx_entry;
typedef struct cfx_array cfx_array;
typedef struct cfx_path_part cfx_path_part;

typedef struct cfx_document cfx_document_t;
typedef enum {
    CFX_DOCUMENT_LAYER_SEMANTIC,
    CFX_DOCUMENT_LAYER_LOSSLESS
} cfx_document_layer_t;
typedef enum {
    CFX_OUTPUT_CANONICAL,
    CFX_OUTPUT_LOSSLESS
} cfx_output_format_t;

struct cfx_object {
    uint64_t magic;
    uint8_t live;
    uint8_t kind;
    cfx_instance_t *instance;
    cfx_object *next;
};

struct cfx_instance {
    cfx_object object;
    cfx_allocate_fn allocate;
    cfx_deallocate_fn deallocate;
    void *allocator_user_data;
    uint64_t children;
    cfx_object *objects;
};

typedef struct {
    uint64_t input_bytes, nesting_depth, total_values, table_entries;
    uint64_t array_elements, string_bytes, key_bytes;
    uint64_t retained_comment_bytes, output_bytes;
} cfx_limits;

struct cfx_parse_options {
    cfx_object object;
    cfx_limits limits;
};

struct cfx_path_part { uint8_t *data; uint64_t size; };
struct cfx_path {
    cfx_object object;
    uint64_t count;
    cfx_path_part *parts;
};

struct cfx_entry { uint8_t *key; uint64_t key_size; cfx_node *value; uint64_t source_offset; };
struct cfx_array { uint64_t count; cfx_node **items; };
struct cfx_node {
    cfx_value_kind_t kind;
    uint8_t *string;
    uint64_t string_size;
    int64_t integer;
    uint64_t float_bits;
    uint8_t boolean;
    cfx_array array;
    cfx_entry *entries;
    uint64_t entry_count;
    uint64_t entry_capacity;
    uint8_t closed;
    uint8_t open_array;
    uint8_t has_assertion;
    uint8_t *assertion;
    uint64_t assertion_size;
    uint64_t source_offset;
    uint64_t insert_offset;
    uint64_t indent_offset;
    uint64_t indent_size;
    cfx_document_t *document;
    cfx_instance_t *instance;
};

struct cfx_document {
    cfx_object object;
    cfx_mode_t mode;
    cfx_document_layer_t layer;
    cfx_limits limits;
    uint8_t *source;
    uint64_t source_size;
    cfx_node *root;
    uint64_t revision;
    uint64_t generation;
    cfx_value_t *root_value;
    cfx_value_t **values;
    uint64_t value_count;
    uint64_t value_capacity;
};

struct cfx_value { cfx_object object; cfx_document_t *document; cfx_node *node; uint64_t generation; };
struct cfx_value_builder {
    cfx_object object;
    cfx_node *node;
};
struct cfx_iterator {
    cfx_object object;
    cfx_document_t *document;
    cfx_node *table;
    uint64_t index;
    uint64_t generation;
};
struct cfx_buffer { cfx_object object; uint8_t *data; uint64_t size; };
struct cfx_error {
    cfx_object object;
    cfx_error_code_t code;
    uint8_t *message;
    uint64_t message_size;
    uint8_t position_present;
    uint64_t offset, line, column;
    uint8_t first_present;
    uint64_t first_offset, first_line, first_column;
    cfx_allocate_fn orphan_allocate;
    cfx_deallocate_fn orphan_deallocate;
    void *orphan_user_data;
};

enum { OBJ_OPTIONS = 1, OBJ_PATH, OBJ_DOCUMENT, OBJ_VALUE, OBJ_BUILDER, OBJ_ITERATOR, OBJ_BUFFER, OBJ_ERROR };

static const cfx_limits default_limits = {
    CFX_DEFAULT_LIMIT_INPUT_BYTES, CFX_DEFAULT_LIMIT_NESTING_DEPTH,
    CFX_DEFAULT_LIMIT_TOTAL_VALUES, CFX_DEFAULT_LIMIT_TABLE_ENTRIES,
    CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS, CFX_DEFAULT_LIMIT_STRING_BYTES,
    CFX_DEFAULT_LIMIT_KEY_BYTES, CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES,
    CFX_DEFAULT_LIMIT_OUTPUT_BYTES
};

static void *mem_alloc(cfx_instance_t *instance, uint64_t size) {
    if (!instance || size == 0) return NULL;
    if (instance->allocate) return instance->allocate(instance->allocator_user_data, size);
    if (size > (uint64_t)SIZE_MAX) return NULL;
    return malloc((size_t)size);
}
static void mem_free(cfx_instance_t *instance, void *pointer) {
    if (!instance || !pointer) return;
    if (instance->deallocate) instance->deallocate(instance->allocator_user_data, pointer);
    else free(pointer);
}
static int add_u64(uint64_t a, uint64_t b, uint64_t *out) { if (UINT64_MAX - a < b) return 0; *out = a + b; return 1; }
static int mul_u64(uint64_t a, uint64_t b, uint64_t *out) { if (a && b > UINT64_MAX / a) return 0; *out = a * b; return 1; }
static int view_ok(const uint8_t *data, uint64_t size) { return data != NULL || size == 0; }

static cfx_error_code_t code_for_status(cfx_status_t status) {
    switch (status) {
    case CFX_STATUS_INVALID_MODE: return CFX_ERROR_INVALID_MODE;
    case CFX_STATUS_RESOURCE_LIMIT: return CFX_ERROR_RESOURCE_LIMIT;
    case CFX_STATUS_UNSUPPORTED_REPRESENTATION: return CFX_ERROR_UNSUPPORTED_REPRESENTATION;
    case CFX_STATUS_IO_FAILURE: return CFX_ERROR_IO_FAILURE;
    case CFX_STATUS_ABI_MISUSE:
    case CFX_STATUS_ITERATOR_INVALIDATED: return CFX_ERROR_ABI_MISUSE;
    case CFX_STATUS_UNSUPPORTED_ABI_VERSION: return CFX_ERROR_UNSUPPORTED_VERSION;
    case CFX_STATUS_STALE_REVISION: return CFX_ERROR_INVALID_EDIT_OPERATION;
    default: return CFX_ERROR_INVALID_ARGUMENT;
    }
}

static int object_valid(const cfx_object *object, uint8_t kind) {
    return object && object->magic == CFX_MAGIC && object->live && object->kind == kind && object->instance &&
           object->instance->object.magic == CFX_MAGIC && object->instance->object.live;
}
static void register_object(cfx_instance_t *instance, cfx_object *object, uint8_t kind) {
    object->magic = CFX_MAGIC; object->live = 1; object->kind = kind; object->instance = instance;
    object->next = instance->objects; instance->objects = object; instance->children++;
}
static void unregister_object(cfx_object *object) { if (object && object->live) { object->live = 0; if (object->instance && object->instance->children) object->instance->children--; } }

static cfx_status_t make_error(cfx_instance_t *instance, cfx_error_code_t code, const char *message,
                               uint64_t offset, uint64_t line, uint64_t column,
                               const uint64_t *first, cfx_error_t **out_error) {
    if (!out_error) return CFX_STATUS_OK;
    *out_error = NULL;
    cfx_error_t *error = (cfx_error_t *)mem_alloc(instance, sizeof(*error));
    if (!error) return CFX_STATUS_OUT_OF_MEMORY;
    memset(error, 0, sizeof(*error)); register_object(instance, &error->object, OBJ_ERROR);
    error->code = code;
    if (message) {
        error->message_size = (uint64_t)strlen(message);
        if (error->message_size) {
            error->message = (uint8_t *)mem_alloc(instance, error->message_size + 1);
            if (!error->message) { unregister_object(&error->object); return CFX_STATUS_OUT_OF_MEMORY; }
            memcpy(error->message, message, (size_t)error->message_size); error->message[error->message_size] = 0;
        }
    }
    error->position_present = line != 0; error->offset = offset; error->line = line; error->column = column;
    if (first) { error->first_present = 1; error->first_offset = first[0]; error->first_line = first[1]; error->first_column = first[2]; }
    *out_error = error; return CFX_STATUS_OK;
}
static cfx_status_t fail(cfx_instance_t *instance, cfx_status_t status, const char *message,
                         uint64_t offset, uint64_t line, uint64_t column, cfx_error_t **out_error) {
    (void)offset; (void)line; (void)column;
    cfx_status_t result = make_error(instance, code_for_status(status), message,
                                     0, 0, 0, NULL, out_error);
    return result == CFX_STATUS_OUT_OF_MEMORY ? result : status;
}
static void clear_error(cfx_error_t **out_error) { if (out_error) *out_error = NULL; }

static void destroy_node(cfx_instance_t *instance, cfx_node *node) {
    if (!node) return;
    mem_free(instance, node->string); mem_free(instance, node->assertion);
    for (uint64_t i = 0; i < node->entry_count; i++) { mem_free(instance, node->entries[i].key); destroy_node(instance, node->entries[i].value); }
    mem_free(instance, node->entries); for (uint64_t i = 0; i < node->array.count; i++) destroy_node(instance, node->array.items[i]);
    mem_free(instance, node->array.items); mem_free(instance, node);
}
static cfx_node *new_node(cfx_instance_t *instance, cfx_value_kind_t kind) {
    cfx_node *node = (cfx_node *)mem_alloc(instance, sizeof(*node)); if (!node) return NULL;
    memset(node, 0, sizeof(*node)); node->kind = kind; node->instance = instance; return node;
}
static int copy_bytes(cfx_instance_t *instance, const uint8_t *data, uint64_t size, uint8_t **out) {
    *out = NULL; if (!view_ok(data, size)) return 0; if (!size) return 1; if (size == UINT64_MAX) return 0;
    *out = (uint8_t *)mem_alloc(instance, size + 1); if (!*out) return 0; memcpy(*out, data, (size_t)size); (*out)[size] = 0; return 1;
}
static int set_node_string(cfx_instance_t *instance, cfx_node *node, const uint8_t *data, uint64_t size) {
    uint8_t *copy = NULL; if (!copy_bytes(instance, data, size, &copy)) return 0; mem_free(instance, node->string); node->string = copy; node->string_size = size; return 1;
}
static int key_equal(const cfx_entry *entry, const uint8_t *key, uint64_t size) { return entry->key_size == size && (size == 0 || memcmp(entry->key, key, (size_t)size) == 0); }
static cfx_node *table_lookup_node(cfx_node *table, const uint8_t *key, uint64_t size) {
    if (!table || table->kind != CFX_VALUE_KIND_TABLE) return NULL;
    for (uint64_t i = 0; i < table->entry_count; i++) if (key_equal(&table->entries[i], key, size)) return table->entries[i].value; return NULL;
}
static cfx_entry *table_find_entry(cfx_node *table, const uint8_t *key, uint64_t size) {
    if (!table || table->kind != CFX_VALUE_KIND_TABLE) return NULL;
    for (uint64_t i = 0; i < table->entry_count; i++) if (key_equal(&table->entries[i], key, size)) return &table->entries[i];
    return NULL;
}
static int table_set_node(cfx_instance_t *instance, cfx_node *table, const uint8_t *key, uint64_t size, cfx_node *value, uint64_t offset) {
    if (!table || table->kind != CFX_VALUE_KIND_TABLE || !view_ok(key, size)) return 0;
    for (uint64_t i = 0; i < table->entry_count; i++) if (key_equal(&table->entries[i], key, size)) return 0;
    if (table->entry_count == table->entry_capacity) {
        uint64_t cap = table->entry_capacity ? table->entry_capacity * 2 : 8; if (cap < table->entry_count + 1) cap = table->entry_count + 1;
        uint64_t bytes; if (!mul_u64(cap, sizeof(cfx_entry), &bytes)) return 0;
        cfx_entry *entries = (cfx_entry *)mem_alloc(instance, bytes); if (!entries) return 0;
        if (table->entries) memcpy(entries, table->entries, (size_t)(table->entry_count * sizeof(cfx_entry))); mem_free(instance, table->entries); table->entries = entries; table->entry_capacity = cap;
    }
    uint8_t *copy = NULL; if (!copy_bytes(instance, key, size, &copy)) return 0;
    table->entries[table->entry_count++] = (cfx_entry){copy, size, value, offset}; return 1;
}
static int array_append(cfx_instance_t *instance, cfx_node *array, cfx_node *value) {
    uint64_t count = array->array.count + 1, bytes; if (!mul_u64(count, sizeof(cfx_node *), &bytes)) return 0;
    cfx_node **items = (cfx_node **)mem_alloc(instance, bytes); if (!items) return 0; if (array->array.items) memcpy(items, array->array.items, (size_t)(array->array.count * sizeof(cfx_node *))); items[array->array.count] = value; mem_free(instance, array->array.items); array->array.items = items; array->array.count = count; return 1;
}

static int utf8_decode(const uint8_t *s, uint64_t n, uint64_t *used, uint32_t *r) {
    if (!n) return 0; uint8_t b = s[0]; uint32_t value; uint64_t need;
    if (b < 0x80) { *used = 1; *r = b; return 1; }
    if (b >= 0xc2 && b <= 0xdf) { value = b & 0x1f; need = 2; }
    else if (b >= 0xe0 && b <= 0xef) { value = b & 0x0f; need = 3; }
    else if (b >= 0xf0 && b <= 0xf4) { value = b & 7; need = 4; }
    else return 0;
    if (n < need) return 0;
    for (uint64_t i = 1; i < need; i++) { if ((s[i] & 0xc0) != 0x80) return 0; value = (value << 6) | (s[i] & 0x3f); }
    if ((need == 3 && value < 0x800) || (need == 4 && value < 0x10000) || value > 0x10ffff || (value >= 0xd800 && value <= 0xdfff)) return 0;
    *used = need; *r = value; return 1;
}
static int validate_utf8(const uint8_t *data, uint64_t size, uint64_t *bad) { uint64_t p = 0, used; uint32_t r; while (p < size) { if (!utf8_decode(data + p, size - p, &used, &r)) { *bad = p; return 0; } p += used; } return 1; }
static int control_scalar(uint32_t r) { return r < 0x20 || (r >= 0x7f && r <= 0x9f); }
static void position(const uint8_t *data, uint64_t size, uint64_t offset, uint64_t *line, uint64_t *column) {
    uint64_t p = 0, used; uint32_t r; *line = 1; *column = 1; if (size >= 3 && data[0] == 0xef && data[1] == 0xbb && data[2] == 0xbf) p = 3;
    while (p < offset && p < size) { if (data[p] == '\n') { (*line)++; *column = 1; p++; } else if (data[p] == '\r' && p + 1 < size && data[p+1] == '\n') { (*line)++; *column = 1; p += 2; } else if (utf8_decode(data+p, size-p, &used, &r) && p + used <= offset) { (*column)++; p += used; } else { (*column)++; p++; } }
}

typedef struct {
    cfx_instance_t *instance;
    cfx_document_t *document;
    const uint8_t *s;
    uint64_t n, p;
    cfx_limits limits;
    uint64_t total, entries, strings, keys, comments;
    cfx_error_t **error;
} parser;
static cfx_status_t parse_fail(parser *p, cfx_status_t status, cfx_error_code_t code, const char *message, uint64_t off) {
    uint64_t line, col; position(p->s, p->n, off, &line, &col); cfx_status_t made = make_error(p->instance, code, message, off, line, col, NULL, p->error); return made == CFX_STATUS_OUT_OF_MEMORY ? made : status;
}
static cfx_status_t parse_fail_first(parser *p, cfx_status_t status, cfx_error_code_t code,
                                     const char *message, uint64_t off, uint64_t first_off) {
    uint64_t line, col, first_line, first_col, first[3];
    position(p->s, p->n, off, &line, &col);
    position(p->s, p->n, first_off, &first_line, &first_col);
    first[0] = first_off; first[1] = first_line; first[2] = first_col;
    cfx_status_t made = make_error(p->instance, code, message, off, line, col, first, p->error);
    return made == CFX_STATUS_OUT_OF_MEMORY ? made : status;
}
static int limit_add(parser *p, uint64_t *counter, uint64_t amount, uint64_t limit, uint64_t off, cfx_status_t *status) { uint64_t next; if (!add_u64(*counter, amount, &next) || next > limit) { *status = parse_fail(p, CFX_STATUS_RESOURCE_LIMIT, CFX_ERROR_RESOURCE_LIMIT, "resource limit exceeded", off); return 0; } *counter = next; return 1; }
static cfx_status_t account_array_element(parser *p, const cfx_node *array, uint64_t off) { return array->array.count >= p->limits.array_elements ? parse_fail(p, CFX_STATUS_RESOURCE_LIMIT, CFX_ERROR_RESOURCE_LIMIT, "resource limit exceeded", off) : CFX_STATUS_OK; }
static int is_bare_start(uint8_t b) { return b == '_' || b == '-' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z'); }
static int is_bare_char(uint8_t b) { return is_bare_start(b) || (b >= '0' && b <= '9'); }
static int hexval(uint8_t b) { if (b >= '0' && b <= '9') return b - '0'; if (b >= 'a' && b <= 'f') return b - 'a' + 10; if (b >= 'A' && b <= 'F') return b - 'A' + 10; return -1; }
static int append_utf8(cfx_instance_t *i, uint8_t **buf, uint64_t *len, uint64_t *cap, uint32_t r) {
    uint8_t tmp[4]; uint64_t n = r < 0x80 ? 1 : r < 0x800 ? 2 : r < 0x10000 ? 3 : 4;
    if (n == 1) tmp[0] = (uint8_t)r; else if (n == 2) { tmp[0] = (uint8_t)(0xc0 | (r >> 6)); tmp[1] = (uint8_t)(0x80 | (r & 63)); } else if (n == 3) { tmp[0] = (uint8_t)(0xe0 | (r >> 12)); tmp[1] = (uint8_t)(0x80 | ((r >> 6) & 63)); tmp[2] = (uint8_t)(0x80 | (r & 63)); } else { tmp[0] = (uint8_t)(0xf0 | (r >> 18)); tmp[1] = (uint8_t)(0x80 | ((r >> 12) & 63)); tmp[2] = (uint8_t)(0x80 | ((r >> 6) & 63)); tmp[3] = (uint8_t)(0x80 | (r & 63)); }
    uint64_t need; if (!add_u64(*len, n, &need)) return 0; if (need > *cap) { uint64_t next = *cap ? *cap * 2 : 32; while (next < need) { if (next > UINT64_MAX / 2) { next = need; break; } next *= 2; } uint8_t *nb = (uint8_t *)mem_alloc(i, next); if (!nb) return 0; if (*buf) memcpy(nb, *buf, (size_t)*len); mem_free(i, *buf); *buf = nb; *cap = next; } memcpy(*buf + *len, tmp, (size_t)n); *len = need; return 1;
}

static cfx_status_t parse_string(parser *p, cfx_node **out, int quoted_key);
static cfx_status_t parse_value(parser *p, cfx_node **out, uint64_t depth);
static cfx_status_t parse_cfx_key(parser *p, uint8_t **out, uint64_t *size) {
    *out = NULL; *size = 0; uint64_t start = p->p;
    if (p->p < p->n) {
        uint8_t first = p->s[p->p];
        if (first == '"') { cfx_node *node = NULL; uint64_t saved_strings = p->strings; cfx_status_t st = parse_string(p, &node, 1); p->strings = saved_strings; if (st != CFX_STATUS_OK) return st; *out = node->string; *size = node->string_size; node->string = NULL; destroy_node(p->instance, node); }
        else {
            if (!is_bare_start(first)) return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY, "invalid key", p->p);
            while (p->p < p->n) { uint8_t current = p->s[p->p]; if (!is_bare_char(current)) break; p->p++; }
            if (p->p - start == 3 && !memcmp(p->s + start, "---", 3))
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                  "array entry separator is not a key", start);
            if (!copy_bytes(p->instance, p->s + start, p->p - start, out)) return CFX_STATUS_OUT_OF_MEMORY; *size = p->p - start;
        }
    } else return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY, "invalid key", p->p);
    cfx_status_t st = CFX_STATUS_OK; if (!limit_add(p, &p->keys, *size, p->limits.key_bytes, start, &st)) { mem_free(p->instance, *out); *out = NULL; return st; } return CFX_STATUS_OK;
}
static cfx_status_t parse_string(parser *p, cfx_node **out, int quoted_key) {
    uint64_t start = p->p; int multi = p->p + 2 < p->n && p->s[p->p] == '"' && p->s[p->p+1] == '"' && p->s[p->p+2] == '"'; uint64_t delim = multi ? 3 : 1; p->p += delim;
    uint8_t *buf = NULL; uint64_t len = 0, cap = 0;
    while (p->p < p->n) {
        if (multi ? (p->p + 2 < p->n && p->s[p->p] == '"' && p->s[p->p+1] == '"' && p->s[p->p+2] == '"') : p->s[p->p] == '"') { p->p += delim; cfx_node *n = new_node(p->instance, CFX_VALUE_KIND_STRING); if (!n) { mem_free(p->instance, buf); return CFX_STATUS_OUT_OF_MEMORY; } n->string = buf; n->string_size = len; n->source_offset = start; if (quoted_key && len == 0) { destroy_node(p->instance, n); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY, "empty quoted key", start); } *out = n; cfx_status_t st = CFX_STATUS_OK; if (!quoted_key && !limit_add(p, &p->strings, len, p->limits.string_bytes, start, &st)) { destroy_node(p->instance, n); return st; } return CFX_STATUS_OK; }
        uint8_t b = p->s[p->p];
        if (b == '\\') { uint64_t esc = p->p++; if (p->p >= p->n) { mem_free(p->instance, buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_ESCAPE, "invalid escape", esc); } uint8_t e = p->s[p->p++]; uint32_t r = 0;
            switch (e) { case '\\': r='\\'; break; case '"': r='"'; break; case 'b': r='\b'; break; case 'f': r='\f'; break; case 'n': r='\n'; break; case 'r': r='\r'; break; case 't': r='\t'; break;
            case 'u': case 'U': { uint64_t digits = e == 'u' ? 4 : 8; if (p->p + digits > p->n) { mem_free(p->instance, buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_ESCAPE, "invalid unicode escape", esc); } for (uint64_t j=0;j<digits;j++) { int h=hexval(p->s[p->p+j]); if (h<0) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_ESCAPE, "invalid unicode escape", esc); } r=(r<<4)|(uint32_t)h; } p->p += digits; if (r > 0x10ffff || (r >= 0xd800 && r <= 0xdfff)) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_ESCAPE, "invalid unicode scalar", esc); } break; }
            default: mem_free(p->instance, buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_ESCAPE, "invalid escape", esc); }
            if (quoted_key && control_scalar(r)) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY, "control in key", esc); } if (!append_utf8(p->instance,&buf,&len,&cap,r)) { mem_free(p->instance,buf); return CFX_STATUS_OUT_OF_MEMORY; } continue; }
        if (b == '\r') { if (p->p+1 >= p->n || p->s[p->p+1] != '\n') { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN, "bare carriage return", p->p); } if (!multi) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_STRING, "line ending in basic string", p->p); } p->p += 2; if (!append_utf8(p->instance,&buf,&len,&cap,'\n')) { mem_free(p->instance,buf); return CFX_STATUS_OUT_OF_MEMORY; } continue; }
        if (b == '\n') { if (!multi) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_STRING, "line ending in basic string", p->p); } p->p++; if (!append_utf8(p->instance,&buf,&len,&cap,'\n')) { mem_free(p->instance,buf); return CFX_STATUS_OUT_OF_MEMORY; } continue; }
        uint64_t used; uint32_t r; if (!utf8_decode(p->s+p->p,p->n-p->p,&used,&r)) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_UTF8, "invalid UTF-8", p->p); } if (control_scalar(r) && !(multi && r == '\t')) { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, quoted_key ? CFX_ERROR_INVALID_KEY : CFX_ERROR_INVALID_STRING, "control scalar", p->p); } if (!multi && r == '"') { mem_free(p->instance,buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_STRING, "invalid string", p->p); } if (!append_utf8(p->instance,&buf,&len,&cap,r)) { mem_free(p->instance,buf); return CFX_STATUS_OUT_OF_MEMORY; } p->p += used;
    }
    mem_free(p->instance, buf); return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_STRING, "unterminated string", start);
}

static cfx_status_t skip_full(parser *p) {
    for (;;) {
        while (p->p < p->n && (p->s[p->p] == ' ' || p->s[p->p] == '\t' || p->s[p->p] == '\n')) p->p++;
        if (p->p < p->n && p->s[p->p] == '\r') { if (p->p + 1 >= p->n || p->s[p->p+1] != '\n') return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN, "bare carriage return", p->p); p->p += 2; continue; }
         if (p->p < p->n && p->s[p->p] == '#') { uint64_t start=p->p; while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++; uint64_t comment_end=p->p;if(comment_end<p->n)comment_end+=p->s[comment_end]=='\r'&&comment_end+1<p->n&&p->s[comment_end+1]=='\n'?2:1;cfx_status_t st=CFX_STATUS_OK; if (p->document->layer==CFX_DOCUMENT_LAYER_LOSSLESS&&!limit_add(p,&p->comments,comment_end-start,p->limits.retained_comment_bytes,start,&st)) return st; continue; }
         if (p->p + 1 < p->n && p->s[p->p] == '/' && p->s[p->p+1] == '/') { uint64_t start=p->p; p->p += 2; while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++; uint64_t comment_end=p->p;if(comment_end<p->n)comment_end+=p->s[comment_end]=='\r'&&comment_end+1<p->n&&p->s[comment_end+1]=='\n'?2:1;cfx_status_t st=CFX_STATUS_OK; if (p->document->layer==CFX_DOCUMENT_LAYER_LOSSLESS&&!limit_add(p,&p->comments,comment_end-start,p->limits.retained_comment_bytes,start,&st)) return st; continue; }
        if (p->p + 1 < p->n && p->s[p->p] == '/' && p->s[p->p+1] == '*') { uint64_t start = p->p; p->p += 2; while (p->p + 1 < p->n && !(p->s[p->p] == '*' && p->s[p->p+1] == '/')) p->p++; if (p->p + 1 >= p->n) return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN, "unterminated block comment", start); p->p += 2; cfx_status_t st=CFX_STATUS_OK; if (p->document->layer==CFX_DOCUMENT_LAYER_LOSSLESS&&!limit_add(p,&p->comments,p->p-start,p->limits.retained_comment_bytes,start,&st)) return st; continue; }
        break;
    }
    if (p->p + 1 < p->n && p->s[p->p] == '*' && p->s[p->p+1] == '/') return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN, "stray block-comment terminator", p->p);
    return CFX_STATUS_OK;
}
static cfx_status_t skip_inline(parser *p) {
    for (;;) {
        while (p->p < p->n && (p->s[p->p] == ' ' || p->s[p->p] == '\t')) p->p++;
         if (p->p + 1 < p->n && p->s[p->p] == '/' && p->s[p->p+1] == '*') { uint64_t start=p->p; p->p += 2; while (p->p+1 < p->n && !(p->s[p->p]=='*' && p->s[p->p+1]=='/')) p->p++; if (p->p+1 >= p->n) return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"unterminated block comment",start); p->p += 2; cfx_status_t st=CFX_STATUS_OK;if(p->document->layer==CFX_DOCUMENT_LAYER_LOSSLESS&&!limit_add(p,&p->comments,p->p-start,p->limits.retained_comment_bytes,start,&st))return st; continue; }
        break;
    }
    return CFX_STATUS_OK;
}
static cfx_status_t account_retained_comment(parser *p, uint64_t start, uint64_t end) {
    if (p->document->layer != CFX_DOCUMENT_LAYER_LOSSLESS) return CFX_STATUS_OK;
    cfx_status_t status = CFX_STATUS_OK;
    limit_add(p, &p->comments, end - start, p->limits.retained_comment_bytes, start, &status);
    return status;
}
static cfx_status_t account_line_comment(parser *p, uint64_t start) {
    uint64_t end=p->p;
    if(end<p->n) end+=p->s[end]=='\r'&&end+1<p->n&&p->s[end+1]=='\n'?2:1;
    return account_retained_comment(p, start, end);
}
static int numeric_candidate_char(uint8_t b) { return (b >= '0' && b <= '9') || b == '.' || b == 'e' || b == 'E' || b == '+' || b == '-'; }
static int nonzero_significand(const char *text) {
    for (; *text && *text != 'e' && *text != 'E'; ++text) {
        if (*text >= '1' && *text <= '9') return 1;
    }
    return 0;
}

typedef struct {
    fenv_t environment;
#if defined(_WIN32)
    _locale_t locale;
#else
    locale_t locale;
    locale_t previous_locale;
#endif
} float_conversion;

/* Decimal syntax and rounding are fixed by CFX. Limit the temporary settings
 * to libc conversions so callers and allocator callbacks see their own state. */
static void float_conversion_end(float_conversion *conversion) {
#if defined(_WIN32)
    if (conversion->locale) _free_locale(conversion->locale);
#else
    if (conversion->previous_locale) uselocale(conversion->previous_locale);
    if (conversion->locale) freelocale(conversion->locale);
#endif
    fesetenv(&conversion->environment);
}

static int float_conversion_begin(float_conversion *conversion) {
    if (feholdexcept(&conversion->environment) != 0) return 0;
#if defined(_WIN32)
    conversion->locale = _create_locale(LC_NUMERIC, "C");
    const int have_locale = conversion->locale != NULL;
#else
    conversion->locale = newlocale(LC_NUMERIC_MASK, "C", (locale_t)0);
    conversion->previous_locale = conversion->locale ? uselocale(conversion->locale) : (locale_t)0;
    const int have_locale = conversion->previous_locale != (locale_t)0;
#endif
    if (have_locale && fesetround(FE_TONEAREST) == 0) return 1;
    float_conversion_end(conversion);
    return 0;
}

static double float_conversion_parse(const float_conversion *conversion, const char *text, char **end) {
#if defined(_WIN32)
    return _strtod_l(text, end, conversion->locale);
#else
    (void)conversion;
    return strtod(text, end);
#endif
}

static int float_conversion_format(const float_conversion *conversion, char *text, size_t size,
                                   int precision, double value) {
#if defined(_WIN32)
    return _snprintf_l(text, size, "%.*g", conversion->locale, precision, value);
#else
    (void)conversion;
    return snprintf(text, size, "%.*g", precision, value);
#endif
}
static int nonfinite_token(const uint8_t *s, uint64_t n) {
    return (n==3 && (!memcmp(s,"NaN",3)||!memcmp(s,"nan",3))) ||
           (n==3 && (!memcmp(s,"Inf",3)||!memcmp(s,"inf",3))) ||
           (n==8 && (!memcmp(s,"Infinity",8)||!memcmp(s,"infinity",8))) ||
           (n==4 && (!memcmp(s,"-Inf",4)||!memcmp(s,"-inf",4))) ||
           (n==9 && (!memcmp(s,"-Infinity",9)||!memcmp(s,"-infinity",9)));
}
static int integer_exact_binary64(int64_t integer) {
    double converted = (double)integer;
    if (!isfinite(converted) || converted >= 9223372036854775808.0 || converted < -9223372036854775808.0) return 0;
    return (int64_t)converted == integer;
}
static int valid_integer(const uint8_t *s, uint64_t n) { uint64_t i = s[0] == '-' ? 1 : 0; if (i >= n || (n-i > 1 && s[i] == '0')) return 0; for (;i<n;i++) if (s[i] < '0' || s[i] > '9') return 0; return 1; }
static int valid_float(const uint8_t *s, uint64_t n) {
    uint64_t begin=s[0]=='-'?1:0, dot=UINT64_MAX, exp=UINT64_MAX; if (begin>=n) return 0;
    for (uint64_t i=begin;i<n;i++) { uint8_t c=s[i]; if(c=='.'){if(dot!=UINT64_MAX)return 0;dot=i;}else if(c=='e'||c=='E'){if(exp!=UINT64_MAX)return 0;exp=i;}else if(c=='+'||c=='-'){if(!(exp!=UINT64_MAX&&i==exp+1))return 0;}else if(c<'0'||c>'9')return 0; }
    uint64_t body_end=exp==UINT64_MAX?n:exp; uint64_t integer_end=dot==UINT64_MAX?body_end:dot; if(body_end<=begin||integer_end<=begin||(integer_end-begin>1&&s[begin]=='0'))return 0; if(dot!=UINT64_MAX&&dot+1>=body_end)return 0; if(exp!=UINT64_MAX){if(exp+1>=n)return 0;if((s[exp+1]=='+'||s[exp+1]=='-')&&exp+2>=n)return 0;} return dot!=UINT64_MAX||exp!=UINT64_MAX;
}
static cfx_status_t parse_number(parser *p, cfx_node **out) {
    const uint64_t start = p->p;
    while (p->p < p->n && numeric_candidate_char(p->s[p->p])) ++p->p;
    const uint64_t n = p->p - start;
    if (!n) return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_NUMBER, "invalid number", start);
    const uint8_t *number = p->s + start;
    if (nonfinite_token(number, n)) {
        return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_NONFINITE_FLOAT, "non-finite float", start);
    }

    if (memchr(number, '.', (size_t)n) || memchr(number, 'e', (size_t)n) || memchr(number, 'E', (size_t)n)) {
        if (!valid_float(number, n)) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_NUMBER, "invalid number", start);
        }
        char text[256];
        if (n >= sizeof(text)) {
            return fail(p->instance, CFX_STATUS_UNSUPPORTED_REPRESENTATION,
                        "float representation is too long", 0, 0, 0, p->error);
        }
        memcpy(text, number, (size_t)n);
        text[n] = '\0';
        float_conversion conversion;
        if (!float_conversion_begin(&conversion)) {
            return fail(p->instance, CFX_STATUS_UNSUPPORTED_REPRESENTATION,
                        "could not configure float conversion", 0, 0, 0, p->error);
        }
        char *end = NULL;
        const double value = float_conversion_parse(&conversion, text, &end);
        float_conversion_end(&conversion);
        if (end != text + n || !isfinite(value)) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_NONFINITE_FLOAT, "non-finite float", start);
        }
        if (value == 0.0 && nonzero_significand(text)) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_FLOAT_UNDERFLOW, "float underflow", start);
        }
        cfx_node *node = new_node(p->instance, CFX_VALUE_KIND_FLOAT);
        if (!node) return CFX_STATUS_OUT_OF_MEMORY;
        memcpy(&node->float_bits, &value, sizeof(value));
        *out = node;
    } else {
        if (!valid_integer(number, n)) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_NUMBER, "invalid number", start);
        }
        char text[64];
        if (n >= sizeof(text)) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INTEGER_OVERFLOW, "integer overflow", start);
        }
        memcpy(text, number, (size_t)n);
        text[n] = '\0';
        char *end = NULL;
        errno = 0;
        const int64_t value = strtoll(text, &end, 10);
        if (errno == ERANGE || end != text + n) {
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INTEGER_OVERFLOW, "integer overflow", start);
        }
        cfx_node *node = new_node(p->instance, CFX_VALUE_KIND_INTEGER);
        if (!node) return CFX_STATUS_OUT_OF_MEMORY;
        node->integer = value;
        *out = node;
    }

    cfx_status_t status = CFX_STATUS_OK;
    if (!limit_add(p, &p->total, 1, p->limits.total_values, start, &status)) {
        destroy_node(p->instance, *out);
        *out = NULL;
    }
    return status;
}
static cfx_status_t parse_value(parser *p, cfx_node **out, uint64_t depth) {
    *out=NULL;if(depth>p->limits.nesting_depth)return parse_fail(p,CFX_STATUS_RESOURCE_LIMIT,CFX_ERROR_RESOURCE_LIMIT,"nesting depth exceeded",p->p);uint64_t start=p->p;
    if(p->p<p->n&&p->s[p->p]=='"'){cfx_status_t st=parse_string(p,out,0);if(st!=CFX_STATUS_OK)return st;cfx_status_t lim=CFX_STATUS_OK;if(!limit_add(p,&p->total,1,p->limits.total_values,start,&lim)){destroy_node(p->instance,*out);*out=NULL;return lim;}return CFX_STATUS_OK;}
    if(p->p<p->n&&(p->s[p->p]=='['||p->s[p->p]=='{')) {uint8_t open=p->s[p->p++],close=open=='['?']':'}';cfx_node *node=new_node(p->instance,open=='['?CFX_VALUE_KIND_ARRAY:CFX_VALUE_KIND_TABLE);if(!node)return CFX_STATUS_OUT_OF_MEMORY;node->source_offset=start;node->closed=open=='{';if(depth+1>p->limits.nesting_depth){destroy_node(p->instance,node);return parse_fail(p,CFX_STATUS_RESOURCE_LIMIT,CFX_ERROR_RESOURCE_LIMIT,"nesting depth exceeded",start);}cfx_status_t lim=CFX_STATUS_OK;if(!limit_add(p,&p->total,1,p->limits.total_values,start,&lim)){destroy_node(p->instance,node);return lim;}if((lim=skip_full(p))!=CFX_STATUS_OK){destroy_node(p->instance,node);return lim;}if(p->p<p->n&&p->s[p->p]==close){p->p++;*out=node;return CFX_STATUS_OK;}
         for(;;){if(open=='['){cfx_node *child=NULL;cfx_status_t st=parse_value(p,&child,depth+1);if(st!=CFX_STATUS_OK){destroy_node(p->instance,node);return st;}if((lim=account_array_element(p,node,p->p))!=CFX_STATUS_OK){destroy_node(p->instance,child);destroy_node(p->instance,node);return lim;}if(!array_append(p->instance,node,child)){destroy_node(p->instance,child);destroy_node(p->instance,node);return CFX_STATUS_OUT_OF_MEMORY;}}
             else {uint8_t *key=NULL;uint64_t ks=0;cfx_status_t st=parse_cfx_key(p,&key,&ks);if(st!=CFX_STATUS_OK){destroy_node(p->instance,node);return st;}if((st=skip_inline(p))!=CFX_STATUS_OK){mem_free(p->instance,key);destroy_node(p->instance,node);return st;}if(p->p>=p->n||p->s[p->p++]!='='){mem_free(p->instance,key);destroy_node(p->instance,node);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"expected '='",p->p);}if((st=skip_full(p))!=CFX_STATUS_OK){mem_free(p->instance,key);destroy_node(p->instance,node);return st;}cfx_node *child=NULL;st=parse_value(p,&child,depth+1);if(st!=CFX_STATUS_OK){mem_free(p->instance,key);destroy_node(p->instance,node);return st;}cfx_entry *prior=table_find_entry(node,key,ks);if(prior){uint64_t first=prior->source_offset;mem_free(p->instance,key);destroy_node(p->instance,child);destroy_node(p->instance,node);return parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_DUPLICATE_KEY,"duplicate key",start,first);}if(!table_set_node(p->instance,node,key,ks,child,start)){mem_free(p->instance,key);destroy_node(p->instance,child);destroy_node(p->instance,node);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(p->instance,key);if(!limit_add(p,&p->entries,1,p->limits.table_entries,start,&lim)){destroy_node(p->instance,node);return lim;}}
            if((lim=skip_full(p))!=CFX_STATUS_OK){destroy_node(p->instance,node);return lim;}if(p->p<p->n&&p->s[p->p]==','){p->p++;if((lim=skip_full(p))!=CFX_STATUS_OK){destroy_node(p->instance,node);return lim;}if(p->p<p->n&&p->s[p->p]==close){p->p++;*out=node;return CFX_STATUS_OK;}continue;}if(p->p<p->n&&p->s[p->p]==close){p->p++;*out=node;return CFX_STATUS_OK;}destroy_node(p->instance,node);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"expected comma or closing delimiter",p->p);}
    }
    if(p->p+4<=p->n&&!memcmp(p->s+p->p,"true",4)&&(p->p+4==p->n||!is_bare_char(p->s[p->p+4]))){p->p+=4;*out=new_node(p->instance,CFX_VALUE_KIND_BOOLEAN);if(!*out)return CFX_STATUS_OUT_OF_MEMORY;(*out)->boolean=1;}
    else if(p->p+5<=p->n&&!memcmp(p->s+p->p,"false",5)&&(p->p+5==p->n||!is_bare_char(p->s[p->p+5]))){p->p+=5;*out=new_node(p->instance,CFX_VALUE_KIND_BOOLEAN);if(!*out)return CFX_STATUS_OUT_OF_MEMORY;}
     else if(p->p+4<=p->n&&!memcmp(p->s+p->p,"null",4)&&(p->p+4==p->n||!is_bare_char(p->s[p->p+4]))){p->p+=4;*out=new_node(p->instance,CFX_VALUE_KIND_NULL);if(!*out)return CFX_STATUS_OUT_OF_MEMORY;}
     else { uint64_t end=p->p; while(end<p->n && p->s[end]!=' ' && p->s[end]!='\t' && p->s[end]!='\n' && p->s[end]!='\r' && p->s[end]!=',' && p->s[end]!=']' && p->s[end]!='}') end++; if(nonfinite_token(p->s+p->p,end-p->p)) return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_NONFINITE_FLOAT,"non-finite float",p->p); return parse_number(p,out); }
     cfx_status_t lim=CFX_STATUS_OK;if(!limit_add(p,&p->total,1,p->limits.total_values,start,&lim)){destroy_node(p->instance,*out);*out=NULL;return lim;}return CFX_STATUS_OK;
}
static cfx_status_t path_add(cfx_instance_t *i,uint8_t ***parts,uint64_t **sizes,uint64_t *count,uint8_t *part,uint64_t size){uint64_t n=*count+1,b1,b2;if(!mul_u64(n,sizeof(uint8_t *),&b1)||!mul_u64(n,sizeof(uint64_t),&b2))return CFX_STATUS_OUT_OF_MEMORY;uint8_t **np=(uint8_t **)mem_alloc(i,b1);uint64_t *ns=(uint64_t *)mem_alloc(i,b2);if(!np||!ns){mem_free(i,np);mem_free(i,ns);return CFX_STATUS_OUT_OF_MEMORY;}if(*parts)memcpy(np,*parts,(size_t)(*count*sizeof(uint8_t *)));if(*sizes)memcpy(ns,*sizes,(size_t)(*count*sizeof(uint64_t)));np[*count]=part;ns[*count]=size;mem_free(i,*parts);mem_free(i,*sizes);*parts=np;*sizes=ns;*count=n;return CFX_STATUS_OK;}
static void free_path_parts(cfx_instance_t *i,uint8_t **parts,uint64_t *sizes,uint64_t n){for(uint64_t k=0;k<n;k++)mem_free(i,parts[k]);mem_free(i,parts);mem_free(i,sizes);}
static cfx_status_t path_add_copy(cfx_instance_t *i,uint8_t ***parts,uint64_t **sizes,uint64_t *count,const uint8_t *part,uint64_t size){uint8_t *copy=NULL;if(!copy_bytes(i,part,size,&copy))return CFX_STATUS_OUT_OF_MEMORY;cfx_status_t st=path_add(i,parts,sizes,count,copy,size);if(st!=CFX_STATUS_OK)mem_free(i,copy);return st;}
static cfx_status_t path_add_index(cfx_instance_t *i,uint8_t ***parts,uint64_t **sizes,uint64_t *count,uint64_t index){char text[32];int n=snprintf(text,sizeof(text),"%" PRIu64,index);if(n<0||(size_t)n>=sizeof(text))return CFX_STATUS_OUT_OF_MEMORY;uint8_t *part=(uint8_t *)mem_alloc(i,(uint64_t)n+1);if(!part)return CFX_STATUS_OUT_OF_MEMORY;part[0]=0;memcpy(part+1,text,(size_t)n);cfx_status_t st=path_add(i,parts,sizes,count,part,(uint64_t)n+1);if(st!=CFX_STATUS_OK)mem_free(i,part);return st;}
static cfx_status_t path_extend_copy(cfx_instance_t *i,uint8_t ***parts,uint64_t **sizes,uint64_t *count,uint8_t **source,uint64_t *source_sizes,uint64_t source_count){for(uint64_t k=0;k<source_count;k++){cfx_status_t st=path_add_copy(i,parts,sizes,count,source[k],source_sizes[k]);if(st!=CFX_STATUS_OK)return st;}return CFX_STATUS_OK;}
static int path_index_value(const uint8_t *data,uint64_t size,uint64_t *out){if(!data||!size)return 0;uint64_t begin=data[0]==0?1:0;if(begin>=size)return 0;uint64_t value=0;for(uint64_t i=begin;i<size;i++){if(data[i]<'0'||data[i]>'9')return 0;uint64_t digit=(uint64_t)(data[i]-'0');if(value>(UINT64_MAX-digit)/10)return 0;value=value*10+digit;}*out=value;return 1;}
static int internal_index_value(const uint8_t *data,uint64_t size,uint64_t *out){return size>1&&data&&data[0]==0&&path_index_value(data,size,out);}
static cfx_node *lookup_parts_node(cfx_node *root,uint8_t **parts,uint64_t *sizes,uint64_t count){cfx_node *node=root;for(uint64_t i=0;i<count;i++){if(!node)return NULL;if(node->kind==CFX_VALUE_KIND_TABLE)node=table_lookup_node(node,parts[i],sizes[i]);else if(node->kind==CFX_VALUE_KIND_ARRAY){uint64_t index=0;if(!internal_index_value(parts[i],sizes[i],&index)||index>=node->array.count)return NULL;node=node->array.items[index];}else return NULL;}return node;}
static cfx_status_t parse_path(parser *p,uint8_t ***parts,uint64_t **sizes,uint64_t *count){*parts=NULL;*sizes=NULL;*count=0;for(;;){uint8_t *part=NULL;uint64_t size=0;cfx_status_t st=parse_cfx_key(p,&part,&size);if(st!=CFX_STATUS_OK){free_path_parts(p->instance,*parts,*sizes,*count);return st;}st=path_add(p->instance,parts,sizes,count,part,size);if(st!=CFX_STATUS_OK){mem_free(p->instance,part);free_path_parts(p->instance,*parts,*sizes,*count);return st;}st=skip_inline(p);if(st!=CFX_STATUS_OK){free_path_parts(p->instance,*parts,*sizes,*count);return st;}if(p->p<p->n&&p->s[p->p]=='.'){p->p++;continue;}break;}return CFX_STATUS_OK;}

static cfx_node *ensure_open_table(parser *p, cfx_node *root, uint8_t **parts, uint64_t *sizes, uint64_t count, uint64_t offset, cfx_status_t *status) {
     cfx_node *current = root;
     for (uint64_t i = 0; i < count; i++) {
         if (i + 1 > p->limits.nesting_depth) {
             *status = parse_fail(p, CFX_STATUS_RESOURCE_LIMIT, CFX_ERROR_RESOURCE_LIMIT,
                                  "nesting depth exceeded", offset);
             return NULL;
         }
         if (!current) {
             *status = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                  "scalar-table conflict", offset);
             return NULL;
         }
         if (current->kind == CFX_VALUE_KIND_ARRAY) {
             uint64_t index = 0;
             if (!internal_index_value(parts[i], sizes[i], &index) || index >= current->array.count) {
                 *status = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                      "array index does not identify an open table", offset);
                 return NULL;
             }
             current = current->array.items[index];
             if (!current || current->kind != CFX_VALUE_KIND_TABLE) {
                 *status = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                      "array index does not identify an open table", offset);
                 return NULL;
             }
             continue;
         }
         if (current->kind != CFX_VALUE_KIND_TABLE) {
             *status = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                  "scalar-table conflict", offset);
             return NULL;
         }
         cfx_node *child = table_lookup_node(current, parts[i], sizes[i]);
         cfx_entry *prior = table_find_entry(current, parts[i], sizes[i]);
         if (!child) {
             child = new_node(p->instance, CFX_VALUE_KIND_TABLE);
             if (!child) {
                 *status = CFX_STATUS_OUT_OF_MEMORY;
                 return NULL;
             }
             child->source_offset = offset;
             if (!limit_add(p, &p->total, 1, p->limits.total_values, offset, status)) {
                 destroy_node(p->instance, child);
                 return NULL;
             }
             if (!table_set_node(p->instance, current, parts[i], sizes[i], child, offset)) {
                 destroy_node(p->instance, child);
                 *status = CFX_STATUS_OUT_OF_MEMORY;
                 return NULL;
             }
             if (!limit_add(p, &p->entries, 1, p->limits.table_entries, offset, status)) {
                 return NULL;
             }
             current = child;
             continue;
         }
         if (child->kind == CFX_VALUE_KIND_ARRAY) {
             if (!child->open_array || child->array.count == 0) {
                 *status = parse_fail_first(p, CFX_STATUS_PARSE_ERROR,
                                             CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                             "scalar-table conflict", offset,
                                             prior ? prior->source_offset : offset);
                 return NULL;
             }
             if (i + 1 < count) {
                 uint64_t next_index = 0;
                 if (internal_index_value(parts[i + 1], sizes[i + 1], &next_index)) {
                     current = child;
                     continue;
                 }
             }
             current = child->array.items[child->array.count - 1];
             continue;
         }
         if (child->kind != CFX_VALUE_KIND_TABLE) {
             *status = parse_fail_first(p, CFX_STATUS_PARSE_ERROR,
                                         CFX_ERROR_SCALAR_TABLE_CONFLICT,
                                         "scalar-table conflict", offset,
                                         prior ? prior->source_offset : offset);
             return NULL;
         }
         if (child->closed) {
             *status = parse_fail_first(p, CFX_STATUS_PARSE_ERROR,
                                         CFX_ERROR_DUPLICATE_SECTION,
                                         "closed table conflict", offset,
                                         prior ? prior->source_offset : offset);
             return NULL;
         }
         current = child;
     }
     if (!current || current->kind != CFX_VALUE_KIND_TABLE) {
         *status = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_SCALAR_TABLE_CONFLICT,
                              "path does not identify a table", offset);
         return NULL;
     }
     *status = CFX_STATUS_OK;
     return current;
}
static cfx_status_t resolve_open_path(parser *p,uint8_t **parts,uint64_t *sizes,uint64_t count,uint64_t offset,uint8_t ***resolved,uint64_t **resolved_sizes,uint64_t *resolved_count){
    *resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;cfx_node *current=p->document->root;
    for(uint64_t i=0;i<count;i++){
        if(!current){for(uint64_t j=i;j<count;j++)if(path_add_copy(p->instance,resolved,resolved_sizes,resolved_count,parts[j],sizes[j])!=CFX_STATUS_OK)goto oom;return CFX_STATUS_OK;}
         if(current->kind==CFX_VALUE_KIND_ARRAY){uint64_t index=0;if(!internal_index_value(parts[i],sizes[i],&index)||index>=current->array.count){cfx_status_t st=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"array index does not identify an open table",offset);free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return st;}if(path_add_copy(p->instance,resolved,resolved_sizes,resolved_count,parts[i],sizes[i])!=CFX_STATUS_OK)goto oom;current=current->array.items[index];continue;}
        if(current->kind!=CFX_VALUE_KIND_TABLE){cfx_status_t st=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"scalar-table conflict",offset);free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return st;}
        cfx_node *child=table_lookup_node(current,parts[i],sizes[i]);cfx_entry *prior=table_find_entry(current,parts[i],sizes[i]);
        if(path_add_copy(p->instance,resolved,resolved_sizes,resolved_count,parts[i],sizes[i])!=CFX_STATUS_OK)goto oom;
        if(!child){for(uint64_t j=i+1;j<count;j++)if(path_add_copy(p->instance,resolved,resolved_sizes,resolved_count,parts[j],sizes[j])!=CFX_STATUS_OK)goto oom;return CFX_STATUS_OK;}
        if(child->kind==CFX_VALUE_KIND_ARRAY){if(!child->open_array||child->array.count==0){cfx_status_t st=parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"scalar-table conflict",offset,prior?prior->source_offset:offset);free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return st;}if(path_add_index(p->instance,resolved,resolved_sizes,resolved_count,child->array.count-1)!=CFX_STATUS_OK)goto oom;current=child->array.items[child->array.count-1];}
        else if(child->kind==CFX_VALUE_KIND_TABLE){if(child->closed){cfx_status_t st=parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_DUPLICATE_SECTION,"closed table conflict",offset,prior?prior->source_offset:offset);free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return st;}current=child;}
        else{cfx_status_t st=parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"scalar-table conflict",offset,prior?prior->source_offset:offset);free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return st;}
    }
    return CFX_STATUS_OK;
oom:
    free_path_parts(p->instance,*resolved,*resolved_sizes,*resolved_count);*resolved=NULL;*resolved_sizes=NULL;*resolved_count=0;return CFX_STATUS_OUT_OF_MEMORY;
}
static int path_has_array_scope(uint8_t **path,uint64_t *path_sizes,uint64_t path_count,uint8_t **base,uint64_t *base_sizes,uint64_t base_count){if(!base||path_count<base_count+1)return 0;for(uint64_t i=0;i<base_count;i++)if(path_sizes[i]!=base_sizes[i]||memcmp(path[i],base[i],(size_t)path_sizes[i]))return 0;uint64_t index=0;return internal_index_value(path[base_count],path_sizes[base_count],&index);}
static cfx_status_t append_open_array_entry(parser *p,uint8_t **base,uint64_t *base_sizes,uint64_t base_count,uint64_t offset,uint64_t *index_out){cfx_node *array=lookup_parts_node(p->document->root,base,base_sizes,base_count);if(!array||array->kind!=CFX_VALUE_KIND_ARRAY||!array->open_array)return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"array section path is not open",offset);if(base_count==UINT64_MAX||base_count+1>p->limits.nesting_depth)return parse_fail(p,CFX_STATUS_RESOURCE_LIMIT,CFX_ERROR_RESOURCE_LIMIT,"nesting depth exceeded",offset);uint64_t index=array->array.count;cfx_status_t st=CFX_STATUS_OK;if(!limit_add(p,&p->total,1,p->limits.total_values,offset,&st))return st;if((st=account_array_element(p,array,offset))!=CFX_STATUS_OK)return st;cfx_node *entry=new_node(p->instance,CFX_VALUE_KIND_TABLE);if(!entry)return CFX_STATUS_OUT_OF_MEMORY;entry->source_offset=offset;if(!array_append(p->instance,array,entry)){destroy_node(p->instance,entry);return CFX_STATUS_OUT_OF_MEMORY;}*index_out=index;return CFX_STATUS_OK;}
static int path_equal_part(const cfx_entry *entry,uint8_t *part,uint64_t size){return key_equal(entry,part,size);}
static cfx_status_t append_assertion(parser *p,cfx_node *node,uint8_t *name,uint64_t size,uint64_t offset) {
    for(uint64_t i=0;i<size;i++)if(name[i]>='A'&&name[i]<='Z')name[i]=(uint8_t)(name[i]-'A'+'a');
    const char *known[] = {"string","int","float","bool","number","null","array","table"}; int ok=0;for(size_t i=0;i<sizeof(known)/sizeof(known[0]);i++)if(strlen(known[i])==size&&!memcmp(known[i],name,(size_t)size))ok=1;if(!ok){mem_free(p->instance,name);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNKNOWN_ASSERTION,"unknown assertion",offset);}
    if(!((size==6&&!memcmp(name,"string",6)&&node->kind==CFX_VALUE_KIND_STRING)||(size==3&&!memcmp(name,"int",3)&&node->kind==CFX_VALUE_KIND_INTEGER)||(size==5&&!memcmp(name,"float",5)&&(node->kind==CFX_VALUE_KIND_FLOAT||(node->kind==CFX_VALUE_KIND_INTEGER&&integer_exact_binary64(node->integer))))||(size==4&&!memcmp(name,"bool",4)&&node->kind==CFX_VALUE_KIND_BOOLEAN)||(size==6&&!memcmp(name,"number",6)&&(node->kind==CFX_VALUE_KIND_INTEGER||node->kind==CFX_VALUE_KIND_FLOAT))||(size==4&&!memcmp(name,"null",4)&&node->kind==CFX_VALUE_KIND_NULL)||(size==5&&!memcmp(name,"array",5)&&node->kind==CFX_VALUE_KIND_ARRAY)||(size==5&&!memcmp(name,"table",5)&&node->kind==CFX_VALUE_KIND_TABLE))){mem_free(p->instance,name);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_ASSERTION_MISMATCH,"assertion mismatch",offset);}
     node->assertion=name;node->assertion_size=size;node->has_assertion=1;return CFX_STATUS_OK;
 }
static int exact_array_separator(const parser *p){return p->p+3<=p->n&&!memcmp(p->s+p->p,"---",3)&&(p->p+3==p->n||!is_bare_char(p->s[p->p+3]));}
static cfx_status_t parse_cfx_document_legacy(parser *p) {
    uint8_t **section = NULL;
    uint64_t *section_sizes = NULL;
    uint64_t section_count = 0;

    if (p->n >= 3 && p->s[0] == 0xef && p->s[1] == 0xbb && p->s[2] == 0xbf) p->p = 3;
    while (p->p < p->n) {
        cfx_status_t st = skip_full(p);
        if (st != CFX_STATUS_OK) {
            free_path_parts(p->instance, section, section_sizes, section_count);
            return st;
        }
        if (p->p >= p->n) break;
        uint64_t start = p->p;

        if (p->s[p->p] == '[') {
            p->p++;
            uint64_t section_key_offset = p->p;
            uint8_t **parts = NULL;
            uint64_t *sizes = NULL;
            uint64_t count = 0;
            st = parse_path(p, &parts, &sizes, &count);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            if (!count) {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY,
                                  "empty section", start);
            }
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            if (p->p >= p->n || p->s[p->p++] != ']') {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                  "expected section close", p->p);
            }
            cfx_node *table = ensure_open_table(p, p->document->root, parts, sizes, count,
                                                section_key_offset, &st);
            if (!table) {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            free_path_parts(p->instance, section, section_sizes, section_count);
            section = parts;
            section_sizes = sizes;
            section_count = count;
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
        } else {
            uint8_t **parts = NULL;
            uint64_t *sizes = NULL;
            uint64_t count = 0;
            st = parse_path(p, &parts, &sizes, &count);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            if (!count) {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY,
                                  "empty assignment", start);
            }

            uint8_t **full = NULL;
            uint64_t *full_sizes = NULL;
            uint64_t full_count = 0;
            for (uint64_t i = 0; i < section_count; i++) {
                uint8_t *copy = NULL;
                if (!copy_bytes(p->instance, section[i], section_sizes[i], &copy)) {
                    free_path_parts(p->instance, parts, sizes, count);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return CFX_STATUS_OUT_OF_MEMORY;
                }
                if (path_add(p->instance, &full, &full_sizes, &full_count, copy,
                             section_sizes[i]) != CFX_STATUS_OK) {
                    mem_free(p->instance, copy);
                    free_path_parts(p->instance, parts, sizes, count);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return CFX_STATUS_OUT_OF_MEMORY;
                }
            }
            for (uint64_t i = 0; i < count; i++) {
                uint8_t *copy = NULL;
                if (!copy_bytes(p->instance, parts[i], sizes[i], &copy)) {
                    free_path_parts(p->instance, parts, sizes, count);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return CFX_STATUS_OUT_OF_MEMORY;
                }
                if (path_add(p->instance, &full, &full_sizes, &full_count, copy,
                             sizes[i]) != CFX_STATUS_OK) {
                    mem_free(p->instance, copy);
                    free_path_parts(p->instance, parts, sizes, count);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return CFX_STATUS_OUT_OF_MEMORY;
                }
            }
            free_path_parts(p->instance, parts, sizes, count);
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }

            uint8_t *assertion = NULL;
            uint64_t assertion_size = 0;
            uint64_t assertion_offset = start;
            if (p->p < p->n && p->s[p->p] == ':') {
                p->p++;
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) {
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return st;
                }
                uint64_t assertion_start = p->p;
                assertion_offset = assertion_start;
                while (p->p < p->n && ((p->s[p->p] >= 'a' && p->s[p->p] <= 'z') ||
                                       (p->s[p->p] >= 'A' && p->s[p->p] <= 'Z'))) p->p++;
                if (p->p == assertion_start ||
                    !copy_bytes(p->instance, p->s + assertion_start,
                                p->p - assertion_start, &assertion)) {
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return p->p == assertion_start
                        ? parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNKNOWN_ASSERTION,
                                     "missing assertion", assertion_start)
                        : CFX_STATUS_OUT_OF_MEMORY;
                }
                assertion_size = p->p - assertion_start;
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) {
                    mem_free(p->instance, assertion);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return st;
                }
            }
            if (p->p >= p->n || p->s[p->p++] != '=') {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                  "expected '='", p->p);
            }
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            cfx_node *value = NULL;
            uint64_t parent_count = full_count - 1;
            st = parse_value(p, &value, parent_count);
            if (st != CFX_STATUS_OK) {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            if (assertion) {
                st = append_assertion(p, value, assertion, assertion_size, assertion_offset);
                if (st != CFX_STATUS_OK) {
                    destroy_node(p->instance, value);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    free_path_parts(p->instance, section, section_sizes, section_count);
                    return st;
                }
            }
            cfx_node *parent = ensure_open_table(p, p->document->root, full, full_sizes,
                                                 parent_count, start, &st);
            if (!parent) {
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            cfx_entry *prior = table_find_entry(parent, full[full_count - 1],
                                                full_sizes[full_count - 1]);
            if (prior) {
                uint64_t first = prior->source_offset;
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail_first(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_DUPLICATE_KEY,
                                        "duplicate key", start, first);
            }
            if (!table_set_node(p->instance, parent, full[full_count - 1],
                                full_sizes[full_count - 1], value, start)) {
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return CFX_STATUS_OUT_OF_MEMORY;
            }
            if (!limit_add(p, &p->entries, 1, p->limits.table_entries, start, &st)) {
                free_path_parts(p->instance, full, full_sizes, full_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
            free_path_parts(p->instance, full, full_sizes, full_count);
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
        }

        if (p->p < p->n && p->s[p->p] == '#') {
            uint64_t comment_start = p->p;
            while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++;
            st = account_line_comment(p, comment_start);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
        } else if (p->p + 1 < p->n && p->s[p->p] == '/' && p->s[p->p + 1] == '/') {
            uint64_t comment_start = p->p;
            p->p += 2;
            while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++;
            st = account_line_comment(p, comment_start);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return st;
            }
        }
        if (p->p < p->n && p->s[p->p] == '\r') {
            if (p->p + 1 >= p->n || p->s[p->p + 1] != '\n') {
                free_path_parts(p->instance, section, section_sizes, section_count);
                return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                  "bare carriage return", p->p);
            }
            p->p += 2;
        } else if (p->p < p->n && p->s[p->p] == '\n') {
            p->p++;
        } else if (p->p < p->n) {
            free_path_parts(p->instance, section, section_sizes, section_count);
            return parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                              "statement must end at line boundary", p->p);
        }
    }
    free_path_parts(p->instance, section, section_sizes, section_count);
    return CFX_STATUS_OK;
}

static uint64_t statement_indent_start(const parser *p, uint64_t start) {
    uint64_t indent = start;
    while (indent > 0 && (p->s[indent - 1] == ' ' || p->s[indent - 1] == '\t')) indent--;
    if (indent == 0 || p->s[indent - 1] == '\n') return indent;
    if (indent == 3 && p->s[0] == 0xef && p->s[1] == 0xbb && p->s[2] == 0xbf) return indent;
    return start;
}

static void record_scope_insertion(cfx_node *section, uint64_t end, uint64_t indent_start,
                                   uint64_t indent_end) {
    section->insert_offset = end;
    section->indent_offset = indent_start;
    section->indent_size = indent_end - indent_start;
}

static cfx_status_t parse_cfx_document(parser *p) {
    uint8_t **section = NULL, **array_base = NULL;
    uint64_t *section_sizes = NULL, *array_base_lengths = NULL;
    uint64_t section_count = 0, array_base_count = 0;
    cfx_status_t st = CFX_STATUS_OK;
    cfx_node *root = p->document->root;
    cfx_node *scope = root;
    const int lossless = p->document->layer == CFX_DOCUMENT_LAYER_LOSSLESS;

    if (p->n >= 3 && p->s[0] == 0xef && p->s[1] == 0xbb && p->s[2] == 0xbf) p->p = 3;
    while (p->p < p->n) {
        st = skip_full(p);
        if (st != CFX_STATUS_OK) goto fail;
        if (p->p >= p->n) break;
        uint64_t start = p->p;
        int separator = exact_array_separator(p);
        int opens_scope = separator || p->s[start] == '[';
        if (lossless && opens_scope && scope == root) {
            root->insert_offset = statement_indent_start(p, start);
        }

        if (separator) {
            if (!array_base_count) {
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                "array entry separator is outside an array section", start);
                goto fail;
            }
            p->p += 3;
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) goto fail;
            uint64_t index = 0;
            st = append_open_array_entry(p, array_base, array_base_lengths,
                                         array_base_count, start, &index);
            if (st != CFX_STATUS_OK) goto fail;
            uint8_t **next_section = NULL;
            uint64_t *next_sizes = NULL;
            uint64_t next_count = 0;
            if (path_extend_copy(p->instance, &next_section, &next_sizes, &next_count,
                                 array_base, array_base_lengths, array_base_count) != CFX_STATUS_OK ||
                path_add_index(p->instance, &next_section, &next_sizes, &next_count, index) != CFX_STATUS_OK) {
                free_path_parts(p->instance, next_section, next_sizes, next_count);
                st = CFX_STATUS_OUT_OF_MEMORY;
                goto fail;
            }
            free_path_parts(p->instance, section, section_sizes, section_count);
            section = next_section;
            section_sizes = next_sizes;
            section_count = next_count;
        } else if (p->s[p->p] == '[') {
            int array_section = p->p + 1 < p->n && p->s[p->p + 1] == '[';
            p->p += array_section ? 2 : 1;
            uint64_t key_offset = p->p;
            uint8_t **parts = NULL;
            uint64_t *sizes = NULL;
            uint64_t count = 0;
            st = parse_path(p, &parts, &sizes, &count);
            if (st != CFX_STATUS_OK) goto fail;
            if (!count) {
                free_path_parts(p->instance, parts, sizes, count);
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY,
                                array_section ? "empty array section" : "empty section", start);
                goto fail;
            }
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, parts, sizes, count);
                goto fail;
            }
            if (p->p >= p->n || p->s[p->p++] != ']') {
                free_path_parts(p->instance, parts, sizes, count);
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                array_section ? "expected ']]' to close array section" : "expected section close", p->p);
                goto fail;
            }
            if (array_section) {
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) {
                    free_path_parts(p->instance, parts, sizes, count);
                    goto fail;
                }
                if (p->p >= p->n || p->s[p->p++] != ']') {
                    free_path_parts(p->instance, parts, sizes, count);
                    st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                    "expected ']]' to close array section", p->p);
                    goto fail;
                }

                uint8_t **parent_path = NULL;
                uint64_t *parent_sizes = NULL;
                uint64_t parent_count = 0;
                if (count > 1) {
                    st = resolve_open_path(p, parts, sizes, count - 1, key_offset,
                                           &parent_path, &parent_sizes, &parent_count);
                    if (st != CFX_STATUS_OK) {
                        free_path_parts(p->instance, parts, sizes, count);
                        goto fail;
                    }
                }
                cfx_node *parent = ensure_open_table(p, p->document->root,
                                                     parent_path, parent_sizes, parent_count,
                                                     key_offset, &st);
                if (!parent) {
                    free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    goto fail;
                }
                cfx_node *array = table_lookup_node(parent, parts[count - 1], sizes[count - 1]);
                cfx_entry *prior = table_find_entry(parent, parts[count - 1], sizes[count - 1]);
                if (!array) {
                    array = new_node(p->instance, CFX_VALUE_KIND_ARRAY);
                    if (!array) {
                        free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                        free_path_parts(p->instance, parts, sizes, count);
                        st = CFX_STATUS_OUT_OF_MEMORY;
                        goto fail;
                    }
                    array->source_offset = start;
                    array->open_array = 1;
                    if (!limit_add(p, &p->total, 1, p->limits.total_values, start, &st)) {
                        destroy_node(p->instance, array);
                        free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                        free_path_parts(p->instance, parts, sizes, count);
                        goto fail;
                    }
                    if (!table_set_node(p->instance, parent, parts[count - 1], sizes[count - 1], array, start)) {
                        destroy_node(p->instance, array);
                        free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                        free_path_parts(p->instance, parts, sizes, count);
                        st = CFX_STATUS_OUT_OF_MEMORY;
                        goto fail;
                    }
                    if (!limit_add(p, &p->entries, 1, p->limits.table_entries, start, &st)) {
                        free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                        free_path_parts(p->instance, parts, sizes, count);
                        goto fail;
                    }
                } else if (array->kind != CFX_VALUE_KIND_ARRAY || !array->open_array) {
                    st = parse_fail_first(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_DUPLICATE_SECTION,
                                          "array section conflicts with an existing value", key_offset,
                                          prior ? prior->source_offset : start);
                    free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    goto fail;
                }

                uint8_t **base = NULL;
                uint64_t *base_sizes = NULL;
                uint64_t base_count = 0;
                if (path_extend_copy(p->instance, &base, &base_sizes, &base_count,
                                     parent_path, parent_sizes, parent_count) != CFX_STATUS_OK ||
                    path_add_copy(p->instance, &base, &base_sizes, &base_count,
                                  parts[count - 1], sizes[count - 1]) != CFX_STATUS_OK) {
                    free_path_parts(p->instance, base, base_sizes, base_count);
                    free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    st = CFX_STATUS_OUT_OF_MEMORY;
                    goto fail;
                }
                uint64_t index = 0;
                st = append_open_array_entry(p, base, base_sizes, base_count, start, &index);
                if (st != CFX_STATUS_OK) {
                    free_path_parts(p->instance, base, base_sizes, base_count);
                    free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    goto fail;
                }
                uint8_t **next_section = NULL;
                uint64_t *next_sizes = NULL;
                uint64_t next_count = 0;
                if (path_extend_copy(p->instance, &next_section, &next_sizes, &next_count,
                                     base, base_sizes, base_count) != CFX_STATUS_OK ||
                    path_add_index(p->instance, &next_section, &next_sizes, &next_count, index) != CFX_STATUS_OK) {
                    free_path_parts(p->instance, next_section, next_sizes, next_count);
                    free_path_parts(p->instance, base, base_sizes, base_count);
                    free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    st = CFX_STATUS_OUT_OF_MEMORY;
                    goto fail;
                }
            free_path_parts(p->instance, section, section_sizes, section_count);
                section = next_section;
                section_sizes = next_sizes;
                section_count = next_count;
                free_path_parts(p->instance, array_base, array_base_lengths, array_base_count);
                array_base = base;
                array_base_lengths = base_sizes;
                array_base_count = base_count;
                free_path_parts(p->instance, parent_path, parent_sizes, parent_count);
                free_path_parts(p->instance, parts, sizes, count);
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) goto fail;
            } else {
                uint8_t **selected = NULL;
                uint64_t *selected_sizes = NULL;
                uint64_t selected_count = 0;
                st = resolve_open_path(p, parts, sizes, count, key_offset,
                                       &selected, &selected_sizes, &selected_count);
                if (st == CFX_STATUS_OK)
                    (void)ensure_open_table(p, p->document->root, selected, selected_sizes,
                                            selected_count, key_offset, &st);
                if (st != CFX_STATUS_OK) {
                    free_path_parts(p->instance, selected, selected_sizes, selected_count);
                    free_path_parts(p->instance, parts, sizes, count);
                    goto fail;
                }
                int through = path_has_array_scope(selected, selected_sizes, selected_count,
                                                   array_base, array_base_lengths, array_base_count);
                free_path_parts(p->instance, section, section_sizes, section_count);
                section = selected;
                section_sizes = selected_sizes;
                section_count = selected_count;
                if (!through) {
                    free_path_parts(p->instance, array_base, array_base_lengths, array_base_count);
                    array_base = NULL;
                    array_base_lengths = NULL;
                    array_base_count = 0;
                }
                free_path_parts(p->instance, parts, sizes, count);
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) goto fail;
            }
        } else {
            uint8_t **parts = NULL;
            uint64_t *sizes = NULL;
            uint64_t count = 0;
            st = parse_path(p, &parts, &sizes, &count);
            if (st != CFX_STATUS_OK) goto fail;
            if (!count) {
                free_path_parts(p->instance, parts, sizes, count);
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_INVALID_KEY,
                                "empty assignment", start);
                goto fail;
            }
            uint8_t **full = NULL;
            uint64_t *full_sizes = NULL;
            uint64_t full_count = 0;
            if (path_extend_copy(p->instance, &full, &full_sizes, &full_count,
                                 section, section_sizes, section_count) != CFX_STATUS_OK ||
                path_extend_copy(p->instance, &full, &full_sizes, &full_count,
                                 parts, sizes, count) != CFX_STATUS_OK) {
                free_path_parts(p->instance, parts, sizes, count);
                free_path_parts(p->instance, full, full_sizes, full_count);
                st = CFX_STATUS_OUT_OF_MEMORY;
                goto fail;
            }
            free_path_parts(p->instance, parts, sizes, count);
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                free_path_parts(p->instance, full, full_sizes, full_count);
                goto fail;
            }
            uint8_t *assertion = NULL;
            uint64_t assertion_size = 0, assertion_offset = start;
            if (p->p < p->n && p->s[p->p] == ':') {
                p->p++;
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) {
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    goto fail;
                }
                uint64_t assertion_start = p->p;
                assertion_offset = assertion_start;
                while (p->p < p->n && ((p->s[p->p] >= 'a' && p->s[p->p] <= 'z') ||
                                       (p->s[p->p] >= 'A' && p->s[p->p] <= 'Z'))) p->p++;
                if (p->p == assertion_start ||
                    !copy_bytes(p->instance, p->s + assertion_start,
                                p->p - assertion_start, &assertion)) {
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    st = p->p == assertion_start
                        ? parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNKNOWN_ASSERTION,
                                     "missing assertion", assertion_start)
                        : CFX_STATUS_OUT_OF_MEMORY;
                    goto fail;
                }
                assertion_size = p->p - assertion_start;
                st = skip_inline(p);
                if (st != CFX_STATUS_OK) {
                    mem_free(p->instance, assertion);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    goto fail;
                }
            }
            if (p->p >= p->n || p->s[p->p++] != '=') {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                "expected '='", p->p);
                goto fail;
            }
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                goto fail;
            }
            cfx_node *value = NULL;
            uint64_t parent_count = full_count - 1;
            st = parse_value(p, &value, parent_count);
            if (st != CFX_STATUS_OK) {
                mem_free(p->instance, assertion);
                free_path_parts(p->instance, full, full_sizes, full_count);
                goto fail;
            }
            if (assertion) {
                st = append_assertion(p, value, assertion, assertion_size, assertion_offset);
                if (st != CFX_STATUS_OK) {
                    destroy_node(p->instance, value);
                    free_path_parts(p->instance, full, full_sizes, full_count);
                    goto fail;
                }
            }
            cfx_node *parent = ensure_open_table(p, p->document->root, full, full_sizes,
                                                 parent_count, start, &st);
            if (!parent) {
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                goto fail;
            }
            cfx_entry *prior = table_find_entry(parent, full[full_count - 1],
                                                full_sizes[full_count - 1]);
            if (prior) {
                uint64_t first = prior->source_offset;
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                st = parse_fail_first(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_DUPLICATE_KEY,
                                      "duplicate key", start, first);
                goto fail;
            }
            if (!table_set_node(p->instance, parent, full[full_count - 1],
                                full_sizes[full_count - 1], value, start)) {
                destroy_node(p->instance, value);
                free_path_parts(p->instance, full, full_sizes, full_count);
                st = CFX_STATUS_OUT_OF_MEMORY;
                goto fail;
            }
            if (!limit_add(p, &p->entries, 1, p->limits.table_entries, start, &st)) {
                free_path_parts(p->instance, full, full_sizes, full_count);
                goto fail;
            }
            free_path_parts(p->instance, full, full_sizes, full_count);
            st = skip_inline(p);
            if (st != CFX_STATUS_OK) goto fail;
        }

        if (p->p < p->n && p->s[p->p] == '#') {
            uint64_t comment_start = p->p;
            while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++;
            st = account_line_comment(p, comment_start);
            if (st != CFX_STATUS_OK) goto fail;
        } else if (p->p + 1 < p->n && p->s[p->p] == '/' && p->s[p->p + 1] == '/') {
            uint64_t comment_start = p->p;
            p->p += 2;
            while (p->p < p->n && p->s[p->p] != '\n' && p->s[p->p] != '\r') p->p++;
            st = account_line_comment(p, comment_start);
            if (st != CFX_STATUS_OK) goto fail;
        }
        if (p->p < p->n && p->s[p->p] == '\r') {
            if (p->p + 1 >= p->n || p->s[p->p + 1] != '\n') {
                st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                                "bare carriage return", p->p);
                goto fail;
            }
            p->p += 2;
        } else if (p->p < p->n && p->s[p->p] == '\n') {
            p->p++;
        } else if (p->p < p->n) {
            st = parse_fail(p, CFX_STATUS_PARSE_ERROR, CFX_ERROR_UNEXPECTED_TOKEN,
                            "statement must end at line boundary", p->p);
            goto fail;
        }

        if (lossless) {
            if (opens_scope) {
                scope = lookup_parts_node(root, section, section_sizes, section_count);
                record_scope_insertion(scope, p->p, start, start);
            } else {
                record_scope_insertion(scope, p->p, statement_indent_start(p, start), start);
            }
        }
    }
    if (lossless && scope == root) root->insert_offset = p->n;
    free_path_parts(p->instance, section, section_sizes, section_count);
    free_path_parts(p->instance, array_base, array_base_lengths, array_base_count);
    return CFX_STATUS_OK;
fail:
    free_path_parts(p->instance, section, section_sizes, section_count);
    free_path_parts(p->instance, array_base, array_base_lengths, array_base_count);
    return st;
}

static cfx_status_t parse_ini_string(parser *p, cfx_node **out) {
    uint64_t start=p->p++; uint8_t *buf=NULL; uint64_t len=0,cap=0;
    while(p->p<p->n){
        uint8_t b=p->s[p->p];
        if(b=='"'){p->p++;cfx_node*n=new_node(p->instance,CFX_VALUE_KIND_STRING);if(!n){mem_free(p->instance,buf);return CFX_STATUS_OUT_OF_MEMORY;}n->string=buf;n->string_size=len;n->source_offset=start;*out=n;cfx_status_t st=CFX_STATUS_OK;if(!limit_add(p,&p->strings,len,p->limits.string_bytes,start,&st)||!limit_add(p,&p->total,1,p->limits.total_values,start,&st)){destroy_node(p->instance,n);*out=NULL;return st;}return CFX_STATUS_OK;}
        if(b=='\n'||b=='\r'){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_STRING,"line ending in quoted value",p->p);}
        if(b!='\\'){uint64_t used;uint32_t r;if(!utf8_decode(p->s+p->p,p->n-p->p,&used,&r)){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_UTF8,"invalid UTF-8",p->p);}if(control_scalar(r)){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_STRING,"control scalar",p->p);}if(!append_utf8(p->instance,&buf,&len,&cap,r)){mem_free(p->instance,buf);return CFX_STATUS_OUT_OF_MEMORY;}p->p+=used;continue;}
        uint64_t esc=p->p++;if(p->p>=p->n){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"invalid escape",esc);}uint8_t e=p->s[p->p++];uint32_t r=0;
        if(e=='\\'||e=='"')r=e;else if(e=='n')r='\n';else if(e=='r')r='\r';else if(e=='t')r='\t';else if(e=='u'){
            if(p->p+4>p->n){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"incomplete unicode escape",esc);}uint32_t unit=0;for(uint64_t j=0;j<4;j++){int h=hexval(p->s[p->p+j]);if(h<0){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"invalid unicode escape",esc);}unit=(unit<<4)|(uint32_t)h;}p->p+=4;
            if(unit>=0xd800&&unit<=0xdbff){if(p->p+6>p->n||p->s[p->p]!='\\'||p->s[p->p+1]!='u'){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"unpaired high surrogate",esc);}uint32_t low=0;for(uint64_t j=0;j<4;j++){int h=hexval(p->s[p->p+2+j]);if(h<0){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"invalid low surrogate",esc);}low=(low<<4)|(uint32_t)h;}if(low<0xdc00||low>0xdfff){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"invalid low surrogate",esc);}unit=0x10000+((unit-0xd800)<<10)+(low-0xdc00);p->p+=6;
            }else if(unit>=0xdc00&&unit<=0xdfff){mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"unpaired low surrogate",esc);}
            r=unit;
        }else{mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ESCAPE,"invalid escape",esc);}
        if(!append_utf8(p->instance,&buf,&len,&cap,r)){mem_free(p->instance,buf);return CFX_STATUS_OUT_OF_MEMORY;}
    }
    mem_free(p->instance,buf);return parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_STRING,"unterminated quoted value",start);
}
static cfx_status_t line_value(parser *base, uint64_t eq, uint64_t end, int ini,
                               cfx_node **out, uint64_t *comment) {
    *comment = end;
    parser q=*base; q.p=eq+1; q.n=end; while(q.p<q.n&&(q.s[q.p]==' '||q.s[q.p]=='\t'))q.p++; uint64_t start=q.p;
     if(ini&&q.p<q.n&&q.s[q.p]=='"'){cfx_status_t st=parse_ini_string(&q,out);if(st!=CFX_STATUS_OK)return st;base->strings=q.strings;base->total=q.total;while(q.p<q.n&&(q.s[q.p]==' '||q.s[q.p]=='\t'))q.p++;if(q.p<q.n&&((q.s[q.p]=='#'||q.s[q.p]==';')&&q.p>0&&(q.s[q.p-1]==' '||q.s[q.p-1]=='\t'))){*comment=q.p;q.p=end;}if(q.p!=end){destroy_node(base->instance,*out);*out=NULL;return parse_fail(base,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_STRING,"trailing content after quoted value",q.p);}base->p=end;return CFX_STATUS_OK;}
     uint64_t stop=end;for(uint64_t i=start;i<end;i++)if((q.s[i]=='#'||(ini&&q.s[i]==';'))&&i>0&&(q.s[i-1]==' '||q.s[i-1]=='\t')){*comment=stop=i;break;}while(stop>start&&(q.s[stop-1]==' '||q.s[stop-1]=='\t'))stop--;for(uint64_t i=start;i<stop;){uint64_t used;uint32_t r;if(!utf8_decode(q.s+i,stop-i,&used,&r))return parse_fail(base,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_UTF8,"invalid UTF-8",i);if(control_scalar(r))return parse_fail(base,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_STRING,"control scalar",i);i+=used;}cfx_node *node=new_node(base->instance,CFX_VALUE_KIND_STRING);if(!node)return CFX_STATUS_OUT_OF_MEMORY;if(!copy_bytes(base->instance,q.s+start,stop-start,&node->string)){destroy_node(base->instance,node);return CFX_STATUS_OUT_OF_MEMORY;}node->string_size=stop-start;node->source_offset=start;*out=node;base->p=end;cfx_status_t st=CFX_STATUS_OK;if(!limit_add(base,&base->strings,node->string_size,base->limits.string_bytes,start,&st)){destroy_node(base->instance,node);*out=NULL;return st;}if(!limit_add(base,&base->total,1,base->limits.total_values,start,&st)){destroy_node(base->instance,node);*out=NULL;return st;}return CFX_STATUS_OK;
}
 static cfx_status_t parse_line_document(parser *p,int ini) {
     uint64_t section_size=0;uint8_t *section=NULL;uint64_t pos=(p->n>=3&&p->s[0]==0xef&&p->s[1]==0xbb&&p->s[2]==0xbf)?3:0;
     const int lossless = p->document->layer == CFX_DOCUMENT_LAYER_LOSSLESS;
     cfx_status_t status=CFX_STATUS_OK;
      while(pos<p->n){uint64_t line_start=pos;while(pos<p->n&&p->s[pos]!='\n'&&p->s[pos]!='\r')pos++;uint64_t end=pos;uint64_t line_end=end;if(pos<p->n){if(p->s[pos]=='\r'){if(pos+1>=p->n||p->s[pos+1]!='\n'){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"bare carriage return",pos);goto done;}line_end=pos+2;pos+=2;}else{line_end=pos+1;pos++;}}
         uint64_t first=line_start;while(first<end&&(p->s[first]==' '||p->s[first]=='\t'))first++;if(first==end)continue;
           if(p->s[first]=='#'||(ini&&p->s[first]==';')){
               status=account_retained_comment(p,first,line_end);
               if(status!=CFX_STATUS_OK)goto done;
               continue;
           }
           if(p->s[first]=='['){uint64_t q=first+1;while(q<end&&(p->s[q]==' '||p->s[q]=='\t'))q++;uint64_t ks=q;if(q>=end||!is_bare_start(p->s[q])){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_KEY,"invalid section key",q);goto done;}while(q<end&&is_bare_char(p->s[q]))q++;uint64_t ke=q;while(q<end&&(p->s[q]==' '||p->s[q]=='\t'))q++;if(q<end&&p->s[q]=='.'){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_KEY,"dotted section is invalid",q);goto done;}if(q>=end||p->s[q]!=']'){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"expected section close",q);goto done;}q++;while(q<end&&(p->s[q]==' '||p->s[q]=='\t'))q++;if(q<end&&!((p->s[q]=='#'||(ini&&p->s[q]==';'))&&q>0&&(p->s[q-1]==' '||p->s[q-1]=='\t'))){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"unexpected section content",q);goto done;}
               if(q<end){status=account_retained_comment(p,q,line_end);if(status!=CFX_STATUS_OK)goto done;}
               if(lossless&&!section)p->document->root->insert_offset=line_start;
               if(section)mem_free(p->instance,section);section=NULL;if(!copy_bytes(p->instance,p->s+ks,ke-ks,&section)){status=CFX_STATUS_OUT_OF_MEMORY;goto done;}section_size=ke-ks;cfx_status_t st=CFX_STATUS_OK;if(!limit_add(p,&p->keys,section_size,p->limits.key_bytes,ks,&st)){status=st;goto done;}cfx_node *sec=table_lookup_node(p->document->root,section,section_size);if(sec&&sec->kind!=CFX_VALUE_KIND_TABLE){cfx_entry *prior=table_find_entry(p->document->root,section,section_size);status=parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_SCALAR_TABLE_CONFLICT,"section conflicts with scalar",ks,prior?prior->source_offset:ks);goto done;}if(!sec){sec=new_node(p->instance,CFX_VALUE_KIND_TABLE);if(!sec){status=CFX_STATUS_OUT_OF_MEMORY;goto done;}if(!table_set_node(p->instance,p->document->root,section,section_size,sec,ks)){destroy_node(p->instance,sec);status=CFX_STATUS_OUT_OF_MEMORY;goto done;}if(!limit_add(p,&p->entries,1,p->limits.table_entries,ks,&st)){status=st;goto done;}}
               if(lossless)record_scope_insertion(sec,line_end,first,first);
               continue;
           }
          if(!is_bare_start(p->s[first])){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_KEY,"invalid assignment key",first);goto done;}uint64_t q=first+1;while(q<end&&is_bare_char(p->s[q]))q++;uint64_t ke=q;while(q<end&&(p->s[q]==' '||p->s[q]=='\t'))q++;if(q>=end||p->s[q]!='='){if(ini&&q<end&&p->s[q]==':'){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"INI assignments use '='",q);goto done;}if(ini&&first>line_start){status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"indented continuation line",first);goto done;}status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_UNEXPECTED_TOKEN,"expected '='",q);goto done;}uint64_t eq=q;uint8_t *key=NULL;if(!copy_bytes(p->instance,p->s+first,ke-first,&key)){status=CFX_STATUS_OUT_OF_MEMORY;goto done;}cfx_status_t st=CFX_STATUS_OK;if(!limit_add(p,&p->keys,ke-first,p->limits.key_bytes,first,&st)){mem_free(p->instance,key);status=st;goto done;}cfx_node *parent=p->document->root;if(section){parent=table_lookup_node(p->document->root,section,section_size);if(!parent){mem_free(p->instance,key);status=parse_fail(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_INVALID_ARGUMENT,"missing section",first);goto done;}}cfx_entry *prior=table_find_entry(parent,key,ke-first);if(prior){uint64_t first_offset=prior->source_offset;mem_free(p->instance,key);status=parse_fail_first(p,CFX_STATUS_PARSE_ERROR,CFX_ERROR_DUPLICATE_KEY,"duplicate key",first,first_offset);goto done;}cfx_node *value=NULL;uint64_t comment;
           st=line_value(p,eq,end,ini,&value,&comment);
           if(st==CFX_STATUS_OK&&comment<end)st=account_retained_comment(p,comment,line_end);
           if(st!=CFX_STATUS_OK){mem_free(p->instance,key);destroy_node(p->instance,value);status=st;goto done;}
           if(!table_set_node(p->instance,parent,key,ke-first,value,first)){mem_free(p->instance,key);destroy_node(p->instance,value);status=CFX_STATUS_OUT_OF_MEMORY;goto done;}mem_free(p->instance,key);if(!limit_add(p,&p->entries,1, p->limits.table_entries,first,&st)){status=st;goto done;}
           if(lossless)record_scope_insertion(parent,line_end,line_start,first);
     }
     if(lossless&&!section)p->document->root->insert_offset=p->n;
 done:
     mem_free(p->instance,section);return status;
 }

 static cfx_node *clone_node(cfx_instance_t *instance,const cfx_node *src) {
     if(!src)return NULL;cfx_node *dst=new_node(instance,src->kind);if(!dst)return NULL;dst->integer=src->integer;dst->float_bits=src->float_bits;dst->boolean=src->boolean;dst->closed=src->closed;dst->open_array=src->open_array;dst->source_offset=src->source_offset;dst->has_assertion=src->has_assertion;if(src->string_size&&!copy_bytes(instance,src->string,src->string_size,&dst->string)){destroy_node(instance,dst);return NULL;}dst->string_size=src->string_size;if(src->assertion_size&&!copy_bytes(instance,src->assertion,src->assertion_size,&dst->assertion)){destroy_node(instance,dst);return NULL;}dst->assertion_size=src->assertion_size;for(uint64_t i=0;i<src->array.count;i++){cfx_node *child=clone_node(instance,src->array.items[i]);if(!child||!array_append(instance,dst,child)){destroy_node(instance,child);destroy_node(instance,dst);return NULL;}}for(uint64_t i=0;i<src->entry_count;i++){cfx_node *child=clone_node(instance,src->entries[i].value);if(!child||!table_set_node(instance,dst,src->entries[i].key,src->entries[i].key_size,child,src->entries[i].source_offset)){destroy_node(instance,child);destroy_node(instance,dst);return NULL;}}return dst;
}
static cfx_value_t *value_for_node(cfx_document_t *doc,cfx_node *node) {
    if(!doc||!node)return NULL;for(uint64_t i=0;i<doc->value_count;i++)if(doc->values[i]&&doc->values[i]->node==node&&doc->values[i]->object.live)return doc->values[i];cfx_value_t *value=(cfx_value_t *)mem_alloc(doc->object.instance,sizeof(*value));if(!value)return NULL;memset(value,0,sizeof(*value));register_object(doc->object.instance,&value->object,OBJ_VALUE);value->document=doc;value->node=node;value->generation=doc->generation;if(doc->value_count==doc->value_capacity){uint64_t cap=doc->value_capacity?doc->value_capacity*2:32,bytes;if(!mul_u64(cap,sizeof(cfx_value_t *),&bytes)){unregister_object(&value->object);return NULL;}cfx_value_t **nv=(cfx_value_t **)mem_alloc(doc->object.instance,bytes);if(!nv){unregister_object(&value->object);return NULL;}if(doc->values)memcpy(nv,doc->values,(size_t)(doc->value_count*sizeof(cfx_value_t *)));mem_free(doc->object.instance,doc->values);doc->values=nv;doc->value_capacity=cap;}doc->values[doc->value_count++]=value;return value;
}
static cfx_status_t check_value(const cfx_value_t *value,cfx_node **node) {if(!object_valid(value?&value->object:NULL,OBJ_VALUE)||!value->document||!value->document->object.live||value->generation!=value->document->generation)return CFX_STATUS_ABI_MISUSE;*node=value->node;return *node?CFX_STATUS_OK:CFX_STATUS_ABI_MISUSE;}
static cfx_status_t check_doc(const cfx_document_t *doc) {return object_valid(doc?&doc->object:NULL,OBJ_DOCUMENT)?CFX_STATUS_OK:CFX_STATUS_ABI_MISUSE;}
static cfx_status_t check_doc_layer(const cfx_document_t *doc, cfx_document_layer_t layer) {
    if (check_doc(doc) != CFX_STATUS_OK || doc->layer != layer) return CFX_STATUS_ABI_MISUSE;
    return CFX_STATUS_OK;
}
static cfx_status_t require_same(cfx_instance_t *i,const cfx_object *o){return o&&o->instance==i&&o->magic==CFX_MAGIC&&o->live?CFX_STATUS_OK:CFX_STATUS_ABI_MISUSE;}

uint32_t cfx_abi_version(void) { return CFX_ABI_VERSION; }

cfx_status_t cfx_instance_create(uint32_t requested_version,cfx_allocate_fn allocate,cfx_deallocate_fn deallocate,void *user,cfx_instance_t **out,cfx_error_t **out_error) {
    if(out_error)*out_error=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if((allocate&&!deallocate)||(!allocate&&deallocate))return CFX_STATUS_INVALID_ARGUMENT;if(requested_version!=CFX_ABI_VERSION){if(out_error){cfx_error_t *e=(cfx_error_t *)(allocate?allocate(user,sizeof(cfx_error_t)):malloc(sizeof(cfx_error_t)));if(e){memset(e,0,sizeof(*e));e->object.magic=CFX_MAGIC;e->object.live=1;e->object.kind=OBJ_ERROR;e->object.instance=NULL;e->orphan_allocate=allocate;e->orphan_deallocate=deallocate;e->orphan_user_data=user;e->code=CFX_ERROR_UNSUPPORTED_VERSION;const char *m="unsupported ABI version";e->message_size=strlen(m);e->message=(uint8_t *)(allocate?allocate(user,e->message_size+1):malloc(e->message_size+1));if(e->message){memcpy(e->message,m,(size_t)e->message_size);e->message[e->message_size]=0;*out_error=e;}else if(deallocate)deallocate(user,e);else free(e);}}return CFX_STATUS_UNSUPPORTED_ABI_VERSION;}
    cfx_instance_t *instance=(cfx_instance_t *)((allocate)?allocate(user,sizeof(*instance)):malloc(sizeof(*instance)));if(!instance)return CFX_STATUS_OUT_OF_MEMORY;memset(instance,0,sizeof(*instance));instance->object.magic=CFX_MAGIC;instance->object.live=1;instance->object.kind=0;instance->object.instance=instance;instance->allocate=allocate;instance->deallocate=deallocate;instance->allocator_user_data=user;*out=instance;return CFX_STATUS_OK;
}
cfx_status_t cfx_instance_release(cfx_instance_t *instance){if(!instance||instance->object.magic!=CFX_MAGIC||!instance->object.live)return CFX_STATUS_ABI_MISUSE;if(instance->children)return CFX_STATUS_ABI_MISUSE;instance->object.live=0;cfx_object *o=instance->objects;while(o){cfx_object *next=o->next;if(o->kind==OBJ_ERROR){cfx_error_t *e=(cfx_error_t *)o;mem_free(instance,e->message);mem_free(instance,e);}else if(o->kind==OBJ_OPTIONS){mem_free(instance,o);}else if(o->kind==OBJ_DOCUMENT){mem_free(instance,o);}else if(o->kind==OBJ_PATH){cfx_path_t *p=(cfx_path_t *)o;for(uint64_t i=0;i<p->count;i++)mem_free(instance,p->parts[i].data);mem_free(instance,p->parts);mem_free(instance,p);}else if(o->kind==OBJ_BUILDER){cfx_value_builder_t *b=(cfx_value_builder_t *)o;destroy_node(instance,b->node);mem_free(instance,b);}else if(o->kind==OBJ_BUFFER){cfx_buffer_t *b=(cfx_buffer_t *)o;mem_free(instance,b->data);mem_free(instance,b);}else if(o->kind==OBJ_ITERATOR){mem_free(instance,o);}else if(o->kind==OBJ_VALUE){mem_free(instance,o);}o=next;}cfx_allocate_fn a=instance->allocate;cfx_deallocate_fn d=instance->deallocate;void *u=instance->allocator_user_data;if(d)d(u,instance);else if(!a)free(instance);return CFX_STATUS_OK;}

cfx_status_t cfx_parse_options_create(cfx_instance_t *instance,cfx_parse_options_t **out,cfx_error_t **err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(!instance||!instance->object.live)return CFX_STATUS_ABI_MISUSE;cfx_parse_options_t *o=(cfx_parse_options_t *)mem_alloc(instance,sizeof(*o));if(!o)return CFX_STATUS_OUT_OF_MEMORY;memset(o,0,sizeof(*o));register_object(instance,&o->object,OBJ_OPTIONS);o->limits=default_limits;*out=o;return CFX_STATUS_OK;}
cfx_status_t cfx_parse_options_set_limit(cfx_parse_options_t *o,cfx_limit_dimension_t dim,uint64_t value,cfx_error_t **err){if(err)*err=NULL;if(!object_valid(o?&o->object:NULL,OBJ_OPTIONS))return CFX_STATUS_ABI_MISUSE;uint64_t *slot=NULL;switch(dim){case CFX_LIMIT_INPUT_BYTES:slot=&o->limits.input_bytes;break;case CFX_LIMIT_NESTING_DEPTH:slot=&o->limits.nesting_depth;break;case CFX_LIMIT_TOTAL_VALUES:slot=&o->limits.total_values;break;case CFX_LIMIT_TABLE_ENTRIES:slot=&o->limits.table_entries;break;case CFX_LIMIT_ARRAY_ELEMENTS:slot=&o->limits.array_elements;break;case CFX_LIMIT_STRING_BYTES:slot=&o->limits.string_bytes;break;case CFX_LIMIT_KEY_BYTES:slot=&o->limits.key_bytes;break;case CFX_LIMIT_RETAINED_COMMENT_BYTES:slot=&o->limits.retained_comment_bytes;break;case CFX_LIMIT_OUTPUT_BYTES:slot=&o->limits.output_bytes;break;default:return fail(o->object.instance,CFX_STATUS_INVALID_ARGUMENT,"invalid limit dimension",0,1,1,err);}*slot=value;return CFX_STATUS_OK;}
cfx_status_t cfx_parse_options_release(cfx_parse_options_t *o){if(!object_valid(o?&o->object:NULL,OBJ_OPTIONS))return CFX_STATUS_ABI_MISUSE;unregister_object(&o->object);return CFX_STATUS_OK;}

static cfx_status_t parse_bytes_impl(cfx_instance_t *instance,cfx_mode_t mode,const uint8_t *data,uint64_t size,const cfx_parse_options_t *options,cfx_document_t **out,cfx_error_t **err,cfx_document_layer_t layer){
    if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(!instance||!instance->object.live)return CFX_STATUS_ABI_MISUSE;if(!view_ok(data,size))return fail(instance,CFX_STATUS_INVALID_ARGUMENT,"null input with nonzero size",0,1,1,err);if(mode!=CFX_MODE_CONF&&mode!=CFX_MODE_INI&&mode!=CFX_MODE_CFX)return fail(instance,CFX_STATUS_INVALID_MODE,"invalid mode",0,1,1,err);if(options&&(require_same(instance,&options->object)!=CFX_STATUS_OK||options->object.kind!=OBJ_OPTIONS))return fail(instance,CFX_STATUS_ABI_MISUSE,"options belong to another instance",0,1,1,err);
    cfx_limits limits=options?options->limits:default_limits;if(size>limits.input_bytes){uint64_t line,col;position(data,size,limits.input_bytes,&line,&col);cfx_status_t made=make_error(instance,CFX_ERROR_RESOURCE_LIMIT,"input exceeds limit",limits.input_bytes,line,col,NULL,err);return made==CFX_STATUS_OUT_OF_MEMORY?made:CFX_STATUS_RESOURCE_LIMIT;}uint64_t bad=0;if(!validate_utf8(data,size,&bad)){uint64_t line,col;position(data,size,bad,&line,&col);if(err)make_error(instance,CFX_ERROR_INVALID_UTF8,"invalid UTF-8",bad,line,col,NULL,err);return CFX_STATUS_PARSE_ERROR;}
    cfx_document_t *doc=(cfx_document_t *)mem_alloc(instance,sizeof(*doc));if(!doc)return CFX_STATUS_OUT_OF_MEMORY;memset(doc,0,sizeof(*doc));register_object(instance,&doc->object,OBJ_DOCUMENT);doc->mode=mode;doc->layer=layer;doc->limits=limits;doc->revision=CFX_REVISION_INITIAL;doc->generation=1;doc->root=new_node(instance,CFX_VALUE_KIND_TABLE);if(!doc->root){unregister_object(&doc->object);return CFX_STATUS_OUT_OF_MEMORY;}if(doc->layer==CFX_DOCUMENT_LAYER_LOSSLESS&&size){if(!copy_bytes(instance,data,size,&doc->source)){destroy_node(instance,doc->root);unregister_object(&doc->object);return CFX_STATUS_OUT_OF_MEMORY;}doc->source_size=size;}
    parser p={instance,doc,data,size,0,limits,0,0,0,0,0,err};cfx_status_t st=mode==CFX_MODE_CFX?parse_cfx_document(&p):parse_line_document(&p,mode==CFX_MODE_INI);if(st!=CFX_STATUS_OK){destroy_node(instance,doc->root);mem_free(instance,doc->source);doc->root=NULL;unregister_object(&doc->object);return st;}*out=doc;return CFX_STATUS_OK;
}
static cfx_mode_t file_mode(const char *filename) {
    const char *extension = strrchr(filename, '.');
    if (!extension) return CFX_MODE_AUTO;

    char ascii_extension[6];
    size_t length = strlen(extension);
    if (length >= sizeof(ascii_extension)) return CFX_MODE_AUTO;
    for (size_t i = 0; i < length; ++i) {
        char ch = extension[i];
        ascii_extension[i] = ch >= 'A' && ch <= 'Z' ? (char)(ch + ('a' - 'A')) : ch;
    }
    ascii_extension[length] = '\0';

    if (strcmp(ascii_extension, ".conf") == 0) return CFX_MODE_CONF;
    if (strcmp(ascii_extension, ".ini") == 0) return CFX_MODE_INI;
    if (strcmp(ascii_extension, ".cfx") == 0) return CFX_MODE_CFX;
    return CFX_MODE_AUTO;
}

static cfx_status_t parse_file_impl(cfx_instance_t *instance, cfx_mode_t mode,
                            const char *filename, const cfx_parse_options_t *options,
                            cfx_document_t **out, cfx_error_t **err, cfx_document_layer_t layer) {
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (!instance || instance->object.magic != CFX_MAGIC || !instance->object.live)
        return CFX_STATUS_ABI_MISUSE;
    if (!filename || !*filename)
        return fail(instance, CFX_STATUS_INVALID_ARGUMENT, "empty filename", 0, 0, 0, err);
    if (mode == CFX_MODE_AUTO) mode = file_mode(filename);
    if (mode != CFX_MODE_CFX && mode != CFX_MODE_INI && mode != CFX_MODE_CONF)
        return fail(instance, CFX_STATUS_INVALID_MODE, "invalid mode or unknown file extension",
                    0, 0, 0, err);
    if (options && (!object_valid(&options->object, OBJ_OPTIONS) ||
                    options->object.instance != instance))
        return fail(instance, CFX_STATUS_ABI_MISUSE, "invalid parse options for this instance",
                    0, 0, 0, err);

    FILE *file = fopen(filename, "rb");
    if (!file)
        return fail(instance, CFX_STATUS_IO_FAILURE, "could not open configuration file",
                    0, 0, 0, err);

    uint64_t limit = options ? options->limits.input_bytes : default_limits.input_bytes;
    /* Include the first excluded byte and enough prefix to recognize a UTF-8 BOM. */
    uint64_t max_read = limit < (uint64_t)SIZE_MAX ? limit + 1 : (uint64_t)SIZE_MAX;
    if (limit == 1) max_read = 3;
    uint8_t chunk[4096];
    uint8_t *data = NULL;
    uint64_t size = 0;
    uint64_t capacity = 0;
    cfx_status_t status = CFX_STATUS_OK;
    while (size < max_read) {
        uint64_t remaining = max_read - size;
        size_t request = remaining < sizeof(chunk) ? (size_t)remaining : sizeof(chunk);
        size_t count = fread(chunk, 1, request, file);
        if (ferror(file)) {
            status = CFX_STATUS_IO_FAILURE;
            break;
        }
        if (count == 0) break;

        uint64_t needed = size + (uint64_t)count;
        if (needed > capacity) {
            uint64_t next = capacity > max_read / 2 ? max_read : capacity * 2;
            if (next < needed) next = needed;
            uint8_t *grown = mem_alloc(instance, next);
            if (!grown) {
                status = CFX_STATUS_OUT_OF_MEMORY;
                break;
            }
            if (size) memcpy(grown, data, (size_t)size);
            mem_free(instance, data);
            data = grown;
            capacity = next;
        }
        memcpy(data + (size_t)size, chunk, count);
        size = needed;
        if (count < request) break;
    }
    if (status == CFX_STATUS_OK && size == (uint64_t)SIZE_MAX && size <= limit) {
        if (fgetc(file) != EOF) status = CFX_STATUS_OUT_OF_MEMORY;
        else if (ferror(file)) status = CFX_STATUS_IO_FAILURE;
    }
    if (fclose(file) != 0 && status == CFX_STATUS_OK) status = CFX_STATUS_IO_FAILURE;

    if (status == CFX_STATUS_OK)
        status = parse_bytes_impl(instance, mode, data, size, options, out, err, layer);
    else if (status == CFX_STATUS_IO_FAILURE)
        status = fail(instance, status, "could not read configuration file", 0, 0, 0, err);
    mem_free(instance, data);
    return status;
}

cfx_status_t cfx_parse_bytes(cfx_instance_t *instance, cfx_mode_t mode,
                                  const uint8_t *data, uint64_t size, const cfx_parse_options_t *options,
                                  cfx_config_t **out, cfx_error_t **err) {
    if (out) *out = NULL;
    cfx_document_t *parsed = NULL;
    cfx_status_t status = parse_bytes_impl(instance, mode, data, size, options,
                                          out ? &parsed : NULL, err, CFX_DOCUMENT_LAYER_SEMANTIC);
    if (out) *out = (cfx_config_t *)parsed;
    return status;
}

cfx_status_t cfx_parse_file(cfx_instance_t *instance, cfx_mode_t mode,
                                  const char *filename, const cfx_parse_options_t *options,
                                  cfx_config_t **out, cfx_error_t **err) {
    if (out) *out = NULL;
    cfx_document_t *parsed = NULL;
    cfx_status_t status = parse_file_impl(instance, mode, filename, options,
                                          out ? &parsed : NULL, err, CFX_DOCUMENT_LAYER_SEMANTIC);
    if (out) *out = (cfx_config_t *)parsed;
    return status;
}

cfx_status_t cfx_parse_syntax_bytes(cfx_instance_t *instance, cfx_mode_t mode,
                                  const uint8_t *data, uint64_t size, const cfx_parse_options_t *options,
                                  cfx_syntax_document_t **out, cfx_error_t **err) {
    if (out) *out = NULL;
    cfx_document_t *parsed = NULL;
    cfx_status_t status = parse_bytes_impl(instance, mode, data, size, options,
                                          out ? &parsed : NULL, err, CFX_DOCUMENT_LAYER_LOSSLESS);
    if (out) *out = (cfx_syntax_document_t *)parsed;
    return status;
}

cfx_status_t cfx_parse_syntax_file(cfx_instance_t *instance, cfx_mode_t mode,
                                  const char *filename, const cfx_parse_options_t *options,
                                  cfx_syntax_document_t **out, cfx_error_t **err) {
    if (out) *out = NULL;
    cfx_document_t *parsed = NULL;
    cfx_status_t status = parse_file_impl(instance, mode, filename, options,
                                          out ? &parsed : NULL, err, CFX_DOCUMENT_LAYER_LOSSLESS);
    if (out) *out = (cfx_syntax_document_t *)parsed;
    return status;
}

static cfx_status_t document_release(cfx_document_t *doc){if(check_doc(doc)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;for(uint64_t i=0;i<doc->value_count;i++)if(doc->values[i])unregister_object(&doc->values[i]->object);for(cfx_object *o=doc->object.instance->objects;o;o=o->next)if(o->kind==OBJ_ITERATOR){cfx_iterator_t *it=(cfx_iterator_t *)o;if(it->document==doc)unregister_object(o);}destroy_node(doc->object.instance,doc->root);doc->root=NULL;mem_free(doc->object.instance,doc->source);doc->source=NULL;mem_free(doc->object.instance,doc->values);doc->values=NULL;doc->value_count=0;unregister_object(&doc->object);return CFX_STATUS_OK;}
static cfx_status_t document_mode(const cfx_document_t *d,cfx_mode_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;*out=d->mode;return CFX_STATUS_OK;}
static cfx_status_t document_revision(const cfx_document_t *d,uint64_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;*out=d->revision;return CFX_STATUS_OK;}
static cfx_status_t document_root(const cfx_document_t *d,cfx_value_t **out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;cfx_value_t *v=value_for_node((cfx_document_t *)d,d->root);if(!v)return CFX_STATUS_OUT_OF_MEMORY;*out=v;return CFX_STATUS_OK;}
cfx_status_t cfx_value_kind(const cfx_value_t *v,cfx_value_kind_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node *n; cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;*out=n->kind;return CFX_STATUS_OK;}
cfx_status_t cfx_value_get_string(const cfx_value_t *v,const uint8_t **data,uint64_t *size){if(!data||!size)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_STRING)return CFX_STATUS_INVALID_ARGUMENT;*data=n->string;*size=n->string_size;return CFX_STATUS_OK;}
cfx_status_t cfx_value_get_integer(const cfx_value_t *v,int64_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_INTEGER)return CFX_STATUS_INVALID_ARGUMENT;*out=n->integer;return CFX_STATUS_OK;}
cfx_status_t cfx_value_get_float_bits(const cfx_value_t *v,uint64_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_FLOAT)return CFX_STATUS_INVALID_ARGUMENT;*out=n->float_bits;return CFX_STATUS_OK;}
cfx_status_t cfx_value_get_boolean(const cfx_value_t *v,uint8_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_BOOLEAN)return CFX_STATUS_INVALID_ARGUMENT;*out=n->boolean;return CFX_STATUS_OK;}
cfx_status_t cfx_value_is_null(const cfx_value_t *v,uint8_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;*out=n->kind==CFX_VALUE_KIND_NULL;return CFX_STATUS_OK;}
cfx_status_t cfx_value_array_length(const cfx_value_t *v,uint64_t *out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_ARRAY)return CFX_STATUS_INVALID_ARGUMENT;*out=n->array.count;return CFX_STATUS_OK;}
cfx_status_t cfx_value_array_at(const cfx_value_t *v,uint64_t index,cfx_value_t **out,cfx_error_t **err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_ARRAY||index>=n->array.count)return fail(v->object.instance,CFX_STATUS_INVALID_ARGUMENT,"array index out of range",0,1,1,err);cfx_value_t *child=value_for_node(v->document,n->array.items[index]);if(!child)return CFX_STATUS_OUT_OF_MEMORY;*out=child;return CFX_STATUS_OK;}
cfx_status_t cfx_value_table_lookup(const cfx_value_t *v,const uint8_t *key,uint64_t size,cfx_value_t **out,cfx_error_t **err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(!view_ok(key,size))return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_TABLE)return fail(v->object.instance,CFX_STATUS_INVALID_ARGUMENT,"value is not a table",0,1,1,err);cfx_node *child=table_lookup_node(n,key,size);if(!child)return fail(v->object.instance,CFX_STATUS_INVALID_ARGUMENT,"key not found",0,1,1,err);cfx_value_t *cv=value_for_node(v->document,child);if(!cv)return CFX_STATUS_OUT_OF_MEMORY;*out=cv;return CFX_STATUS_OK;}
cfx_status_t cfx_value_get_assertion(const cfx_value_t *v,uint8_t *present,const uint8_t **name,uint64_t *size){if(!present||!name||!size)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*n;cfx_status_t st=check_value(v,&n);if(st!=CFX_STATUS_OK)return st;*present=n->has_assertion;*name=n->has_assertion?n->assertion:NULL;*size=n->has_assertion?n->assertion_size:0;return CFX_STATUS_OK;}

cfx_status_t cfx_path_create(cfx_instance_t *instance, const uint8_t *const *components,
                             const uint64_t *sizes, uint64_t count, cfx_path_t **out,
                             cfx_error_t **err) {
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (!instance || !instance->object.live) return CFX_STATUS_ABI_MISUSE;
    if (count && (!components || !sizes))
        return fail(instance, CFX_STATUS_INVALID_ARGUMENT, "null path components", 0, 1, 1, err);

    uint64_t bytes;
    if (!mul_u64(count, sizeof(cfx_path_part), &bytes) || bytes > (uint64_t)SIZE_MAX)
        return CFX_STATUS_OUT_OF_MEMORY;
    cfx_path_t *path = mem_alloc(instance, sizeof(*path));
    if (!path) return CFX_STATUS_OUT_OF_MEMORY;
    memset(path, 0, sizeof(*path));

    cfx_status_t status = CFX_STATUS_OUT_OF_MEMORY;
    if (count) {
        path->parts = mem_alloc(instance, bytes);
        if (!path->parts) goto failed;
    }
    while (path->count < count) {
        uint64_t index = path->count;
        uint64_t invalid_offset;
        if (!view_ok(components[index], sizes[index])) {
            status = fail(instance, CFX_STATUS_INVALID_ARGUMENT, "null path component", 0, 1, 1, err);
            goto failed;
        }
        if (!validate_utf8(components[index], sizes[index], &invalid_offset)) {
            status = fail(instance, CFX_STATUS_INVALID_ARGUMENT, "invalid UTF-8 path component",
                          0, 1, 1, err);
            goto failed;
        }
        cfx_path_part *part = &path->parts[index];
        if (!copy_bytes(instance, components[index], sizes[index], &part->data)) goto failed;
        part->size = sizes[index];
        path->count++;
    }
    register_object(instance, &path->object, OBJ_PATH);
    *out = path;
    return CFX_STATUS_OK;

failed:
    for (uint64_t i = 0; i < path->count; i++) mem_free(instance, path->parts[i].data);
    mem_free(instance, path->parts);
    mem_free(instance, path);
    return status;
}
cfx_status_t cfx_path_release(cfx_path_t*p){if(!object_valid(p?&p->object:NULL,OBJ_PATH))return CFX_STATUS_ABI_MISUSE;unregister_object(&p->object);return CFX_STATUS_OK;}
static int parse_array_index(const uint8_t *data, uint64_t size, uint64_t *out) {
    if (!size || !data) return 0;
    uint64_t value = 0;
    for (uint64_t i = 0; i < size; i++) {
        if (data[i] < '0' || data[i] > '9') return 0;
        uint64_t digit = (uint64_t)(data[i] - '0');
        if (value > (UINT64_MAX - digit) / 10) return 0;
        value = value * 10 + digit;
    }
    *out = value;
    return 1;
}
static cfx_node *lookup_path_component(cfx_node *node, const cfx_path_part *part) {
    if (node->kind == CFX_VALUE_KIND_TABLE)
        return table_lookup_node(node, part->data, part->size);
    if (node->kind == CFX_VALUE_KIND_ARRAY) {
        uint64_t index;
        if (parse_array_index(part->data, part->size, &index) && index < node->array.count)
            return node->array.items[index];
    }
    return NULL;
}

static cfx_node *lookup_path_node(cfx_node *root, const cfx_path_t *path) {
    if (!path) return root;
    for (uint64_t i = 0; root && i < path->count; i++)
        root = lookup_path_component(root, &path->parts[i]);
    return root;
}
static cfx_status_t document_lookup(const cfx_document_t*d,const cfx_path_t*path,cfx_value_t**out,cfx_error_t**err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;if(!path||require_same(d->object.instance,&path->object)!=CFX_STATUS_OK||path->object.kind!=OBJ_PATH)return fail(d->object.instance,CFX_STATUS_ABI_MISUSE,"path belongs to another instance",0,1,1,err);cfx_node*n=lookup_path_node(d->root,path);if(!n)return fail(d->object.instance,CFX_STATUS_INVALID_ARGUMENT,"path not found",0,1,1,err);cfx_value_t*v=value_for_node((cfx_document_t*)d,n);if(!v)return CFX_STATUS_OUT_OF_MEMORY;*out=v;return CFX_STATUS_OK;}
cfx_status_t cfx_table_iterator_create(const cfx_value_t*table,cfx_iterator_t**out,cfx_error_t**err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;cfx_node*n;cfx_status_t st=check_value(table,&n);if(st!=CFX_STATUS_OK)return st;if(n->kind!=CFX_VALUE_KIND_TABLE)return fail(table->object.instance,CFX_STATUS_INVALID_ARGUMENT,"iterator requires table",0,1,1,err);cfx_iterator_t*it=(cfx_iterator_t*)mem_alloc(table->object.instance,sizeof(*it));if(!it)return CFX_STATUS_OUT_OF_MEMORY;memset(it,0,sizeof(*it));register_object(table->object.instance,&it->object,OBJ_ITERATOR);it->document=table->document;it->table=n;it->generation=table->document->generation;*out=it;return CFX_STATUS_OK;}
cfx_status_t cfx_iterator_next(cfx_iterator_t*it,const uint8_t**key,uint64_t*key_size,cfx_value_t**value,cfx_error_t**err){if(err)*err=NULL;if(!key||!key_size||!value)return CFX_STATUS_INVALID_ARGUMENT;*key=NULL;*key_size=0;*value=NULL;if(!object_valid(it?&it->object:NULL,OBJ_ITERATOR))return CFX_STATUS_ABI_MISUSE;if(!it->document||!it->document->object.live)return CFX_STATUS_ABI_MISUSE;if(it->generation!=it->document->generation)return fail(it->object.instance,CFX_STATUS_ITERATOR_INVALIDATED,"iterator invalidated",0,1,1,err);if(it->index>=it->table->entry_count)return CFX_STATUS_END;cfx_entry*e=&it->table->entries[it->index];cfx_value_t*v=value_for_node(it->document,e->value);if(!v)return CFX_STATUS_OUT_OF_MEMORY;it->index++;*key=e->key;*key_size=e->key_size;*value=v;return CFX_STATUS_OK;}
cfx_status_t cfx_iterator_destroy(cfx_iterator_t*it){if(!object_valid(it?&it->object:NULL,OBJ_ITERATOR))return CFX_STATUS_ABI_MISUSE;unregister_object(&it->object);return CFX_STATUS_OK;}

static cfx_node *builder_value(const cfx_value_builder_t*b){return b&&object_valid(&b->object,OBJ_BUILDER)?b->node:NULL;}
cfx_status_t cfx_value_builder_create(cfx_instance_t*i,cfx_value_kind_t kind,cfx_value_builder_t**out,cfx_error_t**err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(!i||!i->object.live)return CFX_STATUS_ABI_MISUSE;if(kind<CFX_VALUE_KIND_STRING||kind>CFX_VALUE_KIND_TABLE)return fail(i,CFX_STATUS_INVALID_ARGUMENT,"invalid builder kind",0,1,1,err);cfx_value_builder_t*b=(cfx_value_builder_t*)mem_alloc(i,sizeof(*b));if(!b)return CFX_STATUS_OUT_OF_MEMORY;memset(b,0,sizeof(*b));register_object(i,&b->object,OBJ_BUILDER);b->node=new_node(i,kind);if(!b->node){unregister_object(&b->object);return CFX_STATUS_OUT_OF_MEMORY;}*out=b;return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_set_string(cfx_value_builder_t*b,const uint8_t*data,uint64_t size,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b);if(!n)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_STRING||!view_ok(data,size))return CFX_STATUS_INVALID_ARGUMENT;if(!validate_utf8(data,size,&size))return fail(b->object.instance,CFX_STATUS_INVALID_ARGUMENT,"invalid UTF-8",0,1,1,err);if(!set_node_string(b->object.instance,n,data,size))return CFX_STATUS_OUT_OF_MEMORY;return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_set_integer(cfx_value_builder_t*b,int64_t value,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b);if(!n)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_INTEGER)return CFX_STATUS_INVALID_ARGUMENT;n->integer=value;return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_set_float_bits(cfx_value_builder_t*b,uint64_t bits,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b);if(!n)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_FLOAT)return CFX_STATUS_INVALID_ARGUMENT;double d;memcpy(&d,&bits,sizeof(d));if(!isfinite(d))return fail(b->object.instance,CFX_STATUS_INVALID_ARGUMENT,"non-finite float",0,1,1,err);n->float_bits=bits;return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_set_boolean(cfx_value_builder_t*b,uint8_t value,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b);if(!n)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_BOOLEAN||value>1)return CFX_STATUS_INVALID_ARGUMENT;n->boolean=value;return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_array_append(cfx_value_builder_t*b,const cfx_value_builder_t*element,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b),*e=builder_value(element);if(!n||!e)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_ARRAY||element->object.instance!=b->object.instance)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*copy=clone_node(b->object.instance,e);if(!copy)return CFX_STATUS_OUT_OF_MEMORY;if(!array_append(b->object.instance,n,copy)){destroy_node(b->object.instance,copy);return CFX_STATUS_OUT_OF_MEMORY;}return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_table_set(cfx_value_builder_t*b,const uint8_t*key,uint64_t size,const cfx_value_builder_t*value,cfx_error_t**err){if(err)*err=NULL;cfx_node*n=builder_value(b),*v=builder_value(value);if(!n||!v)return CFX_STATUS_ABI_MISUSE;if(n->kind!=CFX_VALUE_KIND_TABLE||value->object.instance!=b->object.instance||!view_ok(key,size))return CFX_STATUS_INVALID_ARGUMENT;cfx_node*copy=clone_node(b->object.instance,v);if(!copy)return CFX_STATUS_OUT_OF_MEMORY;if(!table_set_node(b->object.instance,n,key,size,copy,0)){destroy_node(b->object.instance,copy);return CFX_STATUS_INVALID_ARGUMENT;}return CFX_STATUS_OK;}
cfx_status_t cfx_value_builder_release(cfx_value_builder_t*b){if(!object_valid(b?&b->object:NULL,OBJ_BUILDER))return CFX_STATUS_ABI_MISUSE;unregister_object(&b->object);return CFX_STATUS_OK;}

typedef struct {cfx_instance_t *instance;uint8_t *data;uint64_t size,capacity,limit;int failed;} outbuf;
static int out_append(outbuf*o,const uint8_t*d,uint64_t n){uint64_t need;if(!add_u64(o->size,n,&need)||need>o->limit){o->failed=1;return 0;}if(need>o->capacity){uint64_t cap=o->capacity?o->capacity*2:256;while(cap<need){if(cap>UINT64_MAX/2){cap=need;break;}cap*=2;}uint8_t*nb=(uint8_t*)mem_alloc(o->instance,cap);if(!nb){o->failed=1;return 0;}if(o->data)memcpy(nb,o->data,(size_t)o->size);mem_free(o->instance,o->data);o->data=nb;o->capacity=cap;}if(n)memcpy(o->data+o->size,d,(size_t)n);o->size=need;return 1;}
static int out_str(outbuf*o,const char*s){return out_append(o,(const uint8_t*)s,(uint64_t)strlen(s));}
static int out_ch(outbuf*o,uint8_t c){return out_append(o,&c,1);}
 static int bare_key(const uint8_t*s,uint64_t n){if(!n||!is_bare_start(s[0]))return 0;for(uint64_t i=1;i<n;i++)if(!is_bare_char(s[i]))return 0;return 1;}
 static int cfx_bare_key(const uint8_t*s,uint64_t n);
static int out_rune(outbuf*o,uint32_t r){uint8_t b[4];uint64_t n=r<0x80?1:r<0x800?2:r<0x10000?3:4;if(n==1)b[0]=(uint8_t)r;else if(n==2){b[0]=(uint8_t)(0xc0|(r>>6));b[1]=(uint8_t)(0x80|(r&63));}else if(n==3){b[0]=(uint8_t)(0xe0|(r>>12));b[1]=(uint8_t)(0x80|((r>>6)&63));b[2]=(uint8_t)(0x80|(r&63));}else{b[0]=(uint8_t)(0xf0|(r>>18));b[1]=(uint8_t)(0x80|((r>>12)&63));b[2]=(uint8_t)(0x80|((r>>6)&63));b[3]=(uint8_t)(0x80|(r&63));}return out_append(o,b,n);}
static int out_quoted(outbuf*o,const uint8_t*s,uint64_t n,int ini,int multi){if(!out_str(o,multi?"\"\"\"":"\""))return 0;for(uint64_t i=0;i<n;){uint64_t used;uint32_t r;if(!utf8_decode(s+i,n-i,&used,&r))return 0;i+=used;switch(r){case '\\':if(!out_str(o,"\\\\"))return 0;break;case '"':if(!out_str(o,"\\\""))return 0;break;case '\b':if(ini){char b[16];snprintf(b,sizeof(b),"\\u%04" PRIX32,(uint32_t)r);if(!out_str(o,b))return 0;}else if(!out_str(o,"\\b"))return 0;break;case '\f':if(ini){char b[16];snprintf(b,sizeof(b),"\\u%04" PRIX32,(uint32_t)r);if(!out_str(o,b))return 0;}else if(!out_str(o,"\\f"))return 0;break;case '\n':if(multi){if(!out_ch(o,'\n'))return 0;}else if(!out_str(o,"\\n"))return 0;break;case '\r':if(!out_str(o,"\\r"))return 0;break;case '\t':if(!out_str(o,"\\t"))return 0;break;default:if(control_scalar(r)){char b[16];if(ini||r<=0xffff)snprintf(b,sizeof(b),"\\u%04" PRIX32,r);else snprintf(b,sizeof(b),"\\U%08" PRIX32,r);if(!out_str(o,b))return 0;}else if(!out_rune(o,r))return 0;}
    }return out_str(o,multi?"\"\"\"":"\"");}
static int node_to_text(outbuf*o,const cfx_node*n,cfx_mode_t mode,uint64_t depth);
static int entry_compare(const void*x,const void*y){const cfx_entry*a=*(const cfx_entry*const*)x,*b=*(const cfx_entry*const*)y;uint64_t z=a->key_size<b->key_size?a->key_size:b->key_size;int c=z?memcmp(a->key,b->key,(size_t)z):0;return c?c:(a->key_size<b->key_size?-1:a->key_size>b->key_size);}
 static int sorted_entries(const cfx_node*n,cfx_entry***out,uint64_t*count){*count=n->entry_count;*out=NULL;if(!n->entry_count)return 1;uint64_t bytes;if(!mul_u64(n->entry_count,sizeof(cfx_entry*),&bytes))return 0;cfx_entry**a=(cfx_entry**)mem_alloc(n->instance,bytes);if(!a)return 0;for(uint64_t i=0;i<n->entry_count;i++)a[i]=&n->entries[i];qsort(a,(size_t)n->entry_count,sizeof(cfx_entry*),entry_compare);*out=a;return 1;}
static int ini_raw(const uint8_t*s,uint64_t n){if(!n||s[0]=='"'||s[0]=='#'||s[0]==';')return 0;uint64_t used;uint32_t r;for(uint64_t i=0;i<n;){if(!utf8_decode(s+i,n-i,&used,&r))return 0;if(control_scalar(r)||r=='\n'||r=='\r'||((r=='#'||r==';')&&i>0&&(s[i-1]==' '||s[i-1]=='\t')))return 0;i+=used;}return s[n-1]!=' '&&s[n-1]!='\t';}
static int conf_raw(const uint8_t*s,uint64_t n){if(!n||s[0]==' '||s[0]=='\t'||s[0]=='#')return 0;uint64_t used;uint32_t r;for(uint64_t i=0;i<n;){if(!utf8_decode(s+i,n-i,&used,&r))return 0;if(control_scalar(r)||r=='\n'||r=='\r'||(r=='#'&&i>0&&(s[i-1]==' '||s[i-1]=='\t')))return 0;i+=used;}return 1;}
static int shortest_float_text(double value, char *best, size_t size) {
    float_conversion conversion;
    if (!float_conversion_begin(&conversion)) return 0;

    uint64_t target_bits;
    memcpy(&target_bits, &value, sizeof(target_bits));
    size_t best_len = SIZE_MAX;
    for (int precision = 1; precision <= DBL_DECIMAL_DIG; ++precision) {
        char candidate[128];
        const int length = float_conversion_format(&conversion, candidate, sizeof(candidate),
                                                   precision, value);
        if (length <= 0 || (size_t)length >= sizeof(candidate) || (size_t)length >= size) continue;
        if ((size_t)length >= best_len) continue;
        char *end = NULL;
        const double parsed = float_conversion_parse(&conversion, candidate, &end);
        uint64_t parsed_bits;
        memcpy(&parsed_bits, &parsed, sizeof(parsed_bits));
        if (end == candidate + length && parsed_bits == target_bits) {
            best_len = (size_t)length;
            memcpy(best, candidate, best_len + 1);
        }
    }
    float_conversion_end(&conversion);
    return best_len != SIZE_MAX;
}

static int out_float(outbuf *o, uint64_t bits) {
    double value;
    memcpy(&value, &bits, sizeof(value));
    if (!isfinite(value)) return 0;
    if (value == 0.0) return out_str(o, (bits >> 63) ? "-0.0" : "0.0");
    const int negative = signbit(value) != 0;
    if (negative) value = -value;

    char text[128];
    if (!shortest_float_text(value, text, sizeof(text))) return 0;
    char *exponent_marker = strpbrk(text, "eE");
    int exponent = 0;
    if (exponent_marker) {
        *exponent_marker = '\0';
        exponent = (int)strtol(exponent_marker + 1, NULL, 10);
    }
    const char *dot = strchr(text, '.');
    const int integer_digits = dot ? (int)(dot - text) : (int)strlen(text);
    char digits[128];
    size_t digit_count = 0;
    for (const char *p = text; *p; ++p) {
        if (*p != '.') digits[digit_count++] = *p;
    }
    while (digit_count > 1 && digits[digit_count - 1] == '0') --digit_count;

    const int decimal_position = integer_digits + exponent;
    const int decimal_exponent = decimal_position - 1;
    if (negative && !out_ch(o, '-')) return 0;
    if (decimal_exponent >= -6 && decimal_exponent <= 20) {
        if (decimal_position <= 0) {
            if (!out_str(o, "0.")) return 0;
            for (int i = 0; i < -decimal_position; ++i) {
                if (!out_ch(o, '0')) return 0;
            }
            return out_append(o, (const uint8_t *)digits, (uint64_t)digit_count);
        }
        if ((size_t)decimal_position >= digit_count) {
            if (!out_append(o, (const uint8_t *)digits, (uint64_t)digit_count)) return 0;
            for (size_t i = digit_count; i < (size_t)decimal_position; ++i) {
                if (!out_ch(o, '0')) return 0;
            }
            return out_str(o, ".0");
        }
        return out_append(o, (const uint8_t *)digits, (uint64_t)decimal_position) &&
               out_ch(o, '.') &&
               out_append(o, (const uint8_t *)digits + decimal_position,
                          (uint64_t)(digit_count - (size_t)decimal_position));
    }
    if (!out_ch(o, (uint8_t)digits[0])) return 0;
    if (digit_count > 1 &&
        (!out_ch(o, '.') || !out_append(o, (const uint8_t *)digits + 1, (uint64_t)(digit_count - 1)))) return 0;
    char exponent_text[32];
    snprintf(exponent_text, sizeof(exponent_text), "e%d", decimal_exponent);
    return out_str(o, exponent_text);
}
  static int node_to_text(outbuf*o,const cfx_node*n,cfx_mode_t mode,uint64_t depth){if(depth>o->limit)return 0;char num[128];switch(n->kind){case CFX_VALUE_KIND_STRING:if(n->string_size==0&&(mode==CFX_MODE_INI||mode==CFX_MODE_CONF))return 1;if(mode==CFX_MODE_INI&&ini_raw(n->string,n->string_size))return out_append(o,n->string,n->string_size);if(mode==CFX_MODE_CONF&&conf_raw(n->string,n->string_size))return out_append(o,n->string,n->string_size);return mode==CFX_MODE_INI?out_quoted(o,n->string,n->string_size,1,0):mode==CFX_MODE_CFX?out_quoted(o,n->string,n->string_size,0,n->string_size&&memchr(n->string,'\n',(size_t)n->string_size)!=NULL):0;case CFX_VALUE_KIND_INTEGER:snprintf(num,sizeof(num),"%" PRId64,n->integer);return out_str(o,num);case CFX_VALUE_KIND_FLOAT:return out_float(o,n->float_bits);case CFX_VALUE_KIND_BOOLEAN:return out_str(o,n->boolean?"true":"false");case CFX_VALUE_KIND_NULL:return out_str(o,"null");case CFX_VALUE_KIND_ARRAY:if(!out_ch(o,'['))return 0;for(uint64_t i=0;i<n->array.count;i++){if(i&&!out_str(o,", "))return 0;if(!node_to_text(o,n->array.items[i],mode,depth+1))return 0;}return out_ch(o,']');case CFX_VALUE_KIND_TABLE:{if(!out_ch(o,'{'))return 0;cfx_entry**a=NULL;uint64_t count=0;if(!sorted_entries(n,&a,&count))return 0;if(count&&!out_ch(o,' ')){mem_free(o->instance,a);return 0;}for(uint64_t i=0;i<count;i++){if(i&&!out_str(o,", ")){mem_free(o->instance,a);return 0;}if(mode==CFX_MODE_CFX){if(cfx_bare_key(a[i]->key,a[i]->key_size)){if(!out_append(o,a[i]->key,a[i]->key_size)){mem_free(o->instance,a);return 0;}}else if(!out_quoted(o,a[i]->key,a[i]->key_size,0,0)){mem_free(o->instance,a);return 0;}}else if(!out_append(o,a[i]->key,a[i]->key_size)){mem_free(o->instance,a);return 0;}if(!out_str(o," = ")||!node_to_text(o,a[i]->value,mode,depth+1)){mem_free(o->instance,a);return 0;}}mem_free(o->instance,a);return count?out_str(o," }"):out_ch(o,'}');}default:return 0;}}
 static int canonical_line(outbuf*o,const cfx_node*root,cfx_mode_t mode){cfx_entry**a=NULL;uint64_t count=0;if(!sorted_entries(root,&a,&count))return 0;int wrote=0;for(uint64_t i=0;i<count;i++)if(a[i]->value->kind!=CFX_VALUE_KIND_TABLE){if(wrote&&!out_ch(o,'\n')){mem_free(o->instance,a);return 0;}if(!bare_key(a[i]->key,a[i]->key_size)){mem_free(o->instance,a);return 0;}const char*sep=(a[i]->value->kind==CFX_VALUE_KIND_STRING&&a[i]->value->string_size==0)?" =":" = ";if(!out_append(o,a[i]->key,a[i]->key_size)||!out_str(o,sep)||!node_to_text(o,a[i]->value,mode,0)){mem_free(o->instance,a);return 0;}wrote=1;}for(uint64_t i=0;i<count;i++)if(a[i]->value->kind==CFX_VALUE_KIND_TABLE){cfx_node*t=a[i]->value;if(t->closed)continue;if(wrote&&!out_str(o,"\n\n")){mem_free(o->instance,a);return 0;}if(!bare_key(a[i]->key,a[i]->key_size)){mem_free(o->instance,a);return 0;}if(!out_ch(o,'[')||!out_append(o,a[i]->key,a[i]->key_size)||!out_str(o,"]")){mem_free(o->instance,a);return 0;}cfx_entry**b=NULL;uint64_t bc=0;if(!sorted_entries(t,&b,&bc)){mem_free(o->instance,a);return 0;}for(uint64_t j=0;j<bc;j++){if(!out_ch(o,'\n')||!bare_key(b[j]->key,b[j]->key_size)){mem_free(o->instance,b);mem_free(o->instance,a);return 0;}const char*s=(b[j]->value->kind==CFX_VALUE_KIND_STRING&&b[j]->value->string_size==0)?" =":" = ";if(!out_append(o,b[j]->key,b[j]->key_size)||!out_str(o,s)||!node_to_text(o,b[j]->value,mode,0)){mem_free(o->instance,b);mem_free(o->instance,a);return 0;}}mem_free(o->instance,b);wrote=1;}mem_free(o->instance,a);return wrote?out_ch(o,'\n'):1;}
  static int canonical_cfx_table_legacy(outbuf*o,const cfx_node*root,uint8_t **path,uint64_t *sizes,uint64_t depth){cfx_entry**a=NULL;uint64_t count=0;if(!sorted_entries(root,&a,&count))return 0;int wrote=0;for(uint64_t i=0;i<count;i++)if(a[i]->value->kind!=CFX_VALUE_KIND_TABLE||a[i]->value->closed){if(depth&&wrote==0){if(!out_ch(o,'['))goto bad;for(uint64_t k=0;k<depth;k++){if(k&&!out_ch(o,'.'))goto bad;if(bare_key(path[k],sizes[k])){if(!out_append(o,path[k],sizes[k]))goto bad;}else if(!out_quoted(o,path[k],sizes[k],0,0))goto bad;}if(!out_ch(o,']'))goto bad;}if(wrote||depth){if(!out_ch(o,'\n'))goto bad;}if(!bare_key(a[i]->key,a[i]->key_size)){if(!out_quoted(o,a[i]->key,a[i]->key_size,0,0))goto bad;}else if(!out_append(o,a[i]->key,a[i]->key_size))goto bad;if(a[i]->value->has_assertion){if(!out_ch(o,':')||!out_append(o,a[i]->value->assertion,a[i]->value->assertion_size))goto bad;}if(!out_str(o," = ")||!node_to_text(o,a[i]->value,CFX_MODE_CFX,depth))goto bad;wrote=1;}
      for(uint64_t i=0;i<count;i++)if(a[i]->value->kind==CFX_VALUE_KIND_TABLE&&!a[i]->value->closed){uint64_t path_count=depth+1,path_bytes,path_size;if(!mul_u64(path_count,sizeof(uint8_t*),&path_bytes)||!mul_u64(path_count,sizeof(uint64_t),&path_size))goto bad;uint8_t**np=(uint8_t**)mem_alloc(o->instance,path_bytes);uint64_t*ns=(uint64_t*)mem_alloc(o->instance,path_size);if(!np||!ns){mem_free(o->instance,np);mem_free(o->instance,ns);goto bad;}for(uint64_t k=0;k<depth;k++){np[k]=path[k];ns[k]=sizes[k];}np[depth]=a[i]->key;ns[depth]=a[i]->key_size;if(wrote&&!out_str(o,"\n\n")){mem_free(o->instance,np);mem_free(o->instance,ns);goto bad;}if(!canonical_cfx_table_legacy(o,a[i]->value,np,ns,depth+1)){mem_free(o->instance,np);mem_free(o->instance,ns);goto bad;}mem_free(o->instance,np);mem_free(o->instance,ns);wrote=1;}mem_free(o->instance,a);return wrote?1:1;bad:mem_free(o->instance,a);return 0;}
  static int cfx_bare_key(const uint8_t*s,uint64_t n){return bare_key(s,n)&&!(n==3&&!memcmp(s,"---",3));}
  static int canonical_internal_index(const uint8_t*s,uint64_t n){uint64_t index=0;return n>1&&s[0]==0&&path_index_value(s,n,&index);}
  static int canonical_path_has_index(uint8_t**path,uint64_t*sizes,uint64_t depth){for(uint64_t i=0;i<depth;i++)if(canonical_internal_index(path[i],sizes[i]))return 1;return 0;}
  static int canonical_all_table_array(const cfx_node*n){if(!n||n->kind!=CFX_VALUE_KIND_ARRAY||n->array.count==0)return 0;for(uint64_t i=0;i<n->array.count;i++)if(!n->array.items[i]||n->array.items[i]->kind!=CFX_VALUE_KIND_TABLE)return 0;return 1;}
  static int canonical_begin_block(outbuf*o){if(!o->size)return 1;if(o->size>=2&&o->data[o->size-1]=='\n'&&o->data[o->size-2]=='\n')return 1;return out_ch(o,'\n');}
  static int canonical_key(outbuf*o,const uint8_t*s,uint64_t n){return cfx_bare_key(s,n)?out_append(o,s,n):out_quoted(o,s,n,0,0);}
  static int canonical_header(outbuf*o,uint8_t**path,uint64_t*sizes,uint64_t depth,int array){if(!out_str(o,array?"[[":"["))return 0;int wrote=0;for(uint64_t i=0;i<depth;i++){if(canonical_internal_index(path[i],sizes[i]))continue;if(wrote&&!out_ch(o,'.'))return 0;if(!canonical_key(o,path[i],sizes[i]))return 0;wrote=1;}return out_str(o,array?"]]\n":"]\n");}
  static int canonical_assignment(outbuf*o,const cfx_entry*entry,uint64_t depth){if(!canonical_key(o,entry->key,entry->key_size))return 0;if(entry->value->has_assertion&&!out_ch(o,':'))return 0;if(entry->value->has_assertion&&!out_append(o,entry->value->assertion,entry->value->assertion_size))return 0;if(!out_str(o," = ")||!node_to_text(o,entry->value,CFX_MODE_CFX,depth))return 0;return out_ch(o,'\n');}
  static int canonical_table_body(outbuf*o,const cfx_node*table,uint8_t**path,uint64_t*sizes,uint64_t depth);
  static int canonical_emit_open_table(outbuf*o,const cfx_node*table,uint8_t**path,uint64_t*sizes,uint64_t depth){cfx_entry**entries=NULL;uint64_t count=0;if(!sorted_entries(table,&entries,&count))return 0;int direct=0;for(uint64_t i=0;i<count;i++){cfx_node*v=entries[i]->value;if(!(v->kind==CFX_VALUE_KIND_TABLE&&!v->closed)&&!(canonical_all_table_array(v)&&!v->has_assertion&&!canonical_path_has_index(path,sizes,depth)))direct=1;}mem_free(o->instance,entries);if(direct||count==0){if(!canonical_begin_block(o)||!canonical_header(o,path,sizes,depth,0))return 0;}return canonical_table_body(o,table,path,sizes,depth);}
  static int canonical_emit_array(outbuf*o,const cfx_node*array,uint8_t**path,uint64_t*sizes,uint64_t depth){if(!canonical_begin_block(o)||!canonical_header(o,path,sizes,depth,1))return 0;uint8_t**base=NULL;uint64_t*base_sizes=NULL;uint64_t base_count=0;if(path_extend_copy(o->instance,&base,&base_sizes,&base_count,path,sizes,depth)!=CFX_STATUS_OK)return 0;for(uint64_t i=0;i<array->array.count;i++){if(i&&(!out_ch(o,'\n')||!out_str(o,"---\n"))){free_path_parts(o->instance,base,base_sizes,base_count);return 0;}uint8_t**entry_path=NULL;uint64_t*entry_sizes=NULL;uint64_t entry_count=0;if(path_extend_copy(o->instance,&entry_path,&entry_sizes,&entry_count,base,base_sizes,base_count)!=CFX_STATUS_OK||path_add_index(o->instance,&entry_path,&entry_sizes,&entry_count,i)!=CFX_STATUS_OK){free_path_parts(o->instance,entry_path,entry_sizes,entry_count);free_path_parts(o->instance,base,base_sizes,base_count);return 0;}if(!canonical_table_body(o,array->array.items[i],entry_path,entry_sizes,entry_count)){free_path_parts(o->instance,entry_path,entry_sizes,entry_count);free_path_parts(o->instance,base,base_sizes,base_count);return 0;}free_path_parts(o->instance,entry_path,entry_sizes,entry_count);}free_path_parts(o->instance,base,base_sizes,base_count);return 1;}
  static int canonical_table_body(outbuf*o,const cfx_node*table,uint8_t**path,uint64_t*sizes,uint64_t depth){cfx_entry**entries=NULL;uint64_t count=0;if(!sorted_entries(table,&entries,&count))return 0;for(uint64_t i=0;i<count;i++){cfx_node*v=entries[i]->value;if(v->kind==CFX_VALUE_KIND_TABLE&&!v->closed)continue;if(canonical_all_table_array(v)&&!v->has_assertion&&!canonical_path_has_index(path,sizes,depth))continue;if(!canonical_assignment(o,entries[i],depth)){mem_free(o->instance,entries);return 0;}}for(uint64_t i=0;i<count;i++){cfx_node*v=entries[i]->value;if(v->kind==CFX_VALUE_KIND_TABLE&&!v->closed){uint8_t**child=NULL;uint64_t*child_sizes=NULL;uint64_t child_count=0;if(path_extend_copy(o->instance,&child,&child_sizes,&child_count,path,sizes,depth)!=CFX_STATUS_OK||path_add_copy(o->instance,&child,&child_sizes,&child_count,entries[i]->key,entries[i]->key_size)!=CFX_STATUS_OK){free_path_parts(o->instance,child,child_sizes,child_count);mem_free(o->instance,entries);return 0;}if(!canonical_emit_open_table(o,v,child,child_sizes,child_count)){free_path_parts(o->instance,child,child_sizes,child_count);mem_free(o->instance,entries);return 0;}free_path_parts(o->instance,child,child_sizes,child_count);}else if(canonical_all_table_array(v)&&!v->has_assertion&&!canonical_path_has_index(path,sizes,depth)){uint8_t**array_path=NULL;uint64_t*array_sizes=NULL;uint64_t array_count=0;if(path_extend_copy(o->instance,&array_path,&array_sizes,&array_count,path,sizes,depth)!=CFX_STATUS_OK||path_add_copy(o->instance,&array_path,&array_sizes,&array_count,entries[i]->key,entries[i]->key_size)!=CFX_STATUS_OK){free_path_parts(o->instance,array_path,array_sizes,array_count);mem_free(o->instance,entries);return 0;}if(!canonical_emit_array(o,v,array_path,array_sizes,array_count)){free_path_parts(o->instance,array_path,array_sizes,array_count);mem_free(o->instance,entries);return 0;}free_path_parts(o->instance,array_path,array_sizes,array_count);}}mem_free(o->instance,entries);return 1;}
  static int canonical_cfx_table(outbuf*o,const cfx_node*root,uint8_t**path,uint64_t*sizes,uint64_t depth){return canonical_table_body(o,root,path,sizes,depth);}
  static cfx_status_t serialize_document(const cfx_document_t*d,cfx_output_format_t format,uint8_t**data,uint64_t*size,cfx_error_t**err){if(format!=CFX_OUTPUT_CANONICAL&&format!=CFX_OUTPUT_LOSSLESS)return fail(d->object.instance,CFX_STATUS_INVALID_ARGUMENT,"invalid output format",0,1,1,err);if(format==CFX_OUTPUT_LOSSLESS&&d->layer!=CFX_DOCUMENT_LAYER_LOSSLESS)return fail(d->object.instance,CFX_STATUS_UNSUPPORTED_REPRESENTATION,"lossless output requires lossless document",0,1,1,err);outbuf o={d->object.instance,NULL,0,0,d->limits.output_bytes,0};int ok;if(format==CFX_OUTPUT_LOSSLESS)ok=out_append(&o,d->source,d->source_size);else if(d->mode==CFX_MODE_CFX){ok=canonical_cfx_table(&o,d->root,NULL,NULL,0);if(ok&&o.size&&o.data[o.size-1]!='\n'&&!out_ch(&o,'\n'))ok=0;}else ok=canonical_line(&o,d->root,d->mode);if(!ok||o.failed){mem_free(d->object.instance,o.data);return fail(d->object.instance,CFX_STATUS_RESOURCE_LIMIT,"output exceeds limit",0,1,1,err);}*data=o.data;*size=o.size;return CFX_STATUS_OK;}
static cfx_status_t document_write(const cfx_document_t*d,cfx_output_format_t format,cfx_write_fn write,void*user,cfx_error_t**err){if(err)*err=NULL;if(!write)return CFX_STATUS_INVALID_ARGUMENT;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;uint8_t*data=NULL;uint64_t size=0;cfx_status_t st=serialize_document(d,format,&data,&size,err);if(st!=CFX_STATUS_OK)return st;st=write(user,data,size);mem_free(d->object.instance,data);if(st!=CFX_STATUS_OK)return fail(d->object.instance,CFX_STATUS_IO_FAILURE,"output sink failed",0,1,1,err);return CFX_STATUS_OK;}
static cfx_status_t document_to_buffer(const cfx_document_t*d,cfx_output_format_t format,cfx_buffer_t**out,cfx_error_t**err){if(err)*err=NULL;if(!out)return CFX_STATUS_INVALID_ARGUMENT;*out=NULL;if(check_doc(d)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;uint8_t*data=NULL;uint64_t size=0;cfx_status_t st=serialize_document(d,format,&data,&size,err);if(st!=CFX_STATUS_OK)return st;cfx_buffer_t*b=(cfx_buffer_t*)mem_alloc(d->object.instance,sizeof(*b));if(!b){mem_free(d->object.instance,data);return CFX_STATUS_OUT_OF_MEMORY;}memset(b,0,sizeof(*b));register_object(d->object.instance,&b->object,OBJ_BUFFER);b->data=data;b->size=size;*out=b;return CFX_STATUS_OK;}
cfx_status_t cfx_config_release(cfx_config_t *handle) {
    cfx_document_t *document = (cfx_document_t *)handle;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_release(document);
}

cfx_status_t cfx_config_mode(const cfx_config_t *handle,
    cfx_mode_t *out) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_mode(document, out);
}

cfx_status_t cfx_config_root(const cfx_config_t *handle,
    cfx_value_t **out) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_root(document, out);
}

cfx_status_t cfx_config_lookup(const cfx_config_t *handle,
    const cfx_path_t *path, cfx_value_t **out, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_lookup(document, path, out, err);
}

cfx_status_t cfx_config_encode(const cfx_config_t *handle,
    cfx_write_fn write, void *user, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!write) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_write(document, CFX_OUTPUT_CANONICAL, write, user, err);
}

cfx_status_t cfx_config_encode_to_buffer(const cfx_config_t *handle,
    cfx_buffer_t **out, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_SEMANTIC) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_to_buffer(document, CFX_OUTPUT_CANONICAL, out, err);
}

cfx_status_t cfx_syntax_document_release(cfx_syntax_document_t *handle) {
    cfx_document_t *document = (cfx_document_t *)handle;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_release(document);
}

cfx_status_t cfx_syntax_document_mode(const cfx_syntax_document_t *handle,
    cfx_mode_t *out) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_mode(document, out);
}

cfx_status_t cfx_syntax_document_root(const cfx_syntax_document_t *handle,
    cfx_value_t **out) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_root(document, out);
}

cfx_status_t cfx_syntax_document_lookup(const cfx_syntax_document_t *handle,
    const cfx_path_t *path, cfx_value_t **out, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_lookup(document, path, out, err);
}

cfx_status_t cfx_syntax_document_encode(const cfx_syntax_document_t *handle,
    cfx_write_fn write, void *user, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!write) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_write(document, CFX_OUTPUT_CANONICAL, write, user, err);
}

cfx_status_t cfx_syntax_document_encode_to_buffer(const cfx_syntax_document_t *handle,
    cfx_buffer_t **out, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_to_buffer(document, CFX_OUTPUT_CANONICAL, out, err);
}

cfx_status_t cfx_syntax_document_revision(const cfx_syntax_document_t *handle,
    uint64_t *out) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_revision(document, out);
}

cfx_status_t cfx_syntax_document_render(const cfx_syntax_document_t *handle,
    cfx_write_fn write, void *user, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!write) return CFX_STATUS_INVALID_ARGUMENT;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_write(document, CFX_OUTPUT_LOSSLESS, write, user, err);
}

cfx_status_t cfx_syntax_document_render_to_buffer(const cfx_syntax_document_t *handle,
    cfx_buffer_t **out, cfx_error_t **err) {
    const cfx_document_t *document = (const cfx_document_t *)handle;
    clear_error(err);
    if (!out) return CFX_STATUS_INVALID_ARGUMENT;
    *out = NULL;
    if (check_doc_layer(document, CFX_DOCUMENT_LAYER_LOSSLESS) != CFX_STATUS_OK)
        return CFX_STATUS_ABI_MISUSE;
    return document_to_buffer(document, CFX_OUTPUT_LOSSLESS, out, err);
}

cfx_status_t cfx_buffer_data(const cfx_buffer_t*b,const uint8_t**data,uint64_t*size){if(!data||!size)return CFX_STATUS_INVALID_ARGUMENT;if(!object_valid(b?&b->object:NULL,OBJ_BUFFER))return CFX_STATUS_ABI_MISUSE;*data=b->data;*size=b->size;return CFX_STATUS_OK;}
cfx_status_t cfx_buffer_copy(const cfx_buffer_t*b,uint8_t*dst,uint64_t cap,uint64_t*required){if(!required)return CFX_STATUS_INVALID_ARGUMENT;if(!object_valid(b?&b->object:NULL,OBJ_BUFFER))return CFX_STATUS_ABI_MISUSE;*required=b->size;if(cap<b->size)return CFX_STATUS_BUFFER_TOO_SMALL;if(b->size&&!dst)return CFX_STATUS_INVALID_ARGUMENT;if(b->size)memcpy(dst,b->data,(size_t)b->size);return CFX_STATUS_OK;}
cfx_status_t cfx_buffer_release(cfx_buffer_t*b){if(!object_valid(b?&b->object:NULL,OBJ_BUFFER))return CFX_STATUS_ABI_MISUSE;unregister_object(&b->object);return CFX_STATUS_OK;}

cfx_status_t cfx_error_code(const cfx_error_t*e,cfx_error_code_t*out){if(!out)return CFX_STATUS_INVALID_ARGUMENT;if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;*out=e->code;return CFX_STATUS_OK;}
cfx_status_t cfx_error_message(const cfx_error_t*e,const uint8_t**data,uint64_t*size){if(!data||!size)return CFX_STATUS_INVALID_ARGUMENT;if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;*data=e->message;*size=e->message_size;return CFX_STATUS_OK;}
static cfx_status_t copy_view(cfx_instance_t*i,const uint8_t*data,uint64_t size,uint8_t*dst,uint64_t cap,uint64_t*required){if(!required)return CFX_STATUS_INVALID_ARGUMENT;*required=size;if(cap<size)return CFX_STATUS_BUFFER_TOO_SMALL;if(size&&!dst)return CFX_STATUS_INVALID_ARGUMENT;if(size)memcpy(dst,data,(size_t)size);(void)i;return CFX_STATUS_OK;}
cfx_status_t cfx_error_copy_message(const cfx_error_t*e,uint8_t*dst,uint64_t cap,uint64_t*required){if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;return copy_view(e->object.instance,e->message,e->message_size,dst,cap,required);}
cfx_status_t cfx_error_position(const cfx_error_t*e,uint8_t*present,uint64_t*offset,uint64_t*line,uint64_t*column){if(!present||!offset||!line||!column)return CFX_STATUS_INVALID_ARGUMENT;if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;*present=e->position_present;*offset=e->position_present?e->offset:0;*line=e->position_present?e->line:0;*column=e->position_present?e->column:0;return CFX_STATUS_OK;}
cfx_status_t cfx_error_first_declaration_position(const cfx_error_t*e,uint8_t*present,uint64_t*offset,uint64_t*line,uint64_t*column){if(!present||!offset||!line||!column)return CFX_STATUS_INVALID_ARGUMENT;if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;*present=e->first_present;*offset=e->first_present?e->first_offset:0;*line=e->first_present?e->first_line:0;*column=e->first_present?e->first_column:0;return CFX_STATUS_OK;}
  cfx_status_t cfx_error_release(cfx_error_t*e){if(!e||e->object.magic!=CFX_MAGIC||!e->object.live||e->object.kind!=OBJ_ERROR)return CFX_STATUS_ABI_MISUSE;if(e->object.instance){mem_free(e->object.instance,e->message);e->message=NULL;unregister_object(&e->object);}else{if(e->message){if(e->orphan_deallocate)e->orphan_deallocate(e->orphan_user_data,e->message);else free(e->message);}e->message=NULL;e->object.live=0;if(e->orphan_deallocate)e->orphan_deallocate(e->orphan_user_data,e);else free(e);}return CFX_STATUS_OK;}

typedef struct {uint64_t start,end,value_start,value_end,key_end,equals,assertion_start,assertion_end;int found;} line_match;
static int path_matches(const cfx_path_t*p,uint8_t**parts,uint64_t*sizes,uint64_t count){if(!p||p->count!=count)return 0;for(uint64_t i=0;i<count;i++)if(p->parts[i].size!=sizes[i]||memcmp(p->parts[i].data,parts[i],(size_t)sizes[i]))return 0;return 1;}
static uint64_t edit_value_end(const cfx_document_t*d,uint64_t start,uint64_t end){int quoted=0,escaped=0;for(uint64_t z=start;z<end;z++){uint8_t c=d->source[z];if(quoted){if(escaped)escaped=0;else if(c=='\\')escaped=1;else if(c=='"')quoted=0;continue;}if(c=='"'){quoted=1;continue;}if(z>start&&(d->source[z-1]==' '||d->source[z-1]=='\t')){if(c=='#'||(c=='/'&&z+1<end&&(d->source[z+1]=='/'||d->source[z+1]=='*')))return z;}}return end;}
static int simple_path_bytes(cfx_instance_t*i,const uint8_t*s,uint64_t n,uint8_t***parts,uint64_t**sizes,uint64_t*count){*parts=NULL;*sizes=NULL;*count=0;uint64_t begin=0;for(uint64_t j=0;j<=n;j++)if(j==n||s[j]=='.'){if(j==begin)return 0;uint8_t*part=NULL;if(!copy_bytes(i,s+begin,j-begin,&part))return 0;if(path_add(i,parts,sizes,count,part,j-begin)!=CFX_STATUS_OK){mem_free(i,part);return 0;}begin=j+1;}return 1;}
 static line_match find_assignment(const cfx_document_t*d,const cfx_path_t*path){line_match m={0};uint8_t**section=NULL;uint64_t*ss=NULL,sc=0;uint64_t line=0;while(line<d->source_size){uint64_t ls=line,le=line;while(le<d->source_size&&d->source[le]!='\n'&&d->source[le]!='\r')le++;uint64_t nx=le;if(nx<d->source_size){if(d->source[nx]=='\r'&&nx+1<d->source_size&&d->source[nx+1]=='\n')nx+=2;else nx++;}uint64_t p=ls;while(p<le&&(d->source[p]==' '||d->source[p]=='\t'))p++;if(p<le&&d->source[p]=='['){uint64_t q=p+1;while(q<le&&d->source[q]!=']')q++;if(q<le){free_path_parts(d->object.instance,section,ss,sc);simple_path_bytes(d->object.instance,d->source+p+1,q-p-1,&section,&ss,&sc);}}else if(p<le){uint64_t q=p;while(q<le&&d->source[q]!='='&&d->source[q]!=':'&&d->source[q]!=' '&&d->source[q]!='\t')q++;if(q>p){uint8_t**kp=NULL;uint64_t*ks=NULL,kc=0;
             uint8_t*key=NULL;if(copy_bytes(d->object.instance,d->source+p,q-p,&key)){if(simple_path_bytes(d->object.instance,d->source+p,q-p,&kp,&ks,&kc)){uint64_t total=kc+sc;uint8_t**fp=NULL;uint64_t*fs=NULL,fc=0;for(uint64_t k=0;k<sc;k++){uint8_t*c=NULL;copy_bytes(d->object.instance,section[k],ss[k],&c);path_add(d->object.instance,&fp,&fs,&fc,c,ss[k]);}for(uint64_t k=0;k<kc;k++){uint8_t*c=NULL;copy_bytes(d->object.instance,kp[k],ks[k],&c);path_add(d->object.instance,&fp,&fs,&fc,c,ks[k]);}(void)total;if(path_matches(path,fp,fs,fc)){m.found=1;m.start=ls;m.end=nx;uint64_t eq=q;while(eq<le&&d->source[eq]!='=')eq++;if(eq<le){m.value_start=eq+1;while(m.value_start<le&&(d->source[m.value_start]==' '||d->source[m.value_start]=='\t'))m.value_start++;m.value_end=edit_value_end(d,m.value_start,le);while(m.value_end>m.value_start&&(d->source[m.value_end-1]==' '||d->source[m.value_end-1]=='\t'))m.value_end--;free_path_parts(d->object.instance,fp,fs,fc);free_path_parts(d->object.instance,kp,ks,kc);mem_free(d->object.instance,key);return m;}}free_path_parts(d->object.instance,fp,fs,fc);free_path_parts(d->object.instance,kp,ks,kc);}mem_free(d->object.instance,key);}}
        }line=nx;}
    free_path_parts(d->object.instance,section,ss,sc);return m;}
  static int edit_component(cfx_instance_t*i,const uint8_t*s,uint64_t n,uint8_t***parts,uint64_t**sizes,uint64_t*count,uint64_t*consumed){*parts=NULL;*sizes=NULL;*count=0;uint64_t p=0;for(;;){while(p<n&&(s[p]==' '||s[p]=='\t'))p++;uint64_t start=p;uint8_t*part=NULL;uint64_t size=0;if(p<n&&s[p]=='"'){p++;start=p;uint8_t*buf=NULL;uint64_t len=0,cap=0;while(p<n&&s[p]!='"'){if(s[p]=='\\'&&p+1<n){uint8_t e=s[++p];uint32_t r=0;if(e=='"'||e=='\\')r=e;else if(e=='b')r='\b';else if(e=='f')r='\f';else if(e=='n')r='\n';else if(e=='r')r='\r';else if(e=='t')r='\t';else if(e=='u'||e=='U'){uint64_t digits=e=='u'?4:8;if(p+digits>=n){mem_free(i,buf);return 0;}for(uint64_t j=1;j<=digits;j++){int h=hexval(s[p+j]);if(h<0){mem_free(i,buf);return 0;}r=(r<<4)|(uint32_t)h;}p+=digits;if(r>0x10ffff||(r>=0xd800&&r<=0xdfff)){mem_free(i,buf);return 0;}}else{mem_free(i,buf);return 0;}if(!append_utf8(i,&buf,&len,&cap,r)){mem_free(i,buf);return 0;}p++;continue;}uint64_t used;uint32_t r;if(!utf8_decode(s+p,n-p,&used,&r)){mem_free(i,buf);return 0;}if(!append_utf8(i,&buf,&len,&cap,r)){mem_free(i,buf);return 0;}p+=used;}if(p>=n){mem_free(i,buf);return 0;}p++;part=buf;size=len;}else{if(p>=n||!is_bare_start(s[p]))return 0;p++;while(p<n&&is_bare_char(s[p]))p++;size=p-start;if(!copy_bytes(i,s+start,size,&part))return 0;}if(path_add(i,parts,sizes,count,part,size)!=CFX_STATUS_OK){mem_free(i,part);free_path_parts(i,*parts,*sizes,*count);return 0;}while(p<n&&(s[p]==' '||s[p]=='\t'))p++;if(p<n&&s[p]=='.'){p++;continue;}*consumed=p;return 1;}}
  static line_match find_assignment_precise_legacy(const cfx_document_t*d,const cfx_path_t*path){line_match m={0};uint8_t**section=NULL,**ss_dummy=NULL;uint64_t*section_sizes=NULL,section_count=0;uint64_t line=0;while(line<d->source_size){uint64_t ls=line,le=line;while(le<d->source_size&&d->source[le]!='\n'&&d->source[le]!='\r')le++;uint64_t nx=le;if(nx<d->source_size){if(d->source[nx]=='\r'&&nx+1<d->source_size&&d->source[nx+1]=='\n')nx+=2;else nx++;}uint64_t p=ls;while(p<le&&(d->source[p]==' '||d->source[p]=='\t'))p++;if(p<le&&d->source[p]=='['){uint64_t close=le;while(close>p&&d->source[close-1]!=']')close--;if(close>p){free_path_parts(d->object.instance,section,section_sizes,section_count);section=NULL;section_sizes=NULL;section_count=0;uint64_t consumed=0;if(!edit_component(d->object.instance,d->source+p+1,close-p-2,&section,&section_sizes,&section_count,&consumed))section_count=0;}}
        else if(p<le){uint8_t**key_parts=NULL,**key_dummy=NULL;uint64_t*key_sizes=NULL,key_count=0,consumed=0;if(edit_component(d->object.instance,d->source+p,le-p,&key_parts,&key_sizes,&key_count,&consumed)){uint64_t eq=p+consumed;while(eq<le&&(d->source[eq]==' '||d->source[eq]=='\t'))eq++;if(eq<le&&d->source[eq]==':'){while(eq<le&&d->source[eq]!='=')eq++;}if(eq<le&&d->source[eq]=='='){uint8_t**full=NULL,**full_dummy=NULL;uint64_t*fs=NULL,fc=0;for(uint64_t k=0;k<section_count;k++){uint8_t*c=NULL;copy_bytes(d->object.instance,section[k],section_sizes[k],&c);path_add(d->object.instance,&full,&fs,&fc,c,section_sizes[k]);}for(uint64_t k=0;k<key_count;k++){uint8_t*c=NULL;copy_bytes(d->object.instance,key_parts[k],key_sizes[k],&c);path_add(d->object.instance,&full,&fs,&fc,c,key_sizes[k]);}if(path_matches(path,full,fs,fc)){uint64_t key_end=p+consumed;while(key_end>p&&(d->source[key_end-1]==' '||d->source[key_end-1]=='\t'))key_end--;uint64_t assertion_start=key_end,assertion_end=key_end;uint64_t scan=p;int quoted=0;while(scan<eq){if(d->source[scan]=='"'&& (scan==p||d->source[scan-1]!='\\'))quoted=!quoted;if(!quoted&&d->source[scan]==':'){assertion_start=scan;assertion_end=scan+1;while(assertion_end<eq&&(d->source[assertion_end]==' '||d->source[assertion_end]=='\t'))assertion_end++;while(assertion_end<eq&&is_bare_char(d->source[assertion_end]))assertion_end++;break;}scan++;}m.found=1;m.start=ls;m.end=nx;m.equals=eq;m.key_end=key_end;m.assertion_start=assertion_start;m.assertion_end=assertion_end;m.value_start=eq+1;while(m.value_start<le&&(d->source[m.value_start]==' '||d->source[m.value_start]=='\t'))m.value_start++;m.value_end=le;while(m.value_end>m.value_start&&(d->source[m.value_end-1]==' '||d->source[m.value_end-1]=='\t'))m.value_end--;for(uint64_t z=m.value_start;z<le;z++){if((d->source[z]=='#'||d->source[z]=='/')&&z>m.value_start&&(d->source[z-1]==' '||d->source[z-1]=='\t')){m.value_end=z;while(m.value_end>m.value_start&&(d->source[m.value_end-1]==' '||d->source[m.value_end-1]=='\t'))m.value_end--;break;}}free_path_parts(d->object.instance,full,fs,fc);free_path_parts(d->object.instance,key_parts,key_sizes,key_count);free_path_parts(d->object.instance,section,section_sizes,section_count);return m;}free_path_parts(d->object.instance,full,fs,fc);(void)full_dummy;}free_path_parts(d->object.instance,key_parts,key_sizes,key_count);(void)key_dummy;}}
        line=nx;}
    free_path_parts(d->object.instance,section,section_sizes,section_count);(void)ss_dummy;return m;}
  static cfx_entry *entry_for_public_path(cfx_document_t*d,const cfx_path_t*p){if(!d||!p||!p->count)return NULL;cfx_node*current=d->root;for(uint64_t i=0;i+1<p->count;i++){if(!current)return NULL;if(current->kind==CFX_VALUE_KIND_TABLE)current=table_lookup_node(current,p->parts[i].data,p->parts[i].size);else if(current->kind==CFX_VALUE_KIND_ARRAY){uint64_t index=0;if(!parse_array_index(p->parts[i].data,p->parts[i].size,&index)||index>=current->array.count)return NULL;current=current->array.items[index];}else return NULL;}return current&&current->kind==CFX_VALUE_KIND_TABLE?table_find_entry(current,p->parts[p->count-1].data,p->parts[p->count-1].size):NULL;}
  static uint64_t source_line_start(const cfx_document_t*d,uint64_t offset){if(offset>d->source_size)offset=d->source_size;while(offset>0&&d->source[offset-1]!='\n'&&d->source[offset-1]!='\r')offset--;return offset;}
  static uint64_t source_line_end(const cfx_document_t*d,uint64_t offset){uint64_t end=offset;while(end<d->source_size&&d->source[end]!='\n'&&d->source[end]!='\r')end++;if(end<d->source_size){if(d->source[end]=='\r'&&end+1<d->source_size&&d->source[end+1]=='\n')end+=2;else end++;}return end;}
  static uint64_t max_node_source_offset(const cfx_node*n){if(!n)return 0;uint64_t result=n->source_offset;for(uint64_t i=0;i<n->entry_count;i++){uint64_t child=max_node_source_offset(n->entries[i].value);if(child>result)result=child;}for(uint64_t i=0;i<n->array.count;i++){uint64_t child=max_node_source_offset(n->array.items[i]);if(child>result)result=child;}return result;}
  static uint64_t array_entry_boundary(const cfx_document_t*d,const cfx_node*entry){uint64_t cursor=source_line_end(d,max_node_source_offset(entry));while(cursor<d->source_size){uint64_t first=cursor;while(first<d->source_size&&(d->source[first]==' '||d->source[first]=='\t'))first++;if(first<d->source_size&&d->source[first]=='[')return cursor;cursor=source_line_end(d,cursor);}return d->source_size;}
  static int source_line_is_separator(const cfx_document_t*d,uint64_t offset){uint64_t first=source_line_start(d,offset),end=first;while(end<d->source_size&&d->source[end]!='\n'&&d->source[end]!='\r')end++;while(first<end&&(d->source[first]==' '||d->source[first]=='\t'))first++;return end-first>=3&&!memcmp(d->source+first,"---",3)&&(first+3==end||!is_bare_char(d->source[first+3]));}
  static int builder_table_entry_text(cfx_instance_t*i,const cfx_node*table,uint8_t**data,uint64_t*size){outbuf o={i,NULL,0,0,UINT64_MAX,0};cfx_entry**entries=NULL;uint64_t count=0;if(!table||table->kind!=CFX_VALUE_KIND_TABLE||!sorted_entries(table,&entries,&count))return 0;for(uint64_t j=0;j<count;j++){if(!canonical_key(&o,entries[j]->key,entries[j]->key_size)||!out_str(&o," = ")||!node_to_text(&o,entries[j]->value,CFX_MODE_CFX,0)||!out_ch(&o,'\n')){mem_free(i,entries);mem_free(i,o.data);return 0;}}mem_free(i,entries);*data=o.data;*size=o.size;return 1;}
  static cfx_status_t find_assignment_status(cfx_document_t*d,const cfx_path_t*path,line_match*m){cfx_entry*entry=entry_for_public_path(d,path);if(!entry)return CFX_STATUS_INVALID_ARGUMENT;uint64_t ls=source_line_start(d,entry->source_offset),le=ls;while(le<d->source_size&&d->source[le]!='\n'&&d->source[le]!='\r')le++;uint64_t first=ls;while(first<le&&(d->source[first]==' '||d->source[first]=='\t'))first++;uint8_t**parts=NULL,**dummy=NULL;uint64_t*sizes=NULL,count=0,consumed=0;if(first>=le||!edit_component(d->object.instance,d->source+first,le-first,&parts,&sizes,&count,&consumed)){free_path_parts(d->object.instance,parts,sizes,count);return CFX_STATUS_INVALID_ARGUMENT;}uint64_t eq=first+consumed;while(eq<le&&(d->source[eq]==' '||d->source[eq]=='\t'))eq++;if(eq<le&&d->source[eq]==':'){while(eq<le&&d->source[eq]!='=')eq++;}if(eq>=le||d->source[eq]!='='){free_path_parts(d->object.instance,parts,sizes,count);(void)dummy;return CFX_STATUS_INVALID_ARGUMENT;}uint64_t key_end=first+consumed;while(key_end>first&&(d->source[key_end-1]==' '||d->source[key_end-1]=='\t'))key_end--;uint64_t assertion_start=key_end,assertion_end=key_end,scan=first;int quoted=0;while(scan<eq){if(d->source[scan]=='"'&&(scan==first||d->source[scan-1]!='\\'))quoted=!quoted;if(!quoted&&d->source[scan]==':'){assertion_start=scan;assertion_end=scan+1;while(assertion_end<eq&&(d->source[assertion_end]==' '||d->source[assertion_end]=='\t'))assertion_end++;while(assertion_end<eq&&is_bare_char(d->source[assertion_end]))assertion_end++;break;}scan++;}m->found=1;m->start=ls;m->end=source_line_end(d,ls);m->equals=eq;m->key_end=key_end;m->assertion_start=assertion_start;m->assertion_end=assertion_end;m->value_start=eq+1;while(m->value_start<le&&(d->source[m->value_start]==' '||d->source[m->value_start]=='\t'))m->value_start++;m->value_end=le;while(m->value_end>m->value_start&&(d->source[m->value_end-1]==' '||d->source[m->value_end-1]=='\t'))m->value_end--;for(uint64_t z=m->value_start;z<le;z++)if((d->source[z]=='#'||d->source[z]=='/')&&z>m->value_start&&(d->source[z-1]==' '||d->source[z-1]=='\t')){m->value_end=z;while(m->value_end>m->value_start&&(d->source[m->value_end-1]==' '||d->source[m->value_end-1]=='\t'))m->value_end--;break;}free_path_parts(d->object.instance,parts,sizes,count);(void)dummy;return CFX_STATUS_OK;}
  static line_match find_assignment_precise(const cfx_document_t*d,const cfx_path_t*path){line_match m={0};if(!d||!path)return m;if(find_assignment_status((cfx_document_t*)d,path,&m)!=CFX_STATUS_OK)m.found=0;return m;}
static const cfx_node *assignment_scope(const cfx_document_t *document, const cfx_path_t *path,
                                       uint64_t *prefix) {
    cfx_node *node = document->root;
    const cfx_node *scope = node;
    *prefix = 0;
    for (uint64_t i = 0; node && i + 1 < path->count; i++) {
        node = lookup_path_component(node, &path->parts[i]);
        if (node && node->kind == CFX_VALUE_KIND_TABLE && node->insert_offset) {
            scope = node;
            *prefix = i + 1;
        }
    }
    return scope;
}

static const char *source_newline(const cfx_document_t *document) {
    if (!document->source_size) return "\n";
    const uint8_t *first = memchr(document->source, '\n', (size_t)document->source_size);
    return first && first > document->source && first[-1] == '\r' ? "\r\n" : "\n";
}

 static int make_replacement(cfx_instance_t*i,const uint8_t*src,uint64_t n,uint64_t a,uint64_t b,const uint8_t*rep,uint64_t rn,uint8_t**out,uint64_t*outn){if(a>b||b>n)return 0;uint64_t size;if(!add_u64(n-(b-a),rn,&size)||size==UINT64_MAX)return 0;uint8_t*dst=(uint8_t*)mem_alloc(i,size+1);if(!dst)return 0;if(a)memcpy(dst,src,(size_t)a);if(rn)memcpy(dst+a,rep,(size_t)rn);if(b<n)memcpy(dst+a+rn,src+b,(size_t)(n-b));dst[size]=0;*out=dst;*outn=size;return 1;}
 static cfx_status_t parse_candidate(cfx_document_t*d,const uint8_t*data,uint64_t size,cfx_node**root){uint64_t bad;if(size>d->limits.input_bytes)return CFX_STATUS_RESOURCE_LIMIT;if(!validate_utf8(data,size,&bad))return CFX_STATUS_PARSE_ERROR;cfx_node*n=new_node(d->object.instance,CFX_VALUE_KIND_TABLE);if(!n)return CFX_STATUS_OUT_OF_MEMORY;cfx_error_t*discard=NULL;parser p={d->object.instance,d,data,size,0,d->limits,0,0,0,0,0,&discard};cfx_node*old=d->root;d->root=n;cfx_status_t st=d->mode==CFX_MODE_CFX?parse_cfx_document(&p):parse_line_document(&p,d->mode==CFX_MODE_INI);d->root=old;if(discard)cfx_error_release(discard);if(st!=CFX_STATUS_OK){destroy_node(d->object.instance,n);return st;}*root=n;return CFX_STATUS_OK;}

static cfx_status_t commit_checked_source(cfx_document_t *document, uint8_t *source, uint64_t size,
                                          const cfx_path_t *inserted, cfx_error_t **error) {
    cfx_instance_t *instance = document->object.instance;
    cfx_node *root = NULL;
    cfx_status_t status = parse_candidate(document, source, size, &root);
    if (status != CFX_STATUS_OK) {
        mem_free(instance, source);
        return fail(instance, status, "edited source is invalid", 0, 1, 1, error);
    }
    if (inserted && !lookup_path_node(root, inserted)) {
        destroy_node(instance, root);
        mem_free(instance, source);
        return fail(instance, CFX_STATUS_INVALID_ARGUMENT, "assignment was not inserted at its path",
                    0, 1, 1, error);
    }
    if (size == document->source_size &&
        (!size || !memcmp(source, document->source, (size_t)size))) {
        destroy_node(instance, root);
        mem_free(instance, source);
        return CFX_STATUS_OK;
    }
    for (uint64_t i = 0; i < document->value_count; i++) {
        if (document->values[i]) unregister_object(&document->values[i]->object);
    }
    document->value_count = 0;
    destroy_node(instance, document->root);
    mem_free(instance, document->source);
    document->root = root;
    document->source = source;
    document->source_size = size;
    document->generation++;
    document->revision++;
    for (cfx_object *object = instance->objects; object; object = object->next) {
        if (object->kind == OBJ_ITERATOR) {
            cfx_iterator_t *iterator = (cfx_iterator_t *)object;
            if (iterator->document == document) iterator->generation = 0;
        }
    }
    return CFX_STATUS_OK;
}

static cfx_status_t commit_source(cfx_document_t *document, uint8_t *source, uint64_t size,
                                  cfx_error_t **error) {
    return commit_checked_source(document, source, size, NULL, error);
}

static cfx_status_t edit_ready(cfx_document_t*d,const cfx_path_t*p,uint64_t revision,cfx_error_t**err){if(err)*err=NULL;if(check_doc_layer(d,CFX_DOCUMENT_LAYER_LOSSLESS)!=CFX_STATUS_OK)return CFX_STATUS_ABI_MISUSE;if(!p||require_same(d->object.instance,&p->object)!=CFX_STATUS_OK)return fail(d->object.instance,CFX_STATUS_ABI_MISUSE,"path belongs to another instance",0,1,1,err);if(revision!=d->revision)return fail(d->object.instance,CFX_STATUS_STALE_REVISION,"stale document revision",0,1,1,err);return CFX_STATUS_OK;}
static int builder_text(cfx_instance_t*i,const cfx_node*n,cfx_mode_t mode,uint8_t**data,uint64_t*size){outbuf o={i,NULL,0,0,UINT64_MAX,0};if(!node_to_text(&o,n,mode,0)||o.failed){mem_free(i,o.data);return 0;}*data=o.data;*size=o.size;return 1;}
static cfx_node* lookup_path_from_handle(cfx_document_t*d,const cfx_path_t*p){return lookup_path_node(d->root,p);}
 static cfx_status_t edit_replace_range(cfx_document_t*d,line_match m,const uint8_t*rep,uint64_t rn,cfx_error_t**err){uint8_t*source=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,m.value_start,m.value_end,rep,rn,&source,&size))return CFX_STATUS_OUT_OF_MEMORY;return commit_source(d,source,size,err);}
 static int cfx_array_end(const uint8_t*s,uint64_t n,uint64_t start,uint64_t*end){if(start>=n||s[start]!='[')return 0;uint64_t depth=0;int quoted=0,escaped=0;for(uint64_t i=start;i<n;i++){uint8_t c=s[i];if(quoted){if(escaped)escaped=0;else if(c=='\\')escaped=1;else if(c=='"')quoted=0;continue;}if(c=='"'){quoted=1;continue;}if(c=='/'&&i+1<n&&(s[i+1]=='/'||s[i+1]=='*'))return 0;if(c=='['||c=='{')depth++;else if(c==']'){if(depth==1){*end=i;return 1;}if(!depth)return 0;depth--;}else if(c=='}'){if(!depth)return 0;depth--;} }return 0;}
 static int cfx_array_element(const uint8_t*s,uint64_t start,uint64_t end,uint64_t index,uint64_t*a,uint64_t*b){uint64_t begin=start+1,current=0,depth=0;int quoted=0,escaped=0;for(uint64_t i=start+1;i<=end;i++){uint8_t c=i<end?s[i]:']';if(quoted){if(escaped)escaped=0;else if(c=='\\')escaped=1;else if(c=='"')quoted=0;continue;}if(c=='"'){quoted=1;continue;}if(c=='['||c=='{')depth++;else if((c==']'||c=='}')&&depth)depth--;if((c==','||c==']')&&!depth){uint64_t x=begin,y=i;while(x<y&&(s[x]==' '||s[x]=='\t'||s[x]=='\n'||s[x]=='\r'))x++;while(y>x&&(s[y-1]==' '||s[y-1]=='\t'||s[y-1]=='\n'||s[y-1]=='\r'))y--;if(x<y){if(current==index){*a=x;*b=y;return 1;}current++;}begin=i+1;}}return 0;}
 cfx_status_t cfx_syntax_document_replace_scalar(cfx_syntax_document_t *handle,const cfx_path_t*p,const cfx_value_builder_t*b,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(!b||!builder_value(b)||b->object.instance!=d->object.instance)return CFX_STATUS_ABI_MISUSE;cfx_node*n=builder_value(b);if(n->kind==CFX_VALUE_KIND_ARRAY||n->kind==CFX_VALUE_KIND_TABLE)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*target=lookup_path_from_handle(d,p);if(!target||target->kind==CFX_VALUE_KIND_ARRAY||target->kind==CFX_VALUE_KIND_TABLE)return CFX_STATUS_INVALID_ARGUMENT;line_match m=find_assignment_precise(d,p);if(!m.found)return fail(d->object.instance,CFX_STATUS_INVALID_ARGUMENT,"assignment not found",0,1,1,err);uint8_t*rep=NULL;uint64_t rn=0;if(!builder_text(d->object.instance,n,d->mode,&rep,&rn))return CFX_STATUS_UNSUPPORTED_REPRESENTATION;cfx_status_t st=edit_replace_range(d,m,rep,rn,err);mem_free(d->object.instance,rep);return st;}
 cfx_status_t cfx_syntax_document_remove_assignment(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;line_match m=find_assignment_precise(d,p);if(!m.found)return fail(d->object.instance,CFX_STATUS_INVALID_ARGUMENT,"assignment not found",0,1,1,err);uint8_t*src=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,m.start,m.end,NULL,0,&src,&size))return CFX_STATUS_OUT_OF_MEMORY;return commit_source(d,src,size,err);}
cfx_status_t cfx_syntax_document_insert_assignment(cfx_syntax_document_t *handle, const cfx_path_t *path,
                                            const cfx_value_builder_t *builder, uint64_t revision,
                                            cfx_error_t **error){
    cfx_document_t *document = (cfx_document_t *)handle;
    cfx_status_t status = edit_ready(document, path, revision, error);
    if (status != CFX_STATUS_OK) return status;

    cfx_instance_t *instance = document->object.instance;
    cfx_node *value = builder_value(builder);
    if (!value || builder->object.instance != instance) return CFX_STATUS_ABI_MISUSE;

    int cfx = document->mode == CFX_MODE_CFX;
    if (!path->count || (!cfx && path->count > 2)) return CFX_STATUS_INVALID_ARGUMENT;
    if (lookup_path_node(document->root, path))
        return fail(instance, CFX_STATUS_INVALID_ARGUMENT, "assignment already exists", 0, 1, 1, error);

    uint64_t prefix;
    const cfx_node *scope = assignment_scope(document, path, &prefix);
    if (!cfx && path->count == 2 && prefix == 0)
        return fail(instance, CFX_STATUS_INVALID_ARGUMENT, "section was not found", 0, 1, 1, error);
    if (!cfx && value->kind != CFX_VALUE_KIND_STRING) return CFX_STATUS_UNSUPPORTED_REPRESENTATION;

    uint8_t *text = NULL;
    uint64_t text_size = 0;
    if (!builder_text(instance, value, document->mode, &text, &text_size))
        return CFX_STATUS_UNSUPPORTED_REPRESENTATION;

    outbuf line = {instance, NULL, 0, 0, UINT64_MAX, 0};
    const char *newline = source_newline(document);
    uint64_t at = scope->insert_offset;
    int follows_bom = at == 3 && !memcmp(document->source, "\xef\xbb\xbf", 3);
    status = CFX_STATUS_OUT_OF_MEMORY;
    if (at && !follows_bom && document->source[at - 1] != '\n' && !out_str(&line, newline))
        goto done;
    if (scope->indent_size &&
        !out_append(&line, document->source + scope->indent_offset, scope->indent_size))
        goto done;
    for (uint64_t i = prefix; i < path->count; i++) {
        const cfx_path_part *part = &path->parts[i];
        if (i != prefix && !out_ch(&line, '.')) goto done;
        if (cfx ? !canonical_key(&line, part->data, part->size)
                : !out_append(&line, part->data, part->size))
            goto done;
    }
    if (!out_str(&line, " = ") || !out_append(&line, text, text_size) || !out_str(&line, newline))
        goto done;

    uint8_t *source = NULL;
    uint64_t size;
    if (make_replacement(instance, document->source, document->source_size, at, at,
                         line.data, line.size, &source, &size))
        status = commit_checked_source(document, source, size, path, error);

done:
    mem_free(instance, line.data);
    mem_free(instance, text);
    return status;
}

static int make_path_header(outbuf*o,const cfx_path_t*p,int brackets,int cfx){if(brackets&&!out_ch(o,'['))return 0;for(uint64_t i=0;i<p->count;i++){if(i&&!out_ch(o,'.'))return 0;if(!(cfx?cfx_bare_key(p->parts[i].data,p->parts[i].size):bare_key(p->parts[i].data,p->parts[i].size))){if(!out_quoted(o,p->parts[i].data,p->parts[i].size,0,0))return 0;}else if(!out_append(o,p->parts[i].data,p->parts[i].size))return 0;}return !brackets||out_ch(o,']');}
  cfx_status_t cfx_syntax_document_create_section(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(!p->count||lookup_path_from_handle(d,p))return CFX_STATUS_INVALID_ARGUMENT;if(d->mode!=CFX_MODE_CFX&&p->count!=1)return CFX_STATUS_INVALID_ARGUMENT;outbuf h={d->object.instance,NULL,0,0,UINT64_MAX,0};if(d->source_size&&d->source_size!=3&&d->source[d->source_size-1]!='\n'&&d->source[d->source_size-1]!='\r')out_ch(&h,'\n');if(!make_path_header(&h,p,1,d->mode==CFX_MODE_CFX)||!out_ch(&h,'\n')){mem_free(d->object.instance,h.data);return CFX_STATUS_OUT_OF_MEMORY;}uint8_t*src=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,d->source_size,d->source_size,h.data,h.size,&src,&size)){mem_free(d->object.instance,h.data);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(d->object.instance,h.data);return commit_source(d,src,size,err);}
static int find_section_range(const cfx_document_t*d,const cfx_path_t*p,uint64_t*start,uint64_t*end){uint64_t pos=0;while(pos<d->source_size){uint64_t ls=pos,le=pos;while(le<d->source_size&&d->source[le]!='\n'&&d->source[le]!='\r')le++;uint64_t first=ls;while(first<le&&(d->source[first]==' '||d->source[first]=='\t'))first++;if(first<le&&d->source[first]=='['){uint64_t close=first+1;while(close<le&&d->source[close]!=']')close++;if(close<le){uint8_t**parts=NULL;uint64_t*sizes=NULL,count=0;if(simple_path_bytes(d->object.instance,d->source+first+1,close-first-1,&parts,&sizes,&count)){if(path_matches(p,parts,sizes,count)){*start=ls;uint64_t q=le;if(q<d->source_size){if(d->source[q]=='\r'&&q+1<d->source_size&&d->source[q+1]=='\n')q+=2;else q++;}while(q<d->source_size){uint64_t nl=q,nend=q;while(nend<d->source_size&&d->source[nend]!='\n'&&d->source[nend]!='\r')nend++;uint64_t nf=nl;while(nf<nend&&(d->source[nf]==' '||d->source[nf]=='\t'))nf++;if(nf<nend&&d->source[nf]=='[')break;if(nend<d->source_size){if(d->source[nend]=='\r'&&nend+1<d->source_size&&d->source[nend+1]=='\n')nend+=2;else nend++;}q=nend;}*end=q;free_path_parts(d->object.instance,parts,sizes,count);return 1;}free_path_parts(d->object.instance,parts,sizes,count);}}}pos=le;if(pos<d->source_size){if(d->source[pos]=='\r'&&pos+1<d->source_size&&d->source[pos+1]=='\n')pos+=2;else pos++;}}return 0;}
 cfx_status_t cfx_syntax_document_remove_section(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;uint64_t a,b;if(!find_section_range(d,p,&a,&b))return fail(d->object.instance,CFX_STATUS_INVALID_ARGUMENT,"table not found",0,1,1,err);if(b<d->source_size&&b>a&&d->source[b-1]=='\n'){if(b>=2&&d->source[b-2]=='\r')b-=2;else b-=1;}uint8_t*src=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,a,b,NULL,0,&src,&size))return CFX_STATUS_OUT_OF_MEMORY;return commit_source(d,src,size,err);}
  cfx_status_t cfx_syntax_document_append_array_element(cfx_syntax_document_t *handle,const cfx_path_t*p,const cfx_value_builder_t*b,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(d->mode!=CFX_MODE_CFX||!b||!builder_value(b)||b->object.instance!=d->object.instance)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*array=lookup_path_from_handle(d,p);if(!array||array->kind!=CFX_VALUE_KIND_ARRAY)return CFX_STATUS_INVALID_ARGUMENT;line_match m=find_assignment_precise(d,p);if(!m.found)return CFX_STATUS_INVALID_ARGUMENT;uint64_t close=0;if(!cfx_array_end(d->source,d->source_size,m.value_start,&close))return CFX_STATUS_UNSUPPORTED_REPRESENTATION;uint8_t*element=NULL;uint64_t element_size=0;if(!builder_text(d->object.instance,b->node,CFX_MODE_CFX,&element,&element_size))return CFX_STATUS_UNSUPPORTED_REPRESENTATION;uint64_t at=close;while(at>m.value_start+1&&(d->source[at-1]==' '||d->source[at-1]=='\t'||d->source[at-1]=='\n'||d->source[at-1]=='\r'))at--;uint64_t add_size=element_size+2;uint8_t*addition=(uint8_t*)mem_alloc(d->object.instance,add_size);if(!addition){mem_free(d->object.instance,element);return CFX_STATUS_OUT_OF_MEMORY;}uint64_t n=0;if(at==m.value_start+1){memcpy(addition,element,(size_t)element_size);n=element_size;}else if(d->source[at-1]==','){addition[0]=' ';memcpy(addition+1,element,(size_t)element_size);addition[element_size+1]=',';n=element_size+2;}else{addition[0]=',';addition[1]=' ';memcpy(addition+2,element,(size_t)element_size);n=element_size+2;}uint8_t*src=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,at,at,addition,n,&src,&size)){mem_free(d->object.instance,addition);mem_free(d->object.instance,element);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(d->object.instance,addition);mem_free(d->object.instance,element);return commit_source(d,src,size,err);}
  cfx_status_t cfx_syntax_document_remove_array_element(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t index,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(d->mode!=CFX_MODE_CFX)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*array=lookup_path_from_handle(d,p);if(!array||array->kind!=CFX_VALUE_KIND_ARRAY||index>=array->array.count)return CFX_STATUS_INVALID_ARGUMENT;line_match m=find_assignment_precise(d,p);if(!m.found)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*copy=clone_node(d->object.instance,array);if(!copy)return CFX_STATUS_OUT_OF_MEMORY;destroy_node(d->object.instance,copy->array.items[index]);for(uint64_t i=index+1;i<copy->array.count;i++)copy->array.items[i-1]=copy->array.items[i];copy->array.count--;uint8_t*rep=NULL;uint64_t rn=0;if(!builder_text(d->object.instance,copy,CFX_MODE_CFX,&rep,&rn)){destroy_node(d->object.instance,copy);return CFX_STATUS_OUT_OF_MEMORY;}destroy_node(d->object.instance,copy);cfx_status_t st=edit_replace_range(d,m,rep,rn,err);mem_free(d->object.instance,rep);return st;}
  cfx_status_t cfx_syntax_document_append_array_table_entry(cfx_syntax_document_t *handle,const cfx_path_t*p,const cfx_value_builder_t*b,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(d->mode!=CFX_MODE_CFX||!b||!builder_value(b)||b->object.instance!=d->object.instance)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*array=lookup_path_from_handle(d,p);if(!array||array->kind!=CFX_VALUE_KIND_ARRAY||!array->open_array||!array->array.count||builder_value(b)->kind!=CFX_VALUE_KIND_TABLE)return CFX_STATUS_INVALID_ARGUMENT;uint8_t*entry_text=NULL;uint64_t entry_size=0;if(!builder_table_entry_text(d->object.instance,builder_value(b)->kind==CFX_VALUE_KIND_TABLE?builder_value(b):NULL,&entry_text,&entry_size))return CFX_STATUS_OUT_OF_MEMORY;uint64_t at=array_entry_boundary(d,array->array.items[array->array.count-1]);outbuf addition={d->object.instance,NULL,0,0,UINT64_MAX,0};if(at>0&&at<=d->source_size&&d->source[at-1]!='\n'&&d->source[at-1]!='\r'&&!out_ch(&addition,'\n')){mem_free(d->object.instance,entry_text);mem_free(d->object.instance,addition.data);return CFX_STATUS_OUT_OF_MEMORY;}if(!out_str(&addition,"---\n")||!out_append(&addition,entry_text,entry_size)){mem_free(d->object.instance,entry_text);mem_free(d->object.instance,addition.data);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(d->object.instance,entry_text);uint8_t*source=NULL;uint64_t source_size=0;if(!make_replacement(d->object.instance,d->source,d->source_size,at,at,addition.data,addition.size,&source,&source_size)){mem_free(d->object.instance,addition.data);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(d->object.instance,addition.data);return commit_source(d,source,source_size,err);}
  cfx_status_t cfx_syntax_document_remove_array_table_entry(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t index,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(d->mode!=CFX_MODE_CFX)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*array=lookup_path_from_handle(d,p);if(!array||array->kind!=CFX_VALUE_KIND_ARRAY||!array->open_array||index>=array->array.count)return CFX_STATUS_INVALID_ARGUMENT;cfx_node*entry=array->array.items[index];uint64_t start=source_line_start(d,entry->source_offset),end=0;if(index==0&&array->array.count>1&&source_line_is_separator(d,array->array.items[1]->source_offset)){start=source_line_end(d,entry->source_offset);end=source_line_end(d,array->array.items[1]->source_offset);}else if(index+1<array->array.count)end=source_line_start(d,array->array.items[index+1]->source_offset);else end=array_entry_boundary(d,entry);if(end<start)return CFX_STATUS_INVALID_ARGUMENT;uint8_t*source=NULL;uint64_t source_size=0;if(!make_replacement(d->object.instance,d->source,d->source_size,start,end,NULL,0,&source,&source_size))return CFX_STATUS_OUT_OF_MEMORY;return commit_source(d,source,source_size,err);}
 cfx_status_t cfx_syntax_document_set_assertion(cfx_syntax_document_t *handle,const cfx_path_t*p,const uint8_t*name,uint64_t ns,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;if(d->mode!=CFX_MODE_CFX||!view_ok(name,ns))return CFX_STATUS_INVALID_ARGUMENT;line_match m=find_assignment_precise(d,p);if(!m.found)return CFX_STATUS_INVALID_ARGUMENT;outbuf r={d->object.instance,NULL,0,0,UINT64_MAX,0};if(!out_str(&r,": ")||!out_append(&r,name,ns)){mem_free(d->object.instance,r.data);return CFX_STATUS_OUT_OF_MEMORY;}uint8_t*src=NULL;uint64_t size;uint64_t a=m.assertion_start,b=m.assertion_end;if(a==b){a=m.key_end;b=m.key_end;}if(!make_replacement(d->object.instance,d->source,d->source_size,a,b,r.data,r.size,&src,&size)){mem_free(d->object.instance,r.data);return CFX_STATUS_OUT_OF_MEMORY;}mem_free(d->object.instance,r.data);return commit_source(d,src,size,err);}
 cfx_status_t cfx_syntax_document_remove_assertion(cfx_syntax_document_t *handle,const cfx_path_t*p,uint64_t rev,cfx_error_t**err){
    cfx_document_t *d = (cfx_document_t *)handle;
    cfx_status_t ready=edit_ready(d,p,rev,err);if(ready!=CFX_STATUS_OK)return ready;line_match m=find_assignment_precise(d,p);if(!m.found)return CFX_STATUS_INVALID_ARGUMENT;if(m.assertion_start==m.assertion_end)return CFX_STATUS_OK;uint8_t*src=NULL;uint64_t size;if(!make_replacement(d->object.instance,d->source,d->source_size,m.assertion_start,m.assertion_end,NULL,0,&src,&size))return CFX_STATUS_OUT_OF_MEMORY;return commit_source(d,src,size,err);}
