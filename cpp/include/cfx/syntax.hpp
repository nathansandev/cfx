#pragma once

#include "cfx/document.hpp"
#include "cfx/error.hpp"
#include "cfx/options.hpp"

#include <cstdint>
#include <string>
#include <string_view>
#include <vector>

namespace cfx {

enum class syntax_node_kind {
  document,
  bom,
  trivia,
  comment,
  section,
  array_section,
  array_entry,
  array_separator,
  assignment,
  value,
};

class syntax_document;

class syntax_node_view {
 public:
  // This is a non-owning handle. Keep its syntax_document owner alive and
  // reacquire it after an edit when a current range is required.
  syntax_node_view() noexcept = default;
  [[nodiscard]] bool valid() const noexcept;
  [[nodiscard]] bool removed() const noexcept;
  [[nodiscard]] syntax_node_kind kind() const noexcept;
  [[nodiscard]] std::size_t start() const noexcept;
  [[nodiscard]] std::size_t end() const noexcept;
  [[nodiscard]] std::string_view path() const noexcept;
  [[nodiscard]] std::string_view key() const noexcept;
  [[nodiscard]] std::string_view text() const noexcept;
  [[nodiscard]] value_view value() const noexcept;

 private:
  const syntax_document* owner_{};
  std::uint64_t id_{};
  syntax_node_view(const syntax_document* owner, std::uint64_t id) noexcept
      : owner_(owner), id_(id) {}
  friend class syntax_document;
};

class syntax_document {
 public:
  struct implementation;

  syntax_document();
  syntax_document(syntax_document&&) noexcept;
  syntax_document& operator=(syntax_document&&) noexcept;
  syntax_document(const syntax_document&) = delete;
  syntax_document& operator=(const syntax_document&) = delete;
  ~syntax_document();

  [[nodiscard]] mode language() const noexcept;
  [[nodiscard]] std::string_view source() const noexcept;
  [[nodiscard]] const document& values() const noexcept;
  [[nodiscard]] document copy_values() const;
  [[nodiscard]] syntax_node_view root() const noexcept;
  [[nodiscard]] syntax_node_view lookup(std::string_view dotted_path) const noexcept;

  result<std::string> render() const;
  result<void> replace_scalar(std::string_view path, const value& replacement);
  result<void> insert_assignment(std::string_view path, const value& replacement);
  result<void> remove_assignment(std::string_view path);
  result<void> create_table(std::string_view path);
  result<void> remove_table(std::string_view path);
  result<void> append_array(std::string_view path, const value& replacement);
  result<void> remove_array_element(std::string_view path, std::size_t index);
  result<void> append_array_entry(std::string_view path, const value& replacement);
  result<void> remove_array_entry(std::string_view path, std::size_t index);
  result<void> set_assertion(std::string_view path, std::string_view assertion);
  result<void> remove_assertion(std::string_view path);

 private:
  implementation* impl_{};

  explicit syntax_document(implementation* implementation) noexcept
      : impl_(implementation) {}
  friend result<syntax_document> parse_syntax(std::string_view, const options&);
  friend result<syntax_document> parse_syntax_file(std::string_view, const options&);
  friend class syntax_node_view;
};

}  // namespace cfx
