cmake_minimum_required(VERSION 3.20)

project(cfx_cpp LANGUAGES CXX)

include(${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXGitVersion.cmake)
include(${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPkgConfig.cmake)

function(cfx_cpp_enable_test_assertions target)
  if(MSVC)
    target_compile_options(${target} PRIVATE /UNDEBUG)
  else()
    target_compile_options(${target} PRIVATE -UNDEBUG)
  endif()
endfunction()

include(GNUInstallDirs)
include(CMakePackageConfigHelpers)

option(CFX_BUILD_TESTS "Build the independent C++ tests" ON)
option(CFX_ENABLE_SANITIZERS "Enable AddressSanitizer and UndefinedBehaviorSanitizer" OFF)

add_library(cfx_cpp
  src/cfx.cpp
)
add_library(cfx::cpp ALIAS cfx_cpp)
set_target_properties(cfx_cpp PROPERTIES
  EXPORT_NAME cpp
  WINDOWS_EXPORT_ALL_SYMBOLS ON
)

target_compile_features(cfx_cpp PUBLIC cxx_std_20)
target_compile_definitions(cfx_cpp PUBLIC CFX_USE_GENERATED_VERSION=1)
target_include_directories(cfx_cpp
  PUBLIC
    $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/include>
    $<INSTALL_INTERFACE:${CMAKE_INSTALL_INCLUDEDIR}>
)
if(MSVC)
  target_compile_options(cfx_cpp PRIVATE /W4)
else()
  target_compile_options(cfx_cpp PRIVATE -Wall -Wextra -Wpedantic)
endif()

if(CFX_ENABLE_SANITIZERS)
  target_compile_options(cfx_cpp PUBLIC -fsanitize=address,undefined -fno-omit-frame-pointer)
  target_link_options(cfx_cpp PUBLIC -fsanitize=address,undefined)
endif()

install(TARGETS cfx_cpp EXPORT CFXCppTargets
  ARCHIVE DESTINATION ${CMAKE_INSTALL_LIBDIR}
  LIBRARY DESTINATION ${CMAKE_INSTALL_LIBDIR}
  RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
  INCLUDES DESTINATION ${CMAKE_INSTALL_INCLUDEDIR}
)
install(DIRECTORY include/cfx DESTINATION ${CMAKE_INSTALL_INCLUDEDIR})
install(EXPORT CFXCppTargets
  FILE CFXCppTargets.cmake
  NAMESPACE cfx::
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXCpp
)
configure_package_config_file(cmake/CFXCppConfig.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCppConfig.cmake
  INSTALL_DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXCpp
)
configure_file(
  ${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPackageVersion.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCppConfigVersion.cmake
  @ONLY
)
install(FILES
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCppConfig.cmake
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCppConfigVersion.cmake
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXCpp
)
cfx_install_pkg_config(
  "${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPkgConfig.pc.in"
  cfx-cpp "CFX C++ configuration library" "-lcfx_cpp" "" "-std=c++20"
)

if(CFX_BUILD_TESTS)
  enable_testing()
  add_executable(cfx_cpp_tests tests/unit_tests.cpp)
  target_link_libraries(cfx_cpp_tests PRIVATE cfx::cpp)
  target_compile_features(cfx_cpp_tests PRIVATE cxx_std_20)
  target_compile_definitions(cfx_cpp_tests PRIVATE "CFX_EXPECT_VERSION=\"${CFX_VERSION}\"")

  add_executable(cfx_cpp_spec_tests tests/spec_tests.cpp)
  target_link_libraries(cfx_cpp_spec_tests PRIVATE cfx::cpp)
  target_compile_features(cfx_cpp_spec_tests PRIVATE cxx_std_20)
  target_compile_definitions(cfx_cpp_spec_tests PRIVATE CFX_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}/..")
  cfx_cpp_enable_test_assertions(cfx_cpp_tests)
  cfx_cpp_enable_test_assertions(cfx_cpp_spec_tests)

  if(CFX_ENABLE_SANITIZERS)
    target_compile_options(cfx_cpp_tests PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(cfx_cpp_tests PRIVATE -fsanitize=address,undefined)
    target_compile_options(cfx_cpp_spec_tests PRIVATE -fsanitize=address,undefined -fno-omit-frame-pointer)
    target_link_options(cfx_cpp_spec_tests PRIVATE -fsanitize=address,undefined)
  endif()

  add_test(NAME cfx_cpp_unit COMMAND cfx_cpp_tests)
  add_test(NAME cfx_cpp_spec_tests COMMAND cfx_cpp_spec_tests)
endif()
