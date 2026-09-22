#pragma once

#include <cstddef>
#include <optional>
#include <string>
#include <utility>

namespace cfx {

enum class error_category {
  invalid_mode,
  invalid_utf8,
  unexpected_token,
  invalid_key,
  invalid_string,
  invalid_escape,
  invalid_number,
  integer_overflow,
  float_underflow,
  non_finite_float,
  duplicate_key,
  duplicate_or_conflicting_section,
  scalar_table_conflict,
  type_assertion_mismatch,
  unknown_type_assertion,
  resource_limit,
  unsupported_representation,
  io_failure,
  invalid_edit_operation,
  abi_misuse,
};

const char* error_category_name(error_category category) noexcept;

struct position {
  std::size_t offset{};
  std::size_t line{};
  std::size_t column{};

  friend bool operator==(const position&, const position&) = default;
};

struct error {
  error_category category{error_category::unexpected_token};
  std::optional<position> source_position;
  std::optional<position> first_position;
  std::string filename;
  std::string message;

  [[nodiscard]] const char* category_name() const noexcept {
    return error_category_name(category);
  }
};

// Public operations return result<T> rather than throwing.  An operation has
// either one value or one structured error; callers can inspect the category
// without parsing diagnostic prose.  The library catches allocation failures
// at its public entry points and reports them as resource-limit errors.
template <typename T>
class result {
 public:
  result(const T& value) : value_(value) {}
  result(T&& value) : value_(std::move(value)) {}
  result(const error& failure) : error_(failure) {}
  result(error&& failure) : error_(std::move(failure)) {}

  [[nodiscard]] bool has_value() const noexcept { return value_.has_value(); }
  [[nodiscard]] explicit operator bool() const noexcept { return has_value(); }
  [[nodiscard]] const T& value() const& { return *value_; }
  [[nodiscard]] T& value() & { return *value_; }
  [[nodiscard]] T&& value() && { return std::move(*value_); }
  [[nodiscard]] const error& error_value() const& { return *error_; }
  [[nodiscard]] error& error_value() & { return *error_; }

 private:
  std::optional<T> value_;
  std::optional<error> error_;
};

template <>
class result<void> {
 public:
  result() noexcept = default;
  result(const error& failure) : error_(failure) {}
  result(error&& failure) : error_(std::move(failure)) {}

  [[nodiscard]] bool has_value() const noexcept { return !error_.has_value(); }
  [[nodiscard]] explicit operator bool() const noexcept { return has_value(); }
  [[nodiscard]] const error& error_value() const& { return *error_; }
  [[nodiscard]] error& error_value() & { return *error_; }

 private:
  std::optional<error> error_;
};

template <typename T>
result<T> failure(error_category category, std::string message,
                  std::optional<position> where = std::nullopt) {
  return result<T>(error{category, where, std::nullopt, {}, std::move(message)});
}

inline result<void> failure_void(error_category category, std::string message,
                                 std::optional<position> where = std::nullopt) {
  return result<void>(error{category, where, std::nullopt, {}, std::move(message)});
}

}  // namespace cfx
