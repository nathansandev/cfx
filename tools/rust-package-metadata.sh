#!/usr/bin/env bash

set -euo pipefail

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)

if [[ $# -ne 0 ]]; then
  printf 'usage: bash tools/rust-package-metadata.sh\n' >&2
  exit 2
fi

version=$(sh "$SCRIPT_DIR/cfx-version.sh" --full)
stage=$(mktemp -d "${TMPDIR:-/tmp}/cfx-rust-metadata.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT

mkdir -p "$stage/rust"
cp "$REPO_ROOT/rust/Cargo.toml" "$REPO_ROOT/rust/build.rs" "$stage/rust/"
cp -R "$REPO_ROOT/rust/src" "$stage/rust/src"
python3 - "$stage/rust/Cargo.toml" "$version" <<'PY'
from pathlib import Path
import re
import sys

manifest = Path(sys.argv[1])
version = sys.argv[2]
text = manifest.read_text(encoding="utf-8")
updated, count = re.subn(
    r'(?m)^(version\s*=\s*)"[^"]+"$',
    lambda match: f'{match.group(1)}"{version}"',
    text,
    count=1,
)
if count != 1:
    raise SystemExit("rust-package-metadata: expected one package version field")
manifest.write_text(updated, encoding="utf-8")
Path(manifest.parent, "cfx-release-version.txt").write_text(version + "\n", encoding="utf-8")
PY

cargo metadata --no-deps --format-version 1 --manifest-path "$stage/rust/Cargo.toml" \
  | python3 -c 'import json,sys; data=json.load(sys.stdin); packages=[p for p in data["packages"] if p["name"] == "cfx"]; assert len(packages) == 1, "expected one cfx package"; print(packages[0]["version"])'
