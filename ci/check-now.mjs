// Time gate (REQ-TECH-SYS-007): business time comes from clock.Clock as a parameter.
//   - no SQL clock in migrations or in Go string literals: now() in any case and as the quoted
//     identifier "now"(), CURRENT_TIMESTAMP and friends, timeofday(), the special input strings
//     'now', 'today', 'tomorrow', 'yesterday', uuidv7();
//   - the one stated exception is `PRIMARY KEY DEFAULT uuidv7()`: an ID is not business time, even
//     though a UUIDv7 embeds the instant of its creation. Exactly that form is allowed;
//   - no reference to the system clock or to a timer in Go code: time.Now, Since, Until, Sleep,
//     After, AfterFunc, Tick, NewTimer, NewTicker, called or passed as a value. A timer of the
//     release binary comes through the injected clock, or stands in ALLOWED below with its reason
//     (today: SystemClock, the one reader of the system clock). Tests may use the clock and timers
//     for deadlines (select { case <-done: case <-time.After(…): t.Fatal }), but never time.Sleep:
//     a fixed wait is slow when it is long enough and flaky when it is not (AGENTS.md §6.1);
//   - the package "time" is imported under its own name outside internal/clock: with an alias
//     (import t "time") or a dot import the names above would read t.Now() or Now() and pass.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const backend = join(root, 'backend');

function* walk(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!['gen', 'dist', 'testdata'].includes(entry.name)) yield* walk(path);
    } else yield path;
  }
}

// now() also as "now"() (a quoted identifier; in a Go string the quotes are escaped: \"now\"()).
const SQL_CLOCK = new RegExp(
  String.raw`(?:\bnow|\\?"now\\?")\s*\(\s*\)` +
    String.raw`|\b(?:current_timestamp|current_date|current_time|localtimestamp|localtime)\b` +
    String.raw`|\b(?:clock_timestamp|statement_timestamp|transaction_timestamp|timeofday|uuidv7)\s*\(` +
    String.raw`|'(?:now|today|tomorrow|yesterday)'`,
  'i',
);
const ALLOWED_ID_DEFAULT = /\bPRIMARY\s+KEY\s+DEFAULT\s+uuidv7\s*\(\s*\)/gi;
const GO_CLOCK = /\btime\.(Now|Since|Until|After|AfterFunc|Tick|NewTimer|NewTicker)\b/g;
const GO_SLEEP = /\btime\.Sleep\b/;
// The uses of the system clock and of timers that the release binary may hold: file, name, reason.
// A new entry needs a reason that the injected clock cannot serve.
const ALLOWED = [
  { file: 'backend/internal/clock/clock.go', call: 'Now', reason: 'SystemClock: the one reader of the system clock' },
];
const allowed = (file, call) => ALLOWED.some((entry) => entry.file === file && entry.call === call);
// `t "time"`, `. "time"`, `_ "time"` in an import declaration (with or without the keyword).
const GO_TIME_ALIAS = /^\s*(?:import\s+)?(?:\(\s*)?([\p{L}_.][\p{L}\p{N}_]*)\s+"time"/u;

// Splits Go source into what is code and what is the content of string literals, line by line
// (line numbers are kept): comments vanish, a string's content moves to `strings`. In code,
// clock.Now() is fine and must not be read as SQL; in a string, "SELECT Now()" is SQL.
function splitGo(source) {
  const code = [''];
  const strings = [''];
  let i = 0;
  const newline = () => {
    code.push('');
    strings.push('');
  };
  const last = (lines, text) => (lines[lines.length - 1] += text);
  while (i < source.length) {
    const c = source[i];
    const next = source[i + 1];
    if (c === '\n') {
      newline();
      i++;
    } else if (c === '/' && next === '/') {
      while (i < source.length && source[i] !== '\n') i++;
    } else if (c === '/' && next === '*') {
      i += 2;
      while (i < source.length && !(source[i] === '*' && source[i + 1] === '/')) {
        if (source[i] === '\n') newline();
        i++;
      }
      i += 2;
    } else if (c === '"' || c === '`' || c === "'") {
      // An interpreted string, a raw string (may span lines) or a rune literal.
      last(code, c === "'" ? "' '" : '""');
      const target = c === "'" ? null : strings;
      i++;
      while (i < source.length && source[i] !== c) {
        if (source[i] === '\n') {
          newline();
          i++;
          continue;
        }
        if (c !== '`' && source[i] === '\\') {
          if (target) last(target, source.slice(i, i + 2));
          i += 2;
          continue;
        }
        if (target) last(target, source[i]);
        i++;
      }
      if (target) last(target, ' '); // two literals on one line do not run together
      i++;
    } else {
      last(code, c);
      i++;
    }
  }
  return { code, strings };
}

const problems = [];
let sqlFiles = 0;
let goFiles = 0;
let testFiles = 0;
for (const file of walk(backend)) {
  const name = relative(root, file).replaceAll('\\', '/');
  const source = readFileSync(file, 'utf8');
  if (name.endsWith('.sql')) {
    sqlFiles++;
    source.split('\n').forEach((line, i) => {
      if (SQL_CLOCK.test(line.replace(/--.*$/, '').replace(ALLOWED_ID_DEFAULT, '')))
        problems.push(`${name}:${i + 1}: the database clock; pass the instant as a parameter`);
    });
  } else if (name.endsWith('.go')) {
    const test = name.endsWith('_test.go');
    if (test) testFiles++;
    else goFiles++;
    const clockPackage = name.startsWith('backend/internal/clock/');
    const { code, strings } = splitGo(source);
    code.forEach((line, i) => {
      if (GO_SLEEP.test(line))
        problems.push(
          test
            ? `${name}:${i + 1}: a fixed wait (time.Sleep) in a test; wait for the event (a channel, a deadline, testing/synctest) or move the fake clock`
            : `${name}:${i + 1}: a fixed wait (time.Sleep); wait for the event, or take the time from the injected clock.Clock`,
        );
      if (test) return;
      if (SQL_CLOCK.test(strings[i].replace(ALLOWED_ID_DEFAULT, '')))
        problems.push(`${name}:${i + 1}: the database clock in a query; pass the instant as a parameter`);
      for (const [, call] of line.matchAll(GO_CLOCK)) {
        if (!allowed(name, call)) {
          problems.push(`${name}:${i + 1}: the system clock; use the injected clock.Clock`);
          break;
        }
      }
    });
    if (!clockPackage) {
      // The raw lines: in `code` the import path is an emptied string literal.
      source.split('\n').forEach((line, i) => {
        const alias = line.replace(/\/\/.*$/, '').match(GO_TIME_ALIAS);
        if (alias && alias[1] !== 'import')
          problems.push(
            `${name}:${i + 1}: the package "time" is imported as "${alias[1]}"; import it under its own name, so that the system clock is found`,
          );
      });
    }
  }
}

if (sqlFiles === 0 || goFiles === 0) {
  console.error('now: not measured: no migrations or no Go files under backend/');
  process.exit(2);
}
if (problems.length) {
  for (const p of problems) console.error(`now: ${p}`);
  process.exit(1);
}
console.log(
  `now: ok (${sqlFiles} migrations and ${goFiles} Go files without the database or system clock or a timer; ${testFiles} Go test files without a fixed wait)`,
);
