get_filename_component(_cfx_repository_root "${CMAKE_CURRENT_LIST_DIR}/.." ABSOLUTE)
set(_cfx_version_resolver "${_cfx_repository_root}/tools/cfx-version.sh")
set(_cfx_version_generator "${_cfx_repository_root}/tools/generate-version.sh")

execute_process(
  COMMAND sh "${_cfx_version_resolver}" --full
  RESULT_VARIABLE _cfx_version_result
  OUTPUT_VARIABLE CFX_VERSION
  OUTPUT_STRIP_TRAILING_WHITESPACE
  ERROR_VARIABLE _cfx_version_error
)
if(NOT _cfx_version_result EQUAL 0 OR CFX_VERSION STREQUAL "")
  message(FATAL_ERROR "Unable to determine CFX version: ${_cfx_version_error}")
endif()

execute_process(
  COMMAND sh "${_cfx_version_generator}" c cpp
  RESULT_VARIABLE _cfx_generate_result
  ERROR_VARIABLE _cfx_generate_error
)
if(NOT _cfx_generate_result EQUAL 0)
  message(FATAL_ERROR "Unable to generate CFX version headers: ${_cfx_generate_error}")
endif()

execute_process(
  COMMAND sh "${_cfx_version_resolver}" --watch-paths
  RESULT_VARIABLE _cfx_watch_result
  OUTPUT_VARIABLE _cfx_watch_paths
  OUTPUT_STRIP_TRAILING_WHITESPACE
)
if(_cfx_watch_result EQUAL 0 AND NOT _cfx_watch_paths STREQUAL "")
  string(REPLACE "\n" ";" _cfx_watch_paths "${_cfx_watch_paths}")
  set_property(DIRECTORY APPEND PROPERTY CMAKE_CONFIGURE_DEPENDS ${_cfx_watch_paths})
endif()
