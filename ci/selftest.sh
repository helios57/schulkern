#!/bin/sh
# The gates prove themselves (AGENTS.md §10): every check below runs against a copy of the tree with
# one planted violation and must fail, for the stated reason. A gate that cannot fail is no gate;
# the first version of ci/gates-inner.sh reported every one of these as "ok".
#
# Runs inside the toolchain container as the gate "selftest" (ci/gates-inner.sh), or alone:
#   ci/dev.sh sh ci/selftest.sh
# The runner itself (set -e inside a gate) is proven at the top of ci/gates-inner.sh; skipguard's
# rules have their own Go tests and are run once here against a planted tree.
set -u
cd "$(dirname "$0")/.."
ROOT=$(pwd)
TMP=$(mktemp -d)
PLANTED_SPEC="$ROOT/e2e/selftest-planted.ts"
trap 'rm -rf "$TMP"; rm -f "$PLANTED_SPEC"' EXIT INT TERM
T="$TMP/tree"
ORIG="$TMP/orig"
bad=0
caught=0

# A copy of what the checks read (sources only; no dependencies, no build output).
copy_tree() {
  mkdir -p "$1"
  tar -cf - \
    --exclude=node_modules --exclude=dist --exclude=.angular --exclude=.bin --exclude=.out \
    --exclude=test-results --exclude=playwright-report --exclude=gallery \
    ci backend frontend e2e docs/PLAN.md docs/user-journeys design/project/sk.css | tar -xf - -C "$1"
}
copy_tree "$T"
copy_tree "$ORIG"

# restore <path>: puts a planted file back (or removes a planted new file).
restore() {
  for path in "$@"; do
    if [ -e "$ORIG/$path" ]; then cp "$ORIG/$path" "$T/$path"; else rm -rf "${T:?}/$path"; fi
  done
}

# must_pass <what> <command…>: without a violation the check passes (else a failure below proves nothing).
must_pass() {
  what=$1
  shift
  "$@" > "$TMP/out.txt" 2>&1
  rc=$?
  if [ "$rc" -ne 0 ]; then
    echo "selftest: BROKEN: $what fails without a planted violation:"
    cat "$TMP/out.txt"
    bad=1
  fi
}

# must_fail <what> <pattern> <command…>: the check fails and names the planted violation.
must_fail() {
  what=$1
  pattern=$2
  shift 2
  "$@" > "$TMP/out.txt" 2>&1
  rc=$?
  if [ "$rc" -eq 0 ]; then
    echo "selftest: NOT CAUGHT: $what"
    bad=1
  elif ! grep -qE -- "$pattern" "$TMP/out.txt"; then
    echo "selftest: $what: the check failed, but not for the planted reason ($pattern):"
    cat "$TMP/out.txt"
    bad=1
  else
    caught=$((caught + 1))
    echo "selftest: caught: $what -> $(grep -E -- "$pattern" "$TMP/out.txt" | head -n 1 | cut -c1-160)"
  fi
}

# --- no-now (ci/check-now.mjs) ------------------------------------------------------------------
must_pass "no-now" node "$T/ci/check-now.mjs"
GO_FILE=backend/internal/app/config.go
for planted in 'var a = time.Now()' 'var b = time.Since(t)' 'var c = time.After' 'var d = time.AfterFunc(d, f)' \
  'var e = time.Tick(d)' 'var f = time.NewTimer(d)' 'var g = time.NewTicker(d)' 'var h = time.Until(t)'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "system clock in Go: $planted" 'config\.go:[0-9]+: the system clock' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
for planted in 'const q = "SELECT now()"' 'const q = "SELECT localtime"' 'const q = "SELECT CURRENT_TIME"' \
  "const q = \"SELECT 'today'::date\"" 'const q = "SELECT timeofday()"' 'const q = "INSERT INTO t VALUES (uuidv7())"'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "database clock in a Go query: $planted" 'config\.go:[0-9]+: the database clock in a query' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
