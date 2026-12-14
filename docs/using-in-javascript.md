# Using CFX from JavaScript and TypeScript

## Install with npm

In a Node.js 20+ project, install [@nathansan/cfx](https://www.npmjs.com/package/@nathansan/cfx).
JavaScript and TypeScript use the same package. It includes native code,
ES module and CommonJS entry points, and declarations for both.

```sh
npm install @nathansan/cfx
```

Version 0.1.0 supports Linux x64 with glibc. The 0.2.0 release also targets
Linux ARM64, macOS Intel and Apple silicon, and Windows x64. No separate CFX
SDK is required.

Save this as `app.mjs` and run `node app.mjs`. For CommonJS, save it as
`app.cjs` and replace the import with `const { Mode, parseBytes } = require("@nathansan/cfx");`.

```js
import { Mode, parseBytes } from "@nathansan/cfx";

const config = parseBytes("port = 8080", Mode.CFX);
try {
  const port = config.lookup("port");
  if (port.kind === "integer") console.log(port.value); // 8080n
} finally {
  config.close();
}
```

### TypeScript

Save the same example as `app.mts`. After the `kind` check, TypeScript
narrows `port.value` to `bigint`. Use TypeScript 5.2 or later for the
disposable resource declarations. In a fresh project, compile and run with

```sh
npm install --save-dev typescript
npx tsc app.mts --strict --module NodeNext --target ES2022 --outDir dist
node dist/app.mjs
```

## Run the example

Build the addon with local Node headers and run the
[bundled example](../bindings/javascript/examples/basic.mjs) from the package
directory.

```sh
node bindings/javascript/scripts/build-native.mjs --build-dir build/js-native
cd bindings/javascript
CFX_NODE_ADDON_PATH="$PWD/../../build/js-native/cfx_napi.node" \
  node examples/basic.mjs
```

The example prints `8080`. `examples/basic.cjs` uses CommonJS, and
`examples/basic.ts` runs on Node 22.18 or later with native type stripping.

## Project integration

The loader checks `CFX_NODE_ADDON_PATH` first, then the installed
`prebuilds/<platform>-<architecture>/` directory. In a source checkout
without prebuilds it searches the package-local `build/` and the repository
`build/js-native/` directories. Build it
offline with CMake and the local Node headers; the build script looks for
`CFX_NODE_INCLUDE_DIR` and then `<node-prefix>/include/node`. It never downloads
headers or native binaries. A missing addon fails with an actionable
`CfxAddonLoadError`.

Package exports provide `import` and `require` entries over a single CommonJS
runtime graph, so class identity is shared across module systems.

## Parse configuration from memory

`parseBytes` parses a document and returns a `Config` that owns a private
instance. `Instance` manages an explicit native instance; close it after its
documents.

```js
import { Mode, parseBytes } from "@nathansan/cfx";

const config = parseBytes("port = 8080\n", Mode.CONF);
try {
  const port = config.lookup("port");
  if (port.kind !== "string") throw new Error("port is not a string");
  console.log(port.value);
} finally {
  config.close();
}
```

`Mode.CONF`, `Mode.INI`, and `Mode.CFX` are valid for in-memory parsing;
`Mode.AUTO` is valid only for file parsing. Lookup paths accept a `/`-separated
string or an array of decoded key components. Arrays use decimal indices.

CFX `integer` values use `bigint`, preserving the full signed 64-bit range.
`float` values expose the finite `value` and the exact IEEE-754 `floatBits`
bigint, so `-0.0` and `+0.0` remain distinct.

## Read a configuration file

`parseFile` and `parseSyntaxFile` accept `Mode.AUTO` (the default) and select
the grammar from the `.conf`, `.ini`, or `.cfx` extension without regard to
case. An explicit mode overrides the extension. File I/O failures raise
`CfxIoError` with an unpositioned `io-failure` category and the source filename.

```js
import { parseFile } from "@nathansan/cfx";

const config = parseFile("settings.CFX");
try {
  console.log(config.mode);
} finally {
  config.close();
}
```

## Format selection

Byte parsers require a concrete mode and raise `CfxInvalidModeError` for
`Mode.AUTO`. File parsers accept `Mode.AUTO` or an explicit mode:

| Mode | Grammar |
| --- | --- |
| `Mode.CONF` | CONF |
| `Mode.INI` | INI |
| `Mode.CFX` | CFX |
| `Mode.AUTO` | File parsers only; inferred from the extension |

## Edit a value while preserving formatting

`parseSyntaxBytes` and `parseSyntaxFile` return a `SyntaxDocument` with all
eleven edit operations. Pass `expectedRevision` to detect concurrent changes;
omitting it uses the current revision.

```js
import { Mode, Value, parseSyntaxBytes } from "@nathansan/cfx";

const doc = parseSyntaxBytes('host = "example.com"\nport = 8080\n', Mode.CFX);
try {
  doc.replaceScalar(["host"], Value.string("example.org"));
  doc.replaceScalar(["port"], Value.integer(9090n));
  doc.insertAssignment(["debug"], Value.boolean(true));
  doc.createSection(["cache"]);
  doc.insertAssignment(["cache", "size"], Value.integer(100n));
  console.log(doc.render());
} finally {
  doc.close();
}
```

A successful edit that changes the source increments `revision` and invalidates
previously returned `Value` snapshots. Access values again through `lookup` or
`root`. A stale revision raises `CfxStaleRevisionError`.

## Limits and errors

`Limits` accepts the nine resource dimensions as `bigint` or safe integer
numbers. Omitted dimensions keep the C ABI defaults; an explicit `0n` enforces a
zero cap.

```js
import { Limits, Mode, parseBytes } from "@nathansan/cfx";

const config = parseBytes("port = 8080\n", Mode.CONF, { inputBytes: 64n });
try {
  console.log(config.encode());
} finally {
  config.close();
}
```

Parse failures throw a `CfxError` subclass carrying `status`, `category`,
`message`, optional `position`, optional `firstPosition`, and optional
`filename`. `valueEqual` compares kinds strictly and ignores assertions;
`documentEqual` also compares recursive CFX assertion metadata. Strings from
CONF and INI are never coerced, and `toPlainObject()` is opt-in and lossy for
metadata and numeric kinds.

Close handles with `.close()` or `[Symbol.dispose]()` (supporting TypeScript
`using` declarations). `Instance.close()` raises `CfxAbiMisuseError` while child
documents are live and keeps the instance valid.

## Public API surface

| Module entry | Exports |
| --- | --- |
| `@nathansan/cfx` | `Instance`, `Config`, `SyntaxDocument`, `parseBytes`, `parseFile`, `parseSyntaxBytes`, `parseSyntaxFile` |
| Values | `Mode`, `ValueKind`, `Value`, `valueEqual`, `documentEqual`, and the `CfxValue` discriminated union |
| Errors | `Status`, `ErrorCategory`, `CfxError` and focused subclasses such as `CfxParseError`, `CfxStaleRevisionError`, and `CfxAddonLoadError` |

Node executes one JavaScript thread per Isolate or worker, and the addon keeps
no mutable global state. See the [C ABI specification](c-abi-specification.md)
for ownership and lifetime rules.
