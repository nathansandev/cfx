#include "cfx/encoder.hpp"
#include "cfx/parser.hpp"

#include <algorithm>
#include <charconv>
#include <cmath>
#include <cstddef>
#include <cstdio>
#include <cstring>
#include <fstream>
#include <iterator>
#include <limits>
#include <memory>
#include <new>
#include <optional>
#include <sstream>
#include <system_error>
#include <utility>

#ifdef __APPLE__
#include <locale.h>
#include <stdlib.h>
#endif

namespace cfx {

namespace {

struct limits {
  std::int64_t input_bytes;
  std::int64_t nesting_depth;
  std::int64_t total_values;
  std::int64_t table_entries;
  std::int64_t array_elements;
  std::int64_t string_bytes;
  std::int64_t key_bytes;
  std::int64_t retained_comment_bytes;
  std::int64_t output_bytes;
};

result<limits> normalize(const options& opts) {
  const std::int64_t values[] = {
      opts.max_input_bytes, opts.max_nesting_depth, opts.max_total_values,
      opts.max_table_entries, opts.max_array_elements, opts.max_string_bytes,
      opts.max_key_bytes, opts.max_retained_comment_bytes, opts.max_output_bytes};
  const char* names[] = {"input-bytes", "nesting-depth", "total-values",
                         "table-entries", "array-elements", "string-bytes",
                         "key-bytes", "retained-comment-bytes", "output-bytes"};
  std::int64_t effective[9]{};
  for (std::size_t i = 0; i < 9; ++i) {
    if (values[i] < 0) {
      return failure<limits>(error_category::resource_limit,
                             std::string(names[i]) + " limit cannot be negative");
    }
    effective[i] = values[i];
  }
  return limits{effective[0], effective[1], effective[2], effective[3], effective[4],
                 effective[5], effective[6], effective[7], effective[8]};
}

bool is_hspace(char c) noexcept { return c == ' ' || c == '\t'; }
bool is_digit(char c) noexcept { return c >= '0' && c <= '9'; }
bool is_ascii_letter(char c) noexcept {
  return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z');
}
bool is_bare_start(char c) noexcept {
  return c == '_' || c == '-' || is_ascii_letter(c);
}
bool is_bare_char(char c) noexcept { return is_bare_start(c) || is_digit(c); }
bool is_control(char32_t c) noexcept {
  return c < 0x20 || (c >= 0x7f && c <= 0x9f);
}

bool decode_utf8(std::string_view source, std::size_t offset, char32_t& codepoint,
                 std::size_t& width) noexcept {
  if (offset >= source.size()) return false;
  const auto first = static_cast<unsigned char>(source[offset]);
  if (first < 0x80) {
    codepoint = first;
    width = 1;
    return true;
  }
  if (first >= 0xc2 && first <= 0xdf) {
    width = 2;
    codepoint = first & 0x1f;
  } else if (first >= 0xe0 && first <= 0xef) {
    width = 3;
    codepoint = first & 0x0f;
  } else if (first >= 0xf0 && first <= 0xf4) {
    width = 4;
    codepoint = first & 0x07;
  } else {
    return false;
  }
  if (offset + width > source.size()) return false;
  for (std::size_t i = 1; i < width; ++i) {
    const auto next = static_cast<unsigned char>(source[offset + i]);
    if ((next & 0xc0) != 0x80) return false;
    codepoint = (codepoint << 6) | (next & 0x3f);
  }
  if ((width == 2 && codepoint < 0x80) || (width == 3 && codepoint < 0x800) ||
      (width == 4 && codepoint < 0x10000) || codepoint > 0x10ffff ||
      (codepoint >= 0xd800 && codepoint <= 0xdfff)) {
    return false;
  }
  return true;
}

position make_position(std::string_view source, std::size_t offset) noexcept {
  offset = std::min(offset, source.size());
  std::size_t pos = source.starts_with("\xef\xbb\xbf") ? 3 : 0;
  std::size_t line = 1;
  std::size_t column = 1;
  while (pos < offset) {
    if (source[pos] == '\r' && pos + 1 < offset && source[pos + 1] == '\n') {
      ++line;
      column = 1;
      pos += 2;
      continue;
    }
    if (source[pos] == '\n') {
      ++line;
      column = 1;
      ++pos;
      continue;
    }
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(source, pos, cp, width) || pos + width > offset) {
      ++column;
      ++pos;
    } else {
      ++column;
      pos += width;
    }
  }
  return position{offset, line, column};
}

template <typename T>
result<T> positioned(error_category category, std::string_view source,
                     std::size_t offset, std::string message) {
  return failure<T>(category, std::move(message), make_position(source, offset));
}

result<void> positioned_void(error_category category, std::string_view source,
                             std::size_t offset, std::string message) {
  return failure_void(category, std::move(message), make_position(source, offset));
}

result<void> validate_source(std::string_view source, const limits& lim) {
  if (static_cast<std::int64_t>(source.size()) > lim.input_bytes) {
    return positioned_void(error_category::resource_limit, source,
                           static_cast<std::size_t>(lim.input_bytes),
                           "input exceeds configured limit");
  }
  std::size_t pos = source.starts_with("\xef\xbb\xbf") ? 3 : 0;
  while (pos < source.size()) {
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(source, pos, cp, width)) {
      return positioned_void(error_category::invalid_utf8, source, pos,
                             "invalid UTF-8 encoding");
    }
    if (source[pos] == '\r') {
      if (pos + 1 >= source.size() || source[pos + 1] != '\n') {
        return positioned_void(error_category::unexpected_token, source, pos,
                               "bare carriage return is not a line ending");
      }
    }
    pos += width;
  }
  return {};
}

std::string path_key(const std::vector<std::string>& path) {
  std::string result;
  for (const auto& component : path) {
    result.append(component);
    result.push_back('\0');
  }
  return result;
}

std::string make_index_path_part(std::size_t index) {
  return std::string(1, '\0') + std::to_string(index);
}

bool parse_decimal_index(std::string_view digits, std::size_t& index) noexcept {
  if (digits.empty() || (digits.size() > 1 && digits.front() == '0')) return false;
  for (const char c : digits) {
    if (!is_digit(c)) return false;
  }
  const auto parsed = std::from_chars(digits.data(), digits.data() + digits.size(), index);
  return parsed.ec == std::errc{} && parsed.ptr == digits.data() + digits.size();
}

bool parse_index_path_part(std::string_view part, std::size_t& index) noexcept {
  if (part.size() < 2 || part.front() != '\0') return false;
  return parse_decimal_index(part.substr(1), index);
}

bool is_index_path_part(std::string_view part) noexcept {
  std::size_t index{};
  return parse_index_path_part(part, index);
}

std::string dotted_path(const std::vector<std::string>& path) {
  std::string result;
  for (const auto& component : path) {
    std::size_t index{};
    if (parse_index_path_part(component, index)) {
      result.push_back('[');
      result += std::to_string(index);
      result.push_back(']');
    } else {
      if (!result.empty()) result.push_back('.');
      result += component;
    }
  }
  return result;
}

std::vector<std::string> split_path(std::string_view path) {
  std::vector<std::string> result;
  if (path.empty()) return result;
  std::size_t pos = 0;
  while (pos < path.size()) {
    const std::size_t component_start = pos;
    while (pos < path.size() && path[pos] != '.' && path[pos] != '[') ++pos;
    if (pos == component_start) return {};
    result.emplace_back(path.substr(component_start, pos - component_start));
    while (pos < path.size() && path[pos] == '[') {
      const std::size_t close = path.find(']', pos + 1);
      if (close == std::string_view::npos || close == pos + 1) return {};
      std::size_t index{};
      const auto digits = path.substr(pos + 1, close - pos - 1);
      if (!parse_decimal_index(digits, index)) return {};
      result.push_back(make_index_path_part(index));
      pos = close + 1;
    }
    if (pos == path.size()) break;
    if (path[pos] != '.') return {};
    ++pos;
    if (pos == path.size()) return {};
  }
  return result;
}

bool valid_key(std::string_view key) noexcept {
  if (key.empty() || !is_bare_start(key.front())) return false;
  for (std::size_t i = 1; i < key.size(); ++i) {
    if (!is_bare_char(key[i])) return false;
  }
  return true;
}

std::string trim_hspace(std::string_view source) {
  std::size_t begin = 0;
  std::size_t end = source.size();
  while (begin < end && is_hspace(source[begin])) ++begin;
  while (end > begin && is_hspace(source[end - 1])) --end;
  return std::string(source.substr(begin, end - begin));
}

struct declaration {
  std::size_t offset{};
  std::size_t statement_start{};
  std::size_t line_start{};
  std::size_t line_end{};
  std::size_t value_start{};
  std::size_t value_end{};
  std::size_t key_end{};
  std::size_t equals{};
  std::size_t assertion_start{};
  std::size_t assertion_end{};
  std::vector<std::string> path;
  bool section{false};
  bool array_section{false};
  bool array_separator{false};
  std::vector<std::string> array_base;
  std::vector<std::string> array_entry_path;
  std::size_t array_index{std::numeric_limits<std::size_t>::max()};
  bool closed_table{false};
  std::string assertion;
};

struct parse_state {
  mode language;
  std::string_view source;
  limits resource_limits{};
  config output;
  std::map<std::string, declaration> declarations;
  std::map<std::string, bool> open_tables;
  std::map<std::string, bool> open_arrays;
  std::int64_t total_values{};
  std::int64_t table_entries{};
  std::int64_t comment_bytes{};
  std::int64_t string_bytes{};
  std::int64_t key_bytes{};
  syntax_document::implementation* syntax{};

  result<void> account_key(std::string_view key, std::size_t offset) {
    if (key_bytes + static_cast<std::int64_t>(key.size()) > resource_limits.key_bytes) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "decoded key bytes exceed limit");
    }
    key_bytes += static_cast<std::int64_t>(key.size());
    return {};
  }

  result<void> account_string(std::string_view text, std::size_t offset) {
    if (string_bytes + static_cast<std::int64_t>(text.size()) > resource_limits.string_bytes) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "decoded string bytes exceed limit");
    }
    string_bytes += static_cast<std::int64_t>(text.size());
    return {};
  }

  result<void> account_value(std::size_t offset) {
    if (total_values >= resource_limits.total_values) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "total values exceed limit");
    }
    ++total_values;
    return {};
  }

  result<void> account_entry(std::size_t offset) {
    if (table_entries >= resource_limits.table_entries) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "table entries exceed limit");
    }
    ++table_entries;
    return {};
  }

  result<void> account_array_element(std::size_t count, std::size_t offset) {
    if (static_cast<std::int64_t>(count) >= resource_limits.array_elements) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "array elements exceed limit");
    }
    return {};
  }

  result<void> account_comment(std::size_t bytes, std::size_t offset) {
    if (syntax == nullptr) return {};
    if (bytes > static_cast<std::uint64_t>(resource_limits.retained_comment_bytes - comment_bytes)) {
      return positioned_void(error_category::resource_limit, source, offset,
                             "retained comments exceed limit");
    }
    comment_bytes += static_cast<std::int64_t>(bytes);
    return {};
  }

  value* mutable_table_at(const std::vector<std::string>& path,
                          std::size_t offset, bool create_open,
                          result<void>& status) {
    value* current = &output.mutable_root();
    for (std::size_t i = 0; i < path.size(); ++i) {
      if (static_cast<std::int64_t>(i + 1) > resource_limits.nesting_depth) {
        status = positioned_void(error_category::resource_limit, source, offset,
                                 "nesting depth exceeds limit");
        return nullptr;
      }
      auto* table = current->mutable_table_entries();
      if (table == nullptr) {
        status = positioned_void(error_category::scalar_table_conflict, source, offset,
                                "path component is not a table");
        return nullptr;
      }
      const auto& part = path[i];
      auto found = table->find(part);
      std::vector<std::string> prefix(path.begin(), path.begin() + i + 1);
      const auto prefix_key = path_key(prefix);
      if (found == table->end()) {
        if (static_cast<std::int64_t>(i + 1) > resource_limits.nesting_depth) {
          status = positioned_void(error_category::resource_limit, source, offset,
                                  "nesting depth exceeds limit");
          return nullptr;
        }
        if (language == mode::cfx) {
          status = account_value(offset);
          if (!status) return nullptr;
        }
        status = account_key(part, offset);
        if (!status) return nullptr;
        status = account_entry(offset);
        if (!status) return nullptr;
        (*table)[part] = value::table({});
        open_tables[prefix_key] = create_open;
        declaration synthetic;
        synthetic.offset = offset;
        synthetic.path = prefix;
        synthetic.section = true;
        declarations.emplace(prefix_key, std::move(synthetic));
        found = table->find(part);
      } else if (found->second.kind() != value_kind::table) {
        const auto prior = declarations.find(prefix_key);
        error failure{error_category::scalar_table_conflict,
                      make_position(source, offset), std::nullopt, {},
                      "path component conflicts with a scalar"};
        if (prior != declarations.end()) failure.first_position = make_position(source, prior->second.offset);
        status = failure;
        return nullptr;
      } else if (open_tables.contains(prefix_key) && !open_tables[prefix_key]) {
        const auto prior = declarations.find(prefix_key);
        error failure{error_category::duplicate_or_conflicting_section,
                      make_position(source, offset), std::nullopt, {},
                      "path targets a closed inline table"};
        if (prior != declarations.end()) failure.first_position = make_position(source, prior->second.offset);
        status = failure;
        return nullptr;
      }
      current = &found->second;
    }
    status = {};
    return current;
  }

  value* mutable_cfx_table_at(const std::vector<std::string>& path,
                              std::size_t offset, result<void>& status,
                              std::vector<std::string>* resolved = nullptr,
                              const std::vector<std::size_t>* offsets = nullptr) {
    if (resolved != nullptr) resolved->clear();
    value* current = &output.mutable_root();
    const auto diagnostic_offset = offsets != nullptr && !offsets->empty()
                                      ? (*offsets)[0]
                                      : offset;
    std::vector<std::string> actual;
    for (std::size_t i = 0; i < path.size(); ++i) {
      const auto component_offset = offsets != nullptr && i < offsets->size()
                                        ? (*offsets)[i]
                                        : offset;
      std::size_t index{};
      if (auto* array = current->mutable_array_elements()) {
        if (!parse_index_path_part(path[i], index) || index >= array->size()) {
          status = positioned_void(error_category::scalar_table_conflict, source,
                                   diagnostic_offset,
                                   "array index does not identify an open table");
          return nullptr;
        }
        actual.push_back(path[i]);
        if (static_cast<std::int64_t>(actual.size()) > resource_limits.nesting_depth) {
          status = positioned_void(error_category::resource_limit, source,
                                   component_offset, "nesting depth exceeds limit");
          return nullptr;
        }
        current = &(*array)[index];
        if (current->kind() != value_kind::table) {
          status = positioned_void(error_category::scalar_table_conflict, source,
                                   diagnostic_offset,
                                   "array index does not identify a table");
          return nullptr;
        }
        continue;
      }
      auto* table = current->mutable_table_entries();
      if (table == nullptr || is_index_path_part(path[i])) {
        status = positioned_void(error_category::scalar_table_conflict, source,
                                diagnostic_offset, "path component is not a table");
        return nullptr;
      }
      const auto& part = path[i];
      auto found = table->find(part);
      if (found == table->end()) {
        actual.push_back(part);
        if (static_cast<std::int64_t>(actual.size()) > resource_limits.nesting_depth) {
          status = positioned_void(error_category::resource_limit, source,
                                  component_offset, "nesting depth exceeds limit");
          return nullptr;
        }
        status = account_value(component_offset);
        if (!status) return nullptr;
        status = account_entry(component_offset);
        if (!status) return nullptr;
        (*table)[part] = value::table({});
        open_tables[path_key(actual)] = true;
        declaration synthetic;
        synthetic.offset = component_offset;
        synthetic.path = actual;
        synthetic.section = true;
        declarations.emplace(path_key(actual), std::move(synthetic));
        current = &table->at(part);
        continue;
      }
      actual.push_back(part);
      if (found->second.kind() == value_kind::array) {
        const auto prefix_key = path_key(actual);
        const auto open = open_arrays.find(prefix_key);
        const auto* array = found->second.array_elements();
        if (open == open_arrays.end() || !open->second || array == nullptr || array->empty()) {
          const auto prior = declarations.find(prefix_key);
          error failure{error_category::scalar_table_conflict,
                         make_position(source, diagnostic_offset), std::nullopt, {},
                        "path component is not an open table"};
          if (prior != declarations.end()) {
            failure.first_position = make_position(source, prior->second.offset);
          }
          status = failure;
          return nullptr;
        }
        if (i + 1 < path.size() && is_index_path_part(path[i + 1])) {
          current = &found->second;
          continue;
        }
        const std::size_t last = array->size() - 1;
        actual.push_back(make_index_path_part(last));
        if (static_cast<std::int64_t>(actual.size()) > resource_limits.nesting_depth) {
          status = positioned_void(error_category::resource_limit, source,
                                  component_offset, "nesting depth exceeds limit");
          return nullptr;
        }
        current = &(*found->second.mutable_array_elements())[last];
        if (current->kind() != value_kind::table) {
          status = positioned_void(error_category::scalar_table_conflict, source,
                                   diagnostic_offset,
                                   "path component does not contain an open table");
          return nullptr;
        }
        continue;
      }
      if (found->second.kind() != value_kind::table) {
        const auto prior = declarations.find(path_key(actual));
        error failure{error_category::scalar_table_conflict,
                       make_position(source, diagnostic_offset), std::nullopt, {},
                      "path component is not a table"};
        if (prior != declarations.end()) {
          failure.first_position = make_position(source, prior->second.offset);
        }
        status = failure;
        return nullptr;
      }
      const auto open = open_tables.find(path_key(actual));
      if (open != open_tables.end() && !open->second) {
        const auto prior = declarations.find(path_key(actual));
        error failure{error_category::duplicate_or_conflicting_section,
                       make_position(source, diagnostic_offset), std::nullopt, {},
                      "path targets a closed inline table"};
        if (prior != declarations.end()) {
          failure.first_position = make_position(source, prior->second.offset);
        }
        status = failure;
        return nullptr;
      }
      current = &found->second;
      if (static_cast<std::int64_t>(actual.size()) > resource_limits.nesting_depth) {
        status = positioned_void(error_category::resource_limit, source,
                                component_offset, "nesting depth exceeds limit");
        return nullptr;
      }
    }
    if (resolved != nullptr) *resolved = actual;
    if (current->mutable_table_entries() == nullptr) {
       status = positioned_void(error_category::scalar_table_conflict, source, diagnostic_offset,
                              "path does not identify a table");
      return nullptr;
    }
    status = {};
    return current;
  }

  value* mutable_cfx_value_at(const std::vector<std::string>& path,
                              std::size_t offset, result<void>& status) {
    value* current = &output.mutable_root();
    for (const auto& component : path) {
      std::size_t index{};
      if (auto* array = current->mutable_array_elements()) {
        if (!parse_index_path_part(component, index) || index >= array->size()) {
          status = positioned_void(error_category::scalar_table_conflict, source, offset,
                                  "array index does not identify a table");
          return nullptr;
        }
        current = &(*array)[index];
        continue;
      }
      auto* table = current->mutable_table_entries();
      if (table == nullptr || is_index_path_part(component)) {
        status = positioned_void(error_category::scalar_table_conflict, source, offset,
                                "path component is not a table");
        return nullptr;
      }
      const auto found = table->find(component);
      if (found == table->end()) {
        status = positioned_void(error_category::scalar_table_conflict, source, offset,
                                "path component was not found");
        return nullptr;
      }
      current = &found->second;
    }
    status = {};
    return current;
  }

  result<void> install(const std::vector<std::string>& path, value item,
                       std::size_t offset, std::size_t line_start,
                        std::size_t line_end, std::size_t value_start,
                        std::size_t value_end, std::string assertion = {},
                        std::size_t key_end = 0, std::size_t equals = 0,
                        std::size_t assertion_start = 0,
                        std::size_t assertion_end = 0,
                        std::size_t leaf_offset = std::numeric_limits<std::size_t>::max()) {
    if (path.empty()) {
      return positioned_void(error_category::invalid_key, source, offset, "empty path");
    }
    result<void> status;
    std::vector<std::string> parent(path.begin(), path.end() - 1);
    value* parent_value = language == mode::cfx
                              ? mutable_cfx_table_at(parent, offset, status)
                              : mutable_table_at(parent, offset, true, status);
    if (!status) return status;
    auto* entries = parent_value->mutable_table_entries();
    const auto& leaf = path.back();
    const auto entry_offset = leaf_offset == std::numeric_limits<std::size_t>::max()
                                  ? offset
                                  : leaf_offset;
    const auto diagnostic_offset = offset;
    if (entries->contains(leaf)) {
      const auto prior = declarations.find(path_key(path));
      const auto category = prior != declarations.end() &&
                                    (prior->second.closed_table || prior->second.section)
                                ? error_category::scalar_table_conflict
                                : error_category::duplicate_key;
      error failure{category, make_position(source, diagnostic_offset), std::nullopt, {},
                    category == error_category::duplicate_key ? "duplicate key" :
                                                                  "assignment conflicts with table"};
      if (prior != declarations.end()) {
        failure.first_position = make_position(source, prior->second.offset);
      }
      return failure;
    }
    if (language != mode::cfx) {
      status = account_key(leaf, offset);
      if (!status) return status;
    }
    status = account_entry(entry_offset);
    if (!status) return status;
    if (language != mode::cfx) {
      status = account_value(offset);
      if (!status) return status;
      if (item.kind() == value_kind::string) {
        const auto* text = item.string_value();
        status = account_string(*text, offset);
        if (!status) return status;
      }
    }
    (*entries)[leaf] = std::move(item);
    declaration record;
    record.offset = offset;
    record.statement_start = offset;
    record.line_start = line_start;
    record.line_end = line_end;
    record.value_start = value_start;
    record.value_end = value_end;
    record.key_end = key_end;
    record.equals = equals;
    record.assertion_start = assertion_start;
    record.assertion_end = assertion_end;
    record.path = path;
    record.assertion = std::move(assertion);
    record.closed_table = entries->at(leaf).kind() == value_kind::table;
    for (std::size_t i = path.size(); i > 0; --i) {
      std::size_t index{};
      if (parse_index_path_part(path[i - 1], index)) {
        record.array_index = index;
        record.array_entry_path.assign(path.begin(), path.begin() + i);
        record.array_base.assign(path.begin(), path.begin() + i - 1);
        break;
      }
    }
    declarations[path_key(path)] = record;
    open_tables[path_key(path)] = !record.closed_table;
    if (!record.assertion.empty()) output.set_assertion(dotted_path(path), record.assertion);
    if (syntax != nullptr) add_syntax_record(record);
    return {};
  }

  void add_syntax_record(const declaration& record);
};

