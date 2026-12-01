cmake_minimum_required(VERSION 3.16)
project(cfx_c_consumer LANGUAGES C)

if(DEFINED CFX_EXPECT_VERSION AND NOT CFX_EXPECT_VERSION MATCHES "-dev\\.")
  find_package(CFXC "${CFX_EXPECT_VERSION}" EXACT CONFIG REQUIRED)
else()
  find_package(CFXC CONFIG REQUIRED)
endif()

add_executable(cfx_c_consumer main.c)
target_link_libraries(cfx_c_consumer PRIVATE cfx::c)
if(DEFINED CFX_EXPECT_VERSION)
  target_compile_definitions(cfx_c_consumer PRIVATE "CFX_EXPECT_VERSION=\"${CFX_EXPECT_VERSION}\"")
endif()
