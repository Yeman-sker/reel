#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

JSON_OUT=""
COMPARE_PATH=""
THRESHOLD="10"
FILTER=""
RUN_GOBENCH="0"

usage() {
  cat <<'EOF'
Usage: ./scripts/bench.sh [options]

Options:
  --json [PATH]       Write structured JSON baseline (default: bench-baseline.json)
  --compare OLD.json  Compare current run against OLD.json and fail on >threshold% regression
  --threshold PCT     Regression threshold percentage (default: 10)
  --filter SUBSTR     Run only benchmarks matching pipeline or name substring
  --gobench           Also run native Go testing.B microbenchmarks (-bench=. -benchmem)
  -h, --help          Show this help message
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --json)
      if [[ $# -ge 2 && "$2" != --* ]]; then
        JSON_OUT="$2"
        shift 2
      else
        JSON_OUT="bench-baseline.json"
        shift
      fi
      ;;
    --compare)
      [[ $# -ge 2 ]] || { echo "error: --compare requires a file path" >&2; exit 2; }
      COMPARE_PATH="$2"
      shift 2
      ;;
    --threshold)
      [[ $# -ge 2 ]] || { echo "error: --threshold requires a number" >&2; exit 2; }
      THRESHOLD="$2"
      shift 2
      ;;
    --filter)
      [[ $# -ge 2 ]] || { echo "error: --filter requires a pattern" >&2; exit 2; }
      FILTER="$2"
      shift 2
      ;;
    --gobench)
      RUN_GOBENCH="1"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

# Auto-resolve ../mygo when running inside an isolated git worktree (e.g. .cindy-worktrees/<name>).
TMP_GOWORK=""
cleanup() {
  if [[ -n "$TMP_GOWORK" && -f "$TMP_GOWORK" ]]; then
    rm -f "$TMP_GOWORK"
  fi
}
trap cleanup EXIT

if [[ ! -d "$ROOT_DIR/../mygo" ]]; then
  GIT_COMMON="$(git rev-parse --git-common-dir 2>/dev/null || true)"
  if [[ -n "$GIT_COMMON" ]]; then
    MAIN_REPO="$(cd "$GIT_COMMON/.." && pwd)"
    if [[ -d "$MAIN_REPO/../mygo" ]]; then
      MYGO_DIR="$(cd "$MAIN_REPO/../mygo" && pwd)"
      GO_VER="$(awk '/^go /{print $2; exit}' "$ROOT_DIR/go.mod")"
      TMP_GOWORK="$(mktemp /tmp/reel-bench-gowork.XXXXXX)"
      cat > "$TMP_GOWORK" <<EOF
go ${GO_VER:-1.24}

use $ROOT_DIR

replace github.com/egoist/mygo => $MYGO_DIR
EOF
      export GOWORK="$TMP_GOWORK"
    fi
  fi
fi

export REEL_BENCH_RUN=1
export REEL_BENCH_THRESHOLD="$THRESHOLD"
abs_path() {
  case "$1" in
    /*) printf '%s\n' "$1" ;;
    *)  printf '%s/%s\n' "$ROOT_DIR" "$1" ;;
  esac
}
if [[ -n "$JSON_OUT" ]]; then
  export REEL_BENCH_JSON="$(abs_path "$JSON_OUT")"
fi
if [[ -n "$COMPARE_PATH" ]]; then
  export REEL_BENCH_COMPARE="$(abs_path "$COMPARE_PATH")"
fi
if [[ -n "$FILTER" ]]; then
  export REEL_BENCH_FILTER="$FILTER"
fi

go test -v -count=1 -timeout=15m -run '^TestBenchmarkSuite$' ./internal/bench

if [[ "$RUN_GOBENCH" == "1" ]]; then
  echo ""
  echo "=== Native Go testing.B Benchmarks ==="
  go test -run='^$' -bench=. -benchmem -count=3 ./internal/bench
fi
