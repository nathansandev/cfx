// Assemble a publishable copy without changing the development manifests.
import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync, existsSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { resolve } from "node:path";

const versionEnv = { ...process.env };
if (versionEnv.CFX_VERSION_TAG) {
  versionEnv.CFX_VERSION_COMMIT ||= execFileSync("git", ["rev-parse", "HEAD"], { encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_DIRTY ||= "0";
  versionEnv.CFX_VERSION_DISTANCE ||= execFileSync("git", [
    "rev-list", "--count", `${versionEnv.CFX_VERSION_TAG}..HEAD`,
  ], { encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_COMMIT_COUNT ||= execFileSync("git", ["rev-list", "--count", "HEAD"], {
    encoding: "utf8",
  }).trim();
}
const version = execFileSync("sh", ["tools/cfx-version.sh", "--full"], {
  encoding: "utf8",
  env: versionEnv,
}).trim();
const output = resolve("build/packages/npm");
const stage = resolve("build/staging/npm");
mkdirSync(output, { recursive: true });
rmSync(stage, { recursive: true, force: true });
mkdirSync(stage, { recursive: true });
const js = "bindings/javascript";
const manifest = JSON.parse(readFileSync(js + "/package.json"));
const targets = ["linux-x64", "darwin-arm64", "win32-x64"];
for (const platform of targets) {
  if (!existsSync(js + "/prebuilds/" + platform + "/cfx_napi.node")) {
    throw new Error("Missing native module for " + platform);
  }
}
for (const dir of ["src", "types"]) cpSync(js + "/" + dir, stage + "/" + dir, { recursive: true });
for (const platform of targets) {
  const addon = "/prebuilds/" + platform + "/cfx_napi.node";
  cpSync(js + addon, stage + addon);
}
for (const key of ["private", "scripts", "devDependencies"]) delete manifest[key];
manifest.version = version;
// npm evaluates these lists independently. The loader selects the exact pair.
manifest.os = ["linux", "darwin", "win32"];
manifest.cpu = ["x64", "arm64"];
writeFileSync(stage + "/package.json", JSON.stringify(manifest, null, 2));
cpSync("LICENSE", stage + "/LICENSE");
cpSync(js + "/README.md", stage + "/README.md");
execFileSync("npm", ["pack", "--ignore-scripts", "--pack-destination", output],
             { cwd: stage, stdio: "inherit" });
