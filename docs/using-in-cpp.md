# Using CFX from C++

## Install the SDK

Follow the [SDK installation instructions](../README.md#install) or extract
the matching [GitHub release archive](https://github.com/nathansandev/cfx/releases)
into a prefix of your choice. After defining your `app` target in CMake, add

```cmake
find_package(CFXCpp CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::cpp)
```

Configure with `-DCMAKE_PREFIX_PATH="$HOME/.local"` on Linux and macOS, or
`-DCMAKE_PREFIX_PATH="$env:LOCALAPPDATA/CFX"` in PowerShell when using the
default installation prefix.

On Linux, you can also use pkg-config. Add the installed SDK's library
directories to `PKG_CONFIG_PATH`, then query or link the C++ package:

```sh
export PKG_CONFIG_PATH="$HOME/.local/lib/pkgconfig:$HOME/.local/lib64/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
pkg-config --modversion cfx-cpp
c++ app.cpp -o app $(pkg-config --cflags --libs cfx-cpp)
```

The `cfx-cpp` pkg-config package supplies the include path and the C++20
compiler flag required by the public headers.

## Parse configuration from memory

`cfx::parse_text` parses a configuration document from memory. The program
below reads `port` as a 64-bit integer and prints `8080`.

```cpp
#include <iostream>
#include <string_view>

#include <cfx/cfx.hpp>

int main() {
  constexpr std::string_view source = "port = 8080\n";
  const cfx::options options{.language = cfx::mode::cfx};
  auto parsed = cfx::parse_text(source, options);
  if (!parsed) {
    std::cerr << parsed.error_value().category_name() << '\n';
    return 1;
  }
  auto port = parsed.value().root_view().at("port").as_int64();
  if (!port) {
    std::cerr << port.error_value().category_name() << '\n';
    return 1;
  }
  std::cout << port.value() << '\n';
  return 0;
}
```

The parser and integer lookup each return a result. Check each result before
calling `value()`. The configuration owns the data used by its root view.

## Read a configuration file

The file-loading example uses a file named `settings.cfx` with this content.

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

## Format selection

`cfx::mode::auto_detect` selects the format by filename extension in
`parse_file` and `parse_syntax_file`. It recognizes `.cfx`, `.ini`, and `.conf`. To parse text
already in memory, call `parse_text` or `parse_syntax_text` with an explicit
format. INI and CONF assignment values are strings.

## Edit a value while preserving formatting

A syntax document retains the source text. Replacing `service.port` changes
the value while preserving the spacing and inline comment in this input.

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

For a complete application, see the [standalone C++ example](../cpp/examples/).
