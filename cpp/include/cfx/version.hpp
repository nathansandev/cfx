#pragma once

#include <string_view>

#ifdef CFX_USE_GENERATED_VERSION
#include "cfx/version_generated.hpp"
#elif !defined(CFX_VERSION_STRING)
#define CFX_VERSION_STRING "v0.0.0-dev"
#endif

namespace cfx {

[[nodiscard]] inline constexpr std::string_view version_string() noexcept {
  return CFX_VERSION_STRING;
}

}  // namespace cfx