SQL_FILE=backend/migrations/9999_selftest_planted.sql
for planted in 'created_at timestamptz DEFAULT now()' 'd date DEFAULT CURRENT_DATE' 't time DEFAULT current_time' \
  't time DEFAULT localtime' 's text DEFAULT timeofday()' "d date DEFAULT 'now'" "d date DEFAULT 'today'" \
  'id uuid DEFAULT uuidv7()' 'id uuid PRIMARY KEY, other uuid DEFAULT uuidv7()'; do
  echo "CREATE TABLE planted ($planted);" > "$T/$SQL_FILE"
  must_fail "database clock in a migration: $planted" '9999_selftest_planted\.sql:1: the database clock' node "$T/ci/check-now.mjs"
  restore "$SQL_FILE"
done
echo 'CREATE TABLE planted (id uuid PRIMARY KEY DEFAULT uuidv7(), at timestamptz NOT NULL);' > "$T/$SQL_FILE"
must_pass "no-now with PRIMARY KEY DEFAULT uuidv7() (the stated exception)" node "$T/ci/check-now.mjs"
restore "$SQL_FILE"

# --- colour-literals (ci/check-styles.mjs) --------------------------------------------------------
must_pass "colour-literals" node "$T/ci/check-styles.mjs"
CSS_FILE=frontend/src/styles/app.css
for planted in '.x{color:red}' '.x{border:1px solid rebeccapurple}' '.x{background:#fff}' '.x{color:rgb(0 0 0)}' \
  '.x{box-shadow:0 0 2px Black}'; do
  echo "$planted" >> "$T/$CSS_FILE"
  must_fail "colour in a stylesheet: $planted" 'app\.css:[0-9]+: (named colour|colour literal)' node "$T/ci/check-styles.mjs"
  restore "$CSS_FILE"
done
echo '.x{color:transparent;background:currentColor;border-color:inherit;white-space:nowrap} /* red in a comment */' >> "$T/$CSS_FILE"
must_pass "colour-literals with transparent, currentColor, inherit and a comment" node "$T/ci/check-styles.mjs"
restore "$CSS_FILE"
HTML_FILE=frontend/src/app/core/shell/start.page.html
echo "<p [style.color]=\"'crimson'\"></p>" >> "$T/$HTML_FILE"
must_fail "named colour in a [style.*] binding" 'start\.page\.html:[0-9]+: named colour "crimson" in a style binding' node "$T/ci/check-styles.mjs"
restore "$HTML_FILE"
echo '<p style="margin:0"></p>' >> "$T/$HTML_FILE"
must_fail "style attribute in a template" 'start\.page\.html:[0-9]+: style attribute' node "$T/ci/check-styles.mjs"
restore "$HTML_FILE"

# --- generated stylesheets (frontend/scripts/port-sk-css.mjs --check) ----------------------------
must_pass "generated stylesheets" node "$T/frontend/scripts/port-sk-css.mjs" --check
TOKENS=frontend/src/styles/tokens.css
echo ':root{--sk-primary:red}' >> "$T/$TOKENS"
must_fail "hand edit of tokens.css" 'tokens\.css differs' node "$T/frontend/scripts/port-sk-css.mjs" --check
restore "$TOKENS"
echo '.sk-planted{margin:0}' >> "$T/design/project/sk.css"
must_fail "design source changed, port not rerun" 'sk\.css differs' node "$T/frontend/scripts/port-sk-css.mjs" --check
restore design/project/sk.css
if ! grep -q '^@layer sk-defaults{:root{--sk-h:[^;]*; --sk-c:[^;]*; --sk-ah:[^;]*; --sk-r:[^;]*; --sk-font:[^}]*}}$' "$T/$TOKENS"; then
  echo "selftest: BROKEN: tokens.css does not hold the five theme defaults in @layer sk-defaults"
  bad=1
fi
if grep -vE '^@layer sk-defaults' "$T/$TOKENS" | grep -qE -- '--sk-(h|c|ah|r|font):'; then
  echo "selftest: BROKEN: tokens.css sets a theme default outside @layer sk-defaults"
  bad=1
fi

# --- locale-parity (ci/check-locales.mjs) ---------------------------------------------------------
must_pass "locale-parity" node "$T/ci/check-locales.mjs"
grep -v '"start.lead"' "$ORIG/frontend/src/i18n/fr-CH/shell.json" > "$T/frontend/src/i18n/fr-CH/shell.json"
must_fail "a key missing in fr-CH" 'fr-CH/shell\.json: key "start[.]lead" is missing' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/fr-CH/shell.json
for locale in de-CH fr-CH it-CH en; do echo '{ "title": "Extra" }' > "$T/frontend/src/i18n/$locale/extra.json"; done
must_fail "a dictionary the typed keys do not know" 'de-CH/extra\.json: not listed in .*keys\.ts' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/de-CH/extra.json frontend/src/i18n/fr-CH/extra.json frontend/src/i18n/it-CH/extra.json frontend/src/i18n/en/extra.json

