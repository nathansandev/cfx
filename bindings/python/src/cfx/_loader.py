"""Deterministic loading of the shared ``libcfx`` library."""

from __future__ import annotations

import ctypes
import os
import sys
from ctypes.util import find_library
from pathlib import Path
from typing import Iterable, List, Optional

from . import _abi
from .errors import CfxLibraryLoadError

_PLATFORM_LIBRARY_NAMES = {
    "win32": ("cfx.dll", "libcfx.dll"),
    "darwin": ("libcfx.dylib",),
}
_DEFAULT_LIBRARY_NAMES = ("libcfx.so",)
_LIBRARY_NAMES = _PLATFORM_LIBRARY_NAMES.get(sys.platform, _DEFAULT_LIBRARY_NAMES)


def _package_native_candidates() -> Iterable[str]:
    native = Path(__file__).resolve().parent / "_native"
    for name in _LIBRARY_NAMES:
        yield str(native / name)


def _existing(path: str) -> Optional[str]:
    return path if Path(path).is_file() else None


def _instructions() -> str:
    return (
        "Build the C library first, for example: "
        "cmake -S c -B build/c-shared -DBUILD_SHARED_LIBS=ON && "
        "cmake --build build/c-shared. Then set CFX_LIB_PATH to the resulting "
        "libcfx shared library, or place it in cfx/_native/."
    )


def _resolve_candidates(library_path: Optional[str]) -> List[str]:
    if library_path is not None:
        resolved = _existing(library_path)
        if resolved is None:
            raise CfxLibraryLoadError(
                f"CFX library not found at {library_path}. {_instructions()}"
            )
        return [resolved]

    candidates: List[str] = []
    environment = os.environ.get("CFX_LIB_PATH")
    if environment:
        resolved = _existing(environment)
        if resolved is None:
            raise CfxLibraryLoadError(
                f"CFX_LIB_PATH points to a missing library: {environment}. "
                f"{_instructions()}"
            )
        candidates.append(resolved)

    candidates.extend(_package_native_candidates())

    discovered = find_library("cfx")
    if discovered:
        candidates.append(discovered)
    candidates.extend(_LIBRARY_NAMES)
    return candidates


def load_library(library_path: Optional[str] = None) -> ctypes.CDLL:
    """Load and validate ``libcfx``.

    Resolution order is explicit ``library_path``, ``CFX_LIB_PATH``, the
    package-local ``cfx/_native`` directory, then the operating system search
    path. No candidate is downloaded.
    """

    errors: List[str] = []
    for candidate in _resolve_candidates(library_path):
        try:
            library = ctypes.CDLL(candidate)
        except OSError as exc:  # pragma: no cover - platform dependent
            errors.append(f"{candidate}: {exc}")
            continue
        try:
            _abi.bind(library)
            abi_version = library.cfx_abi_version()
        except AttributeError as exc:
            errors.append(f"{candidate}: missing CFX ABI symbol ({exc})")
            continue
        if abi_version != _abi.CFX_ABI_VERSION:
            from .errors import ErrorCategory, Status

            raise CfxLibraryLoadError(
                f"{candidate} exposes ABI version {abi_version:#010x}, but this "
                f"binding requires {_abi.CFX_ABI_VERSION:#010x}",
                status=Status.UNSUPPORTED_ABI_VERSION,
                category=ErrorCategory.UNSUPPORTED_VERSION,
            )
        return library

    detail = "; ".join(errors) if errors else "no candidate path was found"
    raise CfxLibraryLoadError(f"unable to load the CFX library ({detail}). {_instructions()}")


_LIBRARY: Optional[ctypes.CDLL] = None
_LIBRARY_KEY: Optional[str] = None


def default_library(library_path: Optional[str] = None) -> ctypes.CDLL:
    """Return a cached library for the default or explicit path."""

    global _LIBRARY, _LIBRARY_KEY
    if _LIBRARY is not None and _LIBRARY_KEY == library_path:
        return _LIBRARY
    library = load_library(library_path)
    _LIBRARY = library
    _LIBRARY_KEY = library_path
    return library
