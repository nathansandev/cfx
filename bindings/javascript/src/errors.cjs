"use strict";

const Status = Object.freeze({
  OK: 0,
  INVALID_ARGUMENT: 1,
  OUT_OF_MEMORY: 2,
  INVALID_MODE: 3,
  PARSE_ERROR: 4,
  ABI_MISUSE: 5,
  UNSUPPORTED_ABI_VERSION: 6,
  UNSUPPORTED_REPRESENTATION: 7,
  RESOURCE_LIMIT: 8,
  IO_FAILURE: 9,
  BUFFER_TOO_SMALL: 10,
  STALE_REVISION: 11,
  ITERATOR_INVALIDATED: 12,
  END: 13,
});

const ErrorCategory = Object.freeze({
  NONE: "none",
  INVALID_ARGUMENT: "invalid-argument",
  INVALID_MODE: "invalid-mode",
  INVALID_UTF8: "invalid-utf8",
  UNEXPECTED_TOKEN: "unexpected-token",
  INVALID_KEY: "invalid-key",
  INVALID_STRING: "invalid-string",
  INVALID_NUMBER: "invalid-number",
  INTEGER_OVERFLOW: "integer-overflow",
  NONFINITE_FLOAT: "non-finite-float",
  DUPLICATE_KEY: "duplicate-key",
  DUPLICATE_SECTION: "duplicate-or-conflicting-section",
  ASSERTION_MISMATCH: "type-assertion-mismatch",
  UNKNOWN_ASSERTION: "unknown-type-assertion",
  INVALID_EDIT_OPERATION: "invalid-edit-operation",
  RESOURCE_LIMIT: "resource-limit",
  UNSUPPORTED_REPRESENTATION: "unsupported-representation",
  IO_FAILURE: "io-failure",
  ABI_MISUSE: "abi-misuse",
  UNSUPPORTED_VERSION: "unsupported-version",
  INVALID_ESCAPE: "invalid-escape",
  FLOAT_UNDERFLOW: "float-underflow",
  SCALAR_TABLE_CONFLICT: "scalar-table-conflict",
});

class CfxError extends Error {
  constructor(message, options = {}) {
    super(message);
    this.name = new.target.name;
    this.status = options.status ?? Status.PARSE_ERROR;
    this.category = options.category ?? ErrorCategory.NONE;
    this.code = options.code ?? 0;
    this.position = options.position;
    this.firstPosition = options.firstPosition;
    this.filename = options.filename;
  }
}

class CfxAddonLoadError extends CfxError {}
class CfxArgumentError extends CfxError {}
class CfxOutOfMemoryError extends CfxError {}
class CfxInvalidModeError extends CfxError {}
class CfxParseError extends CfxError {}
class CfxAbiMisuseError extends CfxError {}
class CfxUnsupportedAbiVersionError extends CfxError {}
class CfxUnsupportedRepresentationError extends CfxError {}
class CfxResourceLimitError extends CfxError {}
class CfxIoError extends CfxError {}
class CfxBufferTooSmallError extends CfxError {}
class CfxStaleRevisionError extends CfxError {}
class CfxIteratorInvalidatedError extends CfxError {}
class CfxClosedHandleError extends CfxAbiMisuseError {}

const CLASS_BY_STATUS = new Map([
  [Status.INVALID_ARGUMENT, CfxArgumentError],
  [Status.OUT_OF_MEMORY, CfxOutOfMemoryError],
  [Status.INVALID_MODE, CfxInvalidModeError],
  [Status.PARSE_ERROR, CfxParseError],
  [Status.ABI_MISUSE, CfxAbiMisuseError],
  [Status.UNSUPPORTED_ABI_VERSION, CfxUnsupportedAbiVersionError],
  [Status.UNSUPPORTED_REPRESENTATION, CfxUnsupportedRepresentationError],
  [Status.RESOURCE_LIMIT, CfxResourceLimitError],
  [Status.IO_FAILURE, CfxIoError],
  [Status.BUFFER_TOO_SMALL, CfxBufferTooSmallError],
  [Status.STALE_REVISION, CfxStaleRevisionError],
  [Status.ITERATOR_INVALIDATED, CfxIteratorInvalidatedError],
]);

function errorFromNative(error) {
  if (error instanceof CfxError) {
    return error;
  }
  const status = typeof error?.status === "number" ? error.status : Status.PARSE_ERROR;
  const ErrorClass = CLASS_BY_STATUS.get(status) ?? CfxError;
  return new ErrorClass(error?.message ?? "CFX operation failed", {
    status,
    category: error?.category ?? ErrorCategory.NONE,
    code: typeof error?.code === "number" ? error.code : 0,
    position: error?.position,
    firstPosition: error?.firstPosition,
    filename: error?.filename,
  });
}

function closedHandle(message) {
  return new CfxClosedHandleError(message, {
    status: Status.ABI_MISUSE,
    category: ErrorCategory.ABI_MISUSE,
  });
}

module.exports = {
  Status,
  ErrorCategory,
  CfxError,
  CfxAddonLoadError,
  CfxArgumentError,
  CfxOutOfMemoryError,
  CfxInvalidModeError,
  CfxParseError,
  CfxAbiMisuseError,
  CfxUnsupportedAbiVersionError,
  CfxUnsupportedRepresentationError,
  CfxResourceLimitError,
  CfxIoError,
  CfxBufferTooSmallError,
  CfxStaleRevisionError,
  CfxIteratorInvalidatedError,
  CfxClosedHandleError,
  errorFromNative,
  closedHandle,
};
