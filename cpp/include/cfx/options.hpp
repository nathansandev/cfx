#pragma once

#include <cstdint>
#include <string_view>

namespace cfx {

enum class mode { auto_detect, conf, ini, cfx };

constexpr std::int64_t default_max_input_bytes = 16 * 1024 * 1024;
constexpr std::int64_t default_max_nesting_depth = 256;
constexpr std::int64_t default_max_total_values = 1'000'000;
constexpr std::int64_t default_max_table_entries = 1'000'000;
constexpr std::int64_t default_max_array_elements = 1'000'000;
constexpr std::int64_t default_max_string_bytes = 16 * 1024 * 1024;
constexpr std::int64_t default_max_key_bytes = 1024 * 1024;
constexpr std::int64_t default_max_retained_comment_bytes = 16 * 1024 * 1024;
constexpr std::int64_t default_max_output_bytes = 16 * 1024 * 1024;

struct options {
  mode language{mode::auto_detect};
  std::int64_t max_input_bytes{default_max_input_bytes};
  std::int64_t max_nesting_depth{default_max_nesting_depth};
  std::int64_t max_total_values{default_max_total_values};
  std::int64_t max_table_entries{default_max_table_entries};
  std::int64_t max_array_elements{default_max_array_elements};
  std::int64_t max_string_bytes{default_max_string_bytes};
  std::int64_t max_key_bytes{default_max_key_bytes};
  std::int64_t max_retained_comment_bytes{default_max_retained_comment_bytes};
  std::int64_t max_output_bytes{default_max_output_bytes};
};

const char* mode_name(mode selected) noexcept;
mode mode_from_extension(std::string_view filename) noexcept;

}  // namespace cfx
