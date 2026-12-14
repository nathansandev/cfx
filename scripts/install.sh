#!/bin/sh

set -eu

case $(uname -s) in
  Linux) platform=linux ;;
  Darwin) platform=macos ;;
  *)
    printf 'Unsupported operating system: %s\n' "$(uname -s)" >&2
    exit 1
    ;;
esac

case $(uname -m) in
  x86_64|amd64) arch=x86_64 ;;
  aarch64|arm64) arch=arm64 ;;
  *)
    printf 'Unsupported architecture: %s\n' "$(uname -m)" >&2
    exit 1
    ;;
esac

case "$platform/$arch" in
  linux/x86_64|linux/arm64|macos/x86_64|macos/arm64) ;;
  *)
    printf 'No CFX release bundle for %s/%s\n' "$platform" "$arch" >&2
    exit 1
    ;;
esac

prefix=${CFX_INSTALL_PREFIX:-"$HOME/.local"}
asset="cfx-${platform}-${arch}.tar.gz"
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT HUP INT TERM

curl -fsSL "https://github.com/nathansandev/cfx/releases/latest/download/$asset" -o "$temporary/$asset"
mkdir "$temporary/package"
tar -xzf "$temporary/$asset" -C "$temporary/package"
mkdir -p "$prefix"
cp -R "$temporary/package/." "$prefix/"

printf 'Installed CFX into %s\n' "$prefix"
case ":$PATH:" in
  *":$prefix/bin:"*) ;;
  *)
    printf 'Add this directory to your PATH: %s/bin\n' "$prefix"
    ;;
esac
