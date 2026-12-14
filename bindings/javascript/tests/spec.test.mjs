import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  CfxError,
  Mode,
  Status,
  Value,
  parseBytes,
  parseSyntaxBytes,
} from "../src/index.mjs";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const specRoot = join(repoRoot, "tests", "fixtures", "spec");
const languages = ["conf", "ini", "cfx"];
const categories = ["valid", "invalid", "canonical", "lossless", "limits"];
const extensions = { conf: ".conf", ini: ".ini", cfx: ".cfx" };
const companions = ["expected.error", "expected.output", "expected.values", "limits", "changes"];
const limitNames = {
  "input-bytes": "inputBytes",
  "nesting-depth": "nestingDepth",
  "total-values": "totalValues",
  "table-entries": "tableEntries",
  "array-elements": "arrayElements",
  "string-bytes": "stringBytes",
  "key-bytes": "keyBytes",
  "retained-comment-bytes": "retainedCommentBytes",
  "output-bytes": "outputBytes",
};

function modeFor(language) {
  return { conf: Mode.CONF, ini: Mode.INI, cfx: Mode.CFX }[language];
}

function discover(directory, extension) {
  const stems = [];
  const problems = [];
  let entries = [];
  try {
    entries = readdirSync(directory).sort();
  } catch {
    return { stems, problems: [`missing category directory: ${directory}`] };
  }
  for (const name of entries) {
    if (!statSync(join(directory, name)).isFile()) continue;
    if (name.endsWith(extension)) stems.push(name.slice(0, -extension.length));
  }
  const known = new Set(stems);
  for (const name of entries) {
    if (!statSync(join(directory, name)).isFile()) continue;
    if (name.endsWith(extension)) continue;
    const companion = companions.find((suffix) => name.endsWith(`.${suffix}`));
    if (!companion) problems.push(`unknown fixture file: ${join(directory, name)}`);
    else if (!known.has(name.slice(0, -(companion.length + 1)))) {
      problems.push(`unpaired companion file: ${join(directory, name)}`);
    }
  }
  return { stems, problems };
}

function limitsFor(base) {
  let text;
  try {
    text = readFileSync(`${base}.limits`, "utf8");
  } catch {
    return undefined;
  }
  const limits = {};
  for (const line of text.split("\n")) {
    if (!line) continue;
    const index = line.indexOf("=");
    if (index < 0) continue;
    const field = limitNames[line.slice(0, index)];
    if (field) limits[field] = BigInt(line.slice(index + 1));
  }
  return limits;
}

function expectedError(path) {
  const values = {};
  for (const line of readFileSync(path, "utf8").split("\n")) {
    const index = line.indexOf("=");
    if (index < 0) continue;
    const name = line.slice(0, index);
    if (["offset", "line", "column", "first_offset", "first_line", "first_column"].includes(name)) {
      values[name] = Number(line.slice(index + 1));
    } else if (name === "category") {
      values.category = line.slice(index + 1);
    }
  }
  return values;
}

function checkError(error, path) {
  const expected = expectedError(path);
  if (!(error instanceof CfxError)) return false;
  const status = expected.category === "resource-limit" ? Status.RESOURCE_LIMIT : Status.PARSE_ERROR;
  if (error.status !== status || error.category !== expected.category) return false;
  if (expected.offset !== undefined) {
    if (!error.position) return false;
    if (
      Number(error.position.offset) !== expected.offset ||
      Number(error.position.line) !== expected.line ||
      Number(error.position.column) !== expected.column
    ) return false;
  }
  if (expected.first_offset !== undefined) {
    if (!error.firstPosition) return false;
    if (
      Number(error.firstPosition.offset) !== expected.first_offset ||
      Number(error.firstPosition.line) !== expected.first_line ||
      Number(error.firstPosition.column) !== expected.first_column
    ) return false;
  }
  return true;
}

function compareValue(target, kind, pointer, literal) {
  const value = target.lookup(pointer);
  switch (kind) {
    case "array":
    case "table":
    case "null":
      return value.kind === kind;
    case "boolean":
      return value.kind === "boolean" && value.value === (literal === "true");
    case "integer":
      return value.kind === "integer" && value.value === BigInt(literal || "0");
    case "float":
      return value.kind === "float" && value.floatBits === BigInt(literal || "0");
    case "assertion":
      return value.assertion === literal;
    case "string": {
      const source = `item = ${literal ?? '""'}\n`;
      const parsed = parseBytes(source, Mode.CFX);
      try {
        return value.kind === "string" && value.value === parsed.lookup("item").value;
      } finally {
        parsed.close();
      }
    }
    default:
      return false;
  }
}

