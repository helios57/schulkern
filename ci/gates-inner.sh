#!/bin/sh
# Every gate (AGENTS.md §10). Runs inside the toolchain container; start it with ci/gates.sh.
# GATES_ONLY="gofmt go-test" runs only the named gates (a slice is done only after a full run);
# GATES_EXCEPT="go-test journeys" runs all others.
# SCHULKERN_E2E_SHARD=i/N runs only the i-th of N parts of the journey suite and keeps its results
# as a blob report ($OUT/blob/report-i.zip) instead of judging them; the gate journeys-report then
# merges the reports of all N parts ($OUT/shards/blob, with SCHULKERN_E2E_SHARDS=N) and the go test
# reports of all M parts of the Go tests ($OUT/shards/go/go-test-j.json, SCHULKERN_GO_SHARD=j/M while
# testing, SCHULKERN_GO_SHARDS=M while merging) and judges them with the same step gate as an
# unsharded run.
# The CI workflow runs the gates this way in parallel jobs (.github/workflows/gates.yml).
#
# Rules for a gate function (the runner's self-test and ci/selftest.sh hold them up):
#   - it runs under `set -e`: every command's failure fails the gate, not only the last one's;
#   - no pipeline whose left side is the judged command (`check | tee`): a pipeline has the status
#     of its last command. Write to a file and print the file;
#   - no `judged-command || true`, and no judged command inside `if`, `&&` or `||` unless that
#     status is exactly what is tested.
set -u
cd "$(dirname "$0")/.."
ROOT=$(pwd)
# The privacy gate's denylist (ci/gates.sh) is confidential: kept in a shell variable that no other
# gate's process inherits, and handed to the privacy check alone.
privacy_denylist=${SCHULKERN_PRIVACY_DENYLIST:-}
unset SCHULKERN_PRIVACY_DENYLIST
OUT="$ROOT/ci/.out"
mkdir -p "$OUT"
# The build cache all working copies share must not fill the disk; what cannot be removed judges nothing.
sh ci/trim-go-cache.sh || echo "go cache: not trimmed"
# Reports and measurements of an earlier run must not vouch for this one (the step gate reads the
# reports, the summary prints the sizes).
rm -rf "$OUT/server-logs" "$OUT/blob" "$OUT/beside"
mkdir "$OUT/beside"
rm -f "$OUT/go-test.json" "$OUT"/go-test-*.json "$OUT/playwright.json" "$OUT/playwright-list.json" "$OUT/vitest.json" "$OUT/steps.txt" "$OUT/bundle.txt" "$OUT/binary.txt"

# Every gate. GATES_ONLY and GATES_EXCEPT may name only these.
GATES="install db-sweep selftest gofmt go-vet eslint prettier deps no-now colour-literals locale-parity skipguard import-graph generated migrations frontend-build go-test vitest release-binary journeys journeys-report log-scan gitleaks privacy govulncheck npm-audit"
# Run only when GATES_ONLY names them: journeys-report judges the parts of a sharded journey run,
# which an unsharded run (the gate journeys) judges itself.
NAMED_ONLY="journeys-report"
for name in ${GATES_ONLY:-} ${GATES_EXCEPT:-}; do
  case " $GATES " in
    *" $name "*) ;;
    *)
      echo "gates: GATES_ONLY or GATES_EXCEPT names the unknown gate \"$name\"; nothing was judged. The gates are: $GATES"
      exit 2
      ;;
  esac
done
if [ -n "${GATES_ONLY:-}" ] && [ -n "${GATES_EXCEPT:-}" ]; then
  echo "gates: GATES_ONLY and GATES_EXCEPT exclude each other; nothing was judged"
  exit 2