# --- deps (ci/check-deps.mjs) ---------------------------------------------------------------------
must_pass "deps" node "$T/ci/check-deps.mjs"
sed 's/"dependencies": {/"dependencies": {\n    "lodash": "4.17.21",/' "$ORIG/frontend/package.json" > "$T/frontend/package.json"
must_fail "a web dependency that is not allowed" 'depends on lodash' node "$T/ci/check-deps.mjs"
restore frontend/package.json
printf '\nrequire github.com/go-chi/chi/v5 v5.2.3\n' >> "$T/backend/go.mod"
must_fail "a Go module that is not allowed" 'requires github\.com/go-chi/chi/v5' node "$T/ci/check-deps.mjs"
restore backend/go.mod
STATS=frontend/dist/schulkern/browser-stats.json
mkdir -p "$T/frontend/dist/schulkern"
must_fail "bundle check without build stats" 'not measured' node "$T/ci/check-deps.mjs" --bundle
echo '{"inputs":{},"outputs":{"main-ABCD1234.js":{"inputs":{"node_modules/@angular/core/fesm2022/core.mjs":{"bytesInOutput":10},"src/main.ts":{"bytesInOutput":5}}}}}' > "$T/$STATS"
must_pass "deps --bundle" node "$T/ci/check-deps.mjs" --bundle
echo '{"inputs":{},"outputs":{"main-ABCD1234.js":{"inputs":{"node_modules/@angular/core/fesm2022/core.mjs":{"bytesInOutput":10},"../node_modules/axe-core/axe.js":{"bytesInOutput":5}}}}}' > "$T/$STATS"
must_fail "a package in the bundle that no dependency declares" 'bundle holds axe-core' node "$T/ci/check-deps.mjs" --bundle
restore frontend/dist

# --- coverage and go test report -----------------------------------------------------------------
MODULE=github.com/helios57/schulkern/backend
for scope in internal/core/auth internal/domain/epochs internal/qr internal/qrbill internal/iso20022; do
  printf 'mode: atomic\n%s/%s/x.go:1.1,2.2 8 1\n%s/%s/x.go:3.1,4.2 2 0\n' "$MODULE" "$scope" "$MODULE" "$scope" > "$TMP/cover.out"
  must_fail "80 % coverage in $scope" 'below 90 %' node "$T/ci/check-coverage.mjs" "$TMP/cover.out"
done
printf 'mode: atomic\n%s/internal/core/auth/x.go:1.1,2.2 9 1\n%s/internal/core/auth/x.go:3.1,4.2 1 0\n' "$MODULE" "$MODULE" > "$TMP/cover.out"
must_pass "coverage at 90 %" node "$T/ci/check-coverage.mjs" "$TMP/cover.out"
printf '%s\n' \
  "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"--- FAIL: TestA (0.00s)\\n\"}" \
  "{\"Action\":\"fail\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\"}" \
  "{\"Action\":\"fail\",\"Package\":\"$MODULE/internal/x\"}" > "$TMP/go-test.json"
must_fail "a failing Go test in the JSON report" 'go test: FAILED' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
: > "$TMP/go-test.json"
must_fail "an empty go test report" 'not measured' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"

