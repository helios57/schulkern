#!/bin/sh
# The part of ci/profile.sh that runs inside the toolchain container.
set -eu
cd "$(dirname "$0")/.."
ROOT=$(pwd)
OUT="$ROOT/ci/.out/profile"
rm -rf "$OUT"
mkdir -p "$OUT"

baseline=""
if [ "${1:-}" = "--write-baseline" ]; then
  baseline="--write-baseline"
  shift
fi

want=$(sha256sum package-lock.json | cut -d' ' -f1)
if [ "$(cat node_modules/.lock-sha 2>/dev/null)" != "$want" ]; then
  npm ci
  echo "$want" > node_modules/.lock-sha
fi

echo "profile: building the frontend and the release binary"
npm run --silent build -w frontend > /dev/null
node ci/bundle-size.mjs > "$OUT/bundle.txt"
(cd backend && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$OUT/schulkern" ./cmd/schulkern)

echo "profile: running the journey tests with profiling on (one worker, no race detector)"
(cd backend && go run ./tools/sqlprofile reset)
status=0
(cd e2e && SCHULKERN_PROFILE_DIR="$OUT" SCHULKERN_E2E_RACE=0 PLAYWRIGHT_JSON_OUTPUT_NAME="$OUT/playwright.json" \
  npx playwright test --project=core-only --workers=1 --reporter=list,json "$@") || status=$?

(cd backend && go run ./tools/sqlprofile report > "$OUT/sql.txt")

binary="$ROOT/e2e/.bin/schulkern-e2e"
go tool pprof -proto "$OUT"/pprof/*.cpu.pprof > "$OUT/cpu.pprof" 2>/dev/null
go tool pprof -top -nodecount=30 "$binary" "$OUT/cpu.pprof" > "$OUT/cpu.txt" 2>/dev/null
go tool pprof -proto -sample_index=alloc_space "$OUT"/pprof/*.allocs.pprof > "$OUT/allocs.pprof" 2>/dev/null
go tool pprof -top -nodecount=30 -sample_index=alloc_space "$binary" "$OUT/allocs.pprof" > "$OUT/allocs.txt" 2>/dev/null
go tool pprof -proto -sample_index=inuse_space "$OUT"/pprof/*.heap.pprof > "$OUT/heap.pprof" 2>/dev/null
go tool pprof -top -nodecount=30 -sample_index=inuse_space "$binary" "$OUT/heap.pprof" > "$OUT/heap.txt" 2>/dev/null

# Not through a pipe: a pipeline has the status of its last command, and a failing summary must fail.
node ci/profile-summary.mjs $baseline > "$OUT/summary.txt"
cat "$OUT/summary.txt"
echo "profile: details in ci/.out/profile/ (cpu.txt, allocs.txt, heap.txt, sql.txt, screens.tsv, traces/)"
exit $status
