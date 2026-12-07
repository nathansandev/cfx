#include "cfx/encoder.hpp"
#include "cfx/parser.hpp"
#include "cfx/version.hpp"

#ifdef NDEBUG
#undef NDEBUG
#endif
#include <cassert>
#include <chrono>
#include <cstdint>
#include <filesystem>
#include <fstream>
#include <string>

using namespace cfx;

namespace {

void test_file_apis() {
  namespace fs = std::filesystem;
  const auto stamp = std::chrono::steady_clock::now().time_since_epoch().count();
  const auto directory = fs::temp_directory_path() /
                         ("cfx-cpp-unit-" + std::to_string(stamp));
  assert(fs::create_directory(directory));
  const auto filename = (directory / "settings.CFX").string();
  const std::string source = "\xef\xbb\xbfport = 8080\n";
  {
    std::ofstream file(filename, std::ios::binary);
    file.write(source.data(), static_cast<std::streamsize>(source.size()));
    file.close();
    assert(file);
  }

  options opts;
  opts.max_input_bytes = static_cast<std::int64_t>(source.size());
  auto config = parse_file(filename, opts);
  assert(config && config.value().lookup("port").as_int64().value() == 8080);
  auto syntax = parse_syntax_file(filename, opts);
  assert(syntax && syntax.value().source() == source);

  options memory_options = opts;
  memory_options.language = mode::cfx;
  for (const std::int64_t limit : {0, 1, 2, 3, 5}) {
    opts.max_input_bytes = limit;
    memory_options.max_input_bytes = limit;
    auto memory = parse_text(source, memory_options);
    auto file = parse_file(filename, opts);
    auto syntax_file = parse_syntax_file(filename, opts);
    assert(!memory && !file && !syntax_file);
    assert(file.error_value().category == error_category::resource_limit);
    assert(syntax_file.error_value().category == error_category::resource_limit);
    assert(file.error_value().filename == filename);
    assert(syntax_file.error_value().filename == filename);
    assert(file.error_value().source_position == memory.error_value().source_position);
    assert(syntax_file.error_value().source_position == memory.error_value().source_position);
  }

  const auto bad_filename = (directory / "invalid.cfx").string();
  {
    std::ofstream file(bad_filename);
    file << "port = [";
    file.close();
    assert(file);
  }
  opts = options{};
  auto invalid = parse_file(bad_filename, opts);
  auto invalid_syntax = parse_syntax_file(bad_filename, opts);
  assert(!invalid && invalid.error_value().filename == bad_filename);
  assert(!invalid_syntax && invalid_syntax.error_value().filename == bad_filename);
  assert(invalid.error_value().source_position.has_value());
  assert(invalid.error_value().source_position == invalid_syntax.error_value().source_position);

  const auto missing_filename = (directory / "missing.cfx").string();
  auto missing = parse_file(missing_filename, opts);
  assert(!missing && missing.error_value().category == error_category::io_failure);
  assert(missing.error_value().filename == missing_filename);

  const auto output = (directory / "output.cfx").string();
  assert(encode_file(config.value(), output, opts));
  auto loaded = parse_file(output, opts);
  assert(loaded && config_equal(loaded.value(), config.value()));
#ifdef __linux__
  if (fs::is_character_file("/dev/full")) {
    opts.language = mode::cfx;
    auto full = encode_file(config.value(), "/dev/full", opts);
    assert(!full && full.error_value().category == error_category::io_failure);
    assert(full.error_value().filename == "/dev/full");
  }
#endif
  fs::remove_all(directory);
}

}  // namespace

