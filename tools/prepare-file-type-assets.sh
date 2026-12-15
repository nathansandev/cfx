#!/bin/sh

set -eu

platform=${1:?Usage: prepare-file-type-assets.sh PLATFORM STAGING_PREFIX}
prefix=${2:?Usage: prepare-file-type-assets.sh PLATFORM STAGING_PREFIX}
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

case "$platform" in
  Linux)
    mkdir -p "$prefix/share/mime/packages"
    cp "$root/packaging/linux/cfx-mime.xml" "$prefix/share/mime/packages/cfx.xml"
    for size in 16 32 64 128 256 512; do
      dest="$prefix/share/icons/hicolor/${size}x$size/mimetypes"
      mkdir -p "$dest"
      cp "$root/icons/${size}px/cfx-file.png" "$dest/application-x-cfx.png"
    done
    ;;
  Windows)
    mkdir -p "$prefix/share/cfx/icons"
    cp "$root/icons/cfx-file.ico" "$prefix/share/cfx/icons/cfx-file.ico"
    ;;
  macOS)
    app="$prefix/Applications/CFX File Type.app/Contents"
    mkdir -p "$app/MacOS" "$app/Resources"
    cp "$root/packaging/macos/Info.plist" "$app/Info.plist"
    cp "$root/icons/cfx-file.icns" "$app/Resources/cfx-file.icns"
    clang "$root/packaging/macos/macos-filetype.c" -o "$app/MacOS/cfx-filetype"
    ;;
  *)
    printf 'Unsupported icon package platform: %s\n' "$platform" >&2
    exit 2
    ;;
esac
