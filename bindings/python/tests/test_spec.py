"""Shared 119-case spec fixture suite for the Python binding.

The runner mirrors ``c/tests/spec_tests.c``: it discovers every source stem in
``tests/fixtures/spec``, rejects unknown or unpaired companion files, and
exercises only the public ``cfx`` API.
"""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Dict, List, Optional, Tuple

from cfx import (
    CfxError,
    Limits,
    Mode,
    Status,
    Value,
    parse_bytes,
    parse_syntax_bytes,
)

REPO_ROOT = Path(__file__).resolve().parents[3]
SPEC_ROOT = REPO_ROOT / "tests" / "fixtures" / "spec"
LANGUAGES = ("conf", "ini", "cfx")
CATEGORIES = ("valid", "invalid", "canonical", "lossless", "limits")
EXTENSIONS = {"conf": ".conf", "ini": ".ini", "cfx": ".cfx"}
COMPANIONS = {
    "expected.error",
    "expected.output",
    "expected.values",
    "limits",
    "changes",
}
LIMIT_NAMES = {
    "input-bytes": "input_bytes",
    "nesting-depth": "nesting_depth",
    "total-values": "total_values",
    "table-entries": "table_entries",
    "array-elements": "array_elements",
    "string-bytes": "string_bytes",
    "key-bytes": "key_bytes",
    "retained-comment-bytes": "retained_comment_bytes",
    "output-bytes": "output_bytes",
}


def _mode(language: str) -> Mode:
    return {"conf": Mode.CONF, "ini": Mode.INI, "cfx": Mode.CFX}[language]


def _discover(directory: Path, extension: str) -> Tuple[List[str], List[str]]:
    if not directory.is_dir():
        return [], [f"missing category directory: {directory}"]
    stems: List[str] = []
    problems: List[str] = []
    for entry in sorted(directory.iterdir()):
        if not entry.is_file():
            continue
        name = entry.name
        if name.endswith(extension):
            stems.append(name[: -len(extension)])
            continue
        if not any(name.endswith("." + suffix) for suffix in COMPANIONS):
            problems.append(f"unexpected fixture file: {entry}")
    known = set(stems)
    for entry in sorted(directory.iterdir()):
        if not entry.is_file() or entry.name.endswith(extension):
            continue
        for suffix in COMPANIONS:
            if entry.name.endswith("." + suffix):
                stem = entry.name[: -(len(suffix) + 1)]
                if stem not in known:
                    problems.append(f"unpaired companion file: {entry}")
                break
        else:
            problems.append(f"unknown fixture file: {entry}")
    return stems, problems


def _limits_for(base: Path) -> Optional[Limits]:
    path = Path(str(base) + ".limits")
    if not path.is_file():
        return None
    fields: Dict[str, int] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line:
            continue
        name, _, value = line.partition("=")
        field = LIMIT_NAMES.get(name)
        if field is None:
            continue
        fields[field] = int(value)
    return Limits(**fields)


def _expected_error(path: Path) -> Dict[str, int]:
    values: Dict[str, int] = {}
    for line in path.read_text(encoding="utf-8").splitlines():
        name, _, value = line.partition("=")
        if name in {"offset", "line", "column", "first_offset", "first_line", "first_column"}:
            values[name] = int(value)
    return values


def _check_error(error: CfxError, path: Path) -> bool:
    expected = _expected_error(path)
    category = None
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.startswith("category="):
            category = line[len("category=") :]
    if category is None:
        return False
    status = (
        Status.RESOURCE_LIMIT
        if category == "resource-limit"
        else Status.PARSE_ERROR
    )
    if error.status != status or error.category.value != category:
        return False
    if "offset" in expected:
        if error.position is None:
            return False
        if (
            error.position.offset != expected["offset"]
            or error.position.line != expected.get("line", 0)
            or error.position.column != expected.get("column", 0)
        ):
            return False
    if "first_offset" in expected:
        if error.first_position is None:
            return False
        if (
            error.first_position.offset != expected["first_offset"]
            or error.first_position.line != expected.get("first_line", 0)
            or error.first_position.column != expected.get("first_column", 0)
        ):
            return False
    return True


def _expected_value(language: str, kind: str, pointer: str, literal: Optional[str]):
    if kind in {"array", "table", "null", "boolean", "integer", "float", "assertion"}:
        return kind, pointer, literal
    if kind == "string":
        text = literal if literal is not None else '""'
        source = f"item = {text}\n".encode("utf-8")
        parsed = parse_bytes(source, Mode.CFX)
        try:
            expected = parsed.lookup("item").string
        finally:
            parsed.close()
        return kind, pointer, expected
    raise ValueError(f"unknown expected value kind: {kind}")


