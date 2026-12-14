"""Semantic types shared by the CFX Python binding."""

from __future__ import annotations

import math
import struct
from dataclasses import dataclass
from enum import IntEnum
from typing import Any, Dict, Iterable, List, Mapping, Optional, Sequence, Tuple

from . import _abi
from .errors import (
    CfxArgumentError,
    CfxResourceLimitError,
    ErrorCategory,
    Status,
)

_INT64_MIN = -(2**63)
_INT64_MAX = 2**63 - 1
_UINT64_MAX = 2**64 - 1
_FLOAT = struct.Struct("<d")
_UINT64 = struct.Struct("<Q")


class Mode(IntEnum):
    AUTO = _abi.CFX_MODE_AUTO
    CONF = _abi.CFX_MODE_CONF
    INI = _abi.CFX_MODE_INI
    CFX = _abi.CFX_MODE_CFX


class ValueKind(IntEnum):
    STRING = _abi.CFX_VALUE_KIND_STRING
    INTEGER = _abi.CFX_VALUE_KIND_INTEGER
    FLOAT = _abi.CFX_VALUE_KIND_FLOAT
    BOOLEAN = _abi.CFX_VALUE_KIND_BOOLEAN
    NULL = _abi.CFX_VALUE_KIND_NULL
    ARRAY = _abi.CFX_VALUE_KIND_ARRAY
    TABLE = _abi.CFX_VALUE_KIND_TABLE


_LIMIT_DIMENSIONS = {
    "input_bytes": _abi.CFX_LIMIT_INPUT_BYTES,
    "nesting_depth": _abi.CFX_LIMIT_NESTING_DEPTH,
    "total_values": _abi.CFX_LIMIT_TOTAL_VALUES,
    "table_entries": _abi.CFX_LIMIT_TABLE_ENTRIES,
    "array_elements": _abi.CFX_LIMIT_ARRAY_ELEMENTS,
    "string_bytes": _abi.CFX_LIMIT_STRING_BYTES,
    "key_bytes": _abi.CFX_LIMIT_KEY_BYTES,
    "retained_comment_bytes": _abi.CFX_LIMIT_RETAINED_COMMENT_BYTES,
    "output_bytes": _abi.CFX_LIMIT_OUTPUT_BYTES,
}


def _validate_limit(name: str, value: Optional[int]) -> Optional[int]:
    if value is None:
        return None
    if isinstance(value, bool) or not isinstance(value, int):
        raise CfxResourceLimitError(
            f"{name} must be an integer, got {type(value).__name__}",
            status=Status.RESOURCE_LIMIT,
            category=ErrorCategory.RESOURCE_LIMIT,
        )
    if value < 0:
        raise CfxResourceLimitError(
            f"{name} must not be negative",
            status=Status.RESOURCE_LIMIT,
            category=ErrorCategory.RESOURCE_LIMIT,
        )
    if value > _UINT64_MAX:
        raise CfxResourceLimitError(
            f"{name} exceeds the uint64 range",
            status=Status.RESOURCE_LIMIT,
            category=ErrorCategory.RESOURCE_LIMIT,
        )
    return value


@dataclass(frozen=True)
class Limits:
    """Optional parse limits.

    ``None`` keeps the C ABI default for a dimension. An explicit ``0``
    enforces a zero cap.
    """

    input_bytes: Optional[int] = None
    nesting_depth: Optional[int] = None
    total_values: Optional[int] = None
    table_entries: Optional[int] = None
    array_elements: Optional[int] = None
    string_bytes: Optional[int] = None
    key_bytes: Optional[int] = None
    retained_comment_bytes: Optional[int] = None
    output_bytes: Optional[int] = None

    def dimension_items(self) -> List[Tuple[int, int]]:
        items: List[Tuple[int, int]] = []
        for name, dimension in _LIMIT_DIMENSIONS.items():
            raw = getattr(self, name)
            value = _validate_limit(name, raw)
            if value is not None:
                items.append((dimension, value))
        return items