# --- step gate (ci/steps.mjs) ---------------------------------------------------------------------
# In the copy the slices K2 and K3 count as finished, so their six steps need tests that passed.
must_pass "steps (sources, untouched)" node "$T/ci/steps.mjs" check --root="$T"
sed 's/^| \*\*Next slice\*\* | K2/| **Next slice** | K4/' "$ORIG/docs/PLAN.md" > "$T/docs/PLAN.md"
must_fail "finished steps without tests" 'UJ-01\.S6 \(finished slice K2\) has no playwright test' node "$T/ci/steps.mjs" check --root="$T"
SPEC=e2e/journeys/planted.spec.ts
GOTEST=backend/internal/planted/planted_test.go
plant_tests() {
  mkdir -p "$T/e2e/journeys" "$T/backend/internal/planted"
  cat > "$T/$SPEC" <<'EOF'
import { test } from '../fixtures';
test('a person signs in with an emailed link @UJ-01.S6', async () => {});
test('a used link is refused @UJ-01.E6', async () => {});
test('the fourth request in an hour is refused @UJ-01.E7', async () => {});
EOF
  cat > "$T/$GOTEST" <<'EOF'
package planted

import "testing"

// @UJ-01.E2
func TestForgedOrigin(t *testing.T) {}

// @UJ-01.E3
func TestReusedTicket(t *testing.T) {}

// @UJ-01.E4
func TestExpiredTicket(t *testing.T) {}
EOF
}
# playwright_report <status of S6> <expected status of S6> <result of S6> <project of S6> [omit]
playwright_report() {
  node -e '
    const [status, expectedStatus, result, projectName, omit] = process.argv.slice(1);
    const spec = (title, test) => ({ title, ok: true, tags: [], tests: [test] });
    const passed = { projectName: "core-only", expectedStatus: "passed", status: "expected", results: [{ status: "passed" }] };
    const specs = [
      spec("a used link is refused @UJ-01.E6", passed),
      spec("the fourth request in an hour is refused @UJ-01.E7", passed),
    ];
    if (!omit) specs.push(spec("a person signs in with an emailed link @UJ-01.S6",
      { projectName, expectedStatus, status, results: result ? [{ status: result }] : [] }));
    console.log(JSON.stringify({ suites: [{ title: "journeys/planted.spec.ts", specs: [], suites: [{ title: "login", specs }] }] }));
  ' "$@" > "$TMP/playwright.json"
}
# go_report <action of TestForgedOrigin, or "none">
go_report() {
  {
    [ "$1" = none ] || echo "{\"Action\":\"$1\",\"Package\":\"$MODULE/internal/planted\",\"Test\":\"TestForgedOrigin\"}"
    echo "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/planted\",\"Test\":\"TestReusedTicket\"}"
    echo "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/planted\",\"Test\":\"TestExpiredTicket\"}"
    echo "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/planted\"}"
  } > "$TMP/go-test.json"
}
steps_results() { node "$T/ci/steps.mjs" check --root="$T" --playwright="$TMP/playwright.json" --go="$TMP/go-test.json"; }

plant_tests
playwright_report expected passed passed core-only
go_report pass
must_pass "steps (sources, six tagged tests)" node "$T/ci/steps.mjs" check --root="$T"
must_pass "steps (results, all six passed)" steps_results

playwright_report skipped passed skipped core-only
must_fail "tagged test inside test.describe.fixme or with test.fixme() in its body (skipped in the report)" \
  'UJ-01\.S6 \(finished slice K2\): the test did not pass in the project core-only \(status skipped' steps_results
playwright_report expected failed failed core-only
must_fail "tagged test marked test.fail (expected to fail)" 'UJ-01\.S6 .*did not pass .*expected failed' steps_results
playwright_report unexpected passed failed core-only
must_fail "tagged test that failed" 'UJ-01\.S6 .*did not pass .*status unexpected' steps_results
playwright_report expected passed passed phone
must_fail "tagged test that ran only in another project" 'UJ-01\.S6 .*did not run in the project core-only' steps_results
playwright_report expected passed passed core-only omit
must_fail "tagged test that is commented out or not collected (absent from the report)" \
  'UJ-01\.S6 .*the Playwright report holds 0 tests with this tag' steps_results
playwright_report expected passed passed core-only

go_report none
must_fail "Go test behind a build tag no gate sets (absent from the report)" 'UJ-01\.E2 .*go test did not run TestForgedOrigin' steps_results
go_report skip
must_fail "Go test that skipped" 'UJ-01\.E2 .*go test reports TestForgedOrigin as skip' steps_results
go_report fail
must_fail "Go test that failed" 'UJ-01\.E2 .*go test reports TestForgedOrigin as fail' steps_results
go_report pass
rm -f "$TMP/playwright.json"
must_fail "finished Playwright steps without a report" 'UJ-01\.S6 .*not measured: no Playwright report' steps_results
playwright_report expected passed passed core-only
rm -f "$TMP/go-test.json"
must_fail "finished Go steps without a report" 'UJ-01\.E2 .*not measured: no go test report' steps_results
go_report pass

