#pragma once

#include "cfx/config.hpp"
#include "cfx/options.hpp"
#include "cfx/error.hpp"

#include <string>
#include <string_view>

namespace cfx {

result<std::string> encode(const config& source, const options& options);
result<void> encode_file(const config& source, std::string_view filename,
                         const options& options);

}  // namespace cfx
