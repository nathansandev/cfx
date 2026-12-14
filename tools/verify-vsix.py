"""Check and unpack the release VSIX for the current runner."""
import json
from pathlib import Path
import platform
import subprocess
import sys
from xml.etree import ElementTree
from zipfile import ZipFile

dist, version, output = sys.argv[1:]
arch = {"x86_64": "x64", "amd64": "x64", "arm64": "arm64", "aarch64": "arm64"}[platform.machine().lower()]
target = f"{sys.platform}-{arch}"
vsix = Path(dist) / "vscode" / target / f"cfx-{version}-{target}.vsix"
binary = "bin/cfxq.exe" if sys.platform == "win32" else "bin/cfxq"
root = Path(output).resolve() / "extension"

with ZipFile(vsix) as package:
    identity = ElementTree.fromstring(package.read("extension.vsixmanifest")).find(".//{*}Identity")
    if identity.get("TargetPlatform") != target or identity.get("Version") != version:
        raise ValueError("Unexpected VSIX platform or version")
    manifest = json.loads(package.read("extension/package.json"))
    if (manifest["publisher"], manifest["name"], manifest["version"]) != ("nathansan", "cfx", version):
        raise ValueError("Unexpected extension identity")
    if sys.platform != "win32" and not (package.getinfo("extension/" + binary).external_attr >> 16) & 0o100:
        raise ValueError("Bundled cfxq is missing execute permission")
    package.extractall(output)

language = manifest["contributes"]["languages"][0]
for path in [manifest["main"], "editing.js", manifest["icon"], *language["icon"].values(),
             language["configuration"], manifest["contributes"]["grammars"][0]["path"],
             manifest["contributes"]["snippets"][0]["path"]]:
    if not (root / path).is_file():
        raise ValueError(f"Missing VSIX resource {path}")

cli = root / binary
if sys.platform != "win32":
    cli.chmod(0o755)
for source, expected in [("port = 8080", 0), ("port = 1\nport = 2", 1)]:
    result = subprocess.run([str(cli), "--mode", "cfx", "empty", "-"], input=source,
                            text=True, capture_output=True, timeout=15)
    if result.returncode != expected or (expected and not result.stderr.startswith("cfxq: 2:1: ")):
        raise RuntimeError(f"Unexpected validator result {result.returncode}: {result.stderr}")
print(f"Verified {vsix.name} and bundled validator")
