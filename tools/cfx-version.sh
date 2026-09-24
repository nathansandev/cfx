#!/bin/sh

set -eu

SCRIPT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd "$SCRIPT_DIR/.." && pwd)
FIELD=${1:---full}

if [ "$#" -gt 1 ]; then
  printf '%s\n' 'usage: sh tools/cfx-version.sh [--full|--numeric|--commit|--timestamp|--watch-paths]' >&2
  exit 2
fi

is_number() {
  case "$1" in
    ''|*[!0-9]*) return 1 ;;
  esac
  [ "$1" = 0 ] || [ "${1#0}" = "$1" ]
}

is_release_tag() {
  case "$1" in
    v*.*.*.*) return 1 ;;
    v*.*.*) ;;
    *) return 1 ;;
  esac
  value=${1#v}
  major=${value%%.*}
  value=${value#*.}
  minor=${value%%.*}
  patch=${value#*.}
  case "$patch" in *.*) return 1 ;; esac
  is_number "$major" && is_number "$minor" && is_number "$patch"
}

write_watch_paths() {
  git -C "$REPO_ROOT" ls-files --cached 2>/dev/null |
    while IFS= read -r path; do printf '%s/%s\n' "$REPO_ROOT" "$path"; done
  for entry in HEAD index packed-refs refs/tags refs/heads; do
    path=$(git -C "$REPO_ROOT" rev-parse --git-path "$entry" 2>/dev/null || true)
    [ -n "$path" ] || continue
    case "$path" in /*) ;; *) path="$REPO_ROOT/$path" ;; esac
    printf '%s\n' "$path"
  done
}

if [ "$FIELD" = --watch-paths ]; then
  write_watch_paths
  exit 0
fi

if [ "$#" -gt 0 ]; then
  case "$FIELD" in
    --full|--numeric|--commit|--timestamp) ;;
    *)
      printf '%s\n' 'usage: sh tools/cfx-version.sh [--full|--numeric|--commit|--timestamp|--watch-paths]' >&2
      exit 2
      ;;
  esac
fi

tag=
commit=unknown
timestamp=unknown
numeric=0.0.0
version=v0.0.0-dev
dirty=0

if [ "${CFX_VERSION_COMMIT+x}" = x ] || [ "${CFX_VERSION_TAG+x}" = x ] ||
   [ "${CFX_VERSION_DIRTY+x}" = x ]; then
  if [ "${CFX_VERSION_COMMIT+x}" != x ] || [ "${CFX_VERSION_DIRTY+x}" != x ]; then
    printf '%s\n' 'cfx-version: fixtures require CFX_VERSION_COMMIT and CFX_VERSION_DIRTY' >&2
    exit 2
  fi
  commit=$CFX_VERSION_COMMIT
  tag=${CFX_VERSION_TAG-}
  dirty=$CFX_VERSION_DIRTY
  distance=${CFX_VERSION_DISTANCE-0}
  total_commits=${CFX_VERSION_COMMIT_COUNT-0}
  case "$commit" in ''|*[!0-9a-fA-F]*)
    printf '%s\n' 'cfx-version: commit ID must be hexadecimal' >&2
    exit 2
  esac
  if [ "${#commit}" -lt 7 ] || [ "${#commit}" -gt 40 ]; then
    printf '%s\n' 'cfx-version: commit ID must contain 7 to 40 hexadecimal characters' >&2
    exit 2
  fi
  case "$dirty" in 0|false) dirty=0 ;; 1|true) dirty=1 ;; *)
    printf '%s\n' 'cfx-version: CFX_VERSION_DIRTY must be 0, 1, false, or true' >&2
    exit 2
  esac
  commit=$(printf '%s' "$commit" | cut -c 1-12 | tr '[:upper:]' '[:lower:]')
  if is_release_tag "$tag"; then
    numeric=${tag#v}
    case "$distance" in ''|*[!0-9]*)
      printf '%s\n' 'cfx-version: CFX_VERSION_DISTANCE must be a nonnegative integer' >&2
      exit 2
      ;;
    esac
    if [ "$distance" -eq 0 ] && [ "$dirty" -eq 0 ]; then
      version=$numeric
    else
      version="$numeric-dev.$distance+g$commit"
      [ "$dirty" -eq 0 ] || version="$version.dirty"
    fi
  else
    case "$total_commits" in ''|*[!0-9]*)
      printf '%s\n' 'cfx-version: CFX_VERSION_COMMIT_COUNT must be a nonnegative integer' >&2
      exit 2
      ;;
    esac
    version="0.0.0-dev.$total_commits+g$commit"
    [ "$dirty" -eq 0 ] || version="$version.dirty"
  fi
elif git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  full_commit=$(git -C "$REPO_ROOT" rev-parse --verify HEAD 2>/dev/null || true)
  case "$full_commit" in
    ''|*[!0-9a-fA-F]*) full_commit= ;;
  esac
  if [ -n "$full_commit" ]; then
    commit=$(printf '%s' "$full_commit" | cut -c 1-12 | tr '[:upper:]' '[:lower:]')
    timestamp=$(git -C "$REPO_ROOT" show -s --format=%cI HEAD 2>/dev/null || printf '%s' unknown)
    if ! git -C "$REPO_ROOT" diff-index --quiet HEAD --; then
      dirty=1
    fi

    candidates=$(git -C "$REPO_ROOT" tag --merged HEAD --list 'v[0-9]*' --sort=-version:refname 2>/dev/null || true)
    nearest_tag=
    nearest_distance=
    for candidate in $candidates; do
      if is_release_tag "$candidate"; then
        distance=$(git -C "$REPO_ROOT" rev-list --count "$candidate..HEAD" 2>/dev/null || true)
        case "$distance" in ''|*[!0-9]*) continue ;; esac
        if [ -z "$nearest_distance" ] || [ "$distance" -lt "$nearest_distance" ]; then
          nearest_tag=$candidate
          nearest_distance=$distance
        fi
      fi
    done

    if [ -n "$nearest_tag" ]; then
      numeric=${nearest_tag#v}
      if [ "$nearest_distance" -eq 0 ] && [ "$dirty" -eq 0 ]; then
        version=$numeric
      else
        version="$numeric-dev.$nearest_distance+g$commit"
        [ "$dirty" -eq 0 ] || version="$version.dirty"
      fi
    else
      total_commits=$(git -C "$REPO_ROOT" rev-list --count HEAD 2>/dev/null || printf 0)
      case "$total_commits" in ''|*[!0-9]*) total_commits=0 ;; esac
      version="0.0.0-dev.$total_commits+g$commit"
      [ "$dirty" -eq 0 ] || version="$version.dirty"
    fi
  fi
fi

if [ "$commit" = unknown ]; then
  stamp=$REPO_ROOT/VERSION
  if [ -f "$stamp" ]; then
    stamped_version=$(cat "$stamp")
    if is_release_tag "$stamped_version"; then
      version=${stamped_version#v}
      numeric=$version
    fi
  fi
fi

case "$FIELD" in
  --full) printf '%s\n' "$version" ;;
  --numeric) printf '%s\n' "$numeric" ;;
  --commit) printf '%s\n' "$commit" ;;
  --timestamp) printf '%s\n' "$timestamp" ;;
esac
