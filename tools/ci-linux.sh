#!/usr/bin/env bash

# Run the Linux slice of the cross-language and release workflows locally.
set -euo pipefail

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$ROOT"

if [[ $(uname -s) != Linux ]]; then
	echo "make ci requires Linux; use GitHub Actions for macOS and Windows builds." >&2
	exit 2
fi

VERSION=${CFX_CI_VERSION:-0.2.0}
if [[ ! $VERSION =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
	echo "CFX_CI_VERSION must be a numeric version such as 0.2.0" >&2
	exit 2
fi

required=(cmake cargo go git make node npm python3 tar)
for command in "${required[@]}"; do
	if ! command -v "$command" >/dev/null 2>&1; then
		echo "make ci requires '$command' on PATH" >&2
		exit 2
	fi
done
CI_DIR="$ROOT/build/ci"
rm -rf "$CI_DIR"
mkdir -p "$CI_DIR"

export CFX_VERSION_TAG="v$VERSION"
export CFX_VERSION_COMMIT=$(git rev-parse HEAD)
export CFX_VERSION_DIRTY=0
export CFX_VERSION_DISTANCE=0
export CFX_VERSION_COMMIT_COUNT=$(git rev-list --count HEAD)

step() {
	printf '\n==> %s\n' "$1"
}

step "Install locked JavaScript and VSIX packaging dependencies"
npm --prefix bindings/javascript ci --ignore-scripts
npm --prefix editors/vscode ci --ignore-scripts

step "Run the Linux cross-language test workflow"
./tools/test-cross-language.sh \
	--work-dir "$CI_DIR/cross-language-tests" \
	--report "$CI_DIR/cross-language-tests/report.json"
go test -count=1 ./cfxq/...

step "Build the Linux SDK and cfxq release archive"
cmake -S c -B "$CI_DIR/c" \
	-DCMAKE_INSTALL_PREFIX="$CI_DIR/sdk" \
	-DBUILD_TESTING=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_BUILD_TYPE=Release
cmake --build "$CI_DIR/c" --config Release
cmake --install "$CI_DIR/c" --config Release
cmake -S cpp -B "$CI_DIR/cpp" \
	-DCMAKE_INSTALL_PREFIX="$CI_DIR/sdk" \
	-DCFX_BUILD_TESTS=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_BUILD_TYPE=Release
cmake --build "$CI_DIR/cpp" --config Release
cmake --install "$CI_DIR/cpp" --config Release
sh tools/generate-version.sh go
mkdir -p "$CI_DIR/sdk/bin" "$CI_DIR/sdk/share/cfx" "$CI_DIR/packages/sdk"
CGO_ENABLED=0 go build -tags cfx_version_generated -ldflags="-s -w" -o "$CI_DIR/sdk/bin/cfxq" ./cfxq
cp LICENSE "$CI_DIR/sdk/share/cfx/LICENSE"
sh tools/prepare-file-type-assets.sh Linux "$CI_DIR/sdk"
tar -czf "$CI_DIR/packages/sdk/cfx-linux-x86_64.tar.gz" -C "$CI_DIR/sdk" .

step "Build the Linux Python wheel and Node native module"
mkdir -p "$CI_DIR/python/wheels" "$CI_DIR/native/linux-x64"
python3 -m pip wheel --no-deps ./bindings/python --wheel-dir "$CI_DIR/python/wheels"
if [[ -z ${CFX_NODE_INCLUDE_DIR:-} ]]; then
	for candidate in \
		"$(dirname "$(readlink -f "$(command -v node)")")/../include/node" \
		/usr/include/node /usr/local/include/node; do
		if [[ -f $candidate/node_api.h ]]; then
			export CFX_NODE_INCLUDE_DIR=$candidate
			break
		fi
	done
fi
node bindings/javascript/scripts/build-native.mjs --build-dir "$CI_DIR/node"
addon=$(find "$CI_DIR/node" -type f -name cfx_napi.node -print -quit)
if [[ -z $addon ]]; then
	echo "Node native build did not produce cfx_napi.node" >&2
	exit 1
fi
cp "$addon" "$CI_DIR/native/linux-x64/cfx_napi.node"

step "Build and verify the Linux VS Code package"
vsix="$CI_DIR/packages/vscode/linux-x64/cfx-$VERSION-linux-x64.vsix"
npm --prefix editors/vscode run package -- --target linux-x64 --out "$vsix"
python3 tools/verify-vsix.py "$CI_DIR/packages" "$VERSION" "$CI_DIR/unpacked-vsix"

step "Build the Linux npm package"
CFX_PACKAGE_TARGETS=linux-x64 \
CFX_NATIVE_PREBUILDS="$CI_DIR/native" \
CFX_PACKAGE_ROOT="$CI_DIR/packages" \
CFX_PACKAGE_STAGE="$CI_DIR/staging/npm" \
	node tools/package-release.mjs

step "Install and exercise the wheel and npm tarball outside the checkout"
consumer="$CI_DIR/consumer"
python_site="$CI_DIR/python-site"
mkdir -p "$consumer" "$python_site"
cp bindings/python/examples/basic.py "$consumer/basic.py"
cp bindings/javascript/examples/basic.mjs "$consumer/basic.mjs"
cp bindings/javascript/examples/basic.cjs "$consumer/basic.cjs"
cp bindings/javascript/examples/basic.ts "$consumer/basic.mts"
cp bindings/javascript/examples/basic.ts "$consumer/basic.cts"
wheel=$(find "$CI_DIR/python/wheels" -maxdepth 1 -name '*.whl' -print -quit)
python3 -m pip install --no-deps --target "$python_site" "$wheel"
PYTHONPATH="$python_site" python3 "$consumer/basic.py"
(
	cd "$consumer"
	npm install --ignore-scripts --no-audit --no-fund \
		"$CI_DIR/packages/npm/nathansan-cfx-$VERSION.tgz"
	node basic.mjs
	node basic.cjs
	compiler="$ROOT/bindings/javascript/node_modules/typescript/bin/tsc"
	for example in basic.mts basic.cts; do
		node "$compiler" --strict --noEmit --module NodeNext --target ES2022 "$example"
	done
)

printf '\nLinux CI simulation passed for CFX %s. Outputs are under %s\n' "$VERSION" "$CI_DIR"
printf 'This run does not build or verify macOS and Windows artifacts, or publish to registries.\n'
