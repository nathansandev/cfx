#!/bin/sh
# CFX installer for Linux and macOS (POSIX sh).
set -eu

prefix=${CFX_INSTALL_PREFIX:-"${HOME:?HOME must be set}/.local"}
prefix_explicit=0
[ -n "${CFX_INSTALL_PREFIX:-}" ] && prefix_explicit=1
dry_run=0
assume_yes=0
dev_mode=0
uninstall_mode=0
no_color=0
shell_integration=0
integration_explicit=0
file_icons=1
interactive=0

usage() {
  cat <<'EOF'
CFX / Installer for Linux and macOS

Usage: install.sh [options]

  --prefix DIR             Install directory (CFX_INSTALL_PREFIX or ~/.local)
  --dev                    Build and install the current CFX Git checkout
  --uninstall              Remove CFX files from the selected prefix
  --dry-run, -n            Preview only; no downloads or system changes
  --yes, -y                Accept defaults without prompting
  --shell-integration      Update your supported shell profile
  --no-shell-integration   Leave shell profiles unchanged (default)
  --no-file-icons          Skip desktop file icon registration
  --no-color               Disable terminal colors (also honors NO_COLOR)
  --help, -h               Show this help

Examples:
  sh install.sh --dry-run --yes
  sh install.sh --prefix "$HOME/.local" --shell-integration --yes
  sh install.sh --dev
  sh install.sh --uninstall --dry-run
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
  --prefix)
    if [ "$#" -lt 2 ]; then
      printf 'Error: --prefix requires a directory.\n' >&2
      exit 2
    fi
    if [ -z "$2" ]; then
      printf 'Error: --prefix requires a directory.\n' >&2
      exit 2
    fi
    prefix=$2
    prefix_explicit=1
    shift 2
    ;;
  --dry-run | -n)
    dry_run=1
    shift
    ;;
  --yes | -y)
    assume_yes=1
    shift
    ;;
  --dev)
    dev_mode=1
    shift
    ;;
  --uninstall)
    uninstall_mode=1
    shift
    ;;
  --shell-integration)
    shell_integration=1
    integration_explicit=1
    shift
    ;;
  --no-shell-integration)
    shell_integration=0
    integration_explicit=1
    shift
    ;;
  --no-file-icons)
    file_icons=0
    shift
    ;;
  --no-color)
    no_color=1
    shift
    ;;
  --help | -h)
    usage
    exit 0
    ;;
  *)
    printf 'Error: unknown option: %s\n' "$1" >&2
    usage >&2
    exit 2
    ;;
  esac
done

if [ "$uninstall_mode" -eq 1 ] && [ "$dev_mode" -eq 1 ]; then
  printf 'Error: use either --dev or --uninstall, not both.\n' >&2
  exit 2
fi

# No escape codes in redirected output, dumb terminals, or NO_COLOR mode.
reset='' bold='' cyan='' green='' yellow='' red='' dim=''
if [ "$no_color" -eq 0 ] && [ -z "${NO_COLOR+x}" ] && [ "${TERM:-dumb}" != dumb ] && [ -t 1 ]; then
  reset=$(printf '\033[0m')
  bold=$(printf '\033[1m')
  cyan=$(printf '\033[36m')
  green=$(printf '\033[32m')
  yellow=$(printf '\033[33m')
  red=$(printf '\033[31m')
  dim=$(printf '\033[2m')
fi
rule() { printf '%s  ----------------------------------------------------%s\n' "$dim" "$reset"; }
section() {
  printf '\n  %s%s%s%s\n' "$bold" "$cyan" "$1" "$reset"
  rule
}
field() { printf '  %s%-17s%s %s\n' "$dim" "$1" "$reset" "$2"; }
info() { printf '  %s[INFO]%s %s\n' "$cyan" "$reset" "$1"; }
ok() { printf '  %s[ OK ]%s %s\n' "$green" "$reset" "$1"; }
warn() { printf '  %s[WARN]%s %s\n' "$yellow" "$reset" "$1"; }
fail() {
  printf '  %s[FAIL]%s %s\n' "$red" "$reset" "$1" >&2
  exit 1
}
step() { printf '\n  %s[%s/6]%s %s\n' "$cyan" "$1" "$reset" "$2"; }
preview() { printf '        %s\n' "$1"; }

