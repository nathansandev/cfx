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
const packageRoot = resolve(process.env.CFX_PACKAGE_ROOT || "build/packages");
const output = resolve(packageRoot, "npm");
const stage = resolve(process.env.CFX_PACKAGE_STAGE || "build/staging/npm");
mkdirSync(output, { recursive: true });
rmSync(stage, { recursive: true, force: true });
mkdirSync(stage, { recursive: true });
const js = "bindings/javascript";
const manifest = JSON.parse(readFileSync(js + "/package.json"));
const platforms = {
  "linux-x64": { os: "linux", cpu: "x64" },
  "linux-arm64": { os: "linux", cpu: "arm64" },
  "darwin-x64": { os: "darwin", cpu: "x64" },
  "darwin-arm64": { os: "darwin", cpu: "arm64" },
  "win32-x64": { os: "win32", cpu: "x64" },
};
const targets = (process.env.CFX_PACKAGE_TARGETS || Object.keys(platforms).join(","))
  .split(",").map((target) => target.trim()).filter(Boolean);
if (!targets.length || new Set(targets).size !== targets.length || targets.some((target) => !platforms[target])) {
  throw new Error("CFX_PACKAGE_TARGETS must contain unique supported targets: " + Object.keys(platforms).join(", "));
}
const prebuildRoot = resolve(process.env.CFX_NATIVE_PREBUILDS || js + "/prebuilds");
for (const platform of targets) {
  const addon = resolve(prebuildRoot, platform, "cfx_napi.node");
  if (!existsSync(addon)) {
    throw new Error(`Missing native module for ${platform}: ${addon}`);
  }
}
for (const dir of ["src", "types"]) cpSync(js + "/" + dir, stage + "/" + dir, { recursive: true });
for (const platform of targets) {
  const relative = "/prebuilds/" + platform + "/cfx_napi.node";
  mkdirSync(resolve(stage, "prebuilds", platform), { recursive: true });
  cpSync(resolve(prebuildRoot, platform, "cfx_napi.node"), stage + relative);
}
for (const key of ["private", "scripts", "devDependencies"]) delete manifest[key];
manifest.version = version;
// npm evaluates these lists independently. The loader selects the exact pair.
manifest.os = [...new Set(targets.map((target) => platforms[target].os))];
manifest.cpu = [...new Set(targets.map((target) => platforms[target].cpu))];
writeFileSync(stage + "/package.json", JSON.stringify(manifest, null, 2));
cpSync("LICENSE", stage + "/LICENSE");
cpSync(js + "/README.md", stage + "/README.md");
execFileSync("npm", ["pack", "--ignore-scripts", "--pack-destination", output],
             { cwd: stage, stdio: "inherit" });