struct physical_line {
  std::size_t start{};
  std::size_t content_end{};
  std::size_t end{};
};

std::vector<physical_line> physical_lines(std::string_view source) {
  std::vector<physical_line> lines;
  std::size_t start = source.starts_with("\xef\xbb\xbf") ? 3 : 0;
  while (start < source.size()) {
    std::size_t end = start;
    while (end < source.size() && source[end] != '\n' && source[end] != '\r') ++end;
    std::size_t newline = 0;
    if (end < source.size()) newline = source[end] == '\r' ? 2 : 1;
    lines.push_back({start, end, std::min(source.size(), end + newline)});
    start = std::min(source.size(), end + newline);
  }
  return lines;
}

result<std::string> decode_escape(std::string_view source, std::size_t start, std::size_t end,
                                  bool cfx, bool multiline) {
  std::string output;
  std::size_t pos = start;
  while (pos < end) {
    const char c = source[pos];
    if (c == '\\') {
      const std::size_t escape_at = pos++;
      if (pos >= end) {
        return positioned<std::string>(error_category::invalid_escape, source, escape_at,
                                       "trailing escape");
      }
      const char escaped = source[pos++];
      if (escaped == '"' || escaped == '\\') output.push_back(escaped);
      else if (cfx && escaped == 'b') output.push_back('\b');
      else if (cfx && escaped == 'f') output.push_back('\f');
      else if (escaped == 'n') output.push_back('\n');
      else if (escaped == 'r') output.push_back('\r');
      else if (escaped == 't') output.push_back('\t');
      else if (escaped == 'u' || (cfx && escaped == 'U')) {
        const std::size_t digits = escaped == 'u' ? 4 : 8;
        if (pos + digits > end) {
          return positioned<std::string>(error_category::invalid_escape, source,
                                         escape_at, "incomplete Unicode escape");
        }
        std::uint32_t unit = 0;
        for (std::size_t i = 0; i < digits; ++i) {
          const char digit = source[pos + i];
          const int value_digit = digit >= '0' && digit <= '9' ? digit - '0' :
                                  digit >= 'a' && digit <= 'f' ? digit - 'a' + 10 :
                                  digit >= 'A' && digit <= 'F' ? digit - 'A' + 10 : -1;
          if (value_digit < 0) {
            return positioned<std::string>(error_category::invalid_escape, source,
                                           escape_at, "invalid Unicode escape");
          }
          unit = (unit << 4) | static_cast<std::uint32_t>(value_digit);
        }
        pos += digits;
        if (unit > 0x10ffff || (unit >= 0xd800 && unit <= 0xdfff)) {
          return positioned<std::string>(error_category::invalid_escape, source,
                                         escape_at, "invalid Unicode scalar");
        }
        if (unit < 0x80) output.push_back(static_cast<char>(unit));
        else if (unit < 0x800) {
          output.push_back(static_cast<char>(0xc0 | (unit >> 6)));
          output.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
        } else if (unit < 0x10000) {
          output.push_back(static_cast<char>(0xe0 | (unit >> 12)));
          output.push_back(static_cast<char>(0x80 | ((unit >> 6) & 0x3f)));
          output.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
        } else {
          output.push_back(static_cast<char>(0xf0 | (unit >> 18)));
          output.push_back(static_cast<char>(0x80 | ((unit >> 12) & 0x3f)));
          output.push_back(static_cast<char>(0x80 | ((unit >> 6) & 0x3f)));
          output.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
        }
      } else {
        return positioned<std::string>(error_category::invalid_escape, source,
                                       escape_at, "invalid escape");
      }
      continue;
    }
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(source, pos, cp, width) || pos + width > end) {
      return positioned<std::string>(error_category::invalid_utf8, source, pos,
                                     "invalid UTF-8 encoding");
    }
    if (cp == '\n' || cp == '\r') {
      if (!multiline) {
        return positioned<std::string>(error_category::invalid_string, source, pos,
                                       "line ending in basic string");
      }
      if (cp == '\r') {
        if (pos + 1 >= end || source[pos + 1] != '\n') {
          return positioned<std::string>(error_category::invalid_string, source, pos,
                                         "bare carriage return in multiline string");
        }
        output.push_back('\n');
        pos += 2;
      } else {
        output.push_back('\n');
        pos += width;
      }
      continue;
    }
    if (is_control(cp) && !(multiline && cp == '\t')) {
      return positioned<std::string>(error_category::invalid_string, source, pos,
                                     "control character in string");
    }
    if (cp == '"' && !multiline) {
      return positioned<std::string>(error_category::invalid_string, source, pos,
                                     "unescaped quote in string");
    }
    output.append(source.substr(pos, width));
    pos += width;
  }
  return output;
}

result<std::string> decode_quoted(std::string_view source, std::size_t start,
                                  bool cfx, bool multiline) {
  const std::size_t delimiter = multiline ? 3 : 1;
  if (start + delimiter > source.size()) {
    return positioned<std::string>(error_category::invalid_string, source, start,
                                   "unterminated string");
  }
  std::size_t pos = start + delimiter;
  const std::string_view closing = multiline ? "\"\"\"" : "\"";
  while (pos < source.size()) {
    if (source.compare(pos, closing.size(), closing) == 0) {
      std::size_t backslashes = 0;
      for (std::size_t p = pos; p > start && source[p - 1] == '\\'; --p) ++backslashes;
      if ((backslashes & 1U) == 0) {
        const std::size_t body_end = pos;
        const std::size_t body_pos = start + delimiter;
        auto body = decode_escape(source, body_pos, body_end, cfx, multiline);
        if (!body) return body;
        return body.value();
      }
    }
    if (!multiline && (source[pos] == '\n' || source[pos] == '\r')) {
      return positioned<std::string>(error_category::invalid_string, source, start,
                                     "unterminated string");
    }
    ++pos;
  }
  return positioned<std::string>(error_category::invalid_string, source, start,
                                 "unterminated string");
}

bool assertion_accepts(std::string_view assertion, const value& item) noexcept {
  if (assertion == "string") return item.kind() == value_kind::string;
  if (assertion == "int") return item.kind() == value_kind::integer;
  if (assertion == "float") {
    if (item.kind() == value_kind::floating) return true;
    if (item.kind() != value_kind::integer) return false;
    const auto integer = *item.integer_value();
    const double floating = static_cast<double>(integer);
    if (!std::isfinite(floating) || floating >= 9223372036854775808.0 ||
        floating < -9223372036854775808.0) return false;
    return static_cast<std::int64_t>(floating) == integer;
  }
  if (assertion == "bool") return item.kind() == value_kind::boolean;
  if (assertion == "number") {
    return item.kind() == value_kind::integer || item.kind() == value_kind::floating;
  }
  if (assertion == "null") return item.kind() == value_kind::null;
  if (assertion == "array") return item.kind() == value_kind::array;
  if (assertion == "table") return item.kind() == value_kind::table;
  return false;
}

bool known_assertion(std::string_view assertion) noexcept {
  return assertion == "string" || assertion == "int" || assertion == "float" ||
         assertion == "bool" || assertion == "number" || assertion == "null" ||
         assertion == "array" || assertion == "table";
}

std::string lower_ascii(std::string text) {
  for (char& c : text) {
    if (c >= 'A' && c <= 'Z') c = static_cast<char>(c - 'A' + 'a');
  }
  return text;
}

class cfx_parser {
 public:
  explicit cfx_parser(parse_state& state) : state_(state), source_(state.source) {}

  result<void> run() {
    if (source_.starts_with("\xef\xbb\xbf")) pos_ = 3;
    while (true) {
      auto trivia = skip_full_trivia();
      if (!trivia) return trivia;
      if (at_end()) return {};
      if (source_.compare(pos_, 2, "/*") == 0) {
        return positioned_void(error_category::unexpected_token, source_, pos_,
                               "unterminated block comment");
      }
      if (source_.compare(pos_, 2, "*/") == 0) {
        return positioned_void(error_category::unexpected_token, source_, pos_,
                               "stray block-comment terminator");
      }
      if (source_[pos_] == '[') {
        auto section = source_.compare(pos_, 2, "[[") == 0
                           ? parse_array_section()
                           : parse_section();
        if (!section) return section;
      } else if (is_array_separator_start()) {
        auto separator = parse_array_separator();
        if (!separator) return separator;
      } else {
        auto assignment = parse_assignment();
        if (!assignment) return assignment;
      }
    }
  }

 private:
  parse_state& state_;
  std::string_view source_;
  std::size_t pos_{};
  std::vector<std::string> current_section_;
  std::vector<std::size_t> path_offsets_;

  struct array_scope {
    std::vector<std::string> base;
    std::vector<std::string> entry_path;
    std::size_t index{};
  };
  std::optional<array_scope> array_scope_;

