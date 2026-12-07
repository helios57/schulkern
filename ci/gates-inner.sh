#!/bin/sh
# Every gate (AGENTS.md §10). Runs inside the toolchain container; start it with ci/gates.sh.
# GATES_ONLY="gofmt go-test" runs only the named gates (a slice is done only after a full run).
set -u
cd "$(dirname "$0")/.."
ROOT=$(pwd)
OUT="$ROOT/ci/.out"
mkdir -p "$OUT"

failed=""
summary=""
started=$(date +%s)

gate() { # gate <name> <function>
  name=$1
  if [ -n "${GATES_ONLY:-}" ]; then
    case " $GATES_ONLY " in *" $name "*) ;; *) return 0 ;; esac
  fi
  printf '\n=== %s ===\n' "$name"
  t0=$(date +%s)
  if (set -e; cd "$ROOT"; "$2"); then
    result=ok
  else
    result=FAIL
    failed="$failed $name"
  fi
  summary="$summary$(printf '%-5s %-16s %4ss' "$result" "$name" "$(($(date +%s) - t0))")
"
}

# --- set-up -----------------------------------------------------------------------------------

install() {
  # node_modules lives in a named volume; reinstall only when the lockfile changed.
  want=$(sha256sum package-lock.json | cut -d' ' -f1)
  if [ "$(cat node_modules/.lock-sha 2>/dev/null)" != "$want" ]; then
    npm ci
    echo "$want" > node_modules/.lock-sha
  else
    echo "node_modules is current"
  fi
  node -e 'const [maj, min] = process.versions.node.split(".").map(Number); if (maj !== 24 || min < 15) { console.error("Node ^24.15 is required, this is " + process.version); process.exit(1) }'
  (cd backend && go mod download)
  (cd backend && go mod verify)
}

# --- static checks ------------------------------------------------------------------------------

gofmt_gate() {
  unformatted=$(gofmt -l backend tools)
  if [ -n "$unformatted" ]; then
    echo "not formatted with gofmt:"
    echo "$unformatted"
    return 1
  fi
  echo "gofmt: ok"
}

govet() {
  cd backend
  go vet ./...
  go vet -tags e2e ./...
  cp go.mod "$OUT/go.mod.before" && cp go.sum "$OUT/go.sum.before"
  go mod tidy
  cmp -s go.mod "$OUT/go.mod.before" && cmp -s go.sum "$OUT/go.sum.before" || { echo "go.mod or go.sum is not tidy (go mod tidy changed it)"; return 1; }
  echo "go vet: ok (with and without the e2e tag); go.mod is tidy"
}

eslint() {
  npm run --silent lint -w frontend
  npm run --silent lint -w e2e
  echo "eslint: ok (frontend, e2e)"
}

prettier() { npx prettier --check .; }

deps() {
  node ci/check-deps.mjs
  cd backend
  # wsgrpc lists quic-go and webtransport-go in its go.mod; they must never be linked (AGENTS.md §4).
  linked=$(go list -deps ./cmd/schulkern | grep -E 'quic-go|webtransport' || true)
  if [ -n "$linked" ]; then
    echo "the release binary links forbidden packages:"
    echo "$linked"
    return 1
  fi
  echo "deps: the release binary links no quic-go or webtransport package"
}

clock_gate() { node ci/check-now.mjs; }
styles() { node ci/check-styles.mjs; }
locales() { node ci/check-locales.mjs; }

skipguard() {
  cd backend
  go run ./tools/skipguard -scripts ../ci,../.github/workflows .
}

generated() {
  if ! find proto -name '*.proto' | grep -q .; then
    echo "generated: no .proto files yet (first package in slice K3); buf lint, buf breaking and the drift check start then"
    return 0
  fi
  (cd proto && ../node_modules/.bin/buf lint)
  sh ci/gen.sh
  if [ -n "$(git status --porcelain -- backend/internal/gen frontend/src/gen)" ]; then
    echo "generated code differs from proto/ (run: ci/dev.sh npm run gen, and commit the result):"
    git status --porcelain -- backend/internal/gen frontend/src/gen
    return 1
  fi
  # buf breaking compares with the last production tag (AGENTS.md §10).
  tag=$(git tag --list 'v[0-9]*' --sort=-v:refname | head -n 1)
  if [ -n "$tag" ]; then
    (cd proto && ../node_modules/.bin/buf breaking --against "../.git#tag=$tag,subdir=proto")
  else
    echo "generated: buf breaking skipped, no production tag exists yet"
  fi
}