uninstall_cfx() {
  section '03 / Uninstallation'
  for tool in rm awk mktemp; do
    command -v "$tool" >/dev/null 2>&1 || fail "Required command not found: $tool"
  done

  for file in \
    "$prefix/bin/cfxq" \
    "$prefix/include/cfx.h" \
    "$prefix/include/cfx_version.h" \
    "$prefix/include/cfx_version_generated.h" \
    "$prefix/lib/libcfx.a" \
    "$prefix/lib/libcfx_cpp.a" \
    "$prefix/lib64/libcfx.a" \
    "$prefix/lib64/libcfx_cpp.a" \
    "$prefix/lib/pkgconfig/cfx.pc" \
    "$prefix/lib/pkgconfig/cfx-cpp.pc" \
    "$prefix/lib64/pkgconfig/cfx.pc" \
    "$prefix/lib64/pkgconfig/cfx-cpp.pc"; do
    [ ! -f "$file" ] || rm -f "$file"
  done
  if [ "$platform" = linux ] && [ "$file_icons" -eq 1 ]; then
    rm -f "$prefix/share/mime/packages/cfx.xml"
    for size in 16 32 64 128 256 512; do
      rm -f "$prefix/share/icons/hicolor/${size}x${size}/mimetypes/application-x-cfx.png"
      rmdir "$prefix/share/icons/hicolor/${size}x${size}/mimetypes" 2>/dev/null || :
      rmdir "$prefix/share/icons/hicolor/${size}x${size}" 2>/dev/null || :
    done
    for directory in "$prefix/share/mime/packages" "$prefix/share/mime" \
      "$prefix/share/icons/hicolor" "$prefix/share/icons"; do
      rmdir "$directory" 2>/dev/null || :
    done
  fi
  if [ "$platform" = macos ] && [ "$file_icons" -eq 1 ]; then
    app="$prefix/Applications/CFX File Type.app"
    lsregister=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
    [ ! -x "$lsregister" ] || [ ! -d "$app" ] || "$lsregister" -u "$app" ||
      warn 'Could not unregister the CFX file type app.'
  fi
  for directory in \
    "$prefix/include/cfx" \
    "$prefix/lib/cmake/CFXC" \
    "$prefix/lib/cmake/CFXCpp" \
    "$prefix/lib64/cmake/CFXC" \
    "$prefix/lib64/cmake/CFXCpp" \
    "$prefix/share/cfx"; do
    [ ! -d "$directory" ] || rm -rf "$directory"
  done
  if [ "$platform" = macos ] && [ "$file_icons" -eq 1 ]; then
    [ ! -d "$app" ] || rm -rf "$app"
  fi
  for directory in "$prefix/include" "$prefix/lib/pkgconfig" "$prefix/lib/cmake" \
    "$prefix/lib" "$prefix/lib64/pkgconfig" "$prefix/lib64/cmake" "$prefix/lib64" \
    "$prefix/bin" "$prefix/share" "$prefix/Applications"; do
    [ ! -d "$directory" ] || rmdir "$directory" 2>/dev/null || :
  done
  ok "CFX files removed from $prefix."

  if [ -n "$profile" ] && [ -f "$profile" ]; then
    temporary_profile=$(mktemp "${profile}.cfx.XXXXXX") || fail "Cannot update $profile."
    if awk '
      $0 == "# >>> CFX environment >>>" { if (skip) exit 2; skip=1; next }
      $0 == "# <<< CFX environment <<<" { if (!skip) exit 2; skip=0; next }
      !skip { print }
      END { if (skip) exit 2 }
    ' "$profile" >"$temporary_profile"; then
      cat "$temporary_profile" >"$profile"
      ok "Removed the CFX profile block from $profile."
    else
      warn "Unbalanced CFX markers in $profile; profile left unchanged."
    fi
    rm -f "$temporary_profile"
    temporary_profile=
  fi

  if [ "$platform" = linux ] && [ "$file_icons" -eq 1 ]; then
    if command -v update-mime-database >/dev/null 2>&1 && [ -d "$prefix/share/mime" ]; then
      update-mime-database "$prefix/share/mime" || warn 'Could not refresh MIME database.'
    fi
    if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -d "$prefix/share/icons/hicolor" ]; then
      gtk-update-icon-cache -f -t "$prefix/share/icons/hicolor" >/dev/null 2>&1 ||
        warn 'Could not refresh icon cache.'
    fi
  fi
  section 'CFX uninstallation complete'
  field 'Install prefix' "$prefix"
}