int main() {
  assert(cfx::version_string() == CFX_EXPECT_VERSION);
  test_file_apis();
  options cfx_options;
  cfx_options.language = mode::cfx;
  result<config> from_text = parse_text("port = 8080\n", cfx_options);
  assert(from_text && from_text.value().lookup("port").as_int64().value() == 8080);
  auto parsed = parse_syntax_text("name = \"one\"\ncount = 9007199254740991\n", cfx_options);
  assert(parsed);
  syntax_document document = std::move(parsed.value());
  auto name = document.values().lookup("name");
  assert(name.valid() && name.string_value() == "one");
  auto count = document.values().lookup("count");
  assert(count.as_double());
  assert(!count.as_float());

  auto stable_node = document.lookup("name");
  assert(stable_node.valid());
  assert(document.replace_scalar("name", value("two")));
  assert(stable_node.removed() || stable_node.text().empty());

  auto moved = std::move(document);
  assert(moved.values().lookup("name").string_value() == "two");
  assert(moved.render());

  options ini_options;
  ini_options.language = mode::ini;
  auto invalid = parse_text("[section]\nvalue: 1\n", ini_options);
  assert(!invalid);
  assert(invalid.error_value().category == error_category::unexpected_token);
  assert(invalid.error_value().source_position.has_value());

  options conf_options;
  conf_options.language = mode::conf;
  auto editable = parse_syntax_text("host = example.com\n", conf_options);
  assert(editable);
  assert(editable.value().replace_scalar("host", value("example.org")));
  assert(editable.value().insert_assignment("port", value("8080")));
  assert(editable.value().lookup("host").value().string_value() == "example.org");
  assert(editable.value().lookup("port").value().string_value() == "8080");

  auto scoped = parse_syntax_text("root = one\n[section]\nvalue = two", conf_options);
  assert(scoped);
  assert(scoped.value().insert_assignment("new", value("three")));
  assert(scoped.value().insert_assignment("section.added", value("four")));
  assert(scoped.value().render());

  options ini_pair = ini_options;
  auto pair = parse_text("value = \"\\uD83D\\uDE00\"\n", ini_pair);
  assert(pair && pair.value().lookup("value").string_value() == "\xF0\x9F\x98\x80");
  auto bad_pair = parse_text("value = \"\\uD800\"\n", ini_pair);
  assert(!bad_pair && bad_pair.error_value().category == error_category::invalid_escape);

  auto bad_escape = parse_text("x = \"\\q\"\n", cfx_options);
  assert(!bad_escape && bad_escape.error_value().category == error_category::invalid_escape);
  assert((bad_escape.error_value().source_position == position{5, 1, 6}));
  auto long_escape = parse_text("x = \"aaaaa\\q\"\n", cfx_options);
  assert(!long_escape && long_escape.error_value().category == error_category::invalid_escape);
  assert((long_escape.error_value().source_position == position{10, 1, 11}));

  auto underflow = parse_text("x = 1e-400\n", cfx_options);
  assert(!underflow && underflow.error_value().category == error_category::float_underflow);

  auto exact_float = parse_text("x: float = 9007199254740994\n", cfx_options);
  assert(exact_float);
  auto inexact_float = parse_text("x: float = 9007199254740993\n", cfx_options);
  assert(!inexact_float && inexact_float.error_value().category == error_category::type_assertion_mismatch);

  auto unterminated_comment = parse_text("x = 1 /*", cfx_options);
  assert(!unterminated_comment && unterminated_comment.error_value().category == error_category::unexpected_token);

  auto continuation = parse_text("key = first\n  continuation\n", ini_options);
  assert(!continuation && continuation.error_value().category == error_category::unexpected_token);
  auto indented = parse_text("[Section]\n key = value#tail\n", ini_options);
  assert(indented && indented.value().lookup("Section.key").string_value() == "value#tail");

  auto raw_tab = parse_text("key = one\ttwo\n", conf_options);
  assert(!raw_tab && raw_tab.error_value().category == error_category::unexpected_token);

  options comment_limit = cfx_options;
  comment_limit.max_retained_comment_bytes = 3;
  auto retained_comment = parse_syntax_text("# comment\nvalue = 1\n", comment_limit);
  assert(!retained_comment && retained_comment.error_value().category == error_category::resource_limit);
  auto discarded_comment = parse_text("# comment\nvalue = 1\n", comment_limit);
  assert(discarded_comment && discarded_comment.value().lookup("value").as_int64().value() == 1);
  for (const auto language : {mode::conf, mode::ini}) {
    comment_limit.language = language;
    auto semantic = parse_text("value = one # comment\n", comment_limit);
    auto syntax = parse_syntax_text("value = one # comment\n", comment_limit);
    assert(semantic && semantic.value().lookup("value").string_value() == "one");
    assert(!syntax && syntax.error_value().category == error_category::resource_limit);
  }

  auto quoted = parse_syntax_text("\"quoted:key\": string = \"value\"\n", cfx_options);
  assert(quoted);
  assert(quoted.value().set_assertion("quoted:key", "string"));
  assert(quoted.value().remove_assertion("quoted:key"));

  auto dotted = parse_syntax_text("\"a.b\": string = \"value\"\n", cfx_options);
  assert(dotted);
  auto dotted_document = dotted.value().copy_values();
  auto dotted_output = encode(dotted_document, cfx_options);
  assert(dotted_output && dotted_output.value().find("\"a.b\":string") != std::string::npos);

  options limit_options = cfx_options;
  limit_options.max_input_bytes = 1;
  auto limited = parse_text("x = 1\n", limit_options);
  assert(!limited);
  assert(limited.error_value().category == error_category::resource_limit);

  auto semantic = moved.copy_values();
  options encode_options = cfx_options;
  auto encoded = encode(semantic, encode_options);
  assert(encoded);
  assert(encoded.value().find("name") != std::string::npos);

  auto floats = parse_text("above = 1e21\nhigh = 1e20\nbelow = 0.0000001\n", cfx_options);
  assert(floats);
  auto floats_out = encode(floats.value(), cfx_options);
  assert(floats_out);
  assert(floats_out.value() == "above = 1e21\nbelow = 1e-7\nhigh = 100000000000000000000.0\n");

  auto ini_edit = parse_syntax_text("[server]\nhost = example.com\nport = 8080\n", ini_options);
  assert(ini_edit);
  assert(ini_edit.value().replace_scalar("server.host", value("example.org")));
  assert(ini_edit.value().replace_scalar("server.port", value("9090")));
  assert(ini_edit.value().insert_assignment("server.size", value("100")));
  auto ini_rendered = ini_edit.value().render();
  assert(ini_rendered);
  assert(ini_rendered.value() == "[server]\nhost = example.org\nport = 9090\nsize = 100\n");

  auto asserted = parse_syntax_text("count: int = 3\nname = \"x\"\n", cfx_options);
  assert(asserted);
  assert(asserted.value().set_assertion("name", "string"));
  assert(asserted.value().remove_assertion("count"));
  auto asserted_out = asserted.value().render();
  assert(asserted_out);
  assert(asserted_out.value() == "count = 3\nname: string = \"x\"\n");

  const char* array_source =
      "[[products]]\n"
      "name: STRING = \"Hammer\"\n"
      "price = 10\n"
      "[products.details]\n"
      "sku = \"HAM\"\n"
      "---\n"
      "name = \"Nail\"\n"
      "price = 5\n";
  auto arrays = parse_syntax_text(array_source, cfx_options);
  assert(arrays);
  auto products = arrays.value().values().lookup("products");
  assert(products.valid() && products.kind() == value_kind::array && products.size() == 2);
  assert(arrays.value().values().lookup("products[0].name").string_value() == "Hammer");
  assert(arrays.value().values().lookup("products[1].name").string_value() == "Nail");
  assert(arrays.value().values().assertion("products[0].name") == "string");
  assert(arrays.value().lookup("products[0].name").valid());

  auto insertions = parse_syntax_text(
      "\xef\xbb\xbf[settings]\n  enabled = true\n"
      "[[settings.products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n",
      cfx_options);
  assert(insertions);
  auto& inserted = insertions.value();
  assert(inserted.insert_assignment("port", value(std::int64_t{8080})));
  assert(inserted.insert_assignment("settings.kind", value("store")));
  assert(inserted.insert_assignment("settings.products[0].count", value(std::int64_t{3})));
  assert(inserted.insert_assignment("settings.products[1].count", value(std::int64_t{5})));
  assert(inserted.values().lookup("port").as_int64().value() == 8080);
  assert(inserted.values().lookup("settings.kind").string_value() == "store");
  assert(inserted.values().lookup("settings.products[0].count").as_int64().value() == 3);
  assert(inserted.values().lookup("settings.products[1].count").as_int64().value() == 5);
  assert(inserted.source().starts_with("\xef\xbb\xbfport = 8080\n[settings]\n"
                                      "  enabled = true\n  kind = \"store\"\n"
                                      "[[settings.products]]\n"));
  const std::string unchanged(inserted.source());
  assert(!inserted.insert_assignment("settings.products[2].count", value(std::int64_t{8})));
  assert(inserted.source() == unchanged);

  auto nested_arrays = parse_text("values = [[1], [2]]\n", cfx_options);
  assert(nested_arrays);
  assert(nested_arrays.value().lookup("values[0][0]").as_int64().value() == 1);
  auto hyphen_keys = parse_text("---- = 5\n---abc = 6\n", cfx_options);
  assert(hyphen_keys);
  assert(hyphen_keys.value().lookup("----").as_int64().value() == 5);
  auto quoted_separator_key = parse_text("\"---\" = 5\n", cfx_options);
  assert(quoted_separator_key);
  auto quoted_separator_output = encode(quoted_separator_key.value(), cfx_options);
  assert(quoted_separator_output && quoted_separator_output.value() == "\"---\" = 5\n");
  auto misplaced_separator = parse_text("---\n", cfx_options);
  assert(!misplaced_separator &&
         misplaced_separator.error_value().category == error_category::unexpected_token);

  auto canonical_arrays = parse_text(
      "z = 1\n[[products]]\nprice = 10\nname = \"Hammer\"\n---\nname = \"Nail\"\nprice = 5\n",
      cfx_options);
  assert(canonical_arrays);
  auto canonical_array_output = encode(canonical_arrays.value(), cfx_options);
  assert(canonical_array_output);
  assert(canonical_array_output.value() ==
         "z = 1\n\n[[products]]\nname = \"Hammer\"\nprice = 10\n\n---\nname = \"Nail\"\nprice = 5\n");

  auto array_edits = parse_syntax_text(
      "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n",
      cfx_options);
  assert(array_edits);
  assert(array_edits.value().append_array_table_entry("products", value::table({})));
  assert(array_edits.value().remove_array_table_entry("products", 1));
  auto array_edit_output = array_edits.value().render();
  assert(array_edit_output);
  assert(array_edit_output.value() == "[[products]]\nname = \"Hammer\"\n---\n");

  options array_limit = cfx_options;
  array_limit.max_array_elements = 1;
  auto limited_entries = parse_text(
      "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n", array_limit);
  assert(!limited_entries && limited_entries.error_value().category == error_category::resource_limit);
  return 0;
}
