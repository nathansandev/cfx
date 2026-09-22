#include <assert.h>
#include <stdint.h>
#include <stdlib.h>

#include "cfx.h"

typedef struct {
    uint64_t calls;
    uint64_t fail_after;
    uint64_t live;
} allocator_state;

static void *limited_alloc(void *opaque, uint64_t size) {
    allocator_state *state = (allocator_state *)opaque;
    if (state->calls++ >= state->fail_after) return NULL;
    void *pointer = malloc((size_t)size);
    if (pointer) ++state->live;
    return pointer;
}

static void limited_free(void *opaque, void *pointer) {
    allocator_state *state = (allocator_state *)opaque;
    if (pointer) --state->live;
    free(pointer);
}

int main(void) {
    for (uint64_t fail_after = 0; fail_after != 64; ++fail_after) {
        allocator_state state = {0, fail_after, 0};
        cfx_instance_t *instance = NULL;
        cfx_status_t status = cfx_instance_create(CFX_ABI_VERSION, limited_alloc,
                                                   limited_free, &state, &instance, NULL);
        if (status != CFX_STATUS_OK) continue;
        const uint8_t source[] = "a = \"one\"\n[b]\nc = [1, 2, 3]\n";
        cfx_document_t *document = NULL;
        status = cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, NULL,
                                 &document, NULL);
        if (status == CFX_STATUS_OK) assert(cfx_document_release(document) == CFX_STATUS_OK);
        assert(cfx_instance_release(instance) == CFX_STATUS_OK);
        assert(state.live == 0);
    }

    allocator_state serializer_state = {0, UINT64_MAX, 0};
    cfx_instance_t *serializer_instance = NULL;
    assert(cfx_instance_create(CFX_ABI_VERSION, limited_alloc, limited_free,
                               &serializer_state, &serializer_instance, NULL) == CFX_STATUS_OK);
    const uint8_t nested[] = "[outer]\n\"literal.key\" = { \"inner/key\" = 1 }\n";
    cfx_parse_options_t *options = NULL;
    cfx_document_t *document = NULL;
    cfx_buffer_t *buffer = NULL;
    assert(cfx_parse_options_create(serializer_instance, &options, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_bytes(serializer_instance, CFX_MODE_CFX, nested, sizeof(nested) - 1,
                           options, &document, NULL) == CFX_STATUS_OK);
    assert(cfx_parse_options_release(options) == CFX_STATUS_OK);
    assert(cfx_document_to_buffer(document, CFX_OUTPUT_CANONICAL, &buffer, NULL) == CFX_STATUS_OK);
    assert(cfx_buffer_release(buffer) == CFX_STATUS_OK);
    assert(cfx_document_release(document) == CFX_STATUS_OK);
    assert(cfx_instance_release(serializer_instance) == CFX_STATUS_OK);
    assert(serializer_state.live == 0);
    return 0;
}
