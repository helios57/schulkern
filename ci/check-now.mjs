// Time gate (REQ-TECH-SYS-007): business time comes from clock.Clock as a parameter.
//   - no SQL now() / CURRENT_TIMESTAMP and friends in migrations or in Go query strings;
//   - no time.Now(), time.Since() or time.Until() in Go code outside internal/clock (tests may use
//     them for deadlines).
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

const SQL_CLOCK =
  /\bnow\s*\(\s*\)|\b(?:current_timestamp|current_date|current_time|localtimestamp|localtime)\b|\b(?:clock|statement|transaction)_timestamp\s*\(/i;
// In Go the SQL sits in string literals; clock.Now() must not match, so the Go pattern is case-sensitive.
const SQL_CLOCK_IN_GO =
  /\b(?:now|NOW)\s*\(\s*\)|\b(?:current_timestamp|CURRENT_TIMESTAMP|current_date|CURRENT_DATE|localtimestamp|LOCALTIMESTAMP)\b|\b(?:clock|statement|transaction)_timestamp\s*\(/;
const GO_CLOCK = /\btime\.(?:Now|Since|Until)\(/;

const problems = [];
let sqlFiles = 0;
let goFiles = 0;
for (const file of walk(backend)) {
  const name = relative(root, file).replaceAll('\\', '/');
  const lines = readFileSync(file, 'utf8').split('\n');
  if (name.endsWith('.sql')) {
    sqlFiles++;
    lines.forEach((line, i) => {
      if (SQL_CLOCK.test(line.replace(/--.*$/, '')))
        problems.push(`${name}:${i + 1}: the database clock; pass the instant as a parameter`);
    });
  } else if (name.endsWith('.go') && !name.endsWith('_test.go')) {
    goFiles++;
    const ownClock = name.startsWith('backend/internal/clock/');
    lines.forEach((line, i) => {
      const code = line.replace(/\/\/.*$/, '');
      if (SQL_CLOCK_IN_GO.test(code))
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
