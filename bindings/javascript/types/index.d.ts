/** Strict TypeScript declarations for the ESM entry point. */

export type Mode = "AUTO" | "CONF" | "INI" | "CFX";
export declare const Mode: {
  readonly AUTO: "AUTO";
  readonly CONF: "CONF";
  readonly INI: "INI";
  readonly CFX: "CFX";
};

export type ValueKind =
  | "string"
  | "integer"
  | "float"
  | "boolean"
  | "null"
  | "array"
  | "table";
export declare const ValueKind: {
  readonly STRING: "string";
  readonly INTEGER: "integer";
  readonly FLOAT: "float";
  readonly BOOLEAN: "boolean";
  readonly NULL: "null";
  readonly ARRAY: "array";
  readonly TABLE: "table";
};

export type Numeric = bigint | number;
export type Path = string | readonly string[];

export interface Position {
  readonly offset: Numeric;
  readonly line: Numeric;
  readonly column: Numeric;
}

export interface Limits {
  readonly inputBytes?: Numeric;
  readonly nestingDepth?: Numeric;
  readonly totalValues?: Numeric;
  readonly tableEntries?: Numeric;
  readonly arrayElements?: Numeric;
  readonly stringBytes?: Numeric;
  readonly keyBytes?: Numeric;
  readonly retainedCommentBytes?: Numeric;
  readonly outputBytes?: Numeric;
}

export interface CfxValueBase {
  readonly assertion?: string;
  /** Lossy convenience conversion. Metadata and numeric kinds are discarded. */
  toPlainObject(): unknown;
}

export interface CfxStringValue extends CfxValueBase {
  readonly kind: "string";
  readonly value: string;
}

export interface CfxIntegerValue extends CfxValueBase {
  readonly kind: "integer";
  readonly value: bigint;
}

export interface CfxFloatValue extends CfxValueBase {
  readonly kind: "float";
  readonly value: number;
  readonly floatBits: bigint;
}

export interface CfxBooleanValue extends CfxValueBase {
  readonly kind: "boolean";
  readonly value: boolean;
}

export interface CfxNullValue extends CfxValueBase {
  readonly kind: "null";
}

export interface CfxArrayValue extends CfxValueBase {
  readonly kind: "array";
  readonly items: readonly CfxValue[];
}

export interface CfxTableValue extends CfxValueBase {
  readonly kind: "table";
  readonly entries: readonly (readonly [string, CfxValue])[];
}

export type CfxValue =
  | CfxStringValue
  | CfxIntegerValue
  | CfxFloatValue
  | CfxBooleanValue
  | CfxNullValue
  | CfxArrayValue
  | CfxTableValue;

export type Value = CfxValue;

export interface ValueConstructor {
  string(value: string, assertion?: string): CfxStringValue;
  integer(value: bigint | number, assertion?: string): CfxIntegerValue;
  float(value: number, assertion?: string): CfxFloatValue;
  fromFloatBits(bits: bigint | number, assertion?: string): CfxFloatValue;
  boolean(value: boolean, assertion?: string): CfxBooleanValue;
  null(assertion?: string): CfxNullValue;
  array(items: Iterable<CfxValue>, assertion?: string): CfxArrayValue;
  table(
    entries:
      | Iterable<readonly [string, CfxValue]>
      | ReadonlyMap<string, CfxValue>
      | Readonly<Record<string, CfxValue>>,
    assertion?: string,
  ): CfxTableValue;
}
export declare const Value: ValueConstructor;

export declare const Status: {
  readonly OK: 0;
  readonly INVALID_ARGUMENT: 1;
  readonly OUT_OF_MEMORY: 2;
  readonly INVALID_MODE: 3;
  readonly PARSE_ERROR: 4;
  readonly ABI_MISUSE: 5;
  readonly UNSUPPORTED_ABI_VERSION: 6;
  readonly UNSUPPORTED_REPRESENTATION: 7;
  readonly RESOURCE_LIMIT: 8;
  readonly IO_FAILURE: 9;
  readonly BUFFER_TOO_SMALL: 10;
  readonly STALE_REVISION: 11;
  readonly ITERATOR_INVALIDATED: 12;
  readonly END: 13;
};
export type StatusValue = (typeof Status)[keyof typeof Status];

