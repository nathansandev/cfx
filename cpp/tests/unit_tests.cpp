#include "cfx/encoder.hpp"
#include "cfx/parser.hpp"
#include "cfx/version.hpp"

#include <cassert>
#include <cstdint>
#include <string>

using namespace cfx;

int main() {
  assert(cfx::version_string() == CFX_EXPECT_VERSION);
  options cfx_options;
  cfx_options.language = mode::cfx;
  auto parsed = parse_syntax("name = \"one\"\ncount = 9007199254740991\n", cfx_options);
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
  auto invalid = parse_document("[section]\nvalue: 1\n", ini_options);
  assert(!invalid);
  assert(invalid.error_value().category == error_category::unexpected_token);
  assert(invalid.error_value().source_position.has_value());

  options conf_options;
  conf_options.language = mode::conf;
  auto editable = parse_syntax("host = example.com\n", conf_options);
  assert(editable);
  assert(editable.value().replace_scalar("host", value("example.org")));
  assert(editable.value().insert_assignment("port", value("8080")));
  assert(editable.value().lookup("host").value().string_value() == "example.org");
  assert(editable.value().lookup("port").value().string_value() == "8080");

  auto scoped = parse_syntax("root = one\n[section]\nvalue = two", conf_options);
  assert(scoped);
  assert(scoped.value().insert_assignment("new", value("three")));
  assert(scoped.value().insert_assignment("section.added", value("four")));
  assert(scoped.value().render());

  options ini_pair = ini_options;
  auto pair = parse_document("value = \"\\uD83D\\uDE00\"\n", ini_pair);
  assert(pair && pair.value().lookup("value").string_value() == "\xF0\x9F\x98\x80");
  auto bad_pair = parse_document("value = \"\\uD800\"\n", ini_pair);
  assert(!bad_pair && bad_pair.error_value().category == error_category::invalid_escape);

  auto bad_escape = parse_document("x = \"\\q\"\n", cfx_options);
  assert(!bad_escape && bad_escape.error_value().category == error_category::invalid_escape);
  assert((bad_escape.error_value().source_position == position{5, 1, 6}));
  auto long_escape = parse_document("x = \"aaaaa\\q\"\n", cfx_options);
  assert(!long_escape && long_escape.error_value().category == error_category::invalid_escape);
  assert((long_escape.error_value().source_position == position{10, 1, 11}));

  auto underflow = parse_document("x = 1e-400\n", cfx_options);
  assert(!underflow && underflow.error_value().category == error_category::float_underflow);

  auto exact_float = parse_document("x: float = 9007199254740994\n", cfx_options);
  assert(exact_float);
  auto inexact_float = parse_document("x: float = 9007199254740993\n", cfx_options);
  assert(!inexact_float && inexact_float.error_value().category == error_category::type_assertion_mismatch);

  auto unterminated_comment = parse_document("x = 1 /*", cfx_options);
  assert(!unterminated_comment && unterminated_comment.error_value().category == error_category::unexpected_token);

  auto continuation = parse_document("key = first\n  continuation\n", ini_options);
  assert(!continuation && continuation.error_value().category == error_category::unexpected_token);
  auto indented = parse_document("[Section]\n key = value#tail\n", ini_options);
  assert(indented && indented.value().lookup("Section.key").string_value() == "value#tail");

  auto raw_tab = parse_document("key = one\ttwo\n", conf_options);
  assert(!raw_tab && raw_tab.error_value().category == error_category::unexpected_token);

  options comment_limit = cfx_options;
  comment_limit.max_retained_comment_bytes = 3;
  auto retained_comment = parse_syntax("# comment\nvalue = 1\n", comment_limit);
  assert(!retained_comment && retained_comment.error_value().category == error_category::resource_limit);

  auto quoted = parse_syntax("\"quoted:key\": string = \"value\"\n", cfx_options);
  assert(quoted);
  assert(quoted.value().set_assertion("quoted:key", "string"));
  assert(quoted.value().remove_assertion("quoted:key"));

  auto dotted = parse_syntax("\"a.b\": string = \"value\"\n", cfx_options);
  assert(dotted);
  auto dotted_document = dotted.value().copy_values();
  auto dotted_output = encode(dotted_document, cfx_options);
  assert(dotted_output && dotted_output.value().find("\"a.b\":string") != std::string::npos);

  options limit_options = cfx_options;
  limit_options.max_input_bytes = 1;
  auto limited = parse_document("x = 1\n", limit_options);
  assert(!limited);
  assert(limited.error_value().category == error_category::resource_limit);

  auto semantic = moved.copy_values();
  options encode_options = cfx_options;
  auto encoded = encode(semantic, encode_options);
  assert(encoded);
  assert(encoded.value().find("name") != std::string::npos);

  auto floats = parse_document("above = 1e21\nhigh = 1e20\nbelow = 0.0000001\n", cfx_options);
  assert(floats);
  auto floats_out = encode(floats.value(), cfx_options);
  assert(floats_out);
  assert(floats_out.value() == "above = 1e21\nbelow = 1e-7\nhigh = 100000000000000000000.0\n");

  auto ini_edit = parse_syntax("[server]\nhost = example.com\nport = 8080\n", ini_options);
  assert(ini_edit);
  assert(ini_edit.value().replace_scalar("server.host", value("example.org")));
  assert(ini_edit.value().replace_scalar("server.port", value("9090")));
  assert(ini_edit.value().insert_assignment("server.size", value("100")));
  auto ini_rendered = ini_edit.value().render();
  assert(ini_rendered);
  assert(ini_rendered.value() == "[server]\nhost = example.org\nport = 9090\nsize = 100\n");

  auto asserted = parse_syntax("count: int = 3\nname = \"x\"\n", cfx_options);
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
  auto arrays = parse_syntax(array_source, cfx_options);
  assert(arrays);
  auto products = arrays.value().values().lookup("products");
  assert(products.valid() && products.kind() == value_kind::array && products.size() == 2);
  assert(arrays.value().values().lookup("products[0].name").string_value() == "Hammer");
  assert(arrays.value().values().lookup("products[1].name").string_value() == "Nail");
  assert(arrays.value().values().assertion("products[0].name") == "string");
  assert(arrays.value().lookup("products[0].name").valid());

  auto nested_arrays = parse_document("values = [[1], [2]]\n", cfx_options);
  assert(nested_arrays);
  assert(nested_arrays.value().lookup("values[0][0]").as_int64().value() == 1);
  auto hyphen_keys = parse_document("---- = 5\n---abc = 6\n", cfx_options);
  assert(hyphen_keys);
  assert(hyphen_keys.value().lookup("----").as_int64().value() == 5);
  auto quoted_separator_key = parse_document("\"---\" = 5\n", cfx_options);
  assert(quoted_separator_key);
  auto quoted_separator_output = encode(quoted_separator_key.value(), cfx_options);
  assert(quoted_separator_output && quoted_separator_output.value() == "\"---\" = 5\n");
  auto misplaced_separator = parse_document("---\n", cfx_options);
  assert(!misplaced_separator &&
         misplaced_separator.error_value().category == error_category::unexpected_token);

  auto canonical_arrays = parse_document(
      "z = 1\n[[products]]\nprice = 10\nname = \"Hammer\"\n---\nname = \"Nail\"\nprice = 5\n",
      cfx_options);
  assert(canonical_arrays);
  auto canonical_array_output = encode(canonical_arrays.value(), cfx_options);
  assert(canonical_array_output);
  assert(canonical_array_output.value() ==
         "z = 1\n\n[[products]]\nname = \"Hammer\"\nprice = 10\n\n---\nname = \"Nail\"\nprice = 5\n");

  auto array_edits = parse_syntax(
      "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n",
      cfx_options);
  assert(array_edits);
  assert(array_edits.value().append_array_entry("products", value::table({})));
  assert(array_edits.value().remove_array_entry("products", 1));
  auto array_edit_output = array_edits.value().render();
  assert(array_edit_output);
  assert(array_edit_output.value() == "[[products]]\nname = \"Hammer\"\n---\n");

  options array_limit = cfx_options;
  array_limit.max_array_elements = 1;
  auto limited_entries = parse_document(
      "[[products]]\nname = \"Hammer\"\n---\nname = \"Nail\"\n", array_limit);
  assert(!limited_entries && limited_entries.error_value().category == error_category::resource_limit);
  return 0;
}
