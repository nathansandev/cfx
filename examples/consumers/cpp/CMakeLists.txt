cmake_minimum_required(VERSION 3.20)
project(cfx_cpp_consumer LANGUAGES CXX)

find_package(CFXCpp CONFIG REQUIRED)

add_executable(cfx_cpp_consumer main.cpp)
target_link_libraries(cfx_cpp_consumer PRIVATE cfx::cpp)
