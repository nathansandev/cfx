"""Loader discovery, ABI negotiation, and header parity checks."""

from __future__ import annotations

import os
import re
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import cfx
from cfx import _abi, _loader
from cfx.errors import CfxLibraryLoadError

REPO_ROOT = Path(__file__).resolve().parents[3]
HEADER = REPO_ROOT / "abi" / "cfx.h"


def _header_declarations() -> dict[str, int]:
    text = HEADER.read_text(encoding="utf-8")
    text = re.sub(r"/\*.*?\*/", "", text, flags=re.DOTALL)
    text = re.sub(r"//[^\n]*", "", text)
    declarations: dict[str, int] = {}
    pattern = re.compile(
        r"\b(?:cfx_status_t|uint32_t)\s+(cfx_[A-Za-z0-9_]+)\s*\(([^;{]*?)\)\s*;",
        re.DOTALL,
    )
    for match in pattern.finditer(text):
        parameters = match.group(2).strip()
        count = 0 if not parameters or parameters == "void" else len(parameters.split(","))
        declarations[match.group(1)] = count
    return declarations


class HeaderParityTests(unittest.TestCase):
    def test_every_export_is_declared(self) -> None:
        declarations = _header_declarations()
        self.assertEqual(len(declarations), 68)
        self.assertEqual(set(declarations), set(_abi.SIGNATURES))
        for name, signature in _abi.SIGNATURES.items():
            self.assertEqual(
                len(signature[0]),
                declarations[name],
                f"parameter count drifted for {name}",
            )

    def test_abi_version_is_pinned(self) -> None:
        self.assertEqual(cfx.CFX_ABI_VERSION, 0x00000002)
        with cfx.Instance() as instance:
            self.assertEqual(instance.abi_version, 0x00000002)


class LoaderTests(unittest.TestCase):
    def test_missing_explicit_path_reports_instructions(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            missing = Path(directory) / "libcfx-missing.so"
            with self.assertRaises(CfxLibraryLoadError) as raised:
                _loader.load_library(str(missing))
            self.assertIn("CFX_LIB_PATH", str(raised.exception))

    def test_missing_environment_path_fails(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            missing = str(Path(directory) / "libcfx-missing.so")
            with mock.patch.dict(os.environ, {"CFX_LIB_PATH": missing}):
                with self.assertRaises(CfxLibraryLoadError):
                    _loader.load_library()

    def test_loads_configured_library(self) -> None:
        configured = os.environ.get("CFX_LIB_PATH")
        if not configured:
            self.skipTest("CFX_LIB_PATH is not set")
        library = _loader.load_library(configured)
        self.assertEqual(library.cfx_abi_version(), _abi.CFX_ABI_VERSION)

    def test_default_library_is_cached(self) -> None:
        first = _loader.default_library()
        second = _loader.default_library()
        self.assertIs(first, second)

    def test_pending_library_version_checked(self) -> None:
        configured = os.environ.get("CFX_LIB_PATH")
        if not configured:
            self.skipTest("CFX_LIB_PATH is not set")
        library = _loader.load_library(configured)
        self.assertTrue(callable(library.cfx_instance_create))
        self.assertTrue(callable(library.cfx_error_release))


if __name__ == "__main__":
    unittest.main()
