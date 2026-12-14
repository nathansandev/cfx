import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  Instance,
  Mode,
  Value,
  ValueKind,
  CfxAbiMisuseError,
  CfxArgumentError,
  CfxInvalidModeError,
  CfxParseError,
  CfxResourceLimitError,
  CfxStaleRevisionError,
  CfxUnsupportedAbiVersionError,
  documentEqual,
  parseBytes,
  parseFile,
  parseSyntaxBytes,
  valueEqual,
} from "../src/index.mjs";
import * as api from "../src/index.mjs";

const packageRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");

function withConfig(text, mode, inspect) {
  const config = parseBytes(text, mode);
  try {
    return inspect(config);
  } finally {
    config.close();
  }
}

function withDocument(text, inspect) {
  const document = parseSyntaxBytes(text, Mode.CFX);
  try {
    return inspect(document);
  } finally {
    document.close();
  }
}

test("modes are reported", () => {
  withConfig("port = 8080\n", Mode.CONF, (config) => {
    assert.equal(config.mode, Mode.CONF);
  });
  withConfig("[s]\nport = 8080\n", Mode.INI, (config) => {
    assert.equal(config.mode, Mode.INI);
  });
  withConfig("port = 8080\n", Mode.CFX, (config) => {
    assert.equal(config.mode, Mode.CFX);
  });
});

test("byte parsers reject AUTO", () => {
  assert.throws(
    () => parseBytes("port = 8080\n", Mode.AUTO),
    (error) => error instanceof CfxInvalidModeError && error.category === "invalid-mode",
  );
});