  bool at_end() const noexcept { return pos_ >= source_.size(); }
  result<void> skip_full_trivia() {
    while (pos_ < source_.size()) {
      if (is_hspace(source_[pos_])) {
        ++pos_;
      } else if (source_[pos_] == '\n') {
        ++pos_;
      } else if (source_[pos_] == '\r' && pos_ + 1 < source_.size() && source_[pos_ + 1] == '\n') {
        pos_ += 2;
      } else if (source_[pos_] == '#') {
        const auto start = pos_;
        while (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') ++pos_;
        const auto comment_end = pos_ + (pos_ < source_.size() ? (source_[pos_] == '\r' && pos_ + 1 < source_.size() && source_[pos_ + 1] == '\n' ? 2 : 1) : 0);
        auto counted = state_.account_comment(comment_end - start, start);
        if (!counted) return counted;
      } else if (source_.compare(pos_, 2, "//") == 0) {
        const auto start = pos_;
        pos_ += 2;
        while (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') ++pos_;
        const auto comment_end = pos_ + (pos_ < source_.size() ? (source_[pos_] == '\r' && pos_ + 1 < source_.size() && source_[pos_ + 1] == '\n' ? 2 : 1) : 0);
        auto counted = state_.account_comment(comment_end - start, start);
        if (!counted) return counted;
      } else if (source_.compare(pos_, 2, "/*") == 0) {
        const auto start = pos_;
        pos_ += 2;
        while (pos_ + 1 < source_.size() && source_.compare(pos_, 2, "*/") != 0) ++pos_;
        if (pos_ + 1 >= source_.size()) {
          return positioned_void(error_category::unexpected_token, source_, start,
                                 "unterminated block comment");
        }
        pos_ += 2;
        auto counted = state_.account_comment(pos_ - start, start);
        if (!counted) return counted;
      } else {
        break;
      }
    }
    return {};
  }
  result<void> skip_inline_trivia() {
    while (pos_ < source_.size()) {
      if (is_hspace(source_[pos_])) ++pos_;
      else if (source_.compare(pos_, 2, "/*") == 0) {
        const auto start = pos_;
        pos_ += 2;
        while (pos_ + 1 < source_.size() && source_.compare(pos_, 2, "*/") != 0) ++pos_;
        if (pos_ + 1 >= source_.size()) {
          return positioned_void(error_category::unexpected_token, source_, start,
                                 "unterminated block comment");
        }
        pos_ += 2;
        auto counted = state_.account_comment(pos_ - start, start);
        if (!counted) return counted;
      } else break;
    }
    return {};
  }

  result<std::string> parse_key() {
    const auto start = pos_;
    if (pos_ < source_.size() && source_[pos_] == '"') {
      const bool multiline = source_.compare(pos_, 3, "\"\"\"") == 0;
      if (multiline) return positioned<std::string>(error_category::invalid_key, source_, start,
                                                     "multiline key is not allowed");
      auto decoded = decode_quoted(source_, pos_, true, false);
      if (!decoded) return decoded;
      pos_ = find_string_end(start, false);
      if (decoded.value().empty()) {
        return positioned<std::string>(error_category::invalid_key, source_, start,
                                       "quoted key must not be empty");
      }
      for (std::size_t i = 0; i < decoded.value().size();) {
        char32_t cp{};
        std::size_t width{};
        if (!decode_utf8(decoded.value(), i, cp, width)) break;
        if (is_control(cp)) {
          return positioned<std::string>(error_category::invalid_key, source_, start,
                                         "quoted key contains a control character");
        }
        i += width;
      }
      return decoded;
    }
    if (pos_ >= source_.size() || !is_bare_start(source_[pos_])) {
      return positioned<std::string>(error_category::invalid_key, source_, pos_, "expected key");
    }
    const auto start_key = pos_++;
    while (pos_ < source_.size() && is_bare_char(source_[pos_])) ++pos_;
    const auto text = source_.substr(start_key, pos_ - start_key);
    if (text == "---") {
      return positioned<std::string>(error_category::invalid_key, source_, start_key,
                                     "array entry separator is not a key");
    }
    return std::string(text);
  }

  std::size_t find_string_end(std::size_t start, bool multiline) const noexcept {
    const std::string_view delimiter = multiline ? "\"\"\"" : "\"";
    std::size_t pos = start + delimiter.size();
    while (pos < source_.size()) {
      if (source_.compare(pos, delimiter.size(), delimiter) == 0) {
        std::size_t slash = 0;
        for (std::size_t p = pos; p > start && source_[p - 1] == '\\'; --p) ++slash;
        if ((slash & 1U) == 0) return pos + delimiter.size();
      }
      ++pos;
    }
    return source_.size();
  }

  result<std::vector<std::string>> parse_path() {
    std::vector<std::string> path;
    path_offsets_.clear();
    const auto first_offset = pos_;
    auto first = parse_key();
    if (!first) return first.error_value();
    path.push_back(first.value());
    path_offsets_.push_back(first_offset);
    while (true) {
      auto trivia = skip_inline_trivia();
      if (!trivia) return trivia.error_value();
      if (pos_ >= source_.size() || source_[pos_] != '.') break;
      ++pos_;
      trivia = skip_inline_trivia();
      if (!trivia) return trivia.error_value();
      const auto part_offset = pos_;
      auto part = parse_key();
      if (!part) return part.error_value();
      path.push_back(part.value());
      path_offsets_.push_back(part_offset);
    }
    return path;
  }

  bool is_array_separator_start() const noexcept {
    if (source_.compare(pos_, 3, "---") != 0) return false;
    std::size_t end = pos_ + 3;
    while (end < source_.size() && is_bare_char(source_[end])) ++end;
    return end == pos_ + 3;
  }

  std::size_t path_offset(std::size_t index, std::size_t fallback) const noexcept {
    return index < path_offsets_.size() ? path_offsets_[index] : fallback;
  }

  result<void> account_path_keys() {
    for (std::size_t i = 0; i < path_offsets_.size(); ++i) {
      if (i >= current_path_for_accounting_.size()) break;
      const auto counted = state_.account_key(current_path_for_accounting_[i],
                                              path_offset(i, pos_));
      if (!counted) return counted;
    }
    return {};
  }

  void fill_array_metadata(declaration& record) const {
    for (std::size_t i = record.path.size(); i > 0; --i) {
      std::size_t index{};
      if (parse_index_path_part(record.path[i - 1], index)) {
        record.array_index = index;
        record.array_entry_path.assign(record.path.begin(), record.path.begin() + i);
        record.array_base.assign(record.path.begin(), record.path.begin() + i - 1);
        return;
      }
    }
  }

  static bool path_contains_array_scope(const std::vector<std::string>& path,
                                        const std::vector<std::string>& base) {
    if (path.size() < base.size() + 1) return false;
    for (std::size_t i = 0; i < base.size(); ++i) {
      if (path[i] != base[i]) return false;
    }
    return is_index_path_part(path[base.size()]);
  }

  std::vector<std::string> current_path_for_accounting_;

  result<std::size_t> finish_statement_line(std::string_view statement_name) {
    auto trivia = skip_inline_trivia();
    if (!trivia) return trivia.error_value();
    if (pos_ < source_.size() && source_[pos_] != '\n' &&
        !(source_[pos_] == '\r' && pos_ + 1 < source_.size() && source_[pos_ + 1] == '\n') &&
        source_[pos_] != '#' && source_.compare(pos_, 2, "//") != 0) {
      return positioned<std::size_t>(error_category::unexpected_token, source_, pos_,
                                     "unexpected content after " + std::string(statement_name));
    }
    if (pos_ < source_.size() &&
        (source_[pos_] == '#' || source_.compare(pos_, 2, "//") == 0)) {
      const auto comment_start = pos_;
      while (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') ++pos_;
      const auto comment_end = line_end_at(pos_);
      auto counted = state_.account_comment(comment_end - comment_start, comment_start);
      if (!counted) return counted.error_value();
    }
    return line_end_at(pos_);
  }

  result<void> parse_section() {
    const auto start = pos_++;
    auto trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    auto path = parse_path();
    if (!path) return path.error_value();
    current_path_for_accounting_ = path.value();
    auto keys_counted = account_path_keys();
    if (!keys_counted) return keys_counted;
    trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    if (pos_ >= source_.size() || source_[pos_] != ']') {
      return positioned_void(error_category::unexpected_token, source_, pos_,
                             "expected closing section bracket");
    }
    ++pos_;
    auto line_end = finish_statement_line("section");
    if (!line_end) return line_end.error_value();
    result<void> status;
    std::vector<std::string> selected;
    auto* table = state_.mutable_cfx_table_at(
        path.value(), path_offset(0, start + 1), status, &selected, &path_offsets_);
    if (!status) return status;
    (void)table;
    state_.open_tables[path_key(selected)] = true;
    declaration record;
    record.offset = path_offset(0, start + 1);
    record.statement_start = start;
    record.line_start = line_start(start);
    record.line_end = line_end.value();
    record.path = selected;
    record.section = true;
    fill_array_metadata(record);
    state_.declarations.try_emplace(path_key(record.path), record);
    state_.output.mark_open_table(path_key(record.path));
    if (state_.syntax != nullptr) state_.add_syntax_record(record);
    const bool keep_scope = array_scope_.has_value() &&
                            path_contains_array_scope(selected, array_scope_->base);
    if (!keep_scope) array_scope_.reset();
    current_section_ = std::move(selected);
    pos_ = line_end.value();
    return {};
  }

  result<void> parse_array_section() {
    const auto start = pos_;
    pos_ += 2;
    auto trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    auto path = parse_path();
    if (!path) return path.error_value();
    current_path_for_accounting_ = path.value();
    auto keys_counted = account_path_keys();
    if (!keys_counted) return keys_counted;
    trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    if (pos_ >= source_.size() || source_[pos_] != ']') {
      return positioned_void(error_category::unexpected_token, source_, pos_,
                             "expected closing array-section bracket");
    }
    ++pos_;
    trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    if (pos_ >= source_.size() || source_[pos_] != ']') {
      return positioned_void(error_category::unexpected_token, source_, pos_,
                             "expected closing array-section bracket");
    }
    ++pos_;
    auto line_end = finish_statement_line("array section");
    if (!line_end) return line_end.error_value();

    std::vector<std::string> parent_path(path.value().begin(), path.value().end() - 1);
    result<void> status;
    std::vector<std::string> resolved_parent;
    const std::vector<std::size_t> parent_offsets(path_offsets_.begin(),
                                                  path_offsets_.end() - 1);
    auto* parent = state_.mutable_cfx_table_at(
        parent_path, path_offset(0, start + 2), status, &resolved_parent,
        &parent_offsets);
    if (!status) return status;
    if (static_cast<std::int64_t>(resolved_parent.size() + 1) >
        state_.resource_limits.nesting_depth) {
      return positioned_void(error_category::resource_limit, source_,
                             path_offset(path.value().size() - 1, start + 2),
                             "nesting depth exceeds limit");
    }
    auto* entries = parent->mutable_table_entries();
    const auto& leaf = path.value().back();
    std::vector<std::string> base = resolved_parent;
    base.push_back(leaf);
    if (static_cast<std::int64_t>(base.size() + 1) >
        state_.resource_limits.nesting_depth) {
      return positioned_void(error_category::resource_limit, source_,
                             path_offset(path.value().size() - 1, start + 2),
                             "nesting depth exceeds limit");
    }
    const auto base_key = path_key(base);
    auto found = entries->find(leaf);
    if (found == entries->end()) {
      status = state_.account_value(path_offset(path.value().size() - 1, start + 2));
      if (!status) return status;
      status = state_.account_entry(path_offset(path.value().size() - 1, start + 2));
      if (!status) return status;
      (*entries)[leaf] = value::array({});
      state_.open_arrays[base_key] = true;
      found = entries->find(leaf);
    } else {
      const auto open = state_.open_arrays.find(base_key);
      if (found->second.kind() != value_kind::array || open == state_.open_arrays.end() ||
          !open->second) {
        const auto prior = state_.declarations.find(base_key);
        error failure{error_category::duplicate_or_conflicting_section,
                       make_position(source_, path_offset(0, start + 2)),
                      std::nullopt, {}, "array section conflicts with an existing value"};
        if (prior != state_.declarations.end()) {
          failure.first_position = make_position(source_, prior->second.offset);
        }
        return failure;
      }
    }
    auto* array = found->second.mutable_array_elements();
    if (array == nullptr) {
      return positioned_void(error_category::scalar_table_conflict, source_,
                              path_offset(0, start + 2),
                             "array section path is not an array");
    }
    status = state_.account_value(path_offset(0, start + 2));
    if (!status) return status;
    status = state_.account_array_element(array->size(), path_offset(0, start + 2));
    if (!status) return status;
    const auto index = array->size();
    array->push_back(value::table({}));
    std::vector<std::string> entry_path = base;
    entry_path.push_back(make_index_path_part(index));
    state_.open_tables[path_key(entry_path)] = true;

    declaration header;
    header.offset = path_offset(0, start + 2);
    header.statement_start = start;
    header.line_start = line_start(start);
    header.line_end = line_end.value();
    header.path = base;
    header.section = true;
    header.array_section = true;
    header.array_base = base;
    header.array_entry_path = entry_path;
    header.array_index = index;
    state_.declarations.try_emplace(path_key(base), header);
    state_.declarations.try_emplace(path_key(entry_path), header);
    if (path_key(path.value()) != base_key) {
      state_.declarations.try_emplace(path_key(path.value()), header);
    }
    state_.output.mark_open_table(path_key(entry_path));
    if (state_.syntax != nullptr) state_.add_syntax_record(header);
    current_section_ = entry_path;
    array_scope_ = array_scope{base, entry_path, index};
    pos_ = line_end.value();
    return {};
  }

  result<void> parse_array_separator() {
    const auto start = pos_;
    if (!array_scope_.has_value()) {
      return positioned_void(error_category::unexpected_token, source_, start,
                             "array entry separator is outside an array section");
    }
    pos_ += 3;
    result<void> status;
    auto* array_value = state_.mutable_cfx_value_at(array_scope_->base, start, status);
    if (!status) return status;
    auto* array = array_value == nullptr ? nullptr : array_value->mutable_array_elements();
    if (array == nullptr) {
      return positioned_void(error_category::scalar_table_conflict, source_, start,
                             "array entry separator does not identify an array");
    }
    status = state_.account_value(start);
    if (!status) return status;
    status = state_.account_array_element(array->size(), start);
    if (!status) return status;
    const auto index = array->size();
    array->push_back(value::table({}));
    std::vector<std::string> entry_path = array_scope_->base;
    entry_path.push_back(make_index_path_part(index));
    state_.open_tables[path_key(entry_path)] = true;
    auto line_end = finish_statement_line("array entry separator");
    if (!line_end) return line_end.error_value();
    declaration record;
    record.offset = start;
    record.statement_start = start;
    record.line_start = line_start(start);
    record.line_end = line_end.value();
    record.path = entry_path;
    record.section = true;
    record.array_separator = true;
    record.array_base = array_scope_->base;
    record.array_entry_path = entry_path;
    record.array_index = index;
    state_.declarations.try_emplace(path_key(entry_path), record);
    if (state_.syntax != nullptr) state_.add_syntax_record(record);
    current_section_ = entry_path;
    array_scope_->entry_path = entry_path;
    array_scope_->index = index;
    pos_ = line_end.value();
    return {};
  }

  std::size_t line_start(std::size_t offset) const noexcept {
    while (offset > 0 && source_[offset - 1] != '\n') --offset;
    return offset;
  }
  std::size_t line_end_at(std::size_t offset) const noexcept {
    std::size_t end = offset;
    while (end < source_.size() && source_[end] != '\n' && source_[end] != '\r') ++end;
    if (end < source_.size() && source_[end] == '\r') ++end;
    if (end < source_.size() && source_[end] == '\n') ++end;
    return end;
  }

  result<value> parse_value(std::size_t depth) {
    auto trivia = skip_full_trivia();
    if (!trivia) return trivia.error_value();
    const auto start = pos_;
    if (start >= source_.size()) {
      return positioned<value>(error_category::unexpected_token, source_, start, "expected value");
    }
    if (source_[start] == '"') {
      const bool multiline = source_.compare(start, 3, "\"\"\"") == 0;
      auto text = decode_quoted(source_, start, true, multiline);
      if (!text) return text.error_value();
      pos_ = find_string_end(start, multiline);
      auto counted = state_.account_string(text.value(), start);
      if (!counted) return counted.error_value();
      counted = state_.account_value(start);
      if (!counted) return counted.error_value();
      return value(std::move(text.value()));
    }
    if (source_.compare(start, 4, "true") == 0 &&
        (start + 4 == source_.size() || !is_bare_char(source_[start + 4]))) {
      pos_ += 4;
      auto counted = state_.account_value(start);
      if (!counted) return counted.error_value();
      return value(true);
    }
    if (source_.compare(start, 5, "false") == 0 &&
        (start + 5 == source_.size() || !is_bare_char(source_[start + 5]))) {
      pos_ += 5;
      auto counted = state_.account_value(start);
      if (!counted) return counted.error_value();
      return value(false);
    }
    if (source_.compare(start, 4, "null") == 0 &&
        (start + 4 == source_.size() || !is_bare_char(source_[start + 4]))) {
      pos_ += 4;
      auto counted = state_.account_value(start);
      if (!counted) return counted.error_value();
      return value(null_value{});
    }
    if (source_[start] == '[') return parse_array(depth + 1);
    if (source_[start] == '{') return parse_inline_table(depth + 1);
    if (source_.compare(start, 3, "---") == 0) {
      std::size_t bare_end = start + 3;
      while (bare_end < source_.size() && is_bare_char(source_[bare_end])) ++bare_end;
      if (bare_end == start + 3) {
        return positioned<value>(error_category::unexpected_token, source_, start,
                                "array entry separator is not a value");
      }
    }
    const std::size_t token_end = source_.find_first_of(" \t\r\n,]}#", start);
    const std::size_t actual_token_end = token_end == std::string_view::npos ? source_.size() : token_end;
    const auto token = source_.substr(start, actual_token_end - start);
    if (token == "NaN" || token == "nan" || token == "+NaN" || token == "+nan" ||
        token == "Inf" || token == "inf" || token == "+Inf" || token == "+inf" ||
        token == "Infinity" || token == "infinity" || token == "-Inf" || token == "-inf" ||
        token == "+Infinity" || token == "+infinity" ||
        token == "-Infinity" || token == "-infinity") {
      return positioned<value>(error_category::non_finite_float, source_, start,
                               "non-finite float is not a value");
    }
    if (source_[start] == '+' || source_[start] == '.' || source_[start] == '-' ||
        is_digit(source_[start])) {
      std::size_t end = start;
      while (end < source_.size() &&
             (is_digit(source_[end]) || source_[end] == '.' || source_[end] == 'e' ||
              source_[end] == 'E' || source_[end] == '+' || source_[end] == '-')) {
        ++end;
      }
      const std::string candidate(source_.substr(start, end - start));
      if (candidate.size() > 256) {
        return positioned<value>(error_category::unsupported_representation, source_, start,
                                 "numeric representation is too long");
      }
      pos_ = end;
      auto parsed = parse_number(candidate, start);
      if (!parsed) return parsed;
      auto counted = state_.account_value(start);
      if (!counted) return counted.error_value();
      return parsed;
    }
    return positioned<value>(error_category::unexpected_token, source_, start, "expected value");
  }

  result<value> parse_number(std::string_view text, std::size_t offset) {
    if (text.empty() || text.front() == '+' || text.front() == '.' || text.back() == '.') {
      return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
    }
    const bool floating = text.find_first_of(".eE") != std::string_view::npos;
    if (!floating) {
      std::size_t start = text.front() == '-' ? 1 : 0;
      if (start == text.size() || (text.size() - start > 1 && text[start] == '0')) {
        return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
      }
      for (std::size_t i = start; i < text.size(); ++i) {
        if (!is_digit(text[i])) {
          return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
        }
      }
      std::int64_t output{};
      const auto parsed = std::from_chars(text.data(), text.data() + text.size(), output);
      if (parsed.ec != std::errc{} || parsed.ptr != text.data() + text.size()) {
        return positioned<value>(error_category::integer_overflow, source_, offset,
                                "integer overflows signed 64-bit range");
      }
      return value(output);
    }
    // Validate the decimal grammar before conversion.
    std::size_t cursor = text.front() == '-' ? 1 : 0;
    const auto integer_start = cursor;
    while (cursor < text.size() && is_digit(text[cursor])) ++cursor;
    if (cursor == integer_start ||
        (cursor - integer_start > 1 && text[integer_start] == '0')) {
      return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
    }
    if (cursor < text.size() && text[cursor] == '.') {
      ++cursor;
      const auto fraction = cursor;
      while (cursor < text.size() && is_digit(text[cursor])) ++cursor;
      if (cursor == fraction) {
        return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
      }
    }
    if (cursor < text.size() && (text[cursor] == 'e' || text[cursor] == 'E')) {
      ++cursor;
      if (cursor < text.size() && (text[cursor] == '+' || text[cursor] == '-')) ++cursor;
      const auto exponent = cursor;
      while (cursor < text.size() && is_digit(text[cursor])) ++cursor;
      if (cursor == exponent) {
        return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
      }
    }
    if (cursor != text.size()) {
      return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
    }
    double output{};
    const auto exponent_marker = text.find_first_of("eE");
    const auto mantissa = text.substr(0, exponent_marker);
    const bool nonzero = mantissa.find_first_of("123456789") != std::string_view::npos;
#ifdef __APPLE__
    // Apple libc++ lacks the floating-point from_chars overload.
    const std::string terminated(text);
    const locale_t locale = newlocale(LC_NUMERIC_MASK, "C", nullptr);
    if (!locale) {
      return positioned<value>(error_category::invalid_number, source_, offset,
                               "cannot create numeric locale");
    }
    char* end = nullptr;
    output = strtod_l(terminated.c_str(), &end, locale);
    freelocale(locale);
    if (end != terminated.c_str() + terminated.size()) {
      return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
    }
    if (!std::isfinite(output)) {
      return positioned<value>(error_category::non_finite_float, source_, offset,
                               "float is not representable");
    }
#else
    const auto parsed = std::from_chars(text.data(), text.data() + text.size(), output,
                                         std::chars_format::general);
    if (parsed.ec == std::errc::result_out_of_range || !std::isfinite(output)) {
      int exponent10 = 0;
      if (exponent_marker != std::string_view::npos) {
        (void)std::from_chars(text.data() + exponent_marker + 1,
                              text.data() + text.size(), exponent10);
      } else {
        const auto dot = text.find('.');
        const auto begin = text.front() == '-' ? 1U : 0U;
        const auto integer_digits = dot == std::string_view::npos ? text.size() - begin : dot - begin;
        std::size_t significant = begin;
        while (significant < text.size() && (text[significant] == '0' || text[significant] == '.')) ++significant;
        if (significant < text.size()) {
          exponent10 = static_cast<int>(integer_digits) -
                       static_cast<int>(significant - begin) - 1;
        }
      }
      return positioned<value>(nonzero && exponent10 < -323
                                   ? error_category::float_underflow
                                   : error_category::non_finite_float,
                               source_, offset, "float is not representable");
    }
    if (parsed.ec != std::errc{} || parsed.ptr != text.data() + text.size()) {
      return positioned<value>(error_category::invalid_number, source_, offset, "invalid number");
    }
#endif
    if (nonzero && output == 0.0) {
      return positioned<value>(error_category::float_underflow, source_, offset,
                              "float underflows binary64");
    }
    return value(output);
  }

  result<value> parse_array(std::size_t depth) {
    const auto open = pos_++;
    if (static_cast<std::int64_t>(depth) > state_.resource_limits.nesting_depth) {
      return positioned<value>(error_category::resource_limit, source_, open,
                              "nesting depth exceeds limit");
    }
    auto counted = state_.account_value(open);
    if (!counted) return counted.error_value();
    std::vector<value> items;
    auto trivia = skip_full_trivia();
    if (!trivia) return trivia.error_value();
    if (pos_ < source_.size() && source_[pos_] == ']') {
      ++pos_;
      return value::array(std::move(items));
    }
    while (true) {
      const auto element_offset = pos_;
      auto item = parse_value(depth);
      if (!item) return item;
      auto element_counted = state_.account_array_element(items.size(), element_offset);
      if (!element_counted) return element_counted.error_value();
      items.push_back(std::move(item.value()));
       trivia = skip_full_trivia();
       if (!trivia) return trivia.error_value();
      if (pos_ < source_.size() && source_[pos_] == ',') {
        ++pos_;
         trivia = skip_full_trivia();
         if (!trivia) return trivia.error_value();
        if (pos_ < source_.size() && source_[pos_] == ']') {
          ++pos_;
          return value::array(std::move(items));
        }
        continue;
      }
      if (pos_ < source_.size() && source_[pos_] == ']') {
        ++pos_;
        return value::array(std::move(items));
      }
      return positioned<value>(error_category::unexpected_token, source_, pos_,
                              "expected comma or closing array bracket");
    }
  }

  result<value> parse_inline_table(std::size_t depth) {
    const auto open = pos_++;
    if (static_cast<std::int64_t>(depth) > state_.resource_limits.nesting_depth) {
      return positioned<value>(error_category::resource_limit, source_, open,
                              "nesting depth exceeds limit");
    }
    auto counted = state_.account_value(open);
    if (!counted) return counted.error_value();
    std::map<std::string, value> entries;
    auto trivia = skip_full_trivia();
    if (!trivia) return trivia.error_value();
    if (pos_ < source_.size() && source_[pos_] == '}') {
      ++pos_;
      return value::table(std::move(entries));
    }
    while (true) {
      const auto key_offset = pos_;
      auto key = parse_key();
      if (!key) return key.error_value();
      auto key_counted = state_.account_key(key.value(), key_offset);
      if (!key_counted) return key_counted.error_value();
       trivia = skip_inline_trivia();
       if (!trivia) return trivia.error_value();
      if (pos_ >= source_.size() || source_[pos_] != '=') {
        return positioned<value>(error_category::unexpected_token, source_, pos_,
                                "expected equals in inline table");
      }
      ++pos_;
      auto item = parse_value(depth);
      if (!item) return item;
      if (entries.contains(key.value())) {
        return positioned<value>(error_category::duplicate_key, source_, key_offset,
                                "duplicate inline-table key");
      }
      if (static_cast<std::int64_t>(state_.table_entries) >= state_.resource_limits.table_entries) {
        return positioned<value>(error_category::resource_limit, source_, key_offset,
                                "table entries exceed limit");
      }
      ++state_.table_entries;
      entries.emplace(std::move(key.value()), std::move(item.value()));
       trivia = skip_full_trivia();
       if (!trivia) return trivia.error_value();
      if (pos_ < source_.size() && source_[pos_] == ',') {
        ++pos_;
         trivia = skip_full_trivia();
         if (!trivia) return trivia.error_value();
        if (pos_ < source_.size() && source_[pos_] == '}') {
          ++pos_;
          return value::table(std::move(entries));
        }
        continue;
      }
      if (pos_ < source_.size() && source_[pos_] == '}') {
        ++pos_;
        return value::table(std::move(entries));
      }
      return positioned<value>(error_category::unexpected_token, source_, pos_,
                              "expected comma or closing inline table brace");
    }
  }

  result<void> parse_assignment() {
    const auto start = pos_;
    auto path = parse_path();
    if (!path) return path.error_value();
    current_path_for_accounting_ = path.value();
    auto keys_counted = account_path_keys();
    if (!keys_counted) return keys_counted;
    std::vector<std::string> full = current_section_;
    full.insert(full.end(), path.value().begin(), path.value().end());
    const std::size_t key_end = pos_;
    auto trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    std::string assertion;
    std::size_t assertion_offset = start;
    std::size_t assertion_start = key_end;
    std::size_t assertion_end = key_end;
    if (pos_ < source_.size() && source_[pos_] == ':') {
      ++pos_;
      trivia = skip_inline_trivia();
      if (!trivia) return trivia;
      const auto assertion_name_start = pos_;
      assertion_offset = assertion_name_start;
      while (pos_ < source_.size() && is_ascii_letter(source_[pos_])) ++pos_;
      if (pos_ == assertion_name_start) {
        return positioned_void(error_category::unexpected_token, source_, pos_,
                               "expected type assertion name");
      }
      assertion = lower_ascii(std::string(source_.substr(assertion_name_start, pos_ - assertion_name_start)));
      assertion_start = key_end;
      while (assertion_start < assertion_name_start && source_[assertion_start] != ':') ++assertion_start;
      assertion_end = pos_;
      if (!known_assertion(assertion)) {
        return positioned_void(error_category::unknown_type_assertion, source_, assertion_name_start,
                               "unknown type assertion");
      }
    }
    trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    if (pos_ >= source_.size() || source_[pos_] != '=') {
      return positioned_void(error_category::unexpected_token, source_, pos_, "expected equals");
    }
    const std::size_t equals = pos_++;
    auto item = parse_value(full.size() - 1);
    if (!item) return item.error_value();
    if (!assertion.empty() && !assertion_accepts(assertion, item.value())) {
      return positioned_void(error_category::type_assertion_mismatch, source_,
                             assertion_offset, "type assertion does not accept value");
    }
    const auto value_start = value_start_for(start);
    const auto value_end = pos_;
    trivia = skip_inline_trivia();
    if (!trivia) return trivia;
    if (pos_ < source_.size() && source_[pos_] == '#') {
      const auto comment_start = pos_;
      while (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') ++pos_;
      auto counted = state_.account_comment(line_end_at(pos_) - comment_start, comment_start);
      if (!counted) return counted;
    } else if (pos_ < source_.size() && source_.compare(pos_, 2, "//") == 0) {
      const auto comment_start = pos_;
      while (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') ++pos_;
      auto counted = state_.account_comment(line_end_at(pos_) - comment_start, comment_start);
      if (!counted) return counted;
    } else if (pos_ < source_.size() && source_[pos_] != '\n' && source_[pos_] != '\r') {
      return positioned_void(error_category::unexpected_token, source_, pos_,
                             "statement must end at a line ending");
    }
    const auto line_end = line_end_at(pos_);
    auto installed = state_.install(full, std::move(item.value()), start, line_start(start),
                                    line_end, value_start, value_end, assertion,
                                    key_end, equals, assertion_start, assertion_end,
                                    path_offset(path.value().size() - 1, start));
    if (!installed) return installed;
    pos_ = line_end;
    return {};
  }

  std::size_t value_start_for(std::size_t start) const noexcept {
    std::size_t p = start;
    while (p < source_.size() && source_[p] != '=') ++p;
    if (p < source_.size()) ++p;
    while (p < source_.size() && is_hspace(source_[p])) ++p;
    return p;
  }
};

struct line_parser {
  parse_state& state;
  std::vector<std::string> section;

  result<void> run() {
    for (const auto& line : physical_lines(state.source)) {
      auto status = parse_line(line);
      if (!status) return status;
    }
    return {};
  }

  result<void> parse_line(const physical_line& line) {
    auto source = state.source;
    std::size_t first = line.start;
    while (first < line.content_end && is_hspace(source[first])) ++first;
    if (first == line.content_end) return {};
    const bool full_comment = source[first] == '#' ||
                              (state.language == mode::ini && source[first] == ';');
    if (full_comment) {
      return state.account_comment(line.end - first, first);
    }
    if (source[first] == '[') return parse_section(line, first);
    return parse_assignment(line, first);
  }

  result<void> parse_section(const physical_line& line, std::size_t first) {
    auto source = state.source;
    std::size_t pos = first + 1;
    while (pos < line.content_end && is_hspace(source[pos])) ++pos;
    const std::size_t key_start = pos;
    if (pos >= line.content_end || !is_bare_start(source[pos])) {
      return positioned_void(error_category::invalid_key, source, pos, "invalid section key");
    }
    ++pos;
    while (pos < line.content_end && is_bare_char(source[pos])) ++pos;
    const std::string key(source.substr(key_start, pos - key_start));
    while (pos < line.content_end && is_hspace(source[pos])) ++pos;
    if (pos < line.content_end && source[pos] == '.') {
      return positioned_void(error_category::invalid_key, source, pos, "dotted section is invalid");
    }
    if (pos >= line.content_end || source[pos] != ']') {
      return positioned_void(error_category::unexpected_token, source, pos, "expected closing bracket");
    }
    ++pos;
    const std::size_t close_end = pos;
    while (pos < line.content_end && is_hspace(source[pos])) ++pos;
    const bool comment = pos == line.content_end ||
                         (pos > close_end && (source[pos] == '#' ||
                          (state.language == mode::ini && source[pos] == ';')));
    if (!comment) {
      return positioned_void(error_category::unexpected_token, source, pos,
                             "unexpected section content");
    }
    if (pos < line.content_end) {
      auto counted = state.account_comment(line.end - pos, pos);
      if (!counted) return counted;
    }
    const std::vector<std::string> path{key};
    result<void> status;
    auto* table = state.mutable_table_at(path, key_start, true, status);
    if (!status) return status;
    (void)table;
    state.open_tables[path_key(path)] = true;
    declaration record;
    record.offset = key_start;
    record.statement_start = first;
    record.line_start = line.start;
    record.line_end = line.end;
    record.path = path;
    record.section = true;
    state.declarations.try_emplace(path_key(path), record);
    state.output.mark_open_table(path_key(path));
    if (state.syntax != nullptr) state.add_syntax_record(record);
    section = path;
    return {};
  }

  result<void> parse_assignment(const physical_line& line, std::size_t first) {
    auto source = state.source;
    if (!is_bare_start(source[first])) {
      return positioned_void(error_category::invalid_key, source, first, "invalid assignment key");
    }
    std::size_t pos = first + 1;
    while (pos < line.content_end && is_bare_char(source[pos])) ++pos;
    const std::string key(source.substr(first, pos - first));
    while (pos < line.content_end && is_hspace(source[pos])) ++pos;
    if (pos >= line.content_end || source[pos] != '=') {
      if (pos < line.content_end && source[pos] == ':') {
        return positioned_void(error_category::unexpected_token, source, pos,
                               "assignments use equals");
      }
      if (state.language == mode::ini && first > line.start) {
        return positioned_void(error_category::unexpected_token, source, first,
                               "indented continuation line");
      }
      return positioned_void(error_category::unexpected_token, source, pos, "expected equals");
    }
    ++pos;
    const std::size_t value_base = pos;
    std::size_t value_start = value_base;
    while (value_start < line.content_end && is_hspace(source[value_start])) ++value_start;
    std::size_t value_end = line.content_end;
    std::size_t comment = line.content_end;
    if (state.language == mode::conf) {
      for (std::size_t i = value_base; i < line.content_end; ++i) {
        if (source[i] == '#' && i > value_base && is_hspace(source[i - 1])) {
          comment = i;
          break;
        }
      }
      value_end = comment;
      while (value_end > value_base && is_hspace(source[value_end - 1])) --value_end;
      value_start = value_base;
      while (value_start < value_end && is_hspace(source[value_start])) ++value_start;
      for (std::size_t i = value_start; i < value_end;) {
        char32_t cp{};
        std::size_t width{};
        if (!decode_utf8(source, i, cp, width)) {
          return positioned_void(error_category::invalid_utf8, source, i, "invalid UTF-8 encoding");
        }
        if (is_control(cp)) {
          return positioned_void(error_category::unexpected_token, source, i,
                                 "control character in raw value");
        }
        i += width;
      }
      std::string text(source.substr(value_start, value_end - value_start));
      auto value_counted = state.account_value(first);
      if (!value_counted) return value_counted;
      auto string_counted = state.account_string(text, value_start);
      if (!string_counted) return string_counted;
      if (comment < line.content_end) {
        auto counted = state.account_comment(line.end - comment, comment);
        if (!counted) return counted;
      }
      auto installed = state.install(append_path(section, key), value(std::move(text)), first,
                                     line.start, line.end, value_start, value_end);
      if (!installed) return installed;
      return {};
    }
    // INI dispatches to a quoted value when the first non-space scalar is a quote.
    std::string text;
    if (value_start < line.content_end && source[value_start] == '"') {
      auto decoded = parse_ini_quoted(value_start, line.content_end);
      if (!decoded) return decoded.error_value();
      text = std::move(decoded.value().first);
      value_end = decoded.value().second;
      std::size_t after = value_end;
      while (after < line.content_end && is_hspace(source[after])) ++after;
      if (after < line.content_end &&
          ((source[after] != '#' && source[after] != ';') || after == value_end)) {
        return positioned_void(error_category::invalid_string, source, after,
                               "content follows quoted value");
      }
      comment = after;
    } else {
      comment = line.content_end;
      for (std::size_t i = value_base; i < line.content_end; ++i) {
        if ((source[i] == '#' || source[i] == ';') && i > value_base && is_hspace(source[i - 1])) {
          comment = i;
          break;
        }
      }
      value_end = comment;
      text = trim_hspace(source.substr(value_base, value_end - value_base));
      value_start = value_base;
      while (value_start < value_end && is_hspace(source[value_start])) ++value_start;
    }
    for (std::size_t i = value_start; i < value_end;) {
      char32_t cp{}; std::size_t width{};
      if (!decode_utf8(source, i, cp, width)) {
        return positioned_void(error_category::invalid_utf8, source, i, "invalid UTF-8 encoding");
      }
      if (is_control(cp)) {
        return positioned_void(error_category::invalid_string, source, i,
                               "control character in raw value");
      }
      i += width;
    }
    auto value_counted = state.account_value(first);
    if (!value_counted) return value_counted;
    auto string_counted = state.account_string(text, value_start);
    if (!string_counted) return string_counted;
    if (comment < line.content_end) {
      auto counted = state.account_comment(line.end - comment, comment);
      if (!counted) return counted;
    }
    auto installed = state.install(append_path(section, key), value(std::move(text)), first,
                                   line.start, line.end, value_start, value_end);
    if (!installed) return installed;
    return {};
  }

  std::vector<std::string> append_path(const std::vector<std::string>& prefix,
                                       const std::string& leaf) const {
    auto result = prefix;
    result.push_back(leaf);
    return result;
  }

  result<std::pair<std::string, std::size_t>> parse_ini_quoted(std::size_t start,
                                                                std::size_t end) {
    std::size_t pos = start + 1;
    std::string body;
    while (pos < end) {
      if (state.source[pos] == '"') return std::make_pair(std::move(body), pos + 1);
      if (state.source[pos] == '\n' || state.source[pos] == '\r') {
        return positioned<std::pair<std::string, std::size_t>>(error_category::invalid_string,
                                                                state.source, pos,
                                                                "line ending in quoted value");
      }
      if (state.source[pos] == '\\') {
        const auto escape = pos++;
        if (pos >= end) return positioned<std::pair<std::string, std::size_t>>(
            error_category::invalid_escape, state.source, escape, "trailing escape");
        const char escaped = state.source[pos++];
        if (escaped == '\\' || escaped == '"') body.push_back(escaped);
        else if (escaped == 'n') body.push_back('\n');
        else if (escaped == 'r') body.push_back('\r');
        else if (escaped == 't') body.push_back('\t');
        else if (escaped == 'u') {
          if (pos + 4 > end) return positioned<std::pair<std::string, std::size_t>>(
              error_category::invalid_escape, state.source, escape, "incomplete Unicode escape");
          std::uint32_t unit = 0;
          for (std::size_t i = 0; i < 4; ++i) {
            const char c = state.source[pos + i];
            const int digit = c >= '0' && c <= '9' ? c - '0' : c >= 'a' && c <= 'f' ? c - 'a' + 10 :
                              c >= 'A' && c <= 'F' ? c - 'A' + 10 : -1;
            if (digit < 0) return positioned<std::pair<std::string, std::size_t>>(
                error_category::invalid_escape, state.source, escape, "invalid Unicode escape");
            unit = (unit << 4) | static_cast<std::uint32_t>(digit);
          }
          pos += 4;
          if (unit >= 0xd800 && unit <= 0xdbff) {
            if (pos + 6 > end || state.source[pos] != '\\' || state.source[pos + 1] != 'u') {
              return positioned<std::pair<std::string, std::size_t>>(
                  error_category::invalid_escape, state.source, escape, "unpaired high surrogate");
            }
            std::uint32_t low = 0;
            for (std::size_t i = 0; i < 4; ++i) {
              const char c = state.source[pos + 2 + i];
              const int digit = c >= '0' && c <= '9' ? c - '0' : c >= 'a' && c <= 'f' ? c - 'a' + 10 :
                                c >= 'A' && c <= 'F' ? c - 'A' + 10 : -1;
              if (digit < 0) return positioned<std::pair<std::string, std::size_t>>(
                  error_category::invalid_escape, state.source, escape, "invalid low surrogate");
              low = (low << 4) | static_cast<std::uint32_t>(digit);
            }
            if (low < 0xdc00 || low > 0xdfff) return positioned<std::pair<std::string, std::size_t>>(
                error_category::invalid_escape, state.source, escape, "invalid low surrogate");
            unit = 0x10000 + ((unit - 0xd800) << 10) + (low - 0xdc00);
            pos += 6;
          } else if (unit >= 0xdc00 && unit <= 0xdfff) {
            return positioned<std::pair<std::string, std::size_t>>(
                error_category::invalid_escape, state.source, escape, "unpaired low surrogate");
          }
          if (unit < 0x80) body.push_back(static_cast<char>(unit));
          else if (unit < 0x800) {
            body.push_back(static_cast<char>(0xc0 | (unit >> 6)));
            body.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
          } else if (unit < 0x10000) {
            body.push_back(static_cast<char>(0xe0 | (unit >> 12)));
            body.push_back(static_cast<char>(0x80 | ((unit >> 6) & 0x3f)));
            body.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
          } else {
            body.push_back(static_cast<char>(0xf0 | (unit >> 18)));
            body.push_back(static_cast<char>(0x80 | ((unit >> 12) & 0x3f)));
            body.push_back(static_cast<char>(0x80 | ((unit >> 6) & 0x3f)));
            body.push_back(static_cast<char>(0x80 | (unit & 0x3f)));
          }
        } else {
          return positioned<std::pair<std::string, std::size_t>>(
              error_category::invalid_escape, state.source, escape, "invalid escape");
        }
        continue;
      }
      char32_t cp{};
      std::size_t width{};
      if (!decode_utf8(state.source, pos, cp, width)) return positioned<std::pair<std::string, std::size_t>>(
          error_category::invalid_utf8, state.source, pos, "invalid UTF-8 encoding");
      if (is_control(cp)) return positioned<std::pair<std::string, std::size_t>>(
          error_category::invalid_string, state.source, pos, "control character in quoted value");
      body.append(state.source.substr(pos, width));
      pos += width;
    }
    return positioned<std::pair<std::string, std::size_t>>(error_category::invalid_string,
                                                            state.source, start,
                                                            "unterminated quoted value");
  }
};

}  // namespace

// value ---------------------------------------------------------------------

const char* value_kind_name(value_kind kind) noexcept {
  switch (kind) {
    case value_kind::string: return "string";
    case value_kind::integer: return "integer";
    case value_kind::floating: return "float";
    case value_kind::boolean: return "boolean";
    case value_kind::null: return "null";
    case value_kind::array: return "array";
    case value_kind::table: return "table";
  }
  return "unknown";
}

value::value() : data_(null_value{}) {}
value::value(const value& other) {
  switch (other.kind()) {
    case value_kind::string: data_ = *other.string_value(); break;
    case value_kind::integer: data_ = *other.integer_value(); break;
    case value_kind::floating: data_ = *other.floating_value(); break;
    case value_kind::boolean: data_ = *other.boolean_value(); break;
    case value_kind::null: data_ = null_value{}; break;
    case value_kind::array: data_ = std::make_shared<array_value>(array_value{*other.array_elements()}); break;
    case value_kind::table: data_ = std::make_shared<table_value>(table_value{*other.table_entries()}); break;
  }
}
value& value::operator=(const value& other) {
  if (this != &other) {
    value copy(other);
    data_ = std::move(copy.data_);
  }
  return *this;
}
value::value(std::string text) : data_(std::move(text)) {}
value::value(const char* text) : data_(std::string(text == nullptr ? "" : text)) {}
value::value(std::int64_t integer) : data_(integer) {}
value::value(double floating) : data_(floating) {}
value::value(bool boolean) : data_(boolean) {}
value::value(null_value item) : data_(item) {}
value value::array(std::vector<value> elements) {
  value result;
  result.data_ = std::make_shared<array_value>(array_value{std::move(elements)});
  return result;
}
value value::table(std::map<std::string, value> entries) {
  value result;
  result.data_ = std::make_shared<table_value>(table_value{std::move(entries)});
  return result;
}
value_kind value::kind() const noexcept {
  switch (data_.index()) {
    case 0: return value_kind::string;
    case 1: return value_kind::integer;
    case 2: return value_kind::floating;
    case 3: return value_kind::boolean;
    case 4: return value_kind::null;
    case 5: return value_kind::array;
    default: return value_kind::table;
  }
}
const std::string* value::string_value() const noexcept { return std::get_if<std::string>(&data_); }
const std::int64_t* value::integer_value() const noexcept { return std::get_if<std::int64_t>(&data_); }
const double* value::floating_value() const noexcept { return std::get_if<double>(&data_); }
const bool* value::boolean_value() const noexcept { return std::get_if<bool>(&data_); }
const std::vector<value>* value::array_elements() const noexcept {
  const auto* pointer = std::get_if<array_ptr>(&data_);
  return pointer == nullptr || !*pointer ? nullptr : &(*pointer)->elements;
}
const std::map<std::string, value>* value::table_entries() const noexcept {
  const auto* pointer = std::get_if<table_ptr>(&data_);
  return pointer == nullptr || !*pointer ? nullptr : &(*pointer)->entries;
}
std::vector<value>* value::mutable_array_elements() noexcept {
  auto* pointer = std::get_if<array_ptr>(&data_);
  return pointer == nullptr || !*pointer ? nullptr : &(*pointer)->elements;
}
std::map<std::string, value>* value::mutable_table_entries() noexcept {
  auto* pointer = std::get_if<table_ptr>(&data_);
  return pointer == nullptr || !*pointer ? nullptr : &(*pointer)->entries;
}

bool value_equal(const value& left, const value& right) noexcept {
  if (left.kind() != right.kind()) return false;
  switch (left.kind()) {
    case value_kind::string: return *left.string_value() == *right.string_value();
    case value_kind::integer: return *left.integer_value() == *right.integer_value();
    case value_kind::floating: {
      std::uint64_t a{}, b{};
      std::memcpy(&a, left.floating_value(), sizeof(a));
      std::memcpy(&b, right.floating_value(), sizeof(b));
      return a == b;
    }
    case value_kind::boolean: return *left.boolean_value() == *right.boolean_value();
    case value_kind::null: return true;
    case value_kind::array: {
      const auto& a = *left.array_elements();
      const auto& b = *right.array_elements();
      if (a.size() != b.size()) return false;
      for (std::size_t i = 0; i < a.size(); ++i) if (!value_equal(a[i], b[i])) return false;
      return true;
    }
    case value_kind::table: {
      const auto& a = *left.table_entries();
      const auto& b = *right.table_entries();
      if (a.size() != b.size()) return false;
      for (const auto& [key, item] : a) {
        const auto found = b.find(key);
        if (found == b.end() || !value_equal(item, found->second)) return false;
      }
      return true;
    }
  }
  return false;
}
bool operator==(const value& left, const value& right) noexcept { return value_equal(left, right); }

value_kind value_view::kind() const noexcept { return owner_ == nullptr ? value_kind::null : owner_->kind(); }
std::string_view value_view::string_value() const noexcept {
  const auto* text = owner_ == nullptr ? nullptr : owner_->string_value();
  return text == nullptr ? std::string_view{} : std::string_view(*text);
}
bool value_view::integer_value(std::int64_t& output) const noexcept {
  if (owner_ == nullptr || owner_->integer_value() == nullptr) return false;
  output = *owner_->integer_value(); return true;
}
bool value_view::floating_value(double& output) const noexcept {
  if (owner_ == nullptr || owner_->floating_value() == nullptr) return false;
  output = *owner_->floating_value(); return true;
}
bool value_view::boolean_value(bool& output) const noexcept {
  if (owner_ == nullptr || owner_->boolean_value() == nullptr) return false;
  output = *owner_->boolean_value(); return true;
}
std::size_t value_view::size() const noexcept {
  if (owner_ == nullptr) return 0;
  if (const auto* array = owner_->array_elements()) return array->size();
  if (const auto* table = owner_->table_entries()) return table->size();
  return 0;
}
value_view value_view::at(std::size_t index) const noexcept {
  const auto* array = owner_ == nullptr ? nullptr : owner_->array_elements();
  return array == nullptr || index >= array->size() ? value_view{} : value_view(&(*array)[index]);
}
value_view value_view::at(std::string_view key) const noexcept {
  const auto* table = owner_ == nullptr ? nullptr : owner_->table_entries();
  if (table == nullptr) return {};
  for (const auto& entry : *table) {
    if (entry.first.size() == key.size() && entry.first.compare(0, entry.first.size(), key.data(), key.size()) == 0) {
      return value_view(&entry.second);
    }
  }
  return {};
}
result<std::int64_t> value_view::as_int64() const {
  if (owner_ != nullptr && owner_->integer_value() != nullptr) return *owner_->integer_value();
  return failure<std::int64_t>(error_category::unsupported_representation,
                               "value is not a signed integer");
}
result<std::uint64_t> value_view::as_uint64() const {
  if (owner_ == nullptr || owner_->integer_value() == nullptr || *owner_->integer_value() < 0) {
    return failure<std::uint64_t>(error_category::unsupported_representation,
                                  "value does not fit an unsigned integer");
  }
  return static_cast<std::uint64_t>(*owner_->integer_value());
}
result<double> value_view::as_double() const {
  if (owner_ != nullptr && owner_->floating_value() != nullptr) return *owner_->floating_value();
  if (owner_ != nullptr && owner_->integer_value() != nullptr) {
    const auto integer = *owner_->integer_value();
    const double result_value = static_cast<double>(integer);
    if (std::isfinite(result_value) && result_value < 9223372036854775808.0 &&
        result_value >= -9223372036854775808.0 &&
        static_cast<std::int64_t>(result_value) == integer) {
      return result_value;
    }
  }
  return failure<double>(error_category::unsupported_representation,
                         "value cannot be converted to an exact double");
}
result<float> value_view::as_float() const {
  if (owner_ == nullptr) return failure<float>(error_category::unsupported_representation, "value is not a float");
  if (owner_->floating_value() != nullptr) {
    const float result_value = static_cast<float>(*owner_->floating_value());
    if (std::isfinite(result_value)) return result_value;
  }
    if (owner_->integer_value() != nullptr) {
    const float result_value = static_cast<float>(*owner_->integer_value());
    if (std::isfinite(result_value) &&
        static_cast<double>(result_value) < 9223372036854775808.0 &&
        static_cast<double>(result_value) >= -9223372036854775808.0 &&
        static_cast<std::int64_t>(result_value) == *owner_->integer_value()) {
      return result_value;
    }
  }
  return failure<float>(error_category::unsupported_representation,
                        "value cannot be converted to a finite exact float");
}

// config ------------------------------------------------------------------

config::config() : root_(value::table({})) {}
config::config(value root) : root_(std::move(root)) {}
value_view config::lookup(std::string_view dotted) const noexcept {
  if (dotted.empty()) return value_view(&root_);
  const auto path = split_path(dotted);
  if (path.empty()) return {};
  return lookup(path);
}
value_view config::lookup(const std::vector<std::string>& path) const noexcept {
  const value* current = &root_;
  for (const auto& component : path) {
    std::size_t index{};
    if (const auto* array = current->array_elements()) {
      if (!parse_index_path_part(component, index) &&
          !parse_decimal_index(component, index)) return {};
      if (index >= array->size()) return {};
      current = &(*array)[index];
      continue;
    }
    const auto* table = current->table_entries();
    if (table == nullptr || is_index_path_part(component)) return {};
    const auto found = table->find(component);
    if (found == table->end()) return {};
    current = &found->second;
  }
  return value_view(current);
}
std::string_view config::assertion(std::string_view dotted) const noexcept {
  for (const auto& entry : assertions_) {
    if (entry.first.size() == dotted.size() &&
        entry.first.compare(0, entry.first.size(), dotted.data(), dotted.size()) == 0) {
      return entry.second;
    }
  }
  return {};
}
void config::set_assertion(std::string path, std::string name) {
  assertions_[std::move(path)] = std::move(name);
}
bool config::equal(const config& other) const noexcept { return config_equal(*this, other); }
bool config::is_open_table(std::string_view key) const noexcept {
  for (const auto& entry : open_tables_) {
    if (entry.first.size() == key.size() &&
        entry.first.compare(0, entry.first.size(), key.data(), key.size()) == 0) {
      return entry.second;
    }
  }
  return false;
}
void config::mark_open_table(std::string key) { open_tables_[std::move(key)] = true; }
bool config_equal(const config& left, const config& right) noexcept {
  return value_equal(left.root_, right.root_) && left.assertions_ == right.assertions_;
}

// errors and options --------------------------------------------------------

const char* error_category_name(error_category category) noexcept {
  switch (category) {
    case error_category::invalid_mode: return "invalid-mode";
    case error_category::invalid_utf8: return "invalid-utf8";
    case error_category::unexpected_token: return "unexpected-token";
    case error_category::invalid_key: return "invalid-key";
    case error_category::invalid_string: return "invalid-string";
    case error_category::invalid_escape: return "invalid-escape";
    case error_category::invalid_number: return "invalid-number";
    case error_category::integer_overflow: return "integer-overflow";
    case error_category::float_underflow: return "float-underflow";
    case error_category::non_finite_float: return "non-finite-float";
    case error_category::duplicate_key: return "duplicate-key";
    case error_category::duplicate_or_conflicting_section: return "duplicate-or-conflicting-section";
    case error_category::scalar_table_conflict: return "scalar-table-conflict";
    case error_category::type_assertion_mismatch: return "type-assertion-mismatch";
    case error_category::unknown_type_assertion: return "unknown-type-assertion";
    case error_category::resource_limit: return "resource-limit";
    case error_category::unsupported_representation: return "unsupported-representation";
    case error_category::io_failure: return "io-failure";
    case error_category::invalid_edit_operation: return "invalid-edit-operation";
    case error_category::abi_misuse: return "abi-misuse";
  }
  return "unknown";
}
const char* mode_name(mode selected) noexcept {
  switch (selected) {
    case mode::auto_detect: return "auto";
    case mode::conf: return "conf";
    case mode::ini: return "ini";
    case mode::cfx: return "cfx";
  }
  return "unknown";
}
mode mode_from_extension(std::string_view filename) noexcept {
  const auto dot = filename.find_last_of('.');
  if (dot == std::string_view::npos) return mode::auto_detect;
  const auto extension = filename.substr(dot);
  const auto matches = [extension](std::string_view expected) {
    return std::equal(extension.begin(), extension.end(), expected.begin(), expected.end(),
                      [](char candidate, char lower) {
                        if (candidate >= 'A' && candidate <= 'Z') {
                          candidate = static_cast<char>(candidate - 'A' + 'a');
                        }
                        return candidate == lower;
                      });
  };
  if (matches(".conf")) return mode::conf;
  if (matches(".ini")) return mode::ini;
  if (matches(".cfx")) return mode::cfx;
  return mode::auto_detect;
}

// syntax implementation -----------------------------------------------------

struct syntax_document::implementation {
  struct node {
    std::uint64_t id{};
    syntax_node_kind kind{syntax_node_kind::document};
    std::size_t statement_start{};
    std::size_t start{};
    std::size_t end{};
    std::string path;
    std::string key;
    std::vector<std::string> components;
    std::size_t value_start{};
    std::size_t value_end{};
    std::size_t key_end{};
    std::size_t equals{};
    std::size_t assertion_start{};
    std::size_t assertion_end{};
    std::vector<std::string> array_base;
    std::vector<std::string> array_entry_path;
    std::size_t array_index{std::numeric_limits<std::size_t>::max()};
    bool removed{false};
  };
  mode language{mode::auto_detect};
  options opts{};
  std::string source;
  config semantic;
  std::vector<node> nodes;
  std::uint64_t next_id{1};
  std::uint64_t revision{};
  std::string filename;
};

void parse_state::add_syntax_record(const declaration& record) {
  if (syntax == nullptr) return;
  syntax_document::implementation::node node;
  node.id = syntax->next_id++;
  node.kind = record.array_section      ? syntax_node_kind::array_section
             : record.array_separator ? syntax_node_kind::array_separator
             : record.section         ? syntax_node_kind::section
                                      : syntax_node_kind::assignment;
  node.statement_start = record.statement_start;
  node.start = record.line_start;
  node.end = record.line_end;
  node.path = dotted_path(record.array_section ? record.array_base : record.path);
  node.key = record.array_separator || record.path.empty() ? std::string{} : record.path.back();
  node.components = record.path;
  node.value_start = record.value_start;
  node.value_end = record.value_end;
  node.key_end = record.key_end;
  node.equals = record.equals;
  node.assertion_start = record.assertion_start;
  node.assertion_end = record.assertion_end;
  node.array_base = record.array_base;
  node.array_entry_path = record.array_entry_path;
  node.array_index = record.array_index;
  syntax->nodes.push_back(std::move(node));
}

namespace {

result<config> parse_config(std::string_view source, const options& opts,
                            syntax_document::implementation* syntax = nullptr) {
  if (opts.language == mode::auto_detect) {
    return failure<config>(error_category::invalid_mode, "memory parsing requires a concrete mode");
  }
  if (opts.language != mode::conf && opts.language != mode::ini && opts.language != mode::cfx) {
    return failure<config>(error_category::invalid_mode, "unknown language mode");
  }
  auto effective = normalize(opts);
  if (!effective) return effective.error_value();
  auto valid = validate_source(source, effective.value());
  if (!valid) return valid.error_value();
  parse_state state{};
  state.language = opts.language;
  state.source = source;
  state.resource_limits = effective.value();
  state.syntax = syntax;
  auto parsed = opts.language == mode::cfx ? cfx_parser(state).run()
                                          : line_parser{state, {}}.run();
  if (!parsed) return parsed.error_value();
  for (const auto& [key, open] : state.open_tables) {
    if (open) state.output.mark_open_table(key);
  }
  return std::move(state.output);
}

result<std::unique_ptr<syntax_document::implementation>> parse_impl(
    std::string_view source, const options& opts, std::string_view filename) {
  auto implementation = std::make_unique<syntax_document::implementation>();
  auto semantic = parse_config(source, opts, implementation.get());
  if (!semantic) return semantic.error_value();
  implementation->language = opts.language;
  implementation->opts = opts;
  implementation->source.assign(source);
  implementation->filename.assign(filename);
  implementation->semantic = std::move(semantic).value();
  return implementation;
}

std::string quote_cfx_basic(std::string_view text) {
  std::string result = "\"";
  for (std::size_t i = 0; i < text.size();) {
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(text, i, cp, width) || width == 0) return {};
    switch (cp) {
      case '\\': result += "\\\\"; break;
      case '"': result += "\\\""; break;
      case '\b': result += "\\b"; break;
      case '\f': result += "\\f"; break;
      case '\n': result += "\\n"; break;
      case '\r': result += "\\r"; break;
      case '\t': result += "\\t"; break;
      default:
        if (is_control(cp)) {
          char buffer[7]{};
          std::snprintf(buffer, sizeof(buffer), "\\u%04X", static_cast<unsigned>(cp));
          result += buffer;
        } else result.append(text.substr(i, width));
    }
    i += width;
  }
  result += '"';
  return result;
}

std::string quote_cfx_multiline(std::string_view text) {
  std::string result = "\"\"\"";
  for (std::size_t i = 0; i < text.size();) {
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(text, i, cp, width) || width == 0) return {};
    if (cp == '\\') result += "\\\\";
    else if (cp == '"') result += "\\\"";
    else if (cp == '\b') result += "\\b";
    else if (cp == '\f') result += "\\f";
    else if (cp == '\r') result += "\\r";
    else if (cp == '\t') result += "\\t";
    else if (is_control(cp) && cp != '\n') {
      char buffer[7]{};
      std::snprintf(buffer, sizeof(buffer), "\\u%04X", static_cast<unsigned>(cp));
      result += buffer;
    } else result.append(text.substr(i, width));
    i += width;
  }
  result += "\"\"\"";
  return result;
}

std::string quote_ini(std::string_view text) {
  std::string result = "\"";
  for (std::size_t i = 0; i < text.size();) {
    char32_t cp{};
    std::size_t width{};
    if (!decode_utf8(text, i, cp, width) || width == 0) return {};
    if (cp == '\\') result += "\\\\";
    else if (cp == '"') result += "\\\"";
    else if (cp == '\n') result += "\\n";
    else if (cp == '\r') result += "\\r";
    else if (cp == '\t') result += "\\t";
    else if (is_control(cp)) {
      char buffer[7]{};
      std::snprintf(buffer, sizeof(buffer), "\\u%04X", static_cast<unsigned>(cp));
      result += buffer;
    } else result.append(text.substr(i, width));
    i += width;
  }
  result += '"';
  return result;
}

std::string format_ini_scalar(std::string_view text) {
  if (text.empty()) return {};
  bool safe = trim_hspace(text) == text && text.front() != '"' && text.front() != '#' &&
              text.front() != ';';
  for (std::size_t i = 0; safe && i < text.size(); ++i) {
    if (is_control(static_cast<unsigned char>(text[i]))) safe = false;
    if (i > 0 && (text[i] == '#' || text[i] == ';') && is_hspace(text[i - 1])) safe = false;
  }
  return safe ? std::string(text) : quote_ini(text);
}

std::string format_float(double input) {
  if (input == 0.0) return std::signbit(input) ? "-0.0" : "0.0";
  char buffer[128]{};
  const auto converted = std::to_chars(std::begin(buffer), std::end(buffer), input,
                                       std::chars_format::general);
  if (converted.ec != std::errc{}) return {};
  std::string raw(buffer, converted.ptr);
  std::string sign;
  if (!raw.empty() && raw.front() == '-') {
    sign = "-";
    raw.erase(0, 1);
  }
  std::size_t exponent_pos = raw.find_first_of("eE");
  std::string mantissa = exponent_pos == std::string::npos ? raw : raw.substr(0, exponent_pos);
  int exponent = 0;
  if (exponent_pos != std::string::npos) {
    const char* begin = raw.data() + exponent_pos + 1;
    const char* end = raw.data() + raw.size();
    if (begin < end && *begin == '+') ++begin;
    auto parsed = std::from_chars(begin, end, exponent);
    if (parsed.ec != std::errc{} || parsed.ptr != end) return {};
  }
  const auto dot = mantissa.find('.');
  const std::size_t integer_digits = dot == std::string::npos ? mantissa.size() : dot;
  std::string digits = dot == std::string::npos ? mantissa : mantissa.substr(0, dot) + mantissa.substr(dot + 1);
  std::size_t leading = 0;
  while (leading + 1 < digits.size() && digits[leading] == '0') ++leading;
  digits.erase(0, leading);
  const int decimal_position = static_cast<int>(integer_digits) + exponent - static_cast<int>(leading);
  while (digits.size() > 1 && digits.back() == '0') digits.pop_back();
  const int decimal_exponent = decimal_position - 1;
  const bool scientific = decimal_exponent < -6 || decimal_exponent > 20;
  if (!scientific) {
    std::string fixed;
    if (decimal_position <= 0) fixed = "0." + std::string(static_cast<std::size_t>(-decimal_position), '0') + digits;
    else if (decimal_position >= static_cast<int>(digits.size())) {
      fixed = digits + std::string(static_cast<std::size_t>(decimal_position - digits.size()), '0');
    } else {
      fixed = digits.substr(0, static_cast<std::size_t>(decimal_position)) + "." +
              digits.substr(static_cast<std::size_t>(decimal_position));
    }
    if (fixed.find('.') == std::string::npos) fixed += ".0";
    return sign + fixed;
  }
  std::string scientific_text(1, digits.front());
  if (digits.size() > 1) scientific_text += "." + digits.substr(1);
  return sign + scientific_text + "e" + std::to_string(decimal_exponent);
}

std::string format_cfx_key(std::string_view key) {
  return valid_key(key) && key != "---" ? std::string(key) : quote_cfx_basic(key);
}

class encoder {
 public:
  encoder(const config& source, const options& opts, limits resource_limits)
      : document_(source), opts_(opts), limits_(resource_limits) {}
  result<std::string> run() {
    if (opts_.language == mode::conf) return encode_line(false);
    if (opts_.language == mode::ini) return encode_line(true);
    if (opts_.language == mode::cfx) return encode_cfx();
    return failure<std::string>(error_category::invalid_mode, "encoding requires a concrete mode");
  }
  result<std::string> format_value_for_edit(const value& item) {
    return format_cfx_value(item, 0);
  }

 private:
  const config& document_;
  const options& opts_;
  limits limits_;
  std::string output_;
  std::map<std::string, bool> used_assertions_;

  bool append(std::string_view text) {
    if (static_cast<std::int64_t>(output_.size() + text.size()) > limits_.output_bytes) return false;
    output_.append(text);
    return true;
  }
  result<std::string> line_value(const value& item, bool ini) {
    if (item.kind() != value_kind::string) {
      return failure<std::string>(error_category::unsupported_representation,
                                  "line-oriented assignments require strings");
    }
    const std::string& text = *item.string_value();
    if (!ini) {
      if (text.empty()) return std::string{};
      if (trim_hspace(text) != text || text.find('\n') != std::string::npos ||
          text.find('\r') != std::string::npos) {
        return failure<std::string>(error_category::unsupported_representation,
                                    "CONF raw value is not representable");
      }
      for (std::size_t i = 0; i < text.size(); ++i) {
        if (is_control(static_cast<unsigned char>(text[i])) ||
            (text[i] == '#' && i > 0 && is_hspace(text[i - 1]))) {
          return failure<std::string>(error_category::unsupported_representation,
                                      "CONF raw value changes meaning");
        }
      }
      return text;
    }
    return format_ini_scalar(text);
  }

  result<std::string> encode_line(bool ini) {
    const auto* root = document_.root().table_entries();
    if (root == nullptr) return failure<std::string>(error_category::unsupported_representation, "root is not a table");
    std::vector<std::string> blocks;
    std::vector<std::string> root_lines;
    for (const auto& [key, item] : *root) {
      if (item.kind() == value_kind::table) continue;
      if (!valid_key(key)) return failure<std::string>(error_category::unsupported_representation, "key is not a bare key");
      auto formatted = line_value(item, ini);
      if (!formatted) return formatted.error_value();
      root_lines.push_back(key + (formatted.value().empty() ? " =" : " = " + formatted.value()));
    }
    if (!root_lines.empty()) blocks.push_back(join_lines(root_lines));
    for (const auto& [key, item] : *root) {
      if (item.kind() != value_kind::table) continue;
      if (!valid_key(key)) return failure<std::string>(error_category::unsupported_representation, "section key is not a bare key");
      const auto* entries = item.table_entries();
      std::vector<std::string> lines{"[" + key + "]"};
      for (const auto& [child_key, child] : *entries) {
        if (child.kind() == value_kind::table || !valid_key(child_key)) {
          return failure<std::string>(error_category::unsupported_representation,
                                      "nested line-oriented table is not representable");
        }
        auto formatted = line_value(child, ini);
        if (!formatted) return formatted.error_value();
        lines.push_back(child_key + (formatted.value().empty() ? " =" : " = " + formatted.value()));
      }
      blocks.push_back(join_lines(lines));
    }
    output_ = join_blocks(blocks);
    if (static_cast<std::int64_t>(output_.size()) > limits_.output_bytes) {
      return failure<std::string>(error_category::resource_limit, "output exceeds limit");
    }
    return output_;
  }

  static std::string join_lines(const std::vector<std::string>& lines) {
    std::string result;
    for (std::size_t i = 0; i < lines.size(); ++i) {
      if (i != 0) result += '\n';
      result += lines[i];
    }
    return result;
  }
  static std::string join_blocks(const std::vector<std::string>& blocks) {
    if (blocks.empty()) return {};
    std::string result;
    for (std::size_t i = 0; i < blocks.size(); ++i) {
      if (i != 0) result += "\n\n";
      result += blocks[i];
    }
    result += '\n';
    return result;
  }

  result<std::string> format_cfx_value(const value& item, std::size_t depth) {
    if (static_cast<std::int64_t>(depth) > limits_.nesting_depth) {
      return failure<std::string>(error_category::resource_limit, "nesting depth exceeds limit");
    }
    switch (item.kind()) {
      case value_kind::string:
        for (std::size_t i = 0; i < item.string_value()->size();) {
          char32_t cp{}; std::size_t width{};
          if (!decode_utf8(*item.string_value(), i, cp, width) || width == 0) {
            return failure<std::string>(error_category::unsupported_representation,
                                        "string is not valid UTF-8");
          }
          i += width;
        }
        return item.string_value()->find('\n') == std::string::npos
                   ? quote_cfx_basic(*item.string_value())
                   : quote_cfx_multiline(*item.string_value());
      case value_kind::integer: return std::to_string(*item.integer_value());
      case value_kind::floating:
        if (!std::isfinite(*item.floating_value())) return failure<std::string>(error_category::non_finite_float, "non-finite float");
        {
          auto formatted = format_float(*item.floating_value());
          if (formatted.empty()) return failure<std::string>(error_category::unsupported_representation, "float cannot be represented");
          return formatted;
        }
      case value_kind::boolean:
        return *item.boolean_value() ? std::string("true") : std::string("false");
      case value_kind::null: return std::string("null");
      case value_kind::array: {
        const auto* items = item.array_elements();
        if (static_cast<std::int64_t>(items->size()) > limits_.array_elements) return failure<std::string>(error_category::resource_limit, "array elements exceed limit");
        std::string result = "[";
        for (std::size_t i = 0; i < items->size(); ++i) {
          if (i != 0) result += ", ";
          auto child = format_cfx_value((*items)[i], depth + 1);
          if (!child) return child.error_value();
          result += child.value();
        }
        result += ']';
        return result;
      }
      case value_kind::table: {
        const auto* entries = item.table_entries();
        if (entries->empty()) return std::string("{}");
        std::string result = "{ ";
        std::size_t index = 0;
        for (const auto& [key, child] : *entries) {
          if (index++ != 0) result += ", ";
          result += format_cfx_key(key) + " = ";
          auto encoded = format_cfx_value(child, depth + 1);
          if (!encoded) return encoded.error_value();
          result += encoded.value();
        }
        result += " }";
        return result;
      }
    }
    return failure<std::string>(error_category::unsupported_representation, "unknown value");
  }

  result<std::string> encode_cfx() {
    const auto* root = document_.root().table_entries();
    if (root == nullptr) return failure<std::string>(error_category::unsupported_representation, "root is not a table");
    std::vector<std::string> blocks;
    std::vector<std::string> direct;
    for (const auto& [key, item] : *root) {
      const std::vector<std::string> child_path{key};
      if (item.kind() == value_kind::table && document_.is_open_table(path_key(child_path))) continue;
      if (is_block_array({}, key, item)) continue;
      auto line = emit_assignment({}, key, item);
      if (!line) return line.error_value();
      direct.push_back(std::move(line.value()));
    }
    if (!direct.empty()) blocks.push_back(join_lines(direct));
    for (const auto& [key, item] : *root) {
      const std::vector<std::string> child_path{key};
      result<std::string> emitted = std::string{};
      if (item.kind() == value_kind::table && document_.is_open_table(path_key(child_path))) {
        emitted = emit_open_table(child_path, *item.table_entries());
      } else if (is_block_array({}, key, item)) {
        emitted = emit_block_array({}, key, item);
      } else {
        continue;
      }
      if (!emitted) return emitted.error_value();
      if (!emitted.value().empty()) blocks.push_back(emitted.value());
    }
    for (const auto& entry : document_.assertions()) {
      if (!known_assertion(entry.second) || !used_assertions_[entry.first]) {
        return failure<std::string>(error_category::unsupported_representation,
                                    "type assertion is not attached to a representable value");
      }
    }
    output_ = join_blocks(blocks);
    if (static_cast<std::int64_t>(output_.size()) > limits_.output_bytes) return failure<std::string>(error_category::resource_limit, "output exceeds limit");
    return output_;
  }

  static bool all_table_array(const value& item) {
    const auto* elements = item.array_elements();
    if (elements == nullptr || elements->empty()) return false;
    for (const auto& element : *elements) {
      if (element.kind() != value_kind::table) return false;
    }
    return true;
  }

  static bool path_has_array_index(const std::vector<std::string>& path) {
    for (const auto& component : path) {
      if (is_index_path_part(component)) return true;
    }
    return false;
  }

  bool is_block_array(const std::vector<std::string>& path, const std::string& key,
                     const value& item) const {
    if (path_has_array_index(path) || !all_table_array(item)) return false;
    const auto assertion = document_.assertions().find(dotted_path(path_plus(path, key)));
    return assertion == document_.assertions().end();
  }

  result<std::string> assertion_for(const std::vector<std::string>& path,
                                    const value& item) {
    const auto name_key = dotted_path(path);
    const auto found = document_.assertions().find(name_key);
    if (found == document_.assertions().end()) return std::string{};
    const auto name = lower_ascii(found->second);
    if (!known_assertion(name) || !assertion_accepts(name, item)) {
      return failure<std::string>(error_category::unsupported_representation,
                                  "type assertion is not attached to an accepted value");
    }
    used_assertions_[name_key] = true;
    return name;
  }

  result<std::string> emit_assignment(const std::vector<std::string>& path,
                                      const std::string& key, const value& item) {
    auto encoded = format_cfx_value(item, path.size());
    if (!encoded) return encoded.error_value();
    auto assertion = assertion_for(path_plus(path, key), item);
    if (!assertion) return assertion.error_value();
    std::string line = format_cfx_key(key);
    if (!assertion.value().empty()) line += ":" + assertion.value();
    line += " = " + encoded.value();
    return line;
  }

  result<std::string> emit_block_array(const std::vector<std::string>& path,
                                       const std::string& key, const value& item) {
    if (!all_table_array(item)) return emit_assignment(path, key, item);
    const auto* elements = item.array_elements();
    const auto array_path = path_plus(path, key);
    if (static_cast<std::int64_t>(array_path.size()) > limits_.nesting_depth) {
      return failure<std::string>(error_category::resource_limit,
                                  "nesting depth exceeds limit");
    }
    if (static_cast<std::int64_t>(elements->size()) > limits_.array_elements) {
      return failure<std::string>(error_category::resource_limit,
                                  "array elements exceed limit");
    }
    std::string result = "[[" + join_path_keys(array_path) + "]]";
    for (std::size_t index = 0; index < elements->size(); ++index) {
      if (index != 0) result += "\n\n---";
      const auto entry_path = path_plus(array_path, make_index_path_part(index));
      auto entry = emit_array_entry(entry_path, *(*elements)[index].table_entries());
      if (!entry) return entry.error_value();
      if (!entry.value().empty()) result += "\n" + entry.value();
    }
    return result;
  }

  result<std::string> emit_array_entry(const std::vector<std::string>& path,
                                       const std::map<std::string, value>& entries) {
    std::vector<std::string> direct;
    std::vector<std::string> sections;
    for (const auto& [key, item] : entries) {
      const auto child_path = path_plus(path, key);
      if (item.kind() == value_kind::table &&
          document_.is_open_table(path_key(child_path))) {
        auto nested = emit_open_table(child_path, *item.table_entries());
        if (!nested) return nested.error_value();
        if (!nested.value().empty()) sections.push_back(std::move(nested.value()));
        continue;
      }
      auto line = emit_assignment(path, key, item);
      if (!line) return line.error_value();
      direct.push_back(std::move(line.value()));
    }
    std::string result;
    if (!direct.empty()) result = join_lines(direct);
    for (const auto& section : sections) {
      if (!result.empty()) result += "\n\n";
      result += section;
    }
    return result;
  }

  result<std::string> emit_open_table(const std::vector<std::string>& path,
                                      const std::map<std::string, value>& entries) {
    std::vector<std::string> direct;
    std::vector<std::string> sections;
    for (const auto& [key, item] : entries) {
      const auto child_path = path_plus(path, key);
      if (item.kind() == value_kind::table && document_.is_open_table(path_key(child_path))) {
        auto nested = emit_open_table(child_path, *item.table_entries());
        if (!nested) return nested.error_value();
        if (!nested.value().empty()) sections.push_back(std::move(nested.value()));
        continue;
      }
      if (is_block_array(path, key, item)) {
        auto nested = emit_block_array(path, key, item);
        if (!nested) return nested.error_value();
        if (!nested.value().empty()) sections.push_back(std::move(nested.value()));
        continue;
      }
      auto line = emit_assignment(path, key, item);
      if (!line) return line.error_value();
      direct.push_back(std::move(line.value()));
    }
    std::string result;
    if (!direct.empty() || sections.empty()) {
      result = "[" + join_path_keys(path) + "]";
      if (!direct.empty()) result += "\n" + join_lines(direct);
    }
    for (const auto& section : sections) {
      if (!result.empty()) result += "\n\n";
      result += section;
    }
    return result;
  }
  static std::vector<std::string> path_plus(std::vector<std::string> path, const std::string& key) {
    path.push_back(key); return path;
  }
  static std::string join_path_keys(const std::vector<std::string>& path) {
    std::string result;
    for (const auto& component : path) {
      if (is_index_path_part(component)) continue;
      if (!result.empty()) result += '.';
      result += format_cfx_key(component);
    }
    return result;
  }
};

result<std::string> format_edit_value(mode language, const value& item) {
  if (language == mode::conf) {
    if (item.kind() != value_kind::string) {
      return failure<std::string>(error_category::unsupported_representation,
                                  "CONF assignments require strings");
    }
    const auto& text = *item.string_value();
    if (text.empty()) return std::string{};
    if (trim_hspace(text) != text || text.find('\n') != std::string::npos ||
        text.find('\r') != std::string::npos) {
      return failure<std::string>(error_category::unsupported_representation,
                                  "CONF raw value is not representable");
    }
    for (std::size_t i = 0; i < text.size();) {
      char32_t cp{}; std::size_t width{};
      if (!decode_utf8(text, i, cp, width)) {
        return failure<std::string>(error_category::unsupported_representation,
                                    "value is not valid UTF-8");
      }
      if (is_control(cp) || (cp == '#' && i > 0 && is_hspace(text[i - 1]))) {
        return failure<std::string>(error_category::unsupported_representation,
                                    "CONF raw value changes meaning");
      }
      i += width;
    }
    return text;
  }
  if (language == mode::ini) {
    if (item.kind() != value_kind::string) {
      return failure<std::string>(error_category::unsupported_representation,
                                  "INI assignments require strings");
    }
    for (std::size_t i = 0; i < item.string_value()->size();) {
      char32_t cp{}; std::size_t width{};
      if (!decode_utf8(*item.string_value(), i, cp, width) || width == 0) {
        return failure<std::string>(error_category::unsupported_representation,
                                    "value is not valid UTF-8");
      }
      i += width;
    }
    return format_ini_scalar(*item.string_value());
  }
  options opts; opts.language = mode::cfx;
  config wrapper(value::table({{"x", item}}));
  auto encoded = encoder(wrapper, opts, limits{default_max_input_bytes, default_max_nesting_depth,
                                                default_max_total_values, default_max_table_entries,
                                                default_max_array_elements, default_max_string_bytes,
                                                default_max_key_bytes, default_max_retained_comment_bytes,
                                                default_max_output_bytes}).format_value_for_edit(item);
  if (!encoded) return encoded.error_value();
  return encoded.value();
}

result<std::string> read_file_bounded(std::string_view filename, std::uint64_t max_bytes) {
  std::ifstream file(std::string(filename), std::ios::binary);
  if (!file) return failure<std::string>(error_category::io_failure, "unable to open file");
  std::string contents;
  char buffer[8192];
  while (contents.size() < max_bytes) {
    const auto count = std::min<std::uint64_t>(max_bytes - contents.size(), sizeof(buffer));
    file.read(buffer, static_cast<std::streamsize>(count));
    if (file.bad() || (file.fail() && !file.eof())) {
      return failure<std::string>(error_category::io_failure, "unable to read file");
    }
    contents.append(buffer, static_cast<std::size_t>(file.gcount()));
    if (file.eof()) return contents;
  }
  const auto excluded = file.peek();
  if (file.bad() || (file.fail() && !file.eof())) {
    return failure<std::string>(error_category::io_failure, "unable to read file");
  }
  if (excluded == std::char_traits<char>::eof()) return contents;
  auto where = make_position(contents, contents.size());
  // A BOM can straddle a very small input limit. Probe only a matching prefix.
  constexpr std::string_view bom = "\xef\xbb\xbf";
  if (contents.size() < bom.size() && bom.starts_with(contents)) {
    std::size_t matched = contents.size();
    while (matched < bom.size() &&
           file.get() == std::char_traits<char>::to_int_type(bom[matched])) {
      ++matched;
    }
    if (matched == bom.size()) where.column = 1;
  }
  return failure<std::string>(error_category::resource_limit, "input exceeds configured limit", where);
}

result<options> select_file_mode(std::string_view filename, options opts) {
  if (opts.language == mode::auto_detect) {
    opts.language = mode_from_extension(filename);
    if (opts.language == mode::auto_detect) {
      return failure<options>(error_category::invalid_mode, "unknown file extension");
    }
  }
  if (opts.language != mode::conf && opts.language != mode::ini && opts.language != mode::cfx) {
    return failure<options>(error_category::invalid_mode, "unknown language mode");
  }
  return opts;
}

error with_filename(error diagnostic, std::string_view filename) {
  diagnostic.filename.assign(filename);
  return diagnostic;
}

}  // namespace

// parser public entry points ------------------------------------------------

result<config> parse_text(std::string_view source, const options& opts) {
  try {
    return parse_config(source, opts);
  } catch (const std::bad_alloc&) {
    return failure<config>(error_category::resource_limit, "allocation failed");
  } catch (...) {
    return failure<config>(error_category::unexpected_token, "parser failed");
  }
}

result<config> parse_file(std::string_view filename, const options& opts) try {
  auto concrete = select_file_mode(filename, opts);
  if (!concrete) return with_filename(concrete.error_value(), filename);
  auto normalized = normalize(concrete.value());
  if (!normalized) return with_filename(normalized.error_value(), filename);
  auto contents = read_file_bounded(filename, normalized.value().input_bytes);
  if (!contents) return with_filename(contents.error_value(), filename);
  auto parsed = parse_config(contents.value(), concrete.value());
  if (!parsed) return with_filename(parsed.error_value(), filename);
  return parsed;
} catch (const std::bad_alloc&) {
  return failure<config>(error_category::resource_limit, "allocation failed");
} catch (...) {
  return error{error_category::io_failure, {}, {}, std::string(filename), "file input failed"};
}

result<syntax_document> parse_syntax_text(std::string_view source, const options& opts) {
  try {
    auto parsed = parse_impl(source, opts, {});
    if (!parsed) return parsed.error_value();
    return syntax_document(parsed.value().release());
  } catch (const std::bad_alloc&) {
    return failure<syntax_document>(error_category::resource_limit, "allocation failed");
  } catch (...) {
    return failure<syntax_document>(error_category::unexpected_token, "parser failed");
  }
}

result<syntax_document> parse_syntax_file(std::string_view filename, const options& opts) try {
  auto concrete = select_file_mode(filename, opts);
  if (!concrete) return with_filename(concrete.error_value(), filename);
  auto normalized = normalize(concrete.value());
  if (!normalized) return with_filename(normalized.error_value(), filename);
  auto contents = read_file_bounded(filename, normalized.value().input_bytes);
  if (!contents) return with_filename(contents.error_value(), filename);
  auto parsed = parse_impl(contents.value(), concrete.value(), filename);
  if (!parsed) return with_filename(parsed.error_value(), filename);
  return syntax_document(parsed.value().release());
} catch (const std::bad_alloc&) {
  return failure<syntax_document>(error_category::resource_limit, "allocation failed");
} catch (...) {
  return error{error_category::io_failure, {}, {}, std::string(filename), "file input failed"};
}

// encoder public entry points ----------------------------------------------

result<std::string> encode(const config& source, const options& opts) {
  try {
    if (opts.language == mode::auto_detect) return failure<std::string>(error_category::invalid_mode, "encoding requires a concrete mode");
    auto effective = normalize(opts);
    if (!effective) return effective.error_value();
    return encoder(source, opts, effective.value()).run();
  } catch (const std::bad_alloc&) {
    return failure<std::string>(error_category::resource_limit, "allocation failed");
  } catch (...) {
    return failure<std::string>(error_category::unsupported_representation, "encoder failed");
  }
}

result<void> encode_file(const config& source, std::string_view filename, const options& opts) try {
  auto concrete = select_file_mode(filename, opts);
  if (!concrete) return with_filename(concrete.error_value(), filename);
  auto encoded = encode(source, concrete.value());
  if (!encoded) return with_filename(encoded.error_value(), filename);
  std::ofstream file(std::string(filename), std::ios::binary | std::ios::trunc);
  if (!file) {
    return error{error_category::io_failure, {}, {}, std::string(filename),
                 "unable to open output file"};
  }
  file.write(encoded.value().data(), static_cast<std::streamsize>(encoded.value().size()));
  file.close();
  if (!file) {
    return error{error_category::io_failure, {}, {}, std::string(filename),
                 "unable to write output file"};
  }
  return {};
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return error{error_category::io_failure, {}, {}, std::string(filename), "file output failed"};
}

// syntax document API -------------------------------------------------------

syntax_document::syntax_document() = default;
syntax_document::syntax_document(syntax_document&& other) noexcept : impl_(other.impl_) { other.impl_ = nullptr; }
syntax_document& syntax_document::operator=(syntax_document&& other) noexcept {
  if (this != &other) { delete impl_; impl_ = other.impl_; other.impl_ = nullptr; }
  return *this;
}
syntax_document::~syntax_document() { delete impl_; }
mode syntax_document::language() const noexcept { return impl_ == nullptr ? mode::auto_detect : impl_->language; }
std::string_view syntax_document::source() const noexcept { return impl_ == nullptr ? std::string_view{} : impl_->source; }
const config& syntax_document::values() const noexcept {
  static const config empty;
  return impl_ == nullptr ? empty : impl_->semantic;
}
config syntax_document::copy_values() const { return impl_ == nullptr ? config{} : impl_->semantic; }
syntax_node_view syntax_document::root() const noexcept { return syntax_node_view(this, 0); }
syntax_node_view syntax_document::lookup(std::string_view path) const noexcept {
  if (impl_ == nullptr) return {};
  for (const auto& node : impl_->nodes) if (!node.removed && node.path == path) return syntax_node_view(this, node.id);
  return {};
}

namespace {
syntax_document::implementation::node* find_node(syntax_document::implementation* impl,
                                                  std::string_view path) {
  if (impl == nullptr) return nullptr;
  for (auto& node : impl->nodes) if (!node.removed && node.path == path) return &node;
  return nullptr;
}
std::string newline_for(std::string_view source) {
  const auto crlf = source.find("\r\n");
  const auto lf = source.find('\n');
  return crlf != std::string_view::npos && (lf == std::string_view::npos || crlf <= lf) ? "\r\n" : "\n";
}
result<void> reparsed_impl(syntax_document::implementation* impl, std::string candidate,
                           const std::vector<std::string>* inserted_path = nullptr) {
  options opts = impl->opts;
  auto parsed = parse_impl(candidate, opts, impl->filename);
  if (!parsed) {
    auto failure = with_filename(parsed.error_value(), impl->filename);
    failure.category = failure.category == error_category::resource_limit
                           ? error_category::resource_limit : error_category::invalid_edit_operation;
    return failure;
  }
  auto& next = parsed.value();
  if (inserted_path != nullptr) {
    const bool inserted = std::any_of(next->nodes.begin(), next->nodes.end(),
                                     [&](const auto& node) {
      return node.kind == syntax_node_kind::assignment && node.components == *inserted_path;
    });
    if (!inserted || !next->semantic.lookup(*inserted_path).valid()) {
      return failure_void(error_category::invalid_edit_operation,
                          "assignment was not inserted at the requested path");
    }
  }
  for (auto& next_node : next->nodes) next_node.id = 0;
  std::vector<bool> used(impl->nodes.size(), false);
  for (auto& next_node : next->nodes) {
    for (std::size_t i = 0; i < impl->nodes.size(); ++i) {
      const auto& old_node = impl->nodes[i];
      if (used[i] || old_node.kind != next_node.kind || old_node.path != next_node.path ||
          old_node.end > impl->source.size() || next_node.end > next->source.size()) continue;
      const auto old_text = std::string_view(impl->source).substr(old_node.start,
                                                                    old_node.end - old_node.start);
      const auto new_text = std::string_view(next->source).substr(next_node.start,
                                                                    next_node.end - next_node.start);
      if (old_text == new_text) {
        next_node.id = old_node.id;
        used[i] = true;
        break;
      }
    }
  }
  std::uint64_t next_id = impl->next_id;
  for (auto& next_node : next->nodes) {
    if (next_node.id == 0) next_node.id = next_id++;
  }
  impl->source = std::move(next->source);
  impl->semantic = std::move(next->semantic);
  impl->nodes = std::move(next->nodes);
  impl->next_id = next_id;
  ++impl->revision;
  return {};
}
result<void> reparsed(syntax_document::implementation* impl, std::string candidate,
                      const std::vector<std::string>* inserted_path = nullptr) {
  try {
    return reparsed_impl(impl, std::move(candidate), inserted_path);
  } catch (const std::bad_alloc&) {
    return failure_void(error_category::resource_limit, "allocation failed");
  } catch (...) {
    return failure_void(error_category::invalid_edit_operation, "edit failed");
  }
}
std::string replace_range(std::string source, std::size_t start, std::size_t end,
                           std::string_view replacement) {
  source.replace(start, end - start, replacement);
  return source;
}

std::optional<std::size_t> matching_array_end(std::string_view source,
                                              std::size_t start) {
  if (start >= source.size() || source[start] != '[') return std::nullopt;
  std::size_t depth = 0;
  bool quoted = false;
  bool escaped = false;
  for (std::size_t i = start; i < source.size(); ++i) {
    const char c = source[i];
    if (quoted) {
      if (escaped) escaped = false;
      else if (c == '\\') escaped = true;
      else if (c == '"') quoted = false;
      continue;
    }
    if (c == '"') { quoted = true; continue; }
    if (c == '/' && i + 1 < source.size() && source[i + 1] == '/') {
      i += 2; while (i < source.size() && source[i] != '\n' && source[i] != '\r') ++i;
      if (i > start) --i;
      continue;
    }
    if (c == '/' && i + 1 < source.size() && source[i + 1] == '*') {
      const auto close = source.find("*/", i + 2);
      if (close == std::string_view::npos) return std::nullopt;
      i = close + 1; continue;
    }
    if (c == '[' || c == '{') ++depth;
    else if (c == ']' && depth == 1) return i;
    else if (c == ']' || c == '}') { if (depth == 0) return std::nullopt; --depth; }
  }
  return std::nullopt;
}

std::vector<std::pair<std::size_t, std::size_t>> array_element_ranges(
    std::string_view source, std::size_t start, std::size_t end) {
  std::vector<std::pair<std::size_t, std::size_t>> result;
  std::size_t element_start = start + 1;
  std::size_t depth = 0;
  bool quoted = false;
  bool escaped = false;
  for (std::size_t i = start + 1; i <= end; ++i) {
    const char c = i < source.size() ? source[i] : '\0';
    if (quoted) {
      if (escaped) escaped = false;
      else if (c == '\\') escaped = true;
      else if (c == '"') quoted = false;
      continue;
    }
    if (c == '"') { quoted = true; continue; }
    if (c == '/' && i + 1 < source.size() && source[i + 1] == '/') {
      i += 2; while (i < source.size() && source[i] != '\n' && source[i] != '\r') ++i;
      if (i > start) --i;
      continue;
    }
    if (c == '/' && i + 1 < source.size() && source[i + 1] == '*') {
      const auto close = source.find("*/", i + 2);
      if (close == std::string_view::npos || close > end) return {};
      i = close + 1; continue;
    }
    if (c == '[' || c == '{') ++depth;
    else if ((c == ']' || c == '}') && depth > 0) { --depth; continue; }
    if ((c == ',' && depth == 0) || (c == ']' && depth == 0)) {
      std::size_t first = element_start;
      std::size_t last = i;
      while (first < last && is_hspace(source[first])) ++first;
      while (last > first && is_hspace(source[last - 1])) --last;
      if (first != last) result.emplace_back(first, last);
      element_start = i + 1;
    }
  }
  return result;
}

bool same_path(const std::vector<std::string>& left,
               const std::vector<std::string>& right) noexcept {
  return left == right;
}

bool array_entry_matches(const syntax_document::implementation::node& node,
                         const std::vector<std::string>& base,
                         std::size_t index) {
  if (node.array_index == std::numeric_limits<std::size_t>::max() ||
      node.array_entry_path.size() <= base.size()) {
    return false;
  }
  for (std::size_t i = 0; i < base.size(); ++i) {
    if (node.array_entry_path[i] != base[i]) return false;
  }
  std::size_t node_index{};
  return parse_index_path_part(node.array_entry_path[base.size()], node_index) &&
         node_index == index;
}

bool array_base_matches(const syntax_document::implementation::node& node,
                        const std::vector<std::string>& base) {
  return node.kind == syntax_node_kind::array_separator &&
         same_path(node.array_base, base);
}

std::optional<std::vector<std::string>> array_edit_base(
    const syntax_document::implementation* impl,
    const std::vector<std::string>& parts) {
  if (impl == nullptr || parts.empty()) return std::nullopt;
  const value* current = &impl->semantic.root();
  std::vector<std::string> resolved;
  for (std::size_t i = 0; i < parts.size(); ++i) {
    std::size_t index{};
    if (const auto* array = current->array_elements()) {
      if (!parse_index_path_part(parts[i], index) || index >= array->size()) {
        return std::nullopt;
      }
      resolved.push_back(make_index_path_part(index));
      current = &(*array)[index];
      continue;
    }
    const auto* table = current->table_entries();
    if (table == nullptr || is_index_path_part(parts[i])) return std::nullopt;
    const auto found = table->find(parts[i]);
    if (found == table->end()) return std::nullopt;
    resolved.push_back(parts[i]);
    current = &found->second;
    if (current->kind() == value_kind::array && i + 1 < parts.size() &&
        !is_index_path_part(parts[i + 1])) {
      const auto* entries = current->array_elements();
      if (entries == nullptr || entries->empty() || entries->back().kind() != value_kind::table) {
        return std::nullopt;
      }
      resolved.push_back(make_index_path_part(entries->size() - 1));
      current = &entries->back();
    }
  }
  if (current->kind() == value_kind::array) return resolved;
  if (resolved.empty() || !is_index_path_part(resolved.back())) return std::nullopt;
  resolved.pop_back();
  const auto array = impl->semantic.lookup(resolved);
  if (!array.valid() || array.kind() != value_kind::array) return std::nullopt;
  return resolved;
}

std::string replace_ranges(std::string source,
                           std::vector<std::pair<std::size_t, std::size_t>> ranges) {
  std::sort(ranges.begin(), ranges.end(),
            [](const auto& left, const auto& right) {
              if (left.first != right.first) return left.first > right.first;
              return left.second > right.second;
            });
  for (std::size_t i = 0; i < ranges.size(); ++i) {
    if (ranges[i].first > ranges[i].second || ranges[i].second > source.size()) return {};
    if (i > 0 && ranges[i].second > ranges[i - 1].first) return {};
    source.erase(ranges[i].first, ranges[i].second - ranges[i].first);
  }
  return source;
}
}  // namespace

bool syntax_node_view::valid() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return false;
  if (id_ == 0) return true;
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_ && !node.removed) return true;
  return false;
}
bool syntax_node_view::removed() const noexcept { return !valid(); }
syntax_node_kind syntax_node_view::kind() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr || id_ == 0) return syntax_node_kind::document;
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return node.kind;
  return syntax_node_kind::document;
}
std::size_t syntax_node_view::start() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return 0;
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return node.start;
  return 0;
}
std::size_t syntax_node_view::end() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return 0;
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return node.end;
  return 0;
}
std::string_view syntax_node_view::path() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return {};
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return node.path;
  return {};
}
std::string_view syntax_node_view::key() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return {};
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return node.key;
  return {};
}
std::string_view syntax_node_view::text() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr || id_ == 0) return owner_ == nullptr ? std::string_view{} : owner_->source();
  for (const auto& node : owner_->impl_->nodes) {
    if (node.id == id_ && node.end <= owner_->impl_->source.size()) return std::string_view(owner_->impl_->source).substr(node.start, node.end - node.start);
  }
  return {};
}
value_view syntax_node_view::value() const noexcept {
  if (owner_ == nullptr || owner_->impl_ == nullptr) return {};
  for (const auto& node : owner_->impl_->nodes) if (node.id == id_) return owner_->impl_->semantic.lookup(node.path);
  return {};
}

