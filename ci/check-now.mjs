// Time gate (REQ-TECH-SYS-007): business time comes from clock.Clock as a parameter.
//   - no SQL clock in migrations or in Go string literals: now() in any case and as the quoted
//     identifier "now"(), CURRENT_TIMESTAMP and friends, timeofday(), the special input strings
//     'now', 'today', 'tomorrow', 'yesterday', uuidv7();
//   - the one stated exception is `PRIMARY KEY DEFAULT uuidv7()`: an ID is not business time, even
//     though a UUIDv7 embeds the instant of its creation. Exactly that form is allowed;
//   - no reference to the system clock or to a timer in Go code: time.Now, Since, Until, Sleep,
//     After, AfterFunc, Tick, NewTimer, NewTicker, called or passed as a value. The rule has three
//     parts, and the message names the one that applies:
//       business time (a date, a deadline, "is it due") is the injected clock.Clock: c.Now();
//       a time limit for I/O is a context: context.WithTimeout(ctx, d), and for a connection
//         conn.SetDeadline of that context's Deadline(). No clock is read for it;
//       real-time waiting (the poll interval of a loop, a backoff) is clock.Wait(ctx, d), the one
//         timer of the release binary. It ends with its context.
//     What none of the three serves stands in ALLOWED below with its reason (today: SystemClock,
//     the one reader of the system clock, clock.Wait, the one timer, and one line of the schema `audit`). Tests may use the clock
//     and timers for deadlines (select { case <-done: case <-time.After(…): t.Fatal }), but never
//     time.Sleep or clock.Wait: a fixed wait is slow when it is long enough and flaky when it is
//     not (AGENTS.md §6.1). A test of a loop that waits runs under testing/synctest, where time
//     is fake: a test file that imports testing/synctest may move it with time.Sleep (§6.5);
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
const GO_READS = new Set(['Now', 'Since', 'Until']); // the others are timers
const GO_SLEEP = /\btime\.Sleep\b/;
// clock.Wait is the sanctioned wait of the release binary; in a test it is a fixed wait.
const GO_WAIT = /\bclock\.Wait\b/;
// The uses of the system clock and of timers that the release binary may hold: file, name, reason.
// A new entry needs a reason that neither the injected clock, a context nor clock.Wait can serve.
const ALLOWED = [
  { file: 'backend/internal/clock/clock.go', call: 'Now', reason: 'SystemClock: the one reader of the system clock' },
  {
    file: 'backend/internal/clock/wait.go',
    call: 'NewTimer',
    reason: 'clock.Wait: the one timer, for real-time waiting',
  },
  {
    file: 'backend/internal/core/accesslog/audit.sql',
    call: 'clock_timestamp',
    reason:
      'audit.database_time(): no entry of the access log ahead of the clock, no pruning of its last year; both hold against the app, which gives every other instant',
  },
];
const allowed = (file, call) => ALLOWED.some((entry) => entry.file === file && entry.call === call);
const SYSTEM_CLOCK =
  'the system clock; business time is the injected clock.Clock (c.Now()), and a time limit for I/O is a context: ' +
  'context.WithTimeout(ctx, d), for a connection conn.SetDeadline of its ctx.Deadline()';
const TIMER =
  'a timer; real-time waiting (a poll interval, a backoff) is clock.Wait(ctx, d) in the loop, and a time limit is ' +
  'context.WithTimeout(ctx, d). What neither serves needs an entry in ALLOWED of ci/check-now.mjs with its reason';
// One import: `"time"`, `t "time"`, `. "time"`, `_ "time"`.
const GO_IMPORT_SPEC = /^\s*(?:([\p{L}_.][\p{L}\p{N}_]*)\s+)?"([^"]*)"\s*$/u;

// The imports of a Go file, [{ line, alias, path }], read from its import declarations only
// (`import x "p"` and the lines of `import ( … )`): elsewhere `case "time":` is no import.
function goImports(source) {
  const found = [];
  let block = false;
  source.split('\n').forEach((raw, line) => {
    let text = raw.replace(/\/\/.*$/, '');
    if (!block) {
      const declaration = text.match(/^\s*import\b(.*)$/);
      if (!declaration) return;
      text = declaration[1];
      if (/^\s*\(/.test(text)) {
        block = true;
        text = text.replace(/^\s*\(/, '');
      }
    }
    if (block && text.includes(')')) {
      block = false;
      text = text.slice(0, text.indexOf(')'));
    }
    for (const spec of text.split(';')) {
      const parts = spec.match(GO_IMPORT_SPEC);
      if (parts) found.push({ line, alias: parts[1], path: parts[2] });
    }
  });
  return found;
}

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
    // An allowed file may read the clock at one place.
    let once = allowed(name, 'clock_timestamp');
    source.split('\n').forEach((line, i) => {
      let sql = line.replace(/--.*$/, '').replace(ALLOWED_ID_DEFAULT, '');
      if (once && sql.includes('clock_timestamp()')) {
        sql = sql.replace('clock_timestamp()', '');
        once = false;
      }
      if (SQL_CLOCK.test(sql)) problems.push(`${name}:${i + 1}: the database clock; pass the instant as a parameter`);
    });
  } else if (name.endsWith('.go')) {
    const test = name.endsWith('_test.go');
    if (test) testFiles++;
    else goFiles++;
    const clockPackage = name.startsWith('backend/internal/clock/');
    const { code, strings } = splitGo(source);
    const imports = goImports(source);
    // In a synctest bubble time is fake and time.Sleep moves it (AGENTS.md §6.5). The allowance is
    // per file, not per bubble: a test file that imports testing/synctest must hold no database
    // tests (a bubble cannot see goroutines blocked on the network), or a sleep in one would pass.
    const bubble = test && imports.some((entry) => entry.path === 'testing/synctest');
    code.forEach((line, i) => {
      const wait = GO_SLEEP.test(line) && !bubble ? 'time.Sleep' : test && GO_WAIT.test(line) ? 'clock.Wait' : null;
      if (wait)
        problems.push(
          test
            ? `${name}:${i + 1}: a fixed wait (${wait}) in a test; wait for the event (a channel, a deadline, testfx.Eventually) or move the fake clock; a timing test of in-memory parts runs in a testing/synctest bubble, and a test file that imports testing/synctest may move its fake time with time.Sleep and must hold no database tests`
            : `${name}:${i + 1}: a fixed wait (time.Sleep); wait for the event, or pause a poll or backoff loop with clock.Wait(ctx, d), which ends with its context`,
        );
      if (test) return;
      if (SQL_CLOCK.test(strings[i].replace(ALLOWED_ID_DEFAULT, '')))
        problems.push(`${name}:${i + 1}: the database clock in a query; pass the instant as a parameter`);
      for (const [, call] of line.matchAll(GO_CLOCK)) {
        if (!allowed(name, call)) {
          problems.push(`${name}:${i + 1}: ${GO_READS.has(call) ? SYSTEM_CLOCK : TIMER}`);
          break;
        }
      }
    });
    if (!clockPackage) {
      for (const { line, alias, path } of imports) {
        if (path === 'time' && alias)
          problems.push(
            `${name}:${line + 1}: the package "time" is imported as "${alias}"; import it under its own name, so that the system clock is found`,
          );
      }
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
