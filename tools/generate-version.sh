#!/bin/sh

set -eu

SCRIPT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd "$SCRIPT_DIR/.." && pwd)
VERSION=$(sh "$SCRIPT_DIR/cfx-version.sh" --full)

if [ "$#" -eq 0 ]; then
  set -- c cpp rust go python
fi

write_if_different() {
  path=$1
  content=$2
  mkdir -p "$(dirname "$path")"
  temporary="$path.tmp.$$"
  trap 'rm -f "$temporary"' EXIT HUP INT TERM
  printf '%s\n' "$content" >"$temporary"
  if [ -f "$path" ] && cmp -s "$temporary" "$path"; then
    rm -f "$temporary"
  else
    mv -f "$temporary" "$path"
  fi
  trap - EXIT HUP INT TERM
}

for language in "$@"; do
  case "$language" in
    c)
      write_if_different "$REPO_ROOT/abi/cfx_version_generated.h" "#ifndef CFX_VERSION_GENERATED_H_INCLUDED
#define CFX_VERSION_GENERATED_H_INCLUDED
#define CFX_VERSION_STRING \"$VERSION\"
#endif"
      ;;
    cpp)
      write_if_different "$REPO_ROOT/cpp/include/cfx/version_generated.hpp" "#pragma once
#define CFX_VERSION_STRING \"$VERSION\""
      ;;
    rust)
      write_if_different "$REPO_ROOT/rust/src/version_generated.rs" "pub const VERSION: &str = \"$VERSION\";"
      ;;
    go)
      write_if_different "$REPO_ROOT/go/version_generated.go" "//go:build cfx_version_generated

package cfx

func Version() string { return \"$VERSION\" }"
      ;;
    python)
      write_if_different "$REPO_ROOT/bindings/python/src/cfx/_version_generated.py" "VERSION = \"$VERSION\""
      ;;
    *)
      printf 'generate-version: unknown language: %s\n' "$language" >&2
      exit 2
      ;;
  esac
done
