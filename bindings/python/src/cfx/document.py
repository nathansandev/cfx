"""Instance, Config, and SyntaxDocument handles over the CFX C ABI."""

from __future__ import annotations

import ctypes
import os
import threading
from ctypes import byref, c_char_p, c_uint8, c_uint32, c_uint64, c_void_p
from typing import Any, List, Optional, Sequence, Union

from . import _abi, _loader, _version
from .errors import (
    CfxAbiMisuseError,
    CfxArgumentError,
    CfxClosedHandleError,
    CfxError,
    ErrorCategory,
    Position,
    Status,
    error_class,
)
from .types import (
    Limits,
    Mode,
    Value,
    ValueKind,
    _coerce_limits,
    normalize_mode,
    normalize_path,
)

_UINT64_MAX = 2**64 - 1


def _status(status: int) -> Status:
    try:
        return Status(status)
    except ValueError:
        return Status.PARSE_ERROR


def _read_position(
    library: ctypes.CDLL,
    function: Any,
    error: c_void_p,
) -> Optional[Position]:
    present = c_uint8()
    offset = c_uint64()
    line = c_uint64()
    column = c_uint64()
    if function(
        error, byref(present), byref(offset), byref(line), byref(column)
    ) != _abi.CFX_STATUS_OK:
        return None
    if not present.value:
        return None
    return Position(offset.value, line.value, column.value)


def _read_error_message(library: ctypes.CDLL, error: c_void_p) -> str:
    data = c_void_p()
    size = c_uint64()
    if (
        library.cfx_error_message(error, byref(data), byref(size))
        != _abi.CFX_STATUS_OK
    ):
        return "CFX error"
    if not data.value or not size.value:
        return "CFX error"
    return ctypes.string_at(data.value, size.value).decode("utf-8", "replace")


def _fallback_category(status: Status) -> ErrorCategory:
    mapping = {
        Status.INVALID_ARGUMENT: ErrorCategory.INVALID_ARGUMENT,
        Status.INVALID_MODE: ErrorCategory.INVALID_MODE,
        Status.ABI_MISUSE: ErrorCategory.ABI_MISUSE,
        Status.UNSUPPORTED_ABI_VERSION: ErrorCategory.UNSUPPORTED_VERSION,
        Status.UNSUPPORTED_REPRESENTATION: ErrorCategory.UNSUPPORTED_REPRESENTATION,
        Status.RESOURCE_LIMIT: ErrorCategory.RESOURCE_LIMIT,
        Status.IO_FAILURE: ErrorCategory.IO_FAILURE,
        Status.STALE_REVISION: ErrorCategory.INVALID_EDIT_OPERATION,
        Status.ITERATOR_INVALIDATED: ErrorCategory.ABI_MISUSE,
    }
    return mapping.get(status, ErrorCategory.NONE)


def _build_error(
    library: ctypes.CDLL,
    status: int,
    error: c_void_p,
    filename: Optional[str] = None,
) -> CfxError:
    status_enum = _status(status)
    category = _fallback_category(status_enum)
    message = f"CFX operation failed with status {int(status)}"
    position: Optional[Position] = None
    first_position: Optional[Position] = None
    if error is not None and error.value:
        code = c_uint32()
        if library.cfx_error_code(error, byref(code)) == _abi.CFX_STATUS_OK:
            from .errors import category_for_code

            category = category_for_code(code.value)
        message = _read_error_message(library, error)
        position = _read_position(library, library.cfx_error_position, error)
        first_position = _read_position(
            library, library.cfx_error_first_declaration_position, error
        )
        library.cfx_error_release(error)
    error_type = error_class(status_enum)
    return error_type(
        message,
        status=status_enum,
        category=category,
        position=position,
        first_position=first_position,
        filename=filename,
    )


def _check(
    library: ctypes.CDLL,
    status: int,
    error: c_void_p,
    filename: Optional[str] = None,
) -> None:
    if status != _abi.CFX_STATUS_OK:
        raise _build_error(library, status, error, filename)


def _string_from_view(pointer: c_void_p, size: int) -> str:
    if not pointer.value or size == 0:
        return ""
    return ctypes.string_at(pointer.value, size).decode("utf-8")


