# Using CFX from C

The C implementation provides the ABI declared by `cfx.h`. Include it as `#include "cfx.h"`;
its API symbols use the `cfx_` prefix. A byte view returned by the API is length-delimited and is
not necessarily NUL-terminated. `cfx_version_string()` is a NUL-terminated header-only accessor
for the Git-tag-derived CFX project release version from the build. `cfx_abi_version()` returns the
numeric binary-compatibility token used by `cfx_instance_create`, currently `0.1`; it is not a
separate project release version.

The C implementation requires an IEEE 754 binary64 `double` and either a POSIX.1-2008 libc or a
Windows CRT with per-locale numeric conversions. The checked build below uses a POSIX toolchain.

## Compile the source into your executable

This is the recommended approach when the application can compile the CFX source as part of its
own executable. Copy the public header, its version header, and the implementation source into the
consumer project.

```sh
mkdir -p third_party/cfx/include third_party/cfx/src
cp /path/to/cfx/abi/cfx.h third_party/cfx/include/cfx.h
cp /path/to/cfx/abi/cfx_version.h third_party/cfx/include/cfx_version.h
cp /path/to/cfx/c/src/cfx.c third_party/cfx/src/cfx.c
```

From the consumer project root, compile and link the source directly with the application:

```sh
CFX_VERSION=$(bash /path/to/cfx/tools/cfx-version.sh)
cc -std=c17 -Ithird_party/cfx/include \
  "-DCFX_VERSION_STRING=\"$CFX_VERSION\"" \
  app.c third_party/cfx/src/cfx.c -lm -o app
```

This builds CFX into `app`; it does not produce a separate library file.

## Install and link a static library with CMake

Configure CFX with `BUILD_SHARED_LIBS=OFF` to install a static library. Then configure and install
it to a prefix, and configure the consumer with that prefix:

```sh
cmake -S /path/to/cfx/c -B /tmp/cfx-c-static-build -DBUILD_SHARED_LIBS=OFF -DCMAKE_INSTALL_PREFIX=/tmp/cfx-c-static-install
cmake --build /tmp/cfx-c-static-build
cmake --install /tmp/cfx-c-static-build
cmake -S . -B build -DCMAKE_PREFIX_PATH=/tmp/cfx-c-static-install
cmake --build build
```

Build CFX from the `v0.2.0` tag or [stamp the source archive](versioning.md#source-archives)
to use the exact package version in CMake.

```cmake
find_package(CFXC 0.2.0 EXACT CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::c)
```

The installed package provides `cfx.h`, its version headers, and the static implementation library.
Choose the library kind when configuring CFX. See the complete [C consumer](../c/examples/).

## Install and link a shared library with CMake

Configure CFX with `BUILD_SHARED_LIBS=ON` to install a shared library. Use a separate build
directory and install prefix so the package configuration matches the library kind:

```sh
cmake -S /path/to/cfx/c -B /tmp/cfx-c-shared-build -DBUILD_SHARED_LIBS=ON -DCMAKE_INSTALL_PREFIX=/tmp/cfx-c-shared-install
cmake --build /tmp/cfx-c-shared-build
cmake --install /tmp/cfx-c-shared-build
cmake -S . -B build -DCMAKE_PREFIX_PATH=/tmp/cfx-c-shared-install
cmake --build build
```

Use the same versioned `find_package(CFXC 0.2.0 EXACT CONFIG REQUIRED)` and
`target_link_libraries(app PRIVATE cfx::c)` consumer configuration shown above. For a development
build, omit the version argument; the imported target still carries its Git-derived development
identifier. The executable
links to the shared library; at runtime, the
platform's dynamic loader must be able to find that library. For example, on Linux, add its install
library directory to `LD_LIBRARY_PATH` when launching the app:

```sh
LD_LIBRARY_PATH=/tmp/cfx-c-shared-install/lib ./build/app
```

This example assumes CMake's install library directory is `lib`; use the actual install library
directory if it differs. On other platforms, use the equivalent dynamic-library search mechanism.
The complete consumer fixture is in [`c/examples/`](../c/examples/).

## Minimal API example

```c
#include <stdint.h>
#include <stdio.h>

#include "cfx.h"

int main(void) {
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
```

The program prints `8080`. The values are borrowed from the document and must not outlive it.
Release owned child handles before releasing their instance. The [C ABI specification](c-abi-specification.md)
defines status, error, lifetime, and threading contracts. The approved CONF and INI specifications
define closed syntax and semantics, and their release labels follow the CFX repository Git tag. The
CFX package and `cfx_version_string()` use that same Git-tag-derived project release version.
