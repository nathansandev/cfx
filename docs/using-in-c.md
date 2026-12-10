# Using CFX from C

## Add CFX to your project

If you compile dependencies from source, add `c/src/cfx.c` from your CFX copy to
your existing build and add `abi` to its include path. Compile with C17. On
POSIX, link with the math library (`-lm`). If you use CMake, you can also
[link an installed library](#link-an-installed-library-with-cmake).

## Read a configuration file

Create a `settings.cfx` file containing the following line.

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
`cfx_instance_release` when your application is finished using CFX. The value
handles used in `read_port` are borrowed and remain valid until the function
releases the configuration.

## Choose a file format

`cfx_parse_file` recognizes `.cfx`, `.ini`, and `.conf` with `CFX_MODE_AUTO`. To
select a format explicitly, pass `CFX_MODE_CFX`, `CFX_MODE_INI`, or
`CFX_MODE_CONF`. INI and CONF store assignment values as strings. Read them with
`cfx_value_get_string` and use the returned length to determine where the string
ends.

Check the returned status to distinguish a file I/O error from a parse error or
an unrecognized extension. For details, pass an error output pointer as the last
argument and release any returned error with `cfx_error_release`. See the
[C API reference](c-abi-specification.md#cfx_parse_file).

## Parse configuration from memory

Use `cfx_parse_bytes` when your application already has the configuration in a
buffer. Pass the buffer, its length in bytes, and the format explicitly.

```c
const uint8_t source[] = "port = 8080\n";
cfx_config_t *config = NULL;

cfx_status_t status = cfx_parse_bytes(instance, CFX_MODE_CFX, source,
                                     sizeof(source) - 1, NULL, &config, NULL);
if (status == CFX_STATUS_OK) {
    /* Read values from config as in the file example. */
    status = cfx_config_release(config);
}
```

Here `sizeof(source) - 1` excludes the terminating NUL added by the C string
literal. For an existing buffer, pass its actual byte count. Use `CFX_MODE_INI`
or `CFX_MODE_CONF` for those formats.

`CFX_MODE_AUTO` causes `cfx_parse_bytes` to return `CFX_STATUS_INVALID_MODE`. The
function receives only bytes and their length, so it has no filename extension
to use. If you have a path and want the library to choose the format from its
extension, call `cfx_parse_file` with `CFX_MODE_AUTO`. If the bytes are already
in memory, select the explicit mode before calling `cfx_parse_bytes`.

For source-preserving edits, use `cfx_parse_syntax_file` or
`cfx_parse_syntax_bytes` to obtain a syntax document. The
[C ABI specification](c-abi-specification.md#syntax-edits) lists the edit
functions.

## Link an installed library with CMake

If your application uses CMake, install CFX to a prefix of your choice. The
commands below build a static library.

```sh
cfx_source=/path/to/cfx
cfx_prefix="$PWD/cfx-install"
cmake -S "$cfx_source/c" -B cfx-build \
  -DBUILD_TESTING=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_INSTALL_PREFIX="$cfx_prefix"
cmake --build cfx-build
cmake --install cfx-build
```

In your existing `CMakeLists.txt`, add these lines after your target is defined.
Replace `app` with your target name.

```cmake
find_package(CFXC CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::c)
target_compile_features(app PRIVATE c_std_17)
```

From your application's source directory, configure and build with the same
prefix. If you already use a build directory or other CMake options, use those
here as well.

```sh
cmake -S . -B build -DCMAKE_PREFIX_PATH="$cfx_prefix"
cmake --build build
```

For a shared library, repeat the installation with `-DBUILD_SHARED_LIBS=ON` and
choose a separate build directory and install prefix. Configure the application
against that prefix. On Linux, if the loader cannot find the library, add the
installed library directory to `LD_LIBRARY_PATH` when running the app.

See the [standalone consumer example](../c/examples/) for a complete project.
