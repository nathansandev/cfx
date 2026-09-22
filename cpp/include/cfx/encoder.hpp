#pragma once

#include "cfx/document.hpp"
#include "cfx/options.hpp"
#include "cfx/error.hpp"

#include <string>
#include <string_view>

namespace cfx {

result<std::string> encode(const document& source, const options& options);
result<void> encode_file(const document& source, std::string_view filename,
                         const options& options);

}  // namespace cfx