# --- build and tests ----------------------------------------------------------------------------

frontend_build() {
  npm run --silent build -w frontend
  node ci/bundle-size.mjs | tee "$OUT/bundle.txt"
}

go_test() {
  cd backend
  # -race needs cgo (the toolchain image has gcc). The e2e tag adds the tests of the test build.
  CGO_ENABLED=1 go test -race -tags e2e -count=1 -covermode=atomic -coverprofile="$OUT/cover.out" ./...
  node ../ci/check-coverage.mjs "$OUT/cover.out"
}

vitest() { npm test --silent -w frontend; }

release_binary() {
  cd backend
  CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$OUT/schulkern" ./cmd/schulkern
  size=$(wc -c < "$OUT/schulkern")
  limit=$(node -p 'require("../ci/budgets.json").binaryBytes')
  echo "release binary: $size bytes ($((size / 1048576)) MB), static, limit $limit bytes" | tee "$OUT/binary.txt"
  [ "$size" -lt "$limit" ] || { echo "the release binary is too large"; return 1; }

  # The test build never ships (ADR-11): it needs its build tag, and nothing of it is in the release.
  if go build -o /dev/null ./cmd/schulkern-e2e 2>/dev/null; then
    echo "cmd/schulkern-e2e builds without the e2e tag"
    return 1
  fi
  if go list -deps ./cmd/schulkern | grep -E 'schulkern-e2e|internal/testfx|^net/http/pprof$|^runtime/pprof$'; then
    echo "the release binary links the test build, the test fixtures or profiling"
    return 1
  fi
  if grep -a -c -E 'SCHULKERN_E2E_NOW|SCHULKERN_TEST_DB_URL' "$OUT/schulkern" >/dev/null; then
    echo "the release binary holds strings of the test build"
    return 1
  fi
  echo "release binary: no test build, no test fixtures, no control listener, no pprof"
  echo "image check (no schulkern-e2e in the image) starts with deploy/Dockerfile in slice K8"
}

journeys() {
  node ci/steps.mjs check
  # The test build is compiled with -race (fixtures/global-setup.ts); a race report in a server's
  # output fails its test (fixtures/harness.ts).
  (cd e2e && npx playwright test)
  echo "journeys: ran against schulkern-e2e built with the race detector; no data race reported"
}

# --- supply chain -------------------------------------------------------------------------------

gitleaks() {
  # The working tree (also files not committed yet) and the history.
  go -C tools tool gitleaks dir "$ROOT" --config "$ROOT/.gitleaks.toml" --no-banner --redact
  go -C tools tool gitleaks git "$ROOT" --config "$ROOT/.gitleaks.toml" --no-banner --redact
}

govulncheck() {
  cd backend
  go -C ../tools tool govulncheck -C "$ROOT/backend" -tags e2e ./...
}

npm_audit() { npm audit --omit=dev --audit-level=low; }

gate install install
gate gofmt gofmt_gate
gate go-vet govet
gate eslint eslint
gate prettier prettier
gate deps deps
gate no-now clock_gate
gate colour-literals styles
gate locale-parity locales
gate skipguard skipguard
gate generated generated
gate frontend-build frontend_build
gate go-test go_test
gate vitest vitest
gate release-binary release_binary
gate journeys journeys
gate gitleaks gitleaks
gate govulncheck govulncheck
gate npm-audit npm_audit

printf '\n=== summary ===\n%s' "$summary"
echo "not yet in this script: import-graph (slice K7), log scanner and image check (slice K8)"
[ -f "$OUT/bundle.txt" ] && cat "$OUT/bundle.txt"
[ -f "$OUT/binary.txt" ] && cat "$OUT/binary.txt"
echo "total $(($(date +%s) - started))s"
if [ -n "$failed" ]; then
  echo "GATES FAILED:$failed"
  exit 1
fi
if [ -n "${GATES_ONLY:-}" ]; then
  echo "GATES OK (only: $GATES_ONLY)"
else
  echo "ALL GATES OK"
fi
