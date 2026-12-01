#include <iostream>
#include <string_view>

#include <cfx/cfx.hpp>

int main() {
#ifdef CFX_EXPECT_VERSION
  if (cfx::version_string() != CFX_EXPECT_VERSION) {
    std::cerr << "CFX package version mismatch: " << cfx::version_string() << '\n';
    return 1;
  }
#endif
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
