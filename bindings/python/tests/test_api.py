"""Behavioral tests for the Python binding's public API."""

from __future__ import annotations

import concurrent.futures
import tempfile
import unittest
from pathlib import Path

import cfx
from cfx import (
    Instance,
    Limits,
    Mode,
    Value,
    ValueKind,
    document_equal,
    parse_bytes,
    parse_file,
    parse_syntax_bytes,
    value_equal,
)


class ParsingTests(unittest.TestCase):
    def test_modes_are_reported(self) -> None:
        conf = parse_bytes(b"port = 8080\n", Mode.CONF)
        ini = parse_bytes(b"[server]\nport = 8080\n", Mode.INI)
        cfx_document = parse_bytes(b"port = 8080\n", Mode.CFX)
        try:
            self.assertIs(conf.mode, Mode.CONF)
            self.assertIs(ini.mode, Mode.INI)
            self.assertIs(cfx_document.mode, Mode.CFX)
        finally:
            conf.close()
            ini.close()
            cfx_document.close()

    def test_byte_parser_rejects_auto(self) -> None:
        with self.assertRaises(cfx.CfxInvalidModeError) as raised:
            parse_bytes(b"port = 8080\n", Mode.AUTO)
        self.assertEqual(raised.exception.category.value, "invalid-mode")

    def test_file_parser_accepts_auto(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            cases = {
                "settings.conf": ("port = 8080\n", Mode.CONF),
                "settings.ini": ("[s]\nport = 8080\n", Mode.INI),
                "settings.cfx": ("port = 8080\n", Mode.CFX),
            }
            for name, (text, expected) in cases.items():
                path = root / name
                path.write_text(text, encoding="utf-8")
                config = parse_file(path)
                try:
                    self.assertIs(config.mode, expected)
                finally:
                    config.close()

    def test_explicit_file_mode_overrides_extension(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "settings.conf"
            path.write_text("port = 8080\n", encoding="utf-8")
            config = parse_file(path, Mode.CFX)
            try:
                self.assertIs(config.mode, Mode.CFX)
            finally:
                config.close()


class LimitTests(unittest.TestCase):
    def test_omitted_limit_uses_default(self) -> None:
        config = parse_bytes(b"port = 8080\n", Mode.CONF)
        config.close()

    def test_explicit_zero_limit_is_enforced(self) -> None:
        with self.assertRaises(cfx.CfxResourceLimitError):
            parse_bytes(b"port = 8080\n", Mode.CONF, Limits(input_bytes=0))

    def test_negative_limit_fails_before_parsing(self) -> None:
        with self.assertRaises(cfx.CfxResourceLimitError):
            parse_bytes(b"port = 8080\n", Mode.CONF, Limits(input_bytes=-1))

    def test_oversized_limit_fails_before_parsing(self) -> None:
        with self.assertRaises(cfx.CfxResourceLimitError):
            parse_bytes(b"port = 8080\n", Mode.CONF, Limits(total_values=2**64))

    def test_boolean_limit_is_rejected(self) -> None:
        with self.assertRaises(cfx.CfxResourceLimitError):
            parse_bytes(b"port = 8080\n", Mode.CONF, Limits(input_bytes=True))

    def test_output_limit_applies_to_encoding(self) -> None:
        config = parse_bytes(b"port = 8080\n", Mode.CONF, Limits(output_bytes=1))
        try:
            with self.assertRaises(cfx.CfxResourceLimitError):
                config.encode()
        finally:
            config.close()


class ValueTests(unittest.TestCase):
    def test_int64_extremes(self) -> None:
        self.assertEqual(Value.integer(-(2**63)).integer, -(2**63))
        self.assertEqual(Value.integer(2**63 - 1).integer, 2**63 - 1)
        with self.assertRaises(cfx.CfxArgumentError):
            Value.integer(2**63)
        with self.assertRaises(cfx.CfxArgumentError):
            Value.integer(-(2**63) - 1)

    def test_bool_is_not_an_integer(self) -> None:
        with self.assertRaises(cfx.CfxArgumentError):
            Value.integer(True)
        self.assertFalse(value_equal(Value.boolean(True), Value.integer(1)))

    def test_float_bits_preserve_signed_zero(self) -> None:
        positive = Value.float(0.0)
        negative = Value.float(-0.0)
        self.assertEqual(positive.float_bits, 0x0000000000000000)
        self.assertEqual(negative.float_bits, 0x8000000000000000)
        self.assertFalse(value_equal(positive, negative))
        self.assertEqual(Value.from_float_bits(0x8000000000000000).float_bits, 0x8000000000000000)

    def test_non_finite_float_is_rejected(self) -> None:
        with self.assertRaises(cfx.CfxArgumentError):
            Value.float(float("nan"))
        with self.assertRaises(cfx.CfxArgumentError):
            Value.float(float("inf"))

    def test_kinds_are_distinct(self) -> None:
        self.assertFalse(value_equal(Value.integer(1), Value.float(1.0)))
        self.assertFalse(value_equal(Value.string("1"), Value.integer(1)))

    def test_table_order_does_not_affect_equality(self) -> None:
        left = Value.table([("a", Value.integer(1)), ("b", Value.integer(2))])
        right = Value.table([("b", Value.integer(2)), ("a", Value.integer(1))])
        self.assertTrue(value_equal(left, right))

    def test_document_equal_compares_assertions(self) -> None:
        plain = Value.integer(1)
        asserted = Value.integer(1, assertion="int")
        self.assertTrue(value_equal(plain, asserted))
        self.assertFalse(document_equal(plain, asserted))

    def test_to_python_keeps_conf_strings(self) -> None:
        config = parse_bytes(b"port = 8080\n", Mode.CONF)
        try:
            value = config.lookup("port")
            self.assertIs(value.kind, ValueKind.STRING)
            self.assertEqual(value.to_python(), "8080")
        finally:
            config.close()


class ErrorTests(unittest.TestCase):
    def test_position_and_first_position(self) -> None:
        with self.assertRaises(cfx.CfxParseError) as raised:
            parse_bytes(b"a.b = 1\na.b = 2\n", Mode.CFX)
        error = raised.exception
        self.assertEqual(error.category.value, "duplicate-key")
        self.assertIsNotNone(error.position)
        self.assertEqual(
            (error.position.offset, error.position.line, error.position.column),
            (8, 2, 1),
        )
        self.assertIsNotNone(error.first_position)
        self.assertEqual(
            (
                error.first_position.offset,
                error.first_position.line,
                error.first_position.column,
            ),
            (0, 1, 1),
        )

    def test_requested_abi_version_mismatch(self) -> None:
        with self.assertRaises(cfx.CfxUnsupportedAbiVersionError) as raised:
            Instance(requested_abi_version=1)
        self.assertEqual(raised.exception.category.value, "unsupported-version")

    def test_closing_instance_with_live_child_fails(self) -> None:
        instance = Instance()
        config = instance.parse_bytes(b"port = 8080\n", Mode.CONF)
        try:
            with self.assertRaises(cfx.CfxAbiMisuseError):
                instance.close()
            self.assertFalse(instance.closed)
        finally:
            config.close()
            instance.close()
        self.assertTrue(instance.closed)


class EditTests(unittest.TestCase):
    def _document(self, source: str):
        return parse_syntax_bytes(source.encode("utf-8"), Mode.CFX)

    def test_replace_scalar(self) -> None:
        document = self._document("a = 1\n")
        try:
            document.replace_scalar(["a"], Value.integer(2))
            self.assertEqual(document.lookup(["a"]).integer, 2)
            self.assertIn("a = 2", document.render())
        finally:
            document.close()

    def test_insert_and_remove_assignment(self) -> None:
        document = self._document("a = 1\n")
        try:
            document.insert_assignment(["b"], Value.string("x"))
            self.assertEqual(document.lookup(["b"]).string, "x")
            document.remove_assignment(["a"])
            with self.assertRaises(cfx.CfxArgumentError):
                document.lookup(["a"])
        finally:
            document.close()

    def test_create_and_remove_section(self) -> None:
        document = self._document("a = 1\n")
        try:
            document.create_section(["cache"])
            self.assertIs(document.lookup(["cache"]).kind, ValueKind.TABLE)
            document.remove_section(["cache"])
            with self.assertRaises(cfx.CfxArgumentError):
                document.lookup(["cache"])
        finally:
            document.close()

    def test_array_element_edits(self) -> None:
        document = self._document("list = [1, 2]\n")
        try:
            document.append_array_element(["list"], Value.integer(3))
            self.assertEqual(len(document.lookup(["list"]).items), 3)
            document.remove_array_element(["list"], 0)
            values = [item.integer for item in document.lookup(["list"]).items]
            self.assertEqual(values, [2, 3])
        finally:
            document.close()

    def test_array_table_entry_edits(self) -> None:
        document = self._document('[[products]]\nname = "Hammer"\n')
        try:
            document.append_array_table_entry(["products"], Value.table({}))
            self.assertEqual(len(document.lookup(["products"]).items), 2)
            document.remove_array_table_entry(["products"], 0)
            self.assertEqual(len(document.lookup(["products"]).items), 1)
        finally:
            document.close()

    def test_assertion_edits(self) -> None:
        document = self._document("count = 3\n")
        try:
            document.set_assertion(["count"], "int")
            self.assertEqual(document.lookup(["count"]).assertion, "int")
            document.remove_assertion(["count"])
            self.assertIsNone(document.lookup(["count"]).assertion)
        finally:
            document.close()

    def test_stale_revision_is_rejected(self) -> None:
        document = self._document("a = 1\n")
        try:
            document.replace_scalar(["a"], Value.integer(2))
            self.assertGreater(document.revision, 0)
            with self.assertRaises(cfx.CfxStaleRevisionError):
                document.replace_scalar(
                    ["a"], Value.integer(3), expected_revision=0
                )
        finally:
            document.close()


class LifecycleTests(unittest.TestCase):
    def test_standalone_documents_close_cleanly(self) -> None:
        for _ in range(10):
            config = parse_bytes(b"port = 8080\n", Mode.CONF)
            self.assertEqual(config.lookup("port").string, "8080")
            config.encode()
            config.close()
            document = parse_syntax_bytes(b"port = 8080\n", Mode.CONF)
            document.render()
            document.close()

    def test_handle_leak_stress(self) -> None:
        instance = Instance()
        for index in range(20):
            document = instance.parse_syntax_bytes(b"a = 1\n", Mode.CFX)
            document.lookup("a")
            document.replace_scalar(["a"], Value.integer(index + 2))
            document.render()
            document.close()
        instance.close()
        self.assertTrue(instance.closed)

    def test_concurrent_calls_are_serialized(self) -> None:
        instance = Instance()

        def worker(index: int) -> str:
            config = instance.parse_bytes(b"port = 8080\n", Mode.CONF)
            try:
                return config.lookup("port").string or ""
            finally:
                config.close()

        with concurrent.futures.ThreadPoolExecutor(max_workers=8) as pool:
            results = list(pool.map(worker, range(32)))
        self.assertEqual(results, ["8080"] * 32)
        instance.close()

    def test_context_managers(self) -> None:
        with Instance() as instance:
            with instance.parse_bytes(b"a = 1\n", Mode.CONF) as config:
                self.assertEqual(config.lookup("a").string, "1")
        with parse_syntax_bytes(b"a = 1\n", Mode.CFX) as document:
            self.assertIn("a = 1", document.render())


if __name__ == "__main__":
    unittest.main()
