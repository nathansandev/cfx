#include <stdint.h>
#include <stdio.h>
#include <string.h>

#include "cfx.h"

int main(void) {
#ifdef CFX_EXPECT_VERSION
    if (strcmp(cfx_version_string(), CFX_EXPECT_VERSION) != 0) {
        fprintf(stderr, "CFX package version mismatch: %s\n", cfx_version_string());
        return 1;
    }
#endif
    const uint8_t source[] = "port = 8080\n";
    const uint8_t key[] = "port";
    cfx_instance_t *instance = NULL;
    cfx_document_t *document = NULL;
    cfx_value_t *root = NULL;
    cfx_value_t *port_value = NULL;
    int64_t port = 0;
    cfx_status_t status;
    int result = 1;

    status = cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_instance_create failed: %u\n", status);
        goto cleanup;
    }
    status = cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, NULL,
                             &document, NULL);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_parse_bytes failed: %u\n", status);
        goto cleanup;
    }
    status = cfx_document_root(document, &root);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_document_root failed: %u\n", status);
        goto cleanup;
    }
    status = cfx_value_table_lookup(root, key, sizeof(key) - 1, &port_value, NULL);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_value_table_lookup failed: %u\n", status);
        goto cleanup;
    }
    status = cfx_value_get_integer(port_value, &port);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_value_get_integer failed: %u\n", status);
        goto cleanup;
    }
    printf("%lld\n", (long long)port);
    result = 0;

cleanup:
    if (document != NULL) {
        status = cfx_document_release(document);
        if (status != CFX_STATUS_OK) {
            fprintf(stderr, "cfx_document_release failed: %u\n", status);
            result = 1;
        }
    }
    if (instance != NULL) {
        status = cfx_instance_release(instance);
        if (status != CFX_STATUS_OK) {
            fprintf(stderr, "cfx_instance_release failed: %u\n", status);
            result = 1;
        }
    }
    return result;
}
