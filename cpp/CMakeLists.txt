cmake_minimum_required(VERSION 3.20)

project(cfx_cpp VERSION 0.1.0 LANGUAGES CXX)

option(CFX_BUILD_TESTS "Build the independent C++ tests" ON)
option(CFX_ENABLE_SANITIZERS "Enable AddressSanitizer and UndefinedBehaviorSanitizer" OFF)

add_library(cfx_cpp STATIC
  src/cfx.cpp
)
add_library(cfx::cpp ALIAS cfx_cpp)

target_compile_features(cfx_cpp PUBLIC cxx_std_20)
target_include_directories(cfx_cpp
  PUBLIC
    ${CMAKE_CURRENT_SOURCE_DIR}/include
)
target_compile_options(cfx_cpp PRIVATE -Wall -Wextra -Wpedantic)

if(CFX_ENABLE_SANITIZERS)
  target_compile_options(cfx_cpp PUBLIC -fsanitize=address,undefined -fno-omit-frame-pointer)
  target_link_options(cfx_cpp PUBLIC -fsanitize=address,undefined)
endif()

if(CFX_BUILD_TESTS)
  enable_testing()
  add_executable(cfx_cpp_tests tests/unit_tests.cpp)
  target_link_libraries(cfx_cpp_tests PRIVATE cfx::cpp)
  target_compile_features(cfx_cpp_tests PRIVATE cxx_std_20)

  add_executable(cfx_cpp_spec_tests tests/spec_tests.cpp)
  target_link_libraries(cfx_cpp_spec_tests PRIVATE cfx::cpp)
  target_compile_features(cfx_cpp_spec_tests PRIVATE cxx_std_20)
  target_compile_definitions(cfx_cpp_spec_tests PRIVATE CFX_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}/..")

  if(CFX_ENABLE_SANITIZERS)
    target_compile_options(cfx_cpp_tests PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(cfx_cpp_tests PRIVATE -fsanitize=address,undefined)
    target_compile_options(cfx_cpp_spec_tests PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(cfx_cpp_spec_tests PRIVATE -fsanitize=address,undefined)
  endif()

  add_test(NAME cfx_cpp_unit COMMAND cfx_cpp_tests)
  add_test(NAME cfx_cpp_spec_tests COMMAND cfx_cpp_spec_tests)
endif()
