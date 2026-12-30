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
# The runs of ci/gates-inner.sh below choose their gates themselves, whatever this run was given.
unset GATES_ONLY GATES_EXCEPT SCHULKERN_E2E_SHARD SCHULKERN_E2E_SHARDS SCHULKERN_GO_SHARD SCHULKERN_GO_SHARDS
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM
T="$TMP/tree"
PLANTED_SPEC="$T/e2e/selftest-planted.ts"
PLANTED_FRONTEND="$T/frontend/src/app/selftest-planted"
ORIG="$TMP/orig"
bad=0
caught=0

# A copy of what the checks read (sources only; no dependencies, no build output).
copy_tree() {
  mkdir -p "$1"
  tar -cf - \
    --exclude=node_modules --exclude=dist --exclude=.angular --exclude=.bin --exclude=.out \
    --exclude=test-results --exclude=video-results --exclude=playwright-report --exclude=gallery \
    ci backend frontend e2e README.md docs/PLAN.md docs/DECISIONS.md docs/requirements docs/user-journeys docs/user-profiles design | tar -xf - -C "$1"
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
# The message says what to do instead: business time is the injected clock, a time limit is a
# context, real-time waiting is clock.Wait.
for planted in 'var a = time.Now()' 'var b = time.Since(t)' 'var h = time.Until(t)' 'var n = time.Now' \
  'func plantedDeadline(conn net.Conn) { _ = conn.SetDeadline(time.Now().Add(time.Minute)) }'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "system clock in Go: $planted" 'config\.go:[0-9]+: the system clock; business time is the injected clock\.Clock .*context\.WithTimeout' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
for planted in 'var c = time.After' 'var d = time.AfterFunc(d, f)' 'var e = time.Tick(d)' 'var f = time.NewTimer(d)' 'var g = time.NewTicker(d)'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "timer in Go: $planted" 'config\.go:[0-9]+: a timer; real-time waiting .* is clock\.Wait\(ctx, d\)' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
for planted in 'const q = "SELECT now()"' 'const q = "SELECT localtime"' 'const q = "SELECT CURRENT_TIME"' \
  "const q = \"SELECT 'today'::date\"" 'const q = "SELECT timeofday()"' 'const q = "INSERT INTO t VALUES (uuidv7())"'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "database clock in a Go query: $planted" 'config\.go:[0-9]+: the database clock in a query' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
# In a string literal SQL is SQL in any case, in an interpreted and in a raw string (clock.Now() is code).
for planted in 'const q = "SELECT Now()"' 'const q = "SELECT NOW ( )"' 'const q = `SELECT nOw()`' \
  'const q = "SELECT \"now\"()"' 'const q = `SELECT "now"()`' 'const q = "SELECT pg_catalog.Now()"'; do
  echo "$planted" >> "$T/$GO_FILE"
  must_fail "database clock in a Go query: $planted" 'config\.go:[0-9]+: the database clock in a query' node "$T/ci/check-now.mjs"
  restore "$GO_FILE"
done
printf 'const q = `\n  SELECT id\n  FROM t WHERE at < Now()\n`\n' >> "$T/$GO_FILE"
must_fail "database clock in a raw string over several lines" 'config\.go:[0-9]+: the database clock in a query' node "$T/ci/check-now.mjs"
restore "$GO_FILE"
printf 'var now = clock.SystemClock{}.Now() // not SQL: now() in a comment, Now() in code\nconst text = "known()"\n' >> "$T/$GO_FILE"
must_pass "no-now with clock.Now() in code and now() in a comment" node "$T/ci/check-now.mjs"
restore "$GO_FILE"
# The schema of the access log reads the clock of the database at one place, not at two.
SQL_FILE=backend/internal/core/accesslog/audit.sql
echo 'SELECT clock_timestamp();' >> "$T/$SQL_FILE"
must_fail "a second clock in the schema of the access log" 'audit\.sql:[0-9]+: the database clock' node "$T/ci/check-now.mjs"
restore "$SQL_FILE"
# The system clock behind another name: an alias or a dot import of "time".
PLANTED_GO=backend/internal/app/selftest_planted.go
for planted in 'import t "time"' 'import . "time"' 'import (
	"fmt"
	stdtime "time"
)' 'import (
	. "time"
)'; do
  printf 'package app\n\n%s\n' "$planted" > "$T/$PLANTED_GO"
  must_fail "aliased or dot import of time: $(echo "$planted" | tr '\n\t' '  ')" 'selftest_planted\.go:[0-9]+: the package "time" is imported as' node "$T/ci/check-now.mjs"
  restore "$PLANTED_GO"
done
printf 'package app\n\nimport (\n\t"time"\n)\n\nvar _ = time.Second\n' > "$T/$PLANTED_GO"
must_pass "no-now with a plain import of time" node "$T/ci/check-now.mjs"
restore "$PLANTED_GO"
# Only an import declaration imports: `case "time":` and `return "time"` are a word and a string.
printf 'package app\n\nfunc plantedKind(s string) string {\n\tswitch s {\n\tcase "time":\n\t\treturn "time"\n\t}\n\treturn ""\n}\n' > "$T/$PLANTED_GO"
must_pass "no-now with the string \"time\" after a word outside an import declaration" node "$T/ci/check-now.mjs"
restore "$PLANTED_GO"
# Fixed waits (AGENTS.md §6.1): time.Sleep in the release code and in tests; a test may wait on a
# deadline. The allowance of internal/clock/clock.go is time.Now and nothing else.
echo 'func plantedWait() { time.Sleep(time.Second) }' >> "$T/$GO_FILE"
must_fail "a fixed wait in Go: time.Sleep" 'config\.go:[0-9]+: a fixed wait \(time\.Sleep\);' node "$T/ci/check-now.mjs"
restore "$GO_FILE"
GO_TEST_FILE=backend/internal/app/config_test.go
for planted in 'func plantedWait() { time.Sleep(50 * time.Millisecond) }' 'var plantedWait = time.Sleep'; do
  echo "$planted" >> "$T/$GO_TEST_FILE"
  must_fail "a fixed wait in a Go test: $planted" 'config_test\.go:[0-9]+: a fixed wait \(time\.Sleep\) in a test; .*testfx\.Eventually.*testing/synctest' node "$T/ci/check-now.mjs"
  restore "$GO_TEST_FILE"
done
PLANTED_GO_TEST=backend/internal/app/selftest_planted_test.go
printf 'package app\n\nimport pause "time"\n\nfunc plantedWait() { pause.Sleep(pause.Second) }\n' > "$T/$PLANTED_GO_TEST"
must_fail "a fixed wait in a Go test behind an alias of time" 'selftest_planted_test\.go:[0-9]+: the package "time" is imported as "pause"' node "$T/ci/check-now.mjs"
printf 'package app\n\nimport (\n\t"testing"\n\t"time"\n)\n\nfunc plantedDeadline(t *testing.T, done chan struct{}) {\n\tstart := time.Now()\n\tselect {\n\tcase <-done:\n\tcase <-time.After(10 * time.Second):\n\t\tt.Fatal(time.Since(start)) // not time.Sleep(…): a comment\n\t}\n}\n' > "$T/$PLANTED_GO_TEST"
must_pass "no-now with a deadline in a Go test (time.After, time.Now)" node "$T/ci/check-now.mjs"
# In a testing/synctest bubble time is fake: time.Sleep moves it and synctest.Wait() lets the
# goroutines settle (AGENTS.md §6.5). A test file that imports testing/synctest may sleep; one that
# only names it may not.
printf 'package app\n\nimport (\n\t"testing"\n\t"testing/synctest"\n\t"time"\n)\n\nfunc TestPlantedBackoff(t *testing.T) {\n\tsynctest.Test(t, func(t *testing.T) {\n\t\ttime.Sleep(time.Minute)\n\t\tsynctest.Wait()\n\t})\n}\n' > "$T/$PLANTED_GO_TEST"
must_pass "no-now with time.Sleep and synctest.Wait() in a test file that imports testing/synctest" node "$T/ci/check-now.mjs"
printf 'package app\n\nimport (\n\t"testing"\n\t"time"\n)\n\n// Not an import of testing/synctest.\nconst plantedName = "testing/synctest"\n\nfunc TestPlantedWait(t *testing.T) { time.Sleep(time.Second) }\n' > "$T/$PLANTED_GO_TEST"
must_fail "a fixed wait in a Go test that names testing/synctest without importing it" 'selftest_planted_test\.go:[0-9]+: a fixed wait \(time\.Sleep\) in a test; .*testfx\.Eventually.*testing/synctest' node "$T/ci/check-now.mjs"
restore "$PLANTED_GO_TEST"
CLOCK_GO=backend/internal/clock/clock.go
for planted in 'var plantedTimer = time.After' 'func plantedWait() { time.Sleep(time.Second) }' 'var plantedTicker = time.NewTicker(time.Second)'; do
  echo "$planted" >> "$T/$CLOCK_GO"
  must_fail "a timer in internal/clock/clock.go, which may only read time.Now: $planted" 'clock\.go:[0-9]+: (a timer|a fixed wait)' node "$T/ci/check-now.mjs"
  restore "$CLOCK_GO"
done
# Real-time waiting (a poll interval, a backoff) is clock.Wait, whose file may hold the one timer
# and nothing else; in a test clock.Wait is a fixed wait like time.Sleep.
WAIT_GO=backend/internal/clock/wait.go
echo 'var plantedNow = time.Now()' >> "$T/$WAIT_GO"
must_fail "the system clock in internal/clock/wait.go, which may only hold the timer" 'wait\.go:[0-9]+: the system clock' node "$T/ci/check-now.mjs"
restore "$WAIT_GO"
for planted in 'var plantedTimer = time.After' 'var plantedTicker = time.NewTicker(time.Second)' 'func plantedWait() { time.Sleep(time.Second) }'; do
  echo "$planted" >> "$T/$WAIT_GO"
  must_fail "another timer in internal/clock/wait.go: $planted" 'wait\.go:[0-9]+: (a timer|a fixed wait)' node "$T/ci/check-now.mjs"
  restore "$WAIT_GO"
done
for planted in 'func plantedWait(ctx context.Context) { _ = clock.Wait(ctx, time.Second) }' 'var plantedWait = clock.Wait'; do
  echo "$planted" >> "$T/$GO_TEST_FILE"
  must_fail "a fixed wait in a Go test: $planted" 'config_test\.go:[0-9]+: a fixed wait \(clock\.Wait\) in a test' node "$T/ci/check-now.mjs"
  restore "$GO_TEST_FILE"
done
# What slice K2 writes: a poll loop, a backoff and a mail sender with a time limit. None of it
# reads the system clock or holds a timer of its own.
cat > "$T/$PLANTED_GO" <<'EOF'
package app

import (
	"context"
	"net"
	"time"

	"github.com/helios57/schulkern/backend/internal/clock"
)

// The job runner: what is due is decided by the injected clock, the pause between two looks is real time.
func plantedRunner(ctx context.Context, c clock.Clock, runDue func(context.Context, time.Time) error) {
	backoff := time.Second
	for {
		if err := runDue(ctx, c.Now()); err != nil {
			backoff = min(2*backoff, time.Minute) // the database is down: look again later
		} else {
			backoff = time.Second
		}
		if clock.Wait(ctx, backoff) != nil {
			return
		}
	}
}

// The mail sender: one time limit for the whole delivery, as a context and as the connection's deadline.
func plantedSend(ctx context.Context, addr string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	return nil
}
EOF
must_pass "no-now with a poll loop and a backoff on clock.Wait and an I/O deadline from a context" node "$T/ci/check-now.mjs"
restore "$PLANTED_GO"
SQL_FILE=backend/migrations/9999_selftest_planted.sql
for planted in 'created_at timestamptz DEFAULT now()' 'created_at timestamptz DEFAULT "now"()' 'created_at timestamptz DEFAULT pg_catalog."now" ()' \
  'd date DEFAULT CURRENT_DATE' 't time DEFAULT current_time' \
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
# A declaration is read up to its ";", also when the value sits on the next line.
printf '.x {\n  color:\n    red;\n}\n' >> "$T/$CSS_FILE"
must_fail "colour on the line after its property" 'app\.css:[0-9]+: named colour "red"' node "$T/ci/check-styles.mjs"
restore "$CSS_FILE"
printf '.x {\n  border: 1px\n    solid\n    /* the colour */ Navy\n}\n' >> "$T/$CSS_FILE"
must_fail "colour three lines into a declaration without a semicolon" 'app\.css:[0-9]+: named colour "Navy"' node "$T/ci/check-styles.mjs"
restore "$CSS_FILE"
for planted in '.x{color:CanvasText}' '.x{background:Canvas}' '.x{outline:2px solid Highlight}' '.x{color:buttontext}' '.x{border-color:ThreeDFace}'; do
  echo "$planted" >> "$T/$CSS_FILE"
  must_fail "system colour in a stylesheet: $planted" 'app\.css:[0-9]+: named colour' node "$T/ci/check-styles.mjs"
  restore "$CSS_FILE"
done
printf '.x{color:transparent;background:currentColor;border-color:inherit;white-space:nowrap;transition:background .2s;font-family:"Red Hat Text"} /* red\n in a comment: blue */\n.red:not(.white){margin:0}\n' >> "$T/$CSS_FILE"
must_pass "colour-literals with transparent, currentColor, inherit, a font name, a class named after a colour and a comment" node "$T/ci/check-styles.mjs"
restore "$CSS_FILE"
HTML_FILE=frontend/src/app/core/shell/start.page.html
echo "<p [style.color]=\"'crimson'\"></p>" >> "$T/$HTML_FILE"
must_fail "named colour in a [style.*] binding" 'start\.page\.html:[0-9]+: named colour "crimson" in a style binding' node "$T/ci/check-styles.mjs"
restore "$HTML_FILE"
for planted in "<p [style]=\"{ color: 'red' }\"></p>" "<p [ngStyle]=\"{ 'background-color': 'Gold' }\"></p>" \
  "<p [style.border-color]=\"ok() ? 'green' : 'CanvasText'\"></p>"; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_fail "named colour in a style binding: $planted" 'start\.page\.html:[0-9]+: named colour "[A-Za-z]+" in a style binding' node "$T/ci/check-styles.mjs"
  restore "$HTML_FILE"
done
for planted in '<svg><path fill="red" /></svg>' '<svg><path stroke="Black" /></svg>' '<svg><stop stop-color="gold" /></svg>' \
  "<svg><path [attr.fill]=\"'tomato'\" /></svg>" '<font color="red"></font>'; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_fail "named colour in a colour attribute: $planted" 'start\.page\.html:[0-9]+: named colour "[A-Za-z]+" in the attribute' node "$T/ci/check-styles.mjs"
  restore "$HTML_FILE"
done
echo '<svg><path fill="none" stroke="currentColor" /></svg>' >> "$T/$HTML_FILE"
must_pass "colour-literals with fill none and stroke currentColor" node "$T/ci/check-styles.mjs"
restore "$HTML_FILE"
TS_FILE=frontend/src/app/ui/chip.ts
for planted in "export const tone = 'red';" 'export const tone = "RebeccaPurple";' 'export const tone = `white`;' \
  "export const host = { '[style.color]': \"'crimson'\" };" "export const tone = 'CanvasText';"; do
  echo "$planted" >> "$T/$TS_FILE"
  must_fail "colour name as a string in TypeScript: $planted" 'chip\.ts:[0-9]+: named colour' node "$T/ci/check-styles.mjs"
  restore "$TS_FILE"
done
echo "export const words = ['menu', 'canvas', 'primary', 'reddish', 'the red one'];" >> "$T/$TS_FILE"
must_pass "colour-literals with everyday words as strings" node "$T/ci/check-styles.mjs"
restore "$TS_FILE"
echo '<p style="margin:0"></p>' >> "$T/$HTML_FILE"
must_fail "style attribute in a template" 'start\.page\.html:[0-9]+: style attribute' node "$T/ci/check-styles.mjs"
restore "$HTML_FILE"

# --- the stylesheets of the areas (frontend/scripts/check-sheets.mjs) -----------------------------
# The check reads the TypeScript sources with the compiler, which the copy does not hold.
ln -s "$ROOT/node_modules" "$T/node_modules"
SHEETS="$T/frontend/scripts/check-sheets.mjs"
must_pass "stylesheets of the areas" node "$SHEETS"
AUTH_ROUTES=frontend/src/app/core/auth/auth.routes.ts
sed 's/styles: () => loadStyles(authCss),\{0,1\}//' "$T/$AUTH_ROUTES" > "$T/auth.routes.planted" && mv "$T/auth.routes.planted" "$T/$AUTH_ROUTES"
must_fail "a route that does not load the sheet of its page" 'login\.page\.ts uses auth\.css' node "$SHEETS"
restore "$AUTH_ROUTES"
COACH_CSS=frontend/src/styles/coach.css
for planted in ".sk-cl-card{margin:0}|sk-cl-card is defined in" ".sk-card{margin:0}|\"\.sk-card\" names no class of this sheet" \
  "@media print{h2{margin:0}}|\"h2\" names no class of this sheet" ".sk-card[data-state='on']{margin:0}|names no class of this sheet" \
  ".sk-co-x{background:url(bild.png)}|the address bild\.png is relative" "@import 'plan.css';|@import does not work"; do
  echo "${planted%%|*}" >> "$T/$COACH_CSS"
  must_fail "in the sheet of an area: ${planted%%|*}" "${planted#*|}" node "$SHEETS"
  restore "$COACH_CSS"
done

rm "$T/node_modules"

# --- the calendar at every date field (frontend/scripts/check-date-fields.mjs) --------------------
DATES="$T/frontend/scripts/check-date-fields.mjs"
must_pass "date fields" node "$DATES"
FORM=frontend/src/app/features/comm/conference-form
for planted in 's/skDate//|conference-form\.html:[0-9]+: a date field without skDate' 's/<input/<input type="date"/;s/skDate//|a date field without skDate'; do
  sed "${planted%%|*}" "$T/$FORM.html" > "$T/form.planted" && mv "$T/form.planted" "$T/$FORM.html"
  must_fail "a date field without the calendar: ${planted%%|*}" "${planted#*|}" node "$DATES"
  restore "$FORM.html"