def _coerce_limits(limits: Optional[Any]) -> Optional[Limits]:
    if limits is None:
        return None
    if isinstance(limits, Limits):
        return limits
    if isinstance(limits, Mapping):
        unknown = set(limits) - set(_LIMIT_DIMENSIONS)
        if unknown:
            raise CfxArgumentError(f"unknown limit: {sorted(unknown)[0]}")
        return Limits(**dict(limits))
    raise CfxArgumentError("limits must be a Limits instance or mapping")


class Value:
    """An immutable host-owned snapshot of a CFX value."""

    def __init__(
        self,
        kind: ValueKind,
        *,
        string: Optional[str] = None,
        integer: Optional[int] = None,
        float_bits: Optional[int] = None,
        boolean: Optional[bool] = None,
        items: Tuple["Value", ...] = (),
        entries: Tuple[Tuple[str, "Value"], ...] = (),
        assertion: Optional[str] = None,
    ) -> None:
        object.__setattr__(self, "kind", kind)
        object.__setattr__(self, "string", string)
        object.__setattr__(self, "integer", integer)
        object.__setattr__(self, "float_bits", float_bits)
        object.__setattr__(self, "boolean", boolean)
        object.__setattr__(self, "items", items)
        object.__setattr__(self, "entries", entries)
        object.__setattr__(self, "assertion", assertion)

    def __setattr__(self, name: str, value: object) -> None:
        raise AttributeError("Value instances are immutable")

    @classmethod
    def string(cls, value: str, *, assertion: Optional[str] = None) -> "Value":
        if not isinstance(value, str):
            raise CfxArgumentError("string values must be str")
        return cls(ValueKind.STRING, string=value, assertion=assertion)

    @classmethod
    def integer(cls, value: int, *, assertion: Optional[str] = None) -> "Value":
        if isinstance(value, bool) or not isinstance(value, int):
            raise CfxArgumentError("integer values must be int, not bool")
        if value < _INT64_MIN or value > _INT64_MAX:
            raise CfxArgumentError("integer value is outside the int64 range")
        return cls(ValueKind.INTEGER, integer=value, assertion=assertion)

    @classmethod
    def float(cls, value: float, *, assertion: Optional[str] = None) -> "Value":
        if isinstance(value, bool) or not isinstance(value, (int, float)):
            raise CfxArgumentError("float values must be numeric")
        number = float(value)
        if not math.isfinite(number):
            raise CfxArgumentError("float values must be finite")
        return cls(ValueKind.FLOAT, float_bits=from_float(number), assertion=assertion)

    @classmethod
    def from_float_bits(cls, bits: int, *, assertion: Optional[str] = None) -> "Value":
        if isinstance(bits, bool) or not isinstance(bits, int):
            raise CfxArgumentError("float bits must be int")
        if bits < 0 or bits > _UINT64_MAX:
            raise CfxArgumentError("float bits exceed the uint64 range")
        number = to_float(bits)
        if not math.isfinite(number):
            raise CfxArgumentError("float bit pattern is not finite")
        return cls(ValueKind.FLOAT, float_bits=bits, assertion=assertion)

    @classmethod
    def boolean(cls, value: bool, *, assertion: Optional[str] = None) -> "Value":
        if not isinstance(value, bool):
            raise CfxArgumentError("boolean values must be bool")
        return cls(ValueKind.BOOLEAN, boolean=value, assertion=assertion)

    @classmethod
    def null(cls, *, assertion: Optional[str] = None) -> "Value":
        return cls(ValueKind.NULL, assertion=assertion)

    @classmethod
    def array(
        cls, items: Iterable["Value"], *, assertion: Optional[str] = None
    ) -> "Value":
        values = tuple(items)
        for item in values:
            if not isinstance(item, Value):
                raise CfxArgumentError("array items must be Value instances")
        return cls(ValueKind.ARRAY, items=values, assertion=assertion)

    @classmethod
    def table(
        cls,
        entries: "Mapping[str, Value] | Iterable[Tuple[str, Value]]",
        *,
        assertion: Optional[str] = None,
    ) -> "Value":
        source = entries.items() if isinstance(entries, Mapping) else entries
        pairs: List[Tuple[str, Value]] = []
        seen = set()
        for key, value in source:
            if not isinstance(key, str):
                raise CfxArgumentError("table keys must be str")
            if not isinstance(value, Value):
                raise CfxArgumentError("table values must be Value instances")
            if key in seen:
                raise CfxArgumentError(f"duplicate table key: {key}")
            seen.add(key)
            pairs.append((key, value))
        return cls(ValueKind.TABLE, entries=tuple(pairs), assertion=assertion)

    @property
    def float_value(self) -> Optional[float]:
        return None if self.float_bits is None else to_float(self.float_bits)

    def table_entry(self, key: str) -> Optional["Value"]:
        for entry_key, value in self.entries:
            if entry_key == key:
                return value
        return None

    def to_python(self) -> Any:
        """Convert to plain Python data.

        Metadata and numeric kind information are lost on purpose, and string
        values are never coerced into numbers or booleans.
        """

        if self.kind is ValueKind.STRING:
            return self.string
        if self.kind is ValueKind.INTEGER:
            return self.integer
        if self.kind is ValueKind.FLOAT:
            return self.float_value
        if self.kind is ValueKind.BOOLEAN:
            return self.boolean
        if self.kind is ValueKind.NULL:
            return None
        if self.kind is ValueKind.ARRAY:
            return [item.to_python() for item in self.items]
        return {key: value.to_python() for key, value in self.entries}

    def __repr__(self) -> str:  # pragma: no cover - diagnostic helper
        return f"Value({self.kind.name}, {self.to_python()!r})"