printf '\n%s%s' "$bold" "$cyan"
cat <<'EOF'
   +------------------------------------------------+
   |                 CFX Installer                  |
   +------------------------------------------------+
EOF
printf '%s' "$reset"
if [ "$dry_run" -eq 1 ]; then warn 'DRY RUN / Preview only. No changes will be made.'; fi

os=$(uname -s)
machine=$(uname -m)
case "$os" in Linux) platform=linux ;; Darwin) platform=macos ;; *) fail "Unsupported operating system: $os" ;; esac
case "$machine" in x86_64 | amd64) arch=x86_64 ;; aarch64 | arm64) arch=arm64 ;; *) fail "Unsupported architecture: $machine" ;; esac

repo_root=
if [ "$dev_mode" -eq 1 ]; then
  command -v git >/dev/null 2>&1 || fail 'The --dev install requires Git.'
  repo_root=$(git -C "$PWD" rev-parse --show-toplevel 2>/dev/null) ||
    fail 'The --dev install must be run from inside a CFX Git checkout.'
  if [ ! -f "$repo_root/c/CMakeLists.txt" ] ||
    [ ! -f "$repo_root/cpp/CMakeLists.txt" ] ||
    [ ! -f "$repo_root/go.mod" ] ||
    [ ! -f "$repo_root/tools/generate-version.sh" ]; then
    fail "The Git checkout at $repo_root is not a CFX source tree."
  fi
fi

# A subshell checks /dev/tty first: a failed exec redirection in POSIX sh
# can otherwise terminate the entire installer when running in CI.
if [ "$assume_yes" -eq 0 ] && (: </dev/tty) 2>/dev/null; then
  exec 3<>/dev/tty
  interactive=1
fi

# All prompts have explicit defaults, including on EOF.
ask_yes_no() {
  question=$1
  default=$2
  if [ "$default" -eq 1 ]; then hint='Y/n'; else hint='y/N'; fi
  if [ "$interactive" -eq 0 ]; then
    [ "$default" -eq 1 ]
    return
  fi
  while :; do
    printf '  %s?%s %s [%s]: ' "$cyan" "$reset" "$question" "$hint" >&3
    IFS= read -r answer <&3 || answer=
    case "$answer" in
    '')
      [ "$default" -eq 1 ]
      return
      ;;
    [yY] | [yY][eE][sS]) return 0 ;;
    [nN] | [nN][oO]) return 1 ;;
    *) printf '    Please enter yes, no, or press Enter for the default.\n' >&3 ;;
    esac
  done
}

section '01 / Configuration'
if [ "$interactive" -eq 0 ]; then info 'Using defaults and explicit options (no prompts).'; fi
if [ "$interactive" -eq 1 ] && [ "$prefix_explicit" -eq 0 ]; then
  if [ "$uninstall_mode" -eq 1 ]; then prompt='Uninstall directory'; else prompt='Install directory'; fi
  printf '  %s?%s %s [%s]: ' "$cyan" "$reset" "$prompt" "$prefix" >&3
  IFS= read -r selected_prefix <&3 || selected_prefix=
  [ -z "$selected_prefix" ] || prefix=$selected_prefix
fi
if [ "$uninstall_mode" -eq 1 ]; then
  if [ "$integration_explicit" -eq 0 ]; then shell_integration=1; fi
elif [ "$integration_explicit" -eq 0 ]; then
  if ask_yes_no 'Configure PATH, CMake and pkg-config in your shell profile?' 0; then shell_integration=1; fi