done
sed '/<input/,/\/>/{s/skDate//;s/i18n.t(.comm.date.format.)/dateHint/}' "$T/$FORM.html" > "$T/form.planted" && mv "$T/form.planted" "$T/$FORM.html"
must_fail "a date field that only its name gives away" 'a date field without skDate' node "$DATES"
restore "$FORM.html"
sed -i 's/^const attribute = .*/const attribute = () => "";/;/new RegExp(String.raw/d' "$T/frontend/scripts/check-date-fields.mjs"
must_fail "a check that recognises no field" 'not measured: 0 date fields recognised' node "$DATES"
restore frontend/scripts/check-date-fields.mjs
sed '/imports:/,/]/s/DateDots,//' "$T/$FORM.ts" > "$T/form.planted" && mv "$T/form.planted" "$T/$FORM.ts"
must_fail "a template with skDate without its directive" 'conference-form\.ts: a template with skDate' node "$DATES"
restore "$FORM.ts"

# --- the lists with people (frontend/scripts/check-lists.mjs) ---------------------------------------
LISTS="$T/frontend/scripts/check-lists.mjs"
must_pass "the lists with people" node "$LISTS"
echo 'export const planted = 1;' > "$T/frontend/src/app/core/people/planted.page.ts"
must_fail "a new page that says nothing about people" 'core/people/planted\.page\.ts is new' node "$LISTS"
rm "$T/frontend/src/app/core/people/planted.page.ts"
printf '%s' "@Component({ template: '@for (p of people; track p.id) { {{ p.studentName }} }' }) export class Planted {}" > "$T/frontend/src/app/core/people/planted.ts"
must_fail "a new panel with people that says nothing about it" 'core/people/planted\.ts lists people' node "$LISTS"
rm "$T/frontend/src/app/core/people/planted.ts"
VISITS=frontend/src/app/core/visits/visits.page.html
sed 's/<sk-people-search/<sk-planted/' "$T/$VISITS" > "$T/visits.planted" && mv "$T/visits.planted" "$T/$VISITS"
must_fail "a list with people without the search field" 'visits\.page lists people and has no search field' node "$LISTS"
restore "$VISITS"

# --- what the frame loads on its own (frontend/scripts/check-starts.mjs) --------------------------
FRAME_STARTS="$T/frontend/scripts/check-starts.mjs"
STARTS_LIST=frontend/scripts/starts.mjs
must_pass "the parts the frame loads on its own" node "$FRAME_STARTS"
sed "s#, 'core/shell/menu-width'##" "$T/$STARTS_LIST" > "$T/starts.planted" && mv "$T/starts.planted" "$T/$STARTS_LIST"
must_fail "a part of the frame that no start list names" 'core/shell/shell\.ts loads core/shell/menu-width, which no list' node "$FRAME_STARTS"
restore "$STARTS_LIST"
sed "s#styles: \['menu'\]#styles: []#" "$T/$STARTS_LIST" > "$T/starts.planted" && mv "$T/starts.planted" "$T/$STARTS_LIST"
must_fail "a sheet of the frame that no start list names" 'core/shell/shell\.ts loads menu\.css, which no list' node "$FRAME_STARTS"
restore "$STARTS_LIST"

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
grep -v '"nav.label"' "$ORIG/frontend/src/i18n/fr-CH/shell.json" > "$T/frontend/src/i18n/fr-CH/shell.json"
must_fail "a key missing in fr-CH" 'fr-CH/shell\.json: key "nav[.]label" is missing' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/fr-CH/shell.json
for locale in de-CH fr-CH it-CH en; do
  sed '/"nav.label"/{p;}' "$ORIG/frontend/src/i18n/$locale/shell.json" > "$T/frontend/src/i18n/$locale/shell.json"
done
must_fail "a key that stands twice in every dictionary" 'it-CH/shell\.json: key "nav[.]label" stands twice' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/de-CH/shell.json frontend/src/i18n/fr-CH/shell.json frontend/src/i18n/it-CH/shell.json frontend/src/i18n/en/shell.json
for locale in de-CH fr-CH it-CH en; do echo '{ "title": "Extra" }' > "$T/frontend/src/i18n/$locale/extra.json"; done
must_fail "a dictionary the typed keys do not know" 'de-CH/extra\.json: not listed in .*keys\.ts' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/de-CH/extra.json frontend/src/i18n/fr-CH/extra.json frontend/src/i18n/it-CH/extra.json frontend/src/i18n/en/extra.json
sed 's/"nav.label": ".*"/"nav.label": "Dein Stundenplan"/' "$ORIG/frontend/src/i18n/de-CH/shell.json" > "$T/frontend/src/i18n/de-CH/shell.json"
must_fail "a word the school replaced in a dictionary" 'de-CH/shell\.json: "nav[.]label" says "Stundenplan"' node "$T/ci/check-locales.mjs"
restore frontend/src/i18n/de-CH/shell.json
sed 's/PrintKindStudy: "Blockzeit"/PrintKindStudy: "Lernzeit"/' "$ORIG/backend/internal/i18n/catalog_printouts.go" > "$T/backend/internal/i18n/catalog_printouts.go"
must_fail "a word the school replaced in a Go catalog" 'catalog_printouts\.go:[0-9]+ says "Lernzeit"' node "$T/ci/check-locales.mjs"
restore backend/internal/i18n/catalog_printouts.go
mkdir -p "$T/docs/user-journeys"
echo 'She creates a module of the kind *Lernzeit*; the module *Lernzeit* may keep its title.' > "$T/docs/user-journeys/UJ-99-planted.md"
must_fail "the old name of a Modulform in a journey" 'UJ-99-planted\.md:1 says "kind \*Lernzeit\*"' node "$T/ci/check-locales.mjs"
echo 'A module of the *Modulform Lernzeit* counts no weekly hours.' > "$T/docs/user-journeys/UJ-99-planted.md"
must_fail "the old name right behind the word Modulform" 'UJ-99-planted\.md:1 says "Modulform Lernzeit"' node "$T/ci/check-locales.mjs"
rm "$T/docs/user-journeys/UJ-99-planted.md"

# --- hard-coded text in templates (ci/check-template-text.mjs) -------------------------------------
must_pass "template-text" node "$T/ci/check-template-text.mjs"
for planted in '<p>Willkommen</p>' '<p>3 Module</p>' "<p>{{ ready() ? 'Bereit' : 'Nicht bereit' }}</p>" \
  '<button aria-label="Schliessen"></button>' '<input placeholder="E-Mail" />' '<sk-field label="E-Mail"></sk-field>' \
  '<p>&nbsp;Hinweis&nbsp;</p>' '@if (ready()) { Bereit }'; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_fail "hard-coded text in a template: $planted" 'start\.page\.html:[0-9]+: hard-coded text' node "$T/ci/check-template-text.mjs"
  restore "$HTML_FILE"
done
APP_TS=frontend/src/app/app.ts
sed 's|<router-outlet />|<router-outlet /> Schulkern|' "$ORIG/$APP_TS" > "$T/$APP_TS"
must_fail "hard-coded text in an inline template" 'app\.ts:[0-9]+: hard-coded text "Schulkern"' node "$T/ci/check-template-text.mjs"
restore "$APP_TS"
printf '%s\n' '<p>{{ i18n.t("shell.start.title") }} – {{ count() }} / {{ total() }} · &nbsp;→ (…)</p>' \
  '<!-- Ein Kommentar ist kein Text -->' "@if (state() === 'ready' && count() > 1) { <b [title]=\"i18n.t('shell.start.lead')\">•</b> } @else { — }" \
  "<p [attr.aria-label]=\"i18n.t('shell.start.check')\">{{ i18n.t('shell.start.lead', { name: 'Nora' }) }}</p>" >> "$T/$HTML_FILE"
must_pass "template-text with punctuation, symbols, bindings, blocks and a comment" node "$T/ci/check-template-text.mjs"
restore "$HTML_FILE"
# A bound text attribute is judged like an interpolation: its string literals are text.
for planted in "<sk-field [label]=\"'E-Mail'\"></sk-field>" \
  "<sk-field [label]=\"i18n.t('shell.start.title')\" [help]=\"ok() ? 'Wir senden einen Link' : ''\"></sk-field>" \
  "<sk-field [label]=\"i18n.t('shell.start.title')\" [error]=\"failed() ? i18n.t('shell.start.lead') : 'Ungültig'\"></sk-field>" \
  "<button [attr.aria-label]=\"'Schliessen'\"></button>" "<button [aria-label]=\"'Schliessen'\"></button>" \
  "<a [title]=\"'Abmelden'\"></a>" "<a [attr.title]='\"Abmelden\"'></a>" "<input [placeholder]=\"'name@example.ch'\" />" \
  "<img [alt]=\"state() === 'ready' ? 'Bereit' : ''\" />" "<p [title]=\"('Bereit' | uppercase) + count()\"></p>"; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_fail "hard-coded text in a bound text attribute: $planted" 'start\.page\.html:[0-9]+: hard-coded text ".*" in the bound attribute' node "$T/ci/check-template-text.mjs"
  restore "$HTML_FILE"
done
# What is not text in an expression must not hide the text next to it.
for planted in "<p>{{ state() === 'sending' ? 'Wird gesendet' : i18n.t('shell.start.lead') }}</p>" \
  "<p>{{ 'Bereit' | uppercase }}</p>" "<p>{{ (when() | date: 'HH:mm') + ' Uhr' }}</p>" \
  "<p>{{ ready() ? (when() | date: 'HH:mm') : 'Noch nicht' }}</p>"; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_fail "hard-coded text next to a comparison or a pipe: $planted" 'start\.page\.html:[0-9]+: hard-coded text ".*" in \{\{' node "$T/ci/check-template-text.mjs"
  restore "$HTML_FILE"
done
# Not text, one control each: the operand of a comparison (a state name) and the argument of a
# pipe (a format), in an interpolation and in a bound text attribute.
for planted in "<p>{{ state() === 'sending' ? i18n.t('shell.start.lead') : i18n.t('shell.start.title') }}</p>" \
  "<p>{{ 'ready' !== state() && kind() == 'draft' ? i18n.t('shell.start.lead') : '' }}</p>" \
  "<sk-field [label]=\"i18n.t('shell.start.title')\" [help]=\"state() === 'idle' ? i18n.t('shell.start.lead') : ''\"></sk-field>" \
  "<p>{{ when() | date: 'HH:mm' }} · {{ when() | date: 'EEEE, d. MMMM' : 'Europe/Zurich' }}</p>" \
  "<p [title]=\"when() | date: 'EEEE, d. MMMM y'\">{{ (count() | number: '1.0-0') + ' / ' + total() }}</p>" \
  "<button [attr.aria-label]=\"i18n.t('shell.start.check')\" [attr.aria-busy]=\"state() === 'sending' ? 'true' : null\"></button>"; do
  echo "$planted" >> "$T/$HTML_FILE"
  must_pass "template-text with $planted" node "$T/ci/check-template-text.mjs"
  restore "$HTML_FILE"
done
# A text in TypeScript that a template only passes on: {{ label }}.
for planted in "export const label = 'Speichern';" 'export const hint = "Wir senden einen Link.";' \
  'export const count = `${3} Module`;' "export const state = { text: 'noch nicht bereit' };" \
  "export const host = { 'aria-label': 'Schliessen' };" 'export const answer = `${true ? '"'Ja'"' : '"'Nein'"'}`;' \
  "export const title = signal('Epochenplan, Woche 3');"; do
  echo "$planted" >> "$T/$TS_FILE"
  must_fail "hard-coded text in TypeScript: $planted" 'chip\.ts:[0-9]+: hard-coded text ".*" in TypeScript' node "$T/ci/check-template-text.mjs"
  restore "$TS_FILE"
done
cat >> "$T/$TS_FILE" <<'EOF'
// Ein Kommentar ist kein Text: Bereit, noch nicht bereit.
export const words = ['menu', 'ready', 'sk-chip sk-chip--ok', 'button[skChip], a[skChip]', 'Enter', 'ArrowDown', 'de-CH'];
export const more = ['Europe/Zurich', 'Content-Type', 'application/json; charset=utf-8', 'shell.start.title', '/readyz'];
export const path = 'M3 9c3-3 6-3 9 0s6 3 9 0z m5 2';
export const id = `sk-field-${words.length}-control`;
export const host = {
  class: 'sk-chip sk-row wrap',
  '[attr.aria-invalid]': "field.error() ? 'true' : null",
  '(keydown.enter)': 'open(typeof value)',
};
export function fail(): never {
  throw new Error('Not a text for a person');
}
export const found = document.querySelector('nav ul li');
export const pattern = /it's a "pattern" with words/;
EOF
must_pass "template-text with class lists, selectors, key names, paths, bindings, an Error and a comment in TypeScript" node "$T/ci/check-template-text.mjs"
restore "$TS_FILE"
# Not text, one control each: the message of an error class of one's own (any argument, also
# without `new`), a list of CSS selectors held in a constant, a media query and the arguments of
# the window's open(…).
for planted in "export function refuse(): never { throw new RpcError('UNAVAILABLE', 'The server did not answer'); }" \
  'export const refused = (status: number) => new RpcError("INTERNAL", `The server answered ${status} with nothing`);' \
  "export const expired = SessionExpiredError('No session: sign in again');" \
  "export const FOCUSABLE = 'a[href], button, input';" \
  "export const FIELDS = 'input:not([disabled]), select, textarea, [tabindex]:not([tabindex=\"-1\"])';" \
  "export const ROWS = 'table > tbody tr.sk-row';" \
  "export const coarse = matchMedia('(pointer: coarse)').matches;" \
  "export const wide = window.matchMedia('(min-width: 720px) and (pointer: fine)');" \
  "export const dark = '(prefers-color-scheme: dark)';" \
  "export const tablet = '(min-width: 700px) and (max-width: 1023px)';" \
  "export const tab = open(location.href, '_blank', 'noopener noreferrer');" \
  "export const help = window.open('/hilfe', '_blank', 'noopener noreferrer');"; do
  echo "$planted" >> "$T/$TS_FILE"
  must_pass "template-text with $planted" node "$T/ci/check-template-text.mjs"
  restore "$TS_FILE"
done
# The same shapes with a text for a person: a function that shows an error, an object in the
# arguments of an error, words with a comma, an open(…) of something else than the window, a text
# that only starts with a bracket, a text wholly in brackets (alone and joined to a name).
for planted in "export const draft = '(Entwurf)';" "export const unsent = '(Noch nicht gesendet)';" \
  "export const required = (name: string) => name + ' (Pflichtfeld)';" "showError('Speichern fehlgeschlagen');" "export const shown = handleError(1, 'Bitte erneut versuchen');" \
  "export const failed = new RpcError('INTERNAL', { title: 'Speichern fehlgeschlagen' });" \
  "export const greeting = 'Guten Tag, willkommen';" "export const choice = 'button, bitte';" \
  "export const shown = dialog.open('Bitte erneut versuchen');" "export const note = '(noch nicht bereit) bitte warten';"; do
  echo "$planted" >> "$T/$TS_FILE"
  must_fail "hard-coded text in TypeScript: $planted" 'chip\.ts:[0-9]+: hard-coded text ".*" in TypeScript' node "$T/ci/check-template-text.mjs"
  restore "$TS_FILE"
