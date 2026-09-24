#!/usr/bin/env bash
# Cross-language verification orchestrator for CFX native implementations.
# Builds and runs Go, C, C++, and Rust suites against the shared fixture corpus,
# fails on missing toolchains unless an explicit partial target is selected,
# and emits a machine-readable aggregate report keyed by format/category/stem.

set -euo pipefail

usage() {
  cat <<'EOF'
Usage: tools/verify.sh [options]

Options:
  --target <name>   Run only the named target (go, c, cpp, rust). Repeatable.
                     Without --target, all four targets are required.
                     Every selected target runs the same complete shared case list.
  --report <path>   Write the aggregate JSON report to this path
                     (default: build/verify/report.json).
  --work-dir <path> Build and log directory (default: build/verify).
  -h, --help        Show this help.

Exit status is non-zero when any selected target is unavailable, fails to
build or test, skips a required fixture case, or disagrees with another
selected implementation on a shared case outcome.
EOF
}

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)

TARGETS=()
REPORT_PATH=""
WORK_DIR=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --target)
      [[ $# -ge 2 ]] || { echo "tools/verify.sh: --target requires a value" >&2; exit 2; }
      TARGETS+=("$2")
      shift 2
      ;;
    --report)
      [[ $# -ge 2 ]] || { echo "tools/verify.sh: --report requires a value" >&2; exit 2; }
      REPORT_PATH=$2
      shift 2
      ;;
    --work-dir)
      [[ $# -ge 2 ]] || { echo "tools/verify.sh: --work-dir requires a value" >&2; exit 2; }
      WORK_DIR=$2
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "tools/verify.sh: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [[ ${#TARGETS[@]} -eq 0 ]]; then
  TARGETS=(go c cpp rust)
  PARTIAL=0
else
  PARTIAL=1
fi

for target in "${TARGETS[@]}"; do
  case "$target" in
    go|c|cpp|rust) ;;
    *)
      echo "tools/verify.sh: invalid target '$target' (expected go, c, cpp, or rust)" >&2
      exit 2
      ;;
  esac
done

if [[ -z "$WORK_DIR" ]]; then
  WORK_DIR=$REPO_ROOT/build/verify
fi
mkdir -p "$WORK_DIR"
WORK_ROOT=$WORK_DIR
if [[ -z "$REPORT_PATH" ]]; then
  REPORT_PATH=$WORK_ROOT/report.json
fi
WORK_ROOT=$(CDPATH= cd -- "$WORK_ROOT" && pwd)
WORK_DIR=$(mktemp -d "$WORK_ROOT/run.XXXXXXXX")
LOG_DIR=$WORK_DIR/logs
CASE_DIR=$WORK_DIR/cases
mkdir -p "$LOG_DIR" "$CASE_DIR"

CFX_VERSION=$(bash "$REPO_ROOT/tools/cfx-version.sh")
if [[ -z "$CFX_VERSION" ]]; then
  echo "tools/verify.sh: CFX version resolver returned an empty version" >&2
  exit 1
fi
VERSIONING_STATUS=not_run

FIXTURE_ROOT=$REPO_ROOT/tests/fixtures/spec
LANGUAGES=(conf ini cfx)
CATEGORIES=(valid invalid canonical lossless limits)
IMPLEMENTATIONS=(go c cpp rust)

have_cmd() {
  command -v "$1" >/dev/null 2>&1
}

target_selected() {
  local name=$1
  local t
  for t in "${TARGETS[@]}"; do
    if [[ "$t" == "$name" ]]; then
      return 0
    fi
  done
  return 1
}

# Discover stable case IDs: <format>/<category>/<stem>
discover_cases() {
  local lang cat dir ext stem path
  for lang in "${LANGUAGES[@]}"; do
    for cat in "${CATEGORIES[@]}"; do
      dir=$FIXTURE_ROOT/$lang/$cat
      if [[ ! -d "$dir" ]]; then
        echo "tools/verify.sh: missing fixture category directory: $lang/$cat" >&2
        return 1
      fi
      ext=.$lang
      shopt -s nullglob
      for path in "$dir"/*"$ext"; do
        [[ -f "$path" ]] || continue
        stem=$(basename -- "$path")
        stem=${stem%"$ext"}
        if [[ -z "$stem" ]]; then
          echo "tools/verify.sh: invalid empty stem in $path" >&2
          return 1
        fi
        printf '%s\n' "$lang/$cat/$stem"
      done
      shopt -u nullglob
    done
  done | LC_ALL=C sort -u
}

record_case() {
  local impl=$1
  local case_id=$2
  local status=$3
  printf '%s\t%s\n' "$case_id" "$status" >>"$CASE_DIR/$impl.tsv"
}

parse_cfx_case_lines() {
  local impl=$1
  local log=$2
  local line case_id status
  : >"$CASE_DIR/$impl.tsv"
  while IFS= read -r line || [[ -n "$line" ]]; do
    case "$line" in
      CFX_CASE\ *)
        # Protocol: CFX_CASE <format/category/stem> <passed|failed>
        case_id=$(printf '%s\n' "$line" | awk '{print $2}')
        status=$(printf '%s\n' "$line" | awk '{print $3}')
        if [[ -n "$case_id" && -n "$status" ]]; then
          record_case "$impl" "$case_id" "$status"
        fi
        ;;
    esac
  done <"$log"
}

parse_go_json_cases() {
  local log=$1
  : >"$CASE_DIR/go.tsv"
  # go test -json Action=pass|fail Test=TestSpecificationFixtures/<format>/<category>/<stem>
  if have_cmd python3; then
    python3 - "$log" "$CASE_DIR/go.tsv" <<'PY'
import json, sys
log_path, out_path = sys.argv[1], sys.argv[2]
prefix = "TestSpecificationFixtures/"
seen = {}
with open(log_path, "r", encoding="utf-8", errors="replace") as handle:
    for line in handle:
        line = line.strip()
        if not line:
            continue
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        action = event.get("Action")
        test = event.get("Test") or ""
        if action not in ("pass", "fail", "skip") or not test.startswith(prefix):
            continue
        case_id = test[len(prefix):]
        # Keep leaf subtests only: format/category/stem (exactly two slashes).
        if case_id.count("/") != 2:
            continue
        if action == "pass":
            status = "passed"
        elif action == "fail":
            status = "failed"
        else:
            status = "skipped"
        # Later events for the same test win (package-level re-emits are rare).
        seen[case_id] = status
with open(out_path, "w", encoding="utf-8") as out:
    for case_id in sorted(seen):
        out.write(f"{case_id}\t{seen[case_id]}\n")
PY
    return
  fi
  # Fallback without python3: extract pass/fail lines with grep/sed.
  local test action case_id
  while IFS= read -r line || [[ -n "$line" ]]; do
    case "$line" in
      *'"Action":"pass"'*|*'\"Action\":\"pass\"'*|*"\"Action\": \"pass\""*|*'Action":"pass'*)
        ;;
    esac
    if printf '%s' "$line" | grep -q '"Test":"TestSpecificationFixtures/'; then
      action=$(printf '%s' "$line" | sed -n 's/.*"Action":"\([^"]*\)".*/\1/p')
      test=$(printf '%s' "$line" | sed -n 's/.*"Test":"\([^"]*\)".*/\1/p')
      case_id=${test#TestSpecificationFixtures/}
      if [[ "$case_id" == */*/* && "$case_id" != */*/*/* ]]; then
        case "$action" in
          pass) record_case go "$case_id" passed ;;
          fail) record_case go "$case_id" failed ;;
          skip) record_case go "$case_id" skipped ;;
        esac
      fi
    fi
  done <"$log"
}

# Implementation result files: status, toolchain, reason, exit_code, commands
impl_meta() {
  local impl=$1
  printf '%s\n' "$2" >"$WORK_DIR/meta.$impl.status"
  printf '%s\n' "$3" >"$WORK_DIR/meta.$impl.toolchain"
  printf '%s\n' "${4-}" >"$WORK_DIR/meta.$impl.reason"
  printf '%s\n' "${5-0}" >"$WORK_DIR/meta.$impl.exit_code"
}

append_command() {
  local impl=$1
  shift
  printf '%s\n' "$*" >>"$WORK_DIR/meta.$impl.commands"
}

run_go() {
  local log=$LOG_DIR/go.log
  : >"$WORK_DIR/meta.go.commands"
  if ! have_cmd go; then
    impl_meta go unavailable missing "go toolchain not found on PATH" 127
    echo "tools/verify.sh: go toolchain unavailable" >&2
    return 1
  fi
  sh "$REPO_ROOT/tools/generate-version.sh" go
  append_command go "go test -json -race -count=1 -tags cfx_version_generated ./..."
  local rc=0
  (
    cd "$REPO_ROOT/go"
    set +e
    CFX_EXPECT_VERSION="$CFX_VERSION" go test -json -race -count=1 \
      -tags cfx_version_generated ./... >"$log" 2>&1
    rc=$?
    set -e
    exit "$rc"
  ) || rc=$?
  parse_go_json_cases "$log"
  if [[ $rc -ne 0 ]]; then
    impl_meta go failed available "go test failed" "$rc"
    echo "tools/verify.sh: go tests failed (see $log)" >&2
    return "$rc"
  fi
  append_command go "go run -tags cfx_version_generated examples/consumers/go"
  if ! (
    cd "$REPO_ROOT/examples/consumers/go"
    CFX_EXPECT_VERSION="$CFX_VERSION" go run -tags cfx_version_generated .
  ) >>"$log" 2>&1; then
    impl_meta go failed available "Go clean-checkout consumer failed" 1
    echo "tools/verify.sh: Go consumer failed (see $log)" >&2
    return 1
  fi
  impl_meta go passed available "" 0
  return 0
}

run_c() {
  local log=$LOG_DIR/c.log
  local build_dir=$WORK_DIR/c
  : >"$WORK_DIR/meta.c.commands"
  local missing=()
  have_cmd cmake || missing+=(cmake)
  have_cmd ctest || missing+=(ctest)
  have_cmd cc || have_cmd gcc || have_cmd clang || missing+=(c-compiler)
  if [[ ${#missing[@]} -gt 0 ]]; then
    impl_meta c unavailable missing "missing tools: ${missing[*]}" 127
    echo "tools/verify.sh: c toolchain unavailable (${missing[*]})" >&2
    return 1
  fi
  mkdir -p "$build_dir"
  append_command c "cmake -S c -B $build_dir -DCFX_ENABLE_SANITIZERS=ON"
  append_command c "cmake --build $build_dir"
  append_command c "ctest --test-dir $build_dir --output-on-failure -E cfx_spec_tests"
  append_command c "$build_dir/cfx_spec_tests"
  local rc=0
  {
    echo "=== cmake configure ==="
    cmake -S "$REPO_ROOT/c" -B "$build_dir" -DCFX_ENABLE_SANITIZERS=ON
    echo "=== cmake build ==="
    cmake --build "$build_dir"
    echo "=== ctest (excluding conformance; run separately for case IDs) ==="
    ctest --test-dir "$build_dir" --output-on-failure -E cfx_spec_tests
  } >"$log" 2>&1 || rc=$?

  local spec_bin=$build_dir/cfx_spec_tests
  if [[ -x "$spec_bin" ]]; then
    local spec_log=$LOG_DIR/c-spec.log
    set +e
    "$spec_bin" >"$spec_log" 2>&1
    local spec_rc=$?
    set -e
    {
      echo "=== cfx_spec_tests ==="
      cat "$spec_log"
    } >>"$log"
    parse_cfx_case_lines c "$spec_log"
    if [[ $spec_rc -ne 0 ]]; then
      rc=$spec_rc
    fi
  else
    : >"$CASE_DIR/c.tsv"
    echo "tools/verify.sh: c conformance binary missing: $spec_bin" >&2
    rc=1
  fi

  if [[ $rc -ne 0 ]]; then
    impl_meta c failed available "c build or tests failed" "$rc"
    echo "tools/verify.sh: c verification failed (see $log)" >&2
    return "$rc"
  fi
  impl_meta c passed available "" 0
  return 0
}

run_cpp() {
  local log=$LOG_DIR/cpp.log
  local build_dir=$WORK_DIR/cpp
  : >"$WORK_DIR/meta.cpp.commands"
  local missing=()
  have_cmd cmake || missing+=(cmake)
  have_cmd ctest || missing+=(ctest)
  have_cmd c++ || have_cmd g++ || have_cmd clang++ || missing+=(c++-compiler)
  if [[ ${#missing[@]} -gt 0 ]]; then
    impl_meta cpp unavailable missing "missing tools: ${missing[*]}" 127
    echo "tools/verify.sh: cpp toolchain unavailable (${missing[*]})" >&2
    return 1
  fi
  mkdir -p "$build_dir"
  append_command cpp "cmake -S cpp -B $build_dir -DCFX_ENABLE_SANITIZERS=ON"
  append_command cpp "cmake --build $build_dir"
  append_command cpp "ctest --test-dir $build_dir --output-on-failure -E cfx_cpp_spec_tests"
  append_command cpp "$build_dir/cfx_cpp_spec_tests"
  local rc=0
  {
    echo "=== cmake configure ==="
    cmake -S "$REPO_ROOT/cpp" -B "$build_dir" -DCFX_ENABLE_SANITIZERS=ON
    echo "=== cmake build ==="
    cmake --build "$build_dir"
    echo "=== ctest (excluding conformance; run separately for case IDs) ==="
    ctest --test-dir "$build_dir" --output-on-failure -E cfx_cpp_spec_tests
  } >"$log" 2>&1 || rc=$?

  local spec_bin=$build_dir/cfx_cpp_spec_tests
  if [[ -x "$spec_bin" ]]; then
    local spec_log=$LOG_DIR/cpp-spec.log
    set +e
    "$spec_bin" >"$spec_log" 2>&1
    local spec_rc=$?
    set -e
    {
      echo "=== cfx_cpp_spec_tests ==="
      cat "$spec_log"
    } >>"$log"
    parse_cfx_case_lines cpp "$spec_log"
    if [[ $spec_rc -ne 0 ]]; then
      rc=$spec_rc
    fi
  else
    : >"$CASE_DIR/cpp.tsv"
    echo "tools/verify.sh: cpp conformance binary missing: $spec_bin" >&2
    rc=1
  fi

  if [[ $rc -ne 0 ]]; then
    impl_meta cpp failed available "cpp build or tests failed" "$rc"
    echo "tools/verify.sh: cpp verification failed (see $log)" >&2
    return "$rc"
  fi
  impl_meta cpp passed available "" 0
  return 0
}

run_rust() {
  local log=$LOG_DIR/rust.log
  : >"$WORK_DIR/meta.rust.commands"
  if ! have_cmd cargo; then
    impl_meta rust unavailable missing "cargo toolchain not found on PATH" 127
    echo "tools/verify.sh: rust toolchain unavailable" >&2
    return 1
  fi
  append_command rust "cargo test --manifest-path rust/Cargo.toml -- --nocapture"
  local rc=0
  set +e
  CFX_EXPECT_VERSION="$CFX_VERSION" \
    cargo test --manifest-path "$REPO_ROOT/rust/Cargo.toml" -- --nocapture >"$log" 2>&1
  rc=$?
  set -e
  parse_cfx_case_lines rust "$log"
  if [[ $rc -ne 0 ]]; then
    impl_meta rust failed available "cargo test failed" "$rc"
    echo "tools/verify.sh: rust tests failed (see $log)" >&2
    return "$rc"
  fi
  append_command rust "cargo run --manifest-path examples/consumers/rust/Cargo.toml"
  if ! (
    cd "$REPO_ROOT"
    CFX_EXPECT_VERSION="$CFX_VERSION" \
      cargo run --manifest-path examples/consumers/rust/Cargo.toml
  ) >>"$log" 2>&1; then
    impl_meta rust failed available "Rust clean-checkout consumer failed" 1
    echo "tools/verify.sh: Rust consumer failed (see $log)" >&2
    return 1
  fi
  impl_meta rust passed available "" 0
  return 0
}

echo "tools/verify.sh: discovering shared fixture cases"
CASE_LIST=$WORK_DIR/case-ids.txt
if ! discover_cases >"$CASE_LIST"; then
  echo "tools/verify.sh: fixture discovery failed" >&2
  exit 1
fi
CASE_COUNT=$(wc -l <"$CASE_LIST" | tr -d ' ')
echo "tools/verify.sh: $CASE_COUNT shared fixture case(s); targets: ${TARGETS[*]}"

OVERALL_RC=0

for target in "${TARGETS[@]}"; do
  echo "tools/verify.sh: running target $target"
  case "$target" in
    go) run_go || OVERALL_RC=1 ;;
    c) run_c || OVERALL_RC=1 ;;
    cpp) run_cpp || OVERALL_RC=1 ;;
    rust) run_rust || OVERALL_RC=1 ;;
  esac
done

if [[ $PARTIAL -eq 0 ]]; then
  echo "tools/verify.sh: checking release and development version contracts"
  if bash "$REPO_ROOT/tools/test-versioning.sh" >"$LOG_DIR/versioning.log" 2>&1; then
    VERSIONING_STATUS=passed
  else
    VERSIONING_STATUS=failed
    OVERALL_RC=1
    echo "tools/verify.sh: version checks failed (see $LOG_DIR/versioning.log)" >&2
  fi
fi

# Mark non-selected implementations as not_run for the report.
for impl in "${IMPLEMENTATIONS[@]}"; do
  if ! target_selected "$impl"; then
    impl_meta "$impl" not_run not_requested "target not selected" 0
    : >"$CASE_DIR/$impl.tsv"
  fi
done

# Aggregate report via python3 when available; otherwise emit a minimal JSON document.
write_report() {
  if have_cmd python3; then
    python3 - "$REPO_ROOT" "$WORK_DIR" "$REPORT_PATH" "$CASE_LIST" "$PARTIAL" \
      "${TARGETS[*]}" "$VERSIONING_STATUS" "$CFX_VERSION" <<'PY'
import json
import sys
from pathlib import Path

repo_root, work_dir, report_path, case_list_path, partial_flag, targets_joined, versioning_status, cfx_version = sys.argv[1:9]
work = Path(work_dir)
case_dir = work / "cases"
implementations = ["go", "c", "cpp", "rust"]
targets = targets_joined.split()
partial = partial_flag == "1"

def read_text(path: Path) -> str:
    if not path.exists():
        return ""
    return path.read_text(encoding="utf-8", errors="replace").strip()

def load_cases(impl: str) -> dict:
    path = case_dir / f"{impl}.tsv"
    result = {}
    if not path.exists():
        return result
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        if not line.strip():
            continue
        parts = line.split("\t")
        if len(parts) != 2:
            continue
        result[parts[0]] = parts[1]
    return result

case_ids = [
    line.strip()
    for line in Path(case_list_path).read_text(encoding="utf-8").splitlines()
    if line.strip()
]

impl_reports = {}
impl_case_maps = {}
for impl in implementations:
    status = read_text(work / f"meta.{impl}.status") or "not_run"
    toolchain = read_text(work / f"meta.{impl}.toolchain") or "unknown"
    reason = read_text(work / f"meta.{impl}.reason")
    exit_code_text = read_text(work / f"meta.{impl}.exit_code") or "0"
    try:
        exit_code = int(exit_code_text)
    except ValueError:
        exit_code = 1
    commands_path = work / f"meta.{impl}.commands"
    commands = []
    if commands_path.exists():
        commands = [
            line for line in commands_path.read_text(encoding="utf-8").splitlines() if line.strip()
        ]
    cases = load_cases(impl)
    impl_case_maps[impl] = cases
    impl_reports[impl] = {
        "status": status,
        "toolchain": toolchain,
        "reason": reason,
        "exit_code": exit_code,
        "commands": commands,
        "case_count": sum(1 for case_id in case_ids if case_id in cases),
    }

cases_report = {}
failures = []
unexpected_skips = []
disagreements = []
for case_id in case_ids:
    entry = {}
    statuses = []
    for impl in implementations:
        impl_status = impl_reports[impl]["status"]
        if impl_status == "not_run":
            entry[impl] = "not_run"
            continue
        if impl_status == "unavailable":
            entry[impl] = "unavailable"
            continue
        case_status = impl_case_maps[impl].get(case_id)
        if case_status is None:
            if impl_status == "passed":
                case_status = "unexpected_skip"
                unexpected_skips.append({"case_id": case_id, "implementation": impl})
            else:
                case_status = "missing"
        entry[impl] = case_status
        if case_status in ("failed", "skipped", "unexpected_skip", "missing"):
            failures.append(
                {
                    "case_id": case_id,
                    "implementation": impl,
                    "status": case_status,
                }
            )
        if case_status in ("passed", "failed"):
            statuses.append((impl, case_status))
    cases_report[case_id] = entry
    unique = {status for _, status in statuses}
    if len(unique) > 1:
        disagreements.append(
            {
                "case_id": case_id,
                "outcomes": {impl: status for impl, status in statuses},
            }
        )

overall = "passed"
if versioning_status == "failed":
    overall = "failed"
if any(impl_reports[impl]["status"] == "unavailable" for impl in targets):
    overall = "failed"
if any(impl_reports[impl]["status"] == "failed" for impl in targets):
    overall = "failed"
if unexpected_skips or disagreements or any(
    f["status"] in ("failed", "skipped", "unexpected_skip", "missing") for f in failures
):
    overall = "failed"

report = {
    "schema_version": 1,
    "status": overall,
    "partial": partial,
    "repository_root": repo_root,
    "targets_requested": targets,
    "cfx_version": cfx_version,
    "versioning": {"status": versioning_status},
    "fixture_case_count": len(case_ids),
    "implementations": impl_reports,
    "cases": cases_report,
    "failures": failures,
    "unexpected_skips": unexpected_skips,
    "disagreements": disagreements,
}

Path(report_path).parent.mkdir(parents=True, exist_ok=True)
Path(report_path).write_text(json.dumps(report, indent=2, sort_keys=False) + "\n", encoding="utf-8")
print(f"tools/verify.sh: wrote report {report_path} status={overall}")
if overall != "passed":
    sys.exit(1)
PY
    return $?
  fi

  # Minimal fallback without python3. It still validates every required case
  # so missing reports cannot become silent skips.
  case_status() {
    local impl=$1
    local wanted=$2
    local reported status result=""
    if [[ ! -f "$CASE_DIR/$impl.tsv" ]]; then
      printf 'missing\n'
      return 0
    fi
    while IFS=$'\t' read -r reported status || [[ -n "$reported" ]]; do
      if [[ "$reported" == "$wanted" ]]; then
        result=$status
      fi
    done <"$CASE_DIR/$impl.tsv"
    if [[ -n "$result" ]]; then
      printf '%s\n' "$result"
    else
      printf 'missing\n'
    fi
  }

  all_cases_passed() {
    local impl=$1
    local case_id status
    while IFS= read -r case_id || [[ -n "$case_id" ]]; do
      [[ -n "$case_id" ]] || continue
      status=$(case_status "$impl" "$case_id")
      if [[ "$status" != "passed" ]]; then
        return 1
      fi
    done <"$CASE_LIST"
    return 0
  }

  cases_agree() {
    local case_id impl status reference=""
    while IFS= read -r case_id || [[ -n "$case_id" ]]; do
      [[ -n "$case_id" ]] || continue
      reference=""
      for impl in "${TARGETS[@]}"; do
        status=$(case_status "$impl" "$case_id")
        if [[ "$status" != "passed" && "$status" != "failed" ]]; then
          return 1
        fi
        if [[ -z "$reference" ]]; then
          reference=$status
        elif [[ "$status" != "$reference" ]]; then
          return 1
        fi
      done
    done <"$CASE_LIST"
    return 0
  }

  local overall=passed
  local disagreement=false
  local cases_complete=true
  if [[ "$VERSIONING_STATUS" == failed ]]; then
    overall=failed
  fi
  local impl st
  for impl in "${TARGETS[@]}"; do
    st=$(while IFS= read -r value; do printf '%s' "$value"; done <"$WORK_DIR/meta.$impl.status" 2>/dev/null || printf 'failed')
    if [[ "$st" != "passed" ]] || ! all_cases_passed "$impl"; then
      cases_complete=false
      overall=failed
    fi
  done
  if [[ "$cases_complete" == true ]] && ! cases_agree; then
    disagreement=true
    overall=failed
  fi
  mkdir -p "$(dirname -- "$REPORT_PATH")"
  {
    printf '{\n'
    printf '  "schema_version": 1,\n'
    printf '  "status": "%s",\n' "$overall"
    printf '  "cfx_version": "%s",\n' "$CFX_VERSION"
    printf '  "versioning": {"status": "%s"},\n' "$VERSIONING_STATUS"
    printf '  "partial": %s,\n' "$([[ $PARTIAL -eq 1 ]] && echo true || echo false)"
    printf '  "targets_requested": ['
    local first=1
    local t
    for t in "${TARGETS[@]}"; do
      if [[ $first -eq 1 ]]; then first=0; else printf ', '; fi
      printf '"%s"' "$t"
    done
    printf '],\n'
    printf '  "fixture_case_count": %s,\n' "$CASE_COUNT"
    printf '  "implementations": {\n'
    first=1
    for impl in "${IMPLEMENTATIONS[@]}"; do
      if [[ $first -eq 1 ]]; then first=0; else printf ',\n'; fi
      local st tc reason ec
      st=$(cat "$WORK_DIR/meta.$impl.status" 2>/dev/null || echo not_run)
      tc=$(cat "$WORK_DIR/meta.$impl.toolchain" 2>/dev/null || echo unknown)
      reason=$(cat "$WORK_DIR/meta.$impl.reason" 2>/dev/null || true)
      ec=$(cat "$WORK_DIR/meta.$impl.exit_code" 2>/dev/null || echo 0)
      reason=${reason//\\/\\\\}
      reason=${reason//\"/\\\"}
      printf '    "%s": {"status": "%s", "toolchain": "%s", "reason": "%s", "exit_code": %s}' \
        "$impl" "$st" "$tc" "$reason" "$ec"
    done
    printf '\n  },\n'
    if [[ "$disagreement" == true ]]; then
      printf '  "disagreements": [{"status": "present"}]\n'
    else
      printf '  "disagreements": []\n'
    fi
  } >"$REPORT_PATH"
  echo "tools/verify.sh: wrote report $REPORT_PATH status=$overall"
  [[ "$overall" == "passed" ]]
}

set +e
write_report
REPORT_RC=$?
set -e

if [[ $REPORT_RC -ne 0 ]]; then
  OVERALL_RC=1
fi

if [[ $OVERALL_RC -ne 0 ]]; then
  echo "tools/verify.sh: verification failed" >&2
  exit 1
fi

echo "tools/verify.sh: verification passed"
exit 0
