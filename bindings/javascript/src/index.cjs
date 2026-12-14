"use strict";

const native = require("./binding.cjs");
const {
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
} = require("./errors.cjs");
const {
  Mode,
  ValueKind,
  modeCode,
  modeName,
  normalizePath,
  normalizeLimits,
  toUint64,
  Value,
  valueFromSnapshot,
  valueEqual,
  documentEqual,
} = require("./value.cjs");

function call(fn, ...args) {
  try {
    return fn(...args);
  } catch (error) {
    throw errorFromNative(error);
  }
}

class Document {
  #handle = null;
  #parent = null;
  #closed = false;

  constructor(handle, parent) {
    this.#handle = handle;
    this.#parent = parent;
  }

  _ensureOpen() {
    if (this.#closed || this.#handle === null) {
      throw closedHandle("the CFX document has been closed");
    }
  }

  _handle() {
    return this.#handle;
  }

  get closed() {
    return this.#closed;
  }

  get mode() {
    this._ensureOpen();
    return modeName(call(native.documentMode, this.#handle));
  }

  get root() {
    this._ensureOpen();
    return valueFromSnapshot(call(native.documentRoot, this.#handle));
  }

  lookup(path) {
    this._ensureOpen();
    return valueFromSnapshot(
      call(native.documentLookup, this.#handle, normalizePath(path)),
    );
  }

  encode() {
    this._ensureOpen();
    return call(native.documentEncode, this.#handle);
  }

  close() {
    if (this.#closed || this.#handle === null) {
      return;
    }
    call(native.documentRelease, this.#handle);
    this.#closed = true;
    this.#handle = null;
    this.#parent = null;
  }

  [Symbol.dispose]() {
    this.close();
  }
}

class Config extends Document {}

class SyntaxDocument extends Document {
  get revision() {
    this._ensureOpen();
    return call(native.documentRevision, this._handle());
  }

  render() {
    this._ensureOpen();
    return call(native.documentRender, this._handle());
  }

  _revision(expectedRevision) {
    if (expectedRevision === undefined) {
      return this.revision;
    }
    return toUint64(expectedRevision, "expectedRevision");
  }

  replaceScalar(path, value, expectedRevision) {
    this._ensureOpen();
    if (!(value instanceof Value)) {
      throw new CfxArgumentError("replaceScalar requires a Value", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    call(
      native.replaceScalar,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
      value.toSnapshot(),
    );
  }

  insertAssignment(path, value, expectedRevision) {
    this._ensureOpen();
    if (!(value instanceof Value)) {
      throw new CfxArgumentError("insertAssignment requires a Value", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    call(
      native.insertAssignment,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
      value.toSnapshot(),
    );
  }

  removeAssignment(path, expectedRevision) {
    this._ensureOpen();
    call(
      native.removeAssignment,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
    );
  }

  createSection(path, expectedRevision) {
    this._ensureOpen();
    call(
      native.createSection,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
    );
  }

  removeSection(path, expectedRevision) {
    this._ensureOpen();
    call(
      native.removeSection,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
    );
  }

  appendArrayElement(path, value, expectedRevision) {
    this._ensureOpen();
    if (!(value instanceof Value)) {
      throw new CfxArgumentError("appendArrayElement requires a Value", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    call(
      native.appendArrayElement,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
      value.toSnapshot(),
    );
  }

  removeArrayElement(path, index, expectedRevision) {
    this._ensureOpen();
    call(
      native.removeArrayElement,
      this._handle(),
      normalizePath(path),
      toUint64(index, "index"),
      this._revision(expectedRevision),
    );
  }

  appendArrayTableEntry(path, value, expectedRevision) {
    this._ensureOpen();
    if (!(value instanceof Value)) {
      throw new CfxArgumentError("appendArrayTableEntry requires a Value", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    call(
      native.appendArrayTableEntry,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
      value.toSnapshot(),
    );
  }

  removeArrayTableEntry(path, index, expectedRevision) {
    this._ensureOpen();
    call(
      native.removeArrayTableEntry,
      this._handle(),
      normalizePath(path),
      toUint64(index, "index"),
      this._revision(expectedRevision),
    );
  }

  setAssertion(path, name, expectedRevision) {
    this._ensureOpen();
    if (typeof name !== "string") {
      throw new CfxArgumentError("assertion name must be a string", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    call(
      native.setAssertion,
      this._handle(),
      normalizePath(path),
      name,
      this._revision(expectedRevision),
    );
  }

  removeAssertion(path, expectedRevision) {
    this._ensureOpen();
    call(
      native.removeAssertion,
      this._handle(),
      normalizePath(path),
      this._revision(expectedRevision),
    );
  }
}

class Instance {
  #handle = null;
  #closed = false;

  constructor(options = {}) {
    const requested = options.requestedAbiVersion ?? 2;
    this.#handle = call(native.instanceCreate, requested);
  }

  get abiVersion() {
    return call(native.abiVersion);
  }

  get version() {
    return call(native.version);
  }

  get closed() {
    return this.#closed;
  }

  _ensureOpen() {
    if (this.#closed || this.#handle === null) {
      throw closedHandle("the CFX instance has been closed");
    }
  }

  parseBytes(data, mode, limits) {
    this._ensureOpen();
    return new Config(
      call(
        native.parseBytes,
        this.#handle,
        modeCode(mode),
        data,
        normalizeLimits(limits),
      ),
      this,
    );
  }

  parseSyntaxBytes(data, mode, limits) {
    this._ensureOpen();
    return new SyntaxDocument(
      call(
        native.parseSyntaxBytes,
        this.#handle,
        modeCode(mode),
        data,
        normalizeLimits(limits),
      ),
      this,
    );
  }

  parseFile(filename, mode = Mode.AUTO, limits) {
    this._ensureOpen();
    if (typeof filename !== "string") {
      throw new CfxArgumentError("filename must be a string", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new Config(
      call(
        native.parseFile,
        this.#handle,
        modeCode(mode),
        filename,
        normalizeLimits(limits),
      ),
      this,
    );
  }

  parseSyntaxFile(filename, mode = Mode.AUTO, limits) {
    this._ensureOpen();
    if (typeof filename !== "string") {
      throw new CfxArgumentError("filename must be a string", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new SyntaxDocument(
      call(
        native.parseSyntaxFile,
        this.#handle,
        modeCode(mode),
        filename,
        normalizeLimits(limits),
      ),
      this,
    );
  }

  close() {
    if (this.#closed || this.#handle === null) {
      return;
    }
    call(native.instanceRelease, this.#handle);
    this.#closed = true;
    this.#handle = null;
  }

  [Symbol.dispose]() {
    this.close();
  }
}

function parseBytes(data, mode, limits) {
  return new Config(
    call(native.parseBytes, null, modeCode(mode), data, normalizeLimits(limits)),
    null,
  );
}

function parseSyntaxBytes(data, mode, limits) {
  return new SyntaxDocument(
    call(native.parseSyntaxBytes, null, modeCode(mode), data, normalizeLimits(limits)),
    null,
  );
}

function parseFile(filename, mode = Mode.AUTO, limits) {
  if (typeof filename !== "string") {
    throw new CfxArgumentError("filename must be a string", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  return new Config(
    call(native.parseFile, null, modeCode(mode), filename, normalizeLimits(limits)),
    null,
  );
}

function parseSyntaxFile(filename, mode = Mode.AUTO, limits) {
  if (typeof filename !== "string") {
    throw new CfxArgumentError("filename must be a string", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  return new SyntaxDocument(
    call(native.parseSyntaxFile, null, modeCode(mode), filename, normalizeLimits(limits)),
    null,
  );
}

module.exports = {
  Mode,
  ValueKind,
  Value,
  Instance,
  Config,
  SyntaxDocument,
  parseBytes,
  parseSyntaxBytes,
  parseFile,
  parseSyntaxFile,
  valueEqual,
  documentEqual,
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
};