def from_float(number: float) -> int:
    return _UINT64.unpack(_FLOAT.pack(number))[0]


def to_float(bits: int) -> float:
    return _FLOAT.unpack(_UINT64.pack(bits))[0]


def _equal(left: Value, right: Value, compare_assertions: bool) -> bool:
    if left.kind is not right.kind:
        return False
    if compare_assertions and left.assertion != right.assertion:
        return False
    if left.kind is ValueKind.STRING:
        return left.string == right.string
    if left.kind is ValueKind.INTEGER:
        return left.integer == right.integer
    if left.kind is ValueKind.FLOAT:
        return left.float_bits == right.float_bits
    if left.kind is ValueKind.BOOLEAN:
        return left.boolean == right.boolean
    if left.kind is ValueKind.NULL:
        return True
    if left.kind is ValueKind.ARRAY:
        return len(left.items) == len(right.items) and all(
            _equal(a, b, compare_assertions) for a, b in zip(left.items, right.items)
        )
    if len(left.entries) != len(right.entries):
        return False
    right_table = dict(right.entries)
    if set(dict(left.entries)) != set(right_table):
        return False
    return all(
        _equal(value, right_table[key], compare_assertions)
        for key, value in left.entries
    )


def value_equal(left: Value, right: Value) -> bool:
    """Strict semantic equality; assertions are ignored."""

    if not isinstance(left, Value) or not isinstance(right, Value):
        raise CfxArgumentError("value_equal requires two Value instances")
    return _equal(left, right, False)


def document_equal(left: Value, right: Value) -> bool:
    """Strict semantic equality including recursive CFX assertion metadata."""

    if not isinstance(left, Value) or not isinstance(right, Value):
        raise CfxArgumentError("document_equal requires two Value instances")
    return _equal(left, right, True)


def normalize_mode(mode: "Mode | int | str") -> Mode:
    if isinstance(mode, Mode):
        return mode
    if isinstance(mode, str):
        try:
            return Mode[mode.upper()]
        except KeyError:
            raise CfxArgumentError(f"unknown mode: {mode}") from None
    try:
        return Mode(mode)
    except ValueError:
        raise CfxArgumentError(f"unknown mode: {mode}") from None


def normalize_path(path: "str | Sequence[str]") -> List[str]:
    if isinstance(path, str):
        text = path[1:] if path.startswith("/") else path
        if not text:
            return []
        return [
            part.replace("~1", "/").replace("~0", "~")
            for part in text.split("/")
        ]
    parts = list(path)
    for part in parts:
        if not isinstance(part, str):
            raise CfxArgumentError("path components must be str")
    return parts