function checkValues(target, path) {
  for (const line of readFileSync(path, "utf8").split("\n")) {
    if (!line) continue;
    const parts = line.split("\t");
    if (!compareValue(target, parts[0], parts[1] ?? "", parts[2])) return false;
  }
  return true;
}

function changeValue(kind, literal) {
  if (kind === "table") return Value.table({});
  if (kind === "array") return Value.array([]);
  if (kind === "null") return Value.null();
  if (kind === "string") {
    const text = literal ?? '""';
    return Value.string(text.startsWith('"') && text.endsWith('"') ? text.slice(1, -1) : text);
  }
  if (kind === "integer") return Value.integer(BigInt(literal || "0"));
  if (kind === "float") return Value.float(Number(literal || "0"));
  if (kind === "boolean") return Value.boolean(literal === "true");
  throw new Error(`unknown change kind: ${kind}`);
}

function applyChanges(document, path) {
  let revision = 0;
  for (const line of readFileSync(path, "utf8").split("\n")) {
    if (!line) continue;
    const parts = line.split("\t");
    const [op, pointer, kind, literal] = parts;
    switch (op) {
      case "replace-scalar":
        document.replaceScalar(pointer, changeValue(kind, literal), revision);
        break;
      case "insert-assignment":
        document.insertAssignment(pointer, changeValue(kind, literal), revision);
        break;
      case "append-array":
        document.appendArrayElement(pointer, changeValue(kind, literal), revision);
        break;
      case "append-array-entry":
        document.appendArrayTableEntry(pointer, changeValue(kind), revision);
        break;
      case "remove-assignment":
        document.removeAssignment(pointer, revision);
        break;
      case "create-table":
        document.createSection(pointer, revision);
        break;
      case "remove-table":
        document.removeSection(pointer, revision);
        break;
      case "remove-array-element":
        document.removeArrayElement(pointer, Number(kind), revision);
        break;
      case "remove-array-entry":
        document.removeArrayTableEntry(pointer, Number(kind), revision);
        break;
      case "set-assertion":
        document.setAssertion(pointer, kind, revision);
        break;
      case "remove-assertion":
        document.removeAssertion(pointer, revision);
        break;
      default:
        return false;
    }
    revision = document.revision;
  }
  return true;
}

function runCase(language, category, stem) {
  const directory = join(specRoot, language, category);
  const base = join(directory, stem);
  const source = readFileSync(`${base}${extensions[language]}`);
  const limits = limitsFor(base);
  const syntax = category === "lossless";
  let target;
  try {
    target = syntax
      ? parseSyntaxBytes(source, modeFor(language), limits)
      : parseBytes(source, modeFor(language), limits);
  } catch (error) {
    try {
      readFileSync(`${base}.expected.error`);
    } catch {
      return false;
    }
    return checkError(error, `${base}.expected.error`);
  }
  try {
    try {
      readFileSync(`${base}.expected.error`);
      return false;
    } catch {}
    try {
      readFileSync(`${base}.changes`);
      if (!syntax || !applyChanges(target, `${base}.changes`)) return false;
    } catch {}
    try {
      readFileSync(`${base}.expected.values`);
      if (!checkValues(target, `${base}.expected.values`)) return false;
    } catch {}
    try {
      const expected = readFileSync(`${base}.expected.output`);
      const actual = syntax ? target.render() : target.encode();
      if (!Buffer.from(actual, "utf8").equals(expected)) return false;
    } catch {}
    return true;
  } catch {
    return false;
  } finally {
    target.close();
  }
}

let failures = 0;
let total = 0;
for (const language of languages) {
  for (const category of categories) {
    const directory = join(specRoot, language, category);
    const { stems, problems } = discover(directory, extensions[language]);
    for (const problem of problems) {
      console.error(`CFX_DISCOVERY failed ${language}/${category}: ${problem}`);
      failures += 1;
    }
    if (problems.length) continue;
    for (const stem of stems) {
      total += 1;
      const id = `${language}/${category}/${stem}`;
      let passed = false;
      try {
        passed = runCase(language, category, stem);
      } catch (error) {
        console.error(`CFX_CASE ${id} failed: ${error.message}`);
      }
      console.log(`CFX_CASE ${id} ${passed ? "passed" : "failed"}`);
      if (!passed) failures += 1;
    }
  }
}
if (total !== 119) {
  console.error(`CFX_DISCOVERY expected 119 cases, found ${total}`);
  failures += 1;
}
if (failures) {
  console.error(`${failures} spec case(s) failed`);
  process.exitCode = 1;
}