fi
case "$prefix" in
\~) prefix=$HOME ;;
\~/*) prefix="$HOME/${prefix#\~/}" ;;
esac
case "$prefix" in /*) ;; *) prefix="$PWD/$prefix" ;; esac
# Resolve existing ancestors without creating directories, including in dry runs.
resolve_prefix() (
  candidate=$1
  suffix=
  while [ ! -d "$candidate" ]; do
    candidate=${candidate%/}
    [ -n "$candidate" ] || candidate=/
    [ "$candidate" != / ] || break
    suffix="/${candidate##*/}$suffix"
    candidate=${candidate%/*}
    [ -n "$candidate" ] || candidate=/
  done
  base=$(CDPATH='' cd -P "$candidate" && pwd -P) || exit 1
  printf '%s\n' "${base%/}$suffix"
)
prefix=$(resolve_prefix "$prefix") || fail 'Could not resolve the install directory.'
[ -n "$prefix" ] || prefix=/
case "$prefix" in *:*) fail 'Install directory must not contain a colon (PATH separator).' ;; esac
case "$prefix" in *'
'*) fail 'Install directory must not contain a newline.' ;; esac
asset="cfx-${platform}-${arch}.tar.gz"
url="https://github.com/nathansandev/cfx/releases/latest/download/$asset"
env_file="$prefix/share/cfx/env.sh"
shell_name=${SHELL:-sh}
shell_name=${shell_name##*/}
profile=
if [ "$shell_integration" -eq 1 ]; then
  case "$shell_name" in
  bash) profile="$HOME/.bashrc" ;; zsh) profile="$HOME/.zshrc" ;;
  sh | dash | ash | ksh) profile="$HOME/.profile" ;;
  *) warn "Automatic profile setup is not supported for $shell_name; manual setup will be shown." ;;
  esac
fi
if [ "$file_icons" -eq 1 ]; then icons_status=Enabled; else icons_status=Skipped; fi
if [ "$uninstall_mode" -eq 1 ]; then section '02 / Uninstallation summary'; else section '02 / Installation summary'; fi
field 'Platform' "$platform / $arch"
if [ "$uninstall_mode" -eq 1 ]; then
  field 'Operation' 'Uninstall CFX'
elif [ "$dev_mode" -eq 1 ]; then
  field 'Source' "$repo_root (current Git state)"
  field 'Package' 'Development build'
else
  field 'Release' 'Latest available on GitHub'
  field 'Package' "$asset"
fi
field 'Destination' "$prefix"
field 'Environment file' "$env_file"
field 'Shell profile' "${profile:-Unchanged}"
field 'File icons' "$icons_status"
if [ "$uninstall_mode" -eq 1 ]; then
  if [ "$interactive" -eq 0 ] && [ "$assume_yes" -eq 0 ] && [ "$dry_run" -eq 0 ]; then
    fail 'Noninteractive uninstall requires --yes. Use --dry-run to preview.'
  fi
  question='Uninstall CFX with these settings?'
else
  question='Install CFX with these settings?'
fi
if ! ask_yes_no "$question" 1; then
  info 'Operation cancelled. No changes made.'
  exit 0
fi
if [ "$interactive" -eq 1 ]; then exec 3>&-; fi

if [ "$uninstall_mode" -eq 1 ]; then
  if [ "$dry_run" -eq 1 ]; then
    section '03 / Dry-run uninstallation plan'
    preview "Remove CFX binaries and SDK files from $prefix"
    [ -z "$profile" ] || preview "Remove the managed CFX environment block from $profile"
    if [ "$file_icons" -eq 1 ]; then
      preview 'Remove file associations and refresh caches if available'
    else
      preview 'Leave file associations unchanged'
    fi
    section 'Dry run complete'
    ok 'No files, profiles or desktop settings were changed.'
    exit 0
  fi
  uninstall_cfx
  exit 0
fi

if [ "$dry_run" -eq 1 ]; then
  section '03 / Dry-run execution plan'
  step 1 'Prepare and download'
  if [ "$dev_mode" -eq 1 ]; then
    preview "Build C, C++, and cfxq from $repo_root into temporary staging"
  else
    preview "Download $url to a temporary directory"
  fi
  step 2 'Extract package'
  if [ "$dev_mode" -eq 1 ]; then
    preview 'Use the locally built SDK package'
  else
    preview "Extract $asset into temporary staging"
  fi
  step 3 'Install files'
  preview "Create $prefix and copy package contents (overwrite matching files)"
  step 4 'Configure environment'
  preview "Write $env_file (PATH, CMake, pkg-config)"
  if [ -n "$profile" ]; then preview "Add or replace the managed CFX block in $profile"; else preview 'Leave shell profiles unchanged'; fi
  step 5 'Register file icons'
  if [ "$file_icons" -eq 0 ]; then
    preview 'Skip icon registration'
  elif [ "$platform" = linux ]; then
    preview 'Refresh MIME database and icon cache if installed and available'
  else preview "Register $prefix/Applications/CFX File Type.app if available"; fi
  step 6 'Finish'
  preview 'Remove temporary staging and print next steps'
  section 'Dry run complete'
  ok 'No downloads, files, profiles or desktop settings were changed.'
  exit 0
