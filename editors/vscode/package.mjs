import { chmodSync, cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const editor = dirname(fileURLToPath(import.meta.url));
const root = resolve(editor, "../..");
const args = process.argv.slice(2);
const option = (name, fallback) => {
  const index = args.indexOf(name);
  return index < 0 ? fallback : args[index + 1];
};
const target = option("--target", `${process.platform}-${process.arch}`);
const targets = {
  "linux-x64": { goos: "linux", goarch: "amd64", executable: "cfxq" },
  "linux-arm64": { goos: "linux", goarch: "arm64", executable: "cfxq" },
  "darwin-x64": { goos: "darwin", goarch: "amd64", executable: "cfxq" },
  "darwin-arm64": { goos: "darwin", goarch: "arm64", executable: "cfxq" },
  "win32-x64": { goos: "windows", goarch: "amd64", executable: "cfxq.exe" },
};
const platform = targets[target];
if (!platform) throw new Error(`Unsupported VS Code target: ${target}`);

const versionEnv = { ...process.env };
if (versionEnv.CFX_VERSION_TAG) {
  versionEnv.CFX_VERSION_COMMIT ||= execFileSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_DIRTY ||= "0";
  versionEnv.CFX_VERSION_DISTANCE ||= execFileSync("git", ["rev-list", "--count", `${versionEnv.CFX_VERSION_TAG}..HEAD`], { cwd: root, encoding: "utf8" }).trim();
  versionEnv.CFX_VERSION_COMMIT_COUNT ||= execFileSync("git", ["rev-list", "--count", "HEAD"], { cwd: root, encoding: "utf8" }).trim();
}
const version = execFileSync("sh", ["tools/cfx-version.sh", "--full"], { cwd: root, encoding: "utf8", env: versionEnv }).trim();
const output = resolve(option("--out", resolve(root, "build/packages/vscode", target, `cfx-${version}-${target}.vsix`)));
mkdirSync(dirname(output), { recursive: true });
const staging = resolve(root, "build/staging/vscode");
mkdirSync(staging, { recursive: true });
const stage = mkdtempSync(resolve(staging, target + "-"));
try {
  for (const entry of [".vscodeignore", "README.md", "CHANGELOG.md", "LICENSE", "extension.js", "editing.js",
    "language-configuration.json", "snippets", "syntaxes"]) {
    cpSync(resolve(editor, entry), resolve(stage, entry), { recursive: true });
  }
  mkdirSync(resolve(stage, "icons"), { recursive: true });
  cpSync(resolve(root, "icons/cfx-dark-background.png"), resolve(stage, "icons/cfx-dark-background.png"));
  cpSync(resolve(root, "icons/256px/cfx-file.png"), resolve(stage, "icons/cfx-file.png"));
  const manifest = JSON.parse(readFileSync(resolve(editor, "package.json"), "utf8"));
  manifest.version = version;
  manifest.icon = "./icons/cfx-dark-background.png";
  const cfxLanguage = manifest.contributes.languages.find(({ id }) => id === "cfx");
  cfxLanguage.icon = {
    light: "./icons/cfx-file.png",
    dark: "./icons/cfx-file.png",
  };
  delete manifest.scripts;
  delete manifest.devDependencies;
  writeFileSync(resolve(stage, "package.json"), JSON.stringify(manifest, null, 2) + "\n");
  const binary = resolve(stage, "bin", platform.executable);
  mkdirSync(dirname(binary));
  execFileSync("sh", ["tools/generate-version.sh", "go"], { cwd: root, stdio: "inherit", env: versionEnv });
  execFileSync("go", ["build", "-trimpath", "-tags", "cfx_version_generated",
    "-ldflags=-s -w", "-o", binary, "./cfxq"], {
    cwd: root, stdio: "inherit",
    env: { ...versionEnv, CGO_ENABLED: "0", GOOS: platform.goos, GOARCH: platform.goarch },
  });
  chmodSync(binary, 0o755);
  const vsce = resolve(editor, "node_modules/@vscode/vsce/vsce");
  execFileSync(process.execPath, [vsce, "package", "--no-dependencies", "--target", target, "--out", output], {
    cwd: stage, stdio: "inherit", env: versionEnv,
  });
} finally {
  rmSync(stage, { recursive: true, force: true });
}
