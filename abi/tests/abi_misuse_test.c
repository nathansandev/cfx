#include <assert.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>

#include <cfx.h>

static void *test_allocate(void *user_data, uint64_t size) {
    (void)user_data;
    return malloc((size_t)size);
}

static void test_deallocate(void *user_data, void *pointer) {
    (void)user_data;
    free(pointer);
}

/*
 * This executable is intentionally provider-facing: Plan 100 supplies the
 * implementation and build target.  It records the required negative ABI
 * behavior without depending on parser-private types or test hooks.
 */
int main(void) {
    cfx_instance_t *first = NULL;
    cfx_instance_t *second = NULL;
    cfx_parse_options_t *options = NULL;
    cfx_document_t *document = NULL;
    cfx_document_t *lossless_document = NULL;
    cfx_document_t *mode_document = NULL;
    cfx_path_t *first_path = NULL;
    cfx_path_t *second_path = NULL;
    cfx_value_t *root = NULL;
    cfx_value_t *value = NULL;
    cfx_value_builder_t *builder = NULL;
    cfx_iterator_t *iterator = NULL;
    cfx_error_t *error = NULL;
    const uint8_t *borrowed = NULL;
    uint64_t borrowed_size = 0;
    const uint8_t *iterator_key = NULL;
    uint64_t iterator_key_size = 0;
    cfx_value_t *iterator_value = NULL;
    cfx_value_kind_t stale_kind = CFX_VALUE_KIND_NULL;
    const uint8_t key[] = "key";
    const uint64_t key_size = sizeof(key) - 1;
    const uint8_t source[] = "key = value\n";
    const uint8_t lossless_source[] = "[section]\nkey = value\n";
    const uint8_t *components[] = {key};
    const uint64_t component_sizes[] = {sizeof(key) - 1};
    uint64_t revision = 0;

    /* An unsupported requested ABI version is explicit and non-negotiable. */
    cfx_instance_t *unsupported = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION + UINT32_C(1),
                               NULL,
                               NULL,
                               NULL,
                               &unsupported,
                               &error) == CFX_STATUS_UNSUPPORTED_ABI_VERSION);
    assert(unsupported == NULL);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;

    assert(cfx_instance_create(CFX_ABI_VERSION + UINT32_C(1), test_allocate, NULL, NULL,
                               &unsupported, &error) == CFX_STATUS_INVALID_ARGUMENT);
    assert(unsupported == NULL && error == NULL);
    assert(cfx_instance_create(CFX_ABI_VERSION + UINT32_C(1), test_allocate, test_deallocate,
                               NULL, &unsupported, &error) == CFX_STATUS_UNSUPPORTED_ABI_VERSION);
    assert(unsupported == NULL && error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;

    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &first, &error) ==
           CFX_STATUS_OK);
    assert(error == NULL);
    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &second, &error) ==
           CFX_STATUS_OK);
    assert(error == NULL);

    /* AUTO is not content sniffing, and all concrete modes have entry points. */
    assert(cfx_parse_bytes(first,
                           CFX_MODE_AUTO,
                           NULL,
                           0,
                           NULL,
                           &mode_document,
                           &error) == CFX_STATUS_INVALID_MODE);
    assert(mode_document == NULL);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;
    assert(cfx_parse_bytes(first,
                           CFX_MODE_CONF,
                           NULL,
                           0,
                           NULL,
                           &mode_document,
                           &error) == CFX_STATUS_OK);
    assert(cfx_document_release(mode_document) == CFX_STATUS_OK);
    mode_document = NULL;
    assert(cfx_parse_bytes(first,
                           CFX_MODE_CFX,
                           NULL,
                           0,
                           NULL,
                           &mode_document,
                           &error) == CFX_STATUS_OK);
    assert(cfx_document_release(mode_document) == CFX_STATUS_OK);
    mode_document = NULL;

    /* Limits are explicit and checked before the parser grows its document. */
    assert(cfx_parse_options_create(first, &options, &error) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_limit(options, CFX_LIMIT_INPUT_BYTES, 1, &error) ==
           CFX_STATUS_OK);
    assert(cfx_parse_bytes(first,
                           CFX_MODE_INI,
                           source,
                           sizeof(source) - 1,
                           options,
                           &mode_document,
                           &error) == CFX_STATUS_RESOURCE_LIMIT);
    assert(mode_document == NULL);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
    options = NULL;

    assert(cfx_parse_options_create(first, &options, &error) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_layer(options, CFX_DOCUMENT_LAYER_SEMANTIC, &error) ==
           CFX_STATUS_OK);
    assert(cfx_parse_bytes(first,
                           CFX_MODE_INI,
                           source,
                           sizeof(source) - 1,
                           options,
                           &document,
                           &error) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
    options = NULL;

    assert(cfx_path_create(first,
                           components,
                           component_sizes,
                           1,
                           &first_path,
                           &error) == CFX_STATUS_OK);
    assert(cfx_path_create(second,
                           components,
                           component_sizes,
                           1,
                           &second_path,
                           &error) == CFX_STATUS_OK);
    assert(cfx_document_lookup(document, second_path, &value, &error) ==
           CFX_STATUS_ABI_MISUSE);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;

    assert(cfx_document_root(document, &root) == CFX_STATUS_OK);
    assert(cfx_value_table_lookup(root, key, key_size, &value, &error) == CFX_STATUS_OK);
    assert(cfx_value_get_string(value, &borrowed, &borrowed_size) == CFX_STATUS_OK);
    assert(borrowed != NULL && borrowed_size == 5);

    /* Semantic documents expose reads but reject source-preserving edits. */
    assert(cfx_value_builder_create(first, CFX_VALUE_KIND_STRING, &builder, &error) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(builder, key, key_size, &error) == CFX_STATUS_OK);
    assert(cfx_document_replace_scalar(document,
                                       first_path,
                                       builder,
                                       CFX_REVISION_INITIAL,
                                       &error) == CFX_STATUS_UNSUPPORTED_REPRESENTATION);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;
    assert(cfx_value_builder_release(builder) == CFX_STATUS_OK);
    builder = NULL;

    /* The value and its borrowed bytes both expire with their document. */
    assert(cfx_document_release(document) == CFX_STATUS_OK);
    document = NULL;
    assert(cfx_value_kind(value, &stale_kind) == CFX_STATUS_ABI_MISUSE);
    (void)borrowed;
    (void)borrowed_size;

    /* A live child prevents instance destruction. */
    assert(cfx_instance_release(first) == CFX_STATUS_ABI_MISUSE);

    assert(cfx_parse_options_create(first, &options, &error) == CFX_STATUS_OK);
    assert(cfx_parse_options_set_layer(options, CFX_DOCUMENT_LAYER_LOSSLESS, &error) ==
           CFX_STATUS_OK);
    assert(cfx_parse_bytes(first,
                           CFX_MODE_INI,
                           lossless_source,
                           sizeof(lossless_source) - 1,
                           options,
                           &lossless_document,
                           &error) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
    options = NULL;

    assert(cfx_document_root(lossless_document, &root) == CFX_STATUS_OK);
    assert(cfx_table_iterator_create(root, &iterator, &error) == CFX_STATUS_OK);
    assert(cfx_document_revision(lossless_document, &revision) == CFX_STATUS_OK);
    assert(cfx_value_builder_create(first, CFX_VALUE_KIND_STRING, &builder, &error) ==
           CFX_STATUS_OK);
    assert(cfx_value_builder_set_string(builder, key, key_size, &error) == CFX_STATUS_OK);
    assert(cfx_document_insert_assignment(lossless_document,
                                          first_path,
                                          builder,
                                          revision,
                                          &error) == CFX_STATUS_OK);
    assert(error == NULL);
    /* A same-instance edit invalidates the iterator and borrowed root. */
    assert(cfx_iterator_next(iterator,
                             &iterator_key,
                             &iterator_key_size,
                             &iterator_value,
                             &error) ==
           CFX_STATUS_ITERATOR_INVALIDATED);
    assert(error != NULL);
    assert(cfx_error_release(error) == CFX_STATUS_OK);
    error = NULL;
    assert(cfx_value_builder_release(builder) == CFX_STATUS_OK);
    builder = NULL;
    assert(cfx_iterator_destroy(iterator) == CFX_STATUS_OK);
    iterator = NULL;

    assert(cfx_document_release(lossless_document) == CFX_STATUS_OK);
    lossless_document = NULL;
    assert(cfx_path_release(first_path) == CFX_STATUS_OK);
    first_path = NULL;
    assert(cfx_path_release(second_path) == CFX_STATUS_OK);
    second_path = NULL;
    assert(cfx_instance_release(first) == CFX_STATUS_OK);
    assert(cfx_instance_release(second) == CFX_STATUS_OK);
    return 0;
}
