cmake_minimum_required(VERSION 3.16)
project(cfx_c_consumer LANGUAGES C)

find_package(CFXC CONFIG REQUIRED)

add_executable(cfx_c_consumer main.c)
target_link_libraries(cfx_c_consumer PRIVATE cfx::c)