done
# What slice K2 writes, untouched: a login page (component and template) and the service behind
# it (ci/selftest-fixtures/k2). The text gate and the colour gate pass on them here; ESLint with
# the frontend's rules and Prettier further down.
K2_FIXTURES=ci/selftest-fixtures/k2
K2_PLANTED=frontend/src/app/selftest-planted
mkdir -p "$T/$K2_PLANTED"
cp "$T/$K2_FIXTURES"/* "$T/$K2_PLANTED/"
must_pass "template-text with the login page and the RPC service of slice K2 ($K2_FIXTURES)" node "$T/ci/check-template-text.mjs"
must_pass "colour-literals with the login page and the RPC service of slice K2 ($K2_FIXTURES)" node "$T/ci/check-styles.mjs"
# The gate does judge these files: one text in the planted template fails it.
echo '<p>Anmelden</p>' >> "$T/$K2_PLANTED/login.page.html"
must_fail "hard-coded text in the planted login page" 'selftest-planted/login\.page\.html:[0-9]+: hard-coded text "Anmelden"' node "$T/ci/check-template-text.mjs"
restore "$K2_PLANTED"
I18N_TS=frontend/src/app/core/shell/shell.i18n.ts
echo "export const fallback = 'Text im Code eines Wörterbuchs';" >> "$T/$I18N_TS"
must_pass "template-text with a text in a dictionary's own code (*.i18n.ts)" node "$T/ci/check-template-text.mjs"
restore "$I18N_TS"

# --- deps (ci/check-deps.mjs) ---------------------------------------------------------------------
must_pass "deps" node "$T/ci/check-deps.mjs"
sed 's/"dependencies": {/"dependencies": {\n    "lodash": "4.17.21",/' "$ORIG/frontend/package.json" > "$T/frontend/package.json"
must_fail "a web dependency that is not allowed" 'depends on lodash' node "$T/ci/check-deps.mjs"
restore frontend/package.json
printf '\nrequire github.com/go-chi/chi/v5 v5.2.3\n' >> "$T/backend/go.mod"
must_fail "a Go module that is not allowed" 'requires github\.com/go-chi/chi/v5' node "$T/ci/check-deps.mjs"
restore backend/go.mod
# What reaches the browser past the bundler: scripts, and assets or styles out of node_modules.
ANGULAR=frontend/angular.json
sed 's|"scripts": \[\]|"scripts": ["node_modules/axe-core/axe.min.js"]|' "$ORIG/$ANGULAR" > "$T/$ANGULAR"
must_fail "a script in angular.json" 'schulkern\.build\.options\.scripts must be \[\]' node "$T/ci/check-deps.mjs"
sed 's|"scripts": \[\],||' "$ORIG/$ANGULAR" > "$T/$ANGULAR"
must_fail "angular.json without the scripts list" 'schulkern\.build\.options\.scripts must be \[\]' node "$T/ci/check-deps.mjs"
sed 's|"outputHashing": "all"|"outputHashing": "all", "scripts": [{ "input": "src/extra.js", "inject": false }]|' "$ORIG/$ANGULAR" > "$T/$ANGULAR"
must_fail "a script in a configuration of angular.json" 'schulkern\.build\.production\.scripts must be \[\]' node "$T/ci/check-deps.mjs"
sed 's|{ "glob": "\*\*/\*", "input": "public" }|{ "glob": "**/*", "input": "public" }, { "glob": "*.js", "input": "../node_modules/lodash", "output": "vendor" }|' "$ORIG/$ANGULAR" > "$T/$ANGULAR"
must_fail "an asset out of node_modules in angular.json" 'options\.assets names a node_modules path' node "$T/ci/check-deps.mjs"
sed 's|"src/styles/app.css"$|"src/styles/app.css", "node_modules/some-ui/theme.css"|' "$ORIG/$ANGULAR" > "$T/$ANGULAR"
must_fail "a stylesheet out of node_modules in angular.json" 'options\.styles names a node_modules path' node "$T/ci/check-deps.mjs"
restore "$ANGULAR"
must_pass "deps (angular.json restored)" node "$T/ci/check-deps.mjs"

# --- one listening socket (ci/check-listeners.sh) -------------------------------------------------
must_pass "listeners" sh "$T/ci/check-listeners.sh"
MAIN_GO=backend/cmd/schulkern/main.go
for planted in 'func debug() { go http.ListenAndServe("127.0.0.1:6060", nil) }' 'func debug() { ln, _ := net.Listen("tcp", ":0"); _ = ln }' \
  'func debug() { var lc net.ListenConfig; _ = lc }' 'func debug() { ln, _ := net.ListenUnix("unix", nil); _ = ln }'; do
  echo "$planted" >> "$T/$MAIN_GO"
  must_fail "a second listener in cmd/schulkern: $planted" 'cmd/schulkern/main\.go:[0-9]+:' sh "$T/ci/check-listeners.sh"
  restore "$MAIN_GO"
done
echo 'func debug() { ln, _ := net.Listen("tcp", "127.0.0.1:6060"); _ = ln }' >> "$T/backend/internal/httpapi/httpapi.go"
must_fail "a second listener in internal/" 'internal/httpapi/httpapi\.go:[0-9]+:' sh "$T/ci/check-listeners.sh"
restore backend/internal/httpapi/httpapi.go

# --- migrations of the rolled-out tag (ci/check-migrations.sh), in a repository of its own ----------
REPO="$TMP/repo"
mkdir -p "$REPO/backend/migrations"
# GIT_DIR and GIT_WORK_TREE are set in a worktree (ci/compose.sh) and would point every git call at the real repository.
planted_git() { (unset GIT_DIR GIT_WORK_TREE; git -C "$REPO" -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false -c tag.gpgsign=false "$@" > /dev/null 2>&1); }
check_migrations() { (unset GIT_DIR GIT_WORK_TREE; GIT_CEILING_DIRECTORIES="$TMP" sh "$T/ci/check-migrations.sh" "$REPO"); }
must_fail "the migration gate outside a git repository" 'not a git repository' check_migrations
planted_git init -q
echo 'CREATE TABLE a (id uuid PRIMARY KEY);' > "$REPO/backend/migrations/0001_a.sql"
echo 'CREATE TABLE b (id uuid PRIMARY KEY);' > "$REPO/backend/migrations/0002_b.sql"
planted_git add . && planted_git commit -q -m one
check_migrations > "$TMP/out.txt" 2>&1
if [ $? -ne 0 ] || ! grep -q 'skipped (declared): no rolled-out tag' "$TMP/out.txt"; then
  echo "selftest: BROKEN: the migration gate without a tag must pass and say that it skipped:"
  cat "$TMP/out.txt"
  bad=1
fi
planted_git tag v0.1.0
echo 'CREATE TABLE c (id uuid PRIMARY KEY);' > "$REPO/backend/migrations/0003_c.sql"
must_pass "migrations (a new migration after the tag)" check_migrations
planted_git add . && planted_git commit -q -m two
must_pass "migrations (a new migration committed after the tag)" check_migrations
echo '-- a note' >> "$REPO/backend/migrations/0001_a.sql"
must_fail "a rolled-out migration edited in the working tree" 'M[[:space:]]+backend/migrations/0001_a\.sql' check_migrations
planted_git add . && planted_git commit -q -m three
must_fail "a rolled-out migration edited and committed" 'M[[:space:]]+backend/migrations/0001_a\.sql' check_migrations
planted_git checkout -q v0.1.0 -- backend/migrations/0001_a.sql
planted_git mv backend/migrations/0002_b.sql backend/migrations/0002_b_renamed.sql
must_fail "a rolled-out migration renamed" 'D[[:space:]]+backend/migrations/0002_b\.sql' check_migrations
planted_git mv backend/migrations/0002_b_renamed.sql backend/migrations/0002_b.sql
must_pass "migrations (restored)" check_migrations
planted_git add . && planted_git commit -q -m four
planted_git tag v0.9.0 && planted_git tag v0.10.0
echo '-- a note' >> "$REPO/backend/migrations/0003_c.sql"
must_fail "a migration of the newest tag by version (v0.10.0, not v0.9.0 or v0.1.0) edited" 'rolled-out tag v0\.10\.0 .*differ' check_migrations

# --- the runner refuses a gate name it does not know (ci/gates-inner.sh) ---------------------------
unknown_gate() { GATES_ONLY="gofmt go-tset" sh "$T/ci/gates-inner.sh"; }
must_fail "GATES_ONLY with a misspelt gate" 'names the unknown gate "go-tset"; nothing was judged' unknown_gate
unknown_except() { GATES_EXCEPT="journeys jouneys" sh "$T/ci/gates-inner.sh"; }
must_fail "GATES_EXCEPT with a misspelt gate" 'names the unknown gate "jouneys"; nothing was judged' unknown_except

# --- a gate that reads git fails when git fails (need_git in ci/gates-inner.sh) ---------------------
# What a git worktree without its git directory looks like in the container: every git command fails.
# The gate must fail then; "nothing changed", "no tag" and "0 commits scanned" would all read as ok.
broken_git() { GIT_DIR="$TMP/no-such-git-dir" GIT_WORK_TREE="$T" GATES_ONLY="$1" sh "$T/ci/gates-inner.sh"; }
for name in migrations gitleaks; do
  must_fail "the gate $name with a git that fails" 'not a git repository' broken_git "$name"
  if ! grep -q "^GATES FAILED: $name\$" "$TMP/out.txt"; then
    echo "selftest: NOT CAUGHT: the runner does not report the gate $name as failed when git fails:"
    cat "$TMP/out.txt"
    bad=1
  fi
done

STATS=frontend/dist/schulkern/browser-stats.json
mkdir -p "$T/frontend/dist/schulkern"
must_fail "bundle check without build stats" 'not measured' node "$T/ci/check-deps.mjs" --bundle
echo '{"inputs":{},"outputs":{"main-ABCD1234.js":{"inputs":{"node_modules/@angular/core/fesm2022/core.mjs":{"bytesInOutput":10},"src/main.ts":{"bytesInOutput":5}}}}}' > "$T/$STATS"
must_pass "deps --bundle" node "$T/ci/check-deps.mjs" --bundle
echo '{"inputs":{},"outputs":{"main-ABCD1234.js":{"inputs":{"node_modules/@angular/core/fesm2022/core.mjs":{"bytesInOutput":10},"../node_modules/axe-core/axe.js":{"bytesInOutput":5}}}}}' > "$T/$STATS"
must_fail "a package in the bundle that no dependency declares" 'bundle holds axe-core' node "$T/ci/check-deps.mjs" --bundle
restore frontend/dist

# --- the start pages (ci/start-files.mjs, frontend/scripts/starts.mjs) -----------------------------
# A small build with every start page: a chunk for each source it names, and a boot.js with the lists the build writes.
START="$TMP/start-build"
start_build() { node "$T/ci/selftest-fixtures/start-build.mjs" "$START" "$@"; }
start_gate() { node "$T/ci/start-files.mjs" "$START"; }
start_build
must_pass "start pages that load in one wave" start_gate
start_build unlisted
must_fail "a file of a start page that no list names" 'start: teacher \(de-CH\) needs 4 waves, at most 3: no list names chunk-.*week-page' start_gate
start_build part
must_fail "a row of a feature that no list names" 'start: week \+ phoneHint \(de-CH\) needs 4 waves, at most 3: no list names chunk-.*phone-hint' start_gate
start_build bigpart
must_fail "a row of a feature that is too large" 'start: overview \+ emergencyTasks: the part adds [0-9]+ bytes, at most [0-9]+' start_gate
start_build manypart
must_fail "a row of a feature in too many files" 'start: teacher \+ openFields: the part adds [0-9]+ files, at most [0-9]+' start_gate
start_build chain
must_fail "files of a start page that are found one after the other" 'start: week \(en\) needs 5 waves, at most 3' start_gate
start_build many
must_fail "a start page in too many files" 'start: overview loads [0-9]+ files, at most [0-9]+' start_gate
start_build large
must_fail "a start page that is too large" 'start: kitchen loads [0-9]+ bytes, at most [0-9]+' start_gate
start_build nolists
must_fail "a boot.js without the lists" 'start: not measured: boot\.js holds no lists' start_gate
start_build gone
must_fail "a start page whose source is gone" 'starts: the build holds no src/app/core/people/dashboard\.page\.ts' start_gate

# --- coverage and go test report -----------------------------------------------------------------
MODULE=github.com/helios57/schulkern/backend
for scope in internal/core/auth internal/domain/epochs internal/qr internal/qrbill internal/iso20022; do
  printf 'mode: atomic\n%s/%s/x.go:1.1,2.2 8 1\n%s/%s/x.go:3.1,4.2 2 0\n' "$MODULE" "$scope" "$MODULE" "$scope" > "$TMP/cover.out"
  must_fail "80 % coverage in $scope" 'below 90 %' node "$T/ci/check-coverage.mjs" "$TMP/cover.out"
done
printf 'mode: atomic\n%s/internal/core/auth/x.go:1.1,2.2 9 1\n%s/internal/core/auth/x.go:3.1,4.2 1 0\n' "$MODULE" "$MODULE" > "$TMP/cover.out"
must_pass "coverage at 90 %" node "$T/ci/check-coverage.mjs" "$TMP/cover.out"
# Every package on its own: a weak package fails although its tree's total is 95 %.
printf 'mode: atomic\n%s/internal/core/auth/x.go:1.1,2.2 100 1\n%s/internal/core/feedback/x.go:1.1,2.2 4 1\n%s/internal/core/feedback/x.go:3.1,4.2 1 0\n' \
  "$MODULE" "$MODULE" "$MODULE" > "$TMP/cover.out"
must_fail "an under-covered package in a well-covered tree" 'internal/core/feedback 80\.0 % .*below 90 %' node "$T/ci/check-coverage.mjs" "$TMP/cover.out"
printf '%s\n' \
  "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"--- FAIL: TestA (0.00s)\\n\"}" \
  "{\"Action\":\"fail\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\"}" \
  "{\"Action\":\"fail\",\"Package\":\"$MODULE/internal/x\"}" > "$TMP/go-test.json"
must_fail "a failing Go test in the JSON report" 'go test: FAILED' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
printf '%s\n' \
  "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\"}" \
  "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/x\"}" > "$TMP/go-test.json"
must_pass "go test report with passed tests" node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
printf '%s\n' \
  "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\"}" \
  "{\"Action\":\"skip\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestB\"}" \
  "{\"Action\":\"pass\",\"Package\":\"$MODULE/internal/x\"}" > "$TMP/go-test.json"
must_fail "a skipped Go test in the JSON report (the package passed)" 'go test: SKIPPED: .*internal/x TestB' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
# A package that dies at the time limit names no failed test: the log says why and what ran, without the 200 lines of its goroutines.
{
  printf '%s\n' \
    "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"=== RUN   TestA\\n\"}" \
    "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"panic: test timed out after 10m0s\\n\"}" \
    "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"\\trunning tests:\\n\"}" \
    "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"\\t\\tTestA (9m59s)\\n\"}"
  i=0
  while [ $i -lt 200 ]; do
    printf '%s\n' "{\"Action\":\"output\",\"Package\":\"$MODULE/internal/x\",\"Test\":\"TestA\",\"Output\":\"goroutine $i [running]:\\n\"}"
    i=$((i + 1))
  done
  printf '%s\n' "{\"Action\":\"fail\",\"Package\":\"$MODULE/internal/x\"}"
} > "$TMP/go-test.json"
must_fail "a Go package that dies at the time limit" 'panic: test timed out after 10m0s' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
must_fail "the test that ran at the time limit" 'TestA \(9m59s\)' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"
if [ "$(wc -l < "$TMP/out.txt")" -gt 65 ]; then
  echo "selftest: BROKEN: the report of a package that died has $(wc -l < "$TMP/out.txt") lines"
  bad=1
fi
: > "$TMP/go-test.json"
must_fail "an empty go test report" 'not measured' node "$T/ci/go-test-report.mjs" "$TMP/go-test.json"

# --- Vitest report (ci/vitest-report.mjs) ---------------------------------------------------------
# vitest_report <status of the second test>
vitest_report() {
  node -e '
    const [status] = process.argv.slice(1);
    const tests = [{ fullName: "I18n returns the text", status: "passed" }, { fullName: "I18n switches the locale", status }];
    const count = (s) => tests.filter((t) => t.status === s).length;
    console.log(JSON.stringify({
      numTotalTests: tests.length, numPassedTests: count("passed"), numFailedTests: count("failed"),
      numPendingTests: count("skipped") + count("pending"), numTodoTests: count("todo"),
      numFailedTestSuites: 0, numPendingTestSuites: 0, success: count("failed") === 0,
      testResults: [{ name: "/work/frontend/src/app/core/i18n/i18n.spec.ts", status: "passed", assertionResults: tests }],
    }));
  ' "$@" > "$TMP/vitest.json"
}
vitest_report passed
must_pass "vitest report, all passed" node "$T/ci/vitest-report.mjs" "$TMP/vitest.json"
for status in skipped pending todo failed; do
  vitest_report "$status"
  must_fail "a Vitest test that is $status (Vitest counts it.skip, describe.skip and it.todo as success)" \
    "\"I18n switches the locale\" is $status" node "$T/ci/vitest-report.mjs" "$TMP/vitest.json"
done
echo '{"numTotalTests":0,"success":true,"testResults":[]}' > "$TMP/vitest.json"
must_fail "a Vitest report without a test" 'not measured' node "$T/ci/vitest-report.mjs" "$TMP/vitest.json"
must_fail "no Vitest report" 'not measured' node "$T/ci/vitest-report.mjs" "$TMP/missing.json"

# --- step gate (ci/steps.mjs) ---------------------------------------------------------------------
# In the copy the slices K2 and K3 count as finished, so their six steps need tests that passed.
# The section plants its own tests of those steps and removes, breaks and skips them one by one,
# so the real tests of slices K2 (e2e/journeys/UJ-01) and K3 (cmd/schulkern-e2e/server/socket_test.go)
# are set aside in the copy for its length:
# with them every planted tag would be a second test of its step.
# The copy is no git checkout and has no base, so the gate runs here as on a developer machine
# without main (CI and SCHULKERN_STEPS_BASE unset); the plants of the growth check set them.
steps_node() { env -u CI -u SCHULKERN_STEPS_BASE node "$@"; }
must_pass "steps (sources, untouched)" steps_node "$T/ci/steps.mjs" check --root="$T"
sed 's/^\(| \*\*11A\.2h\*\* .*\)| 11A\.2d |$/\1| 11A.2c |/' "$ORIG/docs/PLAN.md" > "$T/docs/PLAN.md"
must_fail "a step naming a board its slice does not need" 'UJ-07\.S32 \(slice 11A\.2h\) names the board YearFamily, built in 11A\.2d, which 11A\.2h does not need' steps_node "$T/ci/steps.mjs" check --root="$T"
restore docs/PLAN.md
# The boards (design/README §6): only of pages that are not built, each with its row and its file.
DESIGN=design/README.md
sed 's/^| `YearFamily` | 11A\.2d |/| `YearFamily` | 11A.2h |/' "$ORIG/$DESIGN" > "$T/$DESIGN"
must_fail "a step naming a board that a later slice builds" 'UJ-07\.S25 \(slice 11A\.2d\) names the board YearFamily, built in 11A\.2h, which 11A\.2d does not need' steps_node "$T/ci/steps.mjs" check --root="$T"
sed '/^| `Volunteers` |/d' "$ORIG/$DESIGN" > "$T/$DESIGN"
must_fail "a step naming a board without a row" 'names the board Volunteers, which design/README §6 does not list' steps_node "$T/ci/steps.mjs" check --root="$T"
must_fail "a drawn board without a row" 'design/project/Volunteers\.dc\.html has no row' steps_node "$T/ci/steps.mjs" check --root="$T"
sed 's/^| `Volunteers` | 8A\.9 |/| `Volunteers` | 8A.1 |/' "$ORIG/$DESIGN" > "$T/$DESIGN"
must_fail "the board of a built page" 'the page Volunteers is built \(8A\.1 is finished\)' steps_node "$T/ci/steps.mjs" check --root="$T"
restore "$DESIGN"
rm "$T/design/project/Volunteers.dc.html" "$T/design/project/VolunteersPhone.dc.html"
must_fail "a row without its board" 'the board Volunteers is not in design/project' steps_node "$T/ci/steps.mjs" check --root="$T"
restore design/project/Volunteers.dc.html design/project/VolunteersPhone.dc.html
sed 's/phases 4–11 hold [0-9]* in/phases 4–11 hold 1 in/' "$ORIG/docs/PLAN.md" > "$T/docs/PLAN.md"
must_fail "a number of steps in PLAN that nobody counted again" 'PLAN says ".*phases 4–11 hold 1 in .*counted: ' steps_node "$T/ci/steps.mjs" check --root="$T"
restore docs/PLAN.md
sed 's/^\(## Catalogue: \)[0-9]*/\11/' "$ORIG/docs/requirements/README.md" > "$T/docs/requirements/README.md"
must_fail "a number of requirements that nobody counted again" 'requirements/README\.md says "## Catalogue: 1 .*counted: ' steps_node "$T/ci/steps.mjs" check --root="$T"
sed 's/\(`REQ-CUST-FIN`.*|\) *[0-9]* |$/\1 1 |/' "$ORIG/docs/requirements/README.md" > "$T/docs/requirements/README.md"
must_fail "a number of requirements of one area that nobody counted again" 'requirements/README\.md says ".*REQ-CUST-FIN.* 1 \|", counted: ' steps_node "$T/ci/steps.mjs" check --root="$T"
restore docs/requirements/README.md
sed 's/\*\*[0-9]*\*\* tested steps/**1** tested steps/' "$ORIG/README.md" > "$T/README.md"
must_fail "a number of steps in the README that nobody counted again" 'README\.md says ".*\*\*1\*\* tested steps.*counted: ' steps_node "$T/ci/steps.mjs" check --root="$T"
restore README.md
REAL_K2=e2e/journeys/UJ-01
if ! grep -rq '@UJ-01\.S6' "$T/$REAL_K2"; then
  echo "selftest: BROKEN: $REAL_K2 no longer holds the test of UJ-01.S6; the step-gate section sets the wrong directory aside"
  bad=1
