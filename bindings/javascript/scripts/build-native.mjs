#!/usr/bin/env node
// Build the CFX Node-API addon with the local Node headers and CMake only.

import { existsSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { spawnSync } from "node:child_process";

const scriptDir = dirname(fileURLToPath(import.meta.url));
const nativeDir = resolve(scriptDir, "..", "native");

function argument(name) {
  const prefix = `--${name}=`;
  for (let index = 0; index < process.argv.length; index += 1) {
    const value = process.argv[index];
    if (value === `--${name}`) {
      return process.argv[index + 1];
    }
    if (value.startsWith(prefix)) {
      return value.slice(prefix.length);
    }
  }
  return undefined;
}

const buildDir = resolve(argument("build-dir") ?? join(scriptDir, "..", "build"));

function nodeIncludeDir() {
  const candidates = [];
  if (process.env.CFX_NODE_INCLUDE_DIR) {
    candidates.push(process.env.CFX_NODE_INCLUDE_DIR);
  }
  candidates.push(resolve(dirname(process.execPath), "..", "include", "node"));
  for (const candidate of candidates) {
    if (existsSync(join(candidate, "node_api.h"))) {
      return candidate;
    }
  }
  const searched = candidates.join(", ");
  throw new Error(
    `local Node headers were not found (searched: ${searched}). ` +
      "Install the Node.js development headers and set CFX_NODE_INCLUDE_DIR.",
  );
}

function run(command, args) {
  const result = spawnSync(command, args, { stdio: "inherit" });
  if (result.error) {
    throw new Error(`failed to run ${command}: ${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`${command} exited with status ${result.status}`);
  }
}

try {
  const includeDir = nodeIncludeDir();
  run("cmake", [
    "-S",
    nativeDir,
    "-B",
    buildDir,
    `-DCFX_NODE_INCLUDE_DIR=${includeDir}`,
    "-DCMAKE_BUILD_TYPE=Release",
  ]);
  run("cmake", ["--build", buildDir, "--config", "Release"]);

  const candidates = [
    join(buildDir, "cfx_napi.node"),
    join(buildDir, "Release", "cfx_napi.node"),
    join(buildDir, "Debug", "cfx_napi.node"),
  ];
  const addon = candidates.find((candidate) => existsSync(candidate));
  if (!addon) {
    throw new Error(`the addon was not produced under ${buildDir}`);
  }
  process.stdout.write(`${addon}\n`);
} catch (error) {
  process.stderr.write(`${error instanceof Error ? error.message : String(error)}\n`);
  process.exitCode = 1;
}
