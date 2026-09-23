# Using CFX from C

The C implementation exposes the ABI declared in `abi/cfx.h`. Include this
header, link the C implementation, and select a concrete format when parsing bytes. The C ABI
does not make returned byte views NUL-terminated; use their reported lengths.

From the repository root, compile a program with a C17 compiler and `c/src/cfx.c`:

```sh
cc -std=c17 -Iabi example.c c/src/cfx.c -o example
./example
```

This complete program parses a CFX document, reads an integer from its root table, and releases
its handles:

```c
#include <assert.h>
#include <stdint.h>
#include <stdio.h>

#include "cfx.h"

int main(void) {
    const uint8_t source[] = "port = 8080\n";
    cfx_instance_t *instance = NULL;
    cfx_document_t *document = NULL;
    cfx_value_t *root = NULL;
    cfx_value_t *port_value = NULL;
    int64_t port = 0;
    const uint8_t key[] = "port";

    assert(cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_parse_bytes(instance, CFX_MODE_CFX, source, sizeof(source) - 1, NULL,
                           &document, NULL) == CFX_STATUS_OK);
    assert(cfx_document_root(document, &root) == CFX_STATUS_OK);
    assert(cfx_value_table_lookup(root, key, sizeof(key) - 1, &port_value, NULL) ==
           CFX_STATUS_OK);
    assert(cfx_value_get_integer(port_value, &port) == CFX_STATUS_OK);
    printf("%lld\n", (long long)port);

    assert(cfx_document_release(document) == CFX_STATUS_OK);
    assert(cfx_instance_release(instance) == CFX_STATUS_OK);
    return 0;
}
```

Output:

```text
8080
```

`root` and `port_value` are borrowed from `document`; do not use them after releasing the
document. Release every owned child handle before releasing its instance. For parse errors,
request an optional `cfx_error_t` and release it with `cfx_error_release`. The complete status,
error, lifetime, and threading contracts are in the [C ABI specification](abi-specification.md).

For a CMake build and tests, see [`c/CMakeLists.txt`](../c/CMakeLists.txt) and the root
[verification instructions](../README.md#verification).
