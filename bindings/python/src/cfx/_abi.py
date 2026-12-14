"""ctypes declarations for the CFX C ABI (version 0.2).

Every symbol declared in ``abi/cfx.h`` is described here. The declaration
order and parameter counts mirror the header; ``tests/test_loader.py`` compares
the two so a drifted binding fails fast instead of corrupting memory.
"""

from __future__ import annotations

import ctypes
from ctypes import (
    CFUNCTYPE,
    POINTER,
    c_char_p,
    c_uint8,
    c_uint32,
    c_uint64,
    c_void_p,
)

CFX_ABI_VERSION_MAJOR = 0
CFX_ABI_VERSION_MINOR = 2
CFX_ABI_VERSION = (CFX_ABI_VERSION_MAJOR << 16) | CFX_ABI_VERSION_MINOR

CFX_STATUS_OK = 0
CFX_STATUS_INVALID_ARGUMENT = 1
CFX_STATUS_OUT_OF_MEMORY = 2
CFX_STATUS_INVALID_MODE = 3
CFX_STATUS_PARSE_ERROR = 4
CFX_STATUS_ABI_MISUSE = 5
CFX_STATUS_UNSUPPORTED_ABI_VERSION = 6
CFX_STATUS_UNSUPPORTED_REPRESENTATION = 7
CFX_STATUS_RESOURCE_LIMIT = 8
CFX_STATUS_IO_FAILURE = 9
CFX_STATUS_BUFFER_TOO_SMALL = 10
CFX_STATUS_STALE_REVISION = 11
CFX_STATUS_ITERATOR_INVALIDATED = 12
CFX_STATUS_END = 13

CFX_ERROR_NONE = 0
CFX_ERROR_INVALID_ARGUMENT = 1
CFX_ERROR_INVALID_MODE = 2
CFX_ERROR_INVALID_UTF8 = 3
CFX_ERROR_UNEXPECTED_TOKEN = 4
CFX_ERROR_INVALID_KEY = 5
CFX_ERROR_INVALID_STRING = 6
CFX_ERROR_INVALID_NUMBER = 7
CFX_ERROR_INTEGER_OVERFLOW = 8
CFX_ERROR_NONFINITE_FLOAT = 9
CFX_ERROR_DUPLICATE_KEY = 10
CFX_ERROR_DUPLICATE_SECTION = 11
CFX_ERROR_ASSERTION_MISMATCH = 12
CFX_ERROR_UNKNOWN_ASSERTION = 13
CFX_ERROR_INVALID_EDIT_OPERATION = 14
CFX_ERROR_RESOURCE_LIMIT = 15
CFX_ERROR_UNSUPPORTED_REPRESENTATION = 16
CFX_ERROR_IO_FAILURE = 17
CFX_ERROR_ABI_MISUSE = 18
CFX_ERROR_UNSUPPORTED_VERSION = 19
CFX_ERROR_INVALID_ESCAPE = 20
CFX_ERROR_FLOAT_UNDERFLOW = 21
CFX_ERROR_SCALAR_TABLE_CONFLICT = 22

CFX_MODE_AUTO = 0
CFX_MODE_CONF = 1
CFX_MODE_INI = 2
CFX_MODE_CFX = 3

CFX_VALUE_KIND_STRING = 1
CFX_VALUE_KIND_INTEGER = 2
CFX_VALUE_KIND_FLOAT = 3
CFX_VALUE_KIND_BOOLEAN = 4
CFX_VALUE_KIND_NULL = 5
CFX_VALUE_KIND_ARRAY = 6
CFX_VALUE_KIND_TABLE = 7

CFX_LIMIT_INPUT_BYTES = 1
CFX_LIMIT_NESTING_DEPTH = 2
CFX_LIMIT_TOTAL_VALUES = 3
CFX_LIMIT_TABLE_ENTRIES = 4
CFX_LIMIT_ARRAY_ELEMENTS = 5
CFX_LIMIT_STRING_BYTES = 6
CFX_LIMIT_KEY_BYTES = 7
CFX_LIMIT_RETAINED_COMMENT_BYTES = 8
CFX_LIMIT_OUTPUT_BYTES = 9

