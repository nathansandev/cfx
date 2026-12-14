"""Status, error categories, positions, and the Python exception hierarchy."""

from __future__ import annotations

from dataclasses import dataclass
from enum import Enum, IntEnum
from typing import Optional

from . import _abi


class Status(IntEnum):
    OK = _abi.CFX_STATUS_OK
    INVALID_ARGUMENT = _abi.CFX_STATUS_INVALID_ARGUMENT
    OUT_OF_MEMORY = _abi.CFX_STATUS_OUT_OF_MEMORY
    INVALID_MODE = _abi.CFX_STATUS_INVALID_MODE
    PARSE_ERROR = _abi.CFX_STATUS_PARSE_ERROR
    ABI_MISUSE = _abi.CFX_STATUS_ABI_MISUSE
    UNSUPPORTED_ABI_VERSION = _abi.CFX_STATUS_UNSUPPORTED_ABI_VERSION
    UNSUPPORTED_REPRESENTATION = _abi.CFX_STATUS_UNSUPPORTED_REPRESENTATION
    RESOURCE_LIMIT = _abi.CFX_STATUS_RESOURCE_LIMIT
    IO_FAILURE = _abi.CFX_STATUS_IO_FAILURE
    BUFFER_TOO_SMALL = _abi.CFX_STATUS_BUFFER_TOO_SMALL
    STALE_REVISION = _abi.CFX_STATUS_STALE_REVISION
    ITERATOR_INVALIDATED = _abi.CFX_STATUS_ITERATOR_INVALIDATED
    END = _abi.CFX_STATUS_END


class ErrorCategory(str, Enum):
    INVALID_ARGUMENT = "invalid-argument"
    INVALID_MODE = "invalid-mode"
    INVALID_UTF8 = "invalid-utf8"
    UNEXPECTED_TOKEN = "unexpected-token"
    INVALID_KEY = "invalid-key"
    INVALID_STRING = "invalid-string"
    INVALID_NUMBER = "invalid-number"
    INTEGER_OVERFLOW = "integer-overflow"
    NONFINITE_FLOAT = "non-finite-float"
    DUPLICATE_KEY = "duplicate-key"
    DUPLICATE_SECTION = "duplicate-or-conflicting-section"
    ASSERTION_MISMATCH = "type-assertion-mismatch"
    UNKNOWN_ASSERTION = "unknown-type-assertion"
    INVALID_EDIT_OPERATION = "invalid-edit-operation"
    RESOURCE_LIMIT = "resource-limit"
    UNSUPPORTED_REPRESENTATION = "unsupported-representation"
    IO_FAILURE = "io-failure"
    ABI_MISUSE = "abi-misuse"
    UNSUPPORTED_VERSION = "unsupported-version"
    INVALID_ESCAPE = "invalid-escape"
    FLOAT_UNDERFLOW = "float-underflow"
    SCALAR_TABLE_CONFLICT = "scalar-table-conflict"
    NONE = "none"


_CATEGORY_BY_CODE = {
    _abi.CFX_ERROR_NONE: ErrorCategory.NONE,
    _abi.CFX_ERROR_INVALID_ARGUMENT: ErrorCategory.INVALID_ARGUMENT,
    _abi.CFX_ERROR_INVALID_MODE: ErrorCategory.INVALID_MODE,
    _abi.CFX_ERROR_INVALID_UTF8: ErrorCategory.INVALID_UTF8,
    _abi.CFX_ERROR_UNEXPECTED_TOKEN: ErrorCategory.UNEXPECTED_TOKEN,
    _abi.CFX_ERROR_INVALID_KEY: ErrorCategory.INVALID_KEY,
    _abi.CFX_ERROR_INVALID_STRING: ErrorCategory.INVALID_STRING,
    _abi.CFX_ERROR_INVALID_NUMBER: ErrorCategory.INVALID_NUMBER,
    _abi.CFX_ERROR_INTEGER_OVERFLOW: ErrorCategory.INTEGER_OVERFLOW,
    _abi.CFX_ERROR_NONFINITE_FLOAT: ErrorCategory.NONFINITE_FLOAT,
    _abi.CFX_ERROR_DUPLICATE_KEY: ErrorCategory.DUPLICATE_KEY,
    _abi.CFX_ERROR_DUPLICATE_SECTION: ErrorCategory.DUPLICATE_SECTION,
    _abi.CFX_ERROR_ASSERTION_MISMATCH: ErrorCategory.ASSERTION_MISMATCH,
    _abi.CFX_ERROR_UNKNOWN_ASSERTION: ErrorCategory.UNKNOWN_ASSERTION,
    _abi.CFX_ERROR_INVALID_EDIT_OPERATION: ErrorCategory.INVALID_EDIT_OPERATION,
    _abi.CFX_ERROR_RESOURCE_LIMIT: ErrorCategory.RESOURCE_LIMIT,
    _abi.CFX_ERROR_UNSUPPORTED_REPRESENTATION: ErrorCategory.UNSUPPORTED_REPRESENTATION,
    _abi.CFX_ERROR_IO_FAILURE: ErrorCategory.IO_FAILURE,
    _abi.CFX_ERROR_ABI_MISUSE: ErrorCategory.ABI_MISUSE,
    _abi.CFX_ERROR_UNSUPPORTED_VERSION: ErrorCategory.UNSUPPORTED_VERSION,
    _abi.CFX_ERROR_INVALID_ESCAPE: ErrorCategory.INVALID_ESCAPE,
    _abi.CFX_ERROR_FLOAT_UNDERFLOW: ErrorCategory.FLOAT_UNDERFLOW,
    _abi.CFX_ERROR_SCALAR_TABLE_CONFLICT: ErrorCategory.SCALAR_TABLE_CONFLICT,
}


