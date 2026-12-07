// Time gate (REQ-TECH-SYS-007): business time comes from clock.Clock as a parameter.
//   - no SQL clock in migrations or in Go query strings: now(), CURRENT_TIMESTAMP and friends,
//     timeofday(), the special input strings 'now', 'today', 'tomorrow', 'yesterday', uuidv7();
//   - the one stated exception is `PRIMARY KEY DEFAULT uuidv7()`: an ID is not business time, even
//     though a UUIDv7 embeds the instant of its creation. Exactly that form is allowed;
//   - no reference to the system clock in Go code outside internal/clock/clock.go: time.Now, Since,
//     Until, After, AfterFunc, Tick, NewTimer, NewTicker, called or passed as a value (tests may
//     use them for deadlines).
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

const KEYWORDS =
  String.raw`\b(?:current_timestamp|current_date|current_time|localtimestamp|localtime)\b` +
  String.raw`|\b(?:clock_timestamp|statement_timestamp|transaction_timestamp|timeofday|uuidv7)\s*\(` +
  String.raw`|'(?:now|today|tomorrow|yesterday)'`;
const SQL_CLOCK = new RegExp(String.raw`\bnow\s*\(\s*\)|` + KEYWORDS, 'i');
// In Go the SQL sits in string literals. clock.Now() must not match, so now() is matched in lower
// and upper case only; the other names do not collide with Go identifiers.
const SQL_CLOCK_IN_GO = new RegExp(String.raw`\b(?:now|NOW)\s*\(\s*\)|(?i:` + KEYWORDS + ')');
const ALLOWED_ID_DEFAULT = /\bPRIMARY\s+KEY\s+DEFAULT\s+uuidv7\s*\(\s*\)/gi;
const GO_CLOCK = /\btime\.(?:Now|Since|Until|After|AfterFunc|Tick|NewTimer|NewTicker)\b/;

const problems = [];
let sqlFiles = 0;
let goFiles = 0;
for (const file of walk(backend)) {
  const name = relative(root, file).replaceAll('\\', '/');
  const lines = readFileSync(file, 'utf8').split('\n');
  if (name.endsWith('.sql')) {
    sqlFiles++;
    lines.forEach((line, i) => {
      if (SQL_CLOCK.test(line.replace(/--.*$/, '').replace(ALLOWED_ID_DEFAULT, '')))
        problems.push(`${name}:${i + 1}: the database clock; pass the instant as a parameter`);
    });
  } else if (name.endsWith('.go') && !name.endsWith('_test.go')) {
    goFiles++;
    const ownClock = name === 'backend/internal/clock/clock.go';
    lines.forEach((line, i) => {
      const code = line.replace(/\/\/.*$/, '');
      if (SQL_CLOCK_IN_GO.test(code.replace(ALLOWED_ID_DEFAULT, '')))
        problems.push(`${name}:${i + 1}: the database clock in a query; pass the instant as a parameter`);
      if (!ownClock && GO_CLOCK.test(code))
        problems.push(`${name}:${i + 1}: the system clock; use the injected clock.Clock`);
    });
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
console.log(`now: ok (${sqlFiles} migrations and ${goFiles} Go files without the database or system clock)`);
