# Convenience entry points for the repository's existing build and test tools.
# CMake, Go, Cargo, npm, and Python remain the underlying build systems.

BUILD_DIR ?= build
CMAKE_CONFIG ?= Release
PYTHON ?= python3
NPM ?= npm
CFX_CI_VERSION ?= 0.2.0

.DEFAULT_GOAL := help
.PHONY: help build build-all \
	build-c build-cpp build-go build-rust build-cfxq build-javascript build-python \
	test test-all test-c test-cpp test-go test-rust test-cfxq test-python test-javascript \
	c cpp go rust cfxq javascript python cross-test version-test ci \
	npm npm-install npm-build npm-test npm-package \
	vscode vscode-install vscode-package vscode-package-all vscode-dev \
	python-wheel release release-package clean

help: ## List available targets
	@awk 'BEGIN { FS = ":.*##"; print "CFX build targets:" } /^[a-zA-Z0-9_%-]+:.*##/ { printf "  %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: build-c build-cpp build-go build-rust build-cfxq ## Build C, C++, Go, Rust, and cfxq

build-all: build build-javascript build-python vscode-package ## Build every local library, binding, and VS Code package

build-c: ## Configure and build the C library
	cmake -S c -B $(BUILD_DIR)/c -DCMAKE_BUILD_TYPE=$(CMAKE_CONFIG) -DBUILD_TESTING=ON
	cmake --build $(BUILD_DIR)/c --config $(CMAKE_CONFIG)

build-cpp: ## Configure and build the C++ library
	cmake -S cpp -B $(BUILD_DIR)/cpp -DCMAKE_BUILD_TYPE=$(CMAKE_CONFIG) -DCFX_BUILD_TESTS=ON
	cmake --build $(BUILD_DIR)/cpp --config $(CMAKE_CONFIG)

build-go: ## Build the Go libraries and command-line tool
	go build ./...

build-rust: ## Build the Rust crate
	cargo build --manifest-path rust/Cargo.toml

build-cfxq: ## Build cfxq into build/bin
	mkdir -p $(BUILD_DIR)/bin
	go build -o $(BUILD_DIR)/bin/cfxq ./cfxq

build-javascript: npm-install ## Build the JavaScript native addon
	$(NPM) --prefix bindings/javascript run build:native

build-python: python-wheel ## Build the Python wheel with its native C library

test: test-all ## Run all language suites and cfxq tests

test-all: test-c test-cpp test-go test-rust test-cfxq cross-test ## Run all native and cross-language tests

cross-test: ## Run the shared C, C++, Go, Rust, Python, and JavaScript fixture suite
	./tools/test-cross-language.sh

test-c: build-c ## Build and run C tests
	ctest --test-dir $(BUILD_DIR)/c -C $(CMAKE_CONFIG) --output-on-failure

test-cpp: build-cpp ## Build and run C++ tests
	ctest --test-dir $(BUILD_DIR)/cpp -C $(CMAKE_CONFIG) --output-on-failure

test-go: ## Run Go tests
	go test -count=1 ./...

test-rust: ## Run Rust tests
	cargo test --manifest-path rust/Cargo.toml -- --nocapture

test-cfxq: ## Run cfxq command-line tests
	go test -count=1 ./cfxq/...

test-python: ## Run the shared Python fixture suite
	./tools/test-cross-language.sh --target python

test-javascript: npm-install ## Run JavaScript API, spec, and TypeScript checks
	$(NPM) --prefix bindings/javascript test
	$(NPM) --prefix bindings/javascript run test:spec
	$(NPM) --prefix bindings/javascript run typecheck

c: build-c ## Alias for the C library build

cpp: build-cpp ## Alias for the C++ library build

go: build-go ## Alias for the Go build

rust: build-rust ## Alias for the Rust build

cfxq: build-cfxq ## Alias for the cfxq build

javascript: build-javascript ## Alias for the JavaScript native addon build

python: python-wheel ## Alias for the Python wheel build

version-test: ## Check version resolution and generated metadata behavior
	./tools/test-versioning.sh

ci: ## Run the Linux release CI simulation (CFX_CI_VERSION defaults to 0.2.0)
	CFX_CI_VERSION="$(CFX_CI_VERSION)" bash tools/ci-linux.sh

npm: build-javascript ## Build the JavaScript package's native addon

npm-install: ## Install locked JavaScript package development dependencies
	$(NPM) --prefix bindings/javascript ci --ignore-scripts

npm-build: build-javascript ## Alias for the JavaScript native addon build

npm-test: test-javascript ## Run JavaScript tests and type checks

npm-package: ## Assemble the npm release package from prepared native modules
	node tools/package-release.mjs

vscode: vscode-package ## Build a local VSIX for the current host

vscode-install: ## Install locked VS Code extension packaging dependencies
	$(NPM) --prefix editors/vscode ci --ignore-scripts

vscode-package: vscode-install ## Package the VS Code extension for this host
	$(NPM) --prefix editors/vscode run package

vscode-package-all: vscode-install ## Package VSIX files for Linux, macOS, and Windows targets
	$(NPM) --prefix editors/vscode run package -- --target linux-x64
	$(NPM) --prefix editors/vscode run package -- --target linux-arm64
	$(NPM) --prefix editors/vscode run package -- --target darwin-x64
	$(NPM) --prefix editors/vscode run package -- --target darwin-arm64
	$(NPM) --prefix editors/vscode run package -- --target win32-x64

vscode-dev: ## Open the extension in a VS Code Extension Development Host
	code --extensionDevelopmentPath="$(CURDIR)/editors/vscode"

python-wheel: ## Build a Python wheel into build/python/wheels
	mkdir -p $(BUILD_DIR)/python/wheels
	$(PYTHON) -m pip wheel --no-deps ./bindings/python --wheel-dir $(BUILD_DIR)/python/wheels

release: release-package ## Assemble distribution packages from prepared native modules

release-package: ## Assemble the npm package from prepared native modules
	node tools/package-release.mjs

clean: ## Remove generated build outputs
	rm -rf $(BUILD_DIR) bindings/javascript/build bindings/python/build