fi

section '03 / Installation'
for tool in mktemp cp mkdir awk sed; do command -v "$tool" >/dev/null 2>&1 || fail "Required command not found: $tool"; done
if [ "$dev_mode" -eq 1 ]; then
  for tool in cmake go c++ cc sh; do
    command -v "$tool" >/dev/null 2>&1 || fail "The --dev install requires '$tool' on PATH."
  done
else
  for tool in curl tar; do command -v "$tool" >/dev/null 2>&1 || fail "Required command not found: $tool"; done
fi
temporary=$(mktemp -d) || fail 'Could not create temporary directory.'
temporary_profile=
cleanup() {
  rm -rf "$temporary" || :
  [ -z "$temporary_profile" ] || rm -f "$temporary_profile" || :
}
trap cleanup 0
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
package="$temporary/package"
if [ "$dev_mode" -eq 1 ]; then
  step 1 'Build development package'
  build_directory="$temporary/build"
  mkdir -p "$package/bin" "$package/share/cfx"
  (
    cd "$repo_root" || exit 1
    unset CFX_VERSION_TAG CFX_VERSION_COMMIT CFX_VERSION_DIRTY
    unset CFX_VERSION_DISTANCE CFX_VERSION_COMMIT_COUNT
    cmake -S "$repo_root/c" -B "$build_directory/c" \
      -DCMAKE_INSTALL_PREFIX="$package" \
      -DBUILD_TESTING=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_BUILD_TYPE=Release || exit 1
    cmake --build "$build_directory/c" --config Release || exit 1
    cmake --install "$build_directory/c" --config Release || exit 1
    cmake -S "$repo_root/cpp" -B "$build_directory/cpp" \
      -DCMAKE_INSTALL_PREFIX="$package" \
      -DCFX_BUILD_TESTS=OFF -DBUILD_SHARED_LIBS=OFF -DCMAKE_BUILD_TYPE=Release || exit 1
    cmake --build "$build_directory/cpp" --config Release || exit 1
    cmake --install "$build_directory/cpp" --config Release || exit 1
    sh tools/generate-version.sh go || exit 1
    CGO_ENABLED=0 go build -buildvcs=false -tags cfx_version_generated \
      -ldflags="-s -w" -o "$package/bin/cfxq" ./cfxq || exit 1
    cp LICENSE "$package/share/cfx/LICENSE" || exit 1
    if [ "$platform" = linux ]; then
      sh tools/prepare-file-type-assets.sh Linux "$package" || exit 1
    else
      sh tools/prepare-file-type-assets.sh macOS "$package" || exit 1
    fi
  ) || fail 'Development build failed; the install prefix was not changed.'
  ok 'Development SDK built from the current Git checkout.'
  step 2 'Stage development package'
  ok 'Development package ready for installation.'
else
  step 1 'Prepare and download'
  if [ -t 1 ]; then
    curl -fL --progress-bar "$url" -o "$temporary/$asset" || fail 'Download failed.'
  else
    curl -fsSL "$url" -o "$temporary/$asset" || fail 'Download failed.'
  fi
  ok 'Release downloaded.'
  step 2 'Extract package'
  mkdir "$package"
  tar -xzf "$temporary/$asset" -C "$package" || fail 'Could not extract the release archive.'
  ok 'Package extracted.'
fi
step 3 'Install files'
mkdir -p "$prefix" || fail "Cannot create $prefix. Choose a writable user directory."
prefix=$(CDPATH='' cd -P "$prefix" && pwd -P)
cp -R "$package/." "$prefix/" || fail "Cannot copy files to $prefix."
ok "Files installed in $prefix."

shell_quote() {
  value=$(printf '%s' "$1" | sed "s/'/'\\\\''/g")
  printf "'%s'" "$value"
}

