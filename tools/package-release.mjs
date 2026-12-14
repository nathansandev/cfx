// Assemble a publishable copy without changing the development manifests.
import { cpSync, mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { resolve } from "node:path";

const version = process.env.CFX_VERSION_TAG.slice(1);
const output = resolve("build/distributions");
const stage = resolve("build/npm");
mkdirSync(output, { recursive: true });
mkdirSync(stage, { recursive: true });
const js = "bindings/javascript";
const manifest = JSON.parse(readFileSync(js + "/package.json"));
for (const platform of ["linux-x64", "darwin-arm64", "win32-x64"]) {
  if (!existsSync(js + "/prebuilds/" + platform + "/cfx_napi.node")) {
    throw new Error("Missing native module for " + platform);
  }
}
for (const dir of manifest.files) cpSync(js + "/" + dir, stage + "/" + dir, { recursive: true });
for (const key of ["private", "scripts", "devDependencies"]) delete manifest[key];
manifest.version = version;
writeFileSync(stage + "/package.json", JSON.stringify(manifest, null, 2));
cpSync("LICENSE", stage + "/LICENSE");
cpSync("docs/using-in-javascript.md", stage + "/README.md");
execFileSync("npm", ["pack", "--ignore-scripts", "--pack-destination", output],
             { cwd: stage, stdio: "inherit" });

const editor = resolve("editors/vscode");
const extension = JSON.parse(readFileSync(editor + "/package.json"));
extension.version = version;
writeFileSync(editor + "/package.json", JSON.stringify(extension, null, 2));
execFileSync("npm", ["run", "package", "--", "--out", output + "/cfx-" + version + ".vsix"],
             { cwd: editor, stdio: "inherit" });