def _snapshot_value(library: ctypes.CDLL, handle: c_void_p) -> Value:
    kind = c_uint32()
    status = library.cfx_value_kind(handle, byref(kind))
    if status != _abi.CFX_STATUS_OK:
        raise _build_error(library, status, c_void_p())

    assertion: Optional[str] = None
    present = c_uint8()
    name = c_void_p()
    name_size = c_uint64()
    status = library.cfx_value_get_assertion(
        handle, byref(present), byref(name), byref(name_size)
    )
    if status == _abi.CFX_STATUS_OK and present.value and name.value:
        assertion = ctypes.string_at(name.value, name_size.value).decode("utf-8")

    if kind.value == _abi.CFX_VALUE_KIND_STRING:
        data = c_void_p()
        size = c_uint64()
        _check(
            library,
            library.cfx_value_get_string(handle, byref(data), byref(size)),
            c_void_p(),
        )
        return Value(kind=ValueKind.STRING, string=_string_from_view(data, size.value), assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_INTEGER:
        number = ctypes.c_int64()
        _check(library, library.cfx_value_get_integer(handle, byref(number)), c_void_p())
        return Value(kind=ValueKind.INTEGER, integer=number.value, assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_FLOAT:
        bits = c_uint64()
        _check(library, library.cfx_value_get_float_bits(handle, byref(bits)), c_void_p())
        return Value(kind=ValueKind.FLOAT, float_bits=bits.value, assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_BOOLEAN:
        boolean = c_uint8()
        _check(library, library.cfx_value_get_boolean(handle, byref(boolean)), c_void_p())
        return Value(kind=ValueKind.BOOLEAN, boolean=bool(boolean.value), assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_NULL:
        return Value(kind=ValueKind.NULL, assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_ARRAY:
        length = c_uint64()
        _check(library, library.cfx_value_array_length(handle, byref(length)), c_void_p())
        items = []
        for index in range(length.value):
            item = c_void_p()
            error = c_void_p()
            _check(
                library,
                library.cfx_value_array_at(handle, index, byref(item), byref(error)),
                error,
            )
            items.append(_snapshot_value(library, item))
        return Value(kind=ValueKind.ARRAY, items=tuple(items), assertion=assertion)

    if kind.value == _abi.CFX_VALUE_KIND_TABLE:
        iterator = c_void_p()
        error = c_void_p()
        _check(
            library,
            library.cfx_table_iterator_create(handle, byref(iterator), byref(error)),
            error,
        )
        entries = []
        try:
            while True:
                key = c_void_p()
                key_size = c_uint64()
                item = c_void_p()
                error = c_void_p()
                status = library.cfx_iterator_next(
                    iterator, byref(key), byref(key_size), byref(item), byref(error)
                )
                if status == _abi.CFX_STATUS_END:
                    break
                _check(library, status, error)
                key_text = _string_from_view(key, key_size.value)
                entries.append((key_text, _snapshot_value(library, item)))
        finally:
            library.cfx_iterator_destroy(iterator)
        return Value(kind=ValueKind.TABLE, entries=tuple(entries), assertion=assertion)

    raise CfxError(
        f"unknown CFX value kind {kind.value}",
        status=Status.PARSE_ERROR,
        category=ErrorCategory.NONE,
    )


def _create_builder(library: ctypes.CDLL, instance: c_void_p, value: Value) -> c_void_p:
    builder = c_void_p()
    error = c_void_p()
    _check(
        library,
        library.cfx_value_builder_create(
            instance, c_uint32(int(value.kind)), byref(builder), byref(error)
        ),
        error,
    )
    try:
        if value.kind is ValueKind.STRING:
            data = (value.string or "").encode("utf-8")
            error = c_void_p()
            _check(
                library,
                library.cfx_value_builder_set_string(
                    builder, data, len(data), byref(error)
                ),
                error,
            )
        elif value.kind is ValueKind.INTEGER:
            error = c_void_p()
            _check(
                library,
                library.cfx_value_builder_set_integer(
                    builder, ctypes.c_int64(value.integer), byref(error)
                ),
                error,
            )
        elif value.kind is ValueKind.FLOAT:
            error = c_void_p()
            _check(
                library,
                library.cfx_value_builder_set_float_bits(
                    builder, c_uint64(value.float_bits), byref(error)
                ),
                error,
            )
        elif value.kind is ValueKind.BOOLEAN:
            error = c_void_p()
            _check(
                library,
                library.cfx_value_builder_set_boolean(
                    builder, c_uint8(1 if value.boolean else 0), byref(error)
                ),
                error,
            )
        elif value.kind is ValueKind.ARRAY:
            for item in value.items:
                child = _create_builder(library, instance, item)
                try:
                    error = c_void_p()
                    _check(
                        library,
                        library.cfx_value_builder_array_append(
                            builder, child, byref(error)
                        ),
                        error,
                    )
                finally:
                    library.cfx_value_builder_release(child)
        elif value.kind is ValueKind.TABLE:
            for key, item in value.entries:
                child = _create_builder(library, instance, item)
                try:
                    encoded = key.encode("utf-8")
                    error = c_void_p()
                    _check(
                        library,
                        library.cfx_value_builder_table_set(
                            builder, encoded, len(encoded), child, byref(error)
                        ),
                        error,
                    )
                finally:
                    library.cfx_value_builder_release(child)
        return builder
    except BaseException:
        library.cfx_value_builder_release(builder)
        raise


def _create_path(
    library: ctypes.CDLL, instance: c_void_p, components: Sequence[str]
) -> c_void_p:
    path = c_void_p()
    error = c_void_p()
    if components:
        encoded = [component.encode("utf-8") for component in components]
        pieces = (c_char_p * len(encoded))(*encoded)
        sizes = (c_uint64 * len(encoded))(*[len(item) for item in encoded])
        status = library.cfx_path_create(
            instance, pieces, sizes, len(encoded), byref(path), byref(error)
        )
    else:
        status = library.cfx_path_create(
            instance, None, None, 0, byref(path), byref(error)
        )
    _check(library, status, error)
    return path


def _create_options(
    library: ctypes.CDLL, instance: c_void_p, limits: Optional[Limits]
) -> Optional[c_void_p]:
    if limits is None:
        return None
    dimensions = limits.dimension_items()
    options = c_void_p()
    error = c_void_p()
    _check(
        library,
        library.cfx_parse_options_create(instance, byref(options), byref(error)),
        error,
    )
    try:
        for dimension, value in dimensions:
            error = c_void_p()
            _check(
                library,
                library.cfx_parse_options_set_limit(
                    options, c_uint32(dimension), c_uint64(value), byref(error)
                ),
                error,
            )
        return options
    except BaseException:
        library.cfx_parse_options_release(options)
        raise


def _read_buffer(library: ctypes.CDLL, function: Any, handle: c_void_p) -> str:
    buffer = c_void_p()
    error = c_void_p()
    _check(library, function(handle, byref(buffer), byref(error)), error)
    try:
        data = c_void_p()
        size = c_uint64()
        _check(
            library,
            library.cfx_buffer_data(buffer, byref(data), byref(size)),
            c_void_p(),
        )
        if not data.value or size.value == 0:
            return ""
        return ctypes.string_at(data.value, size.value).decode("utf-8")
    finally:
        library.cfx_buffer_release(buffer)


class _Core:
    """Owns one ``cfx_instance_t`` and serializes access to it."""

    def __init__(
        self,
        library_path: Optional[str] = None,
        requested_abi_version: int = _abi.CFX_ABI_VERSION,
    ) -> None:
        if (
            isinstance(requested_abi_version, bool)
            or not isinstance(requested_abi_version, int)
            or requested_abi_version < 0
            or requested_abi_version > 0xFFFFFFFF
        ):
            raise CfxArgumentError("requested_abi_version must be a uint32")
        self.library = _loader.default_library(library_path)
        self.lock = threading.RLock()
        self.handle = c_void_p()
        self.closed = False
        error = c_void_p()
        status = self.library.cfx_instance_create(
            c_uint32(requested_abi_version),
            _abi.cfx_allocate_fn(),
            _abi.cfx_deallocate_fn(),
            None,
            byref(self.handle),
            byref(error),
        )
        if status != _abi.CFX_STATUS_OK:
            raise _build_error(self.library, status, error)

    @property
    def abi_version(self) -> int:
        return int(self.library.cfx_abi_version())

    def ensure_open(self) -> None:
        if self.closed:
            raise CfxClosedHandleError(
                "the CFX instance has been closed",
                status=Status.ABI_MISUSE,
                category=ErrorCategory.ABI_MISUSE,
            )

    def close(self) -> None:
        with self.lock:
            if self.closed:
                return
            status = self.library.cfx_instance_release(self.handle)
            if status != _abi.CFX_STATUS_OK:
                error = _build_error(self.library, status, c_void_p())
                if isinstance(error, CfxAbiMisuseError):
                    raise CfxAbiMisuseError(
                        "cannot close the CFX instance while child handles are live",
                        status=Status.ABI_MISUSE,
                        category=ErrorCategory.ABI_MISUSE,
                    )
                raise error
            self.closed = True
            self.handle = c_void_p()


def _parse_document(
    core: _Core,
    *,
    syntax: bool,
    mode: Union[Mode, int, str],
    data: Optional[bytes] = None,
    filename: Optional[Union[str, os.PathLike[str]]] = None,
    limits: Optional[Limits] = None,
    owns_core: bool = False,
) -> Union["Config", "SyntaxDocument"]:
    resolved_mode = normalize_mode(mode)
    normalized_limits = _coerce_limits(limits)
    if data is None and filename is None:
        raise CfxArgumentError("either data or filename is required")
    with core.lock:
        core.ensure_open()
        options = _create_options(core.library, core.handle, normalized_limits)
        try:
            handle = c_void_p()
            error = c_void_p()
            if data is not None:
                payload = bytes(data)
                function = (
                    core.library.cfx_parse_syntax_bytes
                    if syntax
                    else core.library.cfx_parse_bytes
                )
                status = function(
                    core.handle,
                    c_uint32(int(resolved_mode)),
                    payload,
                    len(payload),
                    options,
                    byref(handle),
                    byref(error),
                )
                display_name = None
            else:
                path = os.fsencode(os.fspath(filename))
                function = (
                    core.library.cfx_parse_syntax_file
                    if syntax
                    else core.library.cfx_parse_file
                )
                status = function(
                    core.handle,
                    c_uint32(int(resolved_mode)),
                    path,
                    options,
                    byref(handle),
                    byref(error),
                )
                display_name = os.fspath(filename)
            _check(core.library, status, error, display_name)
        finally:
            if options is not None:
                core.library.cfx_parse_options_release(options)
    if syntax:
        return SyntaxDocument(core, handle, owns_core=owns_core, filename=display_name)
    return Config(core, handle, owns_core=owns_core, filename=display_name)


class Config:
    """An immutable parsed configuration."""

    def __init__(
        self,
        core: _Core,
        handle: c_void_p,
        *,
        owns_core: bool = False,
        filename: Optional[str] = None,
    ) -> None:
        self._core = core
        self._handle = handle
        self._owns_core = owns_core
        self._closed = False
        self.filename = filename

    def _ensure_open(self) -> None:
        if self._closed:
            raise CfxClosedHandleError(
                "the CFX config has been closed",
                status=Status.ABI_MISUSE,
                category=ErrorCategory.ABI_MISUSE,
            )

    @property
    def mode(self) -> Mode:
        with self._core.lock:
            self._ensure_open()
            mode = c_uint32()
            _check(
                self._core.library,
                self._core.library.cfx_config_mode(self._handle, byref(mode)),
                c_void_p(),
            )
            return Mode(mode.value)

    @property
    def root(self) -> Value:
        with self._core.lock:
            self._ensure_open()
            value = c_void_p()
            _check(
                self._core.library,
                self._core.library.cfx_config_root(self._handle, byref(value)),
                c_void_p(),
            )
            return _snapshot_value(self._core.library, value)

    def lookup(self, path: "str | Sequence[str]") -> Value:
        components = normalize_path(path)
        with self._core.lock:
            self._ensure_open()
            target = _create_path(self._core.library, self._core.handle, components)
            try:
                value = c_void_p()
                error = c_void_p()
                _check(
                    self._core.library,
                    self._core.library.cfx_config_lookup(
                        self._handle, target, byref(value), byref(error)
                    ),
                    error,
                    self.filename,
                )
                return _snapshot_value(self._core.library, value)
            finally:
                self._core.library.cfx_path_release(target)

    def encode(self) -> str:
        with self._core.lock:
            self._ensure_open()
            return _read_buffer(
                self._core.library,
                self._core.library.cfx_config_encode_to_buffer,
                self._handle,
            )

    def close(self) -> None:
        if self._closed:
            return
        with self._core.lock:
            status = self._core.library.cfx_config_release(self._handle)
            if status != _abi.CFX_STATUS_OK:
                raise _build_error(self._core.library, status, c_void_p())
            self._closed = True
            self._handle = c_void_p()
        if self._owns_core:
            self._core.close()

    def __enter__(self) -> "Config":
        return self

    def __exit__(self, *exc_info: object) -> None:
        self.close()


class SyntaxDocument:
    """A source-preserving, editable CFX document."""

    def __init__(
        self,
        core: _Core,
        handle: c_void_p,
        *,
        owns_core: bool = False,
        filename: Optional[str] = None,
    ) -> None:
        self._core = core
        self._handle = handle
        self._owns_core = owns_core
        self._closed = False
        self.filename = filename

    def _ensure_open(self) -> None:
        if self._closed:
            raise CfxClosedHandleError(
                "the CFX syntax document has been closed",
                status=Status.ABI_MISUSE,
                category=ErrorCategory.ABI_MISUSE,
            )

    @property
    def mode(self) -> Mode:
        with self._core.lock:
            self._ensure_open()
            mode = c_uint32()
            _check(
                self._core.library,
                self._core.library.cfx_syntax_document_mode(
                    self._handle, byref(mode)
                ),
                c_void_p(),
            )
            return Mode(mode.value)

    @property
    def revision(self) -> int:
        with self._core.lock:
            self._ensure_open()
            revision = c_uint64()
            _check(
                self._core.library,
                self._core.library.cfx_syntax_document_revision(
                    self._handle, byref(revision)
                ),
                c_void_p(),
            )
            return revision.value

    @property
    def root(self) -> Value:
        with self._core.lock:
            self._ensure_open()
            value = c_void_p()
            _check(
                self._core.library,
                self._core.library.cfx_syntax_document_root(
                    self._handle, byref(value)
                ),
                c_void_p(),
            )
            return _snapshot_value(self._core.library, value)

    def lookup(self, path: "str | Sequence[str]") -> Value:
        components = normalize_path(path)
        with self._core.lock:
            self._ensure_open()
            target = _create_path(self._core.library, self._core.handle, components)
            try:
                value = c_void_p()
                error = c_void_p()
                _check(
                    self._core.library,
                    self._core.library.cfx_syntax_document_lookup(
                        self._handle, target, byref(value), byref(error)
                    ),
                    error,
                    self.filename,
                )
                return _snapshot_value(self._core.library, value)
            finally:
                self._core.library.cfx_path_release(target)

    def encode(self) -> str:
        with self._core.lock:
            self._ensure_open()
            return _read_buffer(
                self._core.library,
                self._core.library.cfx_syntax_document_encode_to_buffer,
                self._handle,
            )

    def render(self) -> str:
        with self._core.lock:
            self._ensure_open()
            return _read_buffer(
                self._core.library,
                self._core.library.cfx_syntax_document_render_to_buffer,
                self._handle,
            )

    def _edit(
        self,
        function: Any,
        path: "str | Sequence[str]",
        expected_revision: Optional[int],
        *,
        value: Optional[Value] = None,
        index: Optional[int] = None,
        assertion: Optional[str] = None,
    ) -> None:
        components = normalize_path(path)
        with self._core.lock:
            self._ensure_open()
            revision = self.revision if expected_revision is None else expected_revision
            if (
                isinstance(revision, bool)
                or not isinstance(revision, int)
                or revision < 0
                or revision > _UINT64_MAX
            ):
                raise CfxArgumentError("expected_revision must be a uint64")
            target = _create_path(self._core.library, self._core.handle, components)
            builder: Optional[c_void_p] = None
            try:
                if value is not None:
                    builder = _create_builder(
                        self._core.library, self._core.handle, value
                    )
                error = c_void_p()
                if index is not None:
                    status = function(
                        self._handle,
                        target,
                        c_uint64(index),
                        c_uint64(revision),
                        byref(error),
                    )
                elif assertion is not None:
                    encoded = assertion.encode("utf-8")
                    status = function(
                        self._handle,
                        target,
                        encoded,
                        len(encoded),
                        c_uint64(revision),
                        byref(error),
                    )
                elif builder is not None:
                    status = function(
                        self._handle, target, builder, c_uint64(revision), byref(error)
                    )
                else:
                    status = function(
                        self._handle, target, c_uint64(revision), byref(error)
                    )
                _check(self._core.library, status, error, self.filename)
            finally:
                if builder is not None:
                    self._core.library.cfx_value_builder_release(builder)
                self._core.library.cfx_path_release(target)

    def replace_scalar(
        self,
        path: "str | Sequence[str]",
        value: Value,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_replace_scalar,
            path,
            expected_revision,
            value=value,
        )

    def insert_assignment(
        self,
        path: "str | Sequence[str]",
        value: Value,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_insert_assignment,
            path,
            expected_revision,
            value=value,
        )

    def remove_assignment(
        self,
        path: "str | Sequence[str]",
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_remove_assignment,
            path,
            expected_revision,
        )

    def create_section(
        self,
        path: "str | Sequence[str]",
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_create_section,
            path,
            expected_revision,
        )

    def remove_section(
        self,
        path: "str | Sequence[str]",
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_remove_section,
            path,
            expected_revision,
        )

    def append_array_element(
        self,
        path: "str | Sequence[str]",
        value: Value,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_append_array_element,
            path,
            expected_revision,
            value=value,
        )

    def remove_array_element(
        self,
        path: "str | Sequence[str]",
        index: int,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_remove_array_element,
            path,
            expected_revision,
            index=index,
        )

    def append_array_table_entry(
        self,
        path: "str | Sequence[str]",
        value: Value,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_append_array_table_entry,
            path,
            expected_revision,
            value=value,
        )

    def remove_array_table_entry(
        self,
        path: "str | Sequence[str]",
        index: int,
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_remove_array_table_entry,
            path,
            expected_revision,
            index=index,
        )

    def set_assertion(
        self,
        path: "str | Sequence[str]",
        name: str,
        expected_revision: Optional[int] = None,
    ) -> None:
        if not isinstance(name, str):
            raise CfxArgumentError("assertion name must be str")
        self._edit(
            self._core.library.cfx_syntax_document_set_assertion,
            path,
            expected_revision,
            assertion=name,
        )

    def remove_assertion(
        self,
        path: "str | Sequence[str]",
        expected_revision: Optional[int] = None,
    ) -> None:
        self._edit(
            self._core.library.cfx_syntax_document_remove_assertion,
            path,
            expected_revision,
        )

    def close(self) -> None:
        if self._closed:
            return
        with self._core.lock:
            status = self._core.library.cfx_syntax_document_release(self._handle)
            if status != _abi.CFX_STATUS_OK:
                raise _build_error(self._core.library, status, c_void_p())
            self._closed = True
            self._handle = c_void_p()
        if self._owns_core:
            self._core.close()

    def __enter__(self) -> "SyntaxDocument":
        return self

    def __exit__(self, *exc_info: object) -> None:
        self.close()


class Instance:
    """An explicit CFX instance with a shared library handle."""

    def __init__(
        self,
        requested_abi_version: int = _abi.CFX_ABI_VERSION,
        *,
        library_path: Optional[str] = None,
    ) -> None:
        self._core = _Core(library_path, requested_abi_version)

    @property
    def abi_version(self) -> int:
        return self._core.abi_version

    @property
    def version(self) -> str:
        return _version.VERSION

    @property
    def closed(self) -> bool:
        return self._core.closed

    def parse_bytes(
        self,
        data: Union[bytes, bytearray, memoryview, str],
        mode: Union[Mode, int, str],
        limits: Optional[Limits] = None,
    ) -> Config:
        payload = data.encode("utf-8") if isinstance(data, str) else bytes(data)
        return _parse_document(
            self._core, syntax=False, mode=mode, data=payload, limits=limits
        )  # type: ignore[return-value]

    def parse_syntax_bytes(
        self,
        data: Union[bytes, bytearray, memoryview, str],
        mode: Union[Mode, int, str],
        limits: Optional[Limits] = None,
    ) -> SyntaxDocument:
        payload = data.encode("utf-8") if isinstance(data, str) else bytes(data)
        return _parse_document(
            self._core, syntax=True, mode=mode, data=payload, limits=limits
        )  # type: ignore[return-value]

    def parse_file(
        self,
        filename: Union[str, os.PathLike[str]],
        mode: Union[Mode, int, str] = Mode.AUTO,
        limits: Optional[Limits] = None,
    ) -> Config:
        return _parse_document(
            self._core,
            syntax=False,
            mode=mode,
            filename=filename,
            limits=limits,
        )  # type: ignore[return-value]

    def parse_syntax_file(
        self,
        filename: Union[str, os.PathLike[str]],
        mode: Union[Mode, int, str] = Mode.AUTO,
        limits: Optional[Limits] = None,
    ) -> SyntaxDocument:
        return _parse_document(
            self._core,
            syntax=True,
            mode=mode,
            filename=filename,
            limits=limits,
        )  # type: ignore[return-value]

    def close(self) -> None:
        self._core.close()

    def __enter__(self) -> "Instance":
        return self

    def __exit__(self, *exc_info: object) -> None:
        self.close()


def _standalone_parse(
    *,
    syntax: bool,
    data: Optional[bytes],
    filename: Optional[Union[str, os.PathLike[str]]],
    mode: Union[Mode, int, str],
    limits: Optional[Limits],
    requested_abi_version: int,
    library_path: Optional[str],
) -> Union[Config, SyntaxDocument]:
    core = _Core(library_path, requested_abi_version)
    try:
        return _parse_document(
            core,
            syntax=syntax,
            mode=mode,
            data=data,
            filename=filename,
            limits=limits,
            owns_core=True,
        )
    except BaseException:
        core.close()
        raise


def parse_bytes(
    data: Union[bytes, bytearray, memoryview, str],
    mode: Union[Mode, int, str],
    limits: Optional[Limits] = None,
    *,
    requested_abi_version: int = _abi.CFX_ABI_VERSION,
    library_path: Optional[str] = None,
) -> Config:
    payload = data.encode("utf-8") if isinstance(data, str) else bytes(data)
    return _standalone_parse(
        syntax=False,
        data=payload,
        filename=None,
        mode=mode,
        limits=limits,
        requested_abi_version=requested_abi_version,
        library_path=library_path,
    )  # type: ignore[return-value]


def parse_syntax_bytes(
    data: Union[bytes, bytearray, memoryview, str],
    mode: Union[Mode, int, str],
    limits: Optional[Limits] = None,
    *,
    requested_abi_version: int = _abi.CFX_ABI_VERSION,
    library_path: Optional[str] = None,
) -> SyntaxDocument:
    payload = data.encode("utf-8") if isinstance(data, str) else bytes(data)
    return _standalone_parse(
        syntax=True,
        data=payload,
        filename=None,
        mode=mode,
        limits=limits,
        requested_abi_version=requested_abi_version,
        library_path=library_path,
    )  # type: ignore[return-value]


def parse_file(
    filename: Union[str, os.PathLike[str]],
    mode: Union[Mode, int, str] = Mode.AUTO,
    limits: Optional[Limits] = None,
    *,
    requested_abi_version: int = _abi.CFX_ABI_VERSION,
    library_path: Optional[str] = None,
) -> Config:
    return _standalone_parse(
        syntax=False,
        data=None,
        filename=filename,
        mode=mode,
        limits=limits,
        requested_abi_version=requested_abi_version,
        library_path=library_path,
    )  # type: ignore[return-value]


def parse_syntax_file(
    filename: Union[str, os.PathLike[str]],
    mode: Union[Mode, int, str] = Mode.AUTO,
    limits: Optional[Limits] = None,
    *,
    requested_abi_version: int = _abi.CFX_ABI_VERSION,
    library_path: Optional[str] = None,
) -> SyntaxDocument:
    return _standalone_parse(
        syntax=True,
        data=None,
        filename=filename,
        mode=mode,
        limits=limits,
        requested_abi_version=requested_abi_version,
        library_path=library_path,
    )  # type: ignore[return-value]
