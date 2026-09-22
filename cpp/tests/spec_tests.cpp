#include "cfx/encoder.hpp"
#include "cfx/parser.hpp"

#include <algorithm>
#include <cassert>
#include <cstdint>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <map>
#include <optional>
#include <sstream>
#include <string>
#include <string_view>
#include <vector>

namespace fs = std::filesystem;
using namespace cfx;

namespace {

struct language_info {
  std::string name;
  std::string extension;
  mode selected;
};

std::string read_bytes(const fs::path& path) {
  std::ifstream input(path, std::ios::binary);
  std::ostringstream contents;
  contents << input.rdbuf();
  return contents.str();
}

std::vector<std::string> split_pointer(std::string_view pointer) {
  std::vector<std::string> parts;
  std::size_t start = pointer.starts_with('/') ? 1 : 0;
  while (start <= pointer.size()) {
    const auto slash = pointer.find('/', start);
    const auto end = slash == std::string_view::npos ? pointer.size() : slash;
    std::string part(pointer.substr(start, end - start));
    std::string decoded;
    for (std::size_t i = 0; i < part.size(); ++i) {
      if (part[i] == '~' && i + 1 < part.size() && part[i + 1] == '1') {
        decoded.push_back('/'); ++i;
      } else if (part[i] == '~' && i + 1 < part.size() && part[i + 1] == '0') {
        decoded.push_back('~'); ++i;
      } else decoded.push_back(part[i]);
    }
    if (!decoded.empty()) parts.push_back(std::move(decoded));
    if (slash == std::string_view::npos) break;
    start = slash + 1;
  }
  return parts;
}

bool parse_size(std::string_view text, std::size_t& output) {
  output = 0;
  if (text.empty()) return false;
  for (const char c : text) {
    if (c < '0' || c > '9') return false;
    output = output * 10 + static_cast<std::size_t>(c - '0');
  }
  return true;
}

result<value> fixture_literal(std::string_view kind, std::string_view literal) {
  if (kind == "null") return value(null_value{});
  if (kind == "float") {
    std::uint64_t bits = 0;
    std::string_view digits = literal.starts_with("0x") ? literal.substr(2) : literal;
    for (char c : digits) {
      const int digit = c >= '0' && c <= '9' ? c - '0' : c >= 'a' && c <= 'f' ? c - 'a' + 10 : c - 'A' + 10;
      bits = (bits << 4) | static_cast<std::uint64_t>(digit);
    }
    double floating{};
    std::memcpy(&floating, &bits, sizeof(floating));
    return value(floating);
  }
  if (kind == "table" || kind == "array") {
    options opts; opts.language = mode::cfx;
    std::string source = "item = " + std::string(kind == "table" ? "{}" : "[]");
    auto parsed = parse_document(source, opts);
    if (!parsed) return parsed.error_value();
    return parsed.value().lookup("item").valid() ?
               (kind == "table" ? value::table({}) : value::array({})) :
               failure<value>(error_category::unexpected_token, "fixture literal");
  }
  options opts; opts.language = mode::cfx;
  const std::string source = "item = " + std::string(literal);
  auto parsed = parse_document(source, opts);
  if (!parsed) return parsed.error_value();
  auto item = parsed.value().lookup("item");
  if (!item.valid()) return failure<value>(error_category::unexpected_token, "fixture literal");
  if (kind == "string") return value(std::string(item.string_value()));
  if (kind == "integer") { std::int64_t output{}; if (!item.integer_value(output)) return failure<value>(error_category::unexpected_token, "fixture integer"); return value(output); }
  if (kind == "boolean") { bool output{}; if (!item.boolean_value(output)) return failure<value>(error_category::unexpected_token, "fixture boolean"); return value(output); }
  return value(null_value{});
}

bool set_value(value& root, const std::vector<std::string>& path, value item) {
  if (path.empty()) { root = std::move(item); return true; }
  value* current = &root;
  for (std::size_t i = 0; i + 1 < path.size(); ++i) {
    if (auto* table = current->mutable_table_entries()) {
      auto found = table->find(path[i]);
      if (found == table->end()) found = table->emplace(path[i], value::table({})).first;
      current = &found->second;
    } else if (auto* array = current->mutable_array_elements()) {
      std::size_t index{};
      if (!parse_size(path[i], index)) return false;
      if (index >= array->size()) array->resize(index + 1);
      current = &(*array)[index];
    } else return false;
  }
  if (auto* table = current->mutable_table_entries()) {
    (*table)[path.back()] = std::move(item);
    return true;
  }
  if (auto* array = current->mutable_array_elements()) {
    std::size_t index{};
    if (!parse_size(path.back(), index)) return false;
    if (index >= array->size()) array->resize(index + 1);
    (*array)[index] = std::move(item);
    return true;
  }
  return false;
}

result<document> expected_values(const fs::path& path) {
  document expected;
  std::istringstream lines(read_bytes(path));
  std::string line;
  while (std::getline(lines, line)) {
    if (line.empty()) continue;
    std::istringstream fields(line);
    std::string kind, pointer, literal;
    std::getline(fields, kind, '\t');
    std::getline(fields, pointer, '\t');
    std::getline(fields, literal);
    const auto components = split_pointer(pointer);
    if (kind == "assertion") {
      std::string assertion_path;
      for (const auto& component : components) {
        if (!assertion_path.empty()) assertion_path += '.';
        assertion_path += component;
      }
      expected.set_assertion(std::move(assertion_path), literal);
      continue;
    }
    auto item = fixture_literal(kind, literal);
    if (!item || !set_value(expected.mutable_root(), components, std::move(item.value()))) return failure<document>(error_category::unexpected_token, "invalid expected values");
  }
  return expected;
}

std::string category_from_line(const fs::path& path, std::optional<position>& where,
                               std::optional<position>& first) {
  std::istringstream lines(read_bytes(path));
  std::string line, category;
  std::map<std::string, std::size_t> values;
  while (std::getline(lines, line)) {
    const auto equal = line.find('=');
    if (equal == std::string::npos) continue;
    const auto key = line.substr(0, equal);
    const auto value_text = line.substr(equal + 1);
    if (key == "category") category = value_text;
    else { std::size_t parsed{}; parse_size(value_text, parsed); values[key] = parsed; }
  }
  if (values.contains("offset")) where = position{values["offset"], values["line"], values["column"]};
  if (values.contains("first_offset")) first = position{values["first_offset"], values["first_line"], values["first_column"]};
  return category;
}

bool matches_error(const error& actual, const fs::path& expected_path) {
  std::optional<position> where, first;
  const auto category = category_from_line(expected_path, where, first);
  if (std::string(actual.category_name()) != category) return false;
  if (actual.source_position != where) return false;
  return !first.has_value() || actual.first_position == first;
}

void apply_changes(syntax_document& document, const fs::path& path) {
  std::istringstream lines(read_bytes(path));
  std::string line;
  while (std::getline(lines, line)) {
    std::istringstream fields(line);
    std::string operation, pointer, kind, literal, index;
    std::getline(fields, operation, '\t');
    std::getline(fields, pointer, '\t');
    std::getline(fields, kind, '\t');
    std::getline(fields, literal, '\t');
    const auto dotted = [&] { auto parts = split_pointer(pointer); std::string result; for (const auto& part : parts) { if (!result.empty()) result += '.'; result += part; } return result; }();
    auto item = fixture_literal(kind, literal);
    if (operation == "replace-scalar") assert(item && document.replace_scalar(dotted, item.value()));
    else if (operation == "insert-assignment") assert(item && document.insert_assignment(dotted, item.value()));
    else if (operation == "remove-assignment") assert(document.remove_assignment(dotted));
    else if (operation == "create-table") assert(document.create_table(dotted));
    else if (operation == "remove-table") assert(document.remove_table(dotted));
    else if (operation == "append-array") assert(item && document.append_array(dotted, item.value()));
    else if (operation == "remove-array-element") { std::size_t array_index{}; assert(parse_size(kind, array_index) && document.remove_array_element(dotted, array_index)); }
    else if (operation == "set-assertion") assert(document.set_assertion(dotted, kind));
    else if (operation == "remove-assertion") assert(document.remove_assertion(dotted));
  }
}

void check_case(const language_info& language, const fs::path& category,
                const fs::path& source) {
  const auto stem = source.stem().string();
  const auto base = category / stem;
  options opts; opts.language = language.selected;
  const auto limits = category / (stem + ".limits");
  if (fs::exists(limits)) {
    std::istringstream settings(read_bytes(limits));
    std::string line;
    while (std::getline(settings, line)) {
      const auto equal = line.find('='); if (equal == std::string::npos) continue;
      std::size_t number{}; parse_size(line.substr(equal + 1), number);
       const auto dimension = line.substr(0, equal);
       if (dimension == "input-bytes") opts.max_input_bytes = static_cast<std::int64_t>(number);
       else if (dimension == "nesting-depth") opts.max_nesting_depth = static_cast<std::int64_t>(number);
       else if (dimension == "total-values") opts.max_total_values = static_cast<std::int64_t>(number);
       else if (dimension == "table-entries") opts.max_table_entries = static_cast<std::int64_t>(number);
       else if (dimension == "array-elements") opts.max_array_elements = static_cast<std::int64_t>(number);
       else if (dimension == "string-bytes") opts.max_string_bytes = static_cast<std::int64_t>(number);
       else if (dimension == "key-bytes") opts.max_key_bytes = static_cast<std::int64_t>(number);
       else if (dimension == "retained-comment-bytes") opts.max_retained_comment_bytes = static_cast<std::int64_t>(number);
       else if (dimension == "output-bytes") opts.max_output_bytes = static_cast<std::int64_t>(number);
    }
  }
  const auto data = read_bytes(source);
  auto parsed = parse_syntax(data, opts);
  const auto expected_error_path = category / (stem + ".expected.error");
  if (fs::exists(expected_error_path)) {
    assert(!parsed);
    assert(matches_error(parsed.error_value(), expected_error_path));
    return;
  }
  assert(parsed);
  auto document = std::move(parsed.value());
  const auto expected_values_path = category / (stem + ".expected.values");
  if (fs::exists(expected_values_path) && !fs::exists(category / (stem + ".changes"))) {
    auto expected = expected_values(expected_values_path);
    assert(expected && document.values().equal(expected.value()));
  }
  const auto expected_output_path = category / (stem + ".expected.output");
  if (fs::exists(expected_output_path)) {
    const auto changes = category / (stem + ".changes");
    if (fs::exists(changes)) apply_changes(document, changes);
     auto output = category.filename() == "canonical" ? encode(document.values(), opts) : document.render();
    assert(output && output.value() == read_bytes(expected_output_path));
    if (fs::exists(expected_values_path)) {
      auto expected = expected_values(expected_values_path);
      assert(expected && document.values().equal(expected.value()));
    }
  }
}

}  // namespace

int main() {
  const fs::path root = fs::path(CFX_SOURCE_DIR) / "tests" / "fixtures" / "spec";
  const std::vector<language_info> languages = {{"conf", ".conf", mode::conf},
                                                {"ini", ".ini", mode::ini},
                                                {"cfx", ".cfx", mode::cfx}};
  for (const auto& language : languages) {
    for (const std::string category_name : {"valid", "invalid", "canonical", "lossless", "limits"}) {
      const auto category = root / language.name / category_name;
      for (const auto& entry : fs::directory_iterator(category)) {
        if (entry.path().extension() == language.extension) check_case(language, category, entry.path());
      }
    }
  }
  std::cout << "cfx C++ spec tests passed\n";
  return 0;
}