fi
# i/N with 1 <= i <= N; anything else would run a part of the suite nobody merges.
shard=${SCHULKERN_E2E_SHARD:-}
if [ -n "$shard" ]; then
  shard_i=${shard%%/*}
  shard_n=${shard#*/}
  case "$shard" in
    */*/* | /* | */ | *[!0-9/]* | 0* | */0*) shard_i="" ;;
    */*) ;;
    *) shard_i="" ;;
  esac
  if [ -z "$shard_i" ] || [ "$shard_i" -gt "$shard_n" ]; then
    echo "gates: SCHULKERN_E2E_SHARD=\"$shard\" is not i/N with 1 <= i <= N; nothing was judged"
    exit 2
  fi
fi
# The same for the Go tests: SCHULKERN_GO_SHARD=i/N runs part i of N (gate go-test).
go_shard=${SCHULKERN_GO_SHARD:-}
if [ -n "$go_shard" ]; then
  go_shard_i=${go_shard%%/*}
  go_shard_n=${go_shard#*/}
  case "$go_shard" in
    */*/* | /* | */ | *[!0-9/]* | 0* | */0*) go_shard_i="" ;;
    */*) ;;
    *) go_shard_i="" ;;
  esac
  if [ -z "$go_shard_i" ] || [ "$go_shard_i" -gt "$go_shard_n" ]; then
    echo "gates: SCHULKERN_GO_SHARD=\"$go_shard\" is not i/N with 1 <= i <= N; nothing was judged"
    exit 2
  fi
fi

# The name of every database clone of this run starts with this ID (internal/testfx), so the run
# can prove after its tests that it left none behind, also next to another run on the same PostgreSQL.
SCHULKERN_TEST_RUN_ID=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
export SCHULKERN_TEST_RUN_ID

failed=""
summary=""
started=$(date +%s)

# Runs a gate function in a subshell with `set -e` and leaves its status in gate_rc. The subshell is
# a plain command, never the condition of `if`, `&&` or `||`: there the shell ignores `set -e` and
# only the last command of the function would count.
run_gate() {
  (
    set -e
    cd "$ROOT"
    "$1"
  )
  gate_rc=$?
}

# The runner proves itself first: a gate whose first command fails must fail.
runner_selftest_gate() {
  false
  true
}
run_gate runner_selftest_gate
if [ "$gate_rc" -eq 0 ]; then
  echo "gates: the runner reports a failing gate as ok (set -e is not in effect); nothing was judged"
  exit 2
fi
run_gate true
if [ "$gate_rc" -ne 0 ]; then
  echo "gates: the runner reports a passing gate as failed; nothing was judged"
  exit 2
fi

chosen() { # chosen <name>: whether this run judges the gate
  case " $GATES " in
    *" $1 "*) ;;
    *)
      echo "gates: the gate \"$1\" is missing from the list GATES in ci/gates-inner.sh"
      exit 2
      ;;
  esac
  if [ -n "${GATES_ONLY:-}" ]; then
    case " $GATES_ONLY " in *" $1 "*) return 0 ;; *) return 1 ;; esac
  fi
  case " $NAMED_ONLY ${GATES_EXCEPT:-} " in *" $1 "*) return 1 ;; *) return 0 ;; esac
}

judged() { # judged <name> <exit code> <seconds>
  if [ "$2" -eq 0 ]; then
    result=ok
  else
    result=FAIL
    failed="$failed $1"
  fi
  summary="$summary$(printf '%-5s %-16s %4ss' "$result" "$1" "$3")
"
}

gate() { # gate <name> <function>
  chosen "$1" || return 0
  printf '\n=== %s ===\n' "$1"
  t0=$(date +%s)
  run_gate "$2"
  judged "$1" "$gate_rc" "$(($(date +%s) - t0))"
}

# beside <name> <function>: a gate that only reads the tree and needs no database runs next to others of its kind, one for every four
# processor threads and at least two; besides_judged waits for them and prints and judges each as gate does. A gate that leaves no result
# (its shell was killed) has failed.
besides=""
places=$(($(nproc) / 4))
[ "$places" -ge 2 ] || places=2
# A pipe that holds a line for every free place; not under $OUT, which may be a mount without pipes.
pipe=$(mktemp -u)
mkfifo "$pipe" && exec 9<> "$pipe" && rm "$pipe" || exit 2
while [ "$places" -gt 0 ]; do
  echo >&9
  places=$((places - 1))
done
beside() {
  chosen "$1" || return 0
  read -r _ <&9
  (
    trap 'echo >&9' EXIT
    t0=$(date +%s)
    run_gate "$2"
    echo "$gate_rc $(($(date +%s) - t0))" > "$OUT/beside/$1.result"
  ) > "$OUT/beside/$1.txt" 2>&1 &
  besides="$besides $1"
}
besides_judged() {
  wait
  for name in $besides; do
    printf '\n=== %s ===\n' "$name"
    cat "$OUT/beside/$name.txt"
    rc=1 seconds=0
    read -r rc seconds < "$OUT/beside/$name.result" || echo "gates: the gate \"$name\" ended without a result"
    judged "$name" "${rc:-1}" "${seconds:-0}"
  done
}

# --- set-up -----------------------------------------------------------------------------------

install() {
  # node_modules lives in a named volume; reinstalled when the lockfile or a package.json changed.
  sh ci/npm-install.sh
  node -e 'const [maj, min] = process.versions.node.split(".").map(Number); if (maj !== 24 || min < 15) { console.error("Node ^24.15 is required, this is " + process.version); process.exit(1) }'
  cd backend
  go mod download
  go mod verify
}

# What a killed run left behind: per-test clones and outdated fixture templates, when they have no
# session and are older than a few minutes (another run on this machine keeps its own). Always runs
# (also with GATES_ONLY, except alone with journeys-report), before any test opens a database.
db_sweep() {
  cd backend
  go run ./tools/dbsweep
}

# After a test gate: every test and every test server has dropped its clone (the clones of this
# run carry SCHULKERN_TEST_RUN_ID in their names).
no_leftover_databases() {
  (cd "$ROOT/backend" && go run ./tools/dbsweep -leftover)
}

# First command of every gate that reads git. A git that fails (not a repository; a worktree whose
# git directory is not mounted, see ci/compose.sh) must fail the gate: `[ -n "$(git status …)" ]`
# and `git tag | head` read a failure as "nothing changed" and "no tag".
need_git() {
  git rev-parse --git-dir > /dev/null
  git rev-parse --verify --quiet HEAD > /dev/null
}

# The gates prove themselves: planted violations in a copy of the tree must fail (ci/selftest.sh).
selftest() { sh ci/selftest.sh; }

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
  # Prints the diff and fails when go.mod or go.sum would change; it never writes them.
  go mod tidy -diff
  echo "go vet: ok (with and without the e2e tag); go.mod and go.sum are tidy"
}

eslint() {
  npm run --silent lint -w frontend
  npm run --silent lint -w e2e
  echo "eslint: ok (frontend, e2e)"
}

prettier() { npx prettier --check .; }

# What is declared (go.mod, package.json, angular.json). What the release binary links is judged
# in release-binary, what the bundle holds in frontend-build.
deps() { node ci/check-deps.mjs; }

clock_gate() { node ci/check-now.mjs; }
styles() {
  node ci/check-styles.mjs
  npm run --silent check:sheets -w frontend
  npm run --silent check:lists -w frontend
  npm run --silent check:starts -w frontend
}
locales() {
  node ci/check-locales.mjs
  node ci/check-template-text.mjs
}

skipguard() {
  cd backend
  go run ./tools/skipguard .
}

# ADR-24: a feature (internal/domain/<feature>) imports only core and the shared libraries, never
# another feature; core never imports a feature (backend/tools/importgraph).
import_graph() {
  cd backend
  go run ./tools/importgraph .
}

generated() {
  # The stylesheets ported from design/project/sk.css: what is on disk must be what the script
  # writes, so neither a stale port nor a hand edit of tokens.css or sk.css passes.
  node frontend/scripts/port-sk-css.mjs --check

  if ! find proto -name '*.proto' | grep -q .; then
    echo "generated: no .proto files yet (first package in slice K3); buf lint, buf breaking and the drift check start then"
    return 0
  fi
  need_git
  (cd proto && ../node_modules/.bin/buf lint)
  sh ci/gen.sh
  # Into files, as plain commands: a failing git fails the gate.
  git status --porcelain -- backend/internal/gen frontend/src/gen backend/internal/apidocs > "$OUT/generated-drift.txt"
  if [ -s "$OUT/generated-drift.txt" ]; then
    echo "generated code differs from proto/ (run: ci/dev.sh npm run gen, and commit the result):"
    cat "$OUT/generated-drift.txt"
    return 1
  fi
  # buf breaking compares with the last production tag (AGENTS.md §10).
  git tag --list 'v[0-9]*' --sort=-v:refname > "$OUT/tags.txt"
  tag=$(head -n 1 "$OUT/tags.txt")
  if [ -n "$tag" ]; then
    # The git directory as git names it: /work/.git in a checkout, the mounted common directory in
    # a git worktree, where .git is a file (ci/compose.sh) that buf cannot read. format=git,
    # because buf knows a git directory by the ending ".git", which the mounted one does not have.
    git_dir=$(git rev-parse --path-format=absolute --git-common-dir)
    (cd proto && ../node_modules/.bin/buf breaking --against "$git_dir#format=git,tag=$tag,subdir=proto")
  else
    echo "generated: buf breaking skipped, no production tag exists yet"
  fi
}

# A migration that the last rolled-out tag holds never changes (AGENTS.md §10).
migrations() {
  need_git
  sh ci/check-migrations.sh
}

# --- build and tests ----------------------------------------------------------------------------

frontend_build() {
  # ng build type-checks the templates, so an unknown i18n key fails here (core/i18n/keys.ts).
  npm run --silent build -w frontend
  # What is shipped, not only what is declared: every package in the bundle is on the allowed list.
  node ci/check-deps.mjs --bundle
  node ci/bundle-size.mjs > "$OUT/bundle.txt"
  node ci/start-files.mjs >> "$OUT/bundle.txt"
  cat "$OUT/bundle.txt"
}

go_test() {
  cd backend
  # -race needs cgo (the toolchain image has gcc). The e2e tag adds the tests of the test build.
  # The JSON events feed the step gate; go-test-report.mjs prints them the way go test would.
  # SCHULKERN_GO_SHARD=i/N runs only the packages that ci/shard-plan.mjs gives part i (balanced by
  # their recorded durations); the report is kept as go-test-i.json, and the gate journeys-report
  # merges the reports of all N parts. Every package of `go list` is in exactly one part.
  report="$OUT/go-test.json"
  set -- ./...
  if [ -n "$go_shard" ]; then
    go list -tags e2e ./... > "$OUT/go-packages.txt"
    sed -e 's|^github.com/helios57/schulkern/backend$|.|' -e 's|^github.com/helios57/schulkern/backend/||' "$OUT/go-packages.txt" > "$OUT/go-packages-rel.txt"
    node ../ci/shard-plan.mjs go "$go_shard" < "$OUT/go-packages-rel.txt" > "$OUT/go-shard-packages.txt"
    set -- $(sed 's|^|./|' "$OUT/go-shard-packages.txt")
    report="$OUT/go-test-$go_shard_i.json"
    echo "go-test: part $go_shard runs $# of $(wc -l < "$OUT/go-packages.txt") packages"
  fi
  # At most 8 tests of a package at a time: every one opens connections of its own, and go test's default
  # (one per core) goes past PostgreSQL's max_connections (deploy/compose.yaml) on a machine with many cores.
  # A smaller machine, as the CI runner with 4 cores, keeps its own number.
  parallel=$(nproc)
  [ "$parallel" -le 8 ] || parallel=8
  rc=0
  CGO_ENABLED=1 go test -json -race -tags e2e -count=1 -parallel "$parallel" -covermode=atomic -coverprofile="$OUT/cover.out" "$@" > "$report" || rc=$?
  # Fails on a failed test and on a skipped one: the gates have PostgreSQL, so nothing may skip.
  node ../ci/go-test-report.mjs "$report"
  [ "$rc" -eq 0 ] || { echo "go test failed (exit $rc)"; return 1; }
  node ../ci/check-coverage.mjs "$OUT/cover.out"
  no_leftover_databases
}

vitest() {
  # The JSON reporter writes ci/.out/vitest.json (frontend/angular.json); the report check fails on
  # a skipped or todo test, which Vitest itself counts as success.
  npm test --silent -w frontend
  node ci/vitest-report.mjs "$OUT/vitest.json"
}

release_binary() {
  cd backend
  sh "$ROOT/ci/release-build.sh" "$OUT"
  size=$(wc -c < "$OUT/schulkern")
  limit=$(node -p 'require("../ci/budgets.json").binaryBytes')
  echo "release binary: $size bytes ($((size / 1048576)) MB), static, limit $limit bytes" > "$OUT/binary.txt"
  cat "$OUT/binary.txt"
  [ "$size" -lt "$limit" ] || { echo "the release binary is too large"; return 1; }

  # The test build never ships (ADR-11): it needs its build tag, and nothing of it is in the release.
  if go build -o /dev/null ./cmd/schulkern-e2e > "$OUT/e2e-without-tag.txt" 2>&1; then
    echo "cmd/schulkern-e2e builds without the e2e tag"
    return 1
  fi
  if ! grep -q 'build constraints exclude all Go files' "$OUT/e2e-without-tag.txt"; then
    echo "cmd/schulkern-e2e does not build without the e2e tag, but not because of its build constraint:"
    cat "$OUT/e2e-without-tag.txt"
    return 1
  fi
  go list -tags grpcnotrace -deps ./cmd/schulkern > "$OUT/release-deps.txt"
  [ -s "$OUT/release-deps.txt" ] || { echo "release binary: not measured: go list named no package"; return 1; }
  if grep -E 'schulkern-e2e|internal/testfx|internal/clock/clocktest|^net/http/pprof$' "$OUT/release-deps.txt"; then
    echo "the release binary links the test build, the test fixtures, the settable clock or profiling (above)"
    return 1
  fi
  # A program that links text/template keeps every exported method of every type (a template may call it by name): 5 MB.
  sh "$ROOT/ci/check-release-templates.sh"
  # The API documents are in it packed, not as text (3 MB), and read back as the tests of the text expect.
  sh "$ROOT/ci/check-release-build.sh" "$OUT/schulkern"
  node "$ROOT/ci/check-packed-migrations.mjs" "$OUT"
  CGO_ENABLED=1 go test -race -count=1 -overlay "$OUT/release-overlay.json" ./internal/apidocs
  # runtime/pprof comes with google.golang.org/grpc (which wsgrpc and the generated services need;
  # it sets goroutine labels, it serves nothing). No other package may import it: profiling is the
  # test build's (AGENTS.md §10).
  go list -tags grpcnotrace -deps -f '{{.ImportPath}}{{range .Imports}} {{.}}{{end}}' ./cmd/schulkern > "$OUT/release-imports.txt"
  [ -s "$OUT/release-imports.txt" ] || { echo "release binary: not measured: go list named no import"; return 1; }
  if grep -E ' runtime/pprof( |$)' "$OUT/release-imports.txt" | grep -v '^google\.golang\.org/grpc '; then
    echo "the release binary has a package that imports runtime/pprof (above); only google.golang.org/grpc may"
    return 1
  fi
  # wsgrpc lists quic-go and webtransport-go in its go.mod; they must never be linked (AGENTS.md §4).
  if grep -E 'quic-go|webtransport' "$OUT/release-deps.txt"; then
    echo "the release binary links the forbidden packages above"
    return 1
  fi
  if grep -a -q -E 'SCHULKERN_E2E_NOW|SCHULKERN_TEST_DB_URL|SCHULKERN_TEST_SMTP_ADDR' "$OUT/schulkern"; then
    echo "the release binary holds strings of the test build"
    return 1
  fi
  # One listening socket, in the sources (internal/ and cmd/schulkern) ...
  sh "$ROOT/ci/check-listeners.sh"
  echo "release binary: no test build, no test fixtures, no settable clock, no control listener, no pprof, no quic-go or webtransport ($(wc -l < "$OUT/release-deps.txt") packages linked)"
  # ... and in the running binary: started the way an installation starts it, on a database clone.
  go run ./tools/releasecheck "$OUT/schulkern" "$(node -p 'require("../ci/budgets.json").idleRssBytes')" ../e2e/features.txt
  echo "the image itself (deploy/Dockerfile) is judged by the gate \"image\" of ci/gates.sh, on the host"
}

journeys() {
  node ci/steps.mjs check
  # The test build is compiled with -race (fixtures/global-setup.ts); a race report in a server's
  # output fails its test (fixtures/harness.ts).
  cd e2e
  if [ -n "$shard" ]; then
    # One part of the suite: the spec files that ci/shard-plan.mjs gives this part, balanced by
    # their recorded durations (ci/shard-durations.json; Playwright's --shard balances only by
    # count). The setup project runs in every part. The results go into a blob report that the gate
    # journeys-report merges with the other parts' (e2e/playwright.config.ts); it fails when a
    # collected test is missing from the merged report, so a wrong plan cannot hide a test.
    find smoke journeys -name '*.spec.ts' > "$OUT/spec-files.txt"
    node ../ci/shard-plan.mjs journeys "$shard" < "$OUT/spec-files.txt" > "$OUT/shard-files.txt"
    # One anchored pattern per file (Playwright reads a /…/ argument as a regular expression on the
    # path), so a file never also selects another whose name ends the same way.
    sed -e 's/[.]/\\./g' -e 's|^|/(^\|/)|' -e 's|$|$/|' "$OUT/shard-files.txt" > "$OUT/shard-filters.txt"
    # Only the part with the specs of the demo builds the demo templates (ci/shard-plan.mjs keeps them together).
    demo=0
    if [ -n "$(xargs grep -lE '\bdemo: true' < "$OUT/shard-files.txt" || true)" ]; then demo=1; fi
    # The paths hold no blanks: one argument per line.
    SCHULKERN_E2E_DEMO_TEMPLATES=$demo PLAYWRIGHT_BLOB_OUTPUT_FILE="$OUT/blob/report-$shard_i.zip" npx playwright test $(cat "$OUT/shard-filters.txt")
  else
    PLAYWRIGHT_JSON_OUTPUT_NAME="$OUT/playwright.json" npx playwright test
  fi
  cd ..
  echo "journeys: ran against schulkern-e2e built with the race detector; no data race reported"
  no_leftover_databases
  if [ -n "$shard" ]; then
    [ -s "$OUT/blob/report-$shard_i.zip" ] || { echo "journeys: shard $shard wrote no blob report"; return 1; }
    echo "journeys: shard $shard ran; the gate journeys-report judges the results of all shards together"
    return 0
  fi
  judge_journeys
}

# The step gate on the results: every test the suite holds is in the report (a part that did not
# report fails here), every test of the report passed (only a tagged test.fixme of a slice that is
# not finished may be skipped), and every step of a finished slice has a test that ran and passed.
judge_journeys() {
  # The suite as Playwright collects it, every test in every project, without running it.
  (cd e2e && PLAYWRIGHT_JSON_OUTPUT_FILE="$OUT/playwright-list.json" npx --no-install playwright test --list --reporter=json > /dev/null)
  rc=0
  node ci/steps.mjs check --playwright="$OUT/playwright.json" --playwright-list="$OUT/playwright-list.json" --go="$OUT/go-test.json" > "$OUT/steps.txt" 2>&1 || rc=$?
  if [ "$rc" -ne 0 ]; then
    cat "$OUT/steps.txt"
    return 1
  fi
  tail -n 1 "$OUT/steps.txt"
}

# The last job of the CI workflow: the blob reports of the N journey shards and the go test reports
# of the M Go test jobs (downloaded into $OUT/shards) are merged and judged like one unsharded run.
journeys_report() {
  in="$OUT/shards"
  shards=${SCHULKERN_E2E_SHARDS:-}
  case "$shards" in
    '' | *[!0-9]* | 0*)
      echo "journeys-report: SCHULKERN_E2E_SHARDS must name the number of journey shards; nothing was judged"
      return 1
      ;;
  esac
  go_shards=${SCHULKERN_GO_SHARDS:-}
  case "$go_shards" in
    '' | *[!0-9]* | 0*)
      echo "journeys-report: SCHULKERN_GO_SHARDS must name the number of Go test parts; nothing was judged"
      return 1
      ;;
  esac
  i=1
  while [ "$i" -le "$go_shards" ]; do
    [ -s "$in/go/go-test-$i.json" ] || { echo "journeys-report: the go test report of part $i/$go_shards is missing; nothing was judged"; return 1; }
    i=$((i + 1))
  done
  ls "$in/go" > "$OUT/go-files.txt"
  if [ "$(wc -l < "$OUT/go-files.txt")" -ne "$go_shards" ]; then
    echo "journeys-report: $in/go holds other files than go-test-1.json … go-test-$go_shards.json:"
    cat "$OUT/go-files.txt"
    return 1
  fi
  i=1
  while [ "$i" -le "$shards" ]; do
    [ -s "$in/blob/report-$i.zip" ] || { echo "journeys-report: the report of shard $i/$shards is missing; nothing was judged"; return 1; }
    i=$((i + 1))
  done
  ls "$in/blob" > "$OUT/blob-files.txt"
  if [ "$(wc -l < "$OUT/blob-files.txt")" -ne "$shards" ]; then
    echo "journeys-report: $in/blob holds other files than report-1.zip … report-$shards.zip:"
    cat "$OUT/blob-files.txt"
    return 1
  fi
  i=1
  : > "$OUT/go-test.json"
  while [ "$i" -le "$go_shards" ]; do
    cat "$in/go/go-test-$i.json" >> "$OUT/go-test.json"
    i=$((i + 1))
  done
  # Every package of the module ran in one of the parts, exactly once.
  (cd backend && go list -tags e2e ./...) > "$OUT/go-packages.txt"
  node ci/shard-plan.mjs check-go "$OUT/go-test.json" < "$OUT/go-packages.txt"
  (cd e2e && PLAYWRIGHT_JSON_OUTPUT_FILE="$OUT/playwright.json" npx --no-install playwright merge-reports --reporter=json "$in/blob" > /dev/null)
  echo "journeys-report: merged the reports of $shards shards"
  judge_journeys
}

# Every server of the journey suite keeps its output there (e2e/fixtures/harness.ts); the log
# scanner reads it: no token, address, name or password in any line (AGENTS.md §5).
SCHULKERN_SERVER_LOG_DIR="$OUT/server-logs"
export SCHULKERN_SERVER_LOG_DIR
log_scan() { node ci/scan-logs.mjs "$OUT/server-logs"; }

# --- supply chain -------------------------------------------------------------------------------

gitleaks() {
  need_git
  sh ci/check-gitleaks-paths.sh
  # The working tree (also files not committed yet) and the history.
  go -C tools tool gitleaks dir "$ROOT" --config "$ROOT/.gitleaks.toml" --no-banner --no-color --redact
  # gitleaks reports "0 commits scanned" and exits 0 when its `git log` fails, so the count is judged.
  rc=0
  go -C tools tool gitleaks git "$ROOT" --config "$ROOT/.gitleaks.toml" --no-banner --no-color --redact > "$OUT/gitleaks-git.txt" 2>&1 || rc=$?
  cat "$OUT/gitleaks-git.txt"
  [ "$rc" -eq 0 ] || return 1
  commits=$(sed -n 's/.* \([0-9][0-9]*\) commits scanned.*/\1/p' "$OUT/gitleaks-git.txt" | head -n 1)
  if [ "${commits:-0}" -lt 1 ]; then
    echo "gitleaks: not measured: the scan of the history read no commit"
    return 1
  fi
  echo "gitleaks: the working tree and $commits commits scanned"
}

