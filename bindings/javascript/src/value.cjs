"use strict";

const {
  Status,
  ErrorCategory,
  CfxArgumentError,
  CfxResourceLimitError,
} = require("./errors.cjs");

const Mode = Object.freeze({
  AUTO: "AUTO",
  CONF: "CONF",
  INI: "INI",
  CFX: "CFX",
});

const MODE_CODES = Object.freeze({ AUTO: 0, CONF: 1, INI: 2, CFX: 3 });
const MODE_NAMES = Object.freeze({ 0: "AUTO", 1: "CONF", 2: "INI", 3: "CFX" });

const ValueKind = Object.freeze({
  STRING: "string",
  INTEGER: "integer",
  FLOAT: "float",
  BOOLEAN: "boolean",
  NULL: "null",
  ARRAY: "array",
  TABLE: "table",
});

const LIMIT_FIELDS = Object.freeze({
  inputBytes: 1,
  nestingDepth: 2,
  totalValues: 3,
  tableEntries: 4,
  arrayElements: 5,
  stringBytes: 6,
  keyBytes: 7,
  retainedCommentBytes: 8,
  outputBytes: 9,
});

const INT64_MIN = -(2n ** 63n);
const INT64_MAX = 2n ** 63n - 1n;
const UINT64_MAX = 2n ** 64n - 1n;
const SAFE_INTEGER = 9007199254740991;

const FLOAT_VIEW = new DataView(new ArrayBuffer(8));

function bitsFromNumber(number) {
  FLOAT_VIEW.setFloat64(0, number, false);
  return FLOAT_VIEW.getBigUint64(0, false);
}

function numberFromBits(bits) {
  FLOAT_VIEW.setBigUint64(0, bits, false);
  return FLOAT_VIEW.getFloat64(0, false);
}

function modeCode(mode) {
  if (typeof mode === "string") {
    const name = mode.toUpperCase();
    if (Object.prototype.hasOwnProperty.call(MODE_CODES, name)) {
      return MODE_CODES[name];
    }
  }
  throw new CfxArgumentError(`unknown mode: ${String(mode)}`, {
    status: Status.INVALID_ARGUMENT,
    category: ErrorCategory.INVALID_ARGUMENT,
  });
}

function modeName(code) {
  return MODE_NAMES[code] ?? "AUTO";
}

