#pragma once

// C++ API for parsing CONF, INI, and CFX.

#include "cfx/config.hpp"
#include "cfx/syntax.hpp"

#include <string_view>

namespace cfx {

// Parse configuration text held in memory.
result<config> parse_text(std::string_view source, const options& options);

// Load configuration from a filesystem path.
result<config> parse_file(std::string_view filename, const options& options);

result<syntax_document> parse_syntax_text(std::string_view source, const options& options);
result<syntax_document> parse_syntax_file(std::string_view filename,
                                           const options& options);

}  // namespace cfx