step 4 'Configure environment'
env_file="$prefix/share/cfx/env.sh"
mkdir -p "$(dirname "$env_file")"
{
  printf 'CFX_PREFIX='
  shell_quote "$prefix"
  printf '\n'
  cat <<'EOF'
case ":${PATH-}:" in
  *":$CFX_PREFIX/bin:"*) ;;
  *) PATH="$CFX_PREFIX/bin${PATH:+:$PATH}" ;;
esac
case ":${CMAKE_PREFIX_PATH-}:" in
  *":$CFX_PREFIX:"*) ;;
  *) CMAKE_PREFIX_PATH="$CFX_PREFIX${CMAKE_PREFIX_PATH:+:$CMAKE_PREFIX_PATH}" ;;
esac
for cfx_pkgconfig_dir in "$CFX_PREFIX/lib/pkgconfig" "$CFX_PREFIX/lib64/pkgconfig"; do
  [ -d "$cfx_pkgconfig_dir" ] || continue
  case ":${PKG_CONFIG_PATH-}:" in
    *":$cfx_pkgconfig_dir:"*) ;;
    *) PKG_CONFIG_PATH="$cfx_pkgconfig_dir${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}" ;;
  esac
done
export PATH CMAKE_PREFIX_PATH PKG_CONFIG_PATH
unset CFX_PREFIX cfx_pkgconfig_dir
EOF
} >"$env_file"
ok 'Environment helper created.'
if [ -n "$profile" ]; then
  # Append a managed block; preserve unrelated lines, permissions and symlinks.
  if [ ! -e "$profile" ]; then : >"$profile"; fi
  temporary_profile=$(mktemp "${profile}.cfx.XXXXXX")
  if awk '
    $0 == "# >>> CFX environment >>>" { if (skip) exit 2; skip=1; next }
    $0 == "# <<< CFX environment <<<" { if (!skip) exit 2; skip=0; next }
    !skip { print }
    END { if (skip) exit 2 }
  ' "$profile" >"$temporary_profile"; then
    {
      printf '\n# >>> CFX environment >>>\n. '
      shell_quote "$env_file"
      printf '\n# <<< CFX environment <<<\n'
    } >>"$temporary_profile"
    cat "$temporary_profile" >"$profile"
    ok "Updated $profile."
  else
    warn "Unbalanced CFX markers in $profile; profile left unchanged."
  fi
else
  info 'Shell profiles left unchanged.'
fi

step 5 'Register file icons'
if [ "$file_icons" -eq 0 ]; then
  info 'File icon registration skipped.'
elif [ "$platform" = linux ]; then
  if command -v update-mime-database >/dev/null 2>&1 && [ -d "$prefix/share/mime" ]; then
    if update-mime-database "$prefix/share/mime"; then ok 'MIME database refreshed.'; else warn 'Could not refresh MIME database.'; fi
  else info 'MIME database or update tool not available.'; fi
  if command -v gtk-update-icon-cache >/dev/null 2>&1 && [ -d "$prefix/share/icons/hicolor" ]; then
    if gtk-update-icon-cache -f -t "$prefix/share/icons/hicolor" >/dev/null 2>&1; then ok 'Icon cache refreshed.'; else warn 'Could not refresh icon cache.'; fi
  else info 'GTK icon cache or update tool not available.'; fi
  data_home=${XDG_DATA_HOME:-"$HOME/.local/share"}
  data_dirs=${XDG_DATA_DIRS:-/usr/local/share:/usr/share}
  case ":$data_home:$data_dirs:" in *":$prefix/share:"*) ;; *) warn "Add $prefix/share to XDG_DATA_DIRS for file icons." ;; esac
else
  app="$prefix/Applications/CFX File Type.app"
  lsregister=/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister
  if [ -x "$lsregister" ] && [ -d "$app" ]; then
    if "$lsregister" -f "$app"; then ok 'File type app registered.'; else warn 'Could not register file type app.'; fi
  else info 'File type app or registration tool not available.'; fi
fi
step 6 'Finish'
cleanup
trap - 0 HUP INT TERM
ok 'Temporary files cleaned up.'
section 'CFX installation complete'
field 'Installed to' "$prefix"
info 'For a POSIX-compatible shell, activate CFX with:'
printf '    . '
shell_quote "$env_file"
printf '\n'
info 'Then try: cfxq --help'
printf '\n'