function normalizePath(path) {
  if (typeof path === "string") {
    const text = path.startsWith("/") ? path.slice(1) : path;
    if (text === "") {
      return [];
    }
    return text.split("/").map((part) => part.replace(/~1/g, "/").replace(/~0/g, "~"));
  }
  if (!Array.isArray(path)) {
    throw new CfxArgumentError("path must be a string or an array of strings", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  for (const part of path) {
    if (typeof part !== "string") {
      throw new CfxArgumentError("path components must be strings", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
  }
  return [...path];
}

function toUint64(value, name, status, category) {
  if (typeof value === "bigint") {
    if (value < 0n || value > UINT64_MAX) {
      throw new CfxArgumentError(`${name} must be an unsigned 64-bit integer`, {
        status: status ?? Status.INVALID_ARGUMENT,
        category: category ?? ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return value;
  }
  if (typeof value === "number") {
    if (!Number.isInteger(value) || value < 0 || value > SAFE_INTEGER || !Number.isSafeInteger(value)) {
      throw new CfxArgumentError(`${name} must be a safe non-negative integer`, {
        status: status ?? Status.INVALID_ARGUMENT,
        category: category ?? ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return BigInt(value);
  }
  throw new CfxArgumentError(`${name} must be a bigint or number`, {
    status: status ?? Status.INVALID_ARGUMENT,
    category: category ?? ErrorCategory.INVALID_ARGUMENT,
  });
}

function normalizeLimits(limits) {
  if (limits === undefined || limits === null) {
    return null;
  }
  if (typeof limits !== "object" || Array.isArray(limits)) {
    throw new CfxArgumentError("limits must be an object", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  const pairs = [];
  for (const key of Object.keys(limits)) {
    if (!Object.prototype.hasOwnProperty.call(LIMIT_FIELDS, key)) {
      throw new CfxArgumentError(`unknown limit: ${key}`, {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    const value = limits[key];
    if (value === undefined) {
      continue;
    }
    if (typeof value !== "bigint" && typeof value !== "number") {
      throw new CfxResourceLimitError(`${key} must be an integer`, {
        status: Status.RESOURCE_LIMIT,
        category: ErrorCategory.RESOURCE_LIMIT,
      });
    }
    if (typeof value === "number" && (!Number.isSafeInteger(value) || !Number.isInteger(value))) {
      throw new CfxResourceLimitError(`${key} must be an integer`, {
        status: Status.RESOURCE_LIMIT,
        category: ErrorCategory.RESOURCE_LIMIT,
      });
    }
    let bigintValue;
    try {
      bigintValue = toUint64(value, key, Status.RESOURCE_LIMIT, ErrorCategory.RESOURCE_LIMIT);
    } catch (error) {
      if (error instanceof CfxResourceLimitError) {
        throw error;
      }
      throw new CfxResourceLimitError(`${key} must be a uint64`, {
        status: Status.RESOURCE_LIMIT,
        category: ErrorCategory.RESOURCE_LIMIT,
      });
    }
    pairs.push([LIMIT_FIELDS[key], bigintValue]);
  }
  return pairs;
}

function normalizeAssertion(assertion) {
  if (assertion === undefined || assertion === null) {
    return undefined;
  }
  if (typeof assertion !== "string") {
    throw new CfxArgumentError("assertion must be a string", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  return assertion.toLowerCase();
}

class Value {
  constructor(data) {
    this._data = data;
    Object.freeze(this);
  }

  static string(value, assertion) {
    if (typeof value !== "string") {
      throw new CfxArgumentError("string values must be strings", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new Value({ kind: ValueKind.STRING, value, assertion: normalizeAssertion(assertion) });
  }

  static integer(value, assertion) {
    let normalized;
    if (typeof value === "bigint") {
      normalized = value;
    } else if (typeof value === "number" && Number.isSafeInteger(value)) {
      normalized = BigInt(value);
    } else {
      throw new CfxArgumentError("integer values must be bigint or safe integer numbers", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    if (normalized < INT64_MIN || normalized > INT64_MAX) {
      throw new CfxArgumentError("integer value is outside the int64 range", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new Value({ kind: ValueKind.INTEGER, value: normalized, assertion: normalizeAssertion(assertion) });
  }

  static float(value, assertion) {
    if (typeof value !== "number" || !Number.isFinite(value)) {
      throw new CfxArgumentError("float values must be finite numbers", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return Value.fromFloatBits(bitsFromNumber(value), assertion);
  }

  static fromFloatBits(bits, assertion) {
    let normalized;
    if (typeof bits === "bigint") {
      normalized = bits;
    } else if (typeof bits === "number" && Number.isSafeInteger(bits) && bits >= 0) {
      normalized = BigInt(bits);
    } else {
      throw new CfxArgumentError("float bits must be an unsigned integer", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    if (normalized < 0n || normalized > UINT64_MAX) {
      throw new CfxArgumentError("float bits exceed the uint64 range", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    if (!Number.isFinite(numberFromBits(normalized))) {
      throw new CfxArgumentError("float bit pattern is not finite", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new Value({
      kind: ValueKind.FLOAT,
      floatBits: normalized,
      assertion: normalizeAssertion(assertion),
    });
  }

  static boolean(value, assertion) {
    if (typeof value !== "boolean") {
      throw new CfxArgumentError("boolean values must be booleans", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    return new Value({ kind: ValueKind.BOOLEAN, value, assertion: normalizeAssertion(assertion) });
  }

  static null(assertion) {
    return new Value({ kind: ValueKind.NULL, assertion: normalizeAssertion(assertion) });
  }

  static array(items, assertion) {
    const values = [];
    for (const item of items) {
      if (!(item instanceof Value)) {
        throw new CfxArgumentError("array items must be Value instances", {
          status: Status.INVALID_ARGUMENT,
          category: ErrorCategory.INVALID_ARGUMENT,
        });
      }
      values.push(item);
    }
    return new Value({ kind: ValueKind.ARRAY, items: values, assertion: normalizeAssertion(assertion) });
  }

  static table(entries, assertion) {
    const pairs = [];
    const seen = new Set();
    let source;
    if (entries instanceof Map) {
      source = [...entries.entries()];
    } else if (Array.isArray(entries)) {
      source = entries;
    } else if (entries !== null && typeof entries === "object") {
      source = Object.entries(entries);
    } else {
      throw new CfxArgumentError("table entries must be a Map, array of pairs, or object", {
        status: Status.INVALID_ARGUMENT,
        category: ErrorCategory.INVALID_ARGUMENT,
      });
    }
    for (const [key, value] of source) {
      if (typeof key !== "string" || !(value instanceof Value)) {
        throw new CfxArgumentError("table entries must be [string, Value] pairs", {
          status: Status.INVALID_ARGUMENT,
          category: ErrorCategory.INVALID_ARGUMENT,
        });
      }
      if (seen.has(key)) {
        throw new CfxArgumentError(`duplicate table key: ${key}`, {
          status: Status.INVALID_ARGUMENT,
          category: ErrorCategory.INVALID_ARGUMENT,
        });
      }
      seen.add(key);
      pairs.push([key, value]);
    }
    return new Value({ kind: ValueKind.TABLE, entries: pairs, assertion: normalizeAssertion(assertion) });
  }

  get kind() {
    return this._data.kind;
  }

  get value() {
    switch (this._data.kind) {
      case ValueKind.INTEGER:
      case ValueKind.FLOAT:
      case ValueKind.STRING:
      case ValueKind.BOOLEAN:
        return this._data.value;
      default:
        return null;
    }
  }

  get floatBits() {
    return this._data.floatBits;
  }

  get items() {
    return this._data.items ?? [];
  }

  get entries() {
    return this._data.entries ?? [];
  }

  get assertion() {
    return this._data.assertion;
  }

  toSnapshot() {
    const snapshot = { kind: this._data.kind };
    if (this._data.assertion !== undefined) {
      snapshot.assertion = this._data.assertion;
    }
    switch (this._data.kind) {
      case ValueKind.STRING:
      case ValueKind.INTEGER:
      case ValueKind.BOOLEAN:
        snapshot.value = this._data.value;
        break;
      case ValueKind.FLOAT:
        snapshot.floatBits = this._data.floatBits;
        snapshot.value = numberFromBits(this._data.floatBits);
        break;
      case ValueKind.ARRAY:
        snapshot.items = this._data.items.map((item) => item.toSnapshot());
        break;
      case ValueKind.TABLE:
        snapshot.entries = this._data.entries.map(([key, value]) => [key, value.toSnapshot()]);
        break;
      default:
        break;
    }
    return snapshot;
  }

  toPlainObject() {
    switch (this._data.kind) {
      case ValueKind.STRING:
      case ValueKind.INTEGER:
      case ValueKind.FLOAT:
      case ValueKind.BOOLEAN:
        return this._data.value;
      case ValueKind.NULL:
        return null;
      case ValueKind.ARRAY:
        return this._data.items.map((item) => item.toPlainObject());
      case ValueKind.TABLE: {
        const object = {};
        for (const [key, value] of this._data.entries) {
          object[key] = value.toPlainObject();
        }
        return object;
      }
      default:
        return null;
    }
  }
}

function valueFromSnapshot(snapshot) {
  switch (snapshot.kind) {
    case ValueKind.STRING:
      return Value.string(snapshot.value, snapshot.assertion);
    case ValueKind.INTEGER:
      return Value.integer(snapshot.value, snapshot.assertion);
    case ValueKind.FLOAT:
      return Value.fromFloatBits(snapshot.floatBits, snapshot.assertion);
    case ValueKind.BOOLEAN:
      return Value.boolean(snapshot.value, snapshot.assertion);
    case ValueKind.NULL:
      return Value.null(snapshot.assertion);
    case ValueKind.ARRAY:
      return Value.array(snapshot.items.map(valueFromSnapshot), snapshot.assertion);
    case ValueKind.TABLE:
      return Value.table(
        snapshot.entries.map(([key, value]) => [key, valueFromSnapshot(value)]),
        snapshot.assertion,
      );
    default:
      throw new CfxArgumentError(`unknown value kind: ${String(snapshot.kind)}`, {
        status: Status.PARSE_ERROR,
        category: ErrorCategory.NONE,
      });
  }
}

function equalValues(left, right, compareAssertions) {
  if (!(left instanceof Value) || !(right instanceof Value)) {
    throw new CfxArgumentError("equality requires two Value instances", {
      status: Status.INVALID_ARGUMENT,
      category: ErrorCategory.INVALID_ARGUMENT,
    });
  }
  if (left.kind !== right.kind) {
    return false;
  }
  if (compareAssertions && left.assertion !== right.assertion) {
    return false;
  }
  switch (left.kind) {
    case ValueKind.STRING:
    case ValueKind.INTEGER:
    case ValueKind.BOOLEAN:
      return left._data.value === right._data.value;
    case ValueKind.FLOAT:
      return left._data.floatBits === right._data.floatBits;
    case ValueKind.NULL:
      return true;
    case ValueKind.ARRAY:
      return (
        left._data.items.length === right._data.items.length &&
        left._data.items.every((item, index) =>
          equalValues(item, right._data.items[index], compareAssertions),
        )
      );
    case ValueKind.TABLE: {
      if (left._data.entries.length !== right._data.entries.length) {
        return false;
      }
      const rightTable = new Map(right._data.entries);
      for (const [key, value] of left._data.entries) {
        if (!rightTable.has(key)) {
          return false;
        }
        if (!equalValues(value, rightTable.get(key), compareAssertions)) {
          return false;
        }
      }
      return true;
    }
    default:
      return false;
  }
}

function valueEqual(left, right) {
  return equalValues(left, right, false);
}

function documentEqual(left, right) {
  return equalValues(left, right, true);
}

module.exports = {
  Mode,
  ValueKind,
  LIMIT_FIELDS,
  modeCode,
  modeName,
  normalizePath,
  normalizeLimits,
  toUint64,
  Value,
  valueFromSnapshot,
  valueEqual,
  documentEqual,
  bitsFromNumber,
  numberFromBits,
};