export declare const ErrorCategory: {
  readonly NONE: "none";
  readonly INVALID_ARGUMENT: "invalid-argument";
  readonly INVALID_MODE: "invalid-mode";
  readonly INVALID_UTF8: "invalid-utf8";
  readonly UNEXPECTED_TOKEN: "unexpected-token";
  readonly INVALID_KEY: "invalid-key";
  readonly INVALID_STRING: "invalid-string";
  readonly INVALID_NUMBER: "invalid-number";
  readonly INTEGER_OVERFLOW: "integer-overflow";
  readonly NONFINITE_FLOAT: "non-finite-float";
  readonly DUPLICATE_KEY: "duplicate-key";
  readonly DUPLICATE_SECTION: "duplicate-or-conflicting-section";
  readonly ASSERTION_MISMATCH: "type-assertion-mismatch";
  readonly UNKNOWN_ASSERTION: "unknown-type-assertion";
  readonly INVALID_EDIT_OPERATION: "invalid-edit-operation";
  readonly RESOURCE_LIMIT: "resource-limit";
  readonly UNSUPPORTED_REPRESENTATION: "unsupported-representation";
  readonly IO_FAILURE: "io-failure";
  readonly ABI_MISUSE: "abi-misuse";
  readonly UNSUPPORTED_VERSION: "unsupported-version";
  readonly INVALID_ESCAPE: "invalid-escape";
  readonly FLOAT_UNDERFLOW: "float-underflow";
  readonly SCALAR_TABLE_CONFLICT: "scalar-table-conflict";
};
export type ErrorCategoryValue = (typeof ErrorCategory)[keyof typeof ErrorCategory];

export interface CfxErrorOptions {
  readonly status?: StatusValue | number;
  readonly category?: ErrorCategoryValue;
  readonly code?: number;
  readonly position?: Position;
  readonly firstPosition?: Position;
  readonly filename?: string;
}

export declare class CfxError extends Error {
  readonly status: StatusValue | number;
  readonly category: ErrorCategoryValue;
  readonly code: number;
  readonly position?: Position;
  readonly firstPosition?: Position;
  readonly filename?: string;
  constructor(message: string, options?: CfxErrorOptions);
}

export declare class CfxAddonLoadError extends CfxError {}
export declare class CfxArgumentError extends CfxError {}
export declare class CfxOutOfMemoryError extends CfxError {}
export declare class CfxInvalidModeError extends CfxError {}
export declare class CfxParseError extends CfxError {}
export declare class CfxAbiMisuseError extends CfxError {}
export declare class CfxUnsupportedAbiVersionError extends CfxError {}
export declare class CfxUnsupportedRepresentationError extends CfxError {}
export declare class CfxResourceLimitError extends CfxError {}
export declare class CfxIoError extends CfxError {}
export declare class CfxBufferTooSmallError extends CfxError {}
export declare class CfxStaleRevisionError extends CfxError {}
export declare class CfxIteratorInvalidatedError extends CfxError {}
export declare class CfxClosedHandleError extends CfxAbiMisuseError {}

export declare class Config {
  readonly closed: boolean;
  readonly mode: Mode;
  readonly root: CfxValue;
  lookup(path: Path): CfxValue;
  encode(): string;
  close(): void;
  [Symbol.dispose](): void;
}

export declare class SyntaxDocument extends Config {
  readonly revision: Numeric;
  render(): string;
  replaceScalar(path: Path, value: CfxValue, expectedRevision?: Numeric): void;
  insertAssignment(path: Path, value: CfxValue, expectedRevision?: Numeric): void;
  removeAssignment(path: Path, expectedRevision?: Numeric): void;
  createSection(path: Path, expectedRevision?: Numeric): void;
  removeSection(path: Path, expectedRevision?: Numeric): void;
  appendArrayElement(path: Path, value: CfxValue, expectedRevision?: Numeric): void;
  removeArrayElement(path: Path, index: Numeric, expectedRevision?: Numeric): void;
  appendArrayTableEntry(path: Path, value: CfxValue, expectedRevision?: Numeric): void;
  removeArrayTableEntry(path: Path, index: Numeric, expectedRevision?: Numeric): void;
  setAssertion(path: Path, name: string, expectedRevision?: Numeric): void;
  removeAssertion(path: Path, expectedRevision?: Numeric): void;
}

export interface InstanceOptions {
  readonly requestedAbiVersion?: Numeric;
}

export declare class Instance {
  constructor(options?: InstanceOptions);
  readonly abiVersion: number;
  readonly version: string;
  readonly closed: boolean;
  parseBytes(data: string | Uint8Array, mode: Mode, limits?: Limits): Config;
  parseSyntaxBytes(data: string | Uint8Array, mode: Mode, limits?: Limits): SyntaxDocument;
  parseFile(filename: string, mode?: Mode, limits?: Limits): Config;
  parseSyntaxFile(filename: string, mode?: Mode, limits?: Limits): SyntaxDocument;
  close(): void;
  [Symbol.dispose](): void;
}

export declare function parseBytes(
  data: string | Uint8Array,
  mode: Mode,
  limits?: Limits,
): Config;
export declare function parseSyntaxBytes(
  data: string | Uint8Array,
  mode: Mode,
  limits?: Limits,
): SyntaxDocument;
export declare function parseFile(
  filename: string,
  mode?: Mode,
  limits?: Limits,
): Config;
export declare function parseSyntaxFile(
  filename: string,
  mode?: Mode,
  limits?: Limits,
): SyntaxDocument;

export declare function valueEqual(left: CfxValue, right: CfxValue): boolean;
export declare function documentEqual(left: CfxValue, right: CfxValue): boolean;