fi
rm -rf "${T:?}/$REAL_K2"
# The same for the real Go tests of slice K3 (UJ-01.E2–E4).
REAL_K3=backend/cmd/schulkern-e2e/server/socket_test.go
if ! grep -q '^// @UJ-01\.E2$' "$T/$REAL_K3"; then
  echo "selftest: BROKEN: $REAL_K3 no longer holds the test of UJ-01.E2; the step-gate section sets the wrong file aside"
  bad=1
fi
rm -f "${T:?}/$REAL_K3"
# Whatever slices PLAN lists as finished, the copy pretends K1–K3 are.
# finished_slices <cell> [<milestone>]: the copy's Finished slices and Milestone (default 0).
finished_slices() {
  sed -e "s/^| \*\*Finished slices\*\* | [^|]*|/| **Finished slices** | $1 |/" \
    -e "s/^| \*\*Milestone\*\* | [^|]*|/| **Milestone** | ${2:-0} |/" "$ORIG/docs/PLAN.md" > "$T/docs/PLAN.md"
}
finished_slices 'K1–K3'
if ! grep -q '^| \*\*Finished slices\*\* | K1–K3 |' "$T/docs/PLAN.md"; then
  echo "selftest: BROKEN: the Status table of docs/PLAN.md has no row \"Finished slices\""
  bad=1