test("file parsers accept AUTO", () => {
  const directory = mkdtempSync(join(tmpdir(), "cfx-js-"));
  try {
    const cases = [
      ["settings.conf", "port = 8080\n", Mode.CONF],
      ["settings.ini", "[s]\nport = 8080\n", Mode.INI],
      ["settings.cfx", "port = 8080\n", Mode.CFX],
    ];
    for (const [name, text, mode] of cases) {
      const path = join(directory, name);
      writeFileSync(path, text);
      const config = parseFile(path);
      try {
        assert.equal(config.mode, mode);
      } finally {
        config.close();
      }
    }
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

test("explicit file mode overrides the extension", () => {
  const directory = mkdtempSync(join(tmpdir(), "cfx-js-"));
  try {
    const path = join(directory, "settings.conf");
    writeFileSync(path, "port = 8080\n");
    const config = parseFile(path, Mode.CFX);
    try {
      assert.equal(config.mode, Mode.CFX);
    } finally {
      config.close();
    }
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

test("limits distinguish omitted and zero", () => {
  withConfig("port = 8080\n", Mode.CONF, (config) => {
    assert.equal(config.lookup("port").value, "8080");
  });
  assert.throws(
    () => parseBytes("port = 8080\n", Mode.CONF, { inputBytes: 0 }),
    CfxResourceLimitError,
  );
  assert.throws(
    () => parseBytes("port = 8080\n", Mode.CONF, { inputBytes: -1 }),
    CfxResourceLimitError,
  );
  assert.throws(
    () => parseBytes("port = 8080\n", Mode.CONF, { totalValues: 2n ** 64n }),
    CfxResourceLimitError,
  );
});

test("output limit applies to encoding", () => {
  const config = parseBytes("port = 8080\n", Mode.CONF, { outputBytes: 1 });
  try {
    assert.throws(() => config.encode(), CfxResourceLimitError);
  } finally {
    config.close();
  }
});

test("integer values use bigint and the exact int64 range", () => {
  assert.equal(Value.integer(-(2n ** 63n)).value, -(2n ** 63n));
  assert.equal(Value.integer(2n ** 63n - 1n).value, 2n ** 63n - 1n);
  assert.throws(() => Value.integer(2n ** 63n), CfxArgumentError);
  assert.throws(() => Value.integer(-(2n ** 63n) - 1n), CfxArgumentError);
  assert.throws(() => Value.integer(1.5), CfxArgumentError);
});

test("boolean and integer kinds stay distinct", () => {
  assert.equal(valueEqual(Value.boolean(true), Value.integer(1n)), false);
  assert.equal(valueEqual(Value.integer(1n), Value.float(1)), false);
});

test("float bits preserve signed zero", () => {
  const positive = Value.float(0);
  const negative = Value.float(-0);
  assert.equal(positive.floatBits, 0x0000000000000000n);
  assert.equal(negative.floatBits, 0x8000000000000000n);
  assert.equal(valueEqual(positive, negative), false);
  assert.equal(Value.fromFloatBits(0x8000000000000000n).floatBits, 0x8000000000000000n);
  assert.throws(() => Value.float(Number.NaN), CfxArgumentError);
  assert.throws(() => Value.float(Number.POSITIVE_INFINITY), CfxArgumentError);
});

test("tables compare without key order", () => {
  const left = Value.table([["a", Value.integer(1n)], ["b", Value.integer(2n)]]);
  const right = Value.table([["b", Value.integer(2n)], ["a", Value.integer(1n)]]);
  assert.equal(valueEqual(left, right), true);
});

test("assertions are compared only by documentEqual", () => {
  const plain = Value.integer(1n);
  const asserted = Value.integer(1n, "int");
  assert.equal(valueEqual(plain, asserted), true);
  assert.equal(documentEqual(plain, asserted), false);
});

test("toPlainObject keeps CONF strings", () => {
  withConfig("port = 8080\n", Mode.CONF, (config) => {
    const value = config.lookup("port");
    assert.equal(value.kind, ValueKind.STRING);
    assert.equal(value.toPlainObject(), "8080");
  });
});

test("structured errors carry positions", () => {
  assert.throws(
    () => parseBytes("a.b = 1\na.b = 2\n", Mode.CFX),
    (error) => {
      assert.ok(error instanceof CfxParseError);
      assert.equal(error.category, "duplicate-key");
      assert.deepEqual(error.position, { offset: 8, line: 2, column: 1 });
      assert.deepEqual(error.firstPosition, { offset: 0, line: 1, column: 1 });
      return true;
    },
  );
});

test("requested ABI version mismatch is reported", () => {
  assert.throws(
    () => new Instance({ requestedAbiVersion: 1 }),
    (error) =>
      error instanceof CfxUnsupportedAbiVersionError &&
      error.category === "unsupported-version",
  );
});

test("closing an instance with live children fails", () => {
  const instance = new Instance();
  const config = instance.parseBytes("port = 8080\n", Mode.CONF);
  try {
    assert.throws(() => instance.close(), CfxAbiMisuseError);
    assert.equal(instance.closed, false);
  } finally {
    config.close();
    instance.close();
  }
  assert.equal(instance.closed, true);
});

test("replace scalar and stale revisions", () => {
  withDocument("a = 1\n", (document) => {
    document.replaceScalar(["a"], Value.integer(2n));
    assert.equal(document.lookup(["a"]).value, 2n);
    assert.ok(document.render().includes("a = 2"));
    assert.ok(document.revision > 0);
    assert.throws(
      () => document.replaceScalar(["a"], Value.integer(3n), 0),
      CfxStaleRevisionError,
    );
  });
});

test("insert and remove assignment", () => {
  withDocument("a = 1\n", (document) => {
    document.insertAssignment(["b"], Value.string("x"));
    assert.equal(document.lookup(["b"]).value, "x");
    document.removeAssignment(["a"]);
    assert.throws(() => document.lookup(["a"]), CfxArgumentError);
  });
});

test("create and remove section", () => {
  withDocument("a = 1\n", (document) => {
    document.createSection(["cache"]);
    assert.equal(document.lookup(["cache"]).kind, ValueKind.TABLE);
    document.removeSection(["cache"]);
    assert.throws(() => document.lookup(["cache"]), CfxArgumentError);
  });
});

test("array element edits", () => {
  withDocument("list = [1, 2]\n", (document) => {
    document.appendArrayElement(["list"], Value.integer(3n));
    assert.equal(document.lookup(["list"]).items.length, 3);
    document.removeArrayElement(["list"], 0);
    assert.deepEqual(
      document.lookup(["list"]).items.map((item) => item.value),
      [2n, 3n],
    );
  });
});

test("array table entry edits", () => {
  withDocument('[[products]]\nname = "Hammer"\n', (document) => {
    document.appendArrayTableEntry(["products"], Value.table({}));
    assert.equal(document.lookup(["products"]).items.length, 2);
    document.removeArrayTableEntry(["products"], 0);
    assert.equal(document.lookup(["products"]).items.length, 1);
  });
});

test("assertion edits", () => {
  withDocument("count = 3\n", (document) => {
    document.setAssertion(["count"], "int");
    assert.equal(document.lookup(["count"]).assertion, "int");
    document.removeAssertion(["count"]);
    assert.equal(document.lookup(["count"]).assertion, undefined);
  });
});

test("standalone documents own a private instance", () => {
  for (let index = 0; index < 10; index += 1) {
    const config = parseBytes("port = 8080\n", Mode.CONF);
    assert.equal(config.lookup("port").value, "8080");
    config.encode();
    config.close();
    const document = parseSyntaxBytes("port = 8080\n", Mode.CONF);
    document.render();
    document.close();
  }
});

test("handle leak stress releases every child", () => {
  const instance = new Instance();
  for (let index = 0; index < 20; index += 1) {
    const document = instance.parseSyntaxBytes("a = 1\n", Mode.CFX);
    document.lookup("a");
    document.replaceScalar(["a"], Value.integer(BigInt(index + 2)));
    document.render();
    document.close();
  }
  instance.close();
  assert.equal(instance.closed, true);
});

test("Symbol.dispose closes documents", () => {
  const document = parseSyntaxBytes("a = 1\n", Mode.CFX);
  document[Symbol.dispose]();
  assert.equal(document.closed, true);
  document.close();
});

test("runtime exports are declared in the TypeScript surface", () => {
  const declarations = readFileSync(join(packageRoot, "types", "index.d.ts"), "utf8");
  for (const name of Object.keys(api)) {
    if (name === "default") continue;
    const pattern = new RegExp(`export declare (?:class|function|const) ${name}\\b`);
    assert.match(declarations, pattern, `${name} is missing from index.d.ts`);
  }
});