def category_for_code(code: int) -> ErrorCategory:
    return _CATEGORY_BY_CODE.get(code, ErrorCategory.NONE)


@dataclass(frozen=True)
class Position:
    offset: int
    line: int
    column: int


class CfxError(Exception):
    """Base class for every error raised by this binding."""

    status: Status
    category: ErrorCategory
    position: Optional[Position]
    first_position: Optional[Position]
    filename: Optional[str]

    def __init__(
        self,
        message: str,
        *,
        status: Status = Status.PARSE_ERROR,
        category: ErrorCategory = ErrorCategory.NONE,
        position: Optional[Position] = None,
        first_position: Optional[Position] = None,
        filename: Optional[str] = None,
    ) -> None:
        super().__init__(message)
        self.message = message
        self.status = status
        self.category = category
        self.position = position
        self.first_position = first_position
        self.filename = filename

    def __str__(self) -> str:
        parts = [self.message]
        if self.filename:
            parts.append(f"file={self.filename}")
        if self.position:
            parts.append(
                f"offset={self.position.offset} line={self.position.line} "
                f"column={self.position.column}"
            )
        return " ".join(parts)


class CfxLibraryLoadError(CfxError):
    pass


class CfxClosedHandleError(CfxError):
    pass


class CfxInvalidModeError(CfxError):
    pass


class CfxParseError(CfxError):
    pass


class CfxAbiMisuseError(CfxError):
    pass


class CfxUnsupportedAbiVersionError(CfxError):
    pass


class CfxUnsupportedRepresentationError(CfxError):
    pass


class CfxResourceLimitError(CfxError):
    pass


class CfxIoError(CfxError):
    pass


class CfxBufferTooSmallError(CfxError):
    pass


class CfxStaleRevisionError(CfxError):
    pass


class CfxIteratorInvalidatedError(CfxError):
    pass


class CfxArgumentError(CfxError):
    def __init__(self, message: str, **kwargs: object) -> None:
        kwargs.setdefault("status", Status.INVALID_ARGUMENT)
        kwargs.setdefault("category", ErrorCategory.INVALID_ARGUMENT)
        super().__init__(message, **kwargs)


_CLASS_BY_STATUS = {
    Status.INVALID_ARGUMENT: CfxArgumentError,
    Status.INVALID_MODE: CfxInvalidModeError,
    Status.PARSE_ERROR: CfxParseError,
    Status.ABI_MISUSE: CfxAbiMisuseError,
    Status.UNSUPPORTED_ABI_VERSION: CfxUnsupportedAbiVersionError,
    Status.UNSUPPORTED_REPRESENTATION: CfxUnsupportedRepresentationError,
    Status.RESOURCE_LIMIT: CfxResourceLimitError,
    Status.IO_FAILURE: CfxIoError,
    Status.BUFFER_TOO_SMALL: CfxBufferTooSmallError,
    Status.STALE_REVISION: CfxStaleRevisionError,
    Status.ITERATOR_INVALIDATED: CfxIteratorInvalidatedError,
}


def error_class(status: Status) -> type[CfxError]:
    return _CLASS_BY_STATUS.get(status, CfxError)
