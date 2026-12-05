# Using CFX from C++

The native C++ API is available through `#include <cfx/cfx.hpp>`, and its API uses the `cfx::`
namespace. This umbrella header includes the other public C++ API headers, but is not a single-header
library. `cfx::version_string()` reports the Git-tag-derived CFX project release version. The
approved CONF and INI specifications define closed syntax and semantics, and their release labels
follow the same repository tag. The numeric C ABI token is used only for binary compatibility
negotiation, not as another release version.

## Compile the source into your executable

This is the recommended approach when the application can compile the C++ source as part of its
own executable. Copy the complete public header directory and implementation source into the
consumer project. In the application source, include the umbrella header with
`#include <cfx/cfx.hpp>`; no individual public headers need to be included separately:

```sh
mkdir -p third_party/cfx/include third_party/cfx/src
cp -R /path/to/cfx/cpp/include/cfx third_party/cfx/include/
cp /path/to/cfx/cpp/src/cfx.cpp third_party/cfx/src/cfx.cpp
```

From the consumer project root, compile and link the source directly with the application:

```sh
CFX_VERSION=$(bash /path/to/cfx/tools/cfx-version.sh)
c++ -std=c++20 -Ithird_party/cfx/include \
  "-DCFX_VERSION_STRING=\"$CFX_VERSION\"" \
  app.cpp third_party/cfx/src/cfx.cpp -o app
```

This builds CFX into `app`; it does not produce a separate library file.

## Install and link a static library with CMake

Configure CFX with `BUILD_SHARED_LIBS=OFF` to install a static library. Then configure and install
it to a prefix, and configure the consumer with that prefix:

```sh
cmake -S /path/to/cfx/cpp -B /tmp/cfx-cpp-static-build -DBUILD_SHARED_LIBS=OFF -DCMAKE_INSTALL_PREFIX=/tmp/cfx-cpp-static-install
cmake --build /tmp/cfx-cpp-static-build
cmake --install /tmp/cfx-cpp-static-build
cmake -S . -B build -DCMAKE_PREFIX_PATH=/tmp/cfx-cpp-static-install
cmake --build build
```

Build CFX from the `v0.2.0` tag or [stamp the source archive](versioning.md#source-archives)
to use the exact package version in the consumer's `CMakeLists.txt`.

```cmake
find_package(CFXCpp 0.2.0 EXACT CONFIG REQUIRED)
target_link_libraries(app PRIVATE cfx::cpp)
```

The exported target propagates its public include directory and C++20 requirement. The library
kind is selected when CFX is configured, not by the consumer's `target_link_libraries` call. The
complete consumer fixture is in [`cpp/examples/`](../cpp/examples/).

## Install and link a shared library with CMake

Configure CFX with `BUILD_SHARED_LIBS=ON` to install a shared library. Use a separate build
directory and install prefix so the package configuration matches the library kind:

```sh
cmake -S /path/to/cfx/cpp -B /tmp/cfx-cpp-shared-build -DBUILD_SHARED_LIBS=ON -DCMAKE_INSTALL_PREFIX=/tmp/cfx-cpp-shared-install
cmake --build /tmp/cfx-cpp-shared-build
cmake --install /tmp/cfx-cpp-shared-build
cmake -S . -B build -DCMAKE_PREFIX_PATH=/tmp/cfx-cpp-shared-install
cmake --build build
```

Use the same versioned `find_package(CFXCpp 0.2.0 EXACT CONFIG REQUIRED)` and
`target_link_libraries(app PRIVATE cfx::cpp)` consumer configuration shown above. For a development
build, omit the version argument; the imported target still carries its Git-derived development
identifier. The executable
links to the shared library; at runtime, the platform's dynamic loader must be able to find that
library. For example, on Linux, add its install library directory to `LD_LIBRARY_PATH` when
launching the app:

```sh
LD_LIBRARY_PATH=/tmp/cfx-cpp-shared-install/lib ./build/app
```

This example assumes CMake's install library directory is `lib`; use the actual install library
directory if it differs. On other platforms, use the equivalent dynamic-library search mechanism.
The complete consumer fixture is in [`cpp/examples/`](../cpp/examples/).

## Minimal API example

```cpp
#include <iostream>
#include <string_view>

#include <cfx/cfx.hpp>

int main() {
  constexpr std::string_view source = "port = 8080\n";
  const cfx::options options{.language = cfx::mode::cfx};
  auto parsed = cfx::parse_document(source, options);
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

The program prints `8080`. `value_view` borrows from its owning document, so keep the document
alive while using views. `parse_file` can select a format from a `.conf`, `.ini`, or `.cfx` file
when the options use `mode::auto_detect`. The approved CONF and INI specifications define closed
syntax and semantics, and their release labels follow the CFX repository Git tag. The CFX package
version and `cfx::version_string()` use that same release version.
