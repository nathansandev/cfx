#pragma once

#include <cstdint>
#include "cfx/error.hpp"
#include <map>
#include <memory>
#include <string>
#include <string_view>
#include <variant>
#include <vector>

namespace cfx {

struct null_value {};
class value;

struct array_value {
  std::vector<value> elements;
};

struct table_value {
  std::map<std::string, value> entries;
};

enum class value_kind { string, integer, floating, boolean, null, array, table };

const char* value_kind_name(value_kind kind) noexcept;

class value {
 public:
  using array_ptr = std::shared_ptr<array_value>;
  using table_ptr = std::shared_ptr<table_value>;

  value();
  value(const value& other);
  value& operator=(const value& other);
  value(value&&) noexcept = default;
  value& operator=(value&&) noexcept = default;
  value(std::string text);
  value(const char* text);
  value(std::int64_t integer);
  value(double floating);
  value(bool boolean);
  value(null_value);

  static value array(std::vector<value> elements);
  static value table(std::map<std::string, value> entries);

  [[nodiscard]] value_kind kind() const noexcept;
  [[nodiscard]] const std::string* string_value() const noexcept;
  [[nodiscard]] const std::int64_t* integer_value() const noexcept;
  [[nodiscard]] const double* floating_value() const noexcept;
  [[nodiscard]] const bool* boolean_value() const noexcept;
  [[nodiscard]] const std::vector<value>* array_elements() const noexcept;
  [[nodiscard]] const std::map<std::string, value>* table_entries() const noexcept;
  [[nodiscard]] std::vector<value>* mutable_array_elements() noexcept;
  [[nodiscard]] std::map<std::string, value>* mutable_table_entries() noexcept;

  friend bool operator==(const value&, const value&) noexcept;

 private:
  std::variant<std::string, std::int64_t, double, bool, null_value, array_ptr,
               table_ptr>
      data_;
};

class value_view {
 public:
  // A value_view borrows the value storage. It is valid only while the owning
  // document/value remains alive and is not replaced by an edit.
  value_view() noexcept = default;
  explicit value_view(const value* owner) noexcept : owner_(owner) {}

  [[nodiscard]] bool valid() const noexcept { return owner_ != nullptr; }
  [[nodiscard]] value_kind kind() const noexcept;
  [[nodiscard]] std::string_view string_value() const noexcept;
  [[nodiscard]] bool integer_value(std::int64_t& output) const noexcept;
  [[nodiscard]] bool floating_value(double& output) const noexcept;
  [[nodiscard]] bool boolean_value(bool& output) const noexcept;
  [[nodiscard]] std::size_t size() const noexcept;
  [[nodiscard]] value_view at(std::size_t index) const noexcept;
  [[nodiscard]] value_view at(std::string_view key) const noexcept;
  [[nodiscard]] result<std::int64_t> as_int64() const;
  [[nodiscard]] result<std::uint64_t> as_uint64() const;
  [[nodiscard]] result<double> as_double() const;
  [[nodiscard]] result<float> as_float() const;

 private:
  const value* owner_{};
};

[[nodiscard]] bool value_equal(const value& left, const value& right) noexcept;

}  // namespace cfx
