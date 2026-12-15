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

if [ "$platform" = linux ]; then
  if command -v update-mime-database >/dev/null 2>&1; then
    update-mime-database "$prefix/share/mime"
  fi
  if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -f -t "$prefix/share/icons/hicolor" >/dev/null 2>&1 || true
  fi
  data_home=${XDG_DATA_HOME:-"$HOME/.local/share"}
  data_dirs=${XDG_DATA_DIRS:-/usr/local/share:/usr/share}
  case ":$data_home:$data_dirs:" in
    *":$prefix/share:"*) ;;
    *) printf 'Add this directory to XDG_DATA_DIRS to show CFX file icons: %s/share\n' "$prefix" ;;
  esac
else
  app="$prefix/Applications/CFX File Type.app"
  lsregister=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
  if [ -x "$lsregister" ] && [ -d "$app" ]; then
    "$lsregister" -f "$app"
  fi
fi

printf 'Installed CFX into %s\n' "$prefix"
case ":$PATH:" in
  *":$prefix/bin:"*) ;;
  *)
    printf 'Add this directory to your PATH: %s/bin\n' "$prefix"
    ;;
esac
