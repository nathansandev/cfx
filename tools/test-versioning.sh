#!/usr/bin/env bash

set -euo pipefail

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
COMMIT=deadbeefcafe0123456789012345678901234567
STAGE=$(mktemp -d "${TMPDIR:-/tmp}/cfx-version-check.XXXXXXXX")
WATCH_ROOT_MARKER="$REPO_ROOT/.cfx-version-watch-root-$$"
WATCH_RUST_MARKER="$REPO_ROOT/rust/.cfx-version-watch-rust-$$"
GENERATED_PATHS=(
  "$REPO_ROOT/abi/version_generated.h"
  "$REPO_ROOT/cpp/include/cfx/version_generated.hpp"
  "$REPO_ROOT/rust/src/version_generated.rs"
  "$REPO_ROOT/go/version_generated.go"
)
cleanup() {
  rm -f -- "$WATCH_ROOT_MARKER" "$WATCH_RUST_MARKER"
  local index path
  for index in "${!GENERATED_PATHS[@]}"; do
    path=${GENERATED_PATHS[$index]}
    if [[ -f "$STAGE/generated-$index.present" ]]; then
      cp "$STAGE/generated-$index" "$path"
    else
      rm -f -- "$path"
    fi
  done
  rm -rf -- "$STAGE"
}
for index in "${!GENERATED_PATHS[@]}"; do
  if [[ -f "${GENERATED_PATHS[$index]}" ]]; then
    cp "${GENERATED_PATHS[$index]}" "$STAGE/generated-$index"
    : >"$STAGE/generated-$index.present"
  fi
done
trap cleanup EXIT

git -C "$REPO_ROOT" diff --binary >"$STAGE/tracked.before"
git -C "$REPO_ROOT" diff --cached --binary >"$STAGE/staged.before"