result<std::string> syntax_document::render() const try {
  if (impl_ == nullptr) return failure<std::string>(error_category::invalid_edit_operation, "null syntax document");
  auto effective = normalize(impl_->opts);
  if (!effective) return effective.error_value();
  if (static_cast<std::int64_t>(impl_->source.size()) > effective.value().output_bytes) return failure<std::string>(error_category::resource_limit, "output exceeds limit");
  return impl_->source;
} catch (const std::bad_alloc&) {
  return failure<std::string>(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure<std::string>(error_category::invalid_edit_operation, "render failed");
}

result<void> syntax_document::replace_scalar(std::string_view path, const value& replacement) try {
  if (impl_ == nullptr) return failure_void(error_category::invalid_edit_operation, "null syntax document");
  auto* node = find_node(impl_, path);
  if (node == nullptr || node->kind != syntax_node_kind::assignment) return failure_void(error_category::invalid_edit_operation, "assignment was not found");
  if (replacement.kind() == value_kind::array || replacement.kind() == value_kind::table) return failure_void(error_category::invalid_edit_operation, "replacement is not scalar");
  const auto current = impl_->semantic.lookup(path);
  if (!current.valid() || current.kind() == value_kind::array || current.kind() == value_kind::table) {
    return failure_void(error_category::invalid_edit_operation, "target is not scalar");
  }
  auto text = format_edit_value(impl_->language, replacement);
  if (!text) return text.error_value();
  return reparsed(impl_, replace_range(impl_->source, node->value_start, node->value_end, text.value()));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::insert_assignment(std::string_view path, const value& replacement) try {
  if (impl_ == nullptr) return failure_void(error_category::invalid_edit_operation, "null syntax document");
  const auto parts = split_path(path);
  if (parts.empty()) {
    return failure_void(error_category::invalid_edit_operation, "invalid assignment path");
  }
  if (impl_->semantic.lookup(parts).valid()) {
    return failure_void(error_category::invalid_edit_operation, "assignment already exists");
  }
  if (impl_->language != mode::cfx && parts.size() > 2) {
    return failure_void(error_category::invalid_edit_operation, "path is too deep");
  }

  const auto is_header = [](const implementation::node& node) {
    return !node.removed && (node.kind == syntax_node_kind::section ||
                            node.kind == syntax_node_kind::array_section ||
                            node.kind == syntax_node_kind::array_separator);
  };
  std::size_t prefix = 0;
  std::size_t scope_begin = 0;
  for (std::size_t i = 0; i < impl_->nodes.size(); ++i) {
    const auto& node = impl_->nodes[i];
    if (!is_header(node)) continue;
    const auto& scope = node.kind == syntax_node_kind::section ? node.components
                                                              : node.array_entry_path;
    if (scope.size() >= prefix && scope.size() < parts.size() &&
        std::equal(scope.begin(), scope.end(), parts.begin())) {
      prefix = scope.size();
      scope_begin = i + 1;
    }
  }
  if (impl_->language != mode::cfx && parts.size() == 2 && prefix == 0) {
    return failure_void(error_category::invalid_edit_operation, "section was not found");
  }

  const std::string_view source = impl_->source;
  const std::size_t bom_size = source.starts_with("\xef\xbb\xbf") ? 3 : 0;
  std::size_t at = source.size();
  std::string_view indentation;
  for (std::size_t i = scope_begin; i < impl_->nodes.size(); ++i) {
    const auto& node = impl_->nodes[i];
    if (node.removed) continue;
    const auto line_start = std::max(node.start, bom_size);
    const auto leading = source.substr(line_start, node.statement_start - line_start);
    if (is_header(node)) {
      // A multi-line block comment may end on the same line as the header.
      at = std::all_of(leading.begin(), leading.end(), is_hspace)
               ? line_start : node.statement_start;
      break;
    }
    if (node.kind == syntax_node_kind::assignment &&
        std::all_of(leading.begin(), leading.end(), is_hspace)) {
      indentation = leading;
    }
  }

  std::string lhs;
  for (std::size_t i = prefix; i < parts.size(); ++i) {
    if (is_index_path_part(parts[i])) {
      return failure_void(error_category::invalid_edit_operation,
                          "array index has no editable entry scope");
    }
    if (i != prefix) lhs += '.';
    lhs += impl_->language == mode::cfx ? format_cfx_key(parts[i]) : parts[i];
  }
  auto formatted = format_edit_value(impl_->language, replacement);
  if (!formatted) return formatted.error_value();
  const auto newline = newline_for(source);
  std::string line;
  if (at > bom_size && source[at - 1] != '\n') line = newline;
  line += indentation;
  line += lhs + " = " + formatted.value() + newline;
  return reparsed(impl_, replace_range(impl_->source, at, at, line), &parts);
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::remove_assignment(std::string_view path) try {
  if (impl_ == nullptr) return failure_void(error_category::invalid_edit_operation, "null syntax document");
  auto* node = find_node(impl_, path);
  if (node == nullptr || node->kind != syntax_node_kind::assignment) return failure_void(error_category::invalid_edit_operation, "assignment was not found");
  return reparsed(impl_, replace_range(impl_->source, node->start, node->end, {}));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::create_section(std::string_view path) try {
  if (impl_ == nullptr) return failure_void(error_category::invalid_edit_operation, "null syntax document");
  if (find_node(impl_, path) != nullptr) return failure_void(error_category::invalid_edit_operation, "table already exists");
  const auto line_end = newline_for(impl_->source);
  auto parts = split_path(path);
  if (parts.empty()) return failure_void(error_category::invalid_edit_operation, "empty table path");
  std::string header = "[";
  for (std::size_t i = 0; i < parts.size(); ++i) {
    if (i != 0) header += '.';
    header += impl_->language == mode::cfx ? format_cfx_key(parts[i]) : parts[i];
  }
  header += ']';
   const bool bom_only = impl_->source == "\xef\xbb\xbf";
   const std::string line = (impl_->source.empty() || bom_only || impl_->source.back() == '\n' ? "" : line_end) + header + line_end;
  return reparsed(impl_, impl_->source + line);
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::remove_section(std::string_view path) try {
  if (impl_ == nullptr) return failure_void(error_category::invalid_edit_operation, "null syntax document");
  auto* section = find_node(impl_, path);
  if (section == nullptr || section->kind != syntax_node_kind::section) {
    return failure_void(error_category::invalid_edit_operation, "table was not found");
  }
  std::size_t end = impl_->source.size();
  for (const auto& candidate : impl_->nodes) {
    if (!candidate.removed && candidate.kind == syntax_node_kind::section &&
        candidate.start > section->start && candidate.start < end) end = candidate.start;
  }
  if (end > section->start && end <= impl_->source.size() && impl_->source[end - 1] == '\n') {
    end -= (end >= 2 && impl_->source[end - 2] == '\r') ? 2 : 1;
  }
  return reparsed(impl_, replace_range(impl_->source, section->start, end, {}));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::append_array_element(std::string_view path, const value& replacement) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) return failure_void(error_category::invalid_edit_operation, "arrays are only available in CFX");
  auto* node = find_node(impl_, path);
  if (node == nullptr) return failure_void(error_category::invalid_edit_operation, "array was not found");
  auto array = impl_->semantic.lookup(path);
  if (!array.valid() || array.kind() != value_kind::array) return failure_void(error_category::invalid_edit_operation, "selected value is not an array");
  const auto close = matching_array_end(impl_->source, node->value_start);
  if (!close) return failure_void(error_category::unsupported_representation, "array layout cannot be preserved");
  const auto array_text = impl_->source.substr(node->value_start, *close - node->value_start);
  if (array_text.find("//") != std::string_view::npos ||
      array_text.find("/*") != std::string_view::npos) {
    return failure_void(error_category::unsupported_representation,
                        "array comment association is ambiguous");
  }
  auto text = format_edit_value(mode::cfx, replacement);
  if (!text) return text.error_value();
  std::size_t insert_at = *close;
  while (insert_at > node->value_start + 1 &&
         (is_hspace(impl_->source[insert_at - 1]) || impl_->source[insert_at - 1] == '\n' ||
          impl_->source[insert_at - 1] == '\r')) --insert_at;
  const auto interior = impl_->source.substr(node->value_start + 1, insert_at - node->value_start - 1);
  const bool empty = interior.empty();
  const bool trailing_comma = !empty && interior.back() == ',';
  std::string addition;
  if (empty) addition = text.value();
  else if (trailing_comma) addition = " " + text.value() + ",";
  else addition = ", " + text.value();
  return reparsed(impl_, replace_range(impl_->source, insert_at, insert_at, addition));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::remove_array_element(std::string_view path, std::size_t index) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) return failure_void(error_category::invalid_edit_operation, "arrays are only available in CFX");
  auto* node = find_node(impl_, path);
  auto array = impl_->semantic.lookup(path);
  if (node == nullptr || !array.valid() || array.kind() != value_kind::array || index >= array.size()) return failure_void(error_category::invalid_edit_operation, "array index is out of range");
  const auto close = matching_array_end(impl_->source, node->value_start);
  if (!close) return failure_void(error_category::unsupported_representation, "array layout cannot be preserved");
  const auto ranges = array_element_ranges(impl_->source, node->value_start, *close);
  if (ranges.size() != array.size()) return failure_void(error_category::unsupported_representation, "array comments cannot be preserved safely");
  const auto [first, last] = ranges[index];
  if (impl_->source.substr(first, last - first).find("//") != std::string_view::npos ||
      impl_->source.substr(first, last - first).find("/*") != std::string_view::npos) {
    return failure_void(error_category::unsupported_representation, "array comment association is ambiguous");
  }
  std::size_t remove_start = first;
  std::size_t remove_end = last;
  if (index + 1 < ranges.size()) {
    remove_end = ranges[index + 1].first;
    while (remove_end < *close && is_hspace(impl_->source[remove_end])) ++remove_end;
  } else if (index > 0) {
    remove_start = ranges[index - 1].second;
    while (remove_start < first && is_hspace(impl_->source[remove_start])) ++remove_start;
    if (remove_start >= first || impl_->source[remove_start] != ',') {
      return failure_void(error_category::unsupported_representation,
                          "array separator cannot be located safely");
    }
  }
  return reparsed(impl_, replace_range(impl_->source, remove_start, remove_end, {}));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::append_array_table_entry(std::string_view path,
                                                 const value& replacement) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) {
    return failure_void(error_category::invalid_edit_operation,
                        "array entries are only available in CFX");
  }
  const auto parts = split_path(path);
  const auto base = array_edit_base(impl_, parts);
  if (!base.has_value()) {
    return failure_void(error_category::invalid_edit_operation, "array was not found");
  }
  if (replacement.kind() != value_kind::table) {
    return failure_void(error_category::invalid_edit_operation,
                        "array entry requires a table value");
  }
  auto array = impl_->semantic.lookup(*base);
  if (!array.valid() || array.kind() != value_kind::array) {
    return failure_void(error_category::invalid_edit_operation, "selected value is not an array");
  }
  const auto newline = newline_for(impl_->source);
  std::string entry_text;
  for (const auto& [key, item] : *replacement.table_entries()) {
    auto formatted = format_edit_value(mode::cfx, item);
    if (!formatted) return formatted.error_value();
    entry_text += format_cfx_key(key) + " = " + formatted.value() + newline;
  }

  const auto belongs_to_array = [&](const syntax_document::implementation::node& node) {
    if (node.array_entry_path.size() <= base->size()) return false;
    for (std::size_t i = 0; i < base->size(); ++i) {
      if (node.array_entry_path[i] != (*base)[i]) return false;
    }
    std::size_t index{};
    return parse_index_path_part(node.array_entry_path[base->size()], index);
  };
  std::size_t position = 0;
  bool found = false;
  for (const auto& node : impl_->nodes) {
    if (node.removed || !belongs_to_array(node)) continue;
    found = true;
    position = std::max(position, node.end);
  }
  if (!found) {
    return failure_void(error_category::invalid_edit_operation, "array source was not found");
  }
  for (const auto& node : impl_->nodes) {
    if (node.removed || node.start <= position || belongs_to_array(node)) continue;
    position = node.start;
    break;
  }
  std::string insertion = "---" + newline + entry_text;
  if (position > 0 && position <= impl_->source.size() &&
      impl_->source[position - 1] != '\n' && impl_->source[position - 1] != '\r') {
    insertion.insert(0, newline);
  }
  return reparsed(impl_, replace_range(impl_->source, position, position, insertion));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::remove_array_table_entry(std::string_view path,
                                                 std::size_t index) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) {
    return failure_void(error_category::invalid_edit_operation,
                        "array entries are only available in CFX");
  }
  const auto parts = split_path(path);
  const auto base = array_edit_base(impl_, parts);
  if (!base.has_value()) {
    return failure_void(error_category::invalid_edit_operation, "array was not found");
  }
  const auto array = impl_->semantic.lookup(*base);
  if (!array.valid() || array.kind() != value_kind::array || index >= array.size()) {
    return failure_void(error_category::invalid_edit_operation,
                        "array entry index is out of range");
  }
  std::vector<const syntax_document::implementation::node*> matching;
  for (const auto& node : impl_->nodes) {
    if (!node.removed && array_entry_matches(node, *base, index)) matching.push_back(&node);
  }
  if (matching.empty()) {
    return failure_void(error_category::invalid_edit_operation,
                        "array entry source was not found");
  }
  const syntax_document::implementation::node* next_separator = nullptr;
  for (const auto& node : impl_->nodes) {
    if (node.removed || !array_base_matches(node, *base) ||
        node.array_index <= index) {
      continue;
    }
    if (next_separator == nullptr || node.array_index < next_separator->array_index) {
      next_separator = &node;
    }
  }
  const bool retain_header = index == 0 && next_separator != nullptr &&
                             next_separator->array_index == 1;
  std::vector<std::pair<std::size_t, std::size_t>> ranges;
  for (const auto* node : matching) {
    if (retain_header && node->kind == syntax_node_kind::array_section &&
        same_path(node->array_base, *base) && node->array_index == index) {
      continue;
    }
    ranges.emplace_back(node->start, node->end);
  }
  if (retain_header) {
    ranges.emplace_back(next_separator->start, next_separator->end);
  }
  const auto candidate = replace_ranges(impl_->source, std::move(ranges));
  return reparsed(impl_, candidate);
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::set_assertion(std::string_view path, std::string_view assertion) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) return failure_void(error_category::invalid_edit_operation, "assertions are only available in CFX");
  auto* node = find_node(impl_, path);
  if (node == nullptr) return failure_void(error_category::invalid_edit_operation, "assignment was not found");
  std::string candidate = lower_ascii(std::string(assertion));
  if (!known_assertion(candidate)) return failure_void(error_category::invalid_edit_operation, "unknown assertion");
  if (node->assertion_start < node->assertion_end) {
    auto name_start = node->assertion_start + 1;
    while (name_start < node->assertion_end && is_hspace(impl_->source[name_start])) ++name_start;
    return reparsed(impl_, replace_range(impl_->source, name_start, node->assertion_end, assertion));
  }
  std::size_t insert_at = node->key_end;
  while (insert_at > node->start && is_hspace(impl_->source[insert_at - 1])) --insert_at;
  return reparsed(impl_, replace_range(impl_->source, insert_at, insert_at, ": " + std::string(assertion)));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

result<void> syntax_document::remove_assertion(std::string_view path) try {
  if (impl_ == nullptr || impl_->language != mode::cfx) return failure_void(error_category::invalid_edit_operation, "assertions are only available in CFX");
  auto* node = find_node(impl_, path);
  if (node == nullptr) return failure_void(error_category::invalid_edit_operation, "assignment was not found");
  if (node->assertion_start >= node->assertion_end) return failure_void(error_category::invalid_edit_operation, "assignment has no assertion");
  return reparsed(impl_, replace_range(impl_->source, node->assertion_start, node->assertion_end, {}));
} catch (const std::bad_alloc&) {
  return failure_void(error_category::resource_limit, "allocation failed");
} catch (...) {
  return failure_void(error_category::invalid_edit_operation, "edit failed");
}

}  // namespace cfx