CFX_DEFAULT_LIMIT_INPUT_BYTES = 16777216
CFX_DEFAULT_LIMIT_NESTING_DEPTH = 256
CFX_DEFAULT_LIMIT_TOTAL_VALUES = 1000000
CFX_DEFAULT_LIMIT_TABLE_ENTRIES = 1000000
CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS = 1000000
CFX_DEFAULT_LIMIT_STRING_BYTES = 16777216
CFX_DEFAULT_LIMIT_KEY_BYTES = 1048576
CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES = 16777216
CFX_DEFAULT_LIMIT_OUTPUT_BYTES = 16777216

CFX_REVISION_INITIAL = 0

cfx_allocate_fn = CFUNCTYPE(c_void_p, c_void_p, c_uint64)
cfx_deallocate_fn = CFUNCTYPE(None, c_void_p, c_void_p)
cfx_write_fn = CFUNCTYPE(c_uint32, c_void_p, POINTER(c_uint8), c_uint64)

_void_pp = POINTER(c_void_p)
_u64_p = POINTER(c_uint64)
_u8_p = POINTER(c_uint8)
_cstr_p = c_char_p

# name -> (argument types, result type). Argument counts are checked against
# abi/cfx.h by the loader test suite.
SIGNATURES = {
    "cfx_abi_version": ((), c_uint32),
    "cfx_instance_create": (
        (c_uint32, cfx_allocate_fn, cfx_deallocate_fn, c_void_p, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_instance_release": ((c_void_p,), c_uint32),
    "cfx_parse_options_create": ((c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_parse_options_set_limit": ((c_void_p, c_uint32, c_uint64, _void_pp), c_uint32),
    "cfx_parse_options_release": ((c_void_p,), c_uint32),
    "cfx_parse_bytes": (
        (c_void_p, c_uint32, _cstr_p, c_uint64, c_void_p, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_parse_syntax_bytes": (
        (c_void_p, c_uint32, _cstr_p, c_uint64, c_void_p, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_parse_file": (
        (c_void_p, c_uint32, _cstr_p, c_void_p, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_parse_syntax_file": (
        (c_void_p, c_uint32, _cstr_p, c_void_p, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_config_release": ((c_void_p,), c_uint32),
    "cfx_config_mode": ((c_void_p, POINTER(c_uint32)), c_uint32),
    "cfx_syntax_document_release": ((c_void_p,), c_uint32),
    "cfx_syntax_document_mode": ((c_void_p, POINTER(c_uint32)), c_uint32),
    "cfx_syntax_document_revision": ((c_void_p, _u64_p), c_uint32),
    "cfx_config_root": ((c_void_p, _void_pp), c_uint32),
    "cfx_syntax_document_root": ((c_void_p, _void_pp), c_uint32),
    "cfx_value_kind": ((c_void_p, POINTER(c_uint32)), c_uint32),
    "cfx_value_get_string": ((c_void_p, _void_pp, _u64_p), c_uint32),
    "cfx_value_get_integer": ((c_void_p, POINTER(ctypes.c_int64)), c_uint32),
    "cfx_value_get_float_bits": ((c_void_p, _u64_p), c_uint32),
    "cfx_value_get_boolean": ((c_void_p, _u8_p), c_uint32),
    "cfx_value_is_null": ((c_void_p, _u8_p), c_uint32),
    "cfx_value_array_length": ((c_void_p, _u64_p), c_uint32),
    "cfx_value_array_at": ((c_void_p, c_uint64, _void_pp, _void_pp), c_uint32),
    "cfx_value_table_lookup": ((c_void_p, _cstr_p, c_uint64, _void_pp, _void_pp), c_uint32),
    "cfx_value_get_assertion": ((c_void_p, _u8_p, _void_pp, _u64_p), c_uint32),
    "cfx_path_create": (
        (c_void_p, POINTER(_cstr_p), _u64_p, c_uint64, _void_pp, _void_pp),
        c_uint32,
    ),
    "cfx_path_release": ((c_void_p,), c_uint32),
    "cfx_config_lookup": ((c_void_p, c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_syntax_document_lookup": ((c_void_p, c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_table_iterator_create": ((c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_iterator_next": ((c_void_p, _void_pp, _u64_p, _void_pp, _void_pp), c_uint32),
    "cfx_iterator_destroy": ((c_void_p,), c_uint32),
    "cfx_value_builder_create": ((c_void_p, c_uint32, _void_pp, _void_pp), c_uint32),
    "cfx_value_builder_set_string": ((c_void_p, _cstr_p, c_uint64, _void_pp), c_uint32),
    "cfx_value_builder_set_integer": ((c_void_p, ctypes.c_int64, _void_pp), c_uint32),
    "cfx_value_builder_set_float_bits": ((c_void_p, c_uint64, _void_pp), c_uint32),
    "cfx_value_builder_set_boolean": ((c_void_p, c_uint8, _void_pp), c_uint32),
    "cfx_value_builder_array_append": ((c_void_p, c_void_p, _void_pp), c_uint32),
    "cfx_value_builder_table_set": ((c_void_p, _cstr_p, c_uint64, c_void_p, _void_pp), c_uint32),
    "cfx_value_builder_release": ((c_void_p,), c_uint32),
    "cfx_config_encode": ((c_void_p, cfx_write_fn, c_void_p, _void_pp), c_uint32),
    "cfx_config_encode_to_buffer": ((c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_syntax_document_encode": ((c_void_p, cfx_write_fn, c_void_p, _void_pp), c_uint32),
    "cfx_syntax_document_encode_to_buffer": ((c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_syntax_document_render": ((c_void_p, cfx_write_fn, c_void_p, _void_pp), c_uint32),
    "cfx_syntax_document_render_to_buffer": ((c_void_p, _void_pp, _void_pp), c_uint32),
    "cfx_buffer_data": ((c_void_p, _void_pp, _u64_p), c_uint32),
    "cfx_buffer_copy": ((c_void_p, _u8_p, c_uint64, _u64_p), c_uint32),
    "cfx_buffer_release": ((c_void_p,), c_uint32),
    "cfx_syntax_document_replace_scalar": (
        (c_void_p, c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_insert_assignment": (
        (c_void_p, c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_remove_assignment": (
        (c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_create_section": (
        (c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_remove_section": (
        (c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_append_array_element": (
        (c_void_p, c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_remove_array_element": (
        (c_void_p, c_void_p, c_uint64, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_append_array_table_entry": (
        (c_void_p, c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_remove_array_table_entry": (
        (c_void_p, c_void_p, c_uint64, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_set_assertion": (
        (c_void_p, c_void_p, _cstr_p, c_uint64, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_syntax_document_remove_assertion": (
        (c_void_p, c_void_p, c_uint64, _void_pp),
        c_uint32,
    ),
    "cfx_error_code": ((c_void_p, POINTER(c_uint32)), c_uint32),
    "cfx_error_message": ((c_void_p, _void_pp, _u64_p), c_uint32),
    "cfx_error_copy_message": ((c_void_p, _u8_p, c_uint64, _u64_p), c_uint32),
    "cfx_error_position": (
        (c_void_p, _u8_p, _u64_p, _u64_p, _u64_p),
        c_uint32,
    ),
    "cfx_error_first_declaration_position": (
        (c_void_p, _u8_p, _u64_p, _u64_p, _u64_p),
        c_uint32,
    ),
    "cfx_error_release": ((c_void_p,), c_uint32),
}


def bind(library: ctypes.CDLL) -> ctypes.CDLL:
    """Attach argtypes/restype for every declared symbol in ``library``."""

    for name, (argtypes, restype) in SIGNATURES.items():
        function = getattr(library, name)
        function.argtypes = list(argtypes)
        function.restype = restype
    return library
