# Using CFX from C++

The C++20 API is independent of the C ABI. Include the needed `cfx/` headers and compile against
`cpp/src/cfx.cpp`; the project currently provides a static CMake target but no installed CMake
package.

From the repository root, compile a program with a C++20 compiler:

```sh
c++ -std=c++20 -Icpp/include example.cpp cpp/src/cfx.cpp -o example
./example
```

This complete program parses CFX, reads an integer from the semantic document, and reports
failure through the API's `result<T>` type:

```cpp
#include <iostream>
#include <string_view>

#include "cfx/parser.hpp"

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

Output:

```text
8080
```

Use `parse_file` to select the language from a `.conf`, `.ini`, or `.cfx` filename when options
retain the default `mode::auto_detect`. `parse_syntax` returns the lossless syntax representation
for source-preserving edits. `value_view` borrows from its owning document; keep the document alive
while using views. See the public headers under [`cpp/include/cfx/`](../cpp/include/cfx/) and
the [language specifications](../README.md#documentation).