# No confidential term in the tracked files, the commit messages or the unpushed authors
# (ci/check-privacy.mjs). The denylist comes from outside the repository: ci/gates.sh passes
# SCHULKERN_PRIVACY_DENYLIST (CI: the secret; locally read from ~/.config/schulkern/). With CI=true
# a missing list fails the gate.
privacy() {
  need_git
  SCHULKERN_PRIVACY_DENYLIST=$privacy_denylist node ci/check-privacy.mjs
}

govulncheck() {
  cd backend
  go -C ../tools tool govulncheck -C "$ROOT/backend" -tags e2e ./...
}

npm_audit() { npm audit --omit=dev --audit-level=low; }

gate install install
# A full run judges the counts and the tags first: what is wrong there would fail only after the long gates.
if [ -z "${GATES_ONLY:-}${GATES_EXCEPT:-}" ]; then
  printf '\n=== steps ===\n'
  if ! node ci/steps.mjs check > "$OUT/steps-first.txt" 2>&1; then
    grep -v 'open in milestone' "$OUT/steps-first.txt"
    echo "gates: stopped before the long gates: the step gate is red (ci/steps.mjs check); no other gate was judged"
    exit 1
  fi
fi
# always, whatever GATES_ONLY says; only the CI job that merges the reports of the parts opens no database and has none to sweep
if [ "${GATES_ONLY:-}" != "install journeys-report" ]; then
  printf '\n=== db-sweep ===\n'
  run_gate db_sweep
  if [ "$gate_rc" -ne 0 ]; then
    failed="$failed db-sweep"
    summary="${summary}FAIL  db-sweep
