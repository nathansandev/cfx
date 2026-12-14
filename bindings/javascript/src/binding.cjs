"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { CfxAddonLoadError, Status, ErrorCategory } = require("./errors.cjs");

function candidates() {
  const paths = [];
  if (process.env.CFX_NODE_ADDON_PATH) {
    paths.push(path.resolve(process.env.CFX_NODE_ADDON_PATH));
  }
  const packageRoot = path.resolve(__dirname, "..");
  const prebuilds = path.join(packageRoot, "prebuilds");
  if (fs.existsSync(prebuilds)) {
    const platform = process.platform + "-" + process.arch;
    paths.push(path.join(prebuilds, platform, "cfx_napi.node"));
    return paths;
  }
  const repositoryRoot = path.resolve(packageRoot, "..", "..");
  paths.push(
    path.join(packageRoot, "build", "cfx_napi.node"),
    path.join(packageRoot, "build", "Release", "cfx_napi.node"),
    path.join(repositoryRoot, "build", "js-native", "cfx_napi.node"),
    path.join(repositoryRoot, "build", "js-native", "Release", "cfx_napi.node"),
    path.join(repositoryRoot, "build", "js-native", "Debug", "cfx_napi.node"),
  );
  return paths;
}

function loadAddon() {
  const tried = candidates();
  const found = tried.find((candidate) => fs.existsSync(candidate));
  if (!found) {
    throw new CfxAddonLoadError(
      `CFX native addon unavailable for ${process.platform}-${process.arch}. ` +
        "Expected Linux x64 (glibc), macOS arm64 or Windows x64. " +
        "For a custom build, set CFX_NODE_ADDON_PATH to a compatible addon.",
      { status: Status.IO_FAILURE, category: ErrorCategory.IO_FAILURE },
    );
  }
  try {
    return require(found);
  } catch (error) {
    throw new CfxAddonLoadError(
      `unable to load the CFX native addon at ${found}: ${error.message}`,
      { status: Status.IO_FAILURE, category: ErrorCategory.IO_FAILURE },
    );
  }
}

module.exports = loadAddon();