run_case() {
  local name=$1
  local tag=$2
  local dirty=$3
  local expected=$4
  local distance=$5
  local commit_count=$6
  local case_dir="$STAGE/$name"
  mkdir -p "$case_dir"

  local resolved
  resolved=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" \
    CFX_VERSION_COMMIT_COUNT="$commit_count" sh "$SCRIPT_DIR/cfx-version.sh")
  [[ "$resolved" == "$expected" ]] || {
    printf 'version resolver returned %s, want %s for %s\n' "$resolved" "$expected" "$name" >&2
    return 1
  }
  local numeric_version expected_numeric
  numeric_version=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" \
    CFX_VERSION_COMMIT_COUNT="$commit_count" sh "$SCRIPT_DIR/cfx-version.sh" --numeric)
  expected_numeric=0.0.0
  if [[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
    expected_numeric=${tag#v}
  fi
  [[ "$numeric_version" == "$expected_numeric" ]] || {
    printf 'numeric version returned %s, want %s for %s\n' \
      "$numeric_version" "$expected_numeric" "$name" >&2
    return 1
  }
  local resolved_commit
  resolved_commit=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" \
    CFX_VERSION_COMMIT_COUNT="$commit_count" sh "$SCRIPT_DIR/cfx-version.sh" --commit)
  [[ "$resolved_commit" == deadbeefcafe ]] || {
    printf 'commit identifier returned %s, want deadbeefcafe for %s\n' \
      "$resolved_commit" "$name" >&2
    return 1
  }

  local cargo_version
  cargo_version=$(env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" \
    CFX_VERSION_DIRTY="$dirty" CFX_VERSION_DISTANCE="$distance" \
    CFX_VERSION_COMMIT_COUNT="$commit_count" bash "$SCRIPT_DIR/rust-package-metadata.sh")
  [[ "$cargo_version" == "$expected" ]] || {
    printf 'Cargo package version returned %s, want %s for %s\n' \
      "$cargo_version" "$expected" "$name" >&2
    return 1
  }

  env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
    CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
    sh "$SCRIPT_DIR/generate-version.sh" go
  (
    cd "$REPO_ROOT"
    env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
      CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
      CFX_EXPECT_VERSION="$expected" go test -tags cfx_version_generated -count=1 \
      -run '^TestVersionMatchesGeneratedMetadata$' ./go
  )
  (
    cd "$REPO_ROOT/examples/consumers/go"
    env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
      CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
      CFX_EXPECT_VERSION="$expected" go run -tags cfx_version_generated .
  )

  env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
    CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
    CFX_EXPECT_VERSION="$expected" CARGO_TARGET_DIR="$case_dir/rust-target" \
    cargo test --manifest-path "$REPO_ROOT/rust/Cargo.toml" --test version
  env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
    CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
    CFX_EXPECT_VERSION="$expected" CARGO_TARGET_DIR="$case_dir/rust-consumer-target" \
    cargo run --manifest-path "$REPO_ROOT/examples/consumers/rust/Cargo.toml"

  local language target test_name source consumer executable shared
  local linkages=(OFF)
  if [[ "$name" == release ]]; then
    linkages+=(ON)
  fi
  for language in c cpp; do
    if [[ "$language" == c ]]; then
      target=cfx_api_test
      test_name=cfx_api
      source="$REPO_ROOT/c"
      consumer="$REPO_ROOT/examples/consumers/c"
    else
      target=cfx_cpp_tests
      test_name=cfx_cpp_unit
      source="$REPO_ROOT/cpp"
      consumer="$REPO_ROOT/examples/consumers/cpp"
    fi

    for shared in "${linkages[@]}"; do
      local build_dir="$case_dir/$language-$shared-build"
      local install_dir="$case_dir/$language-$shared-install"
      local consumer_dir="$case_dir/$language-$shared-consumer"
      env CFX_VERSION_TAG="$tag" CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY="$dirty" \
        CFX_VERSION_DISTANCE="$distance" CFX_VERSION_COMMIT_COUNT="$commit_count" \
        cmake -S "$source" -B "$build_dir" \
        -DCMAKE_INSTALL_PREFIX="$install_dir" \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DBUILD_SHARED_LIBS="$shared" \
        -DCFX_EXPECT_VERSION="$expected"
      if [[ "$language" == c ]]; then
        cmake -DCFX_VERSION_FILE="$build_dir/CFXCConfigVersion.cmake" \
          -DCFX_EXPECT_VERSION="$expected" -P "$SCRIPT_DIR/assert-cmake-package-version.cmake"
      else
        cmake -DCFX_VERSION_FILE="$build_dir/CFXCppConfigVersion.cmake" \
          -DCFX_EXPECT_VERSION="$expected" -P "$SCRIPT_DIR/assert-cmake-package-version.cmake"
      fi
      cmake --build "$build_dir" --target "$target"
      ctest --test-dir "$build_dir" --output-on-failure -R "^${test_name}$"
      cmake --install "$build_dir"
      cmake -S "$consumer" -B "$consumer_dir" \
        -DCMAKE_PREFIX_PATH="$install_dir" \
        -DCFX_EXPECT_VERSION="$expected"
      cmake --build "$consumer_dir"
      if [[ "$language" == c ]]; then
        executable="$consumer_dir/cfx_c_consumer"
      else
        executable="$consumer_dir/cfx_cpp_consumer"
      fi
      if [[ "$shared" == ON ]]; then
        LD_LIBRARY_PATH="$install_dir/lib:$install_dir/lib64${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" \
          "$executable"
      else
        "$executable"
      fi
    done
  done
}

run_default_rust_version_test() {
  local expected=$1
  (
    cd "$REPO_ROOT"
    env -u CARGO_TARGET_DIR -u CARGO_BUILD_TARGET_DIR \
      -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
      -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT \
      CFX_EXPECT_VERSION="$expected" \
      cargo test --manifest-path rust/Cargo.toml --test version
  )
}

no_git_root="$STAGE/no-git"
mkdir -p "$no_git_root/tools"
cp "$SCRIPT_DIR/cfx-version.sh" "$no_git_root/tools/cfx-version.sh"
no_git_resolve() {
  env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
    -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT \
    sh "$no_git_root/tools/cfx-version.sh" "$@"
}
[[ $(no_git_resolve --full) == v0.0.0-dev ]]
[[ $(no_git_resolve --numeric) == 0.0.0 ]]
[[ $(no_git_resolve --commit) == unknown ]]
[[ $(no_git_resolve --timestamp) == unknown ]]
printf 'v3.4.5\n' >"$no_git_root/VERSION"
[[ $(no_git_resolve --full) == 3.4.5 ]]
printf 'v3.4.5\nextra\n' >"$no_git_root/VERSION"
[[ $(no_git_resolve --full) == v0.0.0-dev ]]

cat >"$STAGE/c-fallback.c" <<'EOF'
#include <string.h>
#include "cfx.h"
int main(void) { return strcmp(cfx_version_string(), "v0.0.0-dev"); }
EOF
cc -I"$REPO_ROOT/abi" "$STAGE/c-fallback.c" -o "$STAGE/c-fallback"
"$STAGE/c-fallback"
cat >"$STAGE/cpp-fallback.cpp" <<'EOF'
#include <string_view>
#include "cfx/version.hpp"
int main() { return cfx::version_string() == std::string_view("v0.0.0-dev") ? 0 : 1; }
EOF
c++ -I"$REPO_ROOT/cpp/include" "$STAGE/cpp-fallback.cpp" -o "$STAGE/cpp-fallback"
"$STAGE/cpp-fallback"

(
  cd "$REPO_ROOT"
  env CFX_EXPECT_VERSION=v0.0.0-dev go test -count=1 -run '^TestVersionMatchesBuildMetadata$' ./go
)

archive_root="$STAGE/source-archive"
mkdir -p "$archive_root/rust"
cp "$REPO_ROOT/rust/Cargo.toml" "$REPO_ROOT/rust/build.rs" "$archive_root/rust/"
cp -R "$REPO_ROOT/rust/src" "$archive_root/rust/src"
cp "$REPO_ROOT/rust/tests/version.rs" "$archive_root/rust/tests-version.rs"
mkdir -p "$archive_root/rust/tests"
mv "$archive_root/rust/tests-version.rs" "$archive_root/rust/tests/version.rs"
CFX_EXPECT_VERSION=v0.0.0-dev CARGO_TARGET_DIR="$STAGE/archive-rust-target" \
  cargo test --manifest-path "$archive_root/rust/Cargo.toml" --test version

run_case release v0.2.0 0 0.2.0 0 42
run_case after-release v0.2.0 0 0.2.0-dev.7+gdeadbeefcafe 7 42
run_case untagged "" 0 0.0.0-dev.73+gdeadbeefcafe 0 73
run_case invalid-tag v0.2.0-rc1 0 0.0.0-dev.71+gdeadbeefcafe 0 71
run_case dirty v0.2.0 1 0.2.0-dev.0+gdeadbeefcafe.dirty 0 42

actual_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
printf 'untracked version marker\n' >"$WATCH_ROOT_MARKER"
untracked_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
[[ "$actual_version" == "$untracked_version" ]] || {
  printf 'an untracked file changed the resolved version\n' >&2
  exit 1
}
rm -f -- "$WATCH_ROOT_MARKER"

incremental_rust_target="$STAGE/incremental-rust-target"
env CFX_VERSION_TAG=v0.2.0 CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY=0 \
  CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=42 CFX_EXPECT_VERSION=0.2.0 \
  CARGO_TARGET_DIR="$incremental_rust_target" \
  cargo test --manifest-path "$REPO_ROOT/rust/Cargo.toml" --test version
env CFX_VERSION_TAG=v0.2.0 CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY=1 \
  CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=42 \
  CFX_EXPECT_VERSION=0.2.0-dev.0+gdeadbeefcafe.dirty CARGO_TARGET_DIR="$incremental_rust_target" \
  cargo test --manifest-path "$REPO_ROOT/rust/Cargo.toml" --test version

watch_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
run_default_rust_version_test "$watch_version"

printf 'root watch\n' >"$WATCH_ROOT_MARKER"
watch_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
run_default_rust_version_test "$watch_version"
rm -f -- "$WATCH_ROOT_MARKER"
watch_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
run_default_rust_version_test "$watch_version"

printf 'Rust watch\n' >"$WATCH_RUST_MARKER"
watch_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
run_default_rust_version_test "$watch_version"
rm -f -- "$WATCH_RUST_MARKER"
watch_version=$(env -u CFX_VERSION_TAG -u CFX_VERSION_COMMIT -u CFX_VERSION_DIRTY \
  -u CFX_VERSION_DISTANCE -u CFX_VERSION_COMMIT_COUNT sh "$SCRIPT_DIR/cfx-version.sh")
run_default_rust_version_test "$watch_version"

incremental_cmake_build="$STAGE/cpp-incremental-build"
env CFX_VERSION_TAG=v0.2.0 CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY=0 \
  CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=42 \
  cmake -S "$REPO_ROOT/cpp" -B "$incremental_cmake_build" \
  -DCFX_EXPECT_VERSION=0.2.0
cmake -DCFX_VERSION_FILE="$incremental_cmake_build/CFXCppConfigVersion.cmake" \
  -DCFX_EXPECT_VERSION=0.2.0 -P "$SCRIPT_DIR/assert-cmake-package-version.cmake"
cmake --build "$incremental_cmake_build" --target cfx_cpp_tests
ctest --test-dir "$incremental_cmake_build" --output-on-failure -R '^cfx_cpp_unit$'

env CFX_VERSION_TAG=v0.2.0 CFX_VERSION_COMMIT="$COMMIT" CFX_VERSION_DIRTY=1 \
  CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=42 \
  cmake -S "$REPO_ROOT/cpp" -B "$incremental_cmake_build" \
  -DCFX_EXPECT_VERSION=0.2.0-dev.0+gdeadbeefcafe.dirty
cmake -DCFX_VERSION_FILE="$incremental_cmake_build/CFXCppConfigVersion.cmake" \
  -DCFX_EXPECT_VERSION=0.2.0-dev.0+gdeadbeefcafe.dirty \
  -P "$SCRIPT_DIR/assert-cmake-package-version.cmake"
cmake --build "$incremental_cmake_build" --target cfx_cpp_tests
ctest --test-dir "$incremental_cmake_build" --output-on-failure -R '^cfx_cpp_unit$'

changed_tag=$(env CFX_VERSION_TAG=v0.3.0 CFX_VERSION_COMMIT="$COMMIT" \
  CFX_VERSION_DIRTY=0 CFX_VERSION_DISTANCE=0 CFX_VERSION_COMMIT_COUNT=42 \
  sh "$SCRIPT_DIR/cfx-version.sh")
[[ "$changed_tag" == 0.3.0 ]] || {
  printf 'changing the tag fixture returned %s, want 0.3.0\n' "$changed_tag" >&2
  exit 1
}

git -C "$REPO_ROOT" diff --binary >"$STAGE/tracked.after"
git -C "$REPO_ROOT" diff --cached --binary >"$STAGE/staged.after"
if ! cmp -s "$STAGE/tracked.before" "$STAGE/tracked.after"; then
  printf 'version checks changed tracked working-tree paths\n' >&2
  exit 1
fi
if ! cmp -s "$STAGE/staged.before" "$STAGE/staged.after"; then
  printf 'version checks changed staged paths\n' >&2
  exit 1
fi

printf 'CFX release and development version checks passed\n'
