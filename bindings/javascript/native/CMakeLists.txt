cmake_minimum_required(VERSION 3.16)
project(cfx_napi LANGUAGES C)

set(CMAKE_C_STANDARD 17)
set(CMAKE_C_STANDARD_REQUIRED ON)
set(CMAKE_C_EXTENSIONS OFF)

if(NOT DEFINED CFX_NODE_INCLUDE_DIR OR NOT EXISTS "${CFX_NODE_INCLUDE_DIR}/node_api.h")
  message(FATAL_ERROR
    "CFX_NODE_INCLUDE_DIR must point at a local Node.js include directory containing node_api.h")
endif()

# Prevent c/CMakeLists.txt from registering its test targets or writing
# file-tests/ when this project builds the native module.
set(BUILD_TESTING OFF CACHE BOOL "" FORCE)

add_subdirectory(${CMAKE_CURRENT_SOURCE_DIR}/../../../c
                 ${CMAKE_CURRENT_BINARY_DIR}/cfx-c)

add_library(cfx_napi MODULE cfx_napi.c)
target_link_libraries(cfx_napi PRIVATE cfx::c)
target_include_directories(cfx_napi SYSTEM PRIVATE "${CFX_NODE_INCLUDE_DIR}")

if(MSVC)
  target_compile_options(cfx_napi PRIVATE /W4)
else()
  target_compile_options(cfx_napi PRIVATE -Wall -Wextra -Wpedantic -Wconversion -Wshadow)
endif()

set_target_properties(cfx_napi PROPERTIES
  PREFIX ""
  SUFFIX ".node"
  OUTPUT_NAME "cfx_napi"
  LIBRARY_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}"
  RUNTIME_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}"
)

if(APPLE)
  target_link_options(cfx_napi PRIVATE -undefined dynamic_lookup)
elseif(WIN32)
  find_library(CFX_NODE_LIBRARY NAMES node
    PATHS "${CFX_NODE_INCLUDE_DIR}/../../x64" "${CFX_NODE_INCLUDE_DIR}/.." "${CFX_NODE_INCLUDE_DIR}/../lib" NO_DEFAULT_PATH)
  if(NOT CFX_NODE_LIBRARY)
    message(FATAL_ERROR "node.lib was not found near CFX_NODE_INCLUDE_DIR")
  endif()
  target_link_libraries(cfx_napi PRIVATE "${CFX_NODE_LIBRARY}")
endif()
