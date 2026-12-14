"""Python binding for the CFX configuration languages over C ABI 0.2.

The binding is a thin, memory-safe layer over the shared ``libcfx`` library.
All parsing, serialization, and editing is performed by the C implementation.
"""

from __future__ import annotations

from ._abi import (
    CFX_ABI_VERSION,
    CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS,
    CFX_DEFAULT_LIMIT_INPUT_BYTES,
    CFX_DEFAULT_LIMIT_KEY_BYTES,
    CFX_DEFAULT_LIMIT_NESTING_DEPTH,
    CFX_DEFAULT_LIMIT_OUTPUT_BYTES,
    CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES,
    CFX_DEFAULT_LIMIT_STRING_BYTES,
    CFX_DEFAULT_LIMIT_TABLE_ENTRIES,
    CFX_DEFAULT_LIMIT_TOTAL_VALUES,
    CFX_REVISION_INITIAL,
)
from ._version import VERSION, __version__
from .document import (
    Config,
    Instance,
    SyntaxDocument,
    parse_bytes,
    parse_file,
    parse_syntax_bytes,
    parse_syntax_file,
)
from .errors import (
    CfxAbiMisuseError,
    CfxArgumentError,
    CfxBufferTooSmallError,
    CfxClosedHandleError,
    CfxError,
    CfxInvalidModeError,
    CfxIoError,
    CfxIteratorInvalidatedError,
    CfxLibraryLoadError,
    CfxParseError,
    CfxResourceLimitError,
    CfxStaleRevisionError,
    CfxUnsupportedAbiVersionError,
    CfxUnsupportedRepresentationError,
    ErrorCategory,
    Position,
    Status,
)
from .types import (
    Limits,
    Mode,
    Value,
    ValueKind,
    document_equal,
    value_equal,
)

__all__ = [
    "CFX_ABI_VERSION",
    "CFX_REVISION_INITIAL",
    "CFX_DEFAULT_LIMIT_INPUT_BYTES",
    "CFX_DEFAULT_LIMIT_NESTING_DEPTH",
    "CFX_DEFAULT_LIMIT_TOTAL_VALUES",
    "CFX_DEFAULT_LIMIT_TABLE_ENTRIES",
    "CFX_DEFAULT_LIMIT_ARRAY_ELEMENTS",
    "CFX_DEFAULT_LIMIT_STRING_BYTES",
    "CFX_DEFAULT_LIMIT_KEY_BYTES",
    "CFX_DEFAULT_LIMIT_RETAINED_COMMENT_BYTES",
    "CFX_DEFAULT_LIMIT_OUTPUT_BYTES",
    "VERSION",
    "__version__",
    "Config",
    "Instance",
    "SyntaxDocument",
    "parse_bytes",
    "parse_file",
    "parse_syntax_bytes",
    "parse_syntax_file",
    "CfxError",
    "CfxAbiMisuseError",
    "CfxArgumentError",
    "CfxBufferTooSmallError",
    "CfxClosedHandleError",
    "CfxInvalidModeError",
    "CfxIoError",
    "CfxIteratorInvalidatedError",
    "CfxLibraryLoadError",
    "CfxParseError",
    "CfxResourceLimitError",
    "CfxStaleRevisionError",
    "CfxUnsupportedAbiVersionError",
    "CfxUnsupportedRepresentationError",
    "ErrorCategory",
    "Position",
    "Status",
    "Limits",
    "Mode",
    "Value",
    "ValueKind",
    "document_equal",
    "value_equal",
]
