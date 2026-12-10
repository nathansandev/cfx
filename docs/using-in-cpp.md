# Using CFX from C++

## Add CFX to your project

If you compile dependencies from source, add `cpp/src/cfx.cpp` from your CFX
copy to your existing build and add `cpp/include` to its include path. Compile
with C++20. If you use CMake, you can also
[link an installed library](#link-an-installed-library-with-cmake).

## Read a configuration file

Create a `settings.cfx` file containing the following line.

```cfx
port = 8080
```

Call `cfx::parse_file` to load the configuration and `as_int64` to read the
setting. With this file, `load_port("settings.cfx")` returns `8080`.

```cpp
#include <cstdint>
#include <string_view>

#include <cfx/cfx.hpp>

cfx::result<std::int64_t> load_port(std::string_view path) {
  auto config = cfx::parse_file(path, {.language = cfx::mode::auto_detect});
  if (!config) {
    return config.error_value();
  }
  return config.value().root_view().at("port").as_int64();
}
```

`parse_file` returns a `cfx::result<cfx::config>`. Check the result before
calling `.value()`. `value_view` borrows from the parsed configuration.
Returning the integer by value lets the caller use it after the configuration
goes out of scope.

## Choose a file format

`cfx::mode::auto_detect` uses the filename extension when you call `parse_file`
or `parse_syntax_file`. It recognizes `.cfx`, `.ini`, and `.conf`. To parse text
already in memory, call `parse_text` or `parse_syntax_text` with an explicit
format. INI and CONF assignment values are strings.

## Edit a value while preserving formatting

This example updates `service.port` while preserving the spacing and inline
comment.

```cfx
[service]
port  = 8080 # HTTP listener
```

```cpp
#include <cstdint>
#include <string>
#include <string_view>

#include <cfx/cfx.hpp>

cfx::result<std::string> render_service_port(std::string_view path, std::int64_t port) {
  auto config = cfx::parse_syntax_file(path, {.language = cfx::mode::cfx});
  if (!config) {
    return config.error_value();
  }
  auto edit = config.value().replace_scalar("service.port", cfx::value(port));
  if (!edit) {
    return edit.error_value();
  }
  return config.value().render();
}
```

Calling `render_service_port("settings.cfx", 9000)` returns the updated text.

```cfx
[service]
port  = 9000 # HTTP listener
```

Write the returned text to the file to save the edit.

## Link an installed library with CMake

If your application uses CMake, install CFX to a prefix of your choice. The
commands below build a static library.

```sh
cfx_source=/path/to/cfx
cfx_prefix="$PWD/cfx-install"
cmake -S "$cfx_source/cpp" -B cfx-build \
  -DCFX_BUILD_TESTS=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_INSTALL_PREFIX="$cfx_prefix"
cmake --build cfx-build
cmake --install cfx-build
```

In your existing `CMakeLists.txt`, add these lines after your target is defined.
Replace `app` with your target name.

```cmake
find_package(CFXCpp CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::cpp)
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

See the [standalone consumer example](../cpp/examples/) for a complete project.
