#pragma once

#include "cfx/value.hpp"
#include "cfx/error.hpp"
#include "cfx/options.hpp"

#include <map>
#include <string>
#include <string_view>
#include <vector>

namespace cfx {

class config {
 public:
  config();
  explicit config(value root);

  [[nodiscard]] const value& root() const noexcept { return root_; }
  [[nodiscard]] value& mutable_root() noexcept { return root_; }
  [[nodiscard]] value_view root_view() const noexcept { return value_view(&root_); }
  [[nodiscard]] value_view lookup(std::string_view dotted_path) const noexcept;
  [[nodiscard]] value_view lookup(const std::vector<std::string>& path) const noexcept;
  [[nodiscard]] std::string_view assertion(std::string_view dotted_path) const noexcept;
  [[nodiscard]] const std::map<std::string, std::string>& assertions() const noexcept {
    return assertions_;
  }
  [[nodiscard]] bool is_open_table(std::string_view path_key) const noexcept;
  void mark_open_table(std::string path_key);
  [[nodiscard]] bool equal(const config& other) const noexcept;
  void set_assertion(std::string path, std::string name);

 private:
  value root_;
  std::map<std::string, std::string> assertions_;
  std::map<std::string, bool> open_tables_;

  friend class syntax_document;
  friend struct parse_state;
  friend bool config_equal(const config&, const config&) noexcept;
  friend result<std::string> encode(const config&, const options&);
};

[[nodiscard]] bool config_equal(const config& left,
                                const config& right) noexcept;

}  // namespace cfx
