#pragma once

#include "cfx/document.hpp"
#include "cfx/syntax.hpp"

#include <string_view>

namespace cfx {

result<document> parse_document(std::string_view source, const options& options);
result<document> parse_file(std::string_view filename, const options& options);
result<syntax_document> parse_syntax(std::string_view source, const options& options);
result<syntax_document> parse_syntax_file(std::string_view filename,
                                           const options& options);

}  // namespace cfx
