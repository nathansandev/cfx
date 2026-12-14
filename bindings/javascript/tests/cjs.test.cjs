"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");

const cjs = require("../src/index.cjs");

test("require exposes the runtime API", () => {
  assert.equal(typeof cjs.Instance, "function");
  assert.equal(typeof cjs.parseBytes, "function");
  const config = cjs.parseBytes("port = 8080\n", cjs.Mode.CONF);
  try {
    assert.equal(config.lookup("port").value, "8080");
  } finally {
    config.close();
  }
});

test("ESM and CommonJS share class constructors", async () => {
  const esm = await import("../src/index.mjs");
  assert.equal(cjs.CfxError, esm.CfxError);
  assert.equal(cjs.Instance, esm.Instance);
  assert.equal(cjs.Value, esm.Value);
  const error = new cjs.CfxError("shared identity");
  assert.ok(error instanceof esm.CfxError);
});
