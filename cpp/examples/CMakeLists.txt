cmake_minimum_required(VERSION 3.20)
project(cfx_cpp_consumer LANGUAGES CXX)

if(DEFINED CFX_EXPECT_VERSION AND NOT CFX_EXPECT_VERSION MATCHES "-dev\\.")
  find_package(CFXCpp "${CFX_EXPECT_VERSION}" EXACT CONFIG REQUIRED)
else()
  find_package(CFXCpp CONFIG REQUIRED)
endif()

add_executable(cfx_cpp_consumer main.cpp)
target_link_libraries(cfx_cpp_consumer PRIVATE cfx::cpp)
if(DEFINED CFX_EXPECT_VERSION)
  target_compile_definitions(cfx_cpp_consumer PRIVATE "CFX_EXPECT_VERSION=\"${CFX_EXPECT_VERSION}\"")
endif()