def _check_values(target, language: str, path: Path) -> bool:
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line:
            continue
        parts = line.split("\t")
        kind, pointer = parts[0], parts[1] if len(parts) > 1 else ""
        literal = parts[2] if len(parts) > 2 else None
        try:
            kind, pointer, literal = _expected_value(language, kind, pointer, literal)
            value = target.lookup(pointer)
        except CfxError:
            return False
        if kind in ("array", "table"):
            if value.kind.name.lower() != kind:
                return False
        elif kind == "null":
            if value.kind.name.lower() != "null":
                return False
        elif kind == "boolean":
            if value.kind.name.lower() != "boolean" or value.boolean != (
                literal == "true"
            ):
                return False
        elif kind == "integer":
            if value.kind.name.lower() != "integer" or value.integer != int(
                literal or "0"
            ):
                return False
        elif kind == "float":
            if value.kind.name.lower() != "float":
                return False
            expected_bits = int((literal or "0").removeprefix("0x"), 16)
            if value.float_bits != expected_bits:
                return False
        elif kind == "string":
            if value.kind.name.lower() != "string" or value.string != literal:
                return False
        elif kind == "assertion":
            if value.assertion != literal:
                return False
    return True


def _change_value(kind: str, literal: Optional[str]) -> Value:
    if kind == "table":
        return Value.table({})
    if kind == "array":
        return Value.array([])
    if kind == "null":
        return Value.null()
    if kind == "string":
        text = literal or '""'
        if len(text) >= 2 and text[0] == '"' and text[-1] == '"':
            text = text[1:-1]
        return Value.string(text)
    if kind == "integer":
        return Value.integer(int(literal or "0"))
    if kind == "float":
        text = literal or "0"
        if text.startswith("0x"):
            return Value.from_float_bits(int(text, 16))
        return Value.float(float(text))
    if kind == "boolean":
        return Value.boolean(literal == "true")
    raise ValueError(f"unknown change value kind: {kind}")


def _apply_changes(document, path: Path) -> bool:
    revision = 0
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line:
            continue
        parts = line.split("\t")
        op = parts[0]
        pointer = parts[1] if len(parts) > 1 else ""
        kind = parts[2] if len(parts) > 2 else None
        literal = parts[3] if len(parts) > 3 else None
        try:
            if op in {
                "replace-scalar",
                "insert-assignment",
                "append-array",
                "append-array-entry",
            }:
                value = _change_value(kind or "", literal)
                if op == "replace-scalar":
                    document.replace_scalar(pointer, value, revision)
                elif op == "insert-assignment":
                    document.insert_assignment(pointer, value, revision)
                elif op == "append-array":
                    document.append_array_element(pointer, value, revision)
                else:
                    document.append_array_table_entry(pointer, value, revision)
            elif op == "remove-assignment":
                document.remove_assignment(pointer, revision)
            elif op == "create-table":
                document.create_section(pointer, revision)
            elif op == "remove-table":
                document.remove_section(pointer, revision)
            elif op == "remove-array-element":
                document.remove_array_element(pointer, int(kind or "0"), revision)
            elif op == "remove-array-entry":
                document.remove_array_table_entry(pointer, int(kind or "0"), revision)
            elif op == "set-assertion":
                document.set_assertion(pointer, kind or "", revision)
            elif op == "remove-assertion":
                document.remove_assertion(pointer, revision)
            else:
                return False
        except (CfxError, ValueError):
            return False
        revision = document.revision
    return True


def run_case(language: str, category: str, stem: str) -> bool:
    directory = SPEC_ROOT / language / category
    base = directory / stem
    source_path = directory / f"{stem}{EXTENSIONS[language]}"
    try:
        source = source_path.read_bytes()
    except OSError:
        return False
    limits = _limits_for(base)
    syntax = category == "lossless"
    target = None
    try:
        if syntax:
            target = parse_syntax_bytes(source, _mode(language), limits)
        else:
            target = parse_bytes(source, _mode(language), limits)
    except CfxError as error:
        expected = Path(str(base) + ".expected.error")
        return expected.is_file() and _check_error(error, expected)

    try:
        if Path(str(base) + ".expected.error").is_file():
            return False
        changes = Path(str(base) + ".changes")
        if changes.is_file():
            if not syntax or not _apply_changes(target, changes):
                return False
        values = Path(str(base) + ".expected.values")
        if values.is_file() and not _check_values(target, language, values):
            return False
        output = Path(str(base) + ".expected.output")
        if output.is_file():
            expected_output = output.read_bytes()
            actual = target.render() if syntax else target.encode()
            if actual.encode("utf-8") != expected_output:
                return False
        return True
    except (CfxError, ValueError):
        return False
    finally:
        target.close()


def main() -> int:
    failures = 0
    total = 0
    for language in LANGUAGES:
        for category in CATEGORIES:
            directory = SPEC_ROOT / language / category
            stems, problems = _discover(directory, EXTENSIONS[language])
            for problem in problems:
                print(f"CFX_DISCOVERY failed {language}/{category}: {problem}", file=sys.stderr)
                failures += 1
            if problems:
                continue
            for stem in stems:
                total += 1
                case_id = f"{language}/{category}/{stem}"
                try:
                    passed = run_case(language, category, stem)
                except Exception as exc:  # noqa: BLE001 - report every case
                    print(f"CFX_CASE {case_id} failed: {exc}", file=sys.stderr)
                    passed = False
                print(f"CFX_CASE {case_id} {'passed' if passed else 'failed'}")
                sys.stdout.flush()
                if not passed:
                    failures += 1
    if total != 119:
        print(f"CFX_DISCOVERY expected 119 cases, found {total}", file=sys.stderr)
        failures += 1
    if failures:
        print(f"{failures} spec case(s) failed", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
