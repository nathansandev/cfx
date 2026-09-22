#pragma once

// Independent C++ native API for CONF, INI, and CFX.
// This header family does not include or call the experimental C ABI (abi/cfx.h).
// Language specifications under docs/ are authoritative. CONF and INI are closed
// repository-owned languages; CFX evolves only through the specification-first process.
// There is no universal external .conf/.ini compatibility claim. Owning types are
// document and syntax_document; value_view and syntax_node_view borrow storage and
// remain valid only while their owner is alive and not replaced by an edit.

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