fi
must_fail "finished steps without tests" 'UJ-01\.S6 \(finished slice K2\) has no playwright test' steps_node "$T/ci/steps.mjs" check --root="$T"
SPEC=e2e/journeys/planted.spec.ts
GOTEST=backend/internal/planted/planted_test.go
plant_tests() {
  mkdir -p "$T/e2e/journeys" "$T/backend/internal/planted"
  cat > "$T/$SPEC" <<'EOF'
import { test } from '../fixtures';
test('a person signs in with an emailed link @UJ-01.S6 @phone', async ({ shot }) => {
  await shot('UJ-01.S6', 'Login');
});
test('a used link is refused @UJ-01.E6', async ({ shot }) => {
  await shot('UJ-01.E6', 'Login');
});
test('the fourth request in an hour is refused @UJ-01.E7', async ({ shot }) => {
  await shot('UJ-01.E7', 'Login');
});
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
# playwright_report <status of S6> <expected status of S6> <result of S6> <project of S6> [option]
#   S6 is a "Phone" step of UJ-01: it has a second, passed run in the project phone, unless the
#   fourth argument is "phone" (it then ran only there) or the option is "nophone".
#   omit                                  S6 is not in the report
#   extra-<status>-<expected>-<result>    one more, untagged test (a smoke test) with that outcome
#   fixme-<step>                          a skipped test tagged with that step (what test.fixme leaves)
#   meals-<project>                       the planted step of the feature meals passed in that project alone
playwright_report() {
  node -e '
    const [status, expectedStatus, result, projectName, option = ""] = process.argv.slice(1);
    const spec = (title, ...tests) => ({ title, file: "journeys/planted.spec.ts", line: 1, ok: true, tags: [], tests });
    const passed = (projectName) => ({ projectName, expectedStatus: "passed", status: "expected", results: [{ status: "passed" }] });
    const specs = [
      spec("a used link is refused @UJ-01.E6", passed("core-only")),
      spec("the fourth request in an hour is refused @UJ-01.E7", passed("core-only")),
    ];
    if (option !== "omit") {
      const run = { projectName, expectedStatus, status, results: result ? [{ status: result }] : [] };
      specs.push(spec("a person signs in with an emailed link @UJ-01.S6 @phone",
        ...(projectName === "phone" || option === "nophone" ? [run] : [run, passed("phone")])));
    }
    const extra = option.match(/^extra-(\w+)-(\w+)-(\w*)$/);
    if (extra) specs.push(spec("the shell is served", passed("phone"),
      { projectName: "core-only", status: extra[1], expectedStatus: extra[2], results: extra[3] ? [{ status: extra[3] }] : [] }));
    const fixme = option.match(/^fixme-(.+)$/);
    if (fixme) specs.push(spec(`not built yet @${fixme[1]}`,
      { projectName: "core-only", status: "skipped", expectedStatus: "skipped", results: [{ status: "skipped" }] }));
    const meals = option.match(/^meals-(.+)$/);
    if (meals) specs.push(spec("a waived meal @UJ-03.E16", passed(meals[1])));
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
steps_results() { steps_node "$T/ci/steps.mjs" check --root="$T" --playwright="$TMP/playwright.json" --go="$TMP/go-test.json"; }

plant_tests
playwright_report expected passed passed core-only
go_report pass
must_pass "steps (sources, six tagged tests)" steps_node "$T/ci/steps.mjs" check --root="$T"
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
playwright_report expected passed passed core-only nophone
must_fail "a Phone step that did not run at 390 px" 'UJ-01\.S6 .*did not run in the project phone' steps_results
# Every test of the report counts, tagged or not (the smoke tests have no step).
playwright_report expected passed passed core-only extra-expected-passed-passed
must_pass "steps (results, with a passed test that has no tag)" steps_results
playwright_report expected passed passed core-only extra-skipped-skipped-skipped
must_fail "an untagged test that was skipped (test.skip, describe.skip, testInfo.skip)" '"the shell is served" did not pass in the project core-only \(status skipped' steps_results
playwright_report expected passed passed core-only extra-expected-failed-failed
must_fail "an untagged test marked test.fail" '"the shell is served" did not pass .*expected failed' steps_results
playwright_report expected passed passed core-only extra-unexpected-passed-failed
must_fail "an untagged test that failed" '"the shell is served" did not pass .*status unexpected' steps_results
playwright_report expected passed passed core-only extra-flaky-passed-passed
must_fail "an untagged test that passed only on a retry" '"the shell is served" did not pass .*status flaky' steps_results
playwright_report expected passed passed core-only extra-expected-passed-
must_fail "an untagged test without a result" '"the shell is served" did not pass .*results none' steps_results
# The one skipped test that is allowed: a tagged test.fixme of a slice that is not finished.
# UJ-13.E4 is built (slice K10); without its spec in the copy it is an open step of milestone 0 again.
rm -f "$T/e2e/journeys/UJ-13/test-instance.spec.ts"
echo "test.fixme('not built yet @UJ-13.E4', async () => {});" >> "$T/$SPEC"
playwright_report expected passed passed core-only fixme-UJ-13.E4
must_pass "steps (results, with a tagged test.fixme of an open slice)" steps_results
plant_tests
must_fail "a skipped test with the tag of an open step that is not test.fixme in the sources" '"not built yet @UJ-13\.E4" did not pass' steps_results
playwright_report expected passed passed core-only fixme-UJ-01.E6
must_fail "a second, skipped test with the tag of a finished step" 'UJ-01\.E6 .*holds 2 tests with this tag' steps_results
echo '{"suites":[]}' > "$TMP/playwright.json"
must_fail "a Playwright report without a test" 'not measured: the Playwright report holds no test' steps_results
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

# The list of the suite (--playwright-list): a test it holds that the report lacks fails, as when
# the merged report of a sharded run misses a shard (gate journeys-report).
steps_listed() { steps_node "$T/ci/steps.mjs" check --root="$T" --playwright="$TMP/playwright.json" --go="$TMP/go-test.json" --playwright-list="$TMP/list.json"; }
cp "$TMP/playwright.json" "$TMP/list.json"
must_pass "steps (results, the report holds every test of the list)" steps_listed
node -e '
  const r = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
  r.suites[0].suites[0].specs.push({ title: "a test of another shard", file: "journeys/other.spec.ts", line: 3, column: 1,
    tests: [{ projectName: "core-only", status: "skipped", expectedStatus: "passed", results: [] }] });
  console.log(JSON.stringify(r));
' "$TMP/playwright.json" > "$TMP/list.json"
must_fail "a merged report without the tests of one shard" 'the Playwright report lacks 1 test runs .*a test of another shard \[core-only\]' steps_listed
echo '{"suites":[]}' > "$TMP/list.json"
must_fail "an empty list of the suite" 'not measured: the list of the suite holds no test' steps_listed
rm -f "$TMP/list.json"
must_fail "no list of the suite" 'not measured: no list of the suite' steps_listed

# The gate journeys-report (ci/gates-inner.sh) refuses to judge without every shard's report.
# GO_PARTS names the Go test parts whose reports are there (of two).
journeys_report_gate() {
  rm -rf "$T/ci/.out/shards"
  mkdir -p "$T/ci/.out/shards/blob" "$T/ci/.out/shards/go"
  for i in ${GO_PARTS-1 2}; do cp "$TMP/go-test.json" "$T/ci/.out/shards/go/go-test-$i.json"; done
  for i in "$@"; do echo planted > "$T/ci/.out/shards/blob/report-$i.zip"; done
  SCHULKERN_E2E_SHARDS=3 SCHULKERN_GO_SHARDS=2 GATES_ONLY=journeys-report sh "$T/ci/gates-inner.sh"
}
must_fail "journeys-report with the report of shard 2 of 3 missing" 'the report of shard 2/3 is missing' journeys_report_gate 1 3
must_fail "journeys-report with a fourth report of three shards" 'holds other files than report-1\.zip' journeys_report_gate 1 2 3 4
no_shard_count() { SCHULKERN_E2E_SHARDS="" GATES_ONLY=journeys-report sh "$T/ci/gates-inner.sh"; }
must_fail "journeys-report without the number of shards" 'SCHULKERN_E2E_SHARDS must name the number' no_shard_count
go_part_missing() { GO_PARTS=2 journeys_report_gate 1 2 3; }
must_fail "journeys-report with the go test report of part 1 of 2 missing" 'the go test report of part 1/2 is missing' go_part_missing
go_part_extra() { GO_PARTS="1 2 3" journeys_report_gate 1 2 3; }
must_fail "journeys-report with a third go test report of two parts" 'holds other files than go-test-1.json' go_part_extra
no_go_count() { SCHULKERN_E2E_SHARDS=3 SCHULKERN_GO_SHARDS="" GATES_ONLY=journeys-report sh "$T/ci/gates-inner.sh"; }
must_fail "journeys-report without the number of Go test parts" 'SCHULKERN_GO_SHARDS must name the number' no_go_count
bad_go_shard() { SCHULKERN_GO_SHARD=3/2 GATES_ONLY=go-test sh "$T/ci/gates-inner.sh"; }
must_fail "a Go test part beyond the number of parts" 'SCHULKERN_GO_SHARD="3/2" is not i/N' bad_go_shard
# The merged go test report holds every package of go list exactly once (ci/shard-plan.mjs check-go).
printf '%s
' "$MODULE/internal/planted" "$MODULE/internal/other" > "$TMP/packages.txt"
must_fail "a package without a result in the merged go test report" 'no result for the package .*internal/other' node "$T/ci/shard-plan.mjs" check-go "$TMP/go-test.json" < "$TMP/packages.txt"
cat "$TMP/go-test.json" "$TMP/go-test.json" > "$TMP/go-twice.json"
must_fail "a package that ran in two parts" 'internal/planted ran in more than one part' node "$T/ci/shard-plan.mjs" check-go "$TMP/go-twice.json" < "$TMP/packages.txt"
echo "$MODULE/internal/planted" > "$TMP/one-package.txt"
echo "$MODULE/internal/other" > "$TMP/other-package.txt"
must_fail "a result for a package that go list does not name" 'the report holds the package .*internal/planted, which go list does not name' node "$T/ci/shard-plan.mjs" check-go "$TMP/go-test.json" < "$TMP/other-package.txt"
must_pass "every package ran once" node "$T/ci/shard-plan.mjs" check-go "$TMP/go-test.json" < "$TMP/one-package.txt"
# The parts of a plan hold every item exactly once.
printf '%s
' a b c d e f g > "$TMP/items.txt"
plan_parts() {
  : > "$TMP/planned.txt"
  for i in 1 2 3; do node "$T/ci/shard-plan.mjs" journeys "$i/3" < "$TMP/items.txt" >> "$TMP/planned.txt" || return 1; done
  sort "$TMP/planned.txt" | cmp -s - "$TMP/items.txt"
}
must_pass "the parts of a shard plan hold every item once" plan_parts
bad_shard() { SCHULKERN_E2E_SHARD=4/3 GATES_ONLY=journeys sh "$T/ci/gates-inner.sh"; }
must_fail "a journey shard beyond the number of shards" 'SCHULKERN_E2E_SHARD="4/3" is not i/N' bad_shard
rm -rf "$T/ci/.out"

sed 's|^test(.a person signs in|// test(\x27a person signs in|' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "tagged test commented out (sources)" 'planted\.spec\.ts:2: @UJ-01\.S6: the tag sits in a comment' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed 's|^test(.a used link|test.fixme(\x27a used link|' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "test.fixme on a step of a finished slice" 'UJ-01\.E6 belongs to the finished slice K2 and may not be test\.fixme' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
echo "test('a tag without a step @UJ-99.S1', async ({ shot }) => { await shot('UJ-99.S1', 'Login'); });" >> "$T/$SPEC"
must_fail "a tag that no step of e2e/steps.tsv has" '@UJ-99\.S1 is not a step' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
echo "test('the same step again @UJ-01.S6 @phone', async ({ shot }) => { await shot('UJ-01.S6', 'Login'); });" >> "$T/$SPEC"
must_fail "two tests for one step" '@UJ-01\.S6 already has a test' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed 's| @phone||' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "a Phone step whose test lacks @phone" 'UJ-01\.S6 is listed under Phone in its journey; the title must carry @phone' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed 's|refused @UJ-01.E6|refused @UJ-01.E6 @phone|' "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "@phone on a step the journey does not list under Phone" 'carries @phone, but the journey does not list UJ-01\.E6' steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed "s|  await shot('UJ-01.E7', 'Login');|  // await shot('UJ-01.E7', 'Login');|" "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "a tagged test whose shot() is commented out" "the test of UJ-01\\.E7 does not call shot\\('UJ-01\\.E7'" steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
sed "s|  await shot('UJ-01.E7', 'Login');|  await shot('UJ-01.E6', 'Login');|" "$T/$SPEC" > "$TMP/spec.ts" && cp "$TMP/spec.ts" "$T/$SPEC"
must_fail "a tagged test that calls shot() for another step" "the test of UJ-01\\.E7 does not call shot\\('UJ-01\\.E7'" steps_node "$T/ci/steps.mjs" check --root="$T"
plant_tests
# The suite of a step (ci/suites.mjs): a step of the feature meals counts only in alone-meals, its spec
# carries the feature in its name, and the feature is a line of e2e/features.txt. In the copy the slice
# 3A.1 is finished and holds this one step; the journey's real tests, once there are any, are set aside.
MEALS_SPEC=e2e/journeys/planted.meals.spec.ts
MEALS_JOURNEY=docs/user-journeys/UJ-03-absences-lunch-and-pickup.md
steps_check() { steps_node "$T/ci/steps.mjs" check --root="$T"; }
rm -rf "$T/e2e/journeys/UJ-03" && find "$T/e2e/journeys" -name '*.meals.spec.ts' -exec rm -f {} +
finished_slices 'K1–K3, 3A.1'
sed 's/^| 3A\.1 | UJ-.*|$/| 3A.1 | UJ-03.E16 |/' "$T/docs/PLAN.md" > "$TMP/plan.md" && cp "$TMP/plan.md" "$T/docs/PLAN.md"
steps_node "$T/ci/steps.mjs" write --root="$T" > /dev/null
grep -qx meals "$T/e2e/features.txt" || echo meals >> "$T/e2e/features.txt"
echo "test('a waived meal @UJ-03.E16', async ({ shot }) => { await shot('UJ-03.E16', 'Kitchen'); });" > "$T/$MEALS_SPEC"
playwright_report expected passed passed core-only meals-alone-meals
must_pass "steps (results, a step of the feature meals passed in alone-meals)" steps_results
playwright_report expected passed passed core-only meals-core-only
must_fail "a step of the feature meals that ran only in core-only" 'UJ-03\.E16 .*did not run in the project alone-meals' steps_results
mv "$T/$MEALS_SPEC" "$T/e2e/journeys/planted-meals.spec.ts"
must_fail "a step of the feature meals in a spec of the core" 'UJ-03\.E16 runs in the project alone-meals .*must be named <name>\.meals\.spec\.ts' steps_check
mv "$T/e2e/journeys/planted-meals.spec.ts" "$T/$MEALS_SPEC"
grep -vx meals "$T/e2e/features.txt" > "$TMP/features.txt" && cp "$TMP/features.txt" "$T/e2e/features.txt"
must_fail "a spec of a feature that e2e/features.txt lacks" 'planted\.meals\.spec\.ts: no project runs it: e2e/features\.txt lacks the feature meals' steps_check
echo meals >> "$T/e2e/features.txt"
sed 's/^- \*\*Features:\*\* .*/- **Features:** the lunch./' "$T/$MEALS_JOURNEY" > "$TMP/journey.md" && cp "$TMP/journey.md" "$T/$MEALS_JOURNEY"
must_fail "a step without a feature in its journey" 'UJ-03\.E16: the Features line of its journey does not say with which features it runs' steps_check
rm -f "$T/$MEALS_SPEC"
rm -rf "$T/e2e/journeys" && cp -R "$ORIG/e2e/journeys" "$T/e2e/journeys" && rm -rf "${T:?}/$REAL_K2" "$T/e2e/journeys/UJ-13/test-instance.spec.ts"
restore "$MEALS_JOURNEY" e2e/features.txt e2e/steps.tsv
# The finished slices are an explicit set, not "everything before the next slice": with K3 alone
# finished, its Go steps need tests while K2's steps need none.
rm -f "$T/$SPEC" "$T/$GOTEST"
finished_slices 'K3'
must_fail "a finished slice listed out of order" 'UJ-01\.E2 \(finished slice K3\) has no go test' steps_node "$T/ci/steps.mjs" check --root="$T"
if grep -q 'finished slice K2' "$TMP/out.txt"; then
  echo "selftest: NOT CAUGHT: with only K3 finished the step gate still treats K2 as finished (a prefix, not a set)"
  bad=1
fi
finished_slices 'K1–K3, 1A.1–1B.3'
must_fail "a finished range across two milestones" 'the range 1A\.1–1B\.3 spans two milestones' steps_node "$T/ci/steps.mjs" check --root="$T"
finished_slices '' 1A
must_fail "an empty Finished slices cell while milestone 1A is built" 'Finished slices lacks K1, a slice of milestone 0' steps_node "$T/ci/steps.mjs" check --root="$T"
finished_slices 'K1–K10, 1A.1–1A.4, 1A.6–1A.10' 1B
must_fail "a hole in the finished slices before the current milestone" 'Finished slices lacks 1A\.5' steps_node "$T/ci/steps.mjs" check --root="$T"
finished_slices '' 0
must_fail "an empty Finished slices cell at milestone 0" 'Finished slices is empty' steps_node "$T/ci/steps.mjs" check --root="$T"
# The growth check against a base: --base-root is a directory with the base's PLAN and step gate.
BASE="$TMP/base"
mkdir -p "$BASE/docs" "$BASE/ci"
cp "$T/ci/steps.mjs" "$BASE/ci/steps.mjs"
finished_slices 'K1–K3'
cp "$T/docs/PLAN.md" "$BASE/docs/PLAN.md"
finished_slices 'K1–K2'
must_fail "a slice removed from Finished slices" 'Finished slices drops K3' steps_node "$T/ci/steps.mjs" check --root="$T" --base-root="$BASE"
# A finished slice hollowed out: UJ-01.S6 moves from the finished K2 into the unfinished 1A.1.
mkdir -p "$BASE/e2e"
cp "$ORIG/e2e/steps.tsv" "$BASE/e2e/steps.tsv"
finished_slices 'K1–K3'
cp "$T/docs/PLAN.md" "$BASE/docs/PLAN.md"
sed -e 's/^| K2 | UJ-01\.S6, /| K2 | /' -e 's/^| 1A\.1 | /| 1A.1 | UJ-01.S6, /' "$BASE/docs/PLAN.md" > "$T/docs/PLAN.md"
must_fail "a step moved out of a finished slice" 'UJ-01\.S6 belonged to the finished slice K2 in .*, now to the unfinished slice 1A\.1' steps_node "$T/ci/steps.mjs" check --root="$T" --base-root="$BASE"
rm -rf "$BASE/e2e"
finished_slices 'K1–K10, 1A.1–1A.10' 1B
cp "$T/docs/PLAN.md" "$BASE/docs/PLAN.md"
finished_slices 'K1–K10, 1A.1–1A.10' 1A
must_fail "the earliest milestone moved back" 'Milestone 1A moves before 1B' steps_node "$T/ci/steps.mjs" check --root="$T" --base-root="$BASE"
grep -v '^| \*\*Finished slices\*\* |' "$T/docs/PLAN.md" > "$BASE/docs/PLAN.md"
finished_slices 'K1'
must_fail "a base whose gate reads Finished slices but whose PLAN lacks the row" 'its PLAN Status lacks the row' steps_node "$T/ci/steps.mjs" check --root="$T" --base-root="$BASE"
echo '// the step gate before the explicit set' > "$BASE/ci/steps.mjs"
if ! steps_node "$T/ci/steps.mjs" check --root="$T" --base-root="$BASE" > "$TMP/out.txt" 2>&1 || ! grep -q 'one-time allowance' "$TMP/out.txt"; then
  echo "selftest: BROKEN: the one-time allowance for a base before Finished slices does not pass:"
  cat "$TMP/out.txt"
  bad=1
else
  echo "selftest: passes: a base whose gate predates Finished slices (one-time allowance)"
fi
# In CI the base comes from SCHULKERN_STEPS_BASE (gates.yml); locally from main and origin/main. A
# small git repository with two commits of PLAN: C1 lists K1–K3, C2 (HEAD, on a lane branch) K1–K2.
SREPO="$TMP/steps-repo"
mkdir -p "$SREPO/docs"
finished_slices 'K1–K3' && cp "$T/docs/PLAN.md" "$SREPO/docs/PLAN.md"
g() { env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE git -C "$SREPO" -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@"; }
g init -q -b main && g add -A && g commit -q -m c1
C1=$(g rev-parse HEAD)
g checkout -q -b lane
finished_slices 'K1–K2' && cp "$T/docs/PLAN.md" "$SREPO/docs/PLAN.md"
g commit -q -am c2
C2=$(g rev-parse HEAD)
must_fail "CI without SCHULKERN_STEPS_BASE" 'needs SCHULKERN_STEPS_BASE' env -u SCHULKERN_STEPS_BASE CI=true node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "CI with the all-zero base of a new branch" 'all zeros' env CI=true SCHULKERN_STEPS_BASE=0000000000000000000000000000000000000000 node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "CI with a base that is not a commit" 'is not a commit' env CI=true SCHULKERN_STEPS_BASE=feedfacefeedfacefeedfacefeedfacefeedface node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "CI with the base equal to HEAD" 'is HEAD itself' env CI=true SCHULKERN_STEPS_BASE="$C2" node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "CI: a slice dropped against the pushed-over commit" "drops K3, which $C1 lists" env CI=true SCHULKERN_STEPS_BASE="$C1" node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "locally: a slice dropped against the merge base with main" 'drops K3, which merge base with main' steps_node "$T/ci/steps.mjs" check --root="$SREPO"
must_fail "locally: SCHULKERN_STEPS_BASE equal to HEAD" 'is HEAD itself' env -u CI SCHULKERN_STEPS_BASE="$C2" node "$T/ci/steps.mjs" check --root="$SREPO"
# A shrinking push that was cancelled or red (C2) is judged by the next push (C3, base C2): every
# first-parent commit that changed the row is a base too, so C1 still counts.
echo '<!-- another change -->' >> "$SREPO/docs/PLAN.md"
g commit -q -am c3
must_fail "CI: a shrink in an earlier push that was never judged" "drops K3, which first-parent commit ${C1%"${C1#????????????}"}" env CI=true SCHULKERN_STEPS_BASE="$C2" node "$T/ci/steps.mjs" check --root="$SREPO"
rm -rf "$SREPO" "$BASE"
finished_slices 'K1–K3' '0 1A'
must_fail "a Milestone list without commas" 'Milestone must be a list' steps_node "$T/ci/steps.mjs" check --root="$T"
finished_slices 'K1–K3' '0, 9Z'
must_fail "a Milestone without slices in PLAN §7" 'Milestone 9Z has no slice' steps_node "$T/ci/steps.mjs" check --root="$T"
finished_slices 'K1–K3, 9Z.1'
must_fail "a finished slice that PLAN §7 does not list" 'Finished slices names 9Z\.1' steps_node "$T/ci/steps.mjs" check --root="$T"
grep -v '^| \*\*Finished slices\*\* |' "$ORIG/docs/PLAN.md" > "$T/docs/PLAN.md"
must_fail "PLAN Status without the row Finished slices" 'Finished slices is missing' steps_node "$T/ci/steps.mjs" check --root="$T"
# The Needs graph (PLAN §4–§6) has no cycle.
finished_slices 'K1–K3'
sed 's/^\(| \*\*2A\.1\*\* .*\)| 1B\.2 |$/\1| 1B.2, 2A.4 |/' "$T/docs/PLAN.md" > "$TMP/plan.md" && cp "$TMP/plan.md" "$T/docs/PLAN.md"
must_fail "a cycle in the Needs graph" 'the Needs graph has a cycle: .*2A\.1 -> 2A\.4' steps_node "$T/ci/steps.mjs" check --root="$T"
restore "$SPEC" "$GOTEST" docs/PLAN.md
rm -rf "$T/backend/internal/planted"
cp -R "$ORIG/$REAL_K2" "$T/$REAL_K2"
cp "$ORIG/$REAL_K3" "$T/$REAL_K3"
cp "$ORIG/e2e/journeys/UJ-13/test-instance.spec.ts" "$T/e2e/journeys/UJ-13/test-instance.spec.ts"
must_pass "steps (sources, the real tests of slices K2 and K3 back in place)" steps_node "$T/ci/steps.mjs" check --root="$T"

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
cat > "$TMP/skip/pkg/other_windows_test.go" <<'EOF'
package pkg

import "testing"

func TestOnlyOnWindows(t *testing.T) {
	//skipguard:allow it needs a registry
	t.Skip("no registry")
}
EOF
mkdir -p "$TMP/skip/internal/app" "$TMP/skip/cmd/schulkern-e2e"
printf '//go:build e2e\n\npackage app\n' > "$TMP/skip/internal/app/extra_test.go"
printf '//go:build !e2e\n\npackage app\n' > "$TMP/skip/internal/app/strict.go"
printf '//go:build e2e\n\npackage main\n' > "$TMP/skip/cmd/schulkern-e2e/main_test.go"
skipguard_planted() { (cd "$ROOT/backend" && go run ./tools/skipguard "$TMP/skip"); }
must_fail "skipguard: an unused build tag in a test file" 'planted_test\.go:1:1: \[no-build-tag\]' skipguard_planted
must_fail "skipguard: a skip through any receiver" 'planted_test\.go:12:[0-9]+: \[no-skip\]' skipguard_planted
must_fail "skipguard: TestMain" 'planted_test\.go:14:1: \[no-testmain\]' skipguard_planted
must_fail "skipguard: a test file for another system (GOOS suffix)" 'other_windows_test\.go:1:1: \[no-build-tag\]' skipguard_planted
must_fail "skipguard: a free-text //skipguard:allow" 'other_windows_test\.go:6:[0-9]+: \[no-allowance\]' skipguard_planted
must_fail "skipguard: the skip under a free-text allowance" 'other_windows_test\.go:7:[0-9]+: \[no-skip\]' skipguard_planted
must_fail "skipguard: a test behind the e2e tag outside the test build" 'internal/app/extra_test\.go:1:1: \[no-e2e-tag\]' skipguard_planted
must_fail "skipguard: release-only code (!e2e), which no Go test compiles" 'internal/app/strict\.go:1:1: \[no-e2e-tag\]' skipguard_planted
if grep -q 'cmd/schulkern-e2e/main_test\.go' "$TMP/out.txt"; then
  echo "selftest: BROKEN: skipguard reports the e2e tag inside cmd/schulkern-e2e:"
  cat "$TMP/out.txt"
  bad=1
fi

# --- import-graph (backend/tools/importgraph, ADR-24), on the copy of the backend ----------------
import_graph_planted() { (cd "$ROOT/backend" && go run ./tools/importgraph "$T/backend"); }
must_pass "import-graph" import_graph_planted
MOD=github.com/helios57/schulkern/backend
mkdir -p "$T/backend/internal/domain/planteda" "$T/backend/internal/domain/plantedb"
printf 'package plantedb\n\nimport _ "%s/internal/core/authz"\n' "$MOD" > "$T/backend/internal/domain/plantedb/b.go"
printf 'package planteda\n\nimport _ "%s/internal/core/authz"\n' "$MOD" > "$T/backend/internal/domain/planteda/a.go"
must_pass "import-graph with two independent planted features" import_graph_planted
printf 'package planteda\n\nimport _ "%s/internal/domain/plantedb"\n' "$MOD" > "$T/backend/internal/domain/planteda/a_test.go"
must_fail "import-graph: a feature (its test) imports another feature" 'planteda/a_test\.go:3: the feature "planteda" imports the feature "plantedb"' import_graph_planted
restore backend/internal/domain/planteda/a_test.go
printf 'package planteda\n\nimport _ "%s/internal/app"\n' "$MOD" > "$T/backend/internal/domain/planteda/root.go"
must_fail "import-graph: a feature imports the composition root" 'planteda/root\.go:3: the feature "planteda" imports internal/app, which is neither' import_graph_planted
restore backend/internal/domain/planteda/root.go
printf 'package authz\n\nimport _ "%s/internal/domain/plantedb"\n' "$MOD" > "$T/backend/internal/core/authz/selftest_planted.go"
must_fail "import-graph: core imports a feature" 'authz/selftest_planted\.go:3: internal/core/authz imports the feature "plantedb"' import_graph_planted
restore backend/internal/core/authz/selftest_planted.go backend/internal/domain/planteda backend/internal/domain/plantedb
# The gate itself runs the check on the tree it is given (and not only the tool's own tests).
must_fail "import-graph gate: a feature imports another feature" 'the feature "planteda" imports the feature "plantedb"' \
  sh -c 'mkdir -p "$1/backend/internal/domain/planteda" "$1/backend/internal/domain/plantedb" &&
    printf "package plantedb\n" > "$1/backend/internal/domain/plantedb/b.go" &&
    printf "package planteda\n\nimport _ \"%s/internal/domain/plantedb\"\n" "$2" > "$1/backend/internal/domain/planteda/a.go" &&
    GATES_ONLY=import-graph sh "$1/ci/gates-inner.sh"' _ "$T" "$MOD"
restore backend/internal/domain/planteda backend/internal/domain/plantedb

# --- e2e lint rules, against one planted file in e2e/ of the copy ---------------------------------
# ESLint reads the types of the project, so the copy gets the dependencies while its rules are judged. Never plant in the working copy
# itself: other gates read it at the same time.
for d in . e2e frontend; do ln -s "$ROOT/$d/node_modules" "$T/$d/node_modules"; done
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
import { setTimeout as pause } from 'node:timers/promises';
import * as timers from 'timers';
test('k', async () => {
  await pause(100);
  timers.setInterval(() => {}, 100);
  await (await import('node:timers/promises')).scheduler.wait(100);
  globalThis.setTimeout(() => {}, 100);
});
const { skip } = test;
const { fixme: later } = test.describe;
const mine = test;
test('l', async ({}, { slow }) => {
  slow();
});
skip('m', async () => {});
later('n', () => {});
mine('o', async () => {});
test.fixme('the only allowed form @UJ-01.S6', async () => {});
EOF
lint_planted() { (cd "$T/e2e" && npx eslint --no-warn-ignored selftest-planted.ts); }
lint_planted > "$TMP/eslint.txt" 2>&1
lint_rc=$?
rm -f "$PLANTED_SPEC"
not_run=$(grep -c 'A test that does not run' "$TMP/eslint.txt")
waits=$(grep -c 'No fixed waits' "$TMP/eslint.txt")
hidden=$(grep -c 'no destructuring and no alias' "$TMP/eslint.txt")
# Fixed waits: waitForTimeout, two imports of timers, timers.setInterval, import('node:timers/promises'), globalThis.setTimeout.
# Hidden test calls: const { skip } = test (declarator and key), const { fixme: later } = test.describe
# (declarator and key), const mine = test, ({}, { slow }).
if [ "$lint_rc" -eq 0 ] || [ "$not_run" -ne 10 ] || [ "$waits" -ne 6 ] || [ "$hidden" -ne 6 ] || grep -qE "^ +40:" "$TMP/eslint.txt"; then
  echo "selftest: NOT CAUGHT: e2e lint rules: exit $lint_rc, $not_run of 10 skip/only/fail/slow/fixme findings, $waits of 6 fixed waits, $hidden of 6 hidden test calls, or the allowed form (line 40) was reported:"
  cat "$TMP/eslint.txt"
  bad=1
else
  caught=$((caught + 22))
  echo "selftest: caught: e2e lint: describe.skip, describe.fixme, test.skip, test.only, test.fail, test.slow, test.fixme() in a body, testInfo.skip, test.fixme(condition), test.fixme without a tag, waitForTimeout, imports of node:timers/promises and timers (static and dynamic), timers.setInterval, globalThis.setTimeout, destructuring and aliasing of test; test.fixme('… @UJ-xx.Sy') is allowed"
fi

# Waiting times of a test's own, and contexts or pages the fixtures do not watch.
cat > "$PLANTED_SPEC" <<'EOF'
// Written by ci/selftest.sh and removed again; every statement of the first test is a violation.
import { expect, test } from './fixtures';

test('a', async ({ page, browser, context }) => {
  await expect(page.locator('p')).toHaveText('x', { timeout: 10_000 });
  await expect.poll(() => 1, { timeout: 5_000, intervals: [100] }).toBe(1);
  await expect(async () => {}).toPass({ 'timeout': 9_000 });
  await page.goto('/', { timeout: 60_000 });
  page.setDefaultTimeout(60_000);
  context.setDefaultNavigationTimeout(60_000);
  const other = await browser.newContext();
  await other.newPage();
  await context.newPage();
  await browser['newPage']();
});
test('b', async ({ browser: { newContext } }) => {
  await newContext();
});
EOF
lint_planted > "$TMP/eslint.txt" 2>&1
lint_rc=$?
cat > "$PLANTED_SPEC" <<'EOF'
// Written by ci/selftest.sh and removed again; nothing here is a violation.
import { expect, test } from './fixtures';

test('a', async ({ page, newPage, newTab, shot }) => {
  const other = await newPage();
  await other.goto('/');
  await expect(other.locator('p')).toHaveText('x');
  await expect.poll(() => page.url()).toBe(other.url());
  await shot('UJ-01.S6', 'Login', other);
  const tab = await newTab();
  await tab.goto('/');
  await shot('UJ-01.S6', 'Login', tab);
});
EOF
lint_planted > "$TMP/eslint-pass.txt" 2>&1
pass_rc=$?
rm -f "$PLANTED_SPEC"
# The config file may set the time a test, an action or a navigation may take; the timeout of the
# assertions is LIVE_MS. The planted config goes to ESLint on stdin under the real file's name.
planted_config() { (cd "$T/e2e" && sed "$1" playwright.config.ts | npx eslint --stdin --stdin-filename playwright.config.ts); }
planted_config 's/expect: { timeout: LIVE_MS }/expect: { timeout: 10_000 }/' > "$TMP/eslint-config.txt" 2>&1
config_rc=$?
planted_config 's/expect: { timeout: LIVE_MS }/expect: { timeout: LIVE_MS, intervals: [50] }/' > "$TMP/eslint-config2.txt" 2>&1
config2_rc=$?
planted_config 's/^$//' > "$TMP/eslint-config-pass.txt" 2>&1
config_pass_rc=$?
own=$(grep -c 'No waiting time of its own' "$TMP/eslint.txt")
raw=$(grep -c 'Only watched pages' "$TMP/eslint.txt")
# Own waiting times: timeout on a matcher, timeout and intervals on expect.poll, 'timeout' on toPass,
# timeout on goto, setDefaultTimeout, setDefaultNavigationTimeout.
# Unwatched pages: browser.newContext, other.newPage, context.newPage, browser['newPage'], { newContext } of browser.
if [ "$lint_rc" -eq 0 ] || [ "$own" -ne 7 ] || [ "$raw" -ne 5 ]; then
  echo "selftest: NOT CAUGHT: e2e lint rules: exit $lint_rc, $own of 7 waiting times of a test's own, $raw of 5 unwatched contexts or pages:"
  cat "$TMP/eslint.txt"
  bad=1
elif [ "$pass_rc" -ne 0 ]; then
  echo "selftest: BROKEN: e2e lint reports the fixtures' own way (newPage(), newTab(), expect.poll without options, shot on another page):"
  cat "$TMP/eslint-pass.txt"
  bad=1
elif [ "$config_rc" -eq 0 ] || ! grep -q 'No waiting time of its own' "$TMP/eslint-config.txt" ||
  [ "$config2_rc" -eq 0 ] || ! grep -q 'No waiting time of its own' "$TMP/eslint-config2.txt"; then
  echo "selftest: NOT CAUGHT: playwright.config.ts with an assertion timeout other than LIVE_MS (exit $config_rc) or with intervals (exit $config2_rc):"
  cat "$TMP/eslint-config.txt" "$TMP/eslint-config2.txt"
  bad=1
elif [ "$config_pass_rc" -ne 0 ]; then
  echo "selftest: BROKEN: e2e lint fails on playwright.config.ts as it is:"
  cat "$TMP/eslint-config-pass.txt"
  bad=1
else
  caught=$((caught + 14))
  echo "selftest: caught: e2e lint: timeout and intervals on a matcher, expect.poll, toPass and goto, setDefaultTimeout, setDefaultNavigationTimeout, browser.newContext, context.newPage (also computed and destructured), an assertion timeout other than LIVE_MS and intervals in playwright.config.ts; newPage(), newTab() and shot(step, board, page) are allowed"
fi

# --- frontend lint rules, against planted files in frontend/src/app of the copy ------------------
mkdir -p "$PLANTED_FRONTEND"
cat > "$PLANTED_FRONTEND/planted.spec.ts" <<'EOF'
// Written by ci/selftest.sh and removed again; every statement but the last one is a violation.
it.skip('a', () => {});
it.todo('b');
describe.skip('c', () => {});
it.only('d', () => {});
xit('e', () => {});
it.skipIf(true)('f', () => {});
it.fails('g', () => {});
const { skip } = it;
skip('h', () => {});
const later = describe;
later('i', () => {});
describe('j', () => {
  it('runs', () => {});
});
describe('k', () => {
  it('waits', async () => {
    setTimeout(() => {}, 10);
    globalThis.setInterval(() => {}, 10);
    await new Promise((resolve) => window.setTimeout(resolve, 5));
  });
  it('moves the time instead, which is fine', () => {
    vi.useFakeTimers({ now: new Date() });
    vi.advanceTimersByTime(Date.now() - new Date().getTime());
    vi.useRealTimers();
  });
});
EOF
cat > "$PLANTED_FRONTEND/planted.ts" <<'EOF'
// Written by ci/selftest.sh and removed again; the exports down to the comment are violations.
import type { I18nKey } from '../core/i18n/i18n';

export const cast = 'shell.no.such.key' as I18nKey;
export const twice = 'shell.no.such.key' as unknown as I18nKey;
export const today = new Date();
export const stamp = Date.now();
export const text = Date();
export const other = new globalThis.Date();
export const third = window.Date.now();
export const Clock = Date;
export const now = Date.now;
// Not the clock: a conversion and a duration.
export const fixed = new Date('2027-01-11T07:00:00Z').getTime() + new Date(0).getTime();
export const took = performance.now();
export const asked = fetch('/auth/session');
export const again = window.fetch('/auth/session');
export const nested = document.defaultView?.fetch('/auth/session');
import { HttpClient } from '@angular/common/http';
export type Http = HttpClient;
EOF
echo '<p>{{ $any(this).nothing }}</p>' > "$PLANTED_FRONTEND/planted.html"
(cd "$T/frontend" && npx eslint --no-warn-ignored src/app/selftest-planted) > "$TMP/eslint.txt" 2>&1
lint_rc=$?
rm -rf "$PLANTED_FRONTEND"
not_run=$(grep -c 'A test that does not run' "$TMP/eslint.txt")
casts=$(grep -c 'No cast to I18nKey' "$TMP/eslint.txt")
anys=$(grep -c 'template/no-any' "$TMP/eslint.txt")
waits=$(grep -c 'No fixed waits in a spec' "$TMP/eslint.txt")
clocks=$(grep -c 'No browser clock' "$TMP/eslint.txt")
fetches=$(grep -c 'through PageOwner.fetch' "$TMP/eslint.txt")
# Tests that do not run: seven member calls, const { skip } = it (declarator and key), const later = describe.
# Fixed waits in a spec: setTimeout, globalThis.setInterval, window.setTimeout (lines 18 to 20); fake
# timers and the clock are fine in a spec (lines 22 to 26).
# The browser clock outside specs: new Date(), Date.now(), Date(), new globalThis.Date(),
# window.Date.now(), an alias of Date, a reference to Date.now (planted.ts lines 6 to 12); a
# conversion and performance.now() are fine (lines 14 and 15).
# A request past PageOwner.fetch, which says whose page asks: fetch, window.fetch, defaultView.fetch and an import of HttpClient (lines 16 to 19).
if [ "$lint_rc" -eq 0 ] || [ "$not_run" -ne 10 ] || [ "$casts" -ne 2 ] || [ "$anys" -ne 1 ] || [ "$waits" -ne 3 ] || [ "$clocks" -ne 7 ] || [ "$fetches" -ne 4 ] ||
  grep -qE "^ +(1[345]|2[2-6]):" "$TMP/eslint.txt"; then
  echo "selftest: NOT CAUGHT: frontend lint rules: exit $lint_rc, $not_run of 10 skipped or focused tests, $casts of 2 casts to I18nKey, $anys of 1 \$any() in a template, $waits of 3 fixed waits in a spec, $clocks of 7 uses of the browser clock, $fetches of 4 requests past PageOwner.fetch, or an allowed line was reported (a plain describe/it, fake timers, a conversion, performance.now()):"
  cat "$TMP/eslint.txt"
  bad=1
else
  caught=$((caught + 27))
  echo "selftest: caught: frontend lint: it.skip, it.todo, describe.skip, it.only, xit, it.skipIf, it.fails, destructuring and aliasing of it and describe, two casts to I18nKey, \$any() in a template, setTimeout and setInterval in a spec (also through globalThis and window), new Date(), Date.now(), Date(), an alias of Date and a reference to Date.now outside specs, fetch, window.fetch, defaultView.fetch and HttpClient"
fi

# The same rules pass what slice K2 writes, untouched: the login page and the RPC service of
# ci/selftest-fixtures/k2, linted where they would live (frontend/src/app) and formatted as they are.
mkdir -p "$PLANTED_FRONTEND"
cp "$ROOT/$K2_FIXTURES"/* "$PLANTED_FRONTEND/"
(cd "$T/frontend" && npx eslint --no-warn-ignored --max-warnings 0 src/app/selftest-planted) > "$TMP/eslint.txt" 2>&1
lint_rc=$?
rm -rf "$PLANTED_FRONTEND"
for d in . e2e frontend; do rm "$T/$d/node_modules"; done
if [ "$lint_rc" -ne 0 ]; then
  echo "selftest: BROKEN: frontend lint fails on the login page and the RPC service of slice K2 ($K2_FIXTURES):"
  cat "$TMP/eslint.txt"
  bad=1
fi
must_pass "prettier with the login page and the RPC service of slice K2 ($K2_FIXTURES)" npx prettier --check "$ROOT/$K2_FIXTURES"

# --- log-scan (ci/scan-logs.mjs) ---------------------------------------------------------------
LOGS="$TMP/server-logs"
mkdir -p "$LOGS"
printf '%s\n' '{"time":"2026-12-08T07:00:00+01:00","level":"INFO","msg":"serving","addr":"127.0.0.1:41873","env":"development"}' \
  '{"level":"WARN","msg":"jobs: a job failed and is queued again","kind":"auth.magic_link","class":"smtp_unavailable","attempt":1}' \
  '{"level":"INFO","msg":"feedback","item":"0195f2a8-7c1e-7d3b-9a41-5f0c2d8e6b17","blob":"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}' > "$LOGS/clean.log"
must_pass "log-scan on a clean log (a UUID and a hex digest are no tokens)" node "$T/ci/scan-logs.mjs" "$LOGS" "$ROOT/e2e/fixtures/seed.json"
for planted in 'an email address|{"msg":"sending","to":"mirjam@example.ch"}' \
  'a sign-in link|{"msg":"link","url":"http://127.0.0.1/login/confirm#x"}' \
  'a token-like string|{"msg":"redeemed","value":"RANDOM43"}' \
  'a bearer token|{"msg":"auth","header":"Bearer abc"}' \
  'a socket ticket|{"msg":"upgrade","protocol":"nggorpc.ticket.abc"}' \
  'a session cookie|{"msg":"cookie","name":"__Host-session"}' \
  'a password|{"msg":"smtp","password=hunter2"}' \
  'a name of the seed|{"msg":"feedback from Mirjam"}'; do
  what=${planted%%|*}
  # The token is made here, so that no token-like literal sits in this file (the secret scan).
  random43="A1b$(head -c 30 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=\n')"
  printf '%s\n' "${planted#*|}" | sed "s/RANDOM43/$random43/" > "$LOGS/planted.log"
  must_fail "log-scan: $what" "planted\.log:1: $what" node "$T/ci/scan-logs.mjs" "$LOGS" "$ROOT/e2e/fixtures/seed.json"
  rm -f "$LOGS/planted.log"
done
must_fail "log-scan: no server log at all" 'not measured: no server log' node "$T/ci/scan-logs.mjs" "$TMP/no-logs" "$ROOT/e2e/fixtures/seed.json"
: > "$LOGS/clean.log"
must_fail "log-scan: server logs without a line" 'not measured: the 1 server logs hold no line' node "$T/ci/scan-logs.mjs" "$LOGS" "$ROOT/e2e/fixtures/seed.json"

# --- privacy (ci/check-privacy.mjs) ---------------------------------------------------------------
# The denylist comes through the environment, as in CI; the term is made up, and no literal in this
# file has a number shape the check judges (each is put together at run time).
# The clean run judges the whole tree. Every planted file is judged in a small one: reading 1,700 files again for each of thirty
# violations was more than half of this gate, and grew with the repository.
PT="$TMP/privacy-tree"
mkdir -p "$PT/docs"
cp "$ORIG/docs/PLAN.md" "$PT/docs/"
PRIV="$PT/docs/selftest-privacy.md"
NOHOME="$TMP/no-home"
mkdir -p "$NOHOME"
privacy() { env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs" --tree "$PT"; }
# The made-up term is put together at run time too, so this file does not hit its own patterns.
f=f
term="Zebra${f}ink Geheim"
privacy_list='# a comment
zebra[f]ink[- ]geheim'
must_pass "privacy on the clean tree" env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$privacy_list" node "$T/ci/check-privacy.mjs" --tree "$T"
must_pass "privacy on the small tree" privacy "$privacy_list"
echo "Die Schule heisst $term." > "$PRIV"
must_fail "privacy: a denylisted term" 'privacy: docs/selftest-privacy\.md:1: denylist pattern #1$' privacy "$privacy_list"
if grep -qiE "zebra${f}ink|zebra\[f\]" "$TMP/out.txt"; then
  echo "selftest: privacy prints the matched text or the pattern"
  bad=1
fi
must_fail "privacy: a drop: line is a pattern too" 'privacy: docs/selftest-privacy\.md:1: denylist pattern #2$' privacy "# x
allow: nothing-of-this
drop: schule heisst zebr[a]"
must_pass "privacy: an allow: line exempts its match" privacy "zebra[f]ink
allow: heisst zebra[f]ink geheim"
rm -f "$PRIV"
echo 'harmless' > "$PT/docs/zebra${f}ink-geheim.md"
must_fail "privacy: a denylisted term in a path" 'privacy: \(file #[0-9]+\):0: denylist pattern #1 in the path' privacy "$privacy_list"
rm -f "$PT/docs/zebra${f}ink-geheim.md"
# --staged: a path without a `+++` line (a pure rename, a new empty file) and a binary file.
PG="$TMP/privgit"
mkdir -p "$PG"
pgit() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@" > /dev/null 2>&1); }
privacy_staged() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs" --staged); }
pgit init -q
echo 'harmless' > "$PG/plain.txt"
pgit add . && pgit commit -q -m base
must_pass "privacy --staged: an unchanged path" privacy_staged "$privacy_list"
pgit mv plain.txt "zebra${f}ink-geheim.txt"
must_fail "privacy --staged: a pure rename to a denylisted path" 'privacy: \(a path in the patch #[0-9]+\):0: denylist pattern #1 in the path' privacy_staged "$privacy_list"
pgit reset -q --hard
: > "$PG/zebra${f}ink-geheim.txt"
pgit add .
must_fail "privacy --staged: a new empty file with a denylisted path" 'privacy: \(a path in the patch #[0-9]+\):0: denylist pattern #1 in the path' privacy_staged "$privacy_list"
pgit reset -q --hard
rm -f "$PG/zebra${f}ink-geheim.txt"
printf 'bin\000 %s \n' "$term" > "$PG/blob.bin"
pgit add .
must_fail "privacy --staged: a denylisted term inside a binary file" 'privacy: blob\.bin:[0-9]+: denylist pattern #1$' privacy_staged "$privacy_list"
pgit reset -q --hard
# The pre-commit hook's Docker fallback pipes ci/staged-diff.sh into `--patch -`: the same diff as
# --staged, so a binary and an umlaut path are judged there too and a path hit prints no path.
uml=$(printf '\303\274')
umlist="$privacy_list
gr[$uml]n-geheim"
privacy_patch() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && sh "$T/ci/staged-diff.sh" | env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs" --patch -); }
printf 'bin\000 %s \n' "$term" > "$PG/blob.bin"
pgit add .
must_fail "privacy fallback: a denylisted term inside a binary file" 'privacy: blob\.bin:[0-9]+: denylist pattern #1$' privacy_patch "$privacy_list"
pgit reset -q --hard
rm -f "$PG/blob.bin"
echo 'harmless' > "$PG/gr${uml}n-geheim.txt"
pgit add .
must_fail "privacy fallback: a denylisted path with an umlaut" 'privacy: \(a path in the patch #[0-9]+\):0: denylist pattern #2 in the path' privacy_patch "$umlist"
if grep -qi "geheim" "$TMP/out.txt"; then
  echo "selftest: privacy --patch prints a denylisted path"
  bad=1
fi
pgit reset -q --hard
rm -f "$PG/gr${uml}n-geheim.txt"
# Taking a denylisted path out of the repository is never blocked (a delete, a move to a clean name).
echo 'harmless' > "$PG/zebra${f}ink-geheim.txt"
echo 'harmless' > "$PG/zebra${f}ink-geheim-2.txt"
pgit add . && pgit commit -q -m bad
pgit rm -q "zebra${f}ink-geheim.txt"
pgit mv "zebra${f}ink-geheim-2.txt" moved.txt
must_pass "privacy --staged: deleting and moving away denylisted paths" privacy_staged "$privacy_list"
must_pass "privacy fallback: deleting and moving away denylisted paths" privacy_patch "$privacy_list"
pgit reset -q --hard
# A line longer than a window is judged to its end, not cut.
{ head -c 30000 /dev/zero | tr '\0' a; echo "$term"; } > "$PT/docs/selftest-long.md"
must_fail "privacy: a term after 30,000 characters of one line" 'privacy: docs/selftest-long\.md:1: denylist pattern #1$' privacy "$privacy_list"
rm -f "$PT/docs/selftest-long.md"
must_fail "privacy --staged: a failing git call prints a fixed message" 'privacy: FAIL: a git call failed' sh -c "cd '$NOHOME' && env GIT_DIR='$NOHOME/none' HOME='$NOHOME' SCHULKERN_PRIVACY_DENYLIST='$privacy_list' node '$T/ci/check-privacy.mjs' --staged"
echo 'harmless' > "$PT/docs/zebra${f}ink-geheim.md"
echo "$term" >> "$PT/docs/zebra${f}ink-geheim.md"
must_fail "privacy: a denylisted path does not print its name with the content hit" 'privacy: \(file #[0-9]+\):2: denylist pattern #1$' privacy "$privacy_list"
if grep -qi "zebra${f}ink-geheim" "$TMP/out.txt"; then
  echo "selftest: privacy prints a denylisted path with a content hit"
  bad=1
fi
rm -f "$PT/docs/zebra${f}ink-geheim.md"
# A file line that starts with `++` shows up as `+++ …` in the diff: judged, never taken for a header.
printf '++ %s\nsecond line %s\n' "$term" "$term" > "$PG/plus.txt"
pgit add .
must_fail "privacy --staged: a file line that starts with ++" 'privacy: plus\.txt:1: denylist pattern #1$' privacy_staged "$privacy_list"
if ! grep -qE 'privacy: plus\.txt:2: denylist pattern #1$' "$TMP/out.txt" || grep -qi "zebra${f}ink" "$TMP/out.txt"; then
  echo "selftest: privacy --staged misses the second hit line or prints the term after a ++ line"
  bad=1
fi
pgit reset -q --hard
rm -f "$PG/plus.txt"
# UTF-16 text and binaries interleave NULs with the letters.
node -e 'require("fs").writeFileSync(process.argv[1], Buffer.from("﻿" + process.argv[2] + "\n", "utf16le"))' "$PG/u16.txt" "$term"
pgit add .
must_fail "privacy --staged: a UTF-16 file" 'privacy: u16\.txt:[0-9]+: denylist pattern #1$' privacy_staged "$privacy_list"
pgit reset -q --hard
rm -f "$PG/u16.txt"
printf 'bin\000 %s \n' "$term" > "$PT/docs/selftest-bin.bin"
must_fail "privacy: a binary file in the tree" 'privacy: docs/selftest-bin\.bin:1: denylist pattern #1$' privacy "$privacy_list"
rm -f "$PT/docs/selftest-bin.bin"
node -e 'require("fs").writeFileSync(process.argv[1], Buffer.from("﻿" + process.argv[2] + "\n", "utf16le"))' "$PT/docs/selftest-u16.txt" "$term"
must_fail "privacy: a UTF-16 file in the tree" 'privacy: docs/selftest-u16\.txt:1: denylist pattern #1$' privacy "$privacy_list"
rm -f "$PT/docs/selftest-u16.txt"
# The full check in a repository without origin/main judges and says that the authors were not.
PF="$TMP/privfull"
mkdir -p "$PF"
(cd "$PF" && unset GIT_DIR GIT_WORK_TREE && git init -q && echo harmless > a.txt && git add . && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false commit -q -m base) > /dev/null 2>&1
privacy_full() { (cd "$PF" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs"); }
must_pass "privacy: the full check without origin/main" privacy_full "$privacy_list"
if ! grep -q "authors not judged" "$TMP/out.txt"; then
  echo "selftest: the full privacy check does not say that the authors were not judged"
  bad=1
fi
# The commit-msg hook: the message file is judged.
privacy_msg() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" sh "$T/ci/hooks/commit-msg" "$TMP/msg.txt"); }
printf 'feat: something harmless\n' > "$TMP/msg.txt"
must_pass "privacy commit-msg: a clean message" privacy_msg "$privacy_list"
printf 'feat: something\n\nabout %s\n' "$term" > "$TMP/msg.txt"
must_fail "privacy commit-msg: a denylisted term in the message" 'privacy: \(commit message\):3: denylist pattern #1$' privacy_msg "$privacy_list"
# Text in another encoding: Windows-1252 (the umlaut is one byte) and UTF-16LE.
printf 'a;gr\374n-geheim;b\n' > "$PT/docs/selftest-cp.csv"
must_fail "privacy: a Windows-1252 file in the tree" 'privacy: docs/selftest-cp\.csv:1: denylist pattern #2$' privacy "$umlist"
rm -f "$PT/docs/selftest-cp.csv"
printf 'a;gr\374n-geheim;b\n' > "$PG/cp.csv"
pgit add .
must_fail "privacy --staged: a Windows-1252 file" 'privacy: cp\.csv:1: denylist pattern #2$' privacy_staged "$umlist"
pgit reset -q --hard
rm -f "$PG/cp.csv"
node -e 'require("fs").writeFileSync(process.argv[1], Buffer.from("﻿grün-geheim\n", "utf16le"))' "$PG/u16um.txt"
pgit add .
must_fail "privacy --staged: a UTF-16 file with an umlaut" 'privacy: u16um\.txt:[0-9]+: denylist pattern #2$' privacy_staged "$umlist"
pgit reset -q --hard
rm -f "$PG/u16um.txt"
# A symbolic link is judged by its target, also a dangling one.
pfgit() { (cd "$PF" && unset GIT_DIR GIT_WORK_TREE && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@" > /dev/null 2>&1); }
ln -s "zebra${f}ink-geheim-nowhere" "$PF/link"
pfgit add .
must_fail "privacy: a symbolic link whose target is denylisted" 'privacy: link:1: denylist pattern #1$' privacy_full "$privacy_list"
pfgit reset -q --hard
rm -f "$PF/link"
# The gitleaks gate refuses tracked files in the locations its scan allowlists.
check_gl_paths() { (cd "$PF" && unset GIT_DIR GIT_WORK_TREE && sh "$T/ci/check-gitleaks-paths.sh"); }
must_pass "gitleaks paths: nothing tracked there" check_gl_paths
mkdir -p "$PF/.worktrees/x"
echo x > "$PF/.worktrees/x/a.txt"
pfgit add -f .worktrees/x/a.txt
must_fail "gitleaks paths: a tracked file under .worktrees/" 'tracked files in locations' check_gl_paths
pfgit reset -q --hard
rm -rf "$PF/.worktrees"
echo x > "$PF/gates-a.log"
pfgit add -f gates-a.log
must_fail "gitleaks paths: a tracked gates log" 'gates-a\.log' check_gl_paths
pfgit reset -q --hard
rm -f "$PF/gates-a.log"
# Decomposed letters (u + combining diaeresis), a letter beyond latin1 in UTF-16, a Windows-1252
# typographic apostrophe, and a hit counted once however many views of the bytes show it.
nfd=$(printf 'u\314\210')
printf 'a;gr%sn-geheim;b\n' "$nfd" > "$PT/docs/selftest-nfd.csv"
must_fail "privacy: a decomposed letter in content" 'privacy: docs/selftest-nfd\.csv:1: denylist pattern #2$' privacy "$umlist"
rm -f "$PT/docs/selftest-nfd.csv"
echo harmless > "$PG/gr${nfd}n-geheim.txt"
pgit add .
must_fail "privacy --staged: a decomposed letter in a path" 'privacy: \(a path in the patch #[0-9]+\):0: denylist pattern #2 in the path' privacy_staged "$umlist"
pgit reset -q --hard
rm -f "$PG/gr${nfd}n-geheim.txt"
cc=$(printf '\304\215')
ap=$(printf '\342\200\231')
extra="$privacy_list
ca[$cc]ka-geheim
don[$ap]t-geheim"
node -e 'require("fs").writeFileSync(process.argv[1], Buffer.from("﻿cačka-geheim\n", "utf16le"))' "$PG/u16c.txt"
pgit add .
must_fail "privacy --staged: UTF-16 with a letter beyond latin1" 'privacy: u16c\.txt:[0-9]+: denylist pattern #2$' privacy_staged "$extra"
pgit reset -q --hard
rm -f "$PG/u16c.txt"
node -e 'require("fs").writeFileSync(process.argv[1], Buffer.from("﻿cačka-geheim\n", "utf16le"))' "$PT/docs/selftest-u16c.txt"
must_fail "privacy: UTF-16 with a letter beyond latin1 in the tree" 'privacy: docs/selftest-u16c\.txt:[0-9]+: denylist pattern #2$' privacy "$extra"
rm -f "$PT/docs/selftest-u16c.txt"
printf 'x;don\222t-geheim;y\n' > "$PT/docs/selftest-ap.csv"
must_fail "privacy: a Windows-1252 apostrophe" 'privacy: docs/selftest-ap\.csv:1: denylist pattern #3$' privacy "$extra"
rm -f "$PT/docs/selftest-ap.csv"
printf '%s\n' "$term" > "$PG/gr${uml}n.txt"
pgit add .
must_fail "privacy --staged: one hit in a file with a non-ASCII name counts once" 'privacy: FAIL: 1 hits in the staged diff' privacy_staged "$privacy_list"
pgit reset -q --hard
rm -f "$PG/gr${uml}n.txt"
# The commit-msg hook judges the message git keeps: not the template's comments, not the diff of
# `commit -v` below the scissors line.
printf 'feat: remove a file\n\n# Please enter the commit message for your changes.\n# On branch main\n#\tdeleted:    %s.txt\n# ------------------------ >8 ------------------------\n# Do not modify or remove the line above.\ndiff --git a/%s.txt b/%s.txt\n-%s\n' "zebra${f}ink-geheim" "zebra${f}ink-geheim" "zebra${f}ink-geheim" "$term" > "$TMP/msg.txt"
must_pass "privacy commit-msg: comments and the diff below the scissors line are not judged" privacy_msg "$privacy_list"
printf 'feat: x\n\nabout %s\n\n# a comment\n' "$term" > "$TMP/msg.txt"
must_fail "privacy commit-msg: a term in the real text still fails" 'privacy: \(commit message\):3: denylist pattern #1$' privacy_msg "$privacy_list"
# A path with a non-ASCII letter in a locations the gitleaks scan allowlists is found too.
mkdir -p "$PF/.worktrees"
echo x > "$PF/.worktrees/gr${uml}n.txt"
pfgit add -f ".worktrees/gr${uml}n.txt"
must_fail "gitleaks paths: a tracked non-ASCII file under .worktrees/" 'tracked files in locations' check_gl_paths
pfgit reset -q --hard
rm -rf "$PF/.worktrees"
# A commit made with -m or -F keeps its `#` lines: they are judged (only an editor's template is cut).
printf 'fix: x\n\n# %s\n' "$term" > "$TMP/msg.txt"
must_fail "privacy commit-msg: a term in a # line of a -m message" 'privacy: \(commit message\):3: denylist pattern #1$' privacy_msg "$privacy_list"
# pre-merge-commit runs the same check of the staged diff.
privacy_merge() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" sh "$T/ci/hooks/pre-merge-commit"); }
must_pass "privacy pre-merge-commit: nothing staged" privacy_merge "$privacy_list"
echo "$term" > "$PG/merged.txt"
pgit add .
must_fail "privacy pre-merge-commit: a staged term" 'privacy: merged\.txt:1: denylist pattern #1$' privacy_merge "$privacy_list"
pgit reset -q --hard
rm -f "$PG/merged.txt"
# A path that hits is a hit path in every view of the bytes: the content hit that only the
# Windows-1252 view finds names the position, not the path (which reads as mojibake there).
printf 'a;gr\374n-geheim;b\n' > "$PG/gr${uml}n-geheim.csv"
pgit add .
must_fail "privacy --staged: a Windows-1252 content hit in a file whose name hits" 'privacy: \(a path in the patch #[0-9]+\):1: denylist pattern #2$' privacy_staged "$umlist"
if grep -qi "geheim" "$TMP/out.txt"; then
  echo "selftest: privacy --staged prints a denylisted path (or term) in some view"
  bad=1
fi
pgit reset -q --hard
rm -f "$PG/gr${uml}n-geheim.csv"
# The changes of the unpushed commits are judged: a term added in one commit and removed in the next.
PF2="$TMP/privfull2"
mkdir -p "$PF2"
pf2git() { (cd "$PF2" && unset GIT_DIR GIT_WORK_TREE && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@" > /dev/null 2>&1); }
pf2git init -q
echo harmless > "$PF2/a.txt"
pf2git add . && pf2git commit -q -m base
pf2git update-ref refs/remotes/origin/main HEAD
privacy_full2() { (cd "$PF2" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs"); }
must_pass "privacy: unpushed commits without a term" privacy_full2 "$privacy_list"
echo "$term" > "$PF2/leak.txt"
pf2git add . && pf2git commit -q --no-verify -m "add a file"
pf2git rm -q leak.txt && pf2git commit -q --no-verify -m "remove the file"
must_fail "privacy: a term added and removed again in unpushed commits" 'privacy: leak\.txt:1: denylist pattern #1$' privacy_full2 "$privacy_list"
# Invisible characters and Unicode spaces inside a term.
shy=$(printf '\302\255')
nbsp=$(printf '\302\240')
echo "Die Schule heisst zebra${f}${shy}ink geheim." > "$PT/docs/selftest-shy.md"
must_fail "privacy: a soft hyphen inside a term" 'privacy: docs/selftest-shy\.md:1: denylist pattern #1$' privacy "$privacy_list"
echo "Die Schule heisst zebra${f}ink${nbsp}geheim." > "$PT/docs/selftest-shy.md"
must_fail "privacy: a no-break space inside a term" 'privacy: docs/selftest-shy\.md:1: denylist pattern #1$' privacy "$privacy_list"
rm -f "$PT/docs/selftest-shy.md"
# A term wrapped over two lines is one hit, in a file and in a patch.
printf 'Die Schule heisst zebra%sink\ngeheim und so weiter.\n' "$f" > "$PT/docs/selftest-wrap.md"
must_fail "privacy: a term wrapped over two lines" 'privacy: docs/selftest-wrap\.md:1: denylist pattern #1$' privacy "$privacy_list"
if [ "$(grep -c 'denylist pattern #1$' "$TMP/out.txt")" -ne 1 ]; then
  echo "selftest: a wrapped term is not reported as exactly one hit"
  bad=1
fi
rm -f "$PT/docs/selftest-wrap.md"
printf 'Die Schule heisst zebra%sink\ngeheim und so weiter.\n' "$f" > "$PG/wrap.txt"
pgit add .
must_fail "privacy --staged: a term wrapped over two added lines" 'privacy: wrap\.txt:1: denylist pattern #1$' privacy_staged "$privacy_list"
if [ "$(grep -c 'denylist pattern #1$' "$TMP/out.txt")" -ne 1 ]; then
  echo "selftest: a wrapped term in a patch is not reported as exactly one hit"
  bad=1
fi
pgit reset -q --hard
rm -f "$PG/wrap.txt"
# A merge commit shows no diff in `git log -p` unless asked: what a merge resolution added is judged.
PF3="$TMP/privfull3"
mkdir -p "$PF3"
pf3git() { (cd "$PF3" && unset GIT_DIR GIT_WORK_TREE && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@" > /dev/null 2>&1); }
pf3git init -q
pf3git symbolic-ref HEAD refs/heads/main
echo harmless > "$PF3/a.txt"
pf3git add . && pf3git commit -q -m base
pf3git update-ref refs/remotes/origin/main HEAD
pf3git checkout -q -b side
echo side > "$PF3/side.txt"
pf3git add . && pf3git commit -q -m side
pf3git checkout -q main
echo main > "$PF3/main.txt"
pf3git add . && pf3git commit -q -m main
pf3git merge -q --no-commit --no-ff side
echo "$term" > "$PF3/leak.txt"
pf3git add . && pf3git commit -q --no-verify -m merge
pf3git rm -q leak.txt && pf3git commit -q --no-verify -m "remove the file"
privacy_full3() { (cd "$PF3" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs"); }
must_fail "privacy: a term added only in a merge resolution and removed later" 'privacy: leak\.txt:1: denylist pattern #1$' privacy_full3 "$privacy_list"
# The commit-msg hook leaves no temporary copy of the message behind.
mkdir -p "$TMP/hooktmp"
privacy_msg_tmp() { (cd "$PG" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" TMPDIR="$TMP/hooktmp" SCHULKERN_PRIVACY_DENYLIST="$1" sh "$T/ci/hooks/commit-msg" "$TMP/msg.txt"); }
printf 'feat: something harmless\n' > "$TMP/msg.txt"
must_pass "privacy commit-msg: a clean message (temporary files)" privacy_msg_tmp "$privacy_list"
printf 'feat: x\n\nabout %s\n' "$term" > "$TMP/msg.txt"
must_fail "privacy commit-msg: a failing message (temporary files)" 'privacy: \(commit message\):3:' privacy_msg_tmp "$privacy_list"
if [ -n "$(ls -A "$TMP/hooktmp")" ]; then
  echo "selftest: the commit-msg hook leaves a temporary file behind"
  bad=1
fi
# The template is found by its shape: a localized git with another comment character.
pgit config core.commentChar ';'
printf 'feat: remove a file\n\n; Bitte geben Sie eine Beschreibung ein.\n; Auf Zweig main\n;\tgeloescht:    %s.txt\n' "zebra${f}ink-geheim" > "$TMP/msg.txt"
must_pass "privacy commit-msg: a localized template with another comment character" privacy_msg "$privacy_list"
printf 'feat: x\n\n; %s\n' "$term" > "$TMP/msg.txt"
must_fail "privacy commit-msg: a term in a one-line comment of a -m message (another comment character)" 'privacy: \(commit message\):3: denylist pattern #1$' privacy_msg "$privacy_list"
pgit config --unset core.commentChar
# A term that starts in a committed line and goes on in the line added after it.
printf 'Die Schule heisst zebra%sink\n' "$f" > "$PG/ctx.txt"
pgit add . && pgit commit -q -m ctx
printf 'geheim und so weiter\n' >> "$PG/ctx.txt"
pgit add .
must_fail "privacy --staged: a term continued after a committed line" 'privacy: ctx\.txt:1: denylist pattern #1$' privacy_staged "$privacy_list"
if [ "$(grep -c 'denylist pattern #1$' "$TMP/out.txt")" -ne 1 ]; then
  echo "selftest: a term continued after a committed line is not reported as exactly one hit"
  bad=1
fi
pgit reset -q --hard HEAD~1
# The same with the second half replacing a line: context, -old, +new.
printf 'Die Schule heisst zebra%sink\nalt\n' "$f" > "$PG/ctx2.txt"
pgit add . && pgit commit -q -m ctx2
printf 'Die Schule heisst zebra%sink\ngeheim und so weiter\n' "$f" > "$PG/ctx2.txt"
pgit add .
must_fail "privacy --staged: a term continued in a line that replaces another" 'privacy: ctx2\.txt:1: denylist pattern #1$' privacy_staged "$privacy_list"
if [ "$(grep -c 'denylist pattern #1$' "$TMP/out.txt")" -ne 1 ]; then
  echo "selftest: a term continued in a replacing line is not reported as exactly one hit"
  bad=1
fi
pgit reset -q --hard HEAD~1
PF4="$TMP/privfull4"
mkdir -p "$PF4"
pf4git() { (cd "$PF4" && unset GIT_DIR GIT_WORK_TREE && git -c user.name=selftest -c user.email=selftest@example.ch -c commit.gpgsign=false "$@" > /dev/null 2>&1); }
pf4git init -q
printf 'Die Schule heisst zebra%sink\nalt\n' "$f" > "$PF4/ctx2.txt"
pf4git add . && pf4git commit -q -m base
pf4git update-ref refs/remotes/origin/main HEAD
printf 'Die Schule heisst zebra%sink\ngeheim und so weiter\n' "$f" > "$PF4/ctx2.txt"
pf4git commit -q --no-verify -am replaced
printf 'Die Schule heisst zebra%sink\nalt\n' "$f" > "$PF4/ctx2.txt"
pf4git commit -q --no-verify -am restored
privacy_full4() { (cd "$PF4" && unset GIT_DIR GIT_WORK_TREE && env HOME="$NOHOME" SCHULKERN_PRIVACY_DENYLIST="$1" node "$T/ci/check-privacy.mjs"); }
must_fail "privacy: a term completed by a replacing line in an unpushed commit, restored later" 'privacy: ctx2\.txt:1: denylist pattern #1$' privacy_full4 "$privacy_list"
# A name in Windows-1252 (not valid UTF-8) is judged through that view, and not printed.
oe=$(printf '\374')
: > "$PT/docs/gr${oe}n-geheim.md"
must_fail "privacy: a Windows-1252 file name in the tree" 'privacy: \(file #[0-9]+\):0: denylist pattern #2 in the path' privacy "$umlist"
if grep -qi "geheim" "$TMP/out.txt"; then
  echo "selftest: privacy prints a denylisted Windows-1252 file name"
  bad=1
fi
rm -f "$PT/docs/gr${oe}n-geheim.md"
must_fail "privacy: CI without a denylist" 'privacy: FAIL: no denylist' env HOME="$NOHOME" CI=true SCHULKERN_PRIVACY_DENYLIST= node "$T/ci/check-privacy.mjs" --tree "$PT"
must_pass "privacy: no denylist outside CI" env HOME="$NOHOME" CI= SCHULKERN_PRIVACY_DENYLIST= node "$T/ci/check-privacy.mjs" --tree "$PT"
cc=CH
ahv=756
cc41=+41
mobile=79
# A valid IBAN that is no published example, an AHV number with a valid check digit, a reachable
# Swiss number; and the published examples, which pass.
for planted in "IBAN|an IBAN that is no published example|${cc}66 0076 2011 6238 5295 8" \
  "AHV number|an AHV number|${ahv}.9217.0769.85" \
  "phone number|a Swiss phone number outside the example range|${cc41} 44 668 18 00" \
  "national phone number|a Swiss phone number outside the example range|0${mobile} 123 45 67"; do
  what=${planted%%|*}
  rest=${planted#*|}
  echo "Kontakt: ${rest#*|}" > "$PRIV"
  must_fail "privacy: $what" "privacy: docs/selftest-privacy\\.md:1: ${rest%%|*}" privacy "$privacy_list"
done
echo "QR-IBAN ${cc}44 3199 9123 0008 8901 2, AHV 756.1234.5678.97, Tel. +41 44 012 34 56" > "$PRIV"
must_pass "privacy: the published example numbers" privacy "$privacy_list"
rm -f "$PRIV"

# --- API documentation (buf comment rules, backend/tools/apidocs; slice 1D.21, REQ-TECH-RPC-015) ---
# Every service, RPC, message, field, enum, value and oneof carries a comment (buf lint); every RPC has a rule in authz;
# every RPC comment names an error code unless the RPC is on ci/apidocs-no-errors.txt, which holds no other RPC.
APIDOCS_OUT="$TMP/apidocs-out"
mkdir -p "$APIDOCS_OUT"
APIDOCS_IMAGE="$TMP/apidocs-image.binpb"
(cd "$ROOT/proto" && "$ROOT/node_modules/.bin/buf" build -o "$APIDOCS_IMAGE")
apidocs_run() { (cd "$ROOT/backend" && go run ./tools/apidocs -image "$1" -out "$APIDOCS_OUT" -no-errors "$2"); }
must_pass "apidocs on the real proto" apidocs_run "$APIDOCS_IMAGE" "$ROOT/ci/apidocs-no-errors.txt"
grep -v 'ModuleService/ListMyModules$' "$ROOT/ci/apidocs-no-errors.txt" > "$TMP/no-errors-short.txt"
must_fail "apidocs: an RPC without an error code in its comment, not on the list" 'ListMyModules: the comment names no error code' apidocs_run "$APIDOCS_IMAGE" "$TMP/no-errors-short.txt"
{ cat "$ROOT/ci/apidocs-no-errors.txt"; echo '/schulkern.core.v1.MasterDataService/CreateStudent'; } > "$TMP/no-errors-wrong.txt"
must_fail "apidocs: an RPC that names an error code, on the list" 'CreateStudent: the comment names an error code but the RPC is on' apidocs_run "$APIDOCS_IMAGE" "$TMP/no-errors-wrong.txt"
{ cat "$ROOT/ci/apidocs-no-errors.txt"; echo '/schulkern.core.v1.GoneService/Gone'; } > "$TMP/no-errors-stale.txt"
must_fail "apidocs: an entry of the list that is no RPC" 'GoneService/Gone: on ci/apidocs-no-errors.txt but no RPC' apidocs_run "$APIDOCS_IMAGE" "$TMP/no-errors-stale.txt"
# The codes named by the service do not count for its RPCs: GetPerson without its own codes fails although
# MasterDataService names some.
cp -r "$ROOT/proto" "$TMP/proto-copy"
sed -i -e 's/NOT_FOUND "no such person" for an unknown ID/a failure "no such person" for an unknown ID/' -e "s/PERMISSION_DENIED for a guardian's or a staff/a refusal for a guardian's or a staff/" "$TMP/proto-copy/schulkern/core/v1/people.proto"
(cd "$TMP/proto-copy" && "$ROOT/node_modules/.bin/buf" build -o "$TMP/proto-copy.binpb")
must_fail "apidocs: an RPC whose service names a code but whose own comment names none" 'GetPerson: the comment names no error code' apidocs_run "$TMP/proto-copy.binpb" "$ROOT/ci/apidocs-no-errors.txt"
PLANT="$TMP/plant"
mkdir -p "$PLANT/schulkern/plant/v1"
cp "$ROOT/proto/buf.yaml" "$PLANT/buf.yaml"
plant_proto() { # plant_proto <the line before the RPC> <the line before the field>
  cat > "$PLANT/schulkern/plant/v1/plant.proto" <<PROTO
syntax = "proto3";

package schulkern.plant.v1;

option go_package = "example.test/plant;plantpb";

// The planted service.
service PlantService {
$1
  rpc Plant(PlantRequest) returns (PlantResponse);
}

// The planted request.
message PlantRequest {
$2
  string name = 1;
}

// The planted response.
message PlantResponse {
  // The planted answer.
  string answer = 1;
}
PROTO
}
plant_lint() { (cd "$PLANT" && "$ROOT/node_modules/.bin/buf" lint); }
plant_proto '  // Plants. INVALID_ARGUMENT for nothing.' '  // The planted name.'
must_pass "the comment rules on a planted proto with every comment" plant_lint
plant_proto '' '  // The planted name.'
must_fail "buf lint: an RPC without a comment" 'RPC "Plant" should have a non-empty comment' plant_lint
plant_proto '  // Plants. INVALID_ARGUMENT for nothing.' ''
must_fail "buf lint: a field without a comment" 'Field "name" should have a non-empty comment' plant_lint
plant_proto '  // Plants. INVALID_ARGUMENT for nothing.' '  // The planted name.'
plant_image() { (cd "$PLANT" && "$ROOT/node_modules/.bin/buf" build -o "$TMP/plant-image.binpb") && apidocs_run "$TMP/plant-image.binpb" ""; }
must_fail "apidocs: an RPC without a rule in authz (a row of the matrix)" 'PlantService/Plant: no authz rule' plant_image

# --- image (ci/check-image.sh, on a file system as `docker export` writes it) ---------------------
image_tar() { # image_tar <dir> <tar>: the tree as a tar, with Docker's own entries
  mkdir -p "$1/etc/ssl/certs" "$1/tmp" "$1/dev" "$1/proc" "$1/sys"
  : > "$1/.dockerenv"
  : > "$1/etc/hosts"
  (cd "$1" && tar -cf "$2" .)
}
IMG="$TMP/image"
mkdir -p "$IMG"
printf 'static binary\nbuild\t-tags=grpcnotrace\nbuild\t-trimpath=true\nbuild\tCGO_ENABLED=0\n' > "$TMP/image-binary"
sh "$T/backend/internal/seed/stamp.sh" >> "$TMP/image-binary"
cp "$TMP/image-binary" "$IMG/schulkern"
printf 'certificates' > "$IMG/etc-ca"
mkdir -p "$IMG/etc/ssl/certs" && mv "$IMG/etc-ca" "$IMG/etc/ssl/certs/ca-certificates.crt"
image_tar "$IMG" "$TMP/image.tar"
must_pass "image check on the release file system" sh "$T/ci/check-image.sh" "$TMP/image.tar" 65532:65532 1000
must_fail "image: the test build in the image" 'image: it holds the test build schulkern-e2e' sh -c "cp '$IMG/schulkern' '$IMG/schulkern-e2e' && (cd '$IMG' && tar -cf '$TMP/image-e2e.tar' .) && rm '$IMG/schulkern-e2e' && sh '$T/ci/check-image.sh' '$TMP/image-e2e.tar' 65532:65532 1000"
must_fail "image: a shell in the image" 'it must hold exactly /schulkern, the CA bundle and /tmp' sh -c "mkdir -p '$IMG/bin' && : > '$IMG/bin/sh' && (cd '$IMG' && tar -cf '$TMP/image-sh.tar' .) && rm -r '$IMG/bin' && sh '$T/ci/check-image.sh' '$TMP/image-sh.tar' 65532:65532 1000"
must_fail "image: a profiling endpoint in the binary" 'carries the test build or a profiling endpoint \(/debug/pprof' sh -c "printf 'x /debug/pprof/ y' > '$IMG/schulkern' && (cd '$IMG' && tar -cf '$TMP/image-pprof.tar' .) && cp '$TMP/image-binary' '$IMG/schulkern' && sh '$T/ci/check-image.sh' '$TMP/image-pprof.tar' 65532:65532 1000"
must_fail "image: the test build's strings in the binary" 'carries the test build or a profiling endpoint \(SCHULKERN_E2E_NOW' sh -c "printf 'SCHULKERN_E2E_NOW' > '$IMG/schulkern' && (cd '$IMG' && tar -cf '$TMP/image-strings.tar' .) && cp '$TMP/image-binary' '$IMG/schulkern' && sh '$T/ci/check-image.sh' '$TMP/image-strings.tar' 65532:65532 1000"
# image_with <text to add to the binary> [sed script]: checks an image whose binary has the text in it, or lost what the script deletes.
image_with() {
  { sed -e "${2:-}" "$TMP/image-binary"; printf '%s\n' "$1"; } > "$IMG/schulkern"
  (cd "$IMG" && tar -cf "$TMP/image-with.tar" .)
  cp "$TMP/image-binary" "$IMG/schulkern"
  sh "$T/ci/check-image.sh" "$TMP/image-with.tar" 65532:65532 1000
}
must_pass "image check on a binary with other text in it" image_with 'other text'
must_fail "image: openapi.json as text in the binary (no gzip in the Dockerfile)" 'the binary holds openapi.json as text' image_with '  "$ref": "#/components/schemas/Error"'
must_fail "image: methods.json as text in the binary (no gzip in the Dockerfile)" 'the binary holds methods.json as text' image_with '   "service": "AccountService",'
must_fail "image: a build without the tag of the release" 'the binary was built without -tags=grpcnotrace' image_with '' '/-tags=/d'
must_fail "image: a build without the stamp of the example data" 'the binary does not hold the stamp of the example data' image_with '' '/^seed-/d'
must_fail "image: llms.txt as text in the binary (no gzip in the Dockerfile)" 'the binary holds llms\.txt as text' image_with "$(cat "$T/backend/internal/apidocs/llms.txt")"
must_fail "image: a guide as text in the binary (no gzip in the Dockerfile)" 'the binary holds guide-start\.md as text' image_with "$(cat "$T/backend/internal/apidocs/guide-start.md")"
must_fail "image: the migrations as text in the binary (no pack.sh in the Dockerfile)" 'the binary holds the migrations as text' image_with 'CREATE TABLE schema_migrations ('
# The tree has no build output, and go list wants a file where the web app is embedded.
mkdir -p "$T/backend/web/dist" && : > "$T/backend/web/dist/placeholder"
must_pass "release binary without a template package" sh "$T/ci/check-release-templates.sh"
printf 'package apidocs\n\nimport _ "text/template"\n' > "$T/backend/internal/apidocs/selftest_planted.go"
must_fail "release binary: a package that imports text/template" 'the release binary links the template packages above' sh "$T/ci/check-release-templates.sh"
restore backend/internal/apidocs/selftest_planted.go
rm -r "$T/backend/web/dist"
printf '{"methods": []}\n' > "$T/backend/internal/apidocs/methods.json"
must_fail "image: the text the check looks for is not in the source" 'not measured: methods.json does not hold the text' image_with ''
restore backend/internal/apidocs/methods.json
must_fail "image: root as the user" 'the user must be numeric and not root \(is "0:0"\)' sh "$T/ci/check-image.sh" "$TMP/image.tar" 0:0 1000
must_fail "image: a user by name" 'the user must be numeric \(is "nobody"\)' sh "$T/ci/check-image.sh" "$TMP/image.tar" nobody 1000
must_fail "image: no user" 'the user must be numeric and not root \(is ""\)' sh "$T/ci/check-image.sh" "$TMP/image.tar" "" 1000
must_fail "image: over the budget" 'image: 121 bytes, the budget is 20' sh "$T/ci/check-image.sh" "$TMP/image.tar" 65532:65532 20

# The packed migrations of a release: each file of the sources once, in order, with its own checksum.
PACK="$TMP/pack"
mkdir -p "$PACK"
sh "$T/backend/migrations/pack.sh" "$PACK"
must_pass "the migrations as pack.sh packs them" node "$T/ci/check-packed-migrations.mjs" "$PACK"
sed -i '$d' "$PACK/list.sql.txt"
must_fail "a packed list without the newest migration" 'the list holds [0-9]+ migrations, the sources [0-9]+' node "$T/ci/check-packed-migrations.mjs" "$PACK"
sh "$T/backend/migrations/pack.sh" "$PACK"
printf 'SELECT 1;\n' | gzip -9nc > "$PACK/all.sql.gz"
must_fail "packed migrations with another text" 'the packed text is another one' node "$T/ci/check-packed-migrations.mjs" "$PACK"

# The build cache: what nobody used for 48 hours goes, once a day, and nothing else.
GC="$TMP/go-cache"
trim() { GOCACHE="$GC" sh "$T/ci/trim-go-cache.sh"; }
plant_cache() {
  rm -rf "$GC" && mkdir -p "$GC/0a/exe-d" "$GC/ff" "$GC/fuzz/0a"
  : > "$GC/0a/old-a" && : > "$GC/0a/old-d" && : > "$GC/0a/exe-d/tool" && : > "$GC/ff/new-a" && : > "$GC/ff/new-d" && : > "$GC/trim.txt" && : > "$GC/fuzz/0a/old-a"
  touch -d '3 days ago' "$GC/0a/old-a" "$GC/0a/old-d" "$GC/0a/exe-d/tool" "$GC/0a/exe-d" "$GC/trim.txt" "$GC/fuzz/0a/old-a"
  touch -d '47 hours ago' "$GC/ff/new-a" "$GC/ff/new-d"
}
cache_holds() { [ "$(cd "$GC" && find . -type f ! -name schulkern-trimmed | sort | tr '\n' ' ')" = "$1" ] || { (cd "$GC" && find .); return 1; }; }
plant_cache
must_pass "go cache: the old entries go" trim
must_pass "go cache: the rest stays" cache_holds "./ff/new-a ./ff/new-d ./fuzz/0a/old-a ./trim.txt "
: > "$GC/0a/late-a" && touch -d '3 days ago' "$GC/0a/late-a"
must_pass "go cache: a second time on the same day" trim
must_pass "go cache: once a day" cache_holds "./0a/late-a ./ff/new-a ./ff/new-d ./fuzz/0a/old-a ./trim.txt "
touch -d '25 hours ago' "$GC/schulkern-trimmed"
must_pass "go cache: on the next day" trim
must_pass "go cache: gone on the next day" cache_holds "./ff/new-a ./ff/new-d ./fuzz/0a/old-a ./trim.txt "
plant_cache
sed -i 's/-mmin +2880/-mmin +1/' "$T/ci/trim-go-cache.sh"
trim > /dev/null 2>&1
must_fail "go cache: entries still in use are removed" './trim.txt' cache_holds "./ff/new-a ./ff/new-d ./fuzz/0a/old-a ./trim.txt "
restore ci/trim-go-cache.sh

if [ "$bad" -ne 0 ]; then
  echo "selftest: FAILED: a gate does not catch its violation (see above)"
  exit 1
fi
echo "selftest: ok ($caught planted violations, each one caught by its gate)"
