cmake_minimum_required(VERSION 3.16)
project(cfx LANGUAGES C)

include(${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXGitVersion.cmake)

function(cfx_enable_test_assertions target)
  if(MSVC)
    target_compile_options(${target} PRIVATE /UNDEBUG)
  else()
    target_compile_options(${target} PRIVATE -UNDEBUG)
  endif()
endfunction()

include(GNUInstallDirs)
include(CMakePackageConfigHelpers)

set(CMAKE_C_STANDARD 17)
set(CMAKE_C_STANDARD_REQUIRED ON)
set(CMAKE_C_EXTENSIONS OFF)
option(CFX_ENABLE_SANITIZERS "Enable AddressSanitizer and UndefinedBehaviorSanitizer" OFF)

add_library(cfx src/cfx.c)
add_library(cfx::c ALIAS cfx)
set_target_properties(cfx PROPERTIES
  EXPORT_NAME c
  WINDOWS_EXPORT_ALL_SYMBOLS ON
  POSITION_INDEPENDENT_CODE ON
)
target_include_directories(cfx PUBLIC
  $<BUILD_INTERFACE:${CMAKE_CURRENT_SOURCE_DIR}/../abi>
  $<INSTALL_INTERFACE:${CMAKE_INSTALL_INCLUDEDIR}>
)
target_compile_definitions(cfx PUBLIC CFX_USE_GENERATED_VERSION=1)
if(MSVC)
  target_compile_options(cfx PRIVATE /W4)
else()
  target_compile_options(cfx PRIVATE -Wall -Wextra -Wpedantic -Wconversion -Wshadow)
endif()
if(UNIX)
  target_link_libraries(cfx PRIVATE m)
endif()
if(CFX_ENABLE_SANITIZERS)
  target_compile_options(cfx PUBLIC -fsanitize=address,undefined -fno-omit-frame-pointer)
  target_link_options(cfx PUBLIC -fsanitize=address,undefined)
endif()
install(TARGETS cfx EXPORT CFXCTargets
  ARCHIVE DESTINATION ${CMAKE_INSTALL_LIBDIR}
  LIBRARY DESTINATION ${CMAKE_INSTALL_LIBDIR}
  RUNTIME DESTINATION ${CMAKE_INSTALL_BINDIR}
  INCLUDES DESTINATION ${CMAKE_INSTALL_INCLUDEDIR}
)
install(FILES
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx.h
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx_version.h
  ${CMAKE_CURRENT_SOURCE_DIR}/../abi/cfx_version_generated.h
  DESTINATION ${CMAKE_INSTALL_INCLUDEDIR}
)
install(EXPORT CFXCTargets
  FILE CFXCTargets.cmake
  NAMESPACE cfx::
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)
configure_package_config_file(cmake/CFXCConfig.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfig.cmake
  INSTALL_DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)
configure_file(
  ${CMAKE_CURRENT_SOURCE_DIR}/../cmake/CFXPackageVersion.cmake.in
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfigVersion.cmake
  @ONLY
)
install(FILES
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfig.cmake
  ${CMAKE_CURRENT_BINARY_DIR}/CFXCConfigVersion.cmake
  DESTINATION ${CMAKE_INSTALL_LIBDIR}/cmake/CFXC
)

include(CTest)
if(BUILD_TESTING)
  set(cfx_spec_manifest "${CMAKE_CURRENT_BINARY_DIR}/spec-fixtures.txt")
  file(WRITE "${cfx_spec_manifest}" "")
  foreach(language IN ITEMS conf ini cfx)
    if(language STREQUAL "conf")
      set(extension conf)
    elseif(language STREQUAL "ini")
      set(extension ini)
    else()
      set(extension cfx)
    endif()
    foreach(category IN ITEMS valid invalid canonical lossless limits)
      set(fixture_dir "${CMAKE_CURRENT_SOURCE_DIR}/../tests/fixtures/spec/${language}/${category}")
      if(NOT IS_DIRECTORY "${fixture_dir}")
        message(FATAL_ERROR "Missing specification fixture directory: ${fixture_dir}")
      endif()
      file(GLOB fixture_sources CONFIGURE_DEPENDS LIST_DIRECTORIES false
        "${fixture_dir}/*.${extension}")
      if(NOT fixture_sources)
        message(FATAL_ERROR "No ${extension} specification fixtures in ${fixture_dir}")
      endif()
      foreach(fixture IN LISTS fixture_sources)
        get_filename_component(stem "${fixture}" NAME_WE)
        file(APPEND "${cfx_spec_manifest}" "${language}\t${category}\t${stem}\n")
      endforeach()
    endforeach()
  endforeach()

  add_executable(cfx_abi_misuse_test ../abi/tests/abi_misuse_test.c)
  target_link_libraries(cfx_abi_misuse_test PRIVATE cfx)
  target_include_directories(cfx_abi_misuse_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_misuse COMMAND cfx_abi_misuse_test)

  add_executable(cfx_api_test tests/api_test.c)
  target_link_libraries(cfx_api_test PRIVATE cfx)
  target_include_directories(cfx_api_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  target_compile_definitions(cfx_api_test PRIVATE "CFX_EXPECT_VERSION=\"${CFX_VERSION}\"")
  add_test(NAME cfx_api COMMAND cfx_api_test)

  set(cfx_file_test_dir "${CMAKE_CURRENT_BINARY_DIR}/file-tests")
  file(MAKE_DIRECTORY "${cfx_file_test_dir}")
  string(REPEAT " " 4096 cfx_test_padding)
  file(WRITE "${cfx_file_test_dir}/settings.CFX" "# comment\r\n${cfx_test_padding}port = 8080\r\n")
  file(WRITE "${cfx_file_test_dir}/settings.ini" "port = 8080\n")
  file(WRITE "${cfx_file_test_dir}/settings.conf" "port = 8080\n")
  file(WRITE "${cfx_file_test_dir}/settings" "port = 8080\n")
  file(WRITE "${cfx_file_test_dir}/invalid.cfx" "port = 01\n")
  file(WRITE "${cfx_file_test_dir}/empty.cfx" "")
  string(ASCII 239 187 191 cfx_test_bom)
  file(WRITE "${cfx_file_test_dir}/bom.cfx" "${cfx_test_bom}port = 8080\n")
  add_executable(cfx_file_test tests/file_test.c)
  target_link_libraries(cfx_file_test PRIVATE cfx)
  add_test(NAME cfx_file COMMAND cfx_file_test)
  set_tests_properties(cfx_file PROPERTIES WORKING_DIRECTORY "${cfx_file_test_dir}")

  add_executable(cfx_numeric_test tests/numeric_test.c)
  target_link_libraries(cfx_numeric_test PRIVATE cfx)
  if(UNIX)
    target_link_libraries(cfx_numeric_test PRIVATE m)
  endif()
  add_test(NAME cfx_numeric COMMAND cfx_numeric_test)
  add_test(NAME cfx_numeric_locale COMMAND cfx_numeric_test --comma-locale)
  set_tests_properties(cfx_numeric_locale PROPERTIES SKIP_RETURN_CODE 77)

  add_executable(cfx_alloc_failure_test tests/alloc_failure_test.c)
  target_link_libraries(cfx_alloc_failure_test PRIVATE cfx)
  target_include_directories(cfx_alloc_failure_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_alloc_failure COMMAND cfx_alloc_failure_test)

  add_executable(cfx_spec_tests tests/spec_tests.c)
  target_link_libraries(cfx_spec_tests PRIVATE cfx)
  target_include_directories(cfx_spec_tests PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  target_compile_definitions(cfx_spec_tests PRIVATE
    CFX_SOURCE_DIR="${CMAKE_CURRENT_SOURCE_DIR}/.."
    CFX_SPEC_FIXTURE_MANIFEST="${cfx_spec_manifest}"
  )
  add_test(NAME cfx_spec_tests COMMAND cfx_spec_tests)

  add_executable(cfx_abi_header_test ../abi/tests/header_test.c)
  target_link_libraries(cfx_abi_header_test PRIVATE cfx)
  target_include_directories(cfx_abi_header_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_header COMMAND cfx_abi_header_test)

  add_executable(cfx_abi_exports_test ../abi/tests/abi_exports_test.c)
  target_link_libraries(cfx_abi_exports_test PRIVATE cfx)
  target_include_directories(cfx_abi_exports_test PRIVATE ${CMAKE_CURRENT_SOURCE_DIR}/../abi)
  add_test(NAME cfx_abi_exports COMMAND cfx_abi_exports_test)

  foreach(test_target IN ITEMS
      cfx_abi_misuse_test cfx_api_test cfx_file_test cfx_numeric_test
      cfx_alloc_failure_test cfx_spec_tests cfx_abi_header_test cfx_abi_exports_test)
    cfx_enable_test_assertions(${test_target})
  endforeach()
endif()
