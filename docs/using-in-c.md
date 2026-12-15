# Using CFX from C

## Install the SDK

Follow the [SDK installation instructions](../README.md#install) or extract
the matching [GitHub release archive](https://github.com/nathansandev/cfx/releases)
into a prefix of your choice. After defining your `app` target in CMake, add

```cmake
find_package(CFXC CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::c)
```

Configure with `-DCMAKE_PREFIX_PATH="$HOME/.local"` on Linux and macOS, or
`-DCMAKE_PREFIX_PATH="$env:LOCALAPPDATA/CFX"` in PowerShell when using the
default installation prefix.

On Linux, you can also use pkg-config. Add the installed SDK's library
directories to `PKG_CONFIG_PATH`, then query or link the C package:

```sh
export PKG_CONFIG_PATH="$HOME/.local/lib/pkgconfig:$HOME/.local/lib64/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
pkg-config --modversion cfx
cc app.c -o app $(pkg-config --cflags --libs cfx)
```

The `cfx` pkg-config package supplies the include and library flags, including
the math library dependency for the static Linux SDK.

## Parse configuration from memory

`cfx_parse_bytes` parses a configuration document from memory. The program
below reads `port` as a 64-bit integer and prints `8080`.

```c
#include <stdint.h>
#include <stdio.h>

#include "cfx.h"

int main(void) {
    const uint8_t source[] = "port = 8080\n";
    const uint8_t key[] = "port";
    cfx_instance_t *instance = NULL;
    cfx_config_t *document = NULL;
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
    status = cfx_config_root(document, &root);
    if (status != CFX_STATUS_OK) {
        fprintf(stderr, "cfx_config_root failed: %u\n", status);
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
        status = cfx_config_release(document);
        if (status != CFX_STATUS_OK) {
            fprintf(stderr, "cfx_config_release failed: %u\n", status);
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

The C API returns a status for each operation. The program checks those
statuses and releases the configuration before releasing its instance.

## Read a configuration file

The file-loading example uses a file named `settings.cfx` with this content.

```cfx
port = 8080
```

Pass the filename to `cfx_parse_file` with `CFX_MODE_AUTO` to select the format
from its extension. With this file, `read_port(instance, "settings.cfx", &port)`
returns `CFX_STATUS_OK` and sets `port` to `8080`.

```c
#include <stddef.h>
#include <stdint.h>

#include "cfx.h"

cfx_status_t read_port(cfx_instance_t *instance, const char *filename,
                       int64_t *out_port) {
    const uint8_t key[] = "port";
    cfx_config_t *config = NULL;
    cfx_value_t *root = NULL;
    cfx_value_t *value = NULL;
    int64_t port;

    cfx_status_t status = cfx_parse_file(instance, CFX_MODE_AUTO, filename,
                                        NULL, &config, NULL);
    if (status != CFX_STATUS_OK) {
        return status;
    }

    status = cfx_config_root(config, &root);
    if (status == CFX_STATUS_OK) {
        status = cfx_value_table_lookup(root, key, sizeof(key) - 1, &value, NULL);
    }
    if (status == CFX_STATUS_OK) {
        status = cfx_value_get_integer(value, &port);
    }

    cfx_status_t release_status = cfx_config_release(config);
    if (status != CFX_STATUS_OK) {
        return status;
    }
    if (release_status == CFX_STATUS_OK) {
        *out_port = port;
    }
    return release_status;
}
```

Create the instance with
`cfx_instance_create(CFX_ABI_VERSION, NULL, NULL, NULL, &instance, NULL)`. Pass
it to `read_port` after creation succeeds, and release it with
`cfx_instance_release` when the application no longer needs the instance. The value
handles used in `read_port` are borrowed and remain valid until the function
releases the configuration.

## Format selection

`cfx_parse_file` recognizes `.cfx`, `.ini`, and `.conf` with `CFX_MODE_AUTO`. To
select a format explicitly, pass `CFX_MODE_CFX`, `CFX_MODE_INI`, or
`CFX_MODE_CONF`. INI and CONF store assignment values as strings. Read them with
`cfx_value_get_string` and use the returned length to determine where the string
ends.

Check the returned status to distinguish a file I/O error from a parse error or
an unrecognized extension. For details, pass an error output pointer as the last
argument and release any returned error with `cfx_error_release`. See the
[C API reference](c-abi-specification.md#cfx_parse_file).

## Edit a value while preserving formatting

Use `cfx_parse_syntax_file` or `cfx_parse_syntax_bytes` to load a syntax
document. Call `cfx_syntax_document_replace_scalar` to update the setting
and `cfx_syntax_document_render` to produce the updated text. See the
[C ABI syntax editing reference](c-abi-specification.md#syntax-edits) for
the function signatures and ownership rules.

For a complete application, see the [standalone C example](../c/examples/).