"
  fi
fi
# The longest first, so that none of them runs alone at the end.
beside selftest selftest
beside gitleaks gitleaks
beside privacy privacy
beside eslint eslint
beside vitest vitest
beside prettier prettier
beside govulncheck govulncheck
beside go-vet govet
beside colour-literals styles
beside gofmt gofmt_gate
beside deps deps
beside no-now clock_gate
beside locale-parity locales
beside skipguard skipguard
beside import-graph import_graph
beside npm-audit npm_audit
besides_judged
gate generated generated
gate migrations migrations
gate frontend-build frontend_build
gate go-test go_test
gate release-binary release_binary
gate journeys journeys
gate journeys-report journeys_report
gate log-scan log_scan

printf '\n=== summary ===\n%s' "$summary"
[ -f "$OUT/bundle.txt" ] && cat "$OUT/bundle.txt"
[ -f "$OUT/binary.txt" ] && cat "$OUT/binary.txt"
echo "total $(($(date +%s) - started))s"
if [ -n "$failed" ]; then
  echo "GATES FAILED:$failed"
  exit 1
fi
if [ -n "${GATES_ONLY:-}" ]; then
  echo "GATES OK (only: $GATES_ONLY${shard:+, journey shard $shard})"
elif [ -n "${GATES_EXCEPT:-}" ]; then
  echo "GATES OK (except: $GATES_EXCEPT${shard:+, journey shard $shard})"
elif [ -n "$shard" ]; then
  echo "GATES OK (journey shard $shard only)"
else
  echo "ALL GATES OK"
fi