sed 's|^test(.a person signs in|// test(\x27a person signs in|' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "tagged test commented out (sources)" 'planted\.spec\.ts:2: @UJ-01\.S6: the tag sits in a comment' node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed 's|^test(.a used link|test.fixme(\x27a used link|' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "test.fixme on a step of a finished slice" 'UJ-01\.E6 belongs to the finished slice K2 and may not be test\.fixme' node "$T/ci/steps.mjs" check --root="$T"
plant_tests
echo "test('a tag without a step @UJ-99.S1', async () => {});" >> "$T/$SPEC"
must_fail "a tag that no step of e2e/steps.tsv has" '@UJ-99\.S1 is not a step' node "$T/ci/steps.mjs" check --root="$T"
plant_tests
echo "test('the same step again @UJ-01.S6', async () => {});" >> "$T/$SPEC"
must_fail "two tests for one step" '@UJ-01\.S6 already has a test' node "$T/ci/steps.mjs" check --root="$T"
restore "$SPEC" "$GOTEST" docs/PLAN.md
rm -rf "$T/backend/internal/planted"

# --- skipguard, once against a planted tree (its rules have Go tests) ------------------------------
mkdir -p "$TMP/skip/pkg"
cat > "$TMP/skip/pkg/planted_test.go" <<'EOF'
//go:build integration

package pkg

import (
	"os"
	"testing"
)

type suite struct{ t *testing.T }

func (s suite) later() { s.t.Skip("later") }

func TestMain(m *testing.M) { os.Exit(0) }
EOF
skipguard_planted() { (cd "$ROOT/backend" && go run ./tools/skipguard "$TMP/skip"); }
must_fail "skipguard: an unused build tag in a test file" 'planted_test\.go:1:1: \[no-build-tag\]' skipguard_planted
must_fail "skipguard: a skip through any receiver" 'planted_test\.go:12:[0-9]+: \[no-skip\]' skipguard_planted
must_fail "skipguard: TestMain without a directive" 'planted_test\.go:14:1: \[no-testmain\]' skipguard_planted

# --- e2e lint rules, against one planted file in e2e/ (ESLint needs the real project) -------------
cat > "$PLANTED_SPEC" <<'EOF'
// Written by ci/selftest.sh and removed again; every statement but the last is a violation.
import { test } from './fixtures';

test.describe.skip('a', () => {});
test.describe.fixme('b', () => {});
test.skip('c', async () => {});
test.only('d', async () => {});
test.fail('e', async () => {});
test('f', async () => {
  test.slow();
});
test('g', async () => {
  test.fixme();
});
test('h', async ({}, testInfo) => {
  testInfo.skip();
});
test.fixme(true, 'i');
test.fixme('no tag in the title', async () => {});
test('j', async ({ page }) => {
  await page.waitForTimeout(100);
});
test.fixme('the only allowed form @UJ-01.S6', async () => {});
EOF
lint_planted() { (cd "$ROOT/e2e" && npx eslint --no-warn-ignored selftest-planted.ts); }
lint_planted > "$TMP/eslint.txt" 2>&1
lint_rc=$?
rm -f "$PLANTED_SPEC"
not_run=$(grep -c 'A test that does not run' "$TMP/eslint.txt")
waits=$(grep -c 'No fixed waits' "$TMP/eslint.txt")
if [ "$lint_rc" -eq 0 ] || [ "$not_run" -ne 10 ] || [ "$waits" -ne 1 ] || grep -qE "^ +23:" "$TMP/eslint.txt"; then
  echo "selftest: NOT CAUGHT: e2e lint rules: exit $lint_rc, $not_run of 10 skip/only/fail/slow/fixme findings, $waits of 1 fixed wait, or the allowed form was reported:"
  cat "$TMP/eslint.txt"
  bad=1
else
  caught=$((caught + 11))
  echo "selftest: caught: e2e lint: describe.skip, describe.fixme, test.skip, test.only, test.fail, test.slow, test.fixme() in a body, testInfo.skip, test.fixme(condition), test.fixme without a tag, waitForTimeout; test.fixme('… @UJ-xx.Sy') is allowed"
fi

if [ "$bad" -ne 0 ]; then
  echo "selftest: FAILED: a gate does not catch its violation (see above)"
  exit 1
fi
echo "selftest: ok ($caught planted violations, each one caught by its gate)"
